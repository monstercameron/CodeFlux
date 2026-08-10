package coordinator

import (
	"strings"
	"testing"

	agentloop "codeflux.dev/codeflux/internal/agent"
)

func TestUnchangedAttemptPreservesSemanticFrontier(t *testing.T) {
	gate, instruction, because := unchangedAttemptSendBack(
		"path-coverage",
		"exercise the two uncovered error branches",
		"changed branches remain unverified",
		agentloop.LoopOutcome{Reason: "agent round limit reached", ToolCalls: 2},
	)

	if gate != "path-coverage" {
		t.Fatalf("gate = %q, want path-coverage", gate)
	}
	if because != "changed branches remain unverified" {
		t.Fatalf("because = %q", because)
	}
	if !strings.Contains(instruction, "exercise the two uncovered error branches") ||
		!strings.Contains(instruction, "rejected tool results") {
		t.Fatalf("instruction did not retain frontier and execution advice: %q", instruction)
	}
}

func TestUnchangedInitialAttemptUsesImplementationGate(t *testing.T) {
	gate, instruction, because := unchangedAttemptSendBack(
		"", "", "", agentloop.LoopOutcome{
			Reason: "agent model request reached the wall-clock limit",
		})

	if gate != "implementation-no-action" {
		t.Fatalf("gate = %q, want implementation-no-action", gate)
	}
	if because != "it made no valid worktree change" {
		t.Fatalf("because = %q", because)
	}
	if !strings.Contains(instruction, "without making any tool call") ||
		!strings.Contains(instruction, "wall-clock limit") {
		t.Fatalf("instruction = %q", instruction)
	}
}

func TestUnchangedInitialAttemptWithRejectedToolsUsesOrdinaryImplementationGate(t *testing.T) {
	gate, _, _ := unchangedAttemptSendBack(
		"", "", "", agentloop.LoopOutcome{
			Reason: "agent round limit reached", ToolCalls: 2,
		})
	if gate != "implementation" {
		t.Fatalf("gate = %q, want implementation", gate)
	}
}

func TestUnchangedAttemptGuidanceDoesNotAccumulateInStoredFrontier(t *testing.T) {
	const frontier = "fix receiver-aware effect metadata"
	outcome := agentloop.LoopOutcome{Reason: "agent round limit reached", ToolCalls: 3}
	_, first, _ := unchangedAttemptSendBack("contracts", frontier, "contracts are invalid", outcome)
	_, second, _ := unchangedAttemptSendBack("contracts", frontier, "contracts are invalid", outcome)

	if first != second {
		t.Fatalf("stable frontier produced different retry prompts:\nfirst: %q\nsecond: %q", first, second)
	}
	if got := strings.Count(second, unchangedAttemptGuidance); got != 1 {
		t.Fatalf("guidance count = %d, want 1 in %q", got, second)
	}
}
