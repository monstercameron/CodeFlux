package storage

import (
	"testing"

	"codeflux.dev/codeflux/internal/domain"
)

// MEM-050. Runs execute in worktrees on branches and RevisionBinding names
// commits with no branch concept, so a fact extracted on a feature branch was
// visible to every run in the project regardless of whether that branch ever
// merged.

// mustCreateBranchScopedArtifact mints an artifact scoped to a branch.
//
// Scope is set at CREATION, not by a later update: it widens on merge and never
// narrows, so an artifact born default-scoped could never afterwards be
// confined to a branch. That rule is right and it makes the starting point
// matter.
func mustCreateBranchScopedArtifact(
	t *testing.T,
	fixture *branchScopeFixture,
	seed int,
	branch string,
	statement string,
) domain.MemoryArtifactID {
	t.Helper()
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
	if _, err := fixture.repositories.CreateMemoryArtifact(t.Context(), CreateMemoryArtifact{
		ArtifactID: artifactID, RevisionID: revisionID, ProjectID: fixture.projectID,
		Content: content, IdempotencyKey: revisionID.String(), BindingBranch: branch,
	}); err != nil {
		t.Fatal(err)
	}
	return artifactID
}

type branchScopeFixture struct {
	repositories *Repositories
	projectID    domain.ProjectID
	repositoryID domain.RepositoryID
	artifactID   domain.MemoryArtifactID
}

func newBranchScopeFixture(t *testing.T, seed int) *branchScopeFixture {
	t.Helper()
	repositories := openTestRepositories(t)
	projectID := testProjectID(t, seed)
	repositoryID := testRepositoryID(t, seed)
	mustCreateProjectRepository(t, repositories, projectID, repositoryID)
	return &branchScopeFixture{
		repositories: repositories, projectID: projectID, repositoryID: repositoryID,
		artifactID: createMemoryArtifactFixture(t, repositories, projectID, repositoryID, seed),
	}
}

// TestMemoryArtifactVisibleOnBranch_IsTheRetrievalPredicate: expressed once so
// a callsite cannot compare against a literal and get it subtly wrong.
func TestMemoryArtifactVisibleOnBranch_IsTheRetrievalPredicate(t *testing.T) {
	for name, testCase := range map[string]struct {
		scope          MemoryBranchScope
		artifactBranch string
		runBranch      string
		wantVisible    bool
	}{
		"default is visible everywhere":        {MemoryScopeDefault, "", "feature/a", true},
		"default is visible on the default":    {MemoryScopeDefault, "", "main", true},
		"branch is visible on its own branch":  {MemoryScopeBranch, "feature/a", "feature/a", true},
		"branch is hidden from another":        {MemoryScopeBranch, "feature/a", "feature/b", false},
		"branch is hidden from the default":    {MemoryScopeBranch, "feature/a", "main", false},
		"branch with no name is never visible": {MemoryScopeBranch, "", "feature/a", false},
	} {
		got := MemoryArtifactVisibleOnBranch(testCase.scope, testCase.artifactBranch, testCase.runBranch)
		if got != testCase.wantVisible {
			t.Fatalf("%s: visible = %v, want %v", name, got, testCase.wantVisible)
		}
	}
}

// TestSetMemoryArtifactBranchScope_RefusesAnAmbiguousShape: a default-scoped row
// carrying a branch name is ambiguous about which of the two facts it asserts.
func TestSetMemoryArtifactBranchScope_RefusesAnAmbiguousShape(t *testing.T) {
	ctx := t.Context()
	fixture := newBranchScopeFixture(t, 7000)

	if err := fixture.repositories.SetMemoryArtifactBranchScope(
		ctx, fixture.artifactID, MemoryScopeBranch, "",
	); err == nil {
		t.Fatal("a branch-scoped artifact with no branch name was accepted")
	}
	if err := fixture.repositories.SetMemoryArtifactBranchScope(
		ctx, fixture.artifactID, MemoryScopeDefault, "feature/a",
	); err == nil {
		t.Fatal("a default-scoped artifact naming a branch was accepted")
	}
	if err := fixture.repositories.SetMemoryArtifactBranchScope(
		ctx, fixture.artifactID, "somewhere-else", "feature/a",
	); err == nil {
		t.Fatal("an undeclared scope was accepted")
	}
}

// TestPromoteMemoryArtifactsOnMerge_WidensOnlyThatBranch is the merge event.
func TestPromoteMemoryArtifactsOnMerge_WidensOnlyThatBranch(t *testing.T) {
	ctx := t.Context()
	fixture := newBranchScopeFixture(t, 7010)
	onA := mustCreateBranchScopedArtifact(t, fixture, 7012, "feature/a", "learned on branch a")
	onB := mustCreateBranchScopedArtifact(t, fixture, 7013, "feature/b", "learned on branch b")

	widened, err := fixture.repositories.PromoteMemoryArtifactsOnMerge(ctx, fixture.projectID, "feature/a")
	if err != nil {
		t.Fatal(err)
	}
	if widened != 1 {
		t.Fatalf("widened = %d, want 1: only the merged branch's facts widen", widened)
	}

	scope, branch, err := fixture.repositories.GetMemoryArtifactBranchScope(ctx, onA)
	if err != nil {
		t.Fatal(err)
	}
	if scope != MemoryScopeDefault || branch != "" {
		t.Fatalf("scope = %q branch = %q, want default with no branch", scope, branch)
	}
	// The unmerged branch is untouched.
	otherScope, otherBranch, err := fixture.repositories.GetMemoryArtifactBranchScope(ctx, onB)
	if err != nil {
		t.Fatal(err)
	}
	if otherScope != MemoryScopeBranch || otherBranch != "feature/b" {
		t.Fatalf("an unrelated branch's fact widened: scope=%q branch=%q", otherScope, otherBranch)
	}
}

// TestCreateMemoryArtifact_ScopesToItsBranch: a fact extracted on a branch is
// born branch-scoped, because it can never be confined to one afterwards.
func TestCreateMemoryArtifact_ScopesToItsBranch(t *testing.T) {
	ctx := t.Context()
	fixture := newBranchScopeFixture(t, 7060)
	onBranch := mustCreateBranchScopedArtifact(t, fixture, 7061, "feature/x", "learned on a branch")

	scope, branch, err := fixture.repositories.GetMemoryArtifactBranchScope(ctx, onBranch)
	if err != nil {
		t.Fatal(err)
	}
	if scope != MemoryScopeBranch || branch != "feature/x" {
		t.Fatalf("scope = %q branch = %q, want branch-scoped to feature/x", scope, branch)
	}
	if MemoryArtifactVisibleOnBranch(scope, branch, "main") {
		t.Fatal("a branch-scoped fact was visible to a run on the default branch")
	}
	if !MemoryArtifactVisibleOnBranch(scope, branch, "feature/x") {
		t.Fatal("a branch-scoped fact was invisible to its own branch")
	}
}

// TestPromoteMemoryArtifactsOnMerge_ReportsZeroDistinctly: "the merge promoted
// nothing" and "the merge was never observed" are different facts, and a caller
// that cannot tell them apart will believe the wrong one.
func TestPromoteMemoryArtifactsOnMerge_ReportsZeroDistinctly(t *testing.T) {
	ctx := t.Context()
	fixture := newBranchScopeFixture(t, 7020)

	widened, err := fixture.repositories.PromoteMemoryArtifactsOnMerge(ctx, fixture.projectID, "feature/never-used")
	if err != nil {
		t.Fatal(err)
	}
	if widened != 0 {
		t.Fatalf("widened = %d, want 0", widened)
	}
}

// TestMemoryArtifactBranchScope_WidensOnlyNeverNarrows: nothing un-merges a
// commit, so there is no event that would justify narrowing, and narrowing
// would hide a fact from runs that can legitimately use it.
func TestMemoryArtifactBranchScope_WidensOnlyNeverNarrows(t *testing.T) {
	ctx := t.Context()
	fixture := newBranchScopeFixture(t, 7030)

	// A new artifact defaults to `default` scope.
	scope, _, err := fixture.repositories.GetMemoryArtifactBranchScope(ctx, fixture.artifactID)
	if err != nil {
		t.Fatal(err)
	}
	if scope != MemoryScopeDefault {
		t.Fatalf("a new artifact starts at %q, want default", scope)
	}

	// And it cannot be narrowed afterwards, which is why scope is a creation
	// parameter rather than something set later.
	if err := fixture.repositories.SetMemoryArtifactBranchScope(
		ctx, fixture.artifactID, MemoryScopeBranch, "feature/a",
	); err == nil {
		t.Fatal("a default-scoped artifact was narrowed to a branch")
	}
}

// TestMemoryArtifactBranchScope_ShapeIsAlsoATrigger: the Go check is the
// readable half, and raw SQL must not be able to create the ambiguous shape it
// refuses.
func TestMemoryArtifactBranchScope_ShapeIsAlsoATrigger(t *testing.T) {
	ctx := t.Context()
	fixture := newBranchScopeFixture(t, 7040)

	if _, err := fixture.repositories.database.sql.ExecContext(ctx,
		`UPDATE memory_artifacts SET binding_scope = 'branch', binding_branch = NULL WHERE id = ?`,
		fixture.artifactID,
	); err == nil {
		t.Fatal("raw SQL created a branch-scoped artifact with no branch name")
	}
	if _, err := fixture.repositories.database.sql.ExecContext(ctx,
		`UPDATE memory_artifacts SET binding_scope = 'default', binding_branch = 'feature/a' WHERE id = ?`,
		fixture.artifactID,
	); err == nil {
		t.Fatal("raw SQL created a default-scoped artifact naming a branch")
	}
}

// TestMemoryArtifactBranchScope_ExistingRowsDefaultToProjectWide: every
// artifact in the store predates branch scoping and has been visible
// project-wide since it was minted. Narrowing them retroactively would hide
// memory runs have already been using, which is a bigger change than a
// migration should make silently.
func TestMemoryArtifactBranchScope_ExistingRowsDefaultToProjectWide(t *testing.T) {
	ctx := t.Context()
	fixture := newBranchScopeFixture(t, 7050)

	scope, branch, err := fixture.repositories.GetMemoryArtifactBranchScope(ctx, fixture.artifactID)
	if err != nil {
		t.Fatal(err)
	}
	if scope != MemoryScopeDefault || branch != "" {
		t.Fatalf("scope = %q branch = %q, want project-wide default", scope, branch)
	}
	if !MemoryArtifactVisibleOnBranch(scope, branch, "any/branch") {
		t.Fatal("an existing artifact became invisible to a run")
	}
}

// TestUpsertExtractedMemoryFact_BranchObservationDoesNotInvalidateProjectWide is
// MEM-050's correctness rule, and the memory loss it prevents.
//
// A branch that changes the test command must not destroy the fact every other
// run is still correctly using: that branch may never merge.
func TestUpsertExtractedMemoryFact_BranchObservationDoesNotInvalidateProjectWide(t *testing.T) {
	ctx := t.Context()
	fixture := newBranchScopeFixture(t, 7100)

	projectWide, err := fixture.repositories.UpsertExtractedMemoryFact(ctx, UpsertExtractedMemoryFact{
		ProjectID:         fixture.projectID,
		Content:           testGoTestReviewedCommandContent(t, fixture.repositoryID, []string{"go", "test", "./..."}),
		DeterministicSeed: "branch-scope-project-wide",
	})
	if err != nil {
		t.Fatal(err)
	}

	onBranch, err := fixture.repositories.UpsertExtractedMemoryFact(ctx, UpsertExtractedMemoryFact{
		ProjectID:         fixture.projectID,
		Content:           testGoTestReviewedCommandContent(t, fixture.repositoryID, []string{"go", "test", "-race", "./..."}),
		DeterministicSeed: "branch-scope-on-branch",
		BindingBranch:     "feature/race",
	})
	if err != nil {
		t.Fatal(err)
	}
	if !onBranch.Created {
		t.Fatalf("branch observation = %#v, want a fresh branch-scoped fact", onBranch)
	}
	if onBranch.InvalidatedPriorArtifactID != nil {
		t.Fatal("a branch observation invalidated a project-wide fact")
	}
	if onBranch.SupersededPriorArtifactID == nil || *onBranch.SupersededPriorArtifactID != projectWide.ArtifactID {
		t.Fatalf("supersession went unreported: %#v", onBranch)
	}

	// The project-wide fact is still live for every run that is not on that
	// branch.
	prior, err := fixture.repositories.GetLatestMemoryArtifactRevision(ctx, projectWide.ArtifactID)
	if err != nil {
		t.Fatal(err)
	}
	if !prior.Maturity.CanReachAuthority() {
		t.Fatalf("the project-wide fact is %q: a branch that may never merge killed it", prior.Maturity)
	}

	// And the successor is scoped to the branch that observed it.
	scope, branch, err := fixture.repositories.GetMemoryArtifactBranchScope(ctx, onBranch.ArtifactID)
	if err != nil {
		t.Fatal(err)
	}
	if scope != MemoryScopeBranch || branch != "feature/race" {
		t.Fatalf("successor scope = %q branch = %q, want branch-scoped to feature/race", scope, branch)
	}

	// On the branch that superseded it, the stale claim is hidden: that run
	// must not be shown both the claim it measured wrong and its replacement.
	superseded, err := fixture.repositories.MemoryArtifactSupersededOnBranch(ctx, projectWide.ArtifactID, "feature/race")
	if err != nil {
		t.Fatal(err)
	}
	if !superseded {
		t.Fatal("the branch that superseded the project-wide fact is still shown it")
	}
	// Everywhere else it stands.
	elsewhere, err := fixture.repositories.MemoryArtifactSupersededOnBranch(ctx, projectWide.ArtifactID, "main")
	if err != nil {
		t.Fatal(err)
	}
	if elsewhere {
		t.Fatal("one branch's supersession hid a project-wide fact from every other branch")
	}
}

// TestUpsertExtractedMemoryFact_DefaultObservationStillInvalidates: the guard is
// about branch observations only. An extraction that speaks for the project
// keeps M21-048's power to retire what it contradicts.
func TestUpsertExtractedMemoryFact_DefaultObservationStillInvalidates(t *testing.T) {
	ctx := t.Context()
	fixture := newBranchScopeFixture(t, 7110)

	first, err := fixture.repositories.UpsertExtractedMemoryFact(ctx, UpsertExtractedMemoryFact{
		ProjectID:         fixture.projectID,
		Content:           testGoTestReviewedCommandContent(t, fixture.repositoryID, []string{"go", "test", "./..."}),
		DeterministicSeed: "default-observation-first",
	})
	if err != nil {
		t.Fatal(err)
	}
	second, err := fixture.repositories.UpsertExtractedMemoryFact(ctx, UpsertExtractedMemoryFact{
		ProjectID:         fixture.projectID,
		Content:           testGoTestReviewedCommandContent(t, fixture.repositoryID, []string{"go", "test", "-count=1", "./..."}),
		DeterministicSeed: "default-observation-second",
	})
	if err != nil {
		t.Fatal(err)
	}
	if second.InvalidatedPriorArtifactID == nil || *second.InvalidatedPriorArtifactID != first.ArtifactID {
		t.Fatalf("a project-wide observation stopped invalidating what it contradicts: %#v", second)
	}
	prior, err := fixture.repositories.GetLatestMemoryArtifactRevision(ctx, first.ArtifactID)
	if err != nil {
		t.Fatal(err)
	}
	if prior.Maturity.CanReachAuthority() {
		t.Fatalf("the contradicted fact is still live at %q", prior.Maturity)
	}
}

// TestUpsertExtractedMemoryFact_BranchObservationOnABranchFactInvalidatesIt: the
// guard protects PROJECT-WIDE memory. A branch correcting its own earlier
// finding is the ordinary case and keeps ordinary behaviour.
func TestUpsertExtractedMemoryFact_BranchObservationOnABranchFactInvalidatesIt(t *testing.T) {
	ctx := t.Context()
	fixture := newBranchScopeFixture(t, 7120)

	first, err := fixture.repositories.UpsertExtractedMemoryFact(ctx, UpsertExtractedMemoryFact{
		ProjectID:         fixture.projectID,
		Content:           testGoTestReviewedCommandContent(t, fixture.repositoryID, []string{"go", "test", "./..."}),
		DeterministicSeed: "branch-corrects-itself-first",
		BindingBranch:     "feature/a",
	})
	if err != nil {
		t.Fatal(err)
	}
	second, err := fixture.repositories.UpsertExtractedMemoryFact(ctx, UpsertExtractedMemoryFact{
		ProjectID:         fixture.projectID,
		Content:           testGoTestReviewedCommandContent(t, fixture.repositoryID, []string{"go", "test", "-short", "./..."}),
		DeterministicSeed: "branch-corrects-itself-second",
		BindingBranch:     "feature/a",
	})
	if err != nil {
		t.Fatal(err)
	}
	if second.InvalidatedPriorArtifactID == nil || *second.InvalidatedPriorArtifactID != first.ArtifactID {
		t.Fatalf("a branch could not correct its own earlier finding: %#v", second)
	}
}

// TestMemoryArtifactSupersededOnBranch_AnswersNoWithoutABranch: an unknown
// branch is not every branch. Asking with no branch must not hide a fact.
func TestMemoryArtifactSupersededOnBranch_AnswersNoWithoutABranch(t *testing.T) {
	fixture := newBranchScopeFixture(t, 7130)
	superseded, err := fixture.repositories.MemoryArtifactSupersededOnBranch(t.Context(), fixture.artifactID, "")
	if err != nil {
		t.Fatal(err)
	}
	if superseded {
		t.Fatal("a fact was hidden from a run whose branch is unknown")
	}
}
