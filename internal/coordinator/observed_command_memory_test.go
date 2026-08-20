package coordinator

import (
	"context"
	"testing"

	"codeflux.dev/codeflux/internal/domain"
)

// The command a run actually executed becomes a retrievable fact.
//
// This is the path that finally produced authority-bearing memory in a live
// rung-144 run, after four runs that produced none. Two things had to be true
// and neither was obvious: the fact must carry EVIDENCE (without it the mint
// lands at `candidate`, which MEM-G12 filters out of retrieval at the source),
// and that evidence's content hash must be a real SHA-256 (a 40-character git
// revision fails `evidence.content_hash`'s length check, the insert is refused,
// and the fact silently stays a candidate).
func TestAnObservedCommandBecomesARetrievableFact(t *testing.T) {
	ctx := context.Background()
	fixture := newRecallLapFixture(t)
	taskID := fixture.newTask(t, "observed")
	episode := fixture.openEpisode(t, taskID, "observed")

	execution := AgentExecution{repositories: fixture.repositories}
	scope := agentScope{
		projectID:    fixture.projectID,
		repositoryID: fixture.repositoryID,
		taskID:       taskID,
		revision:     "734486ba83516f92c37a927df5ddd5edeff2da18",
	}
	execution.recordObservedCommand(ctx, scope, episode,
		domain.CommandPurposeBuild, []string{"go", "build", "./..."})

	revisions, err := fixture.repositories.ListMemoryArtifactRevisionsByRepositoryAndKind(
		ctx, fixture.projectID, fixture.repositoryID, domain.MemoryArtifactKindReviewedCommand)
	if err != nil {
		t.Fatal(err)
	}
	if len(revisions) != 1 {
		t.Fatalf("reviewed commands = %d, want the one that was observed", len(revisions))
	}
	if revisions[0].Maturity != domain.MaturityStateValidated {
		t.Fatalf("maturity = %q, want validated; a candidate is filtered out of "+
			"retrieval at the source and can never be recalled", revisions[0].Maturity)
	}
	if !revisions[0].Maturity.DiscoverableForRetrieval() {
		t.Fatal("the observed command is not discoverable, so no later run can inherit it")
	}
}

// TestAFailedCommandIsNeverRecorded: a command that did not succeed establishes
// nothing about how the repository builds, and recording it would put a broken
// command into the one memory kind runs are meant to reuse.
func TestAnObservedCommandWithoutARevisionIsRefused(t *testing.T) {
	ctx := context.Background()
	fixture := newRecallLapFixture(t)
	taskID := fixture.newTask(t, "unbound")
	episode := fixture.openEpisode(t, taskID, "unbound")

	execution := AgentExecution{repositories: fixture.repositories}
	execution.recordObservedCommand(ctx, agentScope{
		projectID:    fixture.projectID,
		repositoryID: fixture.repositoryID,
		taskID:       taskID,
		// No revision: nothing to bind the fact to, so nothing can ever check
		// it for staleness.
	}, episode, domain.CommandPurposeBuild, []string{"go", "build", "./..."})

	revisions, err := fixture.repositories.ListMemoryArtifactRevisionsByRepositoryAndKind(
		ctx, fixture.projectID, fixture.repositoryID, domain.MemoryArtifactKindReviewedCommand)
	if err != nil {
		t.Fatal(err)
	}
	if len(revisions) != 0 {
		t.Fatalf("an unbound command was recorded: %#v", revisions)
	}
}
