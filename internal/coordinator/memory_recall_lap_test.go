package coordinator

import (
	"context"
	"strings"
	"testing"

	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/fingerprint"
	"codeflux.dev/codeflux/internal/retrieval"
	"codeflux.dev/codeflux/internal/retrievalgate"
	"codeflux.dev/codeflux/internal/storage"
)

// MEM-G13. Recall fires once.
//
// LAD-002 recorded the state this gate exists to end: "No run has recalled an
// atom another run wrote... recall has never fired." Every part of the machine
// was built and tested in isolation, and no test had ever walked one run's
// output into another run's input.
//
// This test walks the lap through production code:
//
//	run one's episode admits a fact through UpsertExtractedMemoryFact
//	  -> RunPreWorkGate discovers and admits it for run two's task
//	  -> loadEligibleMemoryPreflight presents it and records the exposure
//	  -> run two reports what it did with it
//	  -> the ledger names the artifact AND the episode that supplied it
//
// It enters at UpsertExtractedMemoryFact rather than at a sealed validation
// run, because a runs row needs the whole policy/forecast/budget/preflight
// chain and that chain has nothing to do with recall. Every extractor admits
// through this exact call, and internal/storage covers the validation-run half
// thoroughly; what has never been covered anywhere is the hand-off.

type recallLapFixture struct {
	repositories *storage.Repositories
	retrieval    *retrieval.Service
	projectID    domain.ProjectID
	repositoryID domain.RepositoryID
	threadID     domain.ThreadID
}

func newRecallLapFixture(t *testing.T) *recallLapFixture {
	t.Helper()
	repositories, service := mustOpenRetrievalRepositories(t)
	projectID, repositoryID := mustCreateForecastFixtureProjectAndRepository(t, repositories)
	threadID, err := domain.NewThreadID()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := repositories.CreateThread(t.Context(), storage.CreateThread{
		ID: threadID, ProjectID: projectID, RepositoryID: repositoryID, Title: "Recall lap",
	}); err != nil {
		t.Fatal(err)
	}
	return &recallLapFixture{
		repositories: repositories, retrieval: service,
		projectID: projectID, repositoryID: repositoryID, threadID: threadID,
	}
}

func (fixture *recallLapFixture) newTask(t *testing.T, key string) domain.TaskID {
	t.Helper()
	taskID, err := domain.NewTaskID()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fixture.repositories.CreateTask(t.Context(), storage.CreateTask{
		ID: taskID, ThreadID: fixture.threadID, RepositoryID: fixture.repositoryID,
		PolicyPreset: domain.PolicyPresetBalanced, ReasoningEffort: domain.ReasoningEffortStandard,
		RiskLevel: domain.RiskLevelRoutine, RequiredAssurance: domain.AssuranceLevelRuntimeOnly,
		IdempotencyKey: "recall-lap-task-" + key,
	}); err != nil {
		t.Fatal(err)
	}
	return taskID
}

func (fixture *recallLapFixture) openEpisode(t *testing.T, taskID domain.TaskID, key string) storage.Episode {
	t.Helper()
	episodeID, err := domain.NewEpisodeID()
	if err != nil {
		t.Fatal(err)
	}
	episode, err := fixture.repositories.OpenEpisode(t.Context(), storage.OpenEpisode{
		ID: episodeID, ProjectID: fixture.projectID, RepositoryID: fixture.repositoryID, TaskID: taskID,
		Attempt: 1, FingerprintSchemaVersion: 1,
		FingerprintHash:  strings.Repeat("d", 64),
		StartingRevision: "deadbeefcafefeed",
		IdempotencyKey:   "recall-lap-open-" + key,
	})
	if err != nil {
		t.Fatal(err)
	}
	return episode
}

// learn admits one fact the way every extractor admits one: the observing
// episode, and corroborated non-self-report evidence that justifies promotion.
func (fixture *recallLapFixture) learn(
	t *testing.T, taskID domain.TaskID, episode storage.Episode, argv []string, key string,
) storage.UpsertExtractedMemoryFactOutcome {
	t.Helper()
	return fixture.learnPurpose(t, taskID, episode, domain.CommandPurposeTest, argv, key)
}

// learnPurpose exists because two commands of the SAME purpose in the same
// repository occupy one normalized identity slot: the second would invalidate
// the first (M21-048) rather than sit beside it. A test that needs two live
// facts needs two purposes.
func (fixture *recallLapFixture) learnPurpose(
	t *testing.T,
	taskID domain.TaskID,
	episode storage.Episode,
	purpose domain.CommandPurpose,
	argv []string,
	key string,
) storage.UpsertExtractedMemoryFactOutcome {
	t.Helper()
	content, err := domain.NewReviewedCommandMemoryContent(domain.ReviewedCommandContent{
		Repository: fixture.repositoryID, Purpose: purpose, Argv: argv,
		WorkingDirectory: ".",
		Binding:          domain.RevisionBinding{Known: true, ExactRevision: "deadbeefcafefeed"},
	})
	if err != nil {
		t.Fatal(err)
	}
	outcome, err := fixture.repositories.UpsertExtractedMemoryFact(t.Context(), storage.UpsertExtractedMemoryFact{
		ProjectID: fixture.projectID, Content: content,
		DeterministicSeed: "recall-lap-" + key,
		SupportingEpisode: &episode.ID,
		Evidence: &storage.UpsertExtractedMemoryFactEvidence{
			Source: domain.EvidenceSourceKindAutomatedValidationRun, TaskID: taskID,
			ContentHash:     strings.Repeat("a", 64),
			EvidenceType:    "recall-lap-validation",
			SummaryRedacted: "the suite passed with this command",
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	return outcome
}

// learnFact admits a repository fact, whose identity slot is its CATEGORY --
// eight of those exist, against four command purposes, which is what makes it
// the only kind a test can produce more than four live instances of.
func (fixture *recallLapFixture) learnFact(
	t *testing.T,
	taskID domain.TaskID,
	episode storage.Episode,
	category domain.RepositoryFactCategory,
	statement string,
	key string,
) storage.UpsertExtractedMemoryFactOutcome {
	t.Helper()
	content, err := domain.NewRepositoryFactMemoryContent(domain.RepositoryFactContent{
		Repository: fixture.repositoryID, Category: category, Statement: statement,
		Binding: domain.RevisionBinding{Known: true, ExactRevision: "deadbeefcafefeed"},
	})
	if err != nil {
		t.Fatal(err)
	}
	outcome, err := fixture.repositories.UpsertExtractedMemoryFact(t.Context(), storage.UpsertExtractedMemoryFact{
		ProjectID: fixture.projectID, Content: content,
		DeterministicSeed: "recall-lap-fact-" + key,
		SupportingEpisode: &episode.ID,
		Evidence: &storage.UpsertExtractedMemoryFactEvidence{
			Source: domain.EvidenceSourceKindAutomatedValidationRun, TaskID: taskID,
			ContentHash:     strings.Repeat("b", 64),
			EvidenceType:    "recall-lap-fact",
			SummaryRedacted: "observed while the suite passed",
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	return outcome
}

func (fixture *recallLapFixture) fingerprint(t *testing.T) fingerprint.ExactFingerprint {
	t.Helper()
	value, err := fingerprint.BuildExactFingerprint(
		mustBuildForecastFingerprintInput(fixture.projectID, fixture.repositoryID))
	if err != nil {
		t.Fatal(err)
	}
	return value
}

// TestMemoryG13_RecallFires is the gate the whole milestone exists for.
func TestMemoryG13_RecallFires(t *testing.T) {
	ctx := context.Background()
	fixture := newRecallLapFixture(t)

	// ---- Run one: do the work, and learn from it.
	firstTask := fixture.newTask(t, "one")
	firstEpisode := fixture.openEpisode(t, firstTask, "one")
	learned := fixture.learn(t, firstTask, firstEpisode, []string{"go", "test", "./internal/widget/..."}, "one")
	if !learned.Created {
		t.Fatalf("run one learned nothing new: %#v", learned)
	}
	if learned.Maturity != domain.MaturityStateValidated {
		t.Fatalf("learned fact maturity = %q, want validated: nothing weaker can be recalled", learned.Maturity)
	}

	// The provenance half of the ledger: run one's episode is on record as
	// having produced this artifact.
	produced, err := fixture.repositories.ListMemoryArtifactsSupportedByEpisode(ctx, firstEpisode.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(produced) != 1 || produced[0] != learned.ArtifactID {
		t.Fatalf("episode one produced %v, want the artifact it established", produced)
	}

	// ---- Run two: a different task, in the same repository.
	secondTask := fixture.newTask(t, "two")
	secondEpisode := fixture.openEpisode(t, secondTask, "two")
	gate, err := fixture.retrieval.RunPreWorkGate(ctx, retrieval.PreWorkGateInput{
		QueryID: "recall-lap-query", ProjectID: fixture.projectID, TaskID: secondTask,
		Boundary: domain.MemoryQueryProjectBoundary{Project: fixture.projectID},
		Task:     fixture.fingerprint(t),
	})
	if err != nil {
		t.Fatal(err)
	}
	if gate.FellBack {
		t.Fatalf("run two fell back with %d considered: recall did not fire", gate.Considered)
	}
	var admitted bool
	for _, item := range gate.Eligible {
		if item.RevisionID == learned.RevisionID {
			admitted = true
		}
	}
	if !admitted {
		t.Fatalf("eligible = %#v, want the revision run one wrote", gate.Eligible)
	}

	// ---- Injection: what run two is actually shown.
	execution := AgentExecution{repositories: fixture.repositories}
	flight := execution.loadEligibleMemoryPreflight(ctx, secondTask, secondEpisode)
	if len(flight.presented) == 0 {
		t.Fatalf("nothing was presented to run two: %s", flight.summary())
	}
	var presented eligibleMemoryItem
	for _, item := range flight.presented {
		if item.revisionID == learned.RevisionID.String() {
			presented = item
		}
	}
	if presented.candidateID == "" {
		t.Fatalf("presented = %#v, want the revision run one wrote", flight.presented)
	}
	if !strings.Contains(presented.content, "go test") {
		t.Fatalf("presented content = %q, want run one's command in it", presented.content)
	}

	// ---- Influence: run two says what it did with it, and that is recorded.
	recorded, refused := execution.recordReportedInfluence(ctx, secondEpisode, flight,
		"Done.\ncodeflux-memory-influence {\"candidate_id\":\""+presented.candidateID+
			"\",\"action\":\"used\",\"justification\":\"ran the test command this project already established\"}")
	if recorded != 1 {
		t.Fatalf("recorded = %d refused = %d, want run two's use of the memory recorded", recorded, refused)
	}

	// ---- The ledger names the artifact...
	influence, err := fixture.repositories.ListEpisodeMemoryInfluence(ctx, secondEpisode.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(influence) != 1 || influence[0].CandidateID != presented.candidateID ||
		influence[0].Action != retrievalgate.AgentInfluenceActionUsed {
		t.Fatalf("influence ledger = %#v, want one recorded use of the presented candidate", influence)
	}

	// ...and it resolves back to the episode that supplied it. This is the
	// hand-off LAD-002 says has never happened.
	history, err := fixture.repositories.GetMemoryInfluenceHistory(ctx, learned.ArtifactID)
	if err != nil {
		t.Fatal(err)
	}
	if !history.Helped() {
		t.Fatalf("influence history = %#v, want the artifact recorded as having helped", history)
	}
}

// TestMemoryG13_ExposureIsRecordedAtInjection is the contamination half.
//
// Run two was SHOWN run one's fact, so run two can never afterwards serve as
// that fact's independent confirmation. The exposure has to be recorded at
// injection, because recording it at extraction would be recording it too late
// to matter.
func TestMemoryG13_ExposureIsRecordedAtInjection(t *testing.T) {
	ctx := context.Background()
	fixture := newRecallLapFixture(t)

	firstTask := fixture.newTask(t, "one")
	firstEpisode := fixture.openEpisode(t, firstTask, "one")
	learned := fixture.learn(t, firstTask, firstEpisode, []string{"go", "test", "./internal/widget/..."}, "one")

	// Before run two, nothing has been exposed to anything: producing an
	// artifact is provenance, not contamination.
	before, err := fixture.repositories.GetMemoryArtifactLineage(ctx, learned.ArtifactID)
	if err != nil {
		t.Fatal(err)
	}
	if len(before.SupportingEpisodes) != 0 {
		t.Fatalf("exposures before injection = %v, want none: the producing episode is not an exposure",
			before.SupportingEpisodes)
	}

	secondTask := fixture.newTask(t, "two")
	secondEpisode := fixture.openEpisode(t, secondTask, "two")
	if _, err := fixture.retrieval.RunPreWorkGate(ctx, retrieval.PreWorkGateInput{
		QueryID: "recall-lap-exposure-query", ProjectID: fixture.projectID, TaskID: secondTask,
		Boundary: domain.MemoryQueryProjectBoundary{Project: fixture.projectID},
		Task:     fixture.fingerprint(t),
	}); err != nil {
		t.Fatal(err)
	}
	execution := AgentExecution{repositories: fixture.repositories}
	if flight := execution.loadEligibleMemoryPreflight(ctx, secondTask, secondEpisode); len(flight.presented) == 0 {
		t.Fatalf("nothing was presented: %s", flight.summary())
	}

	after, err := fixture.repositories.GetMemoryArtifactLineage(ctx, learned.ArtifactID)
	if err != nil {
		t.Fatal(err)
	}
	var exposed bool
	for _, episodeID := range after.SupportingEpisodes {
		if episodeID == secondEpisode.ID {
			exposed = true
		}
	}
	if !exposed {
		t.Fatalf("exposures = %v, want run two recorded as having seen the fact", after.SupportingEpisodes)
	}
}

// TestMemoryG13_ASecondRunOnAnUnrelatedRepositoryRecallsNothing is the control.
//
// Without it, a test asserting "run two saw something" could pass on a
// retrieval that shows everything to everyone, which is not recall.
func TestMemoryG13_ASecondRunOnAnUnrelatedRepositoryRecallsNothing(t *testing.T) {
	ctx := context.Background()
	fixture := newRecallLapFixture(t)

	firstTask := fixture.newTask(t, "one")
	firstEpisode := fixture.openEpisode(t, firstTask, "one")
	fixture.learn(t, firstTask, firstEpisode, []string{"go", "test", "./internal/widget/..."}, "one")

	// A second project entirely: same shape of work, no shared history.
	other := newRecallLapFixture(t)
	otherTask := other.newTask(t, "other")
	gate, err := other.retrieval.RunPreWorkGate(ctx, retrieval.PreWorkGateInput{
		QueryID: "recall-lap-control-query", ProjectID: other.projectID, TaskID: otherTask,
		Boundary: domain.MemoryQueryProjectBoundary{Project: other.projectID},
		Task:     other.fingerprint(t),
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(gate.Eligible) != 0 {
		t.Fatalf("eligible = %#v, want nothing: another project's memory reached this run", gate.Eligible)
	}
	if !gate.FellBack {
		t.Fatal("a retrieval that found nothing recorded no fallback")
	}
}
