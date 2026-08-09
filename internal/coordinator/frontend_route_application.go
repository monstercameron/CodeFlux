package coordinator

import (
	"context"
	"errors"

	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/storage"
	"codeflux.dev/codeflux/internal/transport"
)

// frontendRouteApplication adapts the durable store to
// transport.FrontendRouteApplication (FE-001).
//
// boundRepositoryID is the repository this coordinator process was started
// against. It answers a request that names no repository, so the front door
// can resolve its own scope through the same RPC a browser uses to resolve
// any other repository, rather than through a document assembled once at
// process start.
type frontendRouteApplication struct {
	repositories      *storage.Repositories
	boundRepositoryID domain.RepositoryID
}

// newFrontendRouteApplication builds the adapter.
func newFrontendRouteApplication(
	repositories *storage.Repositories,
	boundRepositoryID domain.RepositoryID,
) (frontendRouteApplication, error) {
	if repositories == nil {
		return frontendRouteApplication{}, errors.New("repositories are required")
	}
	return frontendRouteApplication{
		repositories: repositories, boundRepositoryID: boundRepositoryID,
	}, nil
}

// ResolveRouteScope implements transport.FrontendRouteApplication.
func (application frontendRouteApplication) ResolveRouteScope(
	ctx context.Context,
	repositoryID domain.RepositoryID,
	threadID domain.ThreadID,
) (transport.RouteScope, error) {
	target := repositoryID
	if target.IsZero() {
		target = application.boundRepositoryID
	}
	if target.IsZero() {
		return transport.RouteScope{}, transport.ErrRouteScopeNotFound
	}
	scope, err := application.repositories.ResolveRepositoryRouteScopeForThread(
		ctx, target, threadID)
	if err != nil {
		if errors.Is(err, storage.ErrRepositoryRouteScopeNotFound) {
			return transport.RouteScope{}, transport.ErrRouteScopeNotFound
		}
		return transport.RouteScope{}, err
	}
	return transport.RouteScope{
		ProjectID:        scope.ProjectID,
		RepositoryID:     scope.RepositoryID,
		WorkspaceID:      scope.WorkspaceID,
		DefaultThread:    scope.DefaultThread,
		DefaultSession:   scope.DefaultSession,
		HasDefaultThread: scope.HasDefaultThread,
		Thread:           transport.ThreadAdmission(scope.Thread),
		ThreadSession:    scope.ThreadSession,
	}, nil
}
