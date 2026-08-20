package coordinator

import (
	"path/filepath"
	"strings"
	"testing"

	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/storage"
)

// MEM-050. The branch predicate is only worth having where injection happens:
// these tests drive loadEligibleMemoryPreflight itself, so a candidate the
// eligibility gate genuinely admitted is what the branch rule then decides on.

type branchVisibilityFixture struct {
	repositories *storage.Repositories
	execution    AgentExecution
	projectID    domain.ProjectID
	repositoryID domain.RepositoryID
	taskID       domain.TaskID
	episode      storage.Episode
	queryID      string
	candidates   int
}

func newBranchVisibilityFixture(t *testing.T, seed int) *branchVisibilityFixture {
	t.Helper()
	ctx := t.Context()

	repositories, _ := mustOpenRetrievalRepositories(t)
	projectID, repositoryID := mustCreateForecastFixtureProjectAndRepository(t, repositories)
	taskID, err := domain.NewTaskID()
	if err != nil {
		t.Fatal(err)
	}
	mustCreateForecastFixtureTask(t, repositories, projectID, repositoryID, taskID)

	queryID := "branch-visibility-query-" + taskID.String()
	if err := repositories.CreateMemoryRetrievalQuery(ctx, storage.CreateMemoryRetrievalQuery{
		ID: queryID, ProjectID: projectID, TaskID: &taskID, FingerprintSchemaVersion: 1,
		QueryKind: storage.RetrievalQueryExactIdentity,
	}); err != nil {
		t.Fatal(err)
	}
	fixture := &branchVisibilityFixture{
		repositories: repositories,
		execution:    AgentExecution{repositories: repositories},
		projectID:    projectID, repositoryID: repositoryID, taskID: taskID,
		queryID: queryID,
	}
	fixture.episode = mustOpenExposureEpisode(t, repositories, projectID, repositoryID, taskID, seed)
	return fixture
}

// eligible mints one artifact, promotes it to the maturity production gives it,
// and logs it as an undecided candidate -- which is what makes it eligible.
func (fixture *branchVisibilityFixture) eligible(
	t *testing.T, statement string, branch string,
) domain.MemoryArtifactID {
	t.Helper()
	ctx := t.Context()

	artifactID, err := domain.NewMemoryArtifactID()
	if err != nil {
		t.Fatal(err)
	}
	revisionID, err := domain.NewMemoryArtifactRevisionID()
	if err != nil {
		t.Fatal(err)
	}
	content, err := domain.NewRepositoryFactMemoryContent(domain.RepositoryFactContent{
		Repository: fixture.repositoryID, Category: domain.RepositoryFactCategoryTestCommand,
		Statement: statement,
		Binding:   domain.RevisionBinding{Known: true, ExactRevision: "deadbeefcafefeed"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fixture.repositories.CreateMemoryArtifact(ctx, storage.CreateMemoryArtifact{
		ArtifactID: artifactID, RevisionID: revisionID, ProjectID: fixture.projectID,
		Content: content, IdempotencyKey: revisionID.String(), BindingBranch: branch,
	}); err != nil {
		t.Fatal(err)
	}
	mustPromoteFixtureArtifactToValidated(t, fixture.repositories, fixture.taskID, revisionID)

	fixture.candidates++
	if err := fixture.repositories.CreateMemoryRetrievalCandidate(ctx, storage.CreateMemoryRetrievalCandidate{
		ID:       "branch-visibility-candidate-" + revisionID.String(),
		QueryID:  fixture.queryID,
		Rank:     fixture.candidates,
		Channels: []storage.MemoryRetrievalCandidateSource{storage.RetrievalCandidateExactMatch},
		//nolint:exhaustruct // the remaining fields are the gate's, not this fixture's.
		RevisionID: revisionID,
	}); err != nil {
		t.Fatal(err)
	}
	return artifactID
}

// onBranch binds this task's worktree to a branch, which is where
// loadEligibleMemoryPreflight reads the run's branch from.
func (fixture *branchVisibilityFixture) onBranch(t *testing.T, branch string, seed int) {
	t.Helper()
	if _, err := fixture.repositories.CreateWorktreeBinding(t.Context(), storage.CreateWorktreeBinding{
		WorkspaceID:  mustBranchVisibilityWorkspaceID(t),
		TaskID:       fixture.taskID,
		RepositoryID: fixture.repositoryID,
		BaseRevision: strings.Repeat("a", 40),
		HeadRevision: strings.Repeat("a", 40),
		BranchName:   branch,
		WorktreePath: filepath.Join(t.TempDir(), "worktree"),
	}); err != nil {
		t.Fatal(err)
	}
}

func mustBranchVisibilityWorkspaceID(t *testing.T) domain.WorkspaceID {
	t.Helper()
	workspaceID, err := domain.NewWorkspaceID()
	if err != nil {
		t.Fatal(err)
	}
	return workspaceID
}

func presentedStatements(t *testing.T, flight eligibleMemoryPreflight) string {
	t.Helper()
	var body strings.Builder
	for _, item := range flight.presented {
		body.WriteString(item.content)
		body.WriteString("\n")
	}
	return body.String()
}

// TestLoadEligibleMemoryPreflight_HidesAnotherBranchsFact is the rule.
//
// A fact extracted on a branch is bound to a commit that may never reach the
// default branch. Until it does, it describes a world only that branch is in.
func TestLoadEligibleMemoryPreflight_HidesAnotherBranchsFact(t *testing.T) {
	ctx := t.Context()
	fixture := newBranchVisibilityFixture(t, 7200)
	fixture.eligible(t, "go test ./... is the project-wide command", "")
	fixture.eligible(t, "go test -race ./... is what the other branch found", "feature/other")
	fixture.onBranch(t, "feature/mine", 7201)

	flight := fixture.execution.loadEligibleMemoryPreflight(ctx, fixture.taskID, fixture.episode)
	if len(flight.presented) != 1 {
		t.Fatalf("presented %d item(s), want only the project-wide fact:\n%s",
			len(flight.presented), presentedStatements(t, flight))
	}
	if strings.Contains(presentedStatements(t, flight), "other branch") {
		t.Fatal("a run on feature/mine was shown a fact learned on feature/other")
	}
	if flight.considered != 2 {
		t.Fatalf("considered = %d, want both candidates counted before the branch rule ran", flight.considered)
	}
}

// TestLoadEligibleMemoryPreflight_ShowsThisBranchsOwnFact: the scope confines a
// fact to its branch; it does not hide it from the branch that learned it.
func TestLoadEligibleMemoryPreflight_ShowsThisBranchsOwnFact(t *testing.T) {
	ctx := t.Context()
	fixture := newBranchVisibilityFixture(t, 7210)
	fixture.eligible(t, "go test ./... is the project-wide command", "")
	fixture.eligible(t, "go test -race ./... is what this branch found", "feature/mine")
	fixture.onBranch(t, "feature/mine", 7211)

	flight := fixture.execution.loadEligibleMemoryPreflight(ctx, fixture.taskID, fixture.episode)
	if len(flight.presented) != 2 {
		t.Fatalf("presented %d item(s), want both:\n%s",
			len(flight.presented), presentedStatements(t, flight))
	}
}

// TestLoadEligibleMemoryPreflight_UnknownBranchSeesProjectWideOnly: an unknown
// branch is not every branch.
//
// A run with no worktree binding cannot be shown branch-scoped memory, because
// nothing establishes that it is on the branch that produced it -- but the
// project-wide set is exactly what such a run could always see.
func TestLoadEligibleMemoryPreflight_UnknownBranchSeesProjectWideOnly(t *testing.T) {
	ctx := t.Context()
	fixture := newBranchVisibilityFixture(t, 7220)
	fixture.eligible(t, "go test ./... is the project-wide command", "")
	fixture.eligible(t, "go test -race ./... is what a branch found", "feature/other")

	flight := fixture.execution.loadEligibleMemoryPreflight(ctx, fixture.taskID, fixture.episode)
	if len(flight.presented) != 1 {
		t.Fatalf("presented %d item(s), want the project-wide fact only:\n%s",
			len(flight.presented), presentedStatements(t, flight))
	}
	if strings.Contains(presentedStatements(t, flight), "branch found") {
		t.Fatal("a run whose branch is unknown was shown branch-scoped memory")
	}
}

// TestLoadEligibleMemoryPreflight_HidesAFactThisBranchSuperseded is the
// consequence of refusing a branch the power to invalidate project-wide memory.
//
// The stale fact survives for every other run, so the branch that measured it
// wrong would otherwise be shown the claim and its replacement together.
func TestLoadEligibleMemoryPreflight_HidesAFactThisBranchSuperseded(t *testing.T) {
	ctx := t.Context()
	fixture := newBranchVisibilityFixture(t, 7230)
	projectWide := fixture.eligible(t, "go test ./... is the project-wide command", "")
	successor := fixture.eligible(t, "go test -race ./... replaces it on this branch", "feature/mine")
	if err := fixture.repositories.RecordMemoryArtifactDerivedFrom(ctx, successor, projectWide); err != nil {
		t.Fatal(err)
	}
	fixture.onBranch(t, "feature/mine", 7231)

	flight := fixture.execution.loadEligibleMemoryPreflight(ctx, fixture.taskID, fixture.episode)
	if len(flight.presented) != 1 {
		t.Fatalf("presented %d item(s), want the successor alone:\n%s",
			len(flight.presented), presentedStatements(t, flight))
	}
	if !strings.Contains(presentedStatements(t, flight), "replaces it") {
		t.Fatalf("the branch's own successor was hidden instead of the fact it supersedes:\n%s",
			presentedStatements(t, flight))
	}
}

// TestLoadEligibleMemoryPreflight_SupersessionHidesNothingElsewhere: one
// branch's disagreement must not cost every other run the fact.
func TestLoadEligibleMemoryPreflight_SupersessionHidesNothingElsewhere(t *testing.T) {
	ctx := t.Context()
	fixture := newBranchVisibilityFixture(t, 7240)
	projectWide := fixture.eligible(t, "go test ./... is the project-wide command", "")
	successor := fixture.eligible(t, "go test -race ./... replaces it on another branch", "feature/other")
	if err := fixture.repositories.RecordMemoryArtifactDerivedFrom(ctx, successor, projectWide); err != nil {
		t.Fatal(err)
	}
	fixture.onBranch(t, "feature/mine", 7241)

	flight := fixture.execution.loadEligibleMemoryPreflight(ctx, fixture.taskID, fixture.episode)
	if len(flight.presented) != 1 {
		t.Fatalf("presented %d item(s), want the project-wide fact:\n%s",
			len(flight.presented), presentedStatements(t, flight))
	}
	if !strings.Contains(presentedStatements(t, flight), "project-wide command") {
		t.Fatalf("another branch's supersession hid the fact from an unrelated run:\n%s",
			presentedStatements(t, flight))
	}
}
