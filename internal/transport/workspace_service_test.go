package transport

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	codefluxv1 "codeflux.dev/codeflux/api/gen/codeflux/v1"
	"codeflux.dev/codeflux/internal/domain"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// stubWorkspaceApplication answers the narrow surface the service reads.
type stubWorkspaceApplication struct {
	repositories []RepositoryRecord
	// page, when its Repositories field is set, overrides repositories and
	// carries the page-level facts (HasMore, Clamped, ...) a test wants to
	// assert on. Most tests only care about the rows, so repositories stays
	// the simple path.
	page  RepositoryPage
	scope WorkspaceRecord
	err   error
	// openErr is what OpenWorkspace returns, kept separate from err so a test
	// can refuse an open while the read paths still answer normally.
	openErr   error
	requested int
	// gitState is what the working tree says, and gitErr is Git declining to
	// answer. They are separate from err because an inspection must still
	// return the repository when only the live read fails.
	gitState RepositoryGitState
	gitErr   error
}

func (stub *stubWorkspaceApplication) ReadRepositoryState(
	_ context.Context, _ RepositoryRecord,
) (RepositoryGitState, error) {
	return stub.gitState, stub.gitErr
}

func (stub *stubWorkspaceApplication) ListRepositories(
	_ context.Context, limit int,
) (RepositoryPage, error) {
	stub.requested = limit
	if stub.err != nil {
		return RepositoryPage{}, stub.err
	}
	if stub.page.Repositories == nil && len(stub.repositories) > 0 {
		return RepositoryPage{Repositories: stub.repositories}, nil
	}
	return stub.page, nil
}

func (stub *stubWorkspaceApplication) GetRepository(
	_ context.Context, _ domain.RepositoryID,
) (RepositoryRecord, error) {
	if stub.err != nil {
		return RepositoryRecord{}, stub.err
	}
	if len(stub.repositories) == 0 {
		return RepositoryRecord{}, ErrWorkspaceTargetNotFound
	}
	return stub.repositories[0], nil
}

func (stub *stubWorkspaceApplication) GetWorkspaceScope(
	_ context.Context, _ domain.WorkspaceID,
) (WorkspaceRecord, error) {
	if stub.err != nil {
		return WorkspaceRecord{}, stub.err
	}
	return stub.scope, nil
}

// OpenWorkspace lets the stub stand in for the real application after
// AUDIT-016a widened the port. openErr is what the application would have
// returned, so the service's mapping from a domain refusal to a status code can
// be exercised without a database or a directory.
func (stub *stubWorkspaceApplication) OpenWorkspace(
	_ context.Context, _ domain.ProjectID, _ string,
) (WorkspaceRecord, error) {
	if stub.openErr != nil {
		return WorkspaceRecord{}, stub.openErr
	}
	return stub.scope, nil
}

func fixtureRepository(t *testing.T, path, identity string) RepositoryRecord {
	t.Helper()
	id, err := domain.NewRepositoryID()
	if err != nil {
		t.Fatal(err)
	}
	return RepositoryRecord{ID: id, CanonicalPath: path, GitIdentity: identity, Revision: 3}
}

func TestTheWorkspaceServiceRequiresAnApplication(t *testing.T) {
	if _, err := NewWorkspaceService(nil); err == nil {
		t.Fatal("a workspace service with no application was built")
	}
}

func TestARepositoryIsNamedByItsDirectoryNotItsWholePath(t *testing.T) {
	// A picker showing four absolute paths that differ only in an early
	// segment is a picker nobody can read.
	service, err := NewWorkspaceService(&stubWorkspaceApplication{
		repositories: []RepositoryRecord{
			fixtureRepository(t, "/home/person/work/orders-service", strings.Repeat("a", 40)),
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	response, err := service.ListRepositories(
		context.Background(), &codefluxv1.ListRepositoriesRequest{})
	if err != nil {
		t.Fatalf("listing repositories failed: %v", err)
	}
	if len(response.GetRepositories()) != 1 {
		t.Fatalf("listed %d repositories, want 1", len(response.GetRepositories()))
	}
	summary := response.GetRepositories()[0]
	if summary.GetDisplayName().GetValue() != "work/orders-service" {
		t.Errorf("display name = %q, want the directory name prefixed by its parent",
			summary.GetDisplayName().GetValue())
	}
	if summary.GetRepositoryId().GetKind() !=
		codefluxv1.StableIdentityKind_STABLE_IDENTITY_KIND_REPOSITORY {
		t.Error("the summary does not carry a repository identity")
	}
}

func TestTwoRepositoriesWithTheSameCheckoutDirectoryAreDistinguishable(t *testing.T) {
	// This is the actual defect: every ladder fixture repository is checked
	// out at "<root>/repo", so filepath.Base alone renders every row "repo"
	// and a picker nobody can use. The fix must read differently for two
	// repositories that only look alike from their own directory down.
	service, err := NewWorkspaceService(&stubWorkspaceApplication{
		repositories: []RepositoryRecord{
			fixtureRepository(t, "/tmp/ladder-run-1/repo", strings.Repeat("a", 40)),
			fixtureRepository(t, "/tmp/ladder-run-2/repo", strings.Repeat("b", 40)),
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	response, err := service.ListRepositories(
		context.Background(), &codefluxv1.ListRepositoriesRequest{})
	if err != nil {
		t.Fatalf("listing repositories failed: %v", err)
	}
	if len(response.GetRepositories()) != 2 {
		t.Fatalf("listed %d repositories, want 2", len(response.GetRepositories()))
	}
	first := response.GetRepositories()[0].GetDisplayName().GetValue()
	second := response.GetRepositories()[1].GetDisplayName().GetValue()
	if first == second {
		t.Fatalf("both repositories rendered the same display name %q; "+
			"a picker built on this cannot tell them apart", first)
	}
	if first != "ladder-run-1/repo" || second != "ladder-run-2/repo" {
		t.Errorf("display names = %q, %q, want the parent-disambiguated form", first, second)
	}
}

func TestTheDisplayNameNeverCarriesAnAbsolutePath(t *testing.T) {
	// Disambiguating the name must not regress the rule it sits next to:
	// a summary is chosen from, and a path a client could act on does not
	// belong in one.
	service, _ := NewWorkspaceService(&stubWorkspaceApplication{
		repositories: []RepositoryRecord{
			fixtureRepository(t, "/home/person/secret-project/repo", strings.Repeat("c", 40)),
		},
	})
	response, err := service.ListRepositories(
		context.Background(), &codefluxv1.ListRepositoriesRequest{})
	if err != nil {
		t.Fatal(err)
	}
	name := response.GetRepositories()[0].GetDisplayName().GetValue()
	if strings.HasPrefix(name, "/") || strings.Contains(name, "/home/") {
		t.Errorf("display name %q leaks an absolute path", name)
	}
	if name != "secret-project/repo" {
		t.Errorf("display name = %q, want exactly the parent and checkout directory", name)
	}
}

func TestNoSummaryCarriesAPathAClientCouldActOn(t *testing.T) {
	// An absolute path in a view is a path a client could act on, and nothing
	// outside the coordinator is allowed to.
	service, _ := NewWorkspaceService(&stubWorkspaceApplication{
		repositories: []RepositoryRecord{
			fixtureRepository(t, "/home/person/secret-project", strings.Repeat("b", 40)),
		},
	})
	response, err := service.ListRepositories(
		context.Background(), &codefluxv1.ListRepositoriesRequest{})
	if err != nil {
		t.Fatal(err)
	}
	root := response.GetRepositories()[0].GetRoot().GetWorkspaceRelativeSlashPath()
	if strings.Contains(root, "/home/") || strings.HasPrefix(root, "/") {
		t.Errorf("a summary carries an absolute path: %q", root)
	}
}

func TestTheListIsBounded(t *testing.T) {
	// A list with no bound eventually returns everything at once, which for a
	// picker means a page that takes longer to render the longer somebody has
	// used the product.
	stub := &stubWorkspaceApplication{}
	service, _ := NewWorkspaceService(stub)
	if _, err := service.ListRepositories(context.Background(),
		&codefluxv1.ListRepositoriesRequest{
			Page: &codefluxv1.PageRequest{Limit: 5},
		}); err != nil {
		t.Fatal(err)
	}
	if stub.requested != 5 {
		t.Errorf("the requested limit was %d, want the caller's 5", stub.requested)
	}
}

func TestHasMoreIsTakenFromThePageNotRecomputedHere(t *testing.T) {
	// The old handler inferred HasMore from a local bound and the batch
	// size (len(summaries) >= a locally declared constant), which reported
	// "more to come" for a database holding exactly the bound and nothing
	// past it. The fix removes that local bound entirely, so this handler
	// has nothing left to recompute HasMore from -- it must pass through
	// whatever the application decided.
	repositories := make([]RepositoryRecord, 3)
	for index := range repositories {
		repositories[index] = fixtureRepository(
			t, fmt.Sprintf("/tmp/repo-%d", index), strings.Repeat("a", 40))
	}

	exhausted, err := NewWorkspaceService(&stubWorkspaceApplication{
		page: RepositoryPage{Repositories: repositories, HasMore: false},
	})
	if err != nil {
		t.Fatal(err)
	}
	response, err := exhausted.ListRepositories(
		context.Background(), &codefluxv1.ListRepositoriesRequest{})
	if err != nil {
		t.Fatal(err)
	}
	if response.GetPage().GetHasMore() {
		t.Error("HasMore was true even though the application reported an exhaustive page " +
			"(the exactly-at-the-bound case: a full batch is not proof more exist)")
	}

	truncated, err := NewWorkspaceService(&stubWorkspaceApplication{
		page: RepositoryPage{Repositories: repositories, HasMore: true},
	})
	if err != nil {
		t.Fatal(err)
	}
	response, err = truncated.ListRepositories(
		context.Background(), &codefluxv1.ListRepositoriesRequest{})
	if err != nil {
		t.Fatal(err)
	}
	if !response.GetPage().GetHasMore() {
		t.Error("HasMore was false even though the application reported more repositories exist")
	}
}

func TestInspectionWarnsAboutWhatWouldBiteLater(t *testing.T) {
	// A repository with no Git identity cannot bind a change to a base
	// revision. Finding that out after starting a task is finding it out too
	// late.
	service, _ := NewWorkspaceService(&stubWorkspaceApplication{
		repositories: []RepositoryRecord{fixtureRepository(t, "relative/path", "  ")},
	})
	id, err := domain.NewRepositoryID()
	if err != nil {
		t.Fatal(err)
	}
	response, err := service.InspectRepository(context.Background(),
		&codefluxv1.InspectRepositoryRequest{
			RepositoryId: &codefluxv1.StableIdentity{
				Kind:  codefluxv1.StableIdentityKind_STABLE_IDENTITY_KIND_REPOSITORY,
				Value: id.String(),
			},
		})
	if err != nil {
		t.Fatalf("inspection failed: %v", err)
	}
	warnings := response.GetWarnings()
	if len(warnings) != 2 {
		t.Fatalf("inspection produced %d warning(s), want one per problem", len(warnings))
	}
	joined := ""
	for _, warning := range warnings {
		joined += warning.GetValue() + "\n"
	}
	for _, expected := range []string{"Git identity", "not absolute"} {
		if !strings.Contains(joined, expected) {
			t.Errorf("inspection did not warn about %q:\n%s", expected, joined)
		}
	}
}

func TestAMissingRepositoryIsNotFoundRatherThanInternal(t *testing.T) {
	// The two mean different things to a caller: one is a bad identity, the
	// other is a broken coordinator.
	service, _ := NewWorkspaceService(&stubWorkspaceApplication{})
	id, _ := domain.NewRepositoryID()
	_, err := service.InspectRepository(context.Background(),
		&codefluxv1.InspectRepositoryRequest{
			RepositoryId: &codefluxv1.StableIdentity{
				Kind:  codefluxv1.StableIdentityKind_STABLE_IDENTITY_KIND_REPOSITORY,
				Value: id.String(),
			},
		})
	if status.Code(err) != codes.NotFound {
		t.Fatalf("a missing repository reported %s", status.Code(err))
	}

	broken, _ := NewWorkspaceService(&stubWorkspaceApplication{err: errors.New("disk gone")})
	_, err = broken.InspectRepository(context.Background(),
		&codefluxv1.InspectRepositoryRequest{
			RepositoryId: &codefluxv1.StableIdentity{
				Kind:  codefluxv1.StableIdentityKind_STABLE_IDENTITY_KIND_REPOSITORY,
				Value: id.String(),
			},
		})
	if status.Code(err) != codes.Internal {
		t.Fatalf("a broken read reported %s", status.Code(err))
	}
	// The underlying error must not reach the caller: a storage message can
	// carry a path.
	if strings.Contains(status.Convert(err).Message(), "disk gone") {
		t.Error("the internal failure leaked its own message")
	}
}

func TestOpeningAWorkspaceIsRefusedRatherThanFaked(t *testing.T) {
	// Opening a workspace grants a coordinator authority over a directory.
	// The authority DECISION lives in the coordinator application
	// (workspace_open.go's durable approval flow); what the transport owes
	// is the mapping -- an unapproved open surfaces as PermissionDenied
	// with the approval command a person can actually run, never as a
	// faked workspace or an anonymous Unknown.
	projectID, err := domain.NewProjectID()
	if err != nil {
		t.Fatal(err)
	}
	projectProto, err := ProjectIDToProto(projectID)
	if err != nil {
		t.Fatal(err)
	}
	service, _ := NewWorkspaceService(&stubWorkspaceApplication{
		openErr: ErrWorkspaceOpenNotApproved,
	})
	_, err = service.OpenWorkspace(context.Background(),
		&codefluxv1.OpenWorkspaceRequest{ProjectId: projectProto, SelectedPath: "/anything"})
	if status.Code(err) != codes.PermissionDenied {
		t.Fatalf("opening an unapproved workspace reported %s, want PermissionDenied", status.Code(err))
	}
	if !strings.Contains(status.Convert(err).Message(), "approve") {
		t.Errorf("the refusal does not say what is missing: %s", status.Convert(err).Message())
	}
}

func TestAnInvalidIdentityIsRejectedBeforeAnyRead(t *testing.T) {
	stub := &stubWorkspaceApplication{}
	service, _ := NewWorkspaceService(stub)
	if _, err := service.InspectRepository(context.Background(),
		&codefluxv1.InspectRepositoryRequest{}); err == nil {
		t.Error("an inspection with no repository identity was accepted")
	}
	if _, err := service.GetWorkspaceState(context.Background(),
		&codefluxv1.GetWorkspaceStateRequest{}); err == nil {
		t.Error("a workspace read with no identity was accepted")
	}
}

// The compile-time proof that lived here named *storage.Repositories, which is
// the dependency this adapter is not allowed to have. The composition that does
// satisfy this port is asserted where it is built, in the coordinator.

func TestInspectionReportsTheWorkingTreeGitReportsNow(t *testing.T) {
	// The stored row records what was true when a repository was opened. A top
	// bar drawn from it says "main / uncommitted changes" about a tree that has
	// since been committed and moved to another branch.
	stub := &stubWorkspaceApplication{
		repositories: []RepositoryRecord{
			fixtureRepository(t, "/home/person/work/orders", strings.Repeat("a", 40)),
		},
		gitState: RepositoryGitState{
			Branch: "release/4.2", HeadRevision: strings.Repeat("c", 40),
			Dirty: true, ChangedPathCount: 7,
		},
	}
	service, _ := NewWorkspaceService(stub)
	id, _ := domain.NewRepositoryID()
	response, err := service.InspectRepository(context.Background(),
		&codefluxv1.InspectRepositoryRequest{
			RepositoryId: &codefluxv1.StableIdentity{
				Kind:  codefluxv1.StableIdentityKind_STABLE_IDENTITY_KIND_REPOSITORY,
				Value: id.String(),
			},
		})
	if err != nil {
		t.Fatalf("inspection failed: %v", err)
	}
	git := response.GetRepository().GetGit()
	if git.GetBranch() != "release/4.2" {
		t.Errorf("branch = %q, want the branch Git reports", git.GetBranch())
	}
	if !git.GetDirty() || git.GetChangedPathCount() != 7 {
		t.Errorf("working tree reported dirty=%v count=%d, want true and 7",
			git.GetDirty(), git.GetChangedPathCount())
	}
	if git.GetHeadRevision() == strings.Repeat("a", 40) {
		t.Error("the head revision came from the stored row rather than from Git")
	}
}

func TestAnUnreadableWorkingTreeStillReturnsTheRepository(t *testing.T) {
	// A working-tree read fails for ordinary reasons — the directory moved, Git
	// is mid-rebase — and none of them are a reason to refuse the whole
	// inspection. Only the live fields go unanswered.
	service, _ := NewWorkspaceService(&stubWorkspaceApplication{
		repositories: []RepositoryRecord{
			fixtureRepository(t, "/home/person/work/orders", strings.Repeat("a", 40)),
		},
		gitErr: errors.New("git is unavailable"),
	})
	id, _ := domain.NewRepositoryID()
	response, err := service.InspectRepository(context.Background(),
		&codefluxv1.InspectRepositoryRequest{
			RepositoryId: &codefluxv1.StableIdentity{
				Kind:  codefluxv1.StableIdentityKind_STABLE_IDENTITY_KIND_REPOSITORY,
				Value: id.String(),
			},
		})
	if err != nil {
		t.Fatalf("an unreadable working tree refused the whole inspection: %v", err)
	}
	if response.GetRepository().GetDisplayName().GetValue() != "work/orders" {
		t.Error("the repository identity was lost with the live read")
	}
	if branch := response.GetRepository().GetGit().GetBranch(); branch != "" {
		t.Errorf("branch = %q; an unanswered field must stay unanswered", branch)
	}
}
