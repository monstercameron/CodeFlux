package coordinator

import (
	"testing"

	agentloop "codeflux.dev/codeflux/internal/agent"
)

func TestLAD027_LimitedUnchangedPlannedEditRetries(t *testing.T) {
	steps := []agentloop.PlanStep{{Kind: agentloop.StepKindEdit}}
	limited := agentloop.LoopOutcome{Kind: agentloop.OutcomeLimitReached}

	if !retryUnchangedLimitedAttempt(limited, "same", "same", steps) {
		t.Fatal("a limited attempt whose planned edit never landed must retry")
	}
}

func TestLAD027_CompletionAndMaterialChangesDoNotRetry(t *testing.T) {
	steps := []agentloop.PlanStep{{Kind: agentloop.StepKindEdit}}
	completed := agentloop.LoopOutcome{Kind: agentloop.OutcomeImplementationComplete}

	for name, retry := range map[string]bool{
		"completed unchanged": retryUnchangedLimitedAttempt(completed, "same", "same", steps),
		"limited changed":     retryUnchangedLimitedAttempt(agentloop.LoopOutcome{Kind: agentloop.OutcomeLimitReached}, "before", "after", steps),
		"unreadable digest":   retryUnchangedLimitedAttempt(agentloop.LoopOutcome{Kind: agentloop.OutcomeLimitReached}, "", "", steps),
	} {
		if retry {
			t.Fatalf("%s must continue through ordinary validation", name)
		}
	}
}
