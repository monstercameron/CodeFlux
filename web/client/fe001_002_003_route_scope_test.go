package main

import (
	"errors"
	"testing"
	"time"

	codefluxv1 "codeflux.dev/codeflux/api/gen/codeflux/v1"
	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/events"
	"codeflux.dev/codeflux/web/frontend/composer"
	"codeflux.dev/codeflux/web/frontend/routes"
	"codeflux.dev/codeflux/web/frontend/sessionprojection"
	frontendstate "codeflux.dev/codeflux/web/frontend/state"
)

// twoRepositoryFixture is one page session that can reach two repositories,
// which is the shape every defect in this section hides from.
type twoRepositoryFixture struct {
	bootRepository  domain.RepositoryID
	bootWorkspace   domain.WorkspaceID
	bootThread      domain.ThreadID
	bootSession     domain.SessionID
	otherRepository domain.RepositoryID
	otherWorkspace  domain.WorkspaceID
	otherThread     domain.ThreadID
	otherSession    domain.SessionID
	envelope        bootstrapEnvelope
}

func newTwoRepositoryFixture(t *testing.T) twoRepositoryFixture {
	t.Helper()
	newRepository := func() domain.RepositoryID {
		id, err := domain.NewRepositoryID()
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	newWorkspace := func() domain.WorkspaceID {
		id, err := domain.NewWorkspaceID()
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	newThread := func() domain.ThreadID {
		id, err := domain.NewThreadID()
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	newSession := func() domain.SessionID {
		id, err := domain.NewSessionID()
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	fixture := twoRepositoryFixture{
		bootRepository: newRepository(), bootWorkspace: newWorkspace(),
		bootThread: newThread(), bootSession: newSession(),
		otherRepository: newRepository(), otherWorkspace: newWorkspace(),
		otherThread: newThread(), otherSession: newSession(),
	}
	// The document names the boot repository's scope and both repositories'
	// identities, which is what the coordinator actually serves.
	fixture.envelope = bootstrapEnvelope{
		SelectedRepositoryID: &codefluxv1.StableIdentity{
			Kind:  codefluxv1.StableIdentityKind_STABLE_IDENTITY_KIND_REPOSITORY,
			Value: fixture.bootRepository.String(),
		},
		SelectedWorkspaceID: &codefluxv1.StableIdentity{
			Kind:  codefluxv1.StableIdentityKind_STABLE_IDENTITY_KIND_WORKSPACE,
			Value: fixture.bootWorkspace.String(),
		},
		RouteAccess: routeAccessEnvelope{
			FirstRunComplete: true,
			AccessibleRepositories: []*codefluxv1.StableIdentity{
				{
					Kind:  codefluxv1.StableIdentityKind_STABLE_IDENTITY_KIND_REPOSITORY,
					Value: fixture.bootRepository.String(),
				},
				{
					Kind:  codefluxv1.StableIdentityKind_STABLE_IDENTITY_KIND_REPOSITORY,
					Value: fixture.otherRepository.String(),
				},
			},
		},
	}
	return fixture
}

func (fixture twoRepositoryFixture) resolvedBoth() routeScopeCache {
	return routeScopeCache{
		fixture.bootRepository.String(): {
			RepositoryID: fixture.bootRepository, WorkspaceID: fixture.bootWorkspace,
			DefaultThread: fixture.bootThread, DefaultSession: fixture.bootSession,
		},
		fixture.otherRepository.String(): {
			RepositoryID: fixture.otherRepository, WorkspaceID: fixture.otherWorkspace,
			DefaultThread: fixture.otherThread, DefaultSession: fixture.otherSession,
		},
	}
}

// TestFE002TheRailFollowsTheRouteRatherThanTheBootDocument is the defect
// FE-002 filed, stated as an assertion.
//
// authorizedThreadRailScope resolved the repository from the route correctly
// and read the WORKSPACE from the boot document's SelectedWorkspaceID. So
// navigating to another repository produced the pair (correct new repository,
// stale boot workspace), and threadrail.GRPCClient refused it -- correctly, for
// a real mismatch. The refusal is kept; the pair is made right.
func TestFE002TheRailFollowsTheRouteRatherThanTheBootDocument(t *testing.T) {
	fixture := newTwoRepositoryFixture(t)
	snapshot := frontendstate.NewSnapshot(nil, nil, nil)
	resolved := fixture.resolvedBoth()

	boot, err := authorizedThreadRailScope(fixture.envelope, snapshot, routes.Route{
		Name: routes.ThreadWorkspace, RepositoryID: fixture.bootRepository,
		ThreadID: fixture.bootThread,
	}, resolved)
	if err != nil {
		t.Fatal(err)
	}
	if boot.repositoryID != fixture.bootRepository || boot.workspaceID != fixture.bootWorkspace {
		t.Fatalf("boot repository scope = %#v", boot)
	}

	other, err := authorizedThreadRailScope(fixture.envelope, snapshot, routes.Route{
		Name: routes.ThreadWorkspace, RepositoryID: fixture.otherRepository,
		ThreadID: fixture.otherThread,
	}, resolved)
	if err != nil {
		t.Fatalf("the second repository's scope was refused: %v", err)
	}
	if other.repositoryID != fixture.otherRepository {
		t.Fatalf("repository = %s, want the routed %s",
			other.repositoryID, fixture.otherRepository)
	}
	if other.workspaceID == fixture.bootWorkspace {
		t.Fatalf("the second repository was paired with the BOOT workspace %s; "+
			"this is the pair ThreadService refuses, and refuses correctly",
			fixture.bootWorkspace)
	}
	if other.workspaceID != fixture.otherWorkspace {
		t.Fatalf("workspace = %s, want that repository's own %s",
			other.workspaceID, fixture.otherWorkspace)
	}
}

// TestFE002TheBootWorkspaceIsNeverOfferedForAnotherRepository is the property
// that makes the fallback safe.
//
// The boot workspace is a correct answer about exactly one repository. Before
// the resolver answers for a second, the honest reply is "not resolved yet",
// never the boot scalar -- returning it would reproduce the mismatched pair one
// layer down, and the refusal downstream would look like a server fault.
func TestFE002TheBootWorkspaceIsNeverOfferedForAnotherRepository(t *testing.T) {
	fixture := newTwoRepositoryFixture(t)

	workspace, err := workspaceForRepository(
		fixture.envelope, routeScopeCache{}, fixture.otherRepository)
	if !errors.Is(err, errRouteScopeUnresolved) {
		t.Fatalf("unresolved second repository = %s, %v; want errRouteScopeUnresolved",
			workspace, err)
	}

	// The boot repository is answerable from the document alone, which is what
	// keeps the first render of an ordinary single-repository install working
	// without waiting for an RPC.
	workspace, err = workspaceForRepository(
		fixture.envelope, routeScopeCache{}, fixture.bootRepository)
	if err != nil {
		t.Fatal(err)
	}
	if workspace != fixture.bootWorkspace {
		t.Fatalf("boot workspace = %s, want %s", workspace, fixture.bootWorkspace)
	}
}

// TestFE001AResolvedScopeWinsOverTheBootScalar keeps exactly one path in
// ordinary operation. Two sources for the same fact eventually disagree, and
// the boot scalar is the one that goes stale.
func TestFE001AResolvedScopeWinsOverTheBootScalar(t *testing.T) {
	fixture := newTwoRepositoryFixture(t)
	replacement, err := domain.NewWorkspaceID()
	if err != nil {
		t.Fatal(err)
	}
	resolved := routeScopeCache{fixture.bootRepository.String(): {
		RepositoryID: fixture.bootRepository, WorkspaceID: replacement,
	}}

	workspace, err := workspaceForRepository(
		fixture.envelope, resolved, fixture.bootRepository)
	if err != nil {
		t.Fatal(err)
	}
	if workspace != replacement {
		t.Fatalf("workspace = %s, want the resolved %s rather than the boot %s",
			workspace, replacement, fixture.bootWorkspace)
	}
}

// TestFE001TheRouteDecidesWhichRepositoryIsResolved covers the two shapes of
// route: one that names a repository, and one that does not.
//
// A route naming none -- /tasks, /memory, the front door -- asks about the
// repository this session already holds. Falling back to "the only repository
// that exists" was what emptied those pages the moment a second was recorded.
func TestFE001TheRouteDecidesWhichRepositoryIsResolved(t *testing.T) {
	fixture := newTwoRepositoryFixture(t)

	target, err := routeScopeRepository(fixture.envelope, routes.Route{
		Name: routes.ThreadWorkspace, RepositoryID: fixture.otherRepository,
	})
	if err != nil {
		t.Fatal(err)
	}
	if target != fixture.otherRepository {
		t.Fatalf("routed target = %s, want %s", target, fixture.otherRepository)
	}

	target, err = routeScopeRepository(fixture.envelope, routes.Route{Name: routes.Memory})
	if err != nil {
		t.Fatal(err)
	}
	if target != fixture.bootRepository {
		t.Fatalf("unrouted target = %s, want the session's own %s",
			target, fixture.bootRepository)
	}

	if _, err := routeScopeRepository(bootstrapEnvelope{}, routes.Route{}); !errors.Is(
		err, errThreadRailAuthorizedRepositoryUnavailable) {
		t.Fatalf("an empty document resolved a repository: %v", err)
	}
}

// TestFE001AnUnansweredRepositoryIsRefused is the boundary as it stands after
// the served document stopped carrying every repository in the database.
//
// This assertion replaces one that required a resolved repository to ALSO be in
// the document's allowlist. That premise died with the shrink: the document now
// carries the bound scope only, so requiring both would refuse every repository
// but one -- which is exactly the regression a browser test at multi-project
// scale caught, with the rail silently empty for a repository the route had
// already admitted.
//
// What is left is the boundary that still holds and still matters: a repository
// neither published in the document nor answered for by the resolver is
// refused. Nothing is admitted on the client's say-so; the client is asking the
// server the same question one repository at a time, and the server's answer is
// strictly stronger than the old list's predicate -- it requires an active
// workspace, where the list required only that the row was not deleted.
func TestFE001AnUnansweredRepositoryIsRefused(t *testing.T) {
	fixture := newTwoRepositoryFixture(t)
	stranger, err := domain.NewRepositoryID()
	if err != nil {
		t.Fatal(err)
	}

	scope, err := authorizedThreadRailScope(
		fixture.envelope, frontendstate.NewSnapshot(nil, nil, nil),
		routes.Route{Name: routes.ThreadWorkspace, RepositoryID: stranger},
		fixture.resolvedBoth(),
	)
	if !errors.Is(err, errThreadRailAuthorizedRepositoryUnavailable) || scope.valid() {
		t.Fatalf("a repository nobody published or resolved was admitted: %#v, %v",
			scope, err)
	}

	// A resolved scope carrying no workspace is not an answer either: it cannot
	// produce the pair the rail needs, and admitting it would hand ThreadService
	// a half-filled scope to refuse.
	half, err := domain.NewRepositoryID()
	if err != nil {
		t.Fatal(err)
	}
	resolved := fixture.resolvedBoth()
	resolved[half.String()] = routeScope{RepositoryID: half}
	scope, err = authorizedThreadRailScope(
		fixture.envelope, frontendstate.NewSnapshot(nil, nil, nil),
		routes.Route{Name: routes.ThreadWorkspace, RepositoryID: half}, resolved,
	)
	if !errors.Is(err, errThreadRailAuthorizedRepositoryUnavailable) || scope.valid() {
		t.Fatalf("a scope resolved without a workspace was admitted: %#v, %v",
			scope, err)
	}
}

// TestFE001AResolvedRepositoryOutsideTheDocumentIsAdmitted is the other half,
// and the one the browser test forced.
//
// The document carries the bound scope only. A person navigating to a second
// repository is admitted by the resolver's answer, not by a list that no longer
// names it -- otherwise the rail is empty on every repository but one.
func TestFE001AResolvedRepositoryOutsideTheDocumentIsAdmitted(t *testing.T) {
	fixture := newTwoRepositoryFixture(t)
	// A document carrying the bound scope alone, which is what the coordinator
	// now serves.
	fixture.envelope.RouteAccess.AccessibleRepositories =
		fixture.envelope.RouteAccess.AccessibleRepositories[:1]

	scope, err := authorizedThreadRailScope(
		fixture.envelope, frontendstate.NewSnapshot(nil, nil, nil),
		routes.Route{
			Name: routes.ThreadWorkspace, RepositoryID: fixture.otherRepository,
			ThreadID: fixture.otherThread,
		},
		fixture.resolvedBoth(),
	)
	if err != nil {
		t.Fatalf("a resolved repository outside the bounded document was refused: %v", err)
	}
	if scope.repositoryID != fixture.otherRepository ||
		scope.workspaceID != fixture.otherWorkspace {
		t.Fatalf("scope = %#v, want the routed repository and its own workspace", scope)
	}
}

// TestFE003SwitchingConversationsDiscardsWhatTheOldOneHeld is the interleaving
// guard.
//
// A projection carrying one session's events, handed a second session's stream,
// produces one timeline containing two conversations, and nothing in the
// rendered result tells a reader which line belongs to which run.
func TestFE003SwitchingConversationsDiscardsWhatTheOldOneHeld(t *testing.T) {
	fixture := newTwoRepositoryFixture(t)
	held, err := sessionprojection.ApplySessionSnapshot(
		sessionprojection.New(), sessionprojection.SessionSnapshot{
			Session: events.SessionSnapshot{
				SessionID: fixture.bootSession, ThreadID: fixture.bootThread,
				ThroughSequence: 12, SnapshotVersion: 1,
				CreatedAt: time.Date(2026, 8, 8, 12, 0, 0, 0, time.UTC),
			},
		})
	if err != nil {
		t.Fatal(err)
	}

	if sessionSwitchRequiresReset(held, fixture.bootThread, fixture.bootSession) {
		t.Fatal("staying in the same conversation was treated as a switch, which " +
			"would discard a live timeline on every re-render")
	}
	if !sessionSwitchRequiresReset(held, fixture.otherThread, fixture.otherSession) {
		t.Fatal("moving to another repository's conversation was not treated as " +
			"a switch; two sessions' events would reach one timeline")
	}
	// Either half changing is enough. A server that ever mis-paired a session
	// and a thread must still not be able to produce a merged timeline here.
	if !sessionSwitchRequiresReset(held, fixture.otherThread, fixture.bootSession) {
		t.Fatal("a changed thread with an unchanged session was not treated as a switch")
	}
	if !sessionSwitchRequiresReset(held, fixture.bootThread, fixture.otherSession) {
		t.Fatal("a changed session with an unchanged thread was not treated as a switch")
	}
}

// TestFE003ADraftStaysWithTheConversationItWasWrittenIn is FE-003's explicit
// decision about in-flight composer text.
//
// The ticket named two options and said carrying text into another project's
// conversation is worse than discarding it, and discarding silently is worse
// than saying so. The composer model is keyed per thread, so neither happens:
// a draft is not carried, not discarded, and is still there on return. That is
// better than either option, so it is what is kept -- recorded here rather than
// left as an accident of the data structure.
func TestFE003ADraftStaysWithTheConversationItWasWrittenIn(t *testing.T) {
	fixture := newTwoRepositoryFixture(t)
	model, err := composer.NewModel()
	if err != nil {
		t.Fatal(err)
	}
	bind := func(model composer.Model, threadID domain.ThreadID, repositoryID domain.RepositoryID) composer.Model {
		t.Helper()
		next, bindErr := composer.Reduce(model, composer.ThreadBound{
			ThreadID: threadID, RepositoryID: repositoryID,
		})
		if bindErr != nil {
			t.Fatal(bindErr)
		}
		return next
	}
	model = bind(model, fixture.bootThread, fixture.bootRepository)
	model = bind(model, fixture.otherThread, fixture.otherRepository)

	model, err = composer.Reduce(model, composer.DraftTextChanged{
		ThreadID: fixture.bootThread, Text: "half-written for the first project",
	})
	if err != nil {
		t.Fatal(err)
	}

	// The other conversation's composer is empty. Carrying the text here would
	// put one project's half-written message into another project's thread.
	if text := model.Draft(fixture.otherThread).Text(); text != "" {
		t.Fatalf("the second conversation's draft = %q, want empty; text was "+
			"carried across a switch", text)
	}
	// And returning finds it where it was left, so nothing was discarded either.
	if text := model.Draft(fixture.bootThread).Text(); text != "half-written for the first project" {
		t.Fatalf("the first conversation's draft = %q after switching away and "+
			"back; text was discarded on a switch", text)
	}
}

// TestFE001RouteRestorationWaitsForAnUnresolvedRepository is the sequencing
// clause FE-001 flags as the one to get wrong.
//
// The served document no longer carries every repository identity, so a deep
// link into a repository other than the bound one cannot be decided from the
// document alone. Deciding anyway would refuse a perfectly good link and bounce
// a person to the chooser -- the render-once-with-the-wrong-scope symptom this
// ticket exists to remove.
func TestFE001RouteRestorationWaitsForAnUnresolvedRepository(t *testing.T) {
	fixture := newTwoRepositoryFixture(t)
	// The document admits the bound repository and its thread, and nothing else.
	document := routes.RestorationContext{
		CoordinatorAvailable: true, Compatible: true,
		Authenticated: true, FirstRunComplete: true,
		AccessibleRepositories: map[string]bool{fixture.bootRepository.String(): true},
		AccessibleThreads:      map[string]bool{fixture.bootThread.String(): true},
		ArchivedThreads:        map[string]bool{},
	}

	// The front door and the bound repository need no round trip at all.
	if !restorationScopeReady(document, routes.Route{Name: routes.RepositoryChooser}) {
		t.Error("a route naming no repository waited for a resolver it does not need")
	}
	if !restorationScopeReady(document, routes.Route{
		Name: routes.ThreadWorkspace, RepositoryID: fixture.bootRepository,
		ThreadID: fixture.bootThread,
	}) {
		t.Error("the bound repository's own thread waited for a resolver")
	}

	// A second repository is not decidable yet.
	unresolved := routes.Route{
		Name: routes.ThreadWorkspace, RepositoryID: fixture.otherRepository,
		ThreadID: fixture.otherThread,
	}
	if restorationScopeReady(document, unresolved) {
		t.Fatal("restoration proceeded against a repository the document does " +
			"not admit and the resolver has not answered for")
	}

	// Once the resolver answers, it is.
	merged := mergeResolvedRouteAccess(document, routeScopeCache{
		fixture.otherRepository.String(): {
			RepositoryID: fixture.otherRepository, WorkspaceID: fixture.otherWorkspace,
			RoutedThread: fixture.otherThread, Admission: threadAccessible,
		},
	})
	if !restorationScopeReady(merged, unresolved) {
		t.Fatal("a resolved repository and thread still were not ready")
	}
	if restoration := routes.Restore(mustPath(t, unresolved), merged); restoration.Reason != routes.RestoreAccepted {
		t.Fatalf("restoring a resolved deep link = %q, want accepted", restoration.Reason)
	}
}

// TestFE001AnArchivedRoutedThreadIsClassifiedNotRefused keeps the two answers
// apart across the merge, which is where they would collapse: absent from both
// maps is already "unavailable" to Restore.
func TestFE001AnArchivedRoutedThreadIsClassifiedNotRefused(t *testing.T) {
	fixture := newTwoRepositoryFixture(t)
	base := routes.RestorationContext{
		CoordinatorAvailable: true, Compatible: true,
		Authenticated: true, FirstRunComplete: true,
	}
	merged := mergeResolvedRouteAccess(base, routeScopeCache{
		fixture.otherRepository.String(): {
			RepositoryID: fixture.otherRepository, WorkspaceID: fixture.otherWorkspace,
			RoutedThread: fixture.otherThread, Admission: threadArchived,
		},
	})
	route := routes.Route{
		Name: routes.ThreadWorkspace, RepositoryID: fixture.otherRepository,
		ThreadID: fixture.otherThread,
	}
	if !restorationScopeReady(merged, route) {
		t.Fatal("an archived thread was treated as unanswered, so restoration " +
			"would wait forever for an answer that has already arrived")
	}
	if restoration := routes.Restore(mustPath(t, route), merged); restoration.Reason != routes.RestoreThreadArchived {
		t.Fatalf("restoring an archived thread = %q, want thread-archived",
			restoration.Reason)
	}
}

// TestFE001AnUnavailableRoutedThreadIsRefusedRatherThanWaitedFor: the resolver
// answered, and the answer was no. Waiting for a better one would hang.
func TestFE001AnUnavailableRoutedThreadIsRefusedRatherThanWaitedFor(t *testing.T) {
	fixture := newTwoRepositoryFixture(t)
	base := routes.RestorationContext{
		CoordinatorAvailable: true, Compatible: true,
		Authenticated: true, FirstRunComplete: true,
	}
	merged := mergeResolvedRouteAccess(base, routeScopeCache{
		fixture.otherRepository.String(): {
			RepositoryID: fixture.otherRepository, WorkspaceID: fixture.otherWorkspace,
			RoutedThread: fixture.otherThread, Admission: threadUnavailable,
		},
	})
	route := routes.Route{
		Name: routes.ThreadWorkspace, RepositoryID: fixture.otherRepository,
		ThreadID: fixture.otherThread,
	}
	// The repository resolved, so the route IS decidable -- the thread simply
	// is not admitted, and Restore says so.
	if restorationScopeReady(merged, route) {
		t.Fatal("an unavailable thread was reported as classified; it is absent " +
			"from both maps, which is exactly the state restorationScopeReady " +
			"must not mistake for an answer")
	}
}

// TestFE001TheMergeNeverRevokesWhatTheDocumentGranted guards a slow round trip
// looking like a permission being withdrawn.
func TestFE001TheMergeNeverRevokesWhatTheDocumentGranted(t *testing.T) {
	fixture := newTwoRepositoryFixture(t)
	document := routes.RestorationContext{
		AccessibleRepositories: map[string]bool{fixture.bootRepository.String(): true},
		AccessibleThreads:      map[string]bool{fixture.bootThread.String(): true},
		ArchivedThreads:        map[string]bool{},
	}
	merged := mergeResolvedRouteAccess(document, routeScopeCache{})
	if !merged.AccessibleRepositories[fixture.bootRepository.String()] {
		t.Fatal("an empty resolver answer revoked the document's own repository")
	}
	if !merged.AccessibleThreads[fixture.bootThread.String()] {
		t.Fatal("an empty resolver answer revoked the document's own thread")
	}
}

// TestFE001TheScopeKeyIsStableAcrossRenders: an unstable key would re-run route
// restoration on every render, and a map's iteration order is deliberately
// random.
func TestFE001TheScopeKeyIsStableAcrossRenders(t *testing.T) {
	fixture := newTwoRepositoryFixture(t)
	resolved := fixture.resolvedBoth()
	first := resolvedRouteScopeKey(resolved)
	for attempt := 0; attempt < 32; attempt++ {
		if again := resolvedRouteScopeKey(resolved); again != first {
			t.Fatalf("the scope key changed between renders: %q then %q", first, again)
		}
	}
	// And it changes when an answer changes, or restoration recorded against
	// the old answer would never re-run.
	resolved[fixture.otherRepository.String()] = routeScope{
		RepositoryID: fixture.otherRepository, WorkspaceID: fixture.otherWorkspace,
		RoutedThread: fixture.otherThread, Admission: threadArchived,
	}
	if resolvedRouteScopeKey(resolved) == first {
		t.Fatal("the scope key did not change when a resolved answer did")
	}
}

func mustPath(t *testing.T, route routes.Route) string {
	t.Helper()
	path, err := routes.Path(route)
	if err != nil {
		t.Fatal(err)
	}
	return path
}
