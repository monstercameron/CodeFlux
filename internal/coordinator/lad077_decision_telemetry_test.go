package coordinator

import (
	"testing"

	"codeflux.dev/codeflux/internal/pipeline"
)

func TestLAD077_StageEvidenceDoesNotPromoteCoverageIntoSemanticProof(t *testing.T) {
	coverage := stageDecisionTelemetry(
		pipeline.StagePathCoverage, pipeline.StateSatisfied,
		"all changed lines execute", map[string]any{"coverage": 1.0},
		"gpt-5.6-terra:low")
	property := stageDecisionTelemetry(
		pipeline.StageAtomPropertyTests, pipeline.StateSatisfied,
		"generated properties held", map[string]any{"cases": 1000},
		"gpt-5.6-terra:low")
	if coverage.AssuranceStrength != "closure" {
		t.Fatalf("coverage strength = %q, want closure", coverage.AssuranceStrength)
	}
	if property.AssuranceStrength != "closure" || property.VerificationMethod != "test-structure" {
		t.Fatalf("property decision = %+v, want test-structure closure", property)
	}
	if coverage.CandidateModel != "gpt-5.6-terra:low" {
		t.Fatalf("candidate model = %q", coverage.CandidateModel)
	}
}

func TestLAD077_SkipsRetainNoAssuranceAndAReason(t *testing.T) {
	decision := stageDecisionTelemetry(
		pipeline.StageAtomComplexity, pipeline.StateSkipped,
		"no input-size growth series was measured", nil, "gpt-5.6-luna:low")
	if decision.VerificationMethod != "not-applicable" || decision.AssuranceStrength != "none" ||
		decision.RationaleCode != "verification-capability-unavailable" || decision.RationaleRedacted == "" {
		t.Fatalf("skip decision = %+v", decision)
	}
}

func TestLAD077_OracleDiscriminationIsNotMisreportedAsDifferentialEvidence(t *testing.T) {
	decision := stageDecisionTelemetry(
		pipeline.StageAcceptanceOracle, pipeline.StateSatisfied,
		"the oracle rejected a broken fixture", map[string]any{"rejected": true},
		"gpt-5.6-sol:low")
	if decision.VerificationMethod != "oracle-discrimination" ||
		decision.AssuranceStrength != "supporting" || decision.Independence != "independent" {
		t.Fatalf("oracle decision = %+v", decision)
	}
}

func TestLAD077_EmptyGreenEvidenceCannotClaimAssurance(t *testing.T) {
	decision := stageDecisionTelemetry(
		pipeline.StageAtomPropertyTests, pipeline.StateSatisfied,
		"the command returned zero", nil, "gpt-5.6-luna:low")
	if decision.AssuranceStrength != "none" ||
		decision.RationaleCode != "gate-held-no-structured-facts" {
		t.Fatalf("empty green decision = %+v", decision)
	}
}

func TestLAD077_MutationStrengthTracksTheMeasuredScore(t *testing.T) {
	moderate := stageDecisionTelemetry(
		pipeline.StageAtomMutation, pipeline.StateSatisfied, "threshold held",
		map[string]any{"score_percent": 55.0}, "gpt-5.6-terra:low")
	strong := stageDecisionTelemetry(
		pipeline.StageAtomMutation, pipeline.StateSatisfied, "high score held",
		map[string]any{"score_percent": 90.0, "mutations_viable": 8,
			"operator_counts": map[string]int{"condition-negation": 4, "return-zero": 4}},
		"gpt-5.6-terra:low")
	if moderate.AssuranceStrength != "supporting" || strong.AssuranceStrength != "strong" {
		t.Fatalf("mutation strengths = %q, %q", moderate.AssuranceStrength, strong.AssuranceStrength)
	}
}

func TestLAD077_DurableObligationIDsBecomeCoverageClaims(t *testing.T) {
	decision := stageDecisionTelemetry(
		pipeline.StageMoleculeVerification, pipeline.StateSatisfied, "obligation discharged",
		map[string]any{"discharged": []string{"obl_parser_composition"}},
		"gpt-5.6-sol:low")
	if len(decision.Claims) != 2 || decision.Claims[1] != "discharged:obl_parser_composition" {
		t.Fatalf("claims = %#v", decision.Claims)
	}
}

func TestLAD077_RepairFrontierRetainsStructuredOutstandingCategories(t *testing.T) {
	facts := (outstanding{
		gate: "failure-handling", blockingCategories: 3, owedCases: 2,
		askedForDocumentation: true, askedForMutation: true,
	}).progressFacts()
	categories, ok := facts["repair_categories"].([]string)
	if !ok || len(categories) != 3 || facts["blocking_categories"] != 3 ||
		facts["owed_cases"] != 2 {
		t.Fatalf("repair facts = %#v", facts)
	}
}

func TestLAD077_RecallRefusalsCarryPerCandidateTaxonomy(t *testing.T) {
	flight := memoryPreflight{
		candidates: 2,
		rejected: []rejectedMemory{
			{name: "parser", code: "semantic-domain-mismatch", reason: "wrong domain"},
			{name: "matcher", code: "implementation-binding-missing", reason: "no exact source"},
		},
	}
	evidence := flight.evidence()
	taxonomy, ok := evidence["refusal_taxonomy"].(map[string]int)
	if !ok || taxonomy["semantic-domain-mismatch"] != 1 ||
		taxonomy["implementation-binding-missing"] != 1 {
		t.Fatalf("refusal taxonomy = %#v", evidence["refusal_taxonomy"])
	}
	refused, ok := evidence["refused"].([]map[string]string)
	if !ok || len(refused) != 2 || refused[0]["reason"] == "" {
		t.Fatalf("per-candidate refusals = %#v", evidence["refused"])
	}
}
