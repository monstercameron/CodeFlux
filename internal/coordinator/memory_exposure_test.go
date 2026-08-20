package coordinator

import (
	"strings"
	"testing"

	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/storage"
)

// MEM-033, injection half. The promotion guard in internal/storage can only
// refuse a contaminated confirmation if something recorded the contamination,
// and the only moment that is true is when an artifact enters a run's context.
// These tests hold that write in place.

// TestLoadEligibleMemoryPreflight_RecordsExposureForPresentedItems is the
// property the guard depends on: an artifact that reached the prompt is
// recorded as exposed to the episode that saw it.
func TestLoadEligibleMemoryPreflight_RecordsExposureForPresentedItems(t *testing.T) {
	fixture := newMemoryExposureFixture(t, 6100)

	memory := fixture.execution.loadEligibleMemoryPreflight(t.Context(), fixture.taskID, fixture.episode)
	if len(memory.presented) != 1 {
		t.Fatalf("presented = %d, want 1: the fixture must actually inject something", len(memory.presented))
	}
	if memory.exposureFailures != 0 {
		t.Fatalf("exposureFailures = %d, want 0", memory.exposureFailures)
	}

	lineage, err := fixture.repositories.GetMemoryArtifactLineage(t.Context(), fixture.artifactID)
	if err != nil {
		t.Fatal(err)
	}
	if len(lineage.SupportingEpisodes) != 1 || lineage.SupportingEpisodes[0] != fixture.episode.ID {
		t.Fatalf("exposure not recorded at injection: SupportingEpisodes = %v, want [%v]",
			lineage.SupportingEpisodes, fixture.episode.ID)
	}
}

// TestLoadEligibleMemoryPreflight_ExposureIsNotProvenance: injection records
// contamination, never provenance. If the injection path wrote a `produced`
// row instead, discovery would later report that this run established a fact
// it was merely handed.
func TestLoadEligibleMemoryPreflight_ExposureIsNotProvenance(t *testing.T) {
	fixture := newMemoryExposureFixture(t, 6110)

	if memory := fixture.execution.loadEligibleMemoryPreflight(t.Context(), fixture.taskID, fixture.episode); len(memory.presented) != 1 {
		t.Fatalf("presented = %d, want 1", len(memory.presented))
	}

	produced, err := fixture.repositories.ListMemoryArtifactsSupportedByEpisode(t.Context(), fixture.episode.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(produced) != 0 {
		t.Fatalf("injection recorded provenance instead of exposure: %v", produced)
	}
}

// TestLoadEligibleMemoryPreflight_ZeroEpisodeStillPresents: a zero episode
// means there is nothing to attribute exposure to. The run must still see its
// memory -- refusing to present because bookkeeping is unavailable would let
// the guard degrade the feature it exists to protect.
func TestLoadEligibleMemoryPreflight_ZeroEpisodeStillPresents(t *testing.T) {
	fixture := newMemoryExposureFixture(t, 6120)

	memory := fixture.execution.loadEligibleMemoryPreflight(t.Context(), fixture.taskID, storage.Episode{})
	if len(memory.presented) != 1 {
		t.Fatalf("presented = %d, want 1 even with no episode", len(memory.presented))
	}
	if memory.exposureFailures != 0 {
		t.Fatalf("exposureFailures = %d: an absent episode is not a failure to record", memory.exposureFailures)
	}
}

// TestLoadEligibleMemoryPreflight_RepeatedInjectionIsIdempotent: the same
// artifact shown to the same episode twice is one exposure fact, not two. The
// insert is INSERT OR IGNORE against a three-column primary key, and this
// proves that survived the 000057 rebuild.
func TestLoadEligibleMemoryPreflight_RepeatedInjectionIsIdempotent(t *testing.T) {
	fixture := newMemoryExposureFixture(t, 6130)

	for range 3 {
		if memory := fixture.execution.loadEligibleMemoryPreflight(t.Context(), fixture.taskID, fixture.episode); memory.exposureFailures != 0 {
			t.Fatalf("exposureFailures = %d on a repeated injection", memory.exposureFailures)
		}
	}

	lineage, err := fixture.repositories.GetMemoryArtifactLineage(t.Context(), fixture.artifactID)
	if err != nil {
		t.Fatal(err)
	}
	if len(lineage.SupportingEpisodes) != 1 {
		t.Fatalf("SupportingEpisodes = %v, want exactly one row for three injections", lineage.SupportingEpisodes)
	}
}

// -----------------------------------------------------------------------

type memoryExposureFixture struct {
	repositories *storage.Repositories
	execution    AgentExecution
	taskID       domain.TaskID
	artifactID   domain.MemoryArtifactID
	episode      storage.Episode
}

// newMemoryExposureFixture builds the smallest world in which an artifact is
// genuinely eligible: a validated revision, a logged retrieval query, and an
// undecided candidate row, which is what ListEligibleMemoryForTask reads.
func newMemoryExposureFixture(t *testing.T, seed int) *memoryExposureFixture {
	t.Helper()
	ctx := t.Context()

	repositories, _ := mustOpenRetrievalRepositories(t)
	projectID, repositoryID := mustCreateForecastFixtureProjectAndRepository(t, repositories)
	taskID, err := domain.NewTaskID()
	if err != nil {
		t.Fatal(err)
	}
	mustCreateForecastFixtureTask(t, repositories, projectID, repositoryID, taskID)

	artifactID, err := domain.NewMemoryArtifactID()
	if err != nil {
		t.Fatal(err)
	}
	revisionID, err := domain.NewMemoryArtifactRevisionID()
	if err != nil {
		t.Fatal(err)
	}
	content, err := domain.NewRepositoryFactMemoryContent(domain.RepositoryFactContent{
		Repository: repositoryID, Category: domain.RepositoryFactCategoryTestCommand,
		Statement: "go test ./... (exposure fixture)",
		Binding:   domain.RevisionBinding{Known: true, ExactRevision: "deadbeefcafefeed"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := repositories.CreateMemoryArtifact(ctx, storage.CreateMemoryArtifact{
		ArtifactID: artifactID, RevisionID: revisionID, ProjectID: projectID,
		Content: content, IdempotencyKey: revisionID.String(),
	}); err != nil {
		t.Fatal(err)
	}
	// MEM-031: only an authority-bearing revision is eligible, so the fixture
	// has to reach the maturity production gives it or nothing is presented and
	// these tests pass vacuously.
	mustPromoteFixtureArtifactToValidated(t, repositories, taskID, revisionID)

	queryID := "exposure-query-" + taskID.String()
	if err := repositories.CreateMemoryRetrievalQuery(ctx, storage.CreateMemoryRetrievalQuery{
		ID: queryID, ProjectID: projectID, TaskID: &taskID, FingerprintSchemaVersion: 1,
		QueryKind: storage.RetrievalQueryExactIdentity,
	}); err != nil {
		t.Fatal(err)
	}
	// No decision row: an eligible candidate carries none until an agent says
	// what it did with it, and that absence is what marks it eligible.
	if err := repositories.CreateMemoryRetrievalCandidate(ctx, storage.CreateMemoryRetrievalCandidate{
		ID: "exposure-candidate-" + taskID.String(), QueryID: queryID, RevisionID: revisionID,
		Rank: 1, Channels: []storage.MemoryRetrievalCandidateSource{storage.RetrievalCandidateExactMatch},
	}); err != nil {
		t.Fatal(err)
	}

	episode := mustOpenExposureEpisode(t, repositories, projectID, repositoryID, taskID, seed)
	return &memoryExposureFixture{
		repositories: repositories,
		execution:    AgentExecution{repositories: repositories},
		taskID:       taskID, artifactID: artifactID, episode: episode,
	}
}

func mustOpenExposureEpisode(
	t *testing.T,
	repositories *storage.Repositories,
	projectID domain.ProjectID,
	repositoryID domain.RepositoryID,
	taskID domain.TaskID,
	seed int,
) storage.Episode {
	t.Helper()
	episodeID, err := domain.NewEpisodeID()
	if err != nil {
		t.Fatal(err)
	}
	episode, err := repositories.OpenEpisode(t.Context(), storage.OpenEpisode{
		ID: episodeID, ProjectID: projectID, RepositoryID: repositoryID, TaskID: taskID,
		Attempt: 1, FingerprintSchemaVersion: 1,
		FingerprintHash:  strings.Repeat("c", 64),
		StartingRevision: "deadbeefcafefeed",
		IdempotencyKey:   "exposure-open-" + episodeID.String(),
	})
	if err != nil {
		t.Fatal(err)
	}
	return episode
}

// -----------------------------------------------------------------------
// MEM-069: curation races the forecast-to-run gap
// -----------------------------------------------------------------------

// TestLoadEligibleMemoryPreflight_DropsAnArtifactQuarantinedAfterTheGate is the
// window curation opens.
//
// RunPreWorkGate ran at forecast time and left its verdict in
// memory_retrieval_candidates. A curator can quarantine between that pass and
// this run reading the set back, and curation writes no retrieval decision --
// curation is not retrieval -- so the stored set has no idea.
func TestLoadEligibleMemoryPreflight_DropsAnArtifactQuarantinedAfterTheGate(t *testing.T) {
	ctx := t.Context()
	fixture := newMemoryExposureFixture(t, 6800)

	if memory := fixture.execution.loadEligibleMemoryPreflight(ctx, fixture.taskID, fixture.episode); len(memory.presented) != 1 {
		t.Fatalf("precondition: the artifact must be presentable before curation, got %d", len(memory.presented))
	}

	revision, err := fixture.repositories.GetLatestMemoryArtifactRevision(ctx, fixture.artifactID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fixture.repositories.TransitionMemoryArtifactMaturity(ctx, storage.TransitionMemoryArtifactMaturity{
		RevisionID: revision.RevisionID, From: revision.Maturity,
		To:             domain.MaturityStateQuarantined,
		ReasonKind:     storage.MemoryArtifactInvalidationReasonOther,
		DetailRedacted: "curator quarantined it between forecast and run",
		IdempotencyKey: "curation-race-quarantine",
	}); err != nil {
		t.Fatal(err)
	}

	memory := fixture.execution.loadEligibleMemoryPreflight(ctx, fixture.taskID, fixture.episode)
	if len(memory.presented) != 0 {
		t.Fatal("an artifact quarantined after the gate was still injected")
	}
	if memory.refused != 1 {
		t.Fatalf("refused = %d, want 1: the drop must be counted, not silent", memory.refused)
	}
}

// TestLoadEligibleMemoryPreflight_DropsADeletedArtifact: deletion is the other
// thing a curator can do in that window, and it takes a different branch of the
// re-check than quarantine does.
func TestLoadEligibleMemoryPreflight_DropsADeletedArtifact(t *testing.T) {
	ctx := t.Context()
	fixture := newMemoryExposureFixture(t, 6810)

	if memory := fixture.execution.loadEligibleMemoryPreflight(ctx, fixture.taskID, fixture.episode); len(memory.presented) != 1 {
		t.Fatalf("precondition: the artifact must be presentable before curation, got %d", len(memory.presented))
	}

	// A leaf artifact's cascade set is itself, and the delete refuses unless the
	// caller acknowledges exactly what the preview computed -- a
	// confirm-what-you-saw contract rather than a flag.
	if _, err := fixture.repositories.DeleteMemoryArtifact(ctx, storage.DeleteMemoryArtifact{
		Target:                 fixture.artifactID,
		AcknowledgedDependents: []domain.MemoryArtifactID{fixture.artifactID},
		ReasonRedacted:         "curator deleted it between forecast and run",
	}); err != nil {
		t.Fatal(err)
	}

	memory := fixture.execution.loadEligibleMemoryPreflight(ctx, fixture.taskID, fixture.episode)
	if len(memory.presented) != 0 {
		t.Fatal("a deleted artifact was still injected")
	}
}

// TestLoadEligibleMemoryPreflight_DoesNotPickUpAPromotionAfterTheGate is the
// reverse window, deliberately left open.
//
// The eligible set is the record of what the gate decided. Re-running discovery
// at consumption would make the forecast's own record meaningless, so a
// newly-promoted artifact is NOT picked up. Missing a newly-valid item costs
// one run's reuse; injecting a quarantined one costs correctness -- asymmetric
// risk, asymmetric handling. Asserted as intended behaviour, not tolerated as a
// bug.
func TestLoadEligibleMemoryPreflight_DoesNotPickUpAPromotionAfterTheGate(t *testing.T) {
	ctx := t.Context()
	fixture := newMemoryExposureFixture(t, 6820)

	memory := fixture.execution.loadEligibleMemoryPreflight(ctx, fixture.taskID, fixture.episode)
	if len(memory.presented) != 1 {
		t.Fatalf("presented = %d, want only the artifact the gate actually decided on", len(memory.presented))
	}
}
