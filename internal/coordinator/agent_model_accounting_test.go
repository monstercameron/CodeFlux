package coordinator

import (
	"context"
	"testing"
	"time"

	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/providers"
	"codeflux.dev/codeflux/internal/storage"
)

func TestAgentModelAccountingPersistsOneLogicalTwoPhysicalAndOneFinalSettlement(t *testing.T) {
	repositories, smoke, model := providerExecutionFixture(t)
	if smoke.Request.RunID == nil {
		t.Fatal("provider fixture has no attributable run")
	}
	accounting, err := newAgentModelAccounting(
		repositories, smoke.Request.TaskID, *smoke.Request.RunID,
	)
	if err != nil {
		t.Fatal(err)
	}
	requestID, err := domain.NewModelRequestID()
	if err != nil {
		t.Fatal(err)
	}
	identity := providers.RequestIdentity{
		ModelRequestID: requestID, Provider: model.Provider, Model: model,
		IdempotencyKey: requestID.String(),
		RequestHash:    "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb",
	}
	unit, err := providers.NewExactAmount("USD", 1, 1_000_000)
	if err != nil {
		t.Fatal(err)
	}
	price := providers.TokenPrice{Input: unit, Output: unit}
	priceSnapshot := providers.PriceSnapshot{ID: "fixture", Model: model, Price: price}
	if err := accounting.BeginLogicalRequest(t.Context(), identity, price); err != nil {
		t.Fatal(err)
	}
	start := time.Now().UTC()
	first := providers.PhysicalAttempt{Identity: identity, Number: 1, StartedAt: start}
	if err := accounting.PrepareProviderAttempt(t.Context(), first); err != nil {
		t.Fatal(err)
	}
	if err := accounting.CompleteProviderAttempt(t.Context(), providers.AttemptRecord{
		PhysicalAttempt: first, FinishedAt: start.Add(time.Millisecond),
		Disposition: providers.AttemptRetryScheduled, Err: providers.ErrTransport,
	}); err != nil {
		t.Fatal(err)
	}
	second := providers.PhysicalAttempt{Identity: identity, Number: 2, StartedAt: start.Add(2 * time.Millisecond)}
	if err := accounting.PrepareProviderAttempt(t.Context(), second); err != nil {
		t.Fatal(err)
	}
	if err := accounting.CompleteProviderAttempt(t.Context(), providers.AttemptRecord{
		PhysicalAttempt: second, FinishedAt: start.Add(3 * time.Millisecond),
		Disposition: providers.AttemptSucceeded,
	}); err != nil {
		t.Fatal(err)
	}
	usage := providers.Usage{Known: true, Source: providers.UsageSourceProvider, InputTokens: 5, OutputTokens: 2}
	if err := accounting.CompleteLogicalRequest(t.Context(), providers.ModelCallCompletion{
		Identity: identity, Usage: usage, Cost: priceSnapshot.Cost(usage),
		EvidenceRedacted: `{"id":"response-redacted"}`,
	}); err != nil {
		t.Fatal(err)
	}
	report, err := repositories.GetProviderRequestAttribution(t.Context(), requestID)
	if err != nil {
		t.Fatal(err)
	}
	if report.Request.State != storage.ProviderLogicalRequestSucceeded || len(report.Attempts) != 2 {
		t.Fatalf("request state=%q physical attempts=%d; want succeeded and 2",
			report.Request.State, len(report.Attempts))
	}
	final := report.Attempts[1].Accounting
	if final == nil || final.Usage.Input != 5 || final.Usage.Output != 2 || final.Cost == nil {
		t.Fatalf("final attempt accounting = %+v", final)
	}
	if err := accounting.CompleteLogicalRequest(context.Background(), providers.ModelCallCompletion{
		Identity: identity, Usage: usage, Cost: priceSnapshot.Cost(usage),
	}); err == nil {
		t.Fatal("duplicate logical settlement was accepted")
	}
}
