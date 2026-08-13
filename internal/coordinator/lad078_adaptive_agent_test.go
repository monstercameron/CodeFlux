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

func TestLAD078_CompactGrammarAndCanonicalizationStartsAtTerra(t *testing.T) {
	settings := pipeline.DefaultSettings()
	route := choosePlanningRoute(settings,
		"Write a handwritten parser for JSON and emit canonical JSON with ascending object keys.\n\n<<<ACCEPTANCE\nexpected:\n{}\n>>>")
	if route.Rung != settings.ModelLadder[1] || route.Basis != "moderate-routine-shape" {
		t.Fatalf("compact parser route = %+v", route)
	}
	if route.DifficultyScore < 4 {
		t.Fatalf("compact parser difficulty = %d, want at least 4", route.DifficultyScore)
	}
}

func TestLAD078_RepeatedParserSynonymsDoNotManufactureSolSpend(t *testing.T) {
	settings := pipeline.DefaultSettings()
	route := choosePlanningRoute(settings,
		"Build a handwritten parser, recursive descent parser, lexer, tokenizer, and grammar in one small package.")
	if route.Rung != settings.ModelLadder[1] {
		t.Fatalf("one grammar category routed above Terra: %+v", route)
	}
}

func TestLAD078_ExactRationalLinearAlgebraStartsAtTerra(t *testing.T) {
	settings := pipeline.DefaultSettings()
	route := choosePlanningRoute(settings,
		"Solve a linear system exactly from integer coefficients without floating point.")
	if route.Rung != settings.ModelLadder[1] || route.Basis != "moderate-routine-shape" {
		t.Fatalf("exact linear algebra route = %+v", route)
	}
}

func TestLAD078_ExactArithmeticSynonymsDoNotManufactureSolSpend(t *testing.T) {
	settings := pipeline.DefaultSettings()
	route := choosePlanningRoute(settings,
		"Use exact rational arithmetic, Gaussian elimination, linear equations, fractions, and no floating point.")
	if route.Rung != settings.ModelLadder[1] {
		t.Fatalf("one exact-arithmetic category routed above Terra: %+v", route)
	}
}

func TestLAD078_BindingAndTermRewritingStartsAtTerra(t *testing.T) {
	settings := pipeline.DefaultSettings()
	route := choosePlanningRoute(settings,
		"Parse lambda calculus notation and normalize it with capture-avoiding beta reduction.")
	if route.Rung != settings.ModelLadder[1] || route.Basis != "moderate-routine-shape" {
		t.Fatalf("binding-aware term rewriting route = %+v", route)
	}
}

func TestLAD078_BindingSynonymsDoNotManufactureSolSpend(t *testing.T) {
	settings := pipeline.DefaultSettings()
	route := choosePlanningRoute(settings,
		"Implement lambda calculus term rewriting, capture avoiding substitution, alpha equivalence, bound variables, and beta reduction.")
	if route.Rung != settings.ModelLadder[1] {
		t.Fatalf("one binding/rewriting category routed above Terra: %+v", route)
	}
}

func TestLAD078_ConstraintSearchStartsAtTerra(t *testing.T) {
	settings := pipeline.DefaultSettings()
	route := choosePlanningRoute(settings,
		"Read a boolean formula in conjunctive normal form and decide whether any assignment satisfies it.")
	if route.Rung != settings.ModelLadder[1] || route.Basis != "moderate-routine-shape" {
		t.Fatalf("constraint-search route = %+v", route)
	}
}

func TestLAD078_ConstraintSearchSynonymsDoNotManufactureSolSpend(t *testing.T) {
	settings := pipeline.DefaultSettings()
	route := choosePlanningRoute(settings,
		"Implement a SAT solver for a CNF formula using DPLL and backtracking search for constraint satisfaction.")
	if route.Rung != settings.ModelLadder[1] {
		t.Fatalf("one constraint-search category routed above Terra: %+v", route)
	}
}

func TestLAD078_ConstrainedArrangementShapeStartsAtTerra(t *testing.T) {
	settings := pipeline.DefaultSettings()
	for _, requirement := range []string{
		"Write a command-line program that counts the arrangements of N queens on an N by N board with no two attacking each other.",
		"Count placements of tokens where no two tokens may share a row, column, or diagonal.",
		"How many ways can K rooks occupy distinct ranks and files?",
		"Return the number of ways to schedule jobs with mutually exclusive resources.",
		"Count graph colorings where adjacent vertices have different colors.",
	} {
		route := choosePlanningRoute(settings, requirement)
		if route.DifficultyScore < 4 || route.Rung != settings.ModelLadder[1] ||
			implementationStartingRung(settings, route) != settings.ModelLadder[1] {
			t.Fatalf("%q routed as %+v", requirement, route)
		}
	}
	route := choosePlanningRoute(settings, "Count the lines in a small text file.")
	if route.DifficultyScore >= 4 || route.Rung != settings.ModelLadder[0] {
		t.Fatalf("simple count was mistaken for constrained search: %+v", route)
	}
}

func TestLAD078_LanguageEvaluatorWordingStartsAtTerra(t *testing.T) {
	settings := pipeline.DefaultSettings()
	requirement := "Read a Lisp-like program, evaluate integer literals and the special forms define, if, and lambda, and support recursion."
	route := choosePlanningRoute(settings, requirement)
	if route.Rung != settings.ModelLadder[1] || route.Basis != "moderate-routine-shape" {
		t.Fatalf("language evaluator route = %+v", route)
	}
}

func TestLAD078_LanguageEvaluatorSynonymsDoNotManufactureSolSpend(t *testing.T) {
	settings := pipeline.DefaultSettings()
	route := choosePlanningRoute(settings,
		"Build a Lisp-like language evaluator with special forms, lexical environments, and a Scheme interpreter design.")
	if route.Rung != settings.ModelLadder[1] {
		t.Fatalf("one language-evaluator category routed above Terra: %+v", route)
	}
}

func TestLAD078_AutomataConstructionStartsAtTerra(t *testing.T) {
	settings := pipeline.DefaultSettings()
	route := choosePlanningRoute(settings,
		"Compile a regular expression into a nondeterministic automaton and then a deterministic one by subset construction.")
	if route.Rung != settings.ModelLadder[1] || route.Basis != "moderate-routine-shape" {
		t.Fatalf("automata construction route = %+v", route)
	}
}

func TestLAD078_AutomataSynonymsDoNotManufactureSolSpend(t *testing.T) {
	settings := pipeline.DefaultSettings()
	route := choosePlanningRoute(settings,
		"Use Thompson construction, epsilon closure, an NFA, a DFA, finite automata, and subset construction.")
	if route.Rung != settings.ModelLadder[1] {
		t.Fatalf("one automata category routed above Terra: %+v", route)
	}
}

func TestLAD078_PersistentStateHistoryStartsAtTerra(t *testing.T) {
	settings := pipeline.DefaultSettings()
	route := choosePlanningRoute(settings,
		"Maintain a persistent immutable map: every set creates a version, and get reads a key from any earlier version without changing it.")
	if route.Rung != settings.ModelLadder[1] || route.Basis != "moderate-routine-shape" {
		t.Fatalf("persistent state-history route = %+v", route)
	}
	if route.DifficultyScore < 4 {
		t.Fatalf("persistent state-history difficulty = %d, want at least 4", route.DifficultyScore)
	}
}

func TestLAD078_PersistentPlanningFloorCarriesIntoImplementation(t *testing.T) {
	settings := pipeline.DefaultSettings()
	route := choosePlanningRoute(settings,
		"maintain a persistent immutable map and preserve every earlier version")
	if route.Rung == settings.FirstRung() {
		t.Fatalf("fixture did not establish a semantic planning floor: %+v", route)
	}
	if got := implementationStartingRung(settings, route); got != route.Rung {
		t.Fatalf("implementation starts on %q, want planning floor %q", got, route.Rung)
	}
	tracker := newConvergenceAt(settings, route.Rung)
	if tracker.currentModel() != route.Rung {
		t.Fatalf("convergence starts on %q, want %q", tracker.currentModel(), route.Rung)
	}
}

func TestLAD078_PersistentStateSynonymsDoNotManufactureSolSpend(t *testing.T) {
	settings := pipeline.DefaultSettings()
	route := choosePlanningRoute(settings,
		"Build a persistent immutable map with structural sharing, historical versions, version snapshots, and snapshot isolation.")
	if route.Rung != settings.ModelLadder[1] {
		t.Fatalf("one persistent-state category routed above Terra: %+v", route)
	}
}

func TestLAD078_OrdinaryMutableMapStaysAtTheCheapestRung(t *testing.T) {
	settings := pipeline.DefaultSettings()
	route := choosePlanningRoute(settings,
		"Read set and get commands and store string keys and integer values in a map.")
	if route.Rung != settings.ModelLadder[0] || route.Basis != "small-routine-shape" {
		t.Fatalf("ordinary map route = %+v", route)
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

func TestLAD078_ModelPlanningIsNotReportedAsMechanicalClosure(t *testing.T) {
	decision := stageDecisionTelemetry(pipeline.StageAtomicInstructions,
		pipeline.StateSatisfied, "schema-valid model decomposition",
		map[string]any{"planning_rung": pipeline.ModelTerra}, pipeline.ModelTerra)
	if decision.Actor != "model" || decision.EvidenceSource != "agent-self-report" ||
		decision.AssuranceStrength != "none" || decision.Independence != "same-source" {
		t.Fatalf("model decomposition telemetry = %+v", decision)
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
