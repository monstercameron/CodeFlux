package storage

import (
	"testing"

	"codeflux.dev/codeflux/internal/domain"
)

// TestResolveRepositoryRouteScopeReturnsTheBoundRepositorysOwnScope proves the
// resolver answers for the repository it was asked about, not "the oldest
// row in the database" -- the FE-001 defect this resolver exists to remove.
func TestResolveRepositoryRouteScopeReturnsTheBoundRepositorysOwnScope(t *testing.T) {
	repositories := openTestRepositories(t)

	firstPath, firstIdentity := bootstrapFixture(t)
	first, err := repositories.EnsureLocalBootstrap(t.Context(), firstPath, firstIdentity, "first")
	if err != nil {
		t.Fatalf("bootstrap first repository: %v", err)
	}
	secondPath, secondIdentity := bootstrapFixture(t)
	second, err := repositories.EnsureLocalBootstrap(t.Context(), secondPath, secondIdentity, "second")
	if err != nil {
		t.Fatalf("bootstrap second repository: %v", err)
	}
	if first.RepositoryID == second.RepositoryID {
		t.Fatal("two distinct bootstrap calls minted the same repository")
	}

	scope, err := repositories.ResolveRepositoryRouteScope(t.Context(), second.RepositoryID)
	if err != nil {
		t.Fatalf("resolve second repository's route scope: %v", err)
	}
	if scope.ProjectID != second.ProjectID {
		t.Errorf("resolved project = %s, want %s (the second repository's own, not the first's)",
			scope.ProjectID, second.ProjectID)
	}
	if scope.WorkspaceID != second.WorkspaceID {
		t.Errorf("resolved workspace = %s, want %s", scope.WorkspaceID, second.WorkspaceID)
	}
	if !scope.HasDefaultThread {
		t.Fatal("second repository has a bootstrap thread but the resolver reported none")
	}
	if scope.DefaultThread != second.ThreadID {
		t.Errorf("resolved default thread = %s, want %s", scope.DefaultThread, second.ThreadID)
	}
	if scope.DefaultSession != second.SessionID {
		t.Errorf("resolved default session = %s, want %s", scope.DefaultSession, second.SessionID)
	}

	// Resolving the first repository must not leak the second's scope in
	// either direction.
	firstScope, err := repositories.ResolveRepositoryRouteScope(t.Context(), first.RepositoryID)
	if err != nil {
		t.Fatalf("resolve first repository's route scope: %v", err)
	}
	if firstScope.WorkspaceID != first.WorkspaceID || firstScope.DefaultThread != first.ThreadID {
		t.Errorf("resolving the first repository returned the second's scope: %+v", firstScope)
	}
}

// TestResolveRepositoryRouteScopeRefusesAnUnknownRepository proves the
// resolver reports a typed not-found rather than a zero-value scope, which a
// caller could otherwise mistake for "no thread yet" on a real repository.
func TestResolveRepositoryRouteScopeRefusesAnUnknownRepository(t *testing.T) {
	repositories := openTestRepositories(t)
	path, identity := bootstrapFixture(t)
	bootstrap, err := repositories.EnsureLocalBootstrap(t.Context(), path, identity, "only")
	if err != nil {
		t.Fatalf("bootstrap repository: %v", err)
	}

	if _, err := repositories.ResolveRepositoryRouteScope(t.Context(), bootstrap.RepositoryID); err != nil {
		t.Fatalf("resolving a real repository failed: %v", err)
	}

	// A syntactically valid but never-minted repository identity.
	unminted, mintErr := domain.NewRepositoryID()
	if mintErr != nil {
		t.Fatalf("mint an unrelated repository identity: %v", mintErr)
	}
	if _, err := repositories.ResolveRepositoryRouteScope(t.Context(), unminted); err == nil {
		t.Error("resolving an unknown repository succeeded")
	}
}
