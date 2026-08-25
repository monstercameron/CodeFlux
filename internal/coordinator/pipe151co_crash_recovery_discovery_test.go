package coordinator

import (
	"strings"
	"testing"
)

// PIPE-151co: crash-recovery applicability keyed on the literal directory
// ./cmd/produced, so rung 6 — whose produced command lives under
// cmd/generated — recorded "no entry point in this run's produced tree"
// while a runnable command existed. Discovery now runs over the tree
// itself; the durable-effect-log protocol requirement is unchanged.

func TestPIPE151coProtocolEntryPointIsDiscoveredOutsideCmdProduced(t *testing.T) {
	worktree := writeWorktree(t, map[string]string{
		"cmd/generated/main.go": crashRecoveryFixtureSource,
	})

	outcome := checkCrashRecovery(t.Context(), worktree)

	if outcome.Skipped {
		t.Fatalf("a protocol-following entry point under cmd/generated was skipped: %s", outcome.Detail)
	}
	if !outcome.Held {
		t.Fatalf("the discovered entry point's trials did not hold: %s", outcome.Detail)
	}
	if !strings.Contains(outcome.Detail, "./cmd/generated") {
		t.Fatalf("the verdict must name the discovered entry point: %s", outcome.Detail)
	}
}

func TestPIPE151coNonProtocolEntryPointSkipsNamingWhatWasFound(t *testing.T) {
	worktree := writeWorktree(t, map[string]string{
		"cmd/generated/main.go": "package main\n\nimport \"fmt\"\n\nfunc main() { fmt.Println(7) }\n",
	})

	outcome := checkCrashRecovery(t.Context(), worktree)

	if outcome.Held {
		t.Fatalf("an entry point that cannot honor the protocol cannot be held satisfied")
	}
	if !outcome.Skipped {
		t.Fatalf("expected Skipped, got a failed outcome: %s", outcome.Detail)
	}
	if !strings.Contains(outcome.Detail, "./cmd/generated") ||
		!strings.Contains(outcome.Detail, "none follows the durable-effect-log protocol") {
		t.Fatalf("the skip must name the entry points found and why they cannot be driven: %s", outcome.Detail)
	}
}
