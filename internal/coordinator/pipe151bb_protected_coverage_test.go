package coordinator

import (
	"testing"

	"codeflux.dev/codeflux/internal/pipeline"
	"codeflux.dev/codeflux/internal/storage"
)

// --- PIPE-151bb: the protected profile becomes a number ---
//
// Rung 155 ended with 24 protected stages unestablished and the only place
// that fact lived was prose; two protected runs could not be compared
// quantitatively. These tests pin the coverage arithmetic and the rule that
// absence of a row is a gap, never a pass.

func TestPIPE151bb_CoverageCountsOnlySatisfiedAndAuthorizedSkips(t *testing.T) {
	records := []storage.PipelineStageRecord{
		{Stage: pipeline.StageThreatModel, State: pipeline.StateSatisfied},
		{Stage: pipeline.StageSecurityVerification, State: pipeline.StateNotImplemented},
		{Stage: pipeline.StageConcurrencyModel, State: pipeline.StateFailed},
		// A runtime skip with no declared-profile authority must not count.
		{Stage: pipeline.StageRegression, State: pipeline.StateSkipped,
			EvidenceJSON: `{}`},
		// A core stage must not leak into the protected figures.
		{Stage: pipeline.StageInstructions, State: pipeline.StateSatisfied},
	}
	coverage := protectedAssuranceCoverage(records)
	required := len(protectedProfileStages())
	if got := coverage["required_total"].(int); got != required {
		t.Fatalf("required_total = %d, want %d", got, required)
	}
	if got := coverage["established_required"].(int); got != 1 {
		t.Fatalf("established_required = %d, want 1 (only the satisfied threat model)", got)
	}
	if got := coverage["unrecorded"].(int); got != required-4 {
		t.Fatalf("unrecorded = %d, want %d: four protected stages carry rows",
			got, required-4)
	}
	if got := coverage["coverage"].(float64); got <= 0 || got >= 0.1 {
		t.Fatalf("coverage = %v, want 1/%d", got, required)
	}
	// The critical spine names its gaps: threat-model is established, the
	// other six critical gates are not.
	if got := coverage["critical_established"].(int); got != 1 {
		t.Fatalf("critical_established = %d, want 1", got)
	}
	missing := coverage["critical_missing"].([]string)
	if len(missing) != len(protectedAssuranceCriticalStages())-1 {
		t.Fatalf("critical_missing = %v", missing)
	}
	for _, name := range missing {
		if name == "" {
			t.Fatalf("a critical gate is missing its name: %v", missing)
		}
		if name == "threat-model" {
			t.Fatalf("the established threat model is listed missing: %v", missing)
		}
	}
}

func TestPIPE151bb_TheEvidenceBundleCarriesTheCoverage(t *testing.T) {
	// Source-walk: the bundle assembly must record the coverage under the
	// protected_assurance key, so the score cannot be quietly dropped when
	// the bundle is next reshaped.
	source := readCoordinatorSource(t, "agent_stage_delivery.go")
	if !containsSubstring(source, `evidence["protected_assurance"] = protectedAssuranceCoverage(recorded)`) {
		t.Fatal("assembleEvidence no longer records protected_assurance " +
			"coverage (PIPE-151bb); the protected profile is prose again")
	}
}

// --- PIPE-151b: the skip audit partitions core from protected ---

func TestPIPE151b_SkipAuditSeparatesCoreFromProtected(t *testing.T) {
	records := []storage.PipelineStageRecord{
		{Stage: pipeline.StageInstructions, Name: "instructions",
			State: pipeline.StateSatisfied},
		{Stage: pipeline.StageClarification, Name: "clarification",
			State: pipeline.StateNotImplemented},
		{Stage: pipeline.StageThreatModel, Name: "threat-model",
			State: pipeline.StateNotImplemented},
	}
	result, err := ComputeSkipAudit(records, pipeline.StageSkipAudit,
		pipeline.ProfileDefault)
	if err != nil {
		t.Fatal(err)
	}
	if result.CoreTotal != 2 || result.CoreEstablishedNothing != 1 {
		t.Fatalf("core = %d/%d, want 1 of 2 establishing nothing",
			result.CoreEstablishedNothing, result.CoreTotal)
	}
	if result.ProtectedRecorded != 1 || result.ProtectedEstablishedNothing != 1 {
		t.Fatalf("protected recorded = %d/%d, want 1 of 1 establishing nothing",
			result.ProtectedEstablishedNothing, result.ProtectedRecorded)
	}
	want := len(protectedProfileStages()) - 1
	if result.ProtectedUnrecorded != want {
		t.Fatalf("protected unrecorded = %d, want %d", result.ProtectedUnrecorded, want)
	}
	// The rendered detail states the protected partition, so "0
	// unimplemented" can never again be read as a whole-profile claim.
	detail := skipAuditDetail(result)
	if !containsSubstring(detail, "protected profile: 1 stage(s) recorded") ||
		!containsSubstring(detail, "not yet recorded") {
		t.Fatalf("detail does not state the protected partition: %s", detail)
	}
	evidence := skipAuditEvidence(result)
	if evidence["protected_unrecorded"].(int) != want ||
		evidence["core_total_stages"].(int) != 2 {
		t.Fatalf("evidence partition wrong: %v", evidence)
	}
}

// --- PIPE-151at: planning acceptance is three facts, not one ---

func TestPIPE151at_PlanningEvidenceSeparatesAdaptiveFromFallback(t *testing.T) {
	degraded := planningProfileEvidence(deterministicPlanningOutcome(planningRoute{
		ConfiguredRung: "gpt-5.6-sol:high",
	}, planningFallbackUnusable, "the planning model did not return the required structured decomposition"))
	if degraded["adaptive_plan_accepted"].(bool) ||
		!degraded["fallback_plan_accepted"].(bool) ||
		degraded["semantic_review_complete"].(bool) {
		t.Fatalf("a degraded fallback must read fallback-only: %v", degraded)
	}
	chosen := planningProfileEvidence(deterministicPlanningOutcome(planningRoute{},
		planningFallbackChosen, ""))
	if chosen["adaptive_plan_accepted"].(bool) ||
		chosen["fallback_plan_accepted"].(bool) ||
		chosen["semantic_review_complete"].(bool) {
		t.Fatalf("a deterministic plan by choice is neither adaptive nor degraded: %v", chosen)
	}
	reviewed := planningProfileEvidence(planningRoute{
		Accepted: true, SemanticCompleteness: "typed-reviewed",
	})
	if !reviewed["adaptive_plan_accepted"].(bool) ||
		reviewed["fallback_plan_accepted"].(bool) ||
		!reviewed["semantic_review_complete"].(bool) {
		t.Fatalf("a reviewed adaptive plan must read adaptive and reviewed: %v", reviewed)
	}
	unmeasured := planningProfileEvidence(planningRoute{
		Accepted: true, SemanticCompleteness: "unknown-not-measured",
	})
	if unmeasured["semantic_review_complete"].(bool) {
		t.Fatalf("an unmeasured plan must not claim semantic review: %v", unmeasured)
	}
}
