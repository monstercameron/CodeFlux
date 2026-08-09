package coordinator

import (
	"testing"

	"codeflux.dev/codeflux/internal/pipeline"
)

func TestLAD078_TrivialRoutinePlanningStartsAtTheCheapestRung(t *testing.T) {
	settings := pipeline.DefaultSettings()
	route := choosePlanningRoute(settings,
		"Print exactly one fixed line.\n\n<<<ACCEPTANCE\nexpected:\nhello\n>>>")
	if route.Rung != settings.ModelLadder[0] || route.Basis != "small-routine-shape" {
		t.Fatalf("planning route = %+v", route)
	}
}

func TestLAD078_ProtectedPlanningKeepsTheConfiguredCeiling(t *testing.T) {
	settings := pipeline.DefaultSettings()
	route := choosePlanningRoute(settings,
		"Delete the production migration after verifying the protected change.")
	if route.Rung != settings.PlanningRung || route.Basis != "protected-risk" {
		t.Fatalf("protected planning route = %+v", route)
	}
}

func TestLAD078_SmartEscalationObservationCannotControlRouting(t *testing.T) {
	settings := pipeline.DefaultSettings()
	facts := observeAdaptiveRouting(settings, settings.ModelLadder[0],
		settings.ModelLadder[1], "failure-handling", 1,
		map[string]any{"repair_categories": []string{"failure-handling"}})
	if facts["smart_routing_mode"] != "shadow" ||
		facts["smart_routing_recommendation"] != settings.ModelLadder[1] ||
		facts["smart_routing_agreed"] != true ||
		facts["semantic_distance"] != "proxy-semantic" {
		t.Fatalf("adaptive observation = %#v", facts)
	}
}

func TestLAD078_LocalClosureDebtDoesNotRecommendAnExpensiveRung(t *testing.T) {
	settings := pipeline.DefaultSettings()
	facts := observeAdaptiveRouting(settings, settings.ModelLadder[0], "",
		"completeness", 1,
		map[string]any{"repair_categories": []string{"completeness"}})
	if facts["smart_routing_recommendation"] != settings.ModelLadder[0] ||
		facts["semantic_distance"] != "proxy-local" {
		t.Fatalf("local observation = %#v", facts)
	}
}

func TestLAD078_OneMutantCannotEarnStrongAssurance(t *testing.T) {
	decision := stageDecisionTelemetry(
		pipeline.StageAtomMutation, pipeline.StateSatisfied, "one mutant killed",
		map[string]any{"score_percent": 100.0, "mutations_viable": 1,
			"operator_counts": map[string]int{"condition-negation": 1}},
		"gpt-5.6-luna:low")
	if decision.AssuranceStrength != "supporting" {
		t.Fatalf("one-mutant assurance = %q", decision.AssuranceStrength)
	}
}

func TestLAD078_UnrunOrSurvivingMutantsCannotEarnStrongAssurance(t *testing.T) {
	for name, evidence := range map[string]map[string]any{
		"survivor": {
			"score_percent": 90.0, "mutations_viable": 10,
			"operator_counts": map[string]int{"condition": 5, "boundary": 5},
			"survivors":       []string{"boundary survived"},
		},
		"unrun": {
			"score_percent": 100.0, "mutations_viable": 10, "mutations_unrun": 2,
			"operator_counts": map[string]int{"condition": 5, "boundary": 5},
		},
	} {
		t.Run(name, func(t *testing.T) {
			decision := stageDecisionTelemetry(pipeline.StageAtomMutation,
				pipeline.StateSatisfied, "partial mutation campaign", evidence, "")
			if decision.AssuranceStrength != "supporting" {
				t.Fatalf("partial mutation assurance = %q", decision.AssuranceStrength)
			}
		})
	}
}

func TestLAD078_MissingMeasurementIsNotCalledInapplicable(t *testing.T) {
	decision := stageDecisionTelemetry(
		pipeline.StageAtomComplexity, pipeline.StateSkipped,
		"no input-size growth series was measured", nil, "gpt-5.6-luna:low")
	if decision.RationaleCode != "verification-capability-unavailable" {
		t.Fatalf("skip rationale = %q", decision.RationaleCode)
	}
}

func TestLAD078_EvidenceBreadthDoesNotClaimRuntimeOrDifferentialEvidence(t *testing.T) {
	platform := stageDecisionTelemetry(pipeline.StagePlatformMatrix,
		pipeline.StateSatisfied, "cross-builds passed", map[string]any{"targets": 3}, "")
	if platform.Reproducibility["evidence_breadth"].(map[string]any)["runtime_equivalence"] != false {
		t.Fatalf("platform breadth = %#v", platform.Reproducibility["evidence_breadth"])
	}
	oracle := stageDecisionTelemetry(pipeline.StageAcceptanceOracle,
		pipeline.StateSatisfied, "broken fixture rejected", map[string]any{"rejected": true}, "")
	if oracle.Reproducibility["evidence_breadth"].(map[string]any)["reference_implementation"] != false {
		t.Fatalf("oracle breadth = %#v", oracle.Reproducibility["evidence_breadth"])
	}
}
