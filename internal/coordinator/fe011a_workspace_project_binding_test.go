package coordinator

import (
	"errors"
	"testing"

	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/storage"
	"codeflux.dev/codeflux/internal/transport"
)

// TestFE011a_AnOpenedWorkspaceBelongsToTheApprovedProject is the assertion
// FE-011a asks for first, before any plumbing changes.
//
// The grant is granted against a project. OpenWorkspaceRequest.project_id is
// documented as "the project the caller is opening into", and
// anyLiveApprovalAdmits checks the grant against that project. But the open
// then called EnsureLocalBootstrap with no project argument, and that call
// mints a brand-new ProjectID for any path it has not seen. So the project a
// grant was checked against and the project the repository actually landed in
// were unrelated values, and the approval's project binding -- the thing that
// makes a grant narrow -- did not survive the operation it authorised.
//
// AUDIT-016a's own tests could not catch it: they insert the project row
// separately and never ask which project the produced repository belongs to.
// This asks exactly that, and nothing else.
func TestFE011a_AnOpenedWorkspaceBelongsToTheApprovedProject(t *testing.T) {
	ctx := t.Context()
	application, projectID, repositoryPath := workspaceOpenFixture(t)

	if _, err := application.repositories.GrantRepositoryOpenApproval(ctx,
		storage.GrantRepositoryOpenApproval{
			ID: "openapp-fe011a-binding-0001", ProjectID: projectID,
			CanonicalPath: repositoryPath,
			Scope:         storage.RepositoryOpenApprovalPersistent,
			GrantedBy:     "test-operator",
		}); err != nil {
		t.Fatal(err)
	}

	opened, err := application.OpenWorkspace(ctx, projectID, repositoryPath)
	if err != nil {
		t.Fatalf("an approved open was refused: %v", err)
	}

	page, err := application.repositories.ListRepositories(ctx, 10)
	if err != nil {
		t.Fatal(err)
	}
	var found bool
	for _, summary := range page.Repositories {
		if summary.ID != opened.RepositoryID {
			continue
		}
		found = true
		if summary.ProjectID != projectID {
			t.Fatalf("the opened repository belongs to project %s, but the "+
				"approval that admitted it was granted against %s; the grant's "+
				"project binding did not survive the open it authorised",
				summary.ProjectID, projectID)
		}
	}
	if !found {
		t.Fatalf("the opened repository %s is not in the listing", opened.RepositoryID)
	}

	// Exactly one project exists. A second one means the open minted its own
	// alongside the approved one, which is the same defect seen from the other
	// side and would otherwise pass unnoticed if the assertion above ever read
	// the wrong row.
	projects, err := application.repositories.ListProjectSummaries(
		ctx, storage.ListProjects{Limit: 10})
	if err != nil {
		t.Fatal(err)
	}
	if len(projects.Projects) != 1 {
		t.Fatalf("the database holds %d projects after one approved open; "+
			"want exactly the approved one", len(projects.Projects))
	}
}

// TestFE011a_AnAlreadyBootstrappedPathUnderAnotherProjectIsRefused covers the
// case threading the project through creates rather than fixes.
//
// A path can already be bootstrapped under project B -- `codeflux start
// --repository` does exactly that, and it mints its own project because it has
// no pre-existing one to attach to. If a grant for project A then admitted that
// path, returning B's scope would hand the caller a workspace outside the
// approval it presented. Refusing is the only answer that keeps the grant
// meaning what it says; silently re-parenting the repository would be worse,
// because it would move somebody else's work.
func TestFE011a_AnAlreadyBootstrappedPathUnderAnotherProjectIsRefused(t *testing.T) {
	ctx := t.Context()
	application, approvedProject, repositoryPath := workspaceOpenFixture(t)

	// Somebody started the coordinator against this checkout first, which
	// bootstrapped it under a project of its own.
	existing, err := application.repositories.EnsureLocalBootstrap(
		ctx, repositoryPath, "fe011a-existing-identity", "started-first")
	if err != nil {
		t.Fatal(err)
	}
	if existing.ProjectID == approvedProject {
		t.Fatal("the fixture did not produce two distinct projects")
	}

	if _, err := application.repositories.GrantRepositoryOpenApproval(ctx,
		storage.GrantRepositoryOpenApproval{
			ID: "openapp-fe011a-binding-0002", ProjectID: approvedProject,
			CanonicalPath: repositoryPath,
			Scope:         storage.RepositoryOpenApprovalPersistent,
			GrantedBy:     "test-operator",
		}); err != nil {
		t.Fatal(err)
	}

	_, err = application.OpenWorkspace(ctx, approvedProject, repositoryPath)
	if !errors.Is(err, transport.ErrWorkspaceOpenNotApproved) {
		t.Fatalf("opening a path already bound to another project = %v, want "+
			"ErrWorkspaceOpenNotApproved", err)
	}
}

// TestFE011a_ReopeningTheSameApprovedRepositoryStaysIdempotent guards the
// obvious way to break the two tests above: refusing every path that already
// exists. Re-opening a repository already bound to the approved project is the
// same decision as the first open, not a second one.
func TestFE011a_ReopeningTheSameApprovedRepositoryStaysIdempotent(t *testing.T) {
	ctx := t.Context()
	application, projectID, repositoryPath := workspaceOpenFixture(t)

	if _, err := application.repositories.GrantRepositoryOpenApproval(ctx,
		storage.GrantRepositoryOpenApproval{
			ID: "openapp-fe011a-binding-0003", ProjectID: projectID,
			CanonicalPath: repositoryPath,
			Scope:         storage.RepositoryOpenApprovalPersistent,
			GrantedBy:     "test-operator",
		}); err != nil {
		t.Fatal(err)
	}

	first, err := application.OpenWorkspace(ctx, projectID, repositoryPath)
	if err != nil {
		t.Fatal(err)
	}
	second, err := application.OpenWorkspace(ctx, projectID, repositoryPath)
	if err != nil {
		t.Fatalf("re-opening an approved repository failed: %v", err)
	}
	if first.RepositoryID != second.RepositoryID ||
		first.WorkspaceID != second.WorkspaceID {
		t.Fatalf("re-opening produced a different scope: %#v then %#v", first, second)
	}
	var zero domain.ProjectID
	if projectID == zero {
		t.Fatal("the fixture produced a zero project identity")
	}
}
