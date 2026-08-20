package storage

import (
	"strings"
	"testing"

	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/validation"
)

// MEM-042. The watch reads evidence the system already produces and files a
// contradiction when it refutes a live memory. The most important test in this
// file is the one asserting it does NOT fire on a failing test: a watch that
// treated every red build as a falsification would file a contradiction on
// almost every run and the curation queue would be noise inside a day.

// TestCommandInvocationFailed_ExcludesOrdinaryFailure is the predicate itself.
func TestCommandInvocationFailed_ExcludesOrdinaryFailure(t *testing.T) {
	for exitCode, want := range map[int]bool{
		0:   false, // passed
		1:   false, // tests failed -- the normal case, and NOT a falsification
		2:   false, // build failed
		125: false,
		126: true, // found but not executable
		127: true, // command not found
	} {
		if got := CommandInvocationFailed(validation.RunResult{ExitCode: exitCode}); got != want {
			t.Fatalf("CommandInvocationFailed(exit %d) = %v, want %v", exitCode, got, want)
		}
	}
}

// TestWatchForFalsifiedCommandMemory_FilesOnAnUninvokableCommand is the
// positive case: the memory names a command, the command could not be run, and
// that is a claim about the memory rather than about the code.
func TestWatchForFalsifiedCommandMemory_FilesOnAnUninvokableCommand(t *testing.T) {
	fixture := newFalsificationFixture(t, 6200, []string{"go", "test", "./..."})

	outcome, err := fixture.watch(t, []string{"go", "test", "./..."}, exitCodeCommandNotFound)
	if err != nil {
		t.Fatal(err)
	}
	if outcome.Examined != 1 {
		t.Fatalf("Examined = %d, want 1", outcome.Examined)
	}
	if len(outcome.ContradictionIDs) != 1 {
		t.Fatalf("ContradictionIDs = %v, want exactly one", outcome.ContradictionIDs)
	}

	open, err := fixture.repositories.HasOpenContradiction(t.Context(), fixture.artifactID)
	if err != nil {
		t.Fatal(err)
	}
	if !open {
		t.Fatal("the falsification did not leave an open contradiction against its subject")
	}
}

// TestWatchForFalsifiedCommandMemory_IgnoresAFailingTest is the load-bearing
// negative, and the reason this watch is narrow.
//
// `go test ./...` exiting 1 means the tests failed. That says nothing about
// whether it is the right command for this repository, and it is the normal
// outcome of a run in progress.
func TestWatchForFalsifiedCommandMemory_IgnoresAFailingTest(t *testing.T) {
	fixture := newFalsificationFixture(t, 6210, []string{"go", "test", "./..."})

	for _, exitCode := range []int{1, 2, 3, 125} {
		outcome, err := fixture.watch(t, []string{"go", "test", "./..."}, exitCode)
		if err != nil {
			t.Fatal(err)
		}
		if len(outcome.ContradictionIDs) != 0 {
			t.Fatalf("exit %d filed a contradiction; a failing check is not a falsified command", exitCode)
		}
	}
	open, err := fixture.repositories.HasOpenContradiction(t.Context(), fixture.artifactID)
	if err != nil {
		t.Fatal(err)
	}
	if open {
		t.Fatal("ordinary failures opened a contradiction")
	}
}

// TestWatchForFalsifiedCommandMemory_OnlyMatchesTheSameCommand: a memory about
// a different command is not evidence about this one.
func TestWatchForFalsifiedCommandMemory_OnlyMatchesTheSameCommand(t *testing.T) {
	fixture := newFalsificationFixture(t, 6220, []string{"go", "test", "./..."})

	outcome, err := fixture.watch(t, []string{"make", "build"}, exitCodeCommandNotFound)
	if err != nil {
		t.Fatal(err)
	}
	if outcome.Examined != 0 || len(outcome.ContradictionIDs) != 0 {
		t.Fatalf("outcome = %#v, want nothing: a different command was run", outcome)
	}
}

// TestWatchForFalsifiedCommandMemory_IsIdempotent: the watch runs on every
// result, so re-examining one must file nothing new. The key is derived from
// the evidence and the subject rather than from the moment of noticing.
func TestWatchForFalsifiedCommandMemory_IsIdempotent(t *testing.T) {
	fixture := newFalsificationFixture(t, 6230, []string{"go", "vet", "./..."})

	var ids []string
	for range 4 {
		outcome, err := fixture.watch(t, []string{"go", "vet", "./..."}, exitCodeCommandNotRunnable)
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, outcome.ContradictionIDs...)
	}
	for _, id := range ids[1:] {
		if id != ids[0] {
			t.Fatalf("re-examining one result produced a different contradiction: %v", ids)
		}
	}
	count, err := fixture.repositories.CountOpenContradictions(t.Context(), fixture.projectID)
	if err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatalf("open contradictions = %d after four passes over one result, want 1", count)
	}
}

// TestWatchForFalsifiedCommandMemory_SkipsMemoryThatAlreadyLostAuthority:
// filing a question about a memory nothing can act on adds a queue entry with
// no decision behind it.
func TestWatchForFalsifiedCommandMemory_SkipsMemoryThatAlreadyLostAuthority(t *testing.T) {
	fixture := newFalsificationFixture(t, 6240, []string{"go", "build", "./..."})
	// The fixture's artifact is at candidate, which is not authority-bearing.
	outcome, err := fixture.watch(t, []string{"go", "build", "./..."}, exitCodeCommandNotFound)
	if err != nil {
		t.Fatal(err)
	}
	if outcome.Examined != 0 || len(outcome.ContradictionIDs) != 0 {
		t.Fatalf("outcome = %#v, want nothing for a non-authority-bearing memory", outcome)
	}
}

// TestWatchForFalsifiedCommandMemory_RefusesAnIncompleteRequest: the watch
// writes a durable record naming evidence, so it must not be callable without
// the identities that record depends on.
func TestWatchForFalsifiedCommandMemory_RefusesAnIncompleteRequest(t *testing.T) {
	fixture := newFalsificationFixture(t, 6250, []string{"go", "test", "./..."})
	intent := validation.RunIntent{CommandDefinitionJSON: `{"arguments":["go","test","./..."]}`}
	result := validation.RunResult{ExitCode: exitCodeCommandNotFound}

	if _, err := fixture.repositories.WatchForFalsifiedCommandMemory(
		t.Context(), domain.ProjectID{}, fixture.repositoryID, intent, result, fixture.evidenceID,
	); err == nil {
		t.Fatal("a watch without a project must be refused")
	}
	if _, err := fixture.repositories.WatchForFalsifiedCommandMemory(
		t.Context(), fixture.projectID, fixture.repositoryID, intent, result, domain.EvidenceID{},
	); err == nil {
		t.Fatal("a falsification without evidence must be refused: the contradiction names it")
	}
}

// -----------------------------------------------------------------------

type falsificationFixture struct {
	repositories *Repositories
	projectID    domain.ProjectID
	repositoryID domain.RepositoryID
	artifactID   domain.MemoryArtifactID
	revisionID   domain.MemoryArtifactRevisionID
	evidenceID   domain.EvidenceID
	promoted     bool
}

// newFalsificationFixture creates one reviewed-command memory naming argv, and
// the evidence a falsification would cite.
func newFalsificationFixture(t *testing.T, seed int, argv []string) *falsificationFixture {
	t.Helper()
	repositories := openTestRepositories(t)
	projectID := testProjectID(t, seed)
	repositoryID := testRepositoryID(t, seed)
	mustCreateProjectRepository(t, repositories, projectID, repositoryID)

	artifactID, err := domain.NewMemoryArtifactID()
	if err != nil {
		t.Fatal(err)
	}
	revisionID, err := domain.NewMemoryArtifactRevisionID()
	if err != nil {
		t.Fatal(err)
	}
	content, err := domain.NewReviewedCommandMemoryContent(domain.ReviewedCommandContent{
		Repository: repositoryID, Purpose: domain.CommandPurposeTest, Argv: argv,
		WorkingDirectory: ".",
		Binding:          domain.RevisionBinding{Known: true, ExactRevision: "deadbeefcafefeed"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := repositories.CreateMemoryArtifact(t.Context(), CreateMemoryArtifact{
		ArtifactID: artifactID, RevisionID: revisionID, ProjectID: projectID,
		Content: content, IdempotencyKey: revisionID.String(),
	}); err != nil {
		t.Fatal(err)
	}

	fixture := &falsificationFixture{
		repositories: repositories, projectID: projectID, repositoryID: repositoryID,
		artifactID: artifactID, revisionID: revisionID,
	}
	fixture.evidenceID = mustCreateFalsificationEvidence(t, fixture, seed)
	return fixture
}

// promote gives the memory authority, which the watch requires before it will
// file anything. Called by every test except the one proving a
// non-authority-bearing memory is skipped.
func (fixture *falsificationFixture) promote(t *testing.T) {
	t.Helper()
	if fixture.promoted {
		return
	}
	if err := fixture.repositories.RecordMemoryArtifactSupportingEvidence(
		t.Context(), fixture.revisionID, domain.SupportingEvidenceRecord{
			Evidence: fixture.evidenceID,
			Source:   domain.EvidenceSourceKindAutomatedValidationRun,
			Strength: domain.EvidenceStrengthCorroborated,
		}); err != nil {
		t.Fatal(err)
	}
	if _, err := fixture.repositories.TransitionMemoryArtifactMaturity(
		t.Context(), TransitionMemoryArtifactMaturity{
			RevisionID: fixture.revisionID,
			From:       domain.MaturityStateCandidate, To: domain.MaturityStateValidated,
			IdempotencyKey: "falsification-fixture-promote",
		}); err != nil {
		t.Fatal(err)
	}
	fixture.promoted = true
}

func (fixture *falsificationFixture) watch(
	t *testing.T,
	argv []string,
	exitCode int,
) (FalsificationWatchOutcome, error) {
	t.Helper()
	// Every test but the authority one wants a live memory to contradict.
	if !strings.Contains(t.Name(), "AlreadyLostAuthority") {
		fixture.promote(t)
	}
	definition := `{"arguments":["` + strings.Join(argv, `","`) + `"]}`
	return fixture.repositories.WatchForFalsifiedCommandMemory(
		t.Context(), fixture.projectID, fixture.repositoryID,
		validation.RunIntent{CommandDefinitionJSON: definition},
		validation.RunResult{ExitCode: exitCode},
		fixture.evidenceID,
	)
}

func mustCreateFalsificationEvidence(t *testing.T, fixture *falsificationFixture, seed int) domain.EvidenceID {
	t.Helper()
	threadID := testThreadID(t, seed+1)
	if _, err := fixture.repositories.CreateThread(t.Context(), CreateThread{
		ID: threadID, ProjectID: fixture.projectID, RepositoryID: fixture.repositoryID,
		Title: "Falsification fixture",
	}); err != nil {
		t.Fatal(err)
	}
	task, err := fixture.repositories.CreateTask(t.Context(), CreateTask{
		ID: testTaskID(t, seed+2), ThreadID: threadID, RepositoryID: fixture.repositoryID,
		PolicyPreset: domain.PolicyPresetBalanced, ReasoningEffort: domain.ReasoningEffortStandard,
		RiskLevel: domain.RiskLevelRoutine, RequiredAssurance: domain.AssuranceLevelRuntimeOnly,
		IdempotencyKey: "falsification-fixture-task",
	})
	if err != nil {
		t.Fatal(err)
	}
	validationID, err := domain.NewValidationID()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fixture.repositories.CreateValidation(t.Context(), CreateValidation{
		ID: validationID, TaskID: task.ID, State: domain.ValidationStateFailed,
		Severity: domain.ValidationSeverityBlocking, ProfileName: "falsification-fixture",
	}); err != nil {
		t.Fatal(err)
	}
	evidenceID, err := domain.NewEvidenceID()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fixture.repositories.CreateEvidence(t.Context(), CreateEvidence{
		ID: evidenceID, ValidationID: validationID, TaskID: task.ID,
		AssuranceLevel: domain.AssuranceLevelRuntimeOnly,
		EvidenceType:   "command-invocation-failure", ContentHash: strings.Repeat("e", 64),
	}); err != nil {
		t.Fatal(err)
	}
	return evidenceID
}
