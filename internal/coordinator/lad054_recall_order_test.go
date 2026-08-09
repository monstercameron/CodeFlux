package coordinator

import (
	"context"
	"testing"
)

// TestLAD054_PreparedRecallUsesThePreAttemptSnapshot proves the expensive
// historical half of recall is prepared once and consumed later. An artifact
// recorded after preparation must not appear in that snapshot, while a fresh
// preparation sees it and binds the same produced contract. This catches both
// accidentally querying storage again during final binding and preparing an
// unusable snapshot that final binding ignores.
func TestLAD054_PreparedRecallUsesThePreAttemptSnapshot(t *testing.T) {
	execution, scope := recallFixture(t)
	storeKnownArtifact(t, execution, scope.projectID, `package reserve

func EarlierUnrelated(value string) bool { return value != "" }
`)

	prepared := execution.prepareRecallCandidates(context.Background(), scope)
	if prepared.err != nil {
		t.Fatal(prepared.err)
	}

	storeKnownArtifact(t, execution, scope.projectID, `package reserve

func EarlierMatching(amount int) (string, error) { return "reservation", nil }
`)
	worktree := recallWorktree(t, `package reserve

func ProducedMatching(amount int) (string, error) { return "reservation", nil }
`)

	before, _ := execution.recallKnownAtomsWithCandidates(
		context.Background(), scope, worktree, prepared)
	if reused := recallEvidenceNames(t, before); len(reused) != 0 {
		t.Fatalf("prepared snapshot unexpectedly included later artifact: %v", reused)
	}

	fresh := execution.prepareRecallCandidates(context.Background(), scope)
	if fresh.err != nil {
		t.Fatal(fresh.err)
	}
	if fresh.artifacts <= prepared.artifacts {
		t.Fatalf("fresh preparation searched %d artifacts, want more than snapshot's %d",
			fresh.artifacts, prepared.artifacts)
	}
	after, _ := execution.recallKnownAtomsWithCandidates(
		context.Background(), scope, worktree, fresh)
	reused := recallEvidenceNames(t, after)
	if len(reused) != 1 || reused[0] != "ProducedMatching" {
		t.Fatalf("fresh preparation did not bind matching contract: %v", reused)
	}
}

func recallEvidenceNames(t *testing.T, outcome stageOutcome) []string {
	t.Helper()
	if !outcome.Held {
		t.Fatalf("recall did not hold: %s", outcome.Detail)
	}
	names, ok := outcome.Evidence["already_in_project"].([]string)
	if !ok {
		t.Fatalf("recall evidence has no reused-function names: %v", outcome.Evidence)
	}
	return names
}
