package storage

import (
	"path/filepath"
	"strings"
	"testing"

	"codeflux.dev/codeflux/internal/domain"
)

// TestFE001ThreadAdmissionAnswersPerRouteRatherThanByAllowlist is what replaces
// the accessible-thread list the served document used to embed.
//
// That list grew with the database and failed outright past 10,000 identities,
// after which the browser was served a frozen document forever. A route asks
// about the one thread it names instead, and the three outcomes a person acts
// on differently stay three outcomes.
func TestFE001ThreadAdmissionAnswersPerRouteRatherThanByAllowlist(t *testing.T) {
	repositories := openTestRepositories(t)
	ctx := t.Context()

	scope, err := repositories.EnsureLocalBootstrap(
		ctx, filepath.Join(t.TempDir(), "repo"),
		strings.Repeat("a", 40), "admission")
	if err != nil {
		t.Fatal(err)
	}

	// Accessible: the repository's own live thread.
	resolved, err := repositories.ResolveRepositoryRouteScopeForThread(
		ctx, scope.RepositoryID, scope.ThreadID)
	if err != nil {
		t.Fatal(err)
	}
	if resolved.Thread != ThreadRouteAccessible {
		t.Fatalf("a live thread reported %q, want accessible", resolved.Thread)
	}
	if resolved.ThreadSession != scope.SessionID {
		t.Fatalf("thread session = %s, want %s", resolved.ThreadSession, scope.SessionID)
	}

	// Unasked: a zero thread asks nothing and must not be answered anyway.
	unasked, err := repositories.ResolveRepositoryRouteScopeForThread(
		ctx, scope.RepositoryID, domain.ThreadID{})
	if err != nil {
		t.Fatal(err)
	}
	if unasked.Thread != ThreadRouteUnasked {
		t.Fatalf("an unasked thread reported %q, want the empty admission", unasked.Thread)
	}
	if !unasked.ThreadSession.IsZero() {
		t.Fatalf("an unasked thread carried session %s", unasked.ThreadSession)
	}

	// Unavailable: a thread identity that exists nowhere.
	absent, err := domain.NewThreadID()
	if err != nil {
		t.Fatal(err)
	}
	missing, err := repositories.ResolveRepositoryRouteScopeForThread(
		ctx, scope.RepositoryID, absent)
	if err != nil {
		t.Fatal(err)
	}
	if missing.Thread != ThreadRouteUnavailable {
		t.Fatalf("an absent thread reported %q, want unavailable", missing.Thread)
	}
}

// TestFE001AnArchivedThreadIsNotReportedAsMissing keeps two answers apart that
// a person acts on differently.
//
// An archived conversation can be seen and unarchived; an unavailable one is
// gone. Telling somebody the first is the second contradicts what their own
// archive shows them, and routes.Restore already distinguishes them -- so the
// resolver replacing that list must distinguish them too.
func TestFE001AnArchivedThreadIsNotReportedAsMissing(t *testing.T) {
	repositories := openTestRepositories(t)
	ctx := t.Context()

	scope, err := repositories.EnsureLocalBootstrap(
		ctx, filepath.Join(t.TempDir(), "repo"),
		strings.Repeat("b", 40), "archive")
	if err != nil {
		t.Fatal(err)
	}
	thread, err := repositories.GetThread(ctx, scope.ThreadID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := repositories.ArchiveThread(ctx, ArchiveThread{
		ThreadID: scope.ThreadID, Archived: true,
		ExpectedRevision: thread.Revision,
		IdempotencyKey:   "fe001-archive-1",
	}); err != nil {
		t.Fatal(err)
	}

	resolved, err := repositories.ResolveRepositoryRouteScopeForThread(
		ctx, scope.RepositoryID, scope.ThreadID)
	if err != nil {
		t.Fatal(err)
	}
	if resolved.Thread != ThreadRouteArchived {
		t.Fatalf("an archived thread reported %q, want archived", resolved.Thread)
	}
	if !resolved.ThreadSession.IsZero() {
		t.Fatalf("an archived thread carried a session to subscribe to: %s",
			resolved.ThreadSession)
	}
}

// TestFE001AnotherRepositorysThreadIsIndistinguishableFromAMissingOne is the
// boundary the per-route answer must not weaken.
//
// Reporting "archived" or "exists but not yours" about another repository's
// thread would let a caller discover that it exists by guessing identities. All
// three -- deleted, absent, someone else's -- are one answer on purpose.
func TestFE001AnotherRepositorysThreadIsIndistinguishableFromAMissingOne(t *testing.T) {
	repositories := openTestRepositories(t)
	ctx := t.Context()

	first, err := repositories.EnsureLocalBootstrap(
		ctx, filepath.Join(t.TempDir(), "first"),
		strings.Repeat("c", 40), "first")
	if err != nil {
		t.Fatal(err)
	}
	second, err := repositories.EnsureLocalBootstrap(
		ctx, filepath.Join(t.TempDir(), "second"),
		strings.Repeat("d", 40), "second")
	if err != nil {
		t.Fatal(err)
	}

	crossed, err := repositories.ResolveRepositoryRouteScopeForThread(
		ctx, first.RepositoryID, second.ThreadID)
	if err != nil {
		t.Fatal(err)
	}
	if crossed.Thread != ThreadRouteUnavailable {
		t.Fatalf("another repository's thread reported %q, want unavailable; "+
			"any other answer confirms that thread exists to a caller with no "+
			"right to know", crossed.Thread)
	}
	if !crossed.ThreadSession.IsZero() {
		t.Fatalf("another repository's session leaked: %s", crossed.ThreadSession)
	}

	absent, err := domain.NewThreadID()
	if err != nil {
		t.Fatal(err)
	}
	missing, err := repositories.ResolveRepositoryRouteScopeForThread(
		ctx, first.RepositoryID, absent)
	if err != nil {
		t.Fatal(err)
	}
	if missing.Thread != crossed.Thread {
		t.Fatalf("a nonexistent thread (%q) and another repository's thread "+
			"(%q) are distinguishable", missing.Thread, crossed.Thread)
	}
}
