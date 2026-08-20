package coordinator

import (
	"context"
	"testing"

	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/retrieval"
	"codeflux.dev/codeflux/internal/storage"
)

// MEM-060 wired into the real presentation path.
//
// THE GAP THIS CLOSES was found by opening a real retained ladder database: it
// held 22 memory artifacts and ZERO rows in memory_injection_exposure_events,
// because the table had no production writer. MEM-033's artifact/episode row
// was being written and is what the independence check reads; what was missing
// is the TREATMENT -- the surface, the level and polarity shown, the digest of
// the whole set, and the projection version. MEM-066's clean/exposed pairs key
// on that digest, so without these rows every efficacy pair would void as
// `artifact-set-differed` and the experiment could never run at all.

// TestPresentedMemoryRecordsItsTreatment.
func TestPresentedMemoryRecordsItsTreatment(t *testing.T) {
	ctx := context.Background()
	fixture := newRecallLapFixture(t)
	firstTask := fixture.newTask(t, "one")
	firstEpisode := fixture.openEpisode(t, firstTask, "one")
	fixture.learn(t, firstTask, firstEpisode, []string{"go", "test", "./..."}, "one")

	secondTask := fixture.newTask(t, "two")
	secondEpisode := fixture.openEpisode(t, secondTask, "two")
	if _, err := fixture.retrieval.RunPreWorkGate(ctx, retrieval.PreWorkGateInput{
		QueryID: "exposure-query", ProjectID: fixture.projectID, TaskID: secondTask,
		Boundary: domain.MemoryQueryProjectBoundary{Project: fixture.projectID},
		Task:     fixture.fingerprint(t),
	}); err != nil {
		t.Fatal(err)
	}
	execution := AgentExecution{repositories: fixture.repositories}
	flight := execution.loadEligibleMemoryPreflight(ctx, secondTask, secondEpisode)
	if len(flight.presented) == 0 {
		t.Fatal("nothing was presented, so this test cannot speak for exposure")
	}
	if flight.exposureFailures != 0 {
		t.Fatalf("%d exposure rows failed to write", flight.exposureFailures)
	}

	rows, err := fixture.repositories.CountAttemptExposures(
		ctx, secondEpisode.ID, int(secondEpisode.Attempt))
	if err != nil {
		t.Fatal(err)
	}
	if rows != len(flight.presented) {
		t.Fatalf("recorded %d exposures for %d presented items", rows, len(flight.presented))
	}
}

// TestEveryItemInOnePresentationSharesOneSetDigest.
//
// The digest identifies the TREATMENT, so it must describe the whole set rather
// than each item: two runs shown the same items received the same treatment and
// one shown a superset did not. A per-item digest would make every run its own
// cohort and MEM-066 would never accumulate a comparable pair.
func TestEveryItemInOnePresentationSharesOneSetDigest(t *testing.T) {
	ctx := context.Background()
	fixture := newRecallLapFixture(t)
	firstTask := fixture.newTask(t, "one")
	firstEpisode := fixture.openEpisode(t, firstTask, "one")
	// TWO PURPOSES, not two commands: two commands of the same purpose in one
	// repository occupy a single normalized identity slot, so the second
	// invalidates the first rather than sitting beside it (M21-048). The first
	// version of this test used `learn` twice, which hardcodes the test
	// purpose, and presented one item where it expected two.
	fixture.learnPurpose(t, firstTask, firstEpisode,
		domain.CommandPurposeTest, []string{"go", "test", "./..."}, "one")
	fixture.learnPurpose(t, firstTask, firstEpisode,
		domain.CommandPurposeBuild, []string{"go", "build", "./..."}, "two")

	secondTask := fixture.newTask(t, "two")
	secondEpisode := fixture.openEpisode(t, secondTask, "two")
	if _, err := fixture.retrieval.RunPreWorkGate(ctx, retrieval.PreWorkGateInput{
		QueryID: "digest-query", ProjectID: fixture.projectID, TaskID: secondTask,
		Boundary: domain.MemoryQueryProjectBoundary{Project: fixture.projectID},
		Task:     fixture.fingerprint(t),
	}); err != nil {
		t.Fatal(err)
	}
	execution := AgentExecution{repositories: fixture.repositories}
	flight := execution.loadEligibleMemoryPreflight(ctx, secondTask, secondEpisode)
	if len(flight.presented) < 2 {
		t.Fatalf("presented %d item(s); this test needs two, and skipping would let "+
			"a per-item digest pass unnoticed", len(flight.presented))
	}

	digests := map[string]int{}
	versions := map[string]int{}
	surfaces := map[string]int{}
	seen := 0
	rows, err := fixture.repositories.ListAttemptExposures(
		ctx, secondEpisode.ID, int(secondEpisode.Attempt))
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range rows {
		seen++
		digests[row.ArtifactSetSHA256]++
		versions[row.ProjectionVersion]++
		surfaces[row.Surface]++
	}
	if seen != len(flight.presented) {
		t.Fatalf("listed %d exposures for %d presented items", seen, len(flight.presented))
	}
	if len(digests) != 1 {
		t.Fatalf("one presentation produced %d distinct set digests", len(digests))
	}
	if versions[storage.MemoryProjectionVersion] != seen {
		t.Fatalf("versions = %v, want every row under the declared projection version", versions)
	}
	if len(surfaces) != 1 {
		t.Fatalf("one presentation reported %d surfaces", len(surfaces))
	}
}
