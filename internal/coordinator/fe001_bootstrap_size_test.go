package coordinator

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"codeflux.dev/codeflux/internal/buildinfo"
	"codeflux.dev/codeflux/internal/storage"
)

// TestFE001TheServedDocumentIsAConstantSize is FE-001's own verification,
// written as a test rather than left as an instruction.
//
// The ticket says: "Verify against a database holding many bootstraps: the
// document is a constant size regardless of how many, and resolving any one of
// them returns its own workspace, thread and session rather than the first."
//
// The document used to embed every accessible repository and thread identity in
// the database. Measured at N=250 that is ~20 KB of identifier text alone, and
// the bound it grew toward -- 10,000 identities, roughly 605 KiB -- is not a
// truncation but an outright read failure, after which a browser is served a
// frozen document forever. Thread count, not project count, was the dominant
// term.
func TestFE001TheServedDocumentIsAConstantSize(t *testing.T) {
	ctx := t.Context()
	repositories := newBootstrapSizeRepositories(t)
	info := buildinfo.Current()

	bound := seedBootstrapSizeProject(t, repositories, 0)
	measure := func() int {
		t.Helper()
		document, err := currentFrontendBootstrap(
			ctx, repositories, info, bound.RepositoryID)
		if err != nil {
			t.Fatal(err)
		}
		encoded, err := json.Marshal(document)
		if err != nil {
			t.Fatal(err)
		}
		return len(encoded)
	}

	one := measure()
	for index := 1; index < 40; index++ {
		seedBootstrapSizeProject(t, repositories, index)
	}
	forty := measure()

	if forty != one {
		t.Fatalf("the served document is %d bytes with 40 bootstraps and %d with "+
			"one, a growth of %d bytes; it must not grow with the database",
			forty, one, forty-one)
	}

	// The size is constant because there is nothing per-repository in it, not
	// because the extra rows happened to encode to the same length.
	document, err := currentFrontendBootstrap(ctx, repositories, info, bound.RepositoryID)
	if err != nil {
		t.Fatal(err)
	}
	if got := len(document.RouteAccess.AccessibleRepositories); got > 1 {
		t.Errorf("the document carries %d repository identities, want at most "+
			"the bound one", got)
	}
	if got := len(document.RouteAccess.AccessibleThreads); got > 1 {
		t.Errorf("the document carries %d thread identities, want at most the "+
			"bound one", got)
	}
	if len(document.RouteAccess.ArchivedThreads) != 0 {
		t.Errorf("the document carries %d archived thread identities, want none",
			len(document.RouteAccess.ArchivedThreads))
	}
}

// TestFE001TheDocumentNamesTheBoundRepositoryNotTheFirstRow is the other half
// of FE-001's verification.
//
// Selection used to be "first by identity value", which is not merely
// arbitrary-but-stable: newUUIDv7 is a millisecond timestamp plus ten random
// bytes with no intra-millisecond counter, so two bootstraps minted in the same
// millisecond sort against each other at random and which project the front
// door landed on differed across runs on identical data.
func TestFE001TheDocumentNamesTheBoundRepositoryNotTheFirstRow(t *testing.T) {
	ctx := t.Context()
	repositories := newBootstrapSizeRepositories(t)
	info := buildinfo.Current()

	// Several bootstraps, and the one this coordinator is bound to is
	// deliberately not the first created.
	for index := 0; index < 5; index++ {
		seedBootstrapSizeProject(t, repositories, index)
	}
	bound := seedBootstrapSizeProject(t, repositories, 5)
	for index := 6; index < 10; index++ {
		seedBootstrapSizeProject(t, repositories, index)
	}

	document, err := currentFrontendBootstrap(ctx, repositories, info, bound.RepositoryID)
	if err != nil {
		t.Fatal(err)
	}
	if got := document.SelectedRepositoryID.GetValue(); got != bound.RepositoryID.String() {
		t.Fatalf("the document names repository %s, want the bound %s", got, bound.RepositoryID)
	}
	if got := document.SelectedWorkspaceID.GetValue(); got != bound.WorkspaceID.String() {
		t.Fatalf("the document names workspace %s, want the bound repository's own %s",
			got, bound.WorkspaceID)
	}
	if got := document.SelectedThreadID.GetValue(); got != bound.ThreadID.String() {
		t.Fatalf("the document names thread %s, want the bound repository's own %s",
			got, bound.ThreadID)
	}
	if got := document.SelectedSessionID.GetValue(); got != bound.SessionID.String() {
		t.Fatalf("the document names session %s, want the bound repository's own %s",
			got, bound.SessionID)
	}
	// And the one repository it admits is that one, so route restoration for
	// the front door needs no round trip.
	if len(document.RouteAccess.AccessibleRepositories) != 1 ||
		document.RouteAccess.AccessibleRepositories[0].GetValue() != bound.RepositoryID.String() {
		t.Fatalf("the admitted repository set = %v, want exactly the bound one",
			document.RouteAccess.AccessibleRepositories)
	}
}

// TestFE001ResolvingAnyBootstrapReturnsItsOwnScope is the resolver half: what
// the document no longer carries must be answerable per repository.
func TestFE001ResolvingAnyBootstrapReturnsItsOwnScope(t *testing.T) {
	ctx := t.Context()
	repositories := newBootstrapSizeRepositories(t)

	seeded := make([]storage.LocalBootstrap, 0, 8)
	for index := 0; index < 8; index++ {
		seeded = append(seeded, seedBootstrapSizeProject(t, repositories, index))
	}
	application, err := newFrontendRouteApplication(repositories, seeded[0].RepositoryID)
	if err != nil {
		t.Fatal(err)
	}
	for _, scope := range seeded {
		resolved, resolveErr := application.ResolveRouteScope(
			ctx, scope.RepositoryID, scope.ThreadID)
		if resolveErr != nil {
			t.Fatalf("resolving %s failed: %v", scope.RepositoryID, resolveErr)
		}
		if resolved.WorkspaceID != scope.WorkspaceID {
			t.Errorf("repository %s resolved workspace %s, want its own %s",
				scope.RepositoryID, resolved.WorkspaceID, scope.WorkspaceID)
		}
		if resolved.DefaultThread != scope.ThreadID {
			t.Errorf("repository %s resolved thread %s, want its own %s",
				scope.RepositoryID, resolved.DefaultThread, scope.ThreadID)
		}
		if resolved.DefaultSession != scope.SessionID {
			t.Errorf("repository %s resolved session %s, want its own %s",
				scope.RepositoryID, resolved.DefaultSession, scope.SessionID)
		}
		if resolved.ThreadSession != scope.SessionID {
			t.Errorf("repository %s resolved its routed thread's session as %s, "+
				"want %s", scope.RepositoryID, resolved.ThreadSession, scope.SessionID)
		}
	}
}

func newBootstrapSizeRepositories(t *testing.T) *storage.Repositories {
	t.Helper()
	database, err := storage.Open(t.Context(), storage.OpenOptions{
		Path: filepath.Join(t.TempDir(), "bootstrap-size.db"), MaximumConnections: 1,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = database.Close(t.Context()) })
	if _, err := database.Migrate(t.Context(), storage.MigrationOptions{
		ApplicationVersion: "fe001-bootstrap-size",
	}); err != nil {
		t.Fatal(err)
	}
	repositories, err := storage.NewRepositories(database, nil)
	if err != nil {
		t.Fatal(err)
	}
	return repositories
}

// seedBootstrapSizeProject makes one independent bootstrap. Distinct synthetic
// paths are all it takes -- no filesystem, git, worker or model involvement.
func seedBootstrapSizeProject(
	t *testing.T, repositories *storage.Repositories, index int,
) storage.LocalBootstrap {
	t.Helper()
	scope, err := repositories.EnsureLocalBootstrap(
		t.Context(),
		filepath.Join(t.TempDir(), fmt.Sprintf("project-%03d", index), "repo"),
		strings.Repeat(fmt.Sprintf("%x", index%16), 40),
		fmt.Sprintf("project-%03d", index),
	)
	if err != nil {
		t.Fatal(err)
	}
	return scope
}
