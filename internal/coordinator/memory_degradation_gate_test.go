package coordinator

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/retrieval"
	"codeflux.dev/codeflux/internal/storage"
)

// MEM-G16. The memory subsystem degrades cleanly.
//
// Three claims: an unreachable store costs the run nothing beyond a recorded
// fallback; one unusable artifact costs only itself; and every refusal,
// truncation and stop carries a reason a reader can act on.
//
// This is the property that decides whether memory is safe to leave switched
// on. A subsystem that improves the median run and occasionally fails one is
// worse than no subsystem at all, because nobody can tell which run they got.

// closableRecallFixture keeps the database handle, because "the store is
// unreachable" is a state a test can only produce by closing it.
type closableRecallFixture struct {
	*recallLapFixture
	database      *storage.Database
	alreadyClosed bool
}

func newClosableRecallFixture(t *testing.T) *closableRecallFixture {
	t.Helper()
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "memory-degradation.sqlite")
	database, err := storage.Open(ctx, storage.OpenOptions{Path: path})
	if err != nil {
		t.Fatal(err)
	}
	fixtureRef := &closableRecallFixture{database: database}
	t.Cleanup(func() {
		if fixtureRef.alreadyClosed {
			return
		}
		closeCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := database.Close(closeCtx); err != nil {
			t.Errorf("close database: %v", err)
		}
	})
	if _, err := database.Migrate(ctx, storage.MigrationOptions{
		ApplicationVersion: "memory-degradation-test",
		BackupDirectory:    filepath.Join(t.TempDir(), "backups"),
	}); err != nil {
		t.Fatal(err)
	}
	repositories, err := storage.NewRepositories(database, nil)
	if err != nil {
		t.Fatal(err)
	}
	service, err := retrieval.NewService(repositories)
	if err != nil {
		t.Fatal(err)
	}
	projectID, repositoryID := mustCreateForecastFixtureProjectAndRepository(t, repositories)
	threadID, err := domain.NewThreadID()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := repositories.CreateThread(ctx, storage.CreateThread{
		ID: threadID, ProjectID: projectID, RepositoryID: repositoryID, Title: "Degradation",
	}); err != nil {
		t.Fatal(err)
	}
	fixtureRef.recallLapFixture = &recallLapFixture{
		repositories: repositories, retrieval: service,
		projectID: projectID, repositoryID: repositoryID, threadID: threadID,
	}
	return fixtureRef
}

func (fixture *closableRecallFixture) closeStore(t *testing.T) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := fixture.database.Close(ctx); err != nil {
		t.Fatal(err)
	}
	fixture.alreadyClosed = true
}

// TestMemoryG16_AnUnreachableStoreCostsTheRunNothing is the first claim.
//
// A run whose memory read fails must produce what a run from before memory
// existed produced: no context items, no error, no panic -- and a summary that
// says so rather than a silence a reader would read as "the project has
// learned nothing".
func TestMemoryG16_AnUnreachableStoreCostsTheRunNothing(t *testing.T) {
	ctx := context.Background()
	fixture := newClosableRecallFixture(t)
	firstTask := fixture.newTask(t, "one")
	firstEpisode := fixture.openEpisode(t, firstTask, "one")
	fixture.learn(t, firstTask, firstEpisode, []string{"go", "test", "./..."}, "one")

	secondTask := fixture.newTask(t, "two")
	secondEpisode := fixture.openEpisode(t, secondTask, "two")
	if _, err := fixture.retrieval.RunPreWorkGate(ctx, retrieval.PreWorkGateInput{
		QueryID: "g16-query", ProjectID: fixture.projectID, TaskID: secondTask,
		Boundary: domain.MemoryQueryProjectBoundary{Project: fixture.projectID},
		Task:     fixture.fingerprint(t),
	}); err != nil {
		t.Fatal(err)
	}

	fixture.closeStore(t)

	execution := AgentExecution{repositories: fixture.repositories}
	flight := execution.loadEligibleMemoryPreflight(ctx, secondTask, secondEpisode)
	if len(flight.presented) != 0 {
		t.Fatalf("presented = %#v against an unreachable store", flight.presented)
	}
	if len(flight.contextItems()) != 0 {
		t.Fatalf("context items = %#v, want none: the run must see what a pre-memory run saw",
			flight.contextItems())
	}
	if summary := flight.summary(); summary == "" {
		t.Fatal("the failed read produced no summary at all: a reader cannot tell it from an empty project")
	}
	// And the influence path is equally inert rather than fatal.
	if recorded, refused := execution.recordReportedInfluence(ctx, secondEpisode, flight, "Done."); recorded != 0 || refused != 0 {
		t.Fatalf("recorded = %d refused = %d against an unreachable store", recorded, refused)
	}
}

// TestMemoryG16_NothingEligibleRecordsAFallbackWithItsCount is the "plus one
// recorded fallback" half.
//
// "Memory had nothing for this task" is a fact about the run and has to be
// durable, or a reader debugging a run that ignored memory cannot tell whether
// the gate ran at all.
func TestMemoryG16_NothingEligibleRecordsAFallbackWithItsCount(t *testing.T) {
	ctx := context.Background()
	fixture := newRecallLapFixture(t)
	task := fixture.newTask(t, "alone")

	result, err := fixture.retrieval.RunPreWorkGate(ctx, retrieval.PreWorkGateInput{
		QueryID: "g16-empty-query", ProjectID: fixture.projectID, TaskID: task,
		Boundary: domain.MemoryQueryProjectBoundary{Project: fixture.projectID},
		Task:     fixture.fingerprint(t),
	})
	if err != nil {
		t.Fatal(err)
	}
	if !result.FellBack {
		t.Fatal("a retrieval that found nothing did not fall back")
	}
	fallback, found, err := fixture.repositories.GetMemoryRetrievalFallback(ctx, "g16-empty-query")
	if err != nil {
		t.Fatal(err)
	}
	if !found {
		t.Fatal("the fallback was reported in memory and recorded nowhere")
	}
	if fallback.CandidatesConsidered != 0 {
		t.Fatalf("fallback = %#v, want the considered count recorded with it", fallback)
	}
}

// TestMemoryG16_OneUnusableArtifactCostsOnlyItself is the poison-pill claim.
//
// One artifact becoming unusable between the gate and the run must cost that
// artifact its slot and nothing else. The alternative -- one bad item emptying
// the whole injection -- is the failure mode that makes a subsystem unsafe to
// leave on.
func TestMemoryG16_OneUnusableArtifactCostsOnlyItself(t *testing.T) {
	ctx := context.Background()
	fixture := newRecallLapFixture(t)
	firstTask := fixture.newTask(t, "one")
	firstEpisode := fixture.openEpisode(t, firstTask, "one")
	poisoned := fixture.learnPurpose(t, firstTask, firstEpisode,
		domain.CommandPurposeBuild, []string{"go", "build", "./..."}, "poisoned")
	healthy := fixture.learn(t, firstTask, firstEpisode, []string{"go", "test", "./..."}, "healthy")

	secondTask := fixture.newTask(t, "two")
	secondEpisode := fixture.openEpisode(t, secondTask, "two")
	if _, err := fixture.retrieval.RunPreWorkGate(ctx, retrieval.PreWorkGateInput{
		QueryID: "g16-poison-query", ProjectID: fixture.projectID, TaskID: secondTask,
		Boundary: domain.MemoryQueryProjectBoundary{Project: fixture.projectID},
		Task:     fixture.fingerprint(t),
	}); err != nil {
		t.Fatal(err)
	}
	// Curation between the gate and the run: the artifact is now unusable, and
	// nothing in the stored eligible set knows it.
	if _, err := fixture.repositories.TransitionMemoryArtifactMaturity(ctx, storage.TransitionMemoryArtifactMaturity{
		RevisionID: poisoned.RevisionID, From: domain.MaturityStateValidated,
		To:             domain.MaturityStateQuarantined,
		ReasonKind:     storage.MemoryArtifactInvalidationReasonOther,
		DetailRedacted: "g16: quarantined between the gate and the run",
		IdempotencyKey: "g16-poison-" + poisoned.RevisionID.String(),
	}); err != nil {
		t.Fatal(err)
	}

	execution := AgentExecution{repositories: fixture.repositories}
	flight := execution.loadEligibleMemoryPreflight(ctx, secondTask, secondEpisode)
	if len(flight.presented) != 1 || flight.presented[0].revisionID != healthy.RevisionID.String() {
		t.Fatalf("presented = %#v, want the healthy artifact alone", flight.presented)
	}
	if flight.considered != 2 {
		t.Fatalf("considered = %d, want both counted before one was dropped", flight.considered)
	}
	if flight.refused != 1 {
		t.Fatalf("refused = %d, want the dropped artifact counted rather than vanishing", flight.refused)
	}
}

// TestMemoryG16_EveryTruncationNamesItsBound is the reason-code claim.
//
// A shortened list and a complete one look identical, and they justify
// different next moves: "this is all there is" versus "this is as much as
// fitted". Only a named stop reason separates them.
func TestMemoryG16_EveryTruncationNamesItsBound(t *testing.T) {
	ctx := context.Background()
	fixture := newRecallLapFixture(t)
	firstTask := fixture.newTask(t, "one")
	firstEpisode := fixture.openEpisode(t, firstTask, "one")

	// More repository facts than one kind may take. Repository facts rather
	// than commands because the identity slot is the CATEGORY and eight of
	// those exist, against four command purposes -- four cannot trip a cap of
	// four.
	categories := []domain.RepositoryFactCategory{
		domain.RepositoryFactCategoryTopology,
		domain.RepositoryFactCategoryOwnership,
		domain.RepositoryFactCategoryDependency,
		domain.RepositoryFactCategoryGeneratedFilePolicy,
		domain.RepositoryFactCategoryEnvironmentRequirement,
	}
	for index, category := range categories {
		fixture.learnFact(t, firstTask, firstEpisode, category,
			"This project's "+string(category)+" is worth remembering.",
			"bound-"+strings.Repeat("x", index+1))
	}

	secondTask := fixture.newTask(t, "two")
	secondEpisode := fixture.openEpisode(t, secondTask, "two")
	if _, err := fixture.retrieval.RunPreWorkGate(ctx, retrieval.PreWorkGateInput{
		QueryID: "g16-bound-query", ProjectID: fixture.projectID, TaskID: secondTask,
		Boundary: domain.MemoryQueryProjectBoundary{Project: fixture.projectID},
		Task:     fixture.fingerprint(t),
	}); err != nil {
		t.Fatal(err)
	}
	execution := AgentExecution{repositories: fixture.repositories}
	flight := execution.loadEligibleMemoryPreflight(ctx, secondTask, secondEpisode)
	if flight.refused == 0 {
		t.Fatalf("nothing was refused with %d considered: the bound did not fire", flight.considered)
	}
	if flight.stopReason == "" {
		t.Fatalf("%d item(s) were refused and no bound was named: %s", flight.refused, flight.summary())
	}
	if flight.stopReason != diversityCapReason {
		t.Fatalf("stop reason = %q, want the per-kind cap that actually bound it", flight.stopReason)
	}
	if !strings.Contains(flight.summary(), "refused") {
		t.Fatalf("summary %q does not report the refusals", flight.summary())
	}
}
