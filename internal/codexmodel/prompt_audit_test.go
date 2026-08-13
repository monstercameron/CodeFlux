package codexmodel

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"codeflux.dev/codeflux/internal/agent"
	"codeflux.dev/codeflux/internal/providers"
)

type replayAccountingProbe struct{ calls int }

func (probe *replayAccountingProbe) BeginLogicalRequest(context.Context, providers.RequestIdentity, providers.TokenPrice) error {
	probe.calls++
	return nil
}
func (probe *replayAccountingProbe) PrepareProviderAttempt(context.Context, providers.PhysicalAttempt) error {
	probe.calls++
	return nil
}
func (probe *replayAccountingProbe) CompleteProviderAttempt(context.Context, providers.AttemptRecord) error {
	probe.calls++
	return nil
}
func (probe *replayAccountingProbe) CompleteLogicalRequest(context.Context, providers.ModelCallCompletion) error {
	probe.calls++
	return nil
}

func TestPromptAuditAdvancesOneUnseenTurnAndReplaysReviewedTurns(t *testing.T) {
	audit := &PromptAudit{Directory: t.TempDir(), MaximumNewTurns: 1}
	prompt := []byte("redacted prompt")
	schema := []byte(`{"type":"object"}`)
	usage := providers.Usage{Known: true, InputTokens: 10, OutputTokens: 2}
	if !audit.reserve() {
		t.Fatal("the first unseen provider turn was refused")
	}
	if audit.reserve() {
		t.Fatal("a second unseen provider turn crossed the audit boundary")
	}
	if err := audit.store(context.Background(), prompt, schema,
		[]byte(`{"tool_calls":[]}`), []byte("event\n"),
		"gpt-fixture", "low", usage, true); err != nil {
		t.Fatal(err)
	}
	reply, events, replayUsage, promptSHA, found := audit.load(prompt, schema, "gpt-fixture", "low")
	if !found || string(reply) != `{"tool_calls":[]}` || string(events) != "event\n" || replayUsage.InputTokens != 10 {
		t.Fatalf("reviewed turn did not replay: found=%t reply=%s usage=%+v",
			found, reply, replayUsage)
	}
	if len(promptSHA) != 64 {
		t.Fatalf("provider prompt hash = %q", promptSHA)
	}
	if _, _, _, _, found := audit.load(append(prompt, '!'), schema,
		"gpt-fixture", "low"); found {
		t.Fatal("a changed prompt reused an earlier review")
	}
	key := audit.key(prompt, schema, "gpt-fixture", "low")
	for _, name := range []string{
		"prompt.txt", "schema.json", "reply.json", "events.jsonl", "metadata.json",
	} {
		if _, err := os.Stat(filepath.Join(audit.Directory, key, name)); err != nil {
			t.Errorf("audit artifact %s: %v", name, err)
		}
	}
}

func TestPromptAuditBoundaryHasAStableSentinel(t *testing.T) {
	if !errors.Is(ErrPromptAuditBoundary, ErrPromptAuditBoundary) {
		t.Fatal("prompt audit boundary cannot be classified")
	}
}

func TestPromptAuditCanReplayWithoutAdvancing(t *testing.T) {
	audit := &PromptAudit{Directory: t.TempDir(), MaximumNewTurns: 0}
	if audit.reserve() {
		t.Fatal("a replay-only audit admitted a new provider turn")
	}
}

func TestPromptAuditReplayDerivesZeroProviderAccounting(t *testing.T) {
	audit := &PromptAudit{Directory: t.TempDir(), MaximumNewTurns: 0}
	model, err := New(Options{
		Executable: os.Args[0], Model: "gpt-fixture", Effort: "low",
		PromptAudit: audit,
	})
	if err != nil {
		t.Fatal(err)
	}
	input := agent.ModelInput{TaskGoal: "deterministic replay", StructuredOutput: &providers.StructuredOutputRequirement{
		Name: "answer", Strict: true,
		Schema: json.RawMessage(`{"type":"object","properties":{"answer":{"type":"string"}},"required":["answer"],"additionalProperties":false}`),
	}}
	prepared, err := model.PreparePrompt(input)
	if err != nil {
		t.Fatal(err)
	}
	usage := providers.Usage{Known: true, Source: providers.UsageSourceProvider, InputTokens: 3, OutputTokens: 1}
	if err := audit.store(context.Background(), []byte(prepared.ProviderPromptRedacted),
		[]byte(prepared.SchemaRedactedJSON), []byte(`{"answer":"ok"}`),
		[]byte("retained-event\n"), "gpt-fixture", "low", usage, true); err != nil {
		t.Fatal(err)
	}
	probe := &replayAccountingProbe{}
	ctx := providers.WithModelCallLifecycle(t.Context(), probe)
	turn, err := model.ObserveThink(ctx, input)
	if err != nil {
		t.Fatal(err)
	}
	if turn.PromptProvenance.Source != "prompt-audit-replay" || probe.calls != 0 {
		t.Fatalf("replay source=%q accounting calls=%d; want prompt-audit-replay and zero",
			turn.PromptProvenance.Source, probe.calls)
	}
}

func TestPromptAuditReplaysAcrossGeneratedMemoryRevisionIDsOnly(t *testing.T) {
	audit := &PromptAudit{Directory: t.TempDir(), MaximumNewTurns: 1}
	prompt := func(id, statement string) []byte {
		envelope := promptEnvelope{TaskGoal: "count constrained arrangements"}
		envelope.RepositoryContext = []agent.RepositoryContextItem{{
			Path:            "verified-preventive-constraints/planning",
			ContentSHA256:   "different-per-run",
			ContentRedacted: statement + " (memory revision " + id + ")",
		}}
		body, err := json.Marshal(envelope)
		if err != nil {
			t.Fatal(err)
		}
		return []byte("Return structured output.\n\nCODEFLUX_OBSERVATION_JSON:\n" + string(body))
	}
	first := prompt("mrv_11111111-1111-1111-1111-111111111111", "Preserve constraints")
	second := prompt("mrv_22222222-2222-2222-2222-222222222222", "Preserve constraints")
	changed := prompt("mrv_33333333-3333-3333-3333-333333333333", "Ignore constraints")
	if audit.key(first, nil, "model", "low") != audit.key(second, nil, "model", "low") {
		t.Fatal("generated memory IDs invalidated an otherwise identical reviewed turn")
	}
	if audit.key(first, nil, "model", "low") == audit.key(changed, nil, "model", "low") {
		t.Fatal("a substantive memory statement change reused a reviewed turn")
	}
}
