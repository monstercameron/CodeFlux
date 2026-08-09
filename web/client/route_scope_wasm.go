//go:build js && wasm

package main

import (
	"context"
	"time"

	codefluxv1 "codeflux.dev/codeflux/api/gen/codeflux/v1"
	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/web/frontend/routes"
	"codeflux.dev/codeflux/web/frontend/sessionclient"
	"github.com/monstercameron/GoGRPCBridge/pkg/grpctunnel"
	"github.com/monstercameron/GoWebComponents/v5/fetch"
	"github.com/monstercameron/GoWebComponents/v5/ui"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
)

// routeScopeTimeout bounds the resolver call.
//
// It is short because nothing renders its own data until this answers: a
// resolver that hangs is a blank rail, so it must reach a state it can report.
const routeScopeTimeout = 8 * time.Second

// useResolvedRouteScope asks the coordinator what the CURRENT route binds to
// (FE-001).
//
// The served document used to carry every repository, workspace, thread and
// session identity in the database, and the client read four scalars off it:
// one workspace, one thread, one session, one repository, chosen at page load
// by whichever row sorted first. That made the bound scope a page-lifetime
// constant and made the document grow with the database.
//
// This asks the question one repository at a time instead. The document keeps
// only what the first route needs; everything else is resolved here, for the
// route actually being viewed.
//
// The cache accumulates rather than replacing, so moving back to a repository
// already visited does not re-ask and does not blank the rail while it waits.
// Nothing is evicted: the entries are four identities each, bounded by how many
// repositories a person visits in one page session, which is not a growth path
// worth managing.
func useResolvedRouteScope(
	envelope bootstrapEnvelope,
	route routes.Route,
) routeScopeCache {
	cache := ui.UseRef(routeScopeCache{})
	// A render counter, bumped when an answer lands, so the component re-renders
	// with the newly resolved scope rather than holding the pre-resolution
	// render forever. The map itself lives in a Ref because it must survive
	// renders without being a dependency of the effect that fills it.
	resolvedVersion := ui.UseState(uint64(0))

	target, targetErr := routeScopeRepository(envelope, route)
	// The thread is part of the question, so a deep link's admission arrives in
	// the same round trip as its workspace. Asking separately would make route
	// restoration wait twice.
	routedThread := route.ThreadID
	dependency := "unresolved"
	if targetErr == nil {
		dependency = target.String() + "|" + routedThread.String()
	}
	// Already known is not asked again. Without this the resource re-issues the
	// call on every navigation back to a repository already resolved.
	if targetErr == nil {
		if known, ok := cache.Get()[target.String()]; ok &&
			(routedThread.IsZero() || known.RoutedThread == routedThread) {
			dependency = "resolved|" + target.String() + "|" + routedThread.String()
		}
	}

	resource := fetch.UseResource(func(parent context.Context) (routeScope, error) {
		if targetErr != nil {
			return routeScope{}, targetErr
		}
		if known, ok := cache.Get()[target.String()]; ok &&
			(routedThread.IsZero() || known.RoutedThread == routedThread) {
			return known, nil
		}
		ctx, cancel := context.WithTimeout(parent, routeScopeTimeout)
		defer cancel()
		connection, err := grpctunnel.DialContext(
			ctx, sessionclient.BridgePath,
			grpc.WithTransportCredentials(insecure.NewCredentials()),
		)
		if err != nil {
			return routeScope{}, err
		}
		defer func() { _ = connection.Close() }()
		request := &codefluxv1.ResolveRouteScopeRequest{RepositoryId: target.String()}
		if !routedThread.IsZero() {
			request.ThreadId = routedThread.String()
		}
		response, err := codefluxv1.NewFrontendRouteServiceClient(connection).ResolveRouteScope(
			ctx, request,
		)
		if err != nil {
			return routeScope{}, err
		}
		return routeScopeFromResponse(response, routedThread)
	}, dependency)

	current := resource.Get()
	if current.Ready && current.Error == nil && !current.Value.RepositoryID.IsZero() {
		key := current.Value.RepositoryID.String()
		if existing, known := cache.Get()[key]; !known || existing != current.Value {
			cache.Get()[key] = current.Value
			// Scheduled rather than set inline: a state write during render is
			// what makes a render loop, and this one would be self-sustaining
			// because the write happens every time the resource reports ready.
			ui.PostAsync(func() { resolvedVersion.Set(resolvedVersion.Get() + 1) })
		}
	}
	_ = resolvedVersion.Get()
	return cache.Get()
}

// routeScopeFromResponse parses the resolver's answer.
//
// Every identity is parsed and refused rather than carried as a string, for the
// same reason the bootstrap allowlist is: an identity this client cannot parse
// is one it must not act on, and discovering that at the point of use turns a
// bad answer into a confusing failure somewhere else.
func routeScopeFromResponse(
	response *codefluxv1.ResolveRouteScopeResponse,
	routedThread domain.ThreadID,
) (routeScope, error) {
	if response == nil {
		return routeScope{}, errRouteScopeUnresolved
	}
	repositoryID, err := domain.ParseRepositoryID(response.GetRepositoryId().GetValue())
	if err != nil {
		return routeScope{}, errThreadRailAuthorizedRepositoryUnavailable
	}
	workspaceID, err := domain.ParseWorkspaceID(response.GetWorkspaceId().GetValue())
	if err != nil {
		return routeScope{}, errThreadRailAuthorizedWorkspaceUnavailable
	}
	scope := routeScope{RepositoryID: repositoryID, WorkspaceID: workspaceID}
	if identity := response.GetProjectId(); identity != nil {
		if projectID, parseErr := domain.ParseProjectID(identity.GetValue()); parseErr == nil {
			scope.ProjectID = projectID
		}
	}
	// A repository with no thread yet is a normal state for a freshly
	// bootstrapped one, so an absent default thread is carried as absent
	// rather than refused.
	if identity := response.GetDefaultThreadId(); identity != nil {
		threadID, parseErr := domain.ParseThreadID(identity.GetValue())
		if parseErr != nil {
			return routeScope{}, errRouteScopeUnresolved
		}
		sessionID, parseErr := domain.ParseSessionID(response.GetDefaultSessionId().GetValue())
		if parseErr != nil {
			return routeScope{}, errRouteScopeUnresolved
		}
		scope.DefaultThread, scope.DefaultSession = threadID, sessionID
	}
	if !routedThread.IsZero() {
		scope.RoutedThread = routedThread
		scope.Admission = threadAdmissionFromProto(response.GetThread())
		if scope.Admission == threadAccessible {
			if identity := response.GetThreadSessionId(); identity != nil {
				sessionID, parseErr := domain.ParseSessionID(identity.GetValue())
				if parseErr != nil {
					return routeScope{}, errRouteScopeUnresolved
				}
				scope.RoutedSession = sessionID
			}
		}
	}
	return scope, nil
}

// threadAdmissionFromProto reads the admission.
//
// An unrecognised value -- a newer server naming a state this build does not
// know -- reports unavailable rather than accessible. Guessing in the
// permissive direction is the one mistake that matters here.
func threadAdmissionFromProto(value codefluxv1.ThreadAdmission) threadAdmission {
	switch value {
	case codefluxv1.ThreadAdmission_THREAD_ADMISSION_ACCESSIBLE:
		return threadAccessible
	case codefluxv1.ThreadAdmission_THREAD_ADMISSION_ARCHIVED:
		return threadArchived
	case codefluxv1.ThreadAdmission_THREAD_ADMISSION_UNSPECIFIED:
		return threadUnasked
	default:
		return threadUnavailable
	}
}
