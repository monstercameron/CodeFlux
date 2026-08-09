package routes

import (
	"testing"

	"codeflux.dev/codeflux/internal/domain"
)

// TestFE009AnUncomputableAllowlistSendsAPersonToDiagnostics is the client half
// of FE-009's third bound.
//
// maxFrontendRouteAccessIdentities is the only bound on the embedded
// allowlist, and past it the read FAILS rather than truncating.
// frontendserver then falls back to the bootstrap captured at handler
// construction -- correct for a transient provider failure, wrong for a
// permanent bound, because the browser is served a frozen document with no
// error, forever.
//
// The server now marks that document. This is what the client must do with the
// mark: stop routing on an allowlist it knows is uncomputable, and say so.
func TestFE009AnUncomputableAllowlistSendsAPersonToDiagnostics(t *testing.T) {
	restoration := Restore("/", RestorationContext{
		CoordinatorAvailable:     true,
		Compatible:               true,
		Authenticated:            true,
		FirstRunComplete:         true,
		RouteAccessBoundExceeded: true,
	})
	if restoration.Route.Name != Diagnostics {
		t.Fatalf("route = %v, want Diagnostics", restoration.Route.Name)
	}
	if restoration.Reason != RestoreRouteAccessBoundExceeded {
		t.Fatalf("reason = %q, want %q; a permanent bound reported as a "+
			"connection problem sends a person to reconnect forever",
			restoration.Reason, RestoreRouteAccessBoundExceeded)
	}
}

// TestFE009TheBoundIsNotReportedAsAnInaccessibleRepository is the failure mode
// that made this worth a separate check rather than a fall-through.
//
// When the allowlist cannot be computed the three maps are empty, and an empty
// allowlist means "no repository is accessible" to every check below. Falling
// through would tell a person their repository is unavailable when it is
// merely uncountable -- a specific, actionable, and entirely wrong claim.
func TestFE009TheBoundIsNotReportedAsAnInaccessibleRepository(t *testing.T) {
	repositoryID, err := domain.NewRepositoryID()
	if err != nil {
		t.Fatal(err)
	}
	threadID, err := domain.NewThreadID()
	if err != nil {
		t.Fatal(err)
	}
	path, err := Path(Route{
		Name: ThreadWorkspace, RepositoryID: repositoryID, ThreadID: threadID,
	})
	if err != nil {
		t.Fatal(err)
	}

	restoration := Restore(path, RestorationContext{
		CoordinatorAvailable:     true,
		Compatible:               true,
		Authenticated:            true,
		FirstRunComplete:         true,
		RouteAccessBoundExceeded: true,
		// Deliberately empty, which is what an uncomputable allowlist looks
		// like from here.
		AccessibleRepositories: map[string]bool{},
		AccessibleThreads:      map[string]bool{},
		ArchivedThreads:        map[string]bool{},
	})
	if restoration.Reason == RestoreRepositoryUnavailable ||
		restoration.Reason == RestoreThreadUnavailable {
		t.Fatalf("reason = %q: an uncomputable allowlist was reported as a "+
			"specific missing repository or thread", restoration.Reason)
	}
	if restoration.Reason != RestoreRouteAccessBoundExceeded {
		t.Fatalf("reason = %q, want %q", restoration.Reason,
			RestoreRouteAccessBoundExceeded)
	}
}

// TestFE009AWorkingAllowlistIsUnaffected guards the cheap way to pass the two
// tests above: sending everybody to diagnostics.
func TestFE009AWorkingAllowlistIsUnaffected(t *testing.T) {
	repositoryID, err := domain.NewRepositoryID()
	if err != nil {
		t.Fatal(err)
	}
	threadID, err := domain.NewThreadID()
	if err != nil {
		t.Fatal(err)
	}
	path, err := Path(Route{
		Name: ThreadWorkspace, RepositoryID: repositoryID, ThreadID: threadID,
	})
	if err != nil {
		t.Fatal(err)
	}

	restoration := Restore(path, RestorationContext{
		CoordinatorAvailable:   true,
		Compatible:             true,
		Authenticated:          true,
		FirstRunComplete:       true,
		AccessibleRepositories: map[string]bool{repositoryID.String(): true},
		AccessibleThreads:      map[string]bool{threadID.String(): true},
		ArchivedThreads:        map[string]bool{},
	})
	if restoration.Reason != RestoreAccepted {
		t.Fatalf("reason = %q, want accepted", restoration.Reason)
	}
	if restoration.Route.Name != ThreadWorkspace {
		t.Fatalf("route = %v, want ThreadWorkspace", restoration.Route.Name)
	}
}

// TestFE009TheBoundIsDistinctFromAnUnavailableCoordinator: the two conditions
// share a destination and must not share a reason, because only one of them
// clears by waiting.
func TestFE009TheBoundIsDistinctFromAnUnavailableCoordinator(t *testing.T) {
	unavailable := Restore("/", RestorationContext{
		CoordinatorAvailable:     false,
		RouteAccessBoundExceeded: true,
	})
	if unavailable.Reason != RestoreCoordinatorUnavailable {
		t.Fatalf("reason = %q, want coordinator-unavailable to win when the "+
			"coordinator is not answering at all", unavailable.Reason)
	}
	bound := Restore("/", RestorationContext{
		CoordinatorAvailable:     true,
		RouteAccessBoundExceeded: true,
	})
	if bound.Reason == RestoreCoordinatorUnavailable {
		t.Fatal("a permanent route-access bound was reported as an unavailable " +
			"coordinator, which is the one thing retrying will not fix")
	}
}

// TestTheRepositoryChooserHasItsOwnCanonicalPath is a route defect found by
// driving the console: clicking "Repositories" in the navigation rail landed on
// the thread workspace, and typing /repositories did the same.
//
// Map() has always declared "/repositories" as this route's pattern and Parse
// has always accepted it, but Path answered "/". Route restoration
// canonicalises by comparing Path(Restore(here)) against the current path and
// navigating when they differ, so /repositories was immediately replaced with
// "/" -- the front door, which redirects into the open thread. The rail's own
// item is built from Path, so it pointed at the front door too. The page could
// not be reached from anywhere.
func TestTheRepositoryChooserHasItsOwnCanonicalPath(t *testing.T) {
	path, err := Path(Route{Name: RepositoryChooser})
	if err != nil {
		t.Fatal(err)
	}
	if path != "/repositories" {
		t.Fatalf("the chooser's canonical path is %q; it must be the pattern "+
			"Map() declares, or restoration navigates away from it", path)
	}
	// The round trip has to close: Parse of the canonical path must give back
	// the route it came from, or canonicalisation loops.
	parsed, err := Parse(path)
	if err != nil {
		t.Fatal(err)
	}
	if parsed.Name != RepositoryChooser {
		t.Fatalf("%q parses to %v, not the chooser", path, parsed.Name)
	}
	// And the pattern the map advertises is the same string, so the two cannot
	// drift apart again.
	var pattern string
	for _, spec := range Map() {
		if spec.Name == RepositoryChooser {
			pattern = spec.Pattern
		}
	}
	if pattern != path {
		t.Fatalf("Map() advertises %q and Path returns %q", pattern, path)
	}
}

// TestTheFrontDoorStillOpensOntoTheWork guards the behaviour the path change
// must not disturb: "/" puts somebody back into the conversation they have
// open rather than asking them to pick a repository they picked days ago.
func TestTheFrontDoorStillOpensOntoTheWork(t *testing.T) {
	repositoryID, err := domain.NewRepositoryID()
	if err != nil {
		t.Fatal(err)
	}
	threadID, err := domain.NewThreadID()
	if err != nil {
		t.Fatal(err)
	}
	restoration := Restore("/", RestorationContext{
		CoordinatorAvailable: true, Compatible: true,
		Authenticated: true, FirstRunComplete: true,
		OpenRepositoryID: repositoryID, OpenThreadID: threadID,
		AccessibleRepositories: map[string]bool{repositoryID.String(): true},
		AccessibleThreads:      map[string]bool{threadID.String(): true},
	})
	if restoration.Route.Name != ThreadWorkspace {
		t.Fatalf("the front door landed on %v, want the open thread",
			restoration.Route.Name)
	}
}
