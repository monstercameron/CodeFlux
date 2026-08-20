package coordinator

import (
	"context"
	"strings"
	"testing"

	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/storage"
	"codeflux.dev/codeflux/internal/validation"
)

// A run that never reaches review must still teach what its checks observed.
//
// THIS IS WHERE THE MEMORY LOOP WAS SEVERED, and it stayed invisible for a long
// time because two separate omissions looked like one decision.
// ExtractDeterministicFactsAtEpisodeClose was called from exactly one site --
// the human review decision -- so a run that failed a gate closed Abandoned in
// closeRunEpisode and called nothing. While extraction was ALSO gated on
// acceptance, that missing call changed no outcome: an abandoned episode would
// have extracted nothing anyway. Once the gate was split so that a passing
// validation run teaches regardless of the feature's fate, the missing call
// became the whole remaining blocker, and rung 144 re-run with every other fix
// in place still produced zero retrievable facts.
//
// Measured, not argued: pre-fix and post-fix runs of the same rung both ended
// with 22-24 artifacts, every one an observation-hypothesis, and zero retrieval
// candidates.

// TestAnAbandonedRunStillMintsWhatItsPassingChecksObserved.
func TestAnAbandonedRunStillMintsWhatItsPassingChecksObserved(t *testing.T) {
	ctx := context.Background()
	execution, scope, taskID, path := mustOpenRunEpisodeFixture(t)
	hash := strings.Repeat("e", 64)
	if _, err := execution.repositories.RecordTaskExactFingerprintBinding(ctx,
		storage.RecordTaskExactFingerprintBinding{
			TaskID: taskID, FingerprintSchemaVersion: 1, FingerprintHash: hash,
		}); err != nil {
		t.Fatal(err)
	}
	runID, err := domain.NewRunID()
	if err != nil {
		t.Fatal(err)
	}
	mustCreateRunRow(t, path, taskID, runID)
	episode := execution.openRunEpisode(ctx, scope, taskID, runID, 1)
	if episode.ID.IsZero() {
		t.Fatal("expected a real episode for this fixture")
	}

	// The run did real work: a build command ran and PASSED.
	diffIdentity := strings.Repeat("7", 64)
	mustCreateAttributableValidationRun(t, execution.repositories, episode, taskID, runID, 1,
		validation.CheckBuild, []string{"go", "build", "./..."}, diffIdentity)

	// And then it died without ever reaching review, which is how every ladder
	// run has ended.
	execution.closeRunEpisode(ctx, episode, scope)

	closed, err := execution.repositories.GetEpisode(ctx, episode.ID)
	if err != nil {
		t.Fatal(err)
	}
	if closed.Status != domain.EpisodeStatusClosed {
		t.Fatalf("episode status = %q, want closed", closed.Status)
	}
	if closed.Outcome == nil || *closed.Outcome != domain.EpisodeOutcomeAbandoned {
		t.Fatalf("outcome = %v, want abandoned", closed.Outcome)
	}

	// THE ASSERTION THAT MATTERS: an authority-bearing, retrievable fact exists.
	artifacts, err := execution.repositories.ListMemoryArtifactRevisionsByRepositoryAndKind(
		ctx, scope.projectID, scope.repositoryID, domain.MemoryArtifactKindReviewedCommand)
	if err != nil {
		t.Fatal(err)
	}
	if len(artifacts) != 1 {
		t.Fatalf("reviewed commands = %d, want the one the passing build observed; "+
			"a run that never reached review still learned nothing", len(artifacts))
	}
	if !artifacts[0].Maturity.DiscoverableForRetrieval() {
		t.Fatalf("the minted fact is at %q, which retrieval filters out, so the loop "+
			"still does not close", artifacts[0].Maturity)
	}
}
