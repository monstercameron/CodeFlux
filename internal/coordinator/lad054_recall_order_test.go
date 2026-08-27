package coordinator

import (
	"context"
	"strings"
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
	// PIPE-151bg/PIPE-052: reuse admission is fail-closed on this attempt's
	// own verification evidence, so the fixture seeds the satisfied rows
	// naming the produced declaration -- exactly as every other recall
	// fixture does. The property under test (snapshot-vs-fresh preparation)
	// is unchanged.
	seedUnitVerificationProvenBy(t, execution, scope, "ProducedMatching")
	// The stored artifacts and the produced worktree carry the atom
	// documentation the semantic-identity index binds on (PIPE-151m split
	// identity from structure): a bare undocumented source stopped binding
	// when identity moved onto declared contracts, which is not what this
	// test is about -- it is about WHEN the candidate snapshot is prepared.
	storeKnownArtifact(t, execution, scope.projectID, strings.ReplaceAll(
		audit009iValidAtomDocSource,
		"ReserveWidgetInventoryUntilCheckoutExpires", "EarlierUnrelated"))

	prepared := execution.prepareRecallCandidates(context.Background(), scope)
	if prepared.err != nil {
		t.Fatal(prepared.err)
	}

	storeKnownArtifact(t, execution, scope.projectID, semanticRecallSource("EarlierMatching"))
	worktree := recallWorktree(t, semanticRecallSource("ProducedMatching"))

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
