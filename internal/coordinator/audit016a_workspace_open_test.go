package coordinator

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/gitwork"
	"codeflux.dev/codeflux/internal/storage"
	"codeflux.dev/codeflux/internal/transport"
)

// TestAUDIT016a_OpeningAWorkspaceRequiresADurableApprovalAndConsumesIt is the
// whole of AUDIT-016a in one path.
//
// AUDIT-016 found WorkspaceService.OpenWorkspace refusing every caller and
// found the refusal RIGHT: opening a workspace grants a coordinator authority
// over a directory somebody named, and nothing recorded anybody granting it.
// The cost was that docs/plan.md §27's first journey -- install, provider setup,
// repository open -- could only complete in-process through
// EnsureLocalBootstrap, never over the API.
//
// This drives the production application against a real migrated SQLite
// database and a real Git checkout, and asserts the order that makes the
// change safe rather than merely functional: refused before the grant exists,
// admitted after it, and the grant recorded as consumed by the repository the
// open produced.
//
// Written so it fails against the old behaviour AND against a naive new one: an
// implementation that always refused would fail the middle assertion, and one
// that always admitted would fail the first.
func TestAUDIT016a_OpeningAWorkspaceRequiresADurableApprovalAndConsumesIt(t *testing.T) {
	ctx := t.Context()
	application, projectID, repositoryPath := workspaceOpenFixture(t)

	// 1. Before anybody approves it, the directory is refused -- and refused
	//    with the reason a person can act on, not a generic failure.
	if _, err := application.OpenWorkspace(ctx, projectID, repositoryPath); !errors.Is(
		err, transport.ErrWorkspaceOpenNotApproved) {
		t.Fatalf("unapproved open error = %v, want ErrWorkspaceOpenNotApproved", err)
	}

	// Nothing was created by the refusal. A repository row left behind for a
	// path nobody approved would make the grant decorative.
	if page, err := application.repositories.ListRepositories(ctx, 10); err != nil {
		t.Fatal(err)
	} else if len(page.Repositories) != 0 {
		t.Fatalf("a refused open still created %d repositories", len(page.Repositories))
	}

	// 2. A person approves it at a shell -- the same act the
	//    approve-repository command performs.
	approval, err := application.repositories.GrantRepositoryOpenApproval(ctx,
		storage.GrantRepositoryOpenApproval{
			ID: "openapp-audit016a-fixture-0001", ProjectID: projectID,
			CanonicalPath: repositoryPath,
			Scope:         storage.RepositoryOpenApprovalPersistent,
			GrantedBy:     "test-operator",
		})
	if err != nil {
		t.Fatal(err)
	}

	// 3. Now it opens, over the same path the API uses.
	opened, err := application.OpenWorkspace(ctx, projectID, repositoryPath)
	if err != nil {
		t.Fatalf("an approved open was refused: %v", err)
	}
	if opened.WorkspaceID.IsZero() || opened.RepositoryID.IsZero() {
		t.Fatalf("open returned an empty workspace: %#v", opened)
	}

	// 4. The grant is recorded as consumed BY the repository the open produced,
	//    so a repository in this database can be traced to the decision that
	//    admitted its directory.
	consumed, err := application.repositories.ConsumeRepositoryOpenApprovalForPath(
		ctx, projectID, repositoryPath, opened.RepositoryID,
		deriveOpenConsumptionID(opened.RepositoryID))
	if err != nil {
		t.Fatalf("the consumption was not recorded against the opened repository: %v", err)
	}
	if consumed.ID != approval.ID {
		t.Errorf("consumed grant = %q, want the one that was granted (%q)",
			consumed.ID, approval.ID)
	}

	// Re-opening the same repository through a persistent grant is allowed and
	// idempotent: it is the same decision, not a replay.
	if _, err := application.OpenWorkspace(ctx, projectID, repositoryPath); err != nil {
		t.Errorf("re-opening an approved repository failed: %v", err)
	}
}

// TestAUDIT016a_AGrantIsBoundToItsProjectAndItsExactPath covers the two ways a
// grant could quietly reach further than the person who made it intended.
func TestAUDIT016a_AGrantIsBoundToItsProjectAndItsExactPath(t *testing.T) {
	ctx := t.Context()
	application, projectID, repositoryPath := workspaceOpenFixture(t)

	if _, err := application.repositories.GrantRepositoryOpenApproval(ctx,
		storage.GrantRepositoryOpenApproval{
			ID: "openapp-audit016a-fixture-0002", ProjectID: projectID,
			CanonicalPath: repositoryPath,
			Scope:         storage.RepositoryOpenApprovalPersistent,
			GrantedBy:     "test-operator",
		}); err != nil {
		t.Fatal(err)
	}

	// A different project does not inherit the grant. This is the same
	// project-boundary predicate every memory and retrieval query carries.
	otherProject, err := domain.NewProjectID()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := application.repositories.CreateProject(ctx, storage.CreateProject{
		ID: otherProject, Name: "elsewhere",
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := application.OpenWorkspace(ctx, otherProject, repositoryPath); !errors.Is(
		err, transport.ErrWorkspaceOpenNotApproved) {
		t.Errorf("a grant in one project admitted an open in another: %v", err)
	}

	// A child of an approved directory is NOT admitted. A grant that covered
	// everything beneath it would be a grant whose reach nobody read.
	child := filepath.Join(repositoryPath, "internal")
	if err := os.MkdirAll(child, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := application.OpenWorkspace(ctx, projectID, child); err == nil {
		t.Error("a grant for a directory admitted opening a directory inside it")
	}
}

// TestAUDIT016a_AnUnopenablePathIsRefusedBeforeAnyApprovalIsConsulted proves the
// path is validated on the server.
//
// The caller-supplied string is untrusted input. If it were resolved anywhere
// but here, a symlink swapped between the check and the use would redirect the
// open; and a directory that is not a Git checkout has no revision to bind
// changes to, so opening it would produce evidence that cannot be checked
// against anything.
func TestAUDIT016a_AnUnopenablePathIsRefusedBeforeAnyApprovalIsConsulted(t *testing.T) {
	ctx := t.Context()
	application, projectID, repositoryPath := workspaceOpenFixture(t)

	notAGitCheckout := t.TempDir()
	if _, err := application.repositories.GrantRepositoryOpenApproval(ctx,
		storage.GrantRepositoryOpenApproval{
			ID: "openapp-audit016a-fixture-0003", ProjectID: projectID,
			CanonicalPath: notAGitCheckout,
			Scope:         storage.RepositoryOpenApprovalPersistent,
			GrantedBy:     "test-operator",
		}); err != nil {
		t.Fatal(err)
	}
	// Approved, and still refused: approval admits a directory, it does not
	// make one into a repository.
	if _, err := application.OpenWorkspace(ctx, projectID, notAGitCheckout); !errors.Is(
		err, transport.ErrWorkspaceOpenPathInvalid) {
		t.Errorf("an approved non-repository opened: %v", err)
	}

	for name, path := range map[string]string{
		"empty":       "",
		"relative":    "some/relative/path",
		"nonexistent": filepath.Join(repositoryPath, "no-such-directory"),
	} {
		if _, err := application.OpenWorkspace(ctx, projectID, path); !errors.Is(
			err, transport.ErrWorkspaceOpenPathInvalid) {
			t.Errorf("%s path error = %v, want ErrWorkspaceOpenPathInvalid", name, err)
		}
	}
}

// TestAUDIT016a_ARevokedGrantStopsAdmittingOpens covers withdrawal.
//
// A permission that could not be taken back would be worse than none: a person
// who approved a directory once would have approved it for ever, with no way to
// say otherwise short of editing the database.
func TestAUDIT016a_ARevokedGrantStopsAdmittingOpens(t *testing.T) {
	ctx := t.Context()
	application, projectID, repositoryPath := workspaceOpenFixture(t)

	approval, err := application.repositories.GrantRepositoryOpenApproval(ctx,
		storage.GrantRepositoryOpenApproval{
			ID: "openapp-audit016a-fixture-0004", ProjectID: projectID,
			CanonicalPath: repositoryPath,
			Scope:         storage.RepositoryOpenApprovalPersistent,
			GrantedBy:     "test-operator",
		})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := application.OpenWorkspace(ctx, projectID, repositoryPath); err != nil {
		t.Fatalf("the grant did not admit an open before revocation: %v", err)
	}
	if err := application.repositories.RevokeRepositoryOpenApproval(ctx, approval.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := application.OpenWorkspace(ctx, projectID, repositoryPath); !errors.Is(
		err, transport.ErrWorkspaceOpenNotApproved) {
		t.Errorf("a revoked grant still admitted an open: %v", err)
	}
	// The row survives revocation: a withdrawn permission is part of the
	// history of what was permitted, and deleting it would leave the
	// consumption recorded above pointing at nothing.
	approvals, err := application.repositories.ListRepositoryOpenApprovals(ctx, projectID, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(approvals) != 1 || approvals[0].RevokedAt == nil {
		t.Fatalf("approvals after revocation = %#v, want one revoked row kept", approvals)
	}
}

// workspaceOpenFixture builds the production workspace application over a real
// migrated database and a real Git checkout, with no repository opened yet.
func workspaceOpenFixture(t *testing.T) (workspaceApplication, domain.ProjectID, string) {
	t.Helper()

	root := t.TempDir()
	repositories := openWorkspaceOpenTestRepositories(t, filepath.Join(root, "codeflux.db"))

	repositoryPath := filepath.Join(root, "checkout")
	if err := os.MkdirAll(repositoryPath, 0o755); err != nil {
		t.Fatal(err)
	}
	initGitCheckout(t, repositoryPath)

	projectID, err := domain.NewProjectID()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := repositories.CreateProject(context.Background(), storage.CreateProject{
		ID: projectID, Name: "workspace-open",
	}); err != nil {
		t.Fatal(err)
	}

	worktrees, err := gitwork.NewService(
		filepath.Join(root, "worktrees"), repositories, gitwork.ExecRunner{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	application, err := newWorkspaceApplication(repositories, worktrees)
	if err != nil {
		t.Fatal(err)
	}
	// The fixture's own path must be resolved the same way the production path
	// resolves it, or the grant would be recorded against a string that the
	// open never matches -- on macOS /var is a symlink to /private/var, which is
	// exactly how that goes wrong without anybody noticing on Linux.
	resolved, err := filepath.EvalSymlinks(repositoryPath)
	if err != nil {
		t.Fatal(err)
	}
	return application, projectID, resolved
}

func openWorkspaceOpenTestRepositories(t *testing.T, path string) *storage.Repositories {
	t.Helper()
	database, err := storage.Open(t.Context(), storage.OpenOptions{Path: path})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = database.Close(context.Background()) })
	if _, err := database.Migrate(t.Context(), storage.MigrationOptions{
		ApplicationVersion: "audit016a-workspace-open",
		BackupDirectory:    t.TempDir(),
	}); err != nil {
		t.Fatal(err)
	}
	repositories, err := storage.NewRepositories(database, nil)
	if err != nil {
		t.Fatal(err)
	}
	return repositories
}

func initGitCheckout(t *testing.T, path string) {
	t.Helper()
	write := func(name, content string) {
		if err := os.WriteFile(filepath.Join(path, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("README.md", "# fixture\n")
	for _, arguments := range [][]string{
		{"init", "--quiet"},
		{"config", "user.email", "fixture@example.test"},
		{"config", "user.name", "Fixture"},
		{"add", "README.md"},
		{"commit", "--quiet", "-m", "base"},
	} {
		command := exec.CommandContext(t.Context(), "git", arguments...)
		command.Dir = path
		if output, err := command.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", arguments, err, output)
		}
	}
}
