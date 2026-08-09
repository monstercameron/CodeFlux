package transport

import (
	"context"
	"errors"
	"strings"

	codefluxv1 "codeflux.dev/codeflux/api/gen/codeflux/v1"
	"codeflux.dev/codeflux/internal/domain"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// RouteScope is what FrontendRouteApplication answers for one repository:
// the workspace it binds to, and the thread and session a browser should
// attach to by default.
type RouteScope struct {
	ProjectID      domain.ProjectID
	RepositoryID   domain.RepositoryID
	WorkspaceID    domain.WorkspaceID
	DefaultThread  domain.ThreadID
	DefaultSession domain.SessionID
	// HasDefaultThread distinguishes "no thread yet" from an unset field;
	// both are zero-valued IDs and only this flag tells them apart.
	HasDefaultThread bool
	// Thread and ThreadSession answer for the thread the request named. They
	// are the per-route replacement for the accessible-thread allowlist the
	// served document used to embed, which grew with the database (FE-001).
	Thread        ThreadAdmission
	ThreadSession domain.SessionID
}

// ThreadAdmission is what a route may do with a thread.
//
// It is this adapter's own word for the same answer the store gives, because
// transport may not import storage. The values are deliberately the same
// strings so the composition root's conversion is a cast rather than a table
// that can drift.
type ThreadAdmission string

const (
	ThreadUnasked     ThreadAdmission = ""
	ThreadAccessible  ThreadAdmission = "accessible"
	ThreadArchived    ThreadAdmission = "archived"
	ThreadUnavailable ThreadAdmission = "unavailable"
)

// ErrRouteScopeNotFound reports that the named repository has no resolvable
// scope: it does not exist, is deleted, or has no active workspace.
var ErrRouteScopeNotFound = errors.New("route scope not found")

// FrontendRouteApplication is the narrow surface the route resolver needs.
//
// It is an interface, following the WorkspaceApplication precedent beside
// it, so the service is testable without a database and cannot reach past
// the one question it exists to answer.
type FrontendRouteApplication interface {
	// ResolveRouteScope answers the scope for repositoryID. A zero
	// domain.RepositoryID (IsZero() true) resolves the coordinator's bound
	// repository -- the one it was started against -- rather than refusing,
	// so the front door can call this same RPC for its own scope.
	//
	// A non-zero threadID additionally asks what may be done with that thread
	// of that repository; a zero one asks nothing and reports ThreadUnasked.
	ResolveRouteScope(
		ctx context.Context,
		repositoryID domain.RepositoryID,
		threadID domain.ThreadID,
	) (RouteScope, error)
}

// FrontendRouteService serves FE-001's route-scoped resolver.
//
// It exists so a browser can ask "for the repository I am on, which
// workspace, thread and session do I attach to" one repository at a time,
// instead of the served document embedding every repository and thread
// identity in the database up front (FE-001, FE-009).
type FrontendRouteService struct {
	codefluxv1.UnimplementedFrontendRouteServiceServer
	application FrontendRouteApplication
}

// NewFrontendRouteService builds the service.
func NewFrontendRouteService(application FrontendRouteApplication) (*FrontendRouteService, error) {
	if application == nil {
		return nil, errors.New("frontend route application is required")
	}
	return &FrontendRouteService{application: application}, nil
}

// ResolveRouteScope answers the route-scoped resolver question.
func (service *FrontendRouteService) ResolveRouteScope(
	ctx context.Context,
	request *codefluxv1.ResolveRouteScopeRequest,
) (*codefluxv1.ResolveRouteScopeResponse, error) {
	var repositoryID domain.RepositoryID
	if raw := strings.TrimSpace(request.GetRepositoryId()); raw != "" {
		id, err := domain.ParseRepositoryID(raw)
		if err != nil {
			return nil, status.Error(codes.InvalidArgument, "repository_id is malformed")
		}
		repositoryID = id
	}
	var threadID domain.ThreadID
	if raw := strings.TrimSpace(request.GetThreadId()); raw != "" {
		id, err := domain.ParseThreadID(raw)
		if err != nil {
			return nil, status.Error(codes.InvalidArgument, "thread_id is malformed")
		}
		threadID = id
	}
	scope, err := service.application.ResolveRouteScope(ctx, repositoryID, threadID)
	if err != nil {
		if errors.Is(err, ErrRouteScopeNotFound) {
			return nil, status.Error(codes.NotFound, "no such repository")
		}
		return nil, status.Error(codes.Internal, "the route scope could not be resolved")
	}
	projectProto, err := ProjectIDToProto(scope.ProjectID)
	if err != nil {
		return nil, status.Error(codes.Internal, "the resolved project identity is invalid")
	}
	repositoryProto, err := RepositoryIDToProto(scope.RepositoryID)
	if err != nil {
		return nil, status.Error(codes.Internal, "the resolved repository identity is invalid")
	}
	workspaceProto, err := WorkspaceIDToProto(scope.WorkspaceID)
	if err != nil {
		return nil, status.Error(codes.Internal, "the resolved workspace identity is invalid")
	}
	response := &codefluxv1.ResolveRouteScopeResponse{
		ProjectId:    projectProto,
		RepositoryId: repositoryProto,
		WorkspaceId:  workspaceProto,
	}
	if scope.HasDefaultThread {
		threadProto, err := ThreadIDToProto(scope.DefaultThread)
		if err != nil {
			return nil, status.Error(codes.Internal, "the resolved thread identity is invalid")
		}
		sessionProto, err := SessionIDToProto(scope.DefaultSession)
		if err != nil {
			return nil, status.Error(codes.Internal, "the resolved session identity is invalid")
		}
		response.DefaultThreadId = threadProto
		response.DefaultSessionId = sessionProto
	}
	response.Thread = threadAdmissionToProto(scope.Thread)
	if scope.Thread == ThreadAccessible && !scope.ThreadSession.IsZero() {
		sessionProto, err := SessionIDToProto(scope.ThreadSession)
		if err != nil {
			return nil, status.Error(codes.Internal, "the resolved thread session is invalid")
		}
		response.ThreadSessionId = sessionProto
	}
	return response, nil
}

// threadAdmissionToProto renders the admission.
//
// An unrecognised value reports UNAVAILABLE rather than UNSPECIFIED: a value
// this boundary cannot name must not be reported as "nothing was asked", which
// a client would read as permission to proceed.
func threadAdmissionToProto(admission ThreadAdmission) codefluxv1.ThreadAdmission {
	switch admission {
	case ThreadUnasked:
		return codefluxv1.ThreadAdmission_THREAD_ADMISSION_UNSPECIFIED
	case ThreadAccessible:
		return codefluxv1.ThreadAdmission_THREAD_ADMISSION_ACCESSIBLE
	case ThreadArchived:
		return codefluxv1.ThreadAdmission_THREAD_ADMISSION_ARCHIVED
	default:
		return codefluxv1.ThreadAdmission_THREAD_ADMISSION_UNAVAILABLE
	}
}
