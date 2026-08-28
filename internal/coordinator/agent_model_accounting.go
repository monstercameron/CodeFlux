package coordinator

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"sync"
	"time"

	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/providers"
	"codeflux.dev/codeflux/internal/storage"
)

// agentModelAccounting is the one durable accounting boundary shared by
// adaptive-planning and coding turns. Model adapters invoke it from their real
// provider boundary; deterministic compilation and prompt replay never do.
type agentModelAccounting struct {
	repositories *storage.Repositories
	taskID       domain.TaskID
	runID        domain.RunID
	attempts     *ProviderAttemptRecorder
	mu           sync.Mutex
	calls        map[domain.ModelRequestID]*agentModelCall
}

type agentModelCall struct {
	logical      storage.ProviderLogicalRequest
	registration storage.RegisteredProvider
	price        providers.TokenPrice
	lastAttempt  providers.PhysicalAttempt
	hasAttempt   bool
	completed    bool
}

func newAgentModelAccounting(
	repositories *storage.Repositories,
	taskID domain.TaskID,
	runID domain.RunID,
) (*agentModelAccounting, error) {
	recorder, err := NewProviderAttemptRecorder(repositories)
	if err != nil {
		return nil, err
	}
	return &agentModelAccounting{
		repositories: repositories, taskID: taskID, runID: runID,
		attempts: recorder, calls: make(map[domain.ModelRequestID]*agentModelCall),
	}, nil
}

func (accounting *agentModelAccounting) BeginLogicalRequest(
	ctx context.Context,
	identity providers.RequestIdentity,
	price providers.TokenPrice,
) error {
	if accounting == nil || accounting.repositories == nil {
		return errors.New("agent model accounting is unavailable")
	}
	if err := providers.ValidateRequestIdentity(identity); err != nil {
		return err
	}
	registrationInput := storage.EnsureProviderRegistration{
		DisplayName: identity.Provider.Provider, ProviderType: identity.Provider.Adapter,
		AdapterName: identity.Provider.Adapter, AdapterVersion: identity.Provider.AdapterVersion,
		ProviderVersion:  identity.Provider.ProviderVersion,
		EndpointRedacted: identity.Provider.Provider + "/" + identity.Provider.Adapter,
		CapabilitiesJSON: `{"tools":true}`, ModelIdentifier: identity.Model.Model,
		ModelVersion: identity.Model.Revision,
	}
	registrationInput.Currency, registrationInput.Prices = providerPrices(price)
	registrationInput.PricingUnitVersion, registrationInput.PricingEffectiveAt, registrationInput.PricingSourceRedacted = price.UnitVersion, price.EffectiveAt, price.Source
	registration, err := accounting.repositories.EnsureProviderRegistration(ctx, registrationInput)
	if err != nil {
		return err
	}
	runID := accounting.runID
	pricingID := registration.PricingRevisionID
	logical, err := accounting.repositories.PlanProviderLogicalRequest(
		ctx, storage.PlanProviderLogicalRequest{
			ID: identity.ModelRequestID, TaskID: accounting.taskID, RunID: &runID,
			ProviderID:                      registration.ProviderID,
			ProviderConfigurationRevisionID: registration.ConfigurationRevisionID,
			AdapterName:                     identity.Provider.Adapter, AdapterVersion: identity.Provider.AdapterVersion,
			ProviderVersion: identity.Provider.ProviderVersion,
			ModelIdentifier: identity.Model.Model, ModelVersion: identity.Model.Revision,
			PricingRevisionID: &pricingID, RequestSHA256: identity.RequestHash,
			IdempotencyKey: "agent-model-request:" + identity.ModelRequestID.String(),
		})
	if err != nil {
		return err
	}
	logical, err = accounting.repositories.TransitionProviderLogicalRequest(
		ctx, storage.TransitionProviderLogicalRequest{
			ID: logical.ID, ExpectedRevision: logical.Revision,
			From:             storage.ProviderLogicalRequestPlanned,
			To:               storage.ProviderLogicalRequestInFlight,
			AccountingStatus: storage.ProviderAccountingUnknown,
		})
	if err != nil {
		return err
	}
	accounting.mu.Lock()
	defer accounting.mu.Unlock()
	if _, exists := accounting.calls[identity.ModelRequestID]; exists {
		return errors.New("agent model logical request was begun twice")
	}
	accounting.calls[identity.ModelRequestID] = &agentModelCall{
		logical: logical, registration: registration, price: price,
	}
	return nil
}

// RecordInvocationCapabilities durably attaches what this one invocation
// actually had -- tools approved or not, and the exact set when they were --
// to its already-planned logical request (R36-SPINE-011). It implements
// providers.InvocationCapabilityRecorder, the optional extension a model
// adapter calls right after BeginLogicalRequest succeeds; the durable record
// says what THIS call actually had, never what the adapter is generally
// capable of.
func (accounting *agentModelAccounting) RecordInvocationCapabilities(
	ctx context.Context,
	requestID domain.ModelRequestID,
	capabilities providers.InvocationCapabilities,
) error {
	if accounting == nil || accounting.repositories == nil {
		return errors.New("agent model accounting is unavailable")
	}
	if err := capabilities.Validate(); err != nil {
		return err
	}
	_, err := accounting.repositories.RecordProviderInvocationCapabilities(
		ctx, storage.RecordProviderInvocationCapabilities{
			LogicalRequestID:  requestID,
			ToolsApproved:     capabilities.ToolsApproved,
			ApprovedToolNames: capabilities.ApprovedToolNames,
		})
	return err
}

func (accounting *agentModelAccounting) PrepareProviderAttempt(
	ctx context.Context,
	attempt providers.PhysicalAttempt,
) error {
	accounting.mu.Lock()
	call := accounting.calls[attempt.Identity.ModelRequestID]
	accounting.mu.Unlock()
	if call == nil {
		return errors.New("provider attempt has no durable logical request")
	}
	if err := accounting.attempts.PrepareProviderAttempt(ctx, attempt); err != nil {
		return err
	}
	accounting.mu.Lock()
	call.lastAttempt = attempt
	call.hasAttempt = true
	accounting.mu.Unlock()
	return nil
}

func (accounting *agentModelAccounting) CompleteProviderAttempt(
	ctx context.Context,
	record providers.AttemptRecord,
) error {
	return accounting.attempts.CompleteProviderAttempt(ctx, record)
}

func (accounting *agentModelAccounting) CompleteLogicalRequest(
	ctx context.Context,
	completion providers.ModelCallCompletion,
) error {
	accounting.mu.Lock()
	call := accounting.calls[completion.Identity.ModelRequestID]
	if call == nil {
		accounting.mu.Unlock()
		return errors.New("model completion has no durable logical request")
	}
	if call.completed {
		accounting.mu.Unlock()
		return errors.New("model logical request was completed twice")
	}
	call.completed = true
	accounting.mu.Unlock()

	var settlementErr error
	if call.hasAttempt && (completion.Usage.Known || completion.Cost.Known) {
		settlementErr = accounting.appendFinalAccounting(ctx, call, completion)
	}
	if call.hasAttempt && completion.EvidenceRedacted != "" {
		sum := sha256.Sum256([]byte(completion.EvidenceRedacted))
		_, evidenceErr := accounting.repositories.AppendProviderAttemptEvidence(
			ctx, storage.AppendProviderAttemptEvidence{
				ID:        providerAttemptID(call.lastAttempt) + "-evidence-final",
				AttemptID: providerAttemptID(call.lastAttempt), Sequence: 1,
				Kind: "effect-observed", Final: true, ContentSHA256: hex.EncodeToString(sum[:]),
				SummaryRedacted: "redacted terminal model response observed",
				ByteCount:       int64(len(completion.EvidenceRedacted)),
			})
		settlementErr = errors.Join(settlementErr, evidenceErr)
	}
	summary, summaryErr := accounting.repositories.SummarizeProviderRequestAccounting(
		ctx, completion.Identity.ModelRequestID)
	status := storage.ProviderAccountingUnknown
	if summaryErr == nil {
		status = providerAccountingStatus(summary, providers.Usage{})
	}
	_, transitionErr := accounting.repositories.TransitionProviderLogicalRequest(
		ctx, storage.TransitionProviderLogicalRequest{
			ID: call.logical.ID, ExpectedRevision: call.logical.Revision,
			From: storage.ProviderLogicalRequestInFlight,
			To:   providerLogicalTerminalState(completion.Err), AccountingStatus: status,
		})
	return errors.Join(settlementErr, summaryErr, transitionErr)
}

func (accounting *agentModelAccounting) appendFinalAccounting(
	ctx context.Context,
	call *agentModelCall,
	completion providers.ModelCallCompletion,
) error {
	providerSpecific, err := providers.NormalizeProviderSpecificUsage(
		completion.Usage.ProviderSpecific)
	if err != nil {
		return err
	}
	durableSpecific := make(map[string]domain.TokenCount, len(providerSpecific))
	for kind, count := range providerSpecific {
		durableSpecific[kind] = domain.TokenCount(count)
	}
	pricingID := call.registration.PricingRevisionID
	var cost *storage.ExactMinorCost
	if completion.Usage.Known {
		cost, err = providerStorageCost(call.price, completion.Usage)
		if err != nil {
			return err
		}
	}
	provenance, _ := json.Marshal(map[string]any{
		"schema_version": 1, "source": "provider-final", "recorded_at": time.Now().UTC(),
	})
	_, err = accounting.repositories.AppendProviderAttemptAccounting(
		ctx, storage.AppendProviderAttemptAccounting{
			ID:        providerAttemptID(call.lastAttempt) + "-accounting-final",
			AttemptID: providerAttemptID(call.lastAttempt), Sequence: 2,
			Source: "provider-final",
			Usage: domain.TokenUsage{
				Known:            completion.Usage.Known,
				Input:            domain.TokenCount(completion.Usage.InputTokens),
				CachedInput:      domain.TokenCount(completion.Usage.CachedInputTokens),
				CacheWrite:       domain.TokenCount(completion.Usage.CacheWriteTokens),
				Output:           domain.TokenCount(completion.Usage.OutputTokens),
				Reasoning:        domain.TokenCount(completion.Usage.ReasoningTokens),
				ProviderSpecific: durableSpecific,
			},
			PricingRevisionID: &pricingID, Cost: cost, ProvenanceJSON: string(provenance),
		})
	if err != nil {
		return fmt.Errorf("persist terminal model accounting: %w", err)
	}
	return nil
}

func providerStorageCost(price providers.TokenPrice, usage providers.Usage) (*storage.ExactMinorCost, error) {
	parts := []struct {
		tokens int64
		price  providers.ExactAmount
	}{
		{usage.InputTokens, price.Input}, {usage.CachedInputTokens, price.CachedInput},
		{usage.CacheWriteTokens, price.CacheWrite}, {usage.OutputTokens, price.Output},
		{usage.ReasoningTokens, price.Reasoning},
	}
	providerSpecific, err := providers.NormalizeProviderSpecificUsage(usage.ProviderSpecific)
	if err != nil {
		return nil, err
	}
	for kind, tokens := range providerSpecific {
		parts = append(parts, struct {
			tokens int64
			price  providers.ExactAmount
		}{tokens, price.ProviderSpecific[kind]})
	}
	var currency domain.CurrencyCode
	total := new(big.Rat)
	for _, part := range parts {
		if part.tokens == 0 {
			continue
		}
		if !part.price.Known {
			return nil, nil
		}
		parsed, parseErr := domain.ParseCurrencyCode(part.price.Currency)
		if parseErr != nil {
			return nil, parseErr
		}
		if currency != "" && currency != parsed {
			return nil, errors.New("provider price currencies disagree")
		}
		currency = parsed
		total.Add(total, new(big.Rat).SetFrac(
			new(big.Int).Mul(new(big.Int).Mul(big.NewInt(part.tokens), big.NewInt(part.price.Numerator)), big.NewInt(100)),
			new(big.Int).Mul(big.NewInt(part.price.Denominator), big.NewInt(1_000_000)),
		))
	}
	if currency == "" {
		return nil, nil
	}
	if !total.Num().IsInt64() || !total.Denom().IsInt64() {
		return nil, errors.New("provider cost exceeds exact integer range")
	}
	return &storage.ExactMinorCost{
		Numerator: total.Num().Int64(), Denominator: total.Denom().Int64(), Currency: currency,
	}, nil
}
