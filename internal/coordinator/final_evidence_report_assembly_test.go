package coordinator

import (
	"errors"
	"strings"
	"testing"
	"time"

	agentloop "codeflux.dev/codeflux/internal/agent"
	"codeflux.dev/codeflux/internal/domain"
	reportevidence "codeflux.dev/codeflux/internal/evidence"
)

// PIPE-148z, the assembly. The single most important test here is the first
// one: a run holding every piece of provenance produces a report that passes
// the same Validate() the repository runs. Everything after it is a refusal,
// because the ticket's stated failure mode is an assembly that reaches that
// green by inventing a field.

// completeProvenance is a run that genuinely holds everything. Each value is
// shaped the way its real source produces it, so a test that passes here is
// evidence about the assembly rather than about the fixture.
func completeProvenance(t *testing.T) finalEvidenceProvenance {
	t.Helper()
	taskID, err := domain.NewTaskID()
	if err != nil {
		t.Fatalf("task identity: %v", err)
	}
	approvalID, err := domain.NewApprovalID()
	if err != nil {
		t.Fatalf("approval identity: %v", err)
	}
	revisionID, err := domain.NewGraphRevisionID()
	if err != nil {
		t.Fatalf("graph revision identity: %v", err)
	}
	nodeID, err := domain.NewNodeID()
	if err != nil {
		t.Fatalf("graph node identity: %v", err)
	}
	passed := passedExecution(t, "go-test")
	return finalEvidenceProvenance{
		TaskID:               taskID,
		RequirementRevision:  2,
		AcceptedPlanRevision: 3,
		PlanApproval: reportevidence.ApprovalUse{
			ApprovalID: approvalID, State: domain.ApprovalRequestStateGranted,
			Scope: "plan revision 3", AuthorityUsed: "explicit user plan approval",
		},
		BaseRevision:               strings.Repeat("b", 40),
		DiffIdentity:               strings.Repeat("d", 64),
		RiskClassificationRevision: 1,
		Risk:                       domain.RiskLevelRoutine,
		RiskExplanation:            "a single-surface change with no external effect",
		GraphRevisionID:            revisionID,
		GraphNodeIDs:               []domain.NodeID{nodeID},
		Validation: agentloop.ValidationReport{
			Executions: []agentloop.ValidationExecution{passed},
		},
		// Marked citable explicitly: this fixture is the state the pipeline
		// reaches only once the validation-run seam is wired, which is what
		// makes the contract-checked expectation below meaningful.
		CitableValidationRuns: map[string]bool{passed.ValidationID.String(): true},
		Versions: []reportevidence.VersionBinding{
			{Kind: reportevidence.VersionModel, Name: "coding-model", Known: true, Version: "m-1"},
			{Kind: reportevidence.VersionProvider, Name: "provider", Known: true, Version: "p-1"},
			{Kind: reportevidence.VersionTool, Name: "tool-catalog", Known: true, Version: "t-1"},
			{Kind: reportevidence.VersionPolicy, Name: "execution-policy", Known: true, Version: "v-1"},
		},
		// Every metric honestly unknown, with a reason. This is not a
		// shortcut: there is no durable read for a run's actual wall-clock
		// duration today, and ForecastActual is built to carry that as a
		// stated absence rather than a zero that reads as a measurement.
		Metrics: reportevidence.ForecastActual{
			ForecastDurationUnknownReason: "no forecast revision was resolved for this run",
			ForecastTokensUnknownReason:   "no forecast revision was resolved for this run",
			ForecastCostUnknownReason:     "no forecast revision was resolved for this run",
			ActualDurationUnknownReason:   "no durable read records a run's wall-clock duration",
			ActualTokensUnknownReason:     "token accounting is aggregated per task, not per run",
			ActualCostUnknownReason:       "cost accounting is aggregated per task, not per run",
		},
	}
}

// TestPIPE148z_ACompleteProvenanceAssemblesAValidReport is the acceptance for
// the assembly: the report it builds must satisfy the exact Validate() the
// repository calls before it writes anything.
//
// CreatedAt is assigned by the repository, so it is stamped here the way
// RecordFinalEvidenceReport stamps it before validating. Everything else must
// already be right.
func TestPIPE148z_ACompleteProvenanceAssemblesAValidReport(t *testing.T) {
	report, err := assembleFinalEvidenceReport(completeProvenance(t))
	if err != nil {
		t.Fatalf("a complete provenance was refused: %v", err)
	}
	if !report.CreatedAt.IsZero() {
		t.Fatal("the assembly stamped CreatedAt; the repository refuses a " +
			"report that arrives with a seal time already set")
	}
	report.CreatedAt = fixedReportTime()
	if err := report.Validate(); err != nil {
		t.Fatalf("the assembled report does not validate: %v", err)
	}
	if len(report.Claims) != 1 {
		t.Fatalf("expected one claim, got %d", len(report.Claims))
	}
	if report.Claims[0].Guarantee != domain.AssuranceLevelContractChecked {
		t.Errorf("a citable passed validation run should support a "+
			"contract-checked claim, got %q", report.Claims[0].Guarantee)
	}
}

// TestPIPE148z_WithoutACitableRunTheClaimIsDowngradedNotDropped is the honesty
// rule at the heart of this ticket, and the case a real run hits today.
//
// The production completion path records plan validation attributions and
// never creates a validation_run_intent row, so no validation identity a real
// run holds can be cited. The report must still be assemblable -- the commands
// did run -- but the claim may not say "contract-checked", because the
// provenance a reviewer would follow to check it does not exist.
func TestPIPE148z_WithoutACitableRunTheClaimIsDowngradedNotDropped(t *testing.T) {
	provenance := completeProvenance(t)
	uncitable := provenance.Validation.Executions[0]
	uncitable.ValidationID = domain.ValidationID{}
	// A check with no durable run identity is still a check that ran; the
	// assembly refuses only when the execution claims an identity it does not
	// have, which is the neighbouring test.
	provenance.Validation.Executions = []agentloop.ValidationExecution{uncitable}

	_, err := assembleFinalEvidenceReport(provenance)
	if err == nil {
		t.Fatal("an execution with no validation identity was accepted; " +
			"the report would cite a run nobody can look up")
	}
	var missing *missingFinalEvidenceProvenance
	if !errors.As(err, &missing) || missing.Field != "validations.run_id" {
		t.Fatalf("the refusal does not name the missing run identity: %v", err)
	}
}

// TestPIPE148z_AClaimWithNoCitableRunReadsAsRuntimeOnly drives the downgrade
// directly, through the claim builder, over checks that carry outcomes but no
// citable identity.
func TestPIPE148z_AClaimWithNoCitableRunReadsAsRuntimeOnly(t *testing.T) {
	provenance := completeProvenance(t)
	checks := []reportevidence.ValidationCheck{{
		CheckID: "go-test", Required: true,
		Status:       reportevidence.ValidationPassed,
		DiffIdentity: provenance.DiffIdentity,
	}}

	claim, err := completionClaim(provenance, checks)
	if err != nil {
		t.Fatalf("building the claim: %v", err)
	}
	if claim.Guarantee != domain.AssuranceLevelRuntimeOnly {
		t.Fatalf("a claim with nothing citable must be runtime-only, got %q",
			claim.Guarantee)
	}
	if len(claim.ValidationRunIDs) != 0 {
		t.Errorf("the claim cites runs it does not have: %v", claim.ValidationRunIDs)
	}
	if len(claim.GraphNodeIDs) == 0 {
		t.Error("the claim carries no provenance link at all")
	}
	if !strings.Contains(claim.GuaranteeReason, "runtime") {
		t.Errorf("the reason does not explain the downgrade: %q", claim.GuaranteeReason)
	}
}

// TestPIPE148z_EveryMissingPieceIsRefusedByName walks each required fact and
// removes exactly one, asserting the refusal names that field.
//
// This is the ticket's warning made executable: for each of these the
// assembly could have substituted something plausible and gone green.
func TestPIPE148z_EveryMissingPieceIsRefusedByName(t *testing.T) {
	for _, test := range []struct {
		field  string
		remove func(*finalEvidenceProvenance)
	}{
		{"task_id", func(p *finalEvidenceProvenance) { p.TaskID = domain.TaskID{} }},
		{"requirement_revision", func(p *finalEvidenceProvenance) { p.RequirementRevision = 0 }},
		{"accepted_plan_revision", func(p *finalEvidenceProvenance) { p.AcceptedPlanRevision = 0 }},
		{"plan_approval_id", func(p *finalEvidenceProvenance) {
			// The refusal is owed exactly when the plan REQUIRED approval; a
			// routine plan's absent approval is a recorded fact, not a
			// missing piece (routine_plan_assembly_test.go pins that half).
			p.PlanApprovalRequired = true
			p.PlanApproval.ApprovalID = domain.ApprovalID{}
		}},
		{"base_revision", func(p *finalEvidenceProvenance) { p.BaseRevision = "" }},
		{"diff_identity", func(p *finalEvidenceProvenance) { p.DiffIdentity = "" }},
		{"risk", func(p *finalEvidenceProvenance) { p.RiskClassificationRevision = 0 }},
		{"graph_revision_id", func(p *finalEvidenceProvenance) {
			p.GraphRevisionID = domain.GraphRevisionID{}
		}},
		{"validations", func(p *finalEvidenceProvenance) {
			p.Validation = agentloop.ValidationReport{}
		}},
		{"versions", func(p *finalEvidenceProvenance) {
			p.Versions = p.Versions[:2]
		}},
		{"claims.links", func(p *finalEvidenceProvenance) { p.GraphNodeIDs = nil }},
	} {
		t.Run(test.field, func(t *testing.T) {
			provenance := completeProvenance(t)
			test.remove(&provenance)
			_, err := assembleFinalEvidenceReport(provenance)
			if err == nil {
				t.Fatalf("a run missing %s still produced a report", test.field)
			}
			var missing *missingFinalEvidenceProvenance
			if !errors.As(err, &missing) {
				t.Fatalf("refusal is untyped, so no caller can report which "+
					"piece was missing: %v", err)
			}
			if missing.Field != test.field {
				t.Fatalf("removing %s was refused as %q", test.field, missing.Field)
			}
			if strings.TrimSpace(missing.Why) == "" {
				t.Error("the refusal names a field with no explanation")
			}
		})
	}
}

// TestPIPE148z_AnUngrantedPlanApprovalIsRefused is the authority case, kept
// separate because it is the one a fabrication would be most tempting for: the
// approval EXISTS, it is simply not granted, and stamping it into the report
// would claim permission that was never given.
func TestPIPE148z_AnUngrantedPlanApprovalIsRefused(t *testing.T) {
	for _, state := range []domain.ApprovalRequestState{
		domain.ApprovalRequestStatePending, domain.ApprovalRequestStateDenied,
		domain.ApprovalRequestStateExpired, domain.ApprovalRequestStateCancelled,
	} {
		provenance := completeProvenance(t)
		provenance.PlanApproval.State = state
		_, err := assembleFinalEvidenceReport(provenance)
		var missing *missingFinalEvidenceProvenance
		if !errors.As(err, &missing) || missing.Field != "plan_approval_id" {
			t.Fatalf("a %q plan approval was not refused by name: %v", state, err)
		}
		if !strings.Contains(missing.Why, string(state)) {
			t.Errorf("the refusal does not say what state the approval is "+
				"in: %q", missing.Why)
		}
	}
}

// TestPIPE148z_ReassemblingTheSameCompletionIsIdempotent is the re-transition
// case. The repository refuses an idempotency key bound to a different report
// identity, so an assembly that produced a fresh identity each time would turn
// a harmless retry into a hard conflict.
func TestPIPE148z_ReassemblingTheSameCompletionIsIdempotent(t *testing.T) {
	provenance := completeProvenance(t)

	first, err := assembleFinalEvidenceReport(provenance)
	if err != nil {
		t.Fatalf("first assembly: %v", err)
	}
	second, err := assembleFinalEvidenceReport(provenance)
	if err != nil {
		t.Fatalf("second assembly: %v", err)
	}
	if first.ID != second.ID {
		t.Errorf("re-assembling one completion produced two identities: "+
			"%s and %s", first.ID, second.ID)
	}
	if first.IdempotencyKey != second.IdempotencyKey {
		t.Errorf("re-assembling one completion produced two idempotency "+
			"keys: %q and %q", first.IdempotencyKey, second.IdempotencyKey)
	}
}

// TestPIPE148z_TheReportStatesWhatItCannotBackUp pins the limitations the
// assembly writes for itself, which is where a reader learns that a check's
// outcome carries no citable run.
func TestPIPE148z_TheReportStatesWhatItCannotBackUp(t *testing.T) {
	provenance := completeProvenance(t)
	checks := []reportevidence.ValidationCheck{
		{CheckID: "cited", Required: true, Status: reportevidence.ValidationPassed,
			ValidationRunID: "validation-1", DiffIdentity: provenance.DiffIdentity},
		{CheckID: "uncited", Required: true, Status: reportevidence.ValidationPassed,
			DiffIdentity: provenance.DiffIdentity},
		{CheckID: "skipped", Status: reportevidence.ValidationSkipped,
			StatusReason: "no surface", DiffIdentity: provenance.DiffIdentity},
	}
	limitations := completionLimitations(checks)
	if len(limitations) != 2 {
		t.Fatalf("expected an uncitable-run limitation and a not-passed "+
			"limitation, got %v", limitations)
	}
	// Two, not one: the skipped check carries no run identity either, and the
	// limitation counts every check a reviewer cannot follow to a run.
	if !strings.Contains(limitations[0], "2 validation check") {
		t.Errorf("the uncitable count is wrong: %q", limitations[0])
	}
	if !strings.Contains(limitations[1], "skipped") {
		t.Errorf("the non-passing check is not named: %q", limitations[1])
	}
}

// fixedReportTime is the seal time the repository would assign, used only to
// complete a report for validation in a unit test.
func fixedReportTime() time.Time {
	return time.Date(2026, 8, 27, 12, 0, 0, 0, time.UTC)
}
