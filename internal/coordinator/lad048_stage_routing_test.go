package coordinator

import (
	"strings"
	"testing"

	"codeflux.dev/codeflux/internal/pipeline"
)

func TestLAD048_SemanticReviewRoutesImmediatelyWithoutGrantingAttempts(t *testing.T) {
	settings := escalationSettings(3)
	tracker := newConvergence(settings)
	tracker.beginAttempt()
	beforeSpent, beforeTotal := tracker.spent, tracker.total

	decision := tracker.record("adversarial-review", "a defect", "fix the defect")
	if decision.Routed != settings.ModelLadder[1] {
		t.Fatalf("semantic review routed to %q, want level 2 %q: %+v",
			decision.Routed, settings.ModelLadder[1], decision)
	}
	if decision.Escalated != "" {
		t.Fatalf("ordinary routing was recorded as a stall escalation: %+v", decision)
	}
	if tracker.spent != beforeSpent || tracker.total != beforeTotal {
		t.Fatalf("routing granted attempts: spent/total %d/%d became %d/%d",
			beforeSpent, beforeTotal, tracker.spent, tracker.total)
	}
}

func TestLAD048_MechanicalRepairDropsAfterSemanticEscalationAndSemanticRemembers(t *testing.T) {
	settings := escalationSettings(2)
	tracker := newConvergence(settings)
	const finding = "the result discards an error"

	tracker.record("adversarial-review", finding, finding)
	semanticEscalation := tracker.record("adversarial-review", finding, finding)
	if semanticEscalation.Escalated != settings.ModelLadder[2] {
		t.Fatalf("repeated semantic work did not earn level 3: %+v", semanticEscalation)
	}
	tracker.beginAttempt()
	spent := tracker.spent
	mechanical := tracker.record("case-synthesis", "two cases", "cover the named cases")
	if mechanical.Routed != settings.ModelLadder[0] {
		t.Fatalf("mechanical repair inherited the semantic rung: %+v", mechanical)
	}
	if tracker.spent != spent {
		t.Fatalf("downward routing refreshed the attempt allowance: %d became %d",
			spent, tracker.spent)
	}

	returned := tracker.record("adversarial-review", "another defect", "fix another defect")
	if returned.Routed != settings.ModelLadder[2] {
		t.Fatalf("returning semantic work forgot its earned rung: %+v", returned)
	}
}

func TestLAD048_RepeatedMechanicalRepairMayUseLevelTwoButNotThree(t *testing.T) {
	settings := escalationSettings(2)
	tracker := newConvergence(settings)
	const debt = "the same uncovered locations"

	tracker.record("case-synthesis", debt, debt)
	decision := tracker.record("case-synthesis", debt, debt)
	if decision.Escalated != settings.ModelLadder[1] {
		t.Fatalf("repeated localized repair did not earn level 2: %+v", decision)
	}

	tracker.record("case-synthesis", debt, debt)
	decision = tracker.record("case-synthesis", debt, debt)
	if decision.Escalated != "" {
		t.Fatalf("mechanical repair escaped its level-2 ceiling: %+v", decision)
	}
	if tracker.currentModel() != settings.ModelLadder[1] {
		t.Fatalf("mechanical repair reached an expensive model: %s", tracker.currentModel())
	}
	if !decision.Decompose {
		t.Fatalf("a level-2 mechanical stall neither escalated nor decomposed: %+v", decision)
	}
}

func TestFuzzFrontierKeepsTheEarnedSemanticRung(t *testing.T) {
	settings := escalationSettings(2)
	tracker := newConvergence(settings)
	const finding = "the same semantic defect"

	tracker.record("adversarial-review", finding, finding)
	if decision := tracker.record("adversarial-review", finding, finding); decision.Escalated != settings.ModelLadder[2] {
		t.Fatalf("semantic work did not earn level 3: %+v", decision)
	}
	tracker.beginAttempt()
	decision := tracker.record("atom-fuzz", "the fuzz target found a defect", "repair it")
	if decision.Routed != "" || tracker.currentModel() != settings.ModelLadder[2] {
		t.Fatalf("fuzz repair discarded its earned semantic rung: %+v on %s",
			decision, tracker.currentModel())
	}
}

func TestCoverageOnlyDropsAfterSemanticEscalationAndMayEarnOnlyTerra(t *testing.T) {
	settings := escalationSettings(2)
	tracker := newConvergence(settings)
	const semanticFinding = "the same semantic defect"
	tracker.record("adversarial-review", semanticFinding, semanticFinding)
	if decision := tracker.record("adversarial-review", semanticFinding, semanticFinding); decision.Escalated != settings.ModelLadder[2] {
		t.Fatalf("semantic work did not earn Sol: %+v", decision)
	}

	const coverage = "eight changed lines are uncovered"
	decision := tracker.record("path-coverage", coverage, coverage)
	if decision.Routed != settings.ModelLadder[0] {
		t.Fatalf("coverage-only repair inherited Sol: %+v", decision)
	}
	decision = tracker.record("path-coverage", coverage, coverage)
	if decision.Escalated != settings.ModelLadder[1] {
		t.Fatalf("repeated unchanged coverage did not earn Terra: %+v", decision)
	}
	tracker.record("path-coverage", coverage, coverage)
	decision = tracker.record("path-coverage", coverage, coverage)
	if decision.Escalated != "" || tracker.currentModel() != settings.ModelLadder[1] {
		t.Fatalf("coverage repair escaped its Terra ceiling: %+v on %s", decision, tracker.currentModel())
	}
}

func TestCombinedRefinementRoutesFromItsRemainingFrontier(t *testing.T) {
	tests := []struct {
		name       string
		categories any
		want       string
	}{
		{
			name: "benchmark and coverage tail",
			categories: []string{
				"atom-complexity", "coverage", "path-coverage",
			},
			want: "path-coverage",
		},
		{
			name:       "documentation tail",
			categories: []any{"completeness", "documentation"},
			want:       "case-synthesis",
		},
		{
			name:       "contract work remains semantic",
			categories: []string{"contracts", "coverage"},
			want:       "deterministic-refinement",
		},
		{
			name:       "fuzz repair remains semantic",
			categories: []string{"atom-fuzz-repair", "coverage"},
			want:       "deterministic-refinement",
		},
		{
			name:       "missing telemetry fails safe",
			categories: nil,
			want:       "deterministic-refinement",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			facts := map[string]any{}
			if test.categories != nil {
				facts["repair_categories"] = test.categories
			}
			if got := routeGateForFrontier("deterministic-refinement", facts); got != test.want {
				t.Fatalf("route gate = %q, want %q", got, test.want)
			}
		})
	}
}

func TestCombinedCoverageTailDropsFromSolToTheCheapRoute(t *testing.T) {
	settings := escalationSettings(2)
	tracker := newConvergence(settings)
	const semanticFinding = "the same semantic defect"
	tracker.record("adversarial-review", semanticFinding, semanticFinding)
	if decision := tracker.record("adversarial-review", semanticFinding, semanticFinding); decision.Escalated != settings.ModelLadder[2] {
		t.Fatalf("semantic setup did not reach Sol: %+v", decision)
	}

	gate := routeGateForFrontier("deterministic-refinement", map[string]any{
		"repair_categories": []string{"atom-complexity", "coverage", "path-coverage"},
	})
	decision := tracker.record(gate, "one benchmark and twelve lines", "same tail")
	if decision.Routed != settings.ModelLadder[0] {
		t.Fatalf("combined coverage tail routed to %q, want Luna: %+v", decision.Routed, decision)
	}
}

func TestNoValidChangeRoutesByExecutionReliabilityWithoutChangingTheFrontier(t *testing.T) {
	settings := escalationSettings(3)
	tracker := newConvergence(settings)
	facts := map[string]any{
		"attempt_execution_outcome": "limit-reached-no-valid-change",
		"attempt_tool_calls":        6,
		"attempt_worktree_changed":  false,
	}
	routingGate := routeGateForFrontier("integration-tests", facts)
	if routingGate != "implementation-no-valid-change" {
		t.Fatalf("routing gate = %q", routingGate)
	}
	decision := tracker.record(routingGate, "the tests do not pass", "repair the stale test expectations")
	if decision.Escalated != settings.ModelLadder[1] {
		t.Fatalf("no-valid-change attempt did not escalate once: %+v", decision)
	}
	if !strings.Contains(decision.Why, "1 time") {
		t.Fatalf("no-valid-change rationale lost the immediate threshold: %+v", decision)
	}
}

func TestLandedIntegrationProgressKeepsItsSemanticRoutingGate(t *testing.T) {
	facts := map[string]any{
		"attempt_execution_outcome": "completed",
		"attempt_worktree_changed":  true,
	}
	if got := routeGateForFrontier("integration-tests", facts); got != "integration-tests" {
		t.Fatalf("landed integration repair routed as %q", got)
	}
}

func TestLAD048_OneRungLadderStillRoutesSafely(t *testing.T) {
	settings := pipeline.DefaultSettings()
	settings.ModelLadder = settings.ModelLadder[:1]
	tracker := newConvergence(settings)
	decision := tracker.record("adversarial-review", "a defect", "fix it")
	if decision.Routed != "" || tracker.currentModel() != settings.ModelLadder[0] {
		t.Fatalf("routing escaped a one-rung ladder: %+v on %s",
			decision, tracker.currentModel())
	}
}

func TestLAD048_ProviderFailureFallsBackAcrossARouteWithoutGranting(t *testing.T) {
	settings := escalationSettings(3)
	tracker := newConvergence(settings)
	tracker.record("adversarial-review", "a defect", "fix it")
	tracker.beginAttempt()
	spent, total := tracker.spent, tracker.total

	stepped, _ := tracker.stepDown()
	if !stepped || tracker.currentModel() != settings.ModelLadder[0] {
		t.Fatalf("provider fallback did not undo the actual route: stepped=%t rung=%s",
			stepped, tracker.currentModel())
	}
	if tracker.spent != spent || tracker.total != total {
		t.Fatalf("routed provider fallback granted work attempts: %d/%d became %d/%d",
			spent, total, tracker.spent, tracker.total)
	}
}

func TestLAD048_DownSemanticRungIsNotSelected(t *testing.T) {
	settings := escalationSettings(3)
	tracker := newConvergence(settings)
	down := settings.ModelLadder[1]
	tracker.health = func(rung string) (string, bool) {
		return "recent timeout", rung == down
	}

	decision := tracker.record("adversarial-review", "a defect", "fix it")
	if decision.Routed != "" || tracker.currentModel() != settings.ModelLadder[0] {
		t.Fatalf("routing selected an unavailable rung: %+v on %s",
			decision, tracker.currentModel())
	}
}
