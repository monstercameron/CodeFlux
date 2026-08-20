package storage

import (
	"fmt"
	"strings"
	"testing"

	"codeflux.dev/codeflux/internal/domain"
)

// MEM-037. Shadow verdicts are recorded with everything a replay needs, a
// shadow run changes no eligibility outcome, and the deterministic result is
// stored alongside for comparison.

type modelGateFixture struct {
	repositories *Repositories
	projectID    domain.ProjectID
}

func newModelGateFixture(t *testing.T, seed int) *modelGateFixture {
	t.Helper()
	repositories := openTestRepositories(t)
	projectID := testProjectID(t, seed)
	repositoryID := testRepositoryID(t, seed+1)
	mustCreateProjectRepository(t, repositories, projectID, repositoryID)
	return &modelGateFixture{repositories: repositories, projectID: projectID}
}

func (fixture *modelGateFixture) verdict(id string, kept, deterministic []string) RecordModelGateVerdict {
	return RecordModelGateVerdict{
		ID: id, ProjectID: fixture.projectID, GateName: "memory-discovery-proposal",
		Direction: GateProposal, Mode: "shadow",
		ModelID: "gpt-5.6-terra", ModelVersion: "2026-08-01",
		PromptTemplateID: "memory-discovery-proposal", PromptTemplateVersion: "v1",
		PromptSHA256: strings.Repeat("a", 64), InputSHA256: strings.Repeat("b", 64),
		Verdict: kept, DeterministicResult: deterministic,
	}
}

// TestRecordModelGateVerdict_RecordsEverythingAReplayNeeds.
func TestRecordModelGateVerdict_RecordsEverythingAReplayNeeds(t *testing.T) {
	ctx := t.Context()
	fixture := newModelGateFixture(t, 11800)
	if err := fixture.repositories.RecordModelGateVerdict(ctx,
		fixture.verdict("v1", []string{"a", "b"}, []string{"a", "b"})); err != nil {
		t.Fatal(err)
	}
	var modelID, promptSHA, inputSHA, deterministic string
	if err := fixture.repositories.database.sql.QueryRowContext(ctx,
		`SELECT model_id, prompt_sha256, input_sha256, deterministic_result_sha256
		 FROM memory_model_gate_verdicts WHERE id = 'v1'`,
	).Scan(&modelID, &promptSHA, &inputSHA, &deterministic); err != nil {
		t.Fatal(err)
	}
	switch {
	case modelID == "":
		t.Fatal("no model recorded")
	case promptSHA == "":
		t.Fatal("no prompt digest recorded, so the verdict cannot be replayed against the text that produced it")
	case inputSHA == "":
		t.Fatal("no input digest recorded")
	case deterministic == "":
		t.Fatal("no deterministic result recorded, so there is nothing to compare the verdict against")
	}
}

// TestRecordModelGateVerdict_AShadowVerdictMustCarryTheComparison.
//
// A shadow verdict without it records what the model said and nothing to
// compare it against, which is the one thing shadow mode exists to produce.
func TestRecordModelGateVerdict_AShadowVerdictMustCarryTheComparison(t *testing.T) {
	fixture := newModelGateFixture(t, 11810)
	input := fixture.verdict("v1", []string{"a"}, nil)
	if err := fixture.repositories.RecordModelGateVerdict(t.Context(), input); err == nil {
		t.Fatal("a shadow verdict with no deterministic result was recorded")
	}
	// The trigger says the same thing to raw SQL.
	_, err := fixture.repositories.database.sql.ExecContext(t.Context(),
		`INSERT INTO memory_model_gate_verdicts
		 (id, project_id, gate_name, direction, mode, model_id, model_version,
		  prompt_template_id, prompt_template_version, prompt_sha256, input_sha256,
		  verdict_json, abstained, abstain_reason, deterministic_result_sha256,
		  cost_micros, recorded_at_unix_micros)
		 VALUES ('raw', ?, 'g', 'proposal', 'shadow', 'm', 'v', 't', 'v1', ?, ?, '[]', 0, NULL, NULL, 0, 1)`,
		fixture.projectID, strings.Repeat("a", 64), strings.Repeat("b", 64))
	if err == nil {
		t.Fatal("raw SQL recorded a shadow verdict with nothing to compare it against")
	}
}

// TestRecordModelGateVerdict_AnAbstentionNamesItsReason.
func TestRecordModelGateVerdict_AnAbstentionNamesItsReason(t *testing.T) {
	fixture := newModelGateFixture(t, 11820)
	abstained := fixture.verdict("v1", nil, []string{"a"})
	abstained.Abstained = true
	if err := fixture.repositories.RecordModelGateVerdict(t.Context(), abstained); err == nil {
		t.Fatal("an abstention with no reason was recorded")
	}
	deciding := fixture.verdict("v2", []string{"a"}, []string{"a"})
	deciding.AbstainReason = "why would a deciding gate say this"
	if err := fixture.repositories.RecordModelGateVerdict(t.Context(), deciding); err == nil {
		t.Fatal("a deciding gate claimed an abstain reason")
	}
}

// TestCompareModelGateShadowVerdicts_CountsAgreementAgainstDecisions.
//
// Abstentions are neither a match nor a miss -- they resolve to the
// deterministic default -- so folding them into either would make the rate a
// different number.
func TestCompareModelGateShadowVerdicts_CountsAgreementAgainstDecisions(t *testing.T) {
	ctx := t.Context()
	fixture := newModelGateFixture(t, 11830)
	for index := 0; index < 20; index++ {
		kept := []string{"a", "b"}
		if index%4 == 0 {
			kept = []string{"a"}
		}
		if err := fixture.repositories.RecordModelGateVerdict(ctx,
			fixture.verdict(fmt.Sprintf("v%d", index), kept, []string{"a", "b"})); err != nil {
			t.Fatal(err)
		}
	}
	abstained := fixture.verdict("abstain", nil, []string{"a", "b"})
	abstained.Abstained = true
	abstained.AbstainReason = "the candidates are indistinguishable"
	if err := fixture.repositories.RecordModelGateVerdict(ctx, abstained); err != nil {
		t.Fatal(err)
	}

	comparison, err := fixture.repositories.CompareModelGateShadowVerdicts(
		ctx, fixture.projectID, "memory-discovery-proposal")
	if err != nil {
		t.Fatal(err)
	}
	if comparison.Verdicts != 21 || comparison.Abstentions != 1 {
		t.Fatalf("comparison = %#v, want 21 verdicts of which one abstained", comparison)
	}
	if comparison.Agreements != 15 {
		t.Fatalf("agreements = %d, want the fifteen that matched the deterministic result", comparison.Agreements)
	}
	if got := comparison.AgreementPercent(); got != 75 {
		t.Fatalf("agreement = %d%%, want 15 of the 20 decided", got)
	}
}

// TestModelGateShadowComparison_AnUnmeasuredRateIsNotZero.
//
// Minus one rather than zero: an unmeasured rate read as zero would report a
// gate nobody has run as one that always disagrees.
func TestModelGateShadowComparison_AnUnmeasuredRateIsNotZero(t *testing.T) {
	thin := ModelGateShadowComparison{Verdicts: 3, Agreements: 0}
	if thin.AgreementPercent() != -1 {
		t.Fatalf("agreement = %d, want -1 for an unmeasured gate", thin.AgreementPercent())
	}
	allAbstained := ModelGateShadowComparison{Verdicts: 50, Abstentions: 50}
	if allAbstained.AgreementPercent() != -1 {
		t.Fatalf("agreement = %d, want -1 when nothing was decided", allAbstained.AgreementPercent())
	}
}

// TestModelGateResultDigest_IsOrderIndependent: a subtractive gate's answer is
// a SET, and an order-sensitive digest would report disagreement between
// identical answers.
func TestModelGateResultDigest_IsOrderIndependent(t *testing.T) {
	if ModelGateResultDigest([]string{"a", "b"}) != ModelGateResultDigest([]string{"b", "a"}) {
		t.Fatal("the same set in two orders produced two digests")
	}
	if ModelGateResultDigest([]string{"a"}) == ModelGateResultDigest([]string{"a", "b"}) {
		t.Fatal("a subset shares the whole set's digest")
	}
}

// TestRecordModelGateVerdict_IsImmutable: a verdict that could be edited is a
// measurement nobody can trust.
func TestRecordModelGateVerdict_IsImmutable(t *testing.T) {
	ctx := t.Context()
	fixture := newModelGateFixture(t, 11840)
	if err := fixture.repositories.RecordModelGateVerdict(ctx,
		fixture.verdict("v1", []string{"a"}, []string{"a"})); err != nil {
		t.Fatal(err)
	}
	if _, err := fixture.repositories.database.sql.ExecContext(ctx,
		`UPDATE memory_model_gate_verdicts SET verdict_json = '["b"]'`); err == nil {
		t.Fatal("a recorded verdict was rewritten")
	}
	if _, err := fixture.repositories.database.sql.ExecContext(ctx,
		`DELETE FROM memory_model_gate_verdicts`); err == nil {
		t.Fatal("a recorded verdict was deleted")
	}
}
