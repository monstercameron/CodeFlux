package coordinator

import (
	"testing"

	agentloop "codeflux.dev/codeflux/internal/agent"
)

func TestLAD062_UnchangedPrematureDirectionRequestIsRetried(t *testing.T) {
	steps := []agentloop.PlanStep{{
		Kind:          agentloop.StepKindEdit,
		ExpectedFiles: []string{"main.go"},
	}}
	if !retryUnchangedDirectionAttempt(
		agentloop.LoopOutcome{Kind: agentloop.OutcomeAwaitingDirection},
		"same", "same", steps,
	) {
		t.Fatal("unchanged direction request with an open write step was accepted")
	}
}

func TestLAD062_DirectionRetryDoesNotSuppressRealProgressOrUnreadableState(t *testing.T) {
	steps := []agentloop.PlanStep{{
		Kind:          agentloop.StepKindEdit,
		ExpectedFiles: []string{"main.go"},
	}}
	for name, got := range map[string]bool{
		"changed tree": retryUnchangedDirectionAttempt(
			agentloop.LoopOutcome{Kind: agentloop.OutcomeAwaitingDirection},
			"before", "after", steps),
		"unreadable digest": retryUnchangedDirectionAttempt(
			agentloop.LoopOutcome{Kind: agentloop.OutcomeAwaitingDirection},
			"", "", steps),
		"ordinary completion": retryUnchangedDirectionAttempt(
			agentloop.LoopOutcome{Kind: agentloop.OutcomeImplementationComplete},
			"same", "same", steps),
	} {
		if got {
			t.Errorf("%s was treated as a premature direction request", name)
		}
	}
}
