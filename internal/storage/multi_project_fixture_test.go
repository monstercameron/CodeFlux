package storage

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// FE-010: the browser matrix (TODOS.md, "Frontend as a Front End") has
// exactly one populated thread to look at, which hides every defect that
// section files -- a client cannot be shown picking the wrong project, a
// list cannot be shown truncating, and N repositories cannot be shown
// rendering identically when N is always 1. Every ticket in that section
// needs a database that actually holds many projects to be provable at all.
//
// The fixture below builds that database synthetically. It deliberately
// does not run the ladder: TODOS.md REPO-034 gates every provider-backed
// test behind an explicit opt-in specifically so that a test needing "many
// projects" does not become a test that spends real model-provider money to
// look at a list view. EnsureLocalBootstrap keys a bootstrap on canonical
// path alone (internal/storage/local_bootstrap_repository.go), so distinct
// synthetic paths are all it takes to produce distinct projects,
// repositories, workspaces, threads and sessions with no provider call
// anywhere in the path.

// seedMultiProjectFixture builds count independent local bootstraps in one
// temporary SQLite database, following openTestRepositories' conventions,
// and returns each bootstrap's scope in the order it was created.
//
// The synthetic paths are never touched on disk: EnsureLocalBootstrap
// validates that a canonical path is absolute and non-empty, not that
// anything exists there, so seeding at count=250 costs SQLite writes only --
// no filesystem traffic, no git, no worker, no model.
//
// repoBaseName controls the last path segment of every repository, which is
// also what a caller keys a name-collision check on: pass the same name for
// every bootstrap (as the real 250-rung ladder fixture does, every
// repository named "repo" under a distinct parent) to reproduce FE-009's
// "N repositories render as the same name" defect, or a name derived from
// index to build a fixture where the defect does not apply.
func seedMultiProjectFixture(
	t *testing.T,
	count int,
	repoBaseName func(index int) string,
) (*Repositories, []LocalBootstrap) {
	t.Helper()
	if repoBaseName == nil {
		repoBaseName = func(int) string { return "repo" }
	}
	repositories := openTestRepositories(t)
	root := t.TempDir()
	identity := strings.Repeat("a", 40)
	bootstraps := make([]LocalBootstrap, 0, count)
	for index := 0; index < count; index++ {
		path := filepath.Join(root, fmt.Sprintf("project-%04d", index), repoBaseName(index))
		name := fmt.Sprintf("Project %04d", index)
		scope, err := repositories.EnsureLocalBootstrap(t.Context(), path, identity, name)
		if err != nil {
			t.Fatalf("seed bootstrap %d at %s: %v", index, path, err)
		}
		bootstraps = append(bootstraps, scope)
	}
	return repositories, bootstraps
}

// TestMultiProjectFixtureSeedsDistinctProjectsAtLadderScale proves the
// fixture itself: 250 synthetic bootstraps -- the same order of magnitude as
// the 250-rung ladder TODOS.md names as "the largest multi-project database
// the repository can actually produce" -- land as 250 distinct projects,
// repositories, workspaces, threads and sessions, and reports how long that
// took so a caller never has to guess whether N=250 is affordable in an
// ordinary test run.
func TestMultiProjectFixtureSeedsDistinctProjectsAtLadderScale(t *testing.T) {
	const count = 250
	started := time.Now()
	repositories, bootstraps := seedMultiProjectFixture(t, count, nil)
	elapsed := time.Since(started)
	t.Logf("seeded %d synthetic bootstraps in %s (%s/bootstrap)",
		count, elapsed, elapsed/time.Duration(count))

	if len(bootstraps) != count {
		t.Fatalf("seeded %d bootstraps, want %d", len(bootstraps), count)
	}
	projects := make(map[string]struct{}, count)
	repositoriesSeen := make(map[string]struct{}, count)
	threads := make(map[string]struct{}, count)
	sessions := make(map[string]struct{}, count)
	for _, scope := range bootstraps {
		if !scope.Created {
			t.Fatal("a fresh synthetic path was reported as already bootstrapped")
		}
		projects[scope.ProjectID.String()] = struct{}{}
		repositoriesSeen[scope.RepositoryID.String()] = struct{}{}
		threads[scope.ThreadID.String()] = struct{}{}
		sessions[scope.SessionID.String()] = struct{}{}
	}
	for name, set := range map[string]map[string]struct{}{
		"project": projects, "repository": repositoriesSeen,
		"thread": threads, "session": sessions,
	} {
		if len(set) != count {
			t.Errorf("%d distinct %ss, want %d", len(set), name, count)
		}
	}

	// A soft, generous bound: this is not a benchmark and must not flake on a
	// slower machine, but a regression that made seeding minutes long would
	// silently make every test built on this fixture too slow to run and
	// this is the one place that would notice.
	const generousBound = 60 * time.Second
	if elapsed > generousBound {
		t.Errorf("seeding %d bootstraps took %s, want under %s -- "+
			"the fixture is too slow to use as an ordinary test at this scale",
			count, elapsed, generousBound)
	}

	access, err := repositories.ReadFrontendRouteAccess(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if len(access.AccessibleRepositories) != count {
		t.Errorf("route access reports %d accessible repositories, want %d",
			len(access.AccessibleRepositories), count)
	}
}

// TestReadFrontendRouteAccessSelectsTheOldestBootstrapNotAnyRequestedOne
// documents FE-001's defect as a currently-true fact rather than a failing
// test: ReadFrontendRouteAccess takes no repository argument at all
// (internal/storage/frontend_route_access.go) and its session branch keeps
// only the first session by identity order, which is the oldest bootstrap
// in the database. On a database holding many projects that means the
// browser is put back into whichever project happened to be opened first,
// never the one a caller actually wants.
//
// FE-001 replaces ReadFrontendRouteAccess's four scalars with a
// route-scoped resolver; when that lands this test's assertion inverts and
// should be rewritten to prove the resolver answers for the repository it
// is given, not for the oldest one.
func TestReadFrontendRouteAccessSelectsTheOldestBootstrapNotAnyRequestedOne(t *testing.T) {
	const count = 5
	repositories, bootstraps := seedMultiProjectFixture(t, count, nil)

	// The winner is derived from the rule the production query actually uses --
	// lowest session identity in string order -- rather than assumed to be the
	// first bootstrap seeded.
	//
	// This is not pedantry, and the original form of this test was genuinely
	// flaky: newUUIDv7 (internal/domain/identity.go:158-183) is a millisecond
	// timestamp followed by ten random bytes, with NO intra-millisecond
	// monotonic counter. Two identities minted inside the same millisecond
	// therefore sort against each other at random. Bootstraps are ~18ms apart
	// on average, so creation order usually matches identity order and the
	// assumption held in isolation -- then failed inside a loaded full-package
	// run, which is the worst way for a test to be wrong.
	//
	// See FE-001: this also means the production defect is stronger than
	// "picks the oldest". Between two projects bootstrapped in the same
	// millisecond, which one the front door lands on is not merely arbitrary,
	// it is NONDETERMINISTIC ACROSS RUNS on identical data.
	winner := bootstraps[0]
	for _, candidate := range bootstraps[1:] {
		if candidate.SessionID.String() < winner.SessionID.String() {
			winner = candidate
		}
	}

	access, err := repositories.ReadFrontendRouteAccess(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	// Current true behaviour (FE-001 BLOCKER, not yet fixed): the first
	// bootstrap by identity order wins, whichever project a caller wants.
	if access.SelectedRepositoryID != winner.RepositoryID {
		t.Fatalf("selected repository = %s, want the lowest-identity bootstrap %s "+
			"(current ReadFrontendRouteAccess behaviour, see FE-001)",
			access.SelectedRepositoryID, winner.RepositoryID)
	}
	if access.SelectedThreadID != winner.ThreadID || access.SelectedSessionID != winner.SessionID {
		t.Fatalf("selected thread/session = %s/%s, want the winning bootstrap's %s/%s",
			access.SelectedThreadID, access.SelectedSessionID,
			winner.ThreadID, winner.SessionID)
	}
	// The defect is that the caller's wishes play no part. Proven by the
	// selection being independent of every other seeded project, not by
	// naming one particular loser.
	if count < 2 {
		t.Fatal("this test needs at least two projects to mean anything")
	}
	if len(access.AccessibleRepositories) != count {
		t.Fatalf("accessible repositories = %d, want %d", len(access.AccessibleRepositories), count)
	}
}

// TestReadFrontendRouteAccessPayloadGrowsUnboundedWithProjectCount measures
// what FE-001's second finding describes: the served route-access document
// is not the resolver FE-001 wants, it is every accessible identity in the
// database, so its size is a function of how many projects exist rather
// than a function of the route the browser is on. This test reports the
// real measured size at N=250 rather than the TODOS.md estimate ("roughly
// 25 KB"), since the estimate was made from reading the code, not from
// running it.
func TestReadFrontendRouteAccessPayloadGrowsUnboundedWithProjectCount(t *testing.T) {
	const count = 250
	repositories, bootstraps := seedMultiProjectFixture(t, count, nil)

	access, err := repositories.ReadFrontendRouteAccess(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if len(access.AccessibleRepositories) != count {
		t.Fatalf("accessible repositories = %d, want %d", len(access.AccessibleRepositories), count)
	}
	if len(access.AccessibleThreads) != count {
		t.Fatalf("accessible threads = %d, want %d", len(access.AccessibleThreads), count)
	}

	// Approximate the identifier bytes the handler would embed into the page
	// (internal/frontendserver/handler.go marshals this same struct's
	// identities into the boot document). This is the identifier payload
	// only -- no struct/JSON framing overhead -- so it is a conservative
	// lower bound on what actually ships.
	size := len(access.SelectedWorkspaceID.String()) +
		len(access.SelectedSessionID.String()) +
		len(access.SelectedThreadID.String()) +
		len(access.SelectedRepositoryID.String())
	for _, id := range access.AccessibleRepositories {
		size += len(id.String())
	}
	for _, id := range access.AccessibleThreads {
		size += len(id.String())
	}
	for _, id := range access.ArchivedThreads {
		size += len(id.String())
	}
	t.Logf("route access identifier payload at N=%d projects: %d bytes "+
		"(%d accessible repositories, %d accessible threads)",
		count, size, len(access.AccessibleRepositories), len(access.AccessibleThreads))

	if size == 0 {
		t.Fatal("measured a zero-byte payload, the fixture did not seed anything")
	}
	_ = bootstraps
}

// TestListRepositoriesReportsClampAndMoreAtTheDeclaredBound exercises
// FE-009's first finding against the fixture: MaximumRepositoryPage (200,
// internal/storage/project_repository.go) bounds one page, and
// ListRepositories now reports RepositoryPage.Clamped and
// RepositoryPage.HasMore rather than silently rewriting an out-of-range
// limit the way it once did (the ticket's original complaint -- "a caller
// asking for 500 is answered with 200 and never told the request was
// rewritten" -- described a real defect in this same function that another
// lane has since fixed while this ticket was in flight). This fixture is
// the first one in the repository that can actually reach the bound: it
// needs more than 200 projects to exist, which nothing before FE-010 could
// produce without a ladder run.
func TestListRepositoriesReportsClampAndMoreAtTheDeclaredBound(t *testing.T) {
	const count = 250
	repositories, _ := seedMultiProjectFixture(t, count, nil)

	page, err := repositories.ListRepositories(t.Context(), 500)
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Repositories) != MaximumRepositoryPage {
		t.Fatalf("ListRepositories(ctx, 500) with %d rows present returned %d, want the clamped %d",
			count, len(page.Repositories), MaximumRepositoryPage)
	}
	if page.RequestedLimit != 500 {
		t.Errorf("RequestedLimit = %d, want 500 (the caller's actual request, unmodified)", page.RequestedLimit)
	}
	if page.AppliedLimit != MaximumRepositoryPage {
		t.Errorf("AppliedLimit = %d, want %d", page.AppliedLimit, MaximumRepositoryPage)
	}
	if !page.Clamped {
		t.Error("Clamped = false, want true: 500 exceeds MaximumRepositoryPage and was rewritten")
	}
	if !page.HasMore {
		t.Error("HasMore = false, want true: 250 seeded repositories exceed the 200-row page")
	}
	if len(page.Repositories) == count {
		t.Fatal("ListRepositories returned every seeded repository; " +
			"either MaximumRepositoryPage changed or the bound was removed, " +
			"and this test needs to be rewritten to match the new bound")
	}
}

// TestRepositoryDisplayNameCollidesAcrossProjectsAtScale documents FE-009's
// third finding: the workspace-picker display name is filepath.Base of the
// canonical path (internal/transport/workspace_service.go), and every
// ladder fixture repository is named literally "repo"
// (internal/coordinator/engine_end_to_end_test.go), so a database built the
// way the ladder actually builds one renders N rows that are
// indistinguishable by name. This test reproduces that shape from the
// storage layer, one level below the transport package that owns the
// display logic itself.
func TestRepositoryDisplayNameCollidesAcrossProjectsAtScale(t *testing.T) {
	const count = 250
	repositories, _ := seedMultiProjectFixture(t, count, func(int) string { return "repo" })

	page, err := repositories.ListRepositories(t.Context(), MaximumRepositoryPage)
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Repositories) == 0 {
		t.Fatal("no repositories listed")
	}
	names := make(map[string]int, 1)
	for _, repository := range page.Repositories {
		names[filepath.Base(repository.CanonicalPath)]++
	}
	// Current true behaviour (FE-009, not yet fixed at the display-name
	// layer even though the pagination half of FE-009 has landed): every
	// listed repository collapses to the same display name.
	if len(names) != 1 {
		t.Fatalf("display names = %v, want exactly one distinct name "+
			"(the current filepath.Base collision) across %d listed repositories",
			names, len(page.Repositories))
	}
	if names["repo"] != len(page.Repositories) {
		t.Fatalf(`%d of %d listed repositories render as "repo", want all of them `+
			"(current filepath.Base(canonicalPath) behaviour, see FE-009)",
			names["repo"], len(page.Repositories))
	}
}
