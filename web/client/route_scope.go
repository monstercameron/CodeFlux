package main

import (
	"errors"
	"sort"
	"strings"

	codefluxv1 "codeflux.dev/codeflux/api/gen/codeflux/v1"
	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/web/frontend/routes"
)

// errRouteScopeUnresolved reports that the workspace for a repository is not
// known yet, or is not knowable.
//
// It is distinct from errThreadRailAuthorizedWorkspaceUnavailable, which means
// the served document carried no workspace at all. This one means the document
// carried one for a DIFFERENT repository and the answer for this route has not
// arrived, which is a normal state for one render rather than a failure.
var errRouteScopeUnresolved = errors.New("route scope is not resolved for this repository")

// threadAdmission is what a route may do with the thread it names.
type threadAdmission string

const (
	threadUnasked     threadAdmission = ""
	threadAccessible  threadAdmission = "accessible"
	threadArchived    threadAdmission = "archived"
	threadUnavailable threadAdmission = "unavailable"
)

// routeScope is one repository's answer from FrontendRouteService: the
// workspace it binds to, and the thread and session a browser opening it should
// attach to by default (FE-001).
type routeScope struct {
	ProjectID      domain.ProjectID
	RepositoryID   domain.RepositoryID
	WorkspaceID    domain.WorkspaceID
	DefaultThread  domain.ThreadID
	DefaultSession domain.SessionID
	// RoutedThread and Admission answer for the thread the route named, and
	// RoutedSession is the session that thread streams when it is accessible.
	// They are the per-route replacement for the accessible-thread allowlist
	// the served document used to embed.
	RoutedThread  domain.ThreadID
	RoutedSession domain.SessionID
	Admission     threadAdmission
}

// routeScopeCache is what has been resolved so far, keyed by repository.
//
// A map rather than a single value, because the whole point of FE-002 is that
// a page session can move between repositories: holding one scope would
// reproduce the page-lifetime constant this replaces, one indirection further
// down.
type routeScopeCache map[string]routeScope

// routeScopeRepository decides which repository a route is asking about.
//
// A route that names one is asking about that one. A route that names none --
// /tasks, /memory, /repositories, the front door -- is asking about the
// repository this session already holds, which is the coordinator's own bound
// repository as published in the document. Falling back to "the only repository
// that exists" was what emptied those pages the moment a second one was
// recorded.
func routeScopeRepository(
	envelope bootstrapEnvelope,
	route routes.Route,
) (domain.RepositoryID, error) {
	if !route.RepositoryID.IsZero() {
		return route.RepositoryID, nil
	}
	if selected := envelope.SelectedRepositoryID; selected != nil &&
		selected.GetKind() == codefluxv1.StableIdentityKind_STABLE_IDENTITY_KIND_REPOSITORY {
		parsed, err := domain.ParseRepositoryID(selected.GetValue())
		if err == nil {
			return parsed, nil
		}
	}
	return domain.RepositoryID{}, errThreadRailAuthorizedRepositoryUnavailable
}

// workspaceForRepository answers which workspace a repository binds to.
//
// This is FE-002's actual fix. threadrail_transport.go read
// envelope.SelectedWorkspaceID -- one scalar, chosen at page load -- so
// navigating to a second repository produced the pair (correct new repository,
// stale boot workspace) and ThreadService refused it. Correctly: that IS a
// mismatch. The refusal is kept and the pair is made right instead.
//
// The resolved answer wins over the boot scalar even for the boot repository,
// so there is exactly one path in ordinary operation rather than two that can
// disagree. The boot scalar is the fallback for the boot repository only, and
// only until the resolver has answered -- it is right for that one repository
// by construction, and wrong for every other, which is why it may never be
// returned for one it was not published for.
func workspaceForRepository(
	envelope bootstrapEnvelope,
	resolved routeScopeCache,
	repositoryID domain.RepositoryID,
) (domain.WorkspaceID, error) {
	if repositoryID.IsZero() {
		return domain.WorkspaceID{}, errThreadRailAuthorizedRepositoryUnavailable
	}
	if scope, ok := resolved[repositoryID.String()]; ok && !scope.WorkspaceID.IsZero() {
		return scope.WorkspaceID, nil
	}
	boot := envelope.SelectedRepositoryID
	if boot == nil ||
		boot.GetKind() != codefluxv1.StableIdentityKind_STABLE_IDENTITY_KIND_REPOSITORY ||
		boot.GetValue() != repositoryID.String() {
		return domain.WorkspaceID{}, errRouteScopeUnresolved
	}
	workspace := envelope.SelectedWorkspaceID
	if workspace == nil ||
		workspace.GetKind() != codefluxv1.StableIdentityKind_STABLE_IDENTITY_KIND_WORKSPACE {
		return domain.WorkspaceID{}, errThreadRailAuthorizedWorkspaceUnavailable
	}
	parsed, err := domain.ParseWorkspaceID(workspace.GetValue())
	if err != nil {
		return domain.WorkspaceID{}, errThreadRailAuthorizedWorkspaceUnavailable
	}
	return parsed, nil
}

// defaultSessionForThread answers which session a thread streams, from the
// resolved scopes rather than from the boot document (FE-003).
//
// The rail's own rows carry a session for every thread it lists, and that stays
// the primary answer. This covers the moment before the rail has loaded: a
// person who navigated straight to another repository's thread has a route and
// no rows yet, and attaching to the boot session would interleave two
// conversations' events into one timeline.
func defaultSessionForThread(
	resolved routeScopeCache,
	repositoryID domain.RepositoryID,
	threadID domain.ThreadID,
) (domain.SessionID, bool) {
	scope, ok := resolved[repositoryID.String()]
	if !ok {
		return domain.SessionID{}, false
	}
	if scope.RoutedThread == threadID && !scope.RoutedSession.IsZero() &&
		scope.Admission == threadAccessible {
		return scope.RoutedSession, true
	}
	if scope.DefaultThread.IsZero() || scope.DefaultThread != threadID ||
		scope.DefaultSession.IsZero() {
		return domain.SessionID{}, false
	}
	return scope.DefaultSession, true
}

// restorationScopeReady reports whether route restoration can decide this
// route yet (FE-001).
//
// The served document carries the bound scope only, so a route naming that
// repository -- the front door, and every page of an ordinary
// single-repository install -- is decidable immediately and never waits. A
// route naming a different repository is not decidable until the resolver has
// answered for it, and restoring early would refuse a perfectly good deep link
// and bounce a person to the chooser.
//
// A route naming no repository is always ready: nothing Restore checks about
// it depends on the allowlist.
func restorationScopeReady(
	context routes.RestorationContext,
	route routes.Route,
) bool {
	if route.RepositoryID.IsZero() {
		return true
	}
	if !context.AccessibleRepositories[route.RepositoryID.String()] {
		return false
	}
	if route.ThreadID.IsZero() {
		return true
	}
	// A thread must be classified before it is judged. Absent from both maps
	// means "the answer has not arrived", which is indistinguishable from
	// "unavailable" to Restore -- so the wait happens here, where the two can
	// still be told apart.
	identity := route.ThreadID.String()
	return context.AccessibleThreads[identity] || context.ArchivedThreads[identity]
}

// resolvedRouteScopeKey keys a restoration on what has been resolved.
//
// Without it, restoration would be recorded as done against the answer it had
// at the time and never re-run when a later answer arrived -- so a deep link
// resolved one render too late would stay unrestored.
func resolvedRouteScopeKey(resolved routeScopeCache) string {
	identities := make([]string, 0, len(resolved))
	for identity, scope := range resolved {
		identities = append(identities, identity+":"+
			scope.WorkspaceID.String()+":"+
			scope.RoutedThread.String()+":"+string(scope.Admission))
	}
	// Sorted, because a map's iteration order is deliberately random and an
	// unsorted key would change on every render, re-running restoration
	// forever.
	sort.Strings(identities)
	return strings.Join(identities, ",")
}

// mergeResolvedRouteAccess adds what the resolver answered to the allowlists
// route restoration checks (FE-001).
//
// The served document no longer carries every repository and thread identity in
// the database -- that is the payload that grew without bound and failed
// outright past 10,000 rows. What replaces it is this: the client asks about
// the one route it is restoring, and merges that answer into the same maps
// Restore has always read. Restore is unchanged, and so is what it enforces;
// only the source of the answer moved from a list to a question.
//
// Nothing is ever REMOVED from the maps here. A resolver that has not answered
// yet must not be able to revoke access the document already granted, or a
// slow round trip would look like a permission being withdrawn.
func mergeResolvedRouteAccess(
	context routes.RestorationContext,
	resolved routeScopeCache,
) routes.RestorationContext {
	if context.AccessibleRepositories == nil {
		context.AccessibleRepositories = map[string]bool{}
	}
	if context.AccessibleThreads == nil {
		context.AccessibleThreads = map[string]bool{}
	}
	if context.ArchivedThreads == nil {
		context.ArchivedThreads = map[string]bool{}
	}
	for identity, scope := range resolved {
		// A resolved scope means the repository exists, is undeleted and has an
		// active workspace -- which is strictly stronger than the predicate the
		// embedded allowlist used, so this admits nothing the list would have
		// refused.
		context.AccessibleRepositories[identity] = true
		if scope.RoutedThread.IsZero() {
			continue
		}
		switch scope.Admission {
		case threadAccessible:
			context.AccessibleThreads[scope.RoutedThread.String()] = true
		case threadArchived:
			context.ArchivedThreads[scope.RoutedThread.String()] = true
		}
		// threadUnavailable adds nothing, which is what makes Restore refuse
		// it: absence from both maps is already the "unavailable" answer.
	}
	return context
}
