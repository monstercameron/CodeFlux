package storage

import (
	"errors"
	"path/filepath"
	"testing"

	"codeflux.dev/codeflux/internal/domain"
)

// TestFE011aEnsureLocalBootstrapIntoAttachesToTheNamedProject is the storage
// half of FE-011a: the repository lands under the project the caller named,
// and no second project is minted alongside it.
func TestFE011aEnsureLocalBootstrapIntoAttachesToTheNamedProject(t *testing.T) {
	repositories := openBootstrapIntoRepositories(t)
	ctx := t.Context()

	projectID := createBootstrapIntoProject(t, repositories, "approved")
	path := filepath.Join(t.TempDir(), "checkout")

	scope, err := repositories.EnsureLocalBootstrapInto(
		ctx, projectID, path, "0123456789abcdef0123456789abcdef01234567")
	if err != nil {
		t.Fatal(err)
	}
	if scope.ProjectID != projectID {
		t.Fatalf("bootstrap project = %s, want the named %s", scope.ProjectID, projectID)
	}
	if !scope.Created {
		t.Fatal("a first bootstrap did not report itself as created")
	}
	if scope.RepositoryID.IsZero() || scope.WorkspaceID.IsZero() ||
		scope.ThreadID.IsZero() || scope.SessionID.IsZero() {
		t.Fatalf("the scope is incomplete: %#v", scope)
	}

	page, err := repositories.ListProjectSummaries(ctx, ListProjects{Limit: 10})
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Projects) != 1 {
		t.Fatalf("projects after one attached bootstrap = %d, want 1", len(page.Projects))
	}
}

// TestFE011aEnsureLocalBootstrapIntoIsIdempotentOnItsOwnProject: calling twice
// is the same decision, not a second one.
func TestFE011aEnsureLocalBootstrapIntoIsIdempotentOnItsOwnProject(t *testing.T) {
	repositories := openBootstrapIntoRepositories(t)
	ctx := t.Context()

	projectID := createBootstrapIntoProject(t, repositories, "approved")
	path := filepath.Join(t.TempDir(), "checkout")
	identity := "0123456789abcdef0123456789abcdef01234567"

	first, err := repositories.EnsureLocalBootstrapInto(ctx, projectID, path, identity)
	if err != nil {
		t.Fatal(err)
	}
	second, err := repositories.EnsureLocalBootstrapInto(ctx, projectID, path, identity)
	if err != nil {
		t.Fatal(err)
	}
	if first.RepositoryID != second.RepositoryID ||
		first.WorkspaceID != second.WorkspaceID ||
		first.ThreadID != second.ThreadID {
		t.Fatalf("a repeated attach produced a different scope: %#v then %#v", first, second)
	}
	if second.Created {
		t.Error("the second call claimed to have created the scope")
	}
}

// TestFE011aEnsureLocalBootstrapIntoRefusesAPathHeldByAnotherProject pins the
// refusal rather than either silent alternative -- returning the other
// project's scope, or re-parenting its repository.
func TestFE011aEnsureLocalBootstrapIntoRefusesAPathHeldByAnotherProject(t *testing.T) {
	repositories := openBootstrapIntoRepositories(t)
	ctx := t.Context()

	path := filepath.Join(t.TempDir(), "checkout")
	identity := "0123456789abcdef0123456789abcdef01234567"

	held, err := repositories.EnsureLocalBootstrap(ctx, path, identity, "held-first")
	if err != nil {
		t.Fatal(err)
	}
	other := createBootstrapIntoProject(t, repositories, "approved-elsewhere")

	if _, err := repositories.EnsureLocalBootstrapInto(ctx, other, path, identity); !errors.Is(
		err, ErrLocalBootstrapProjectMismatch) {
		t.Fatalf("attaching a held path = %v, want ErrLocalBootstrapProjectMismatch", err)
	}

	// The refusal changed nothing: the path is still the first project's.
	still, err := repositories.EnsureLocalBootstrap(ctx, path, identity, "held-first")
	if err != nil {
		t.Fatal(err)
	}
	if still.ProjectID != held.ProjectID || still.RepositoryID != held.RepositoryID {
		t.Fatalf("the refused attach moved the repository: %#v, was %#v", still, held)
	}
}

// TestFE011aEnsureLocalBootstrapIntoRefusesAProjectThatDoesNotExist: the
// project must already exist, because a caller that could mint the project it
// then claims approval for would have made the approval circular.
func TestFE011aEnsureLocalBootstrapIntoRefusesAProjectThatDoesNotExist(t *testing.T) {
	repositories := openBootstrapIntoRepositories(t)
	ctx := t.Context()

	absent, err := domain.NewProjectID()
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "checkout")

	if _, err := repositories.EnsureLocalBootstrapInto(
		ctx, absent, path, "0123456789abcdef0123456789abcdef01234567",
	); !errors.Is(err, ErrNotFound) {
		t.Fatalf("attaching to an absent project = %v, want ErrNotFound", err)
	}

	// And it created nothing on the way to refusing.
	page, err := repositories.ListRepositories(ctx, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Repositories) != 0 {
		t.Fatalf("a refused attach created %d repositories", len(page.Repositories))
	}
}

// TestFE011aEnsureLocalBootstrapRequiresAProjectIdentity guards the zero value,
// which would otherwise fall through to the mint-a-project branch and silently
// behave as the very call this variant exists to replace.
func TestFE011aEnsureLocalBootstrapIntoRequiresAProjectIdentity(t *testing.T) {
	repositories := openBootstrapIntoRepositories(t)
	if _, err := repositories.EnsureLocalBootstrapInto(
		t.Context(), domain.ProjectID{}, filepath.Join(t.TempDir(), "checkout"),
		"0123456789abcdef0123456789abcdef01234567",
	); err == nil {
		t.Fatal("a zero project identity was accepted")
	}
}

func openBootstrapIntoRepositories(t *testing.T) *Repositories {
	t.Helper()
	return openTestRepositories(t)
}

func createBootstrapIntoProject(
	t *testing.T, repositories *Repositories, name string,
) domain.ProjectID {
	t.Helper()
	projectID, err := domain.NewProjectID()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := repositories.CreateProject(
		t.Context(), CreateProject{ID: projectID, Name: name}); err != nil {
		t.Fatal(err)
	}
	return projectID
}
