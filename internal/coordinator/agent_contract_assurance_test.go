package coordinator

import (
	"strings"
	"testing"

	"codeflux.dev/codeflux/internal/pipeline"
)

func TestDecisionTelemetryDoesNotPromoteIncompleteContracts(t *testing.T) {
	decision := stageDecisionTelemetry(pipeline.StageContracts,
		pipeline.StateSatisfied, "agreement held", map[string]any{
			"implementation_agreement_checked": true,
			"task_intent_consistency":          "not-checked",
			"semantic_completeness":            "not-checked",
			"declared_count":                   2,
			"undeclared_count":                 2,
		}, "terra-low")
	if decision.AssuranceStrength != "closure" {
		t.Fatalf("incomplete contract assurance = %q", decision.AssuranceStrength)
	}
	if decision.Claims[0] != "stage:contracts:implementation-agreement" {
		t.Fatalf("contract claim overstates its scope: %v", decision.Claims)
	}
	breadth := decision.Reproducibility["evidence_breadth"].(map[string]any)
	if breadth["semantic_completeness"] != "not-checked" {
		t.Fatalf("completeness qualification disappeared: %v", breadth)
	}
}

func TestContractRepairShowsTheExactAcceptedSchema(t *testing.T) {
	instruction := contractRepairInstruction(stageOutcome{
		Detail: "run has no source-declared semantic contract",
		Evidence: map[string]any{
			"required_undeclared": []string{"run"},
		},
	}, true)
	for _, required := range []string{
		"//codeflux:atom", "Purpose:", "Effects:",
		"Complexity and limits:", "Retrieval concepts:",
		"do not invent extra field labels",
	} {
		if !strings.Contains(instruction, required) {
			t.Fatalf("contract repair omitted %q:\n%s", required, instruction)
		}
	}
}
