package storage

import (
	"context"
	"database/sql"
	"errors"

	"codeflux.dev/codeflux/internal/domain"
)

// RepositoryRouteScope is the answer to "for this repository, which
// workspace, default thread and session" -- the shape the browser needs for
// the route it is currently on, rather than every identity in the database.
//
// It exists so a served document can stay a constant size regardless of how
// many projects or threads the database holds: the client asks this
// question for one repository at a time instead of receiving every
// repository and thread's identity up front.
type RepositoryRouteScope struct {
	ProjectID      domain.ProjectID
	RepositoryID   domain.RepositoryID
	WorkspaceID    domain.WorkspaceID
	DefaultThread  domain.ThreadID
	DefaultSession domain.SessionID
	// HasDefaultThread distinguishes "this repository has no thread yet" from
	// a zero-value ThreadID, which is also what an unset field looks like.
	HasDefaultThread bool
	// Thread and ThreadSession answer for the thread the caller named, and are
	// the per-route replacement for the accessible-thread allowlist the served
	// document used to embed (FE-001). ThreadSession is set only when Thread is
	// accessible.
	Thread        ThreadRouteAdmission
	ThreadSession domain.SessionID
}

// ErrRepositoryRouteScopeNotFound reports that the named repository has no
// active workspace, which is not the same claim as "the repository does not
// exist" -- a deleted or never-bootstrapped repository answers this way too,
// and a caller resolving a route must refuse rather than guess.
var ErrRepositoryRouteScopeNotFound = errors.New("repository has no active workspace")

// ThreadRouteAdmission is what a route may do with one thread.
type ThreadRouteAdmission string

const (
	// ThreadRouteUnasked means no thread was named.
	ThreadRouteUnasked ThreadRouteAdmission = ""
	// ThreadRouteAccessible means the thread exists, is not deleted, is not
	// archived, and belongs to the named repository.
	ThreadRouteAccessible ThreadRouteAdmission = "accessible"
	// ThreadRouteArchived means the thread exists and belongs to the named
	// repository, and has been archived. It is deliberately distinct from
	// unavailable: an archived conversation can be seen and unarchived, where
	// an unavailable one is gone, and telling a person the first is the second
	// contradicts what their own archive shows them.
	ThreadRouteArchived ThreadRouteAdmission = "archived"
	// ThreadRouteUnavailable means the thread is deleted, does not exist, or
	// belongs to some other repository. The three are one answer on purpose:
	// distinguishing them would let a caller discover that another
	// repository's thread exists by guessing identities.
	ThreadRouteUnavailable ThreadRouteAdmission = "unavailable"
)

// ResolveRepositoryRouteScope answers the route-scoped resolver question for
// one repository: which workspace it binds to, and which thread and session
// a browser opening that repository should attach to by default.
//
// Codeflux atom documentation (schema v1):
//
//	Purpose:
//	  Resolve the workspace, default thread and default session for one
//	  named repository, so a browser can ask "for the route I am on, what do
//	  I attach to" without receiving every repository and thread identity in
//	  the database.
//	Use when:
//	  A frontend route names a repository (from the coordinator's bound
//	  repository or from browser navigation) and the client needs the
//	  workspace, thread and session identities to mount the interface.
//	Do not use when:
//	  The caller already holds a `storage.LocalBootstrap` from the same
//	  request -- read its fields directly rather than issuing a second query.
//	Semantics:
//	  Reads the repository's active workspace, ordered by creation so a
//	  repeated call against unchanged data returns the same workspace. Reads
//	  the repository's earliest non-archived, non-deleted thread with a
//	  session, ordered by `(created_at_unix_micros, id)`.
//	Inputs:
//	  - repositoryID: the repository to resolve. Must name an undeleted row.
//	Outputs:
//	  - RepositoryRouteScope: project, repository, workspace identities, and
//	    the default thread/session when one exists.
//	Preconditions:
//	  - The database is readable. This resolves by query alone: it opens
//	    no transaction of its own, writes nothing, and requires no prior
//	    bootstrap to have run.
//	Postconditions:
//	  - On success, WorkspaceID names an active workspace belonging to
//	    repositoryID. HasDefaultThread is false when the repository has no
//	    thread yet, which is a normal state, not an error.
//	Effects:
//	  None: pure atom (read-only query).
//	Failure semantics:
//	  - ErrRepositoryRouteScopeNotFound when the repository is deleted, does
//	    not exist, or has no active workspace. Safe to retry.
//	Determinism:
//	  - The workspace choice is deterministic under the tie-break declared
//	    above. The thread choice orders by `(created_at_unix_micros, id)`;
//	    because identity values are UUIDv7 with no intra-millisecond
//	    monotonic counter, two threads created in the same millisecond do
//	    not have a deterministic order between them. This is the same
//	    caveat `newUUIDv7` already carries in `local_bootstrap_repository.go`
//	    and is not resolved here.
//	Idempotency and retry:
//	  - Read-only; safe to call repeatedly.
//	Reconciliation and compensation:
//	  None: a failed read has no side effect to undo.
//	Security and privacy:
//	  - Returns identifiers only, matching FrontendRouteAccess; no path or
//	    message content is read or returned.
//	Dependencies and bindings:
//	  - repositories, workspaces, threads, sessions tables.
//	Complexity and limits:
//	  - Two single-row-bounded queries; no unbounded scan.
//	Examples:
//	  - A repository with two threads created in different milliseconds
//	    resolves the earlier one every time.
//	  - A freshly bootstrapped repository with no thread yet resolves with
//	    HasDefaultThread false, which the caller must handle rather than
//	    treat as an error.
//	Verification:
//	  - internal/storage/frontend_route_resolver_test.go.
//	Retrieval concepts:
//	  route-scoped resolver, per-repository default thread, frontend
//	  document size bound.
//
//codeflux:atom
func (repositories *Repositories) ResolveRepositoryRouteScope(
	ctx context.Context,
	repositoryID domain.RepositoryID,
) (RepositoryRouteScope, error) {
	return repositories.ResolveRepositoryRouteScopeForThread(
		ctx, repositoryID, domain.ThreadID{})
}

// ResolveRepositoryRouteScopeForThread is ResolveRepositoryRouteScope together
// with an answer about one thread of that repository (FE-001).
//
// The two answers travel in one call because a browser restoring a deep link
// needs both before it can render, and splitting them would make route
// restoration wait on two round trips. A zero thread asks nothing and reports
// ThreadRouteUnasked.
func (repositories *Repositories) ResolveRepositoryRouteScopeForThread(
	ctx context.Context,
	repositoryID domain.RepositoryID,
	threadID domain.ThreadID,
) (RepositoryRouteScope, error) {
	if repositories == nil || repositories.database == nil {
		return RepositoryRouteScope{}, errors.New("repositories are unavailable")
	}
	if repositoryID.IsZero() {
		return RepositoryRouteScope{}, errors.New("a repository identity is required")
	}

	var scope RepositoryRouteScope
	var projectValue, workspaceValue string
	row := repositories.database.sql.QueryRowContext(ctx,
		`SELECT repositories.project_id, workspaces.id
		 FROM repositories
		 JOIN workspaces ON workspaces.repository_id = repositories.id
		 WHERE repositories.id = ?
		   AND repositories.deleted_at_unix_micros IS NULL
		   AND workspaces.state = 'active'
		 ORDER BY workspaces.created_at_unix_micros
		 LIMIT 1`, repositoryID)
	if err := row.Scan(&projectValue, &workspaceValue); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return RepositoryRouteScope{}, ErrRepositoryRouteScopeNotFound
		}
		return RepositoryRouteScope{}, classify("resolve repository route scope", err)
	}
	projectID, err := domain.ParseProjectID(projectValue)
	if err != nil {
		return RepositoryRouteScope{}, classify("parse route scope project identity", err)
	}
	workspaceID, err := domain.ParseWorkspaceID(workspaceValue)
	if err != nil {
		return RepositoryRouteScope{}, classify("parse route scope workspace identity", err)
	}
	scope.ProjectID = projectID
	scope.RepositoryID = repositoryID
	scope.WorkspaceID = workspaceID

	var threadValue, sessionValue string
	thread := repositories.database.sql.QueryRowContext(ctx,
		`SELECT threads.id, sessions.id FROM threads
		 JOIN sessions ON sessions.thread_id = threads.id
		 WHERE threads.repository_id = ?
		   AND threads.deleted_at_unix_micros IS NULL
		   AND threads.archived_at_unix_micros IS NULL
		 ORDER BY threads.created_at_unix_micros, threads.id
		 LIMIT 1`, repositoryID)
	switch err := thread.Scan(&threadValue, &sessionValue); {
	case err == nil:
		threadID, parseErr := domain.ParseThreadID(threadValue)
		if parseErr != nil {
			return RepositoryRouteScope{}, classify("parse route scope thread identity", parseErr)
		}
		sessionID, parseErr := domain.ParseSessionID(sessionValue)
		if parseErr != nil {
			return RepositoryRouteScope{}, classify("parse route scope session identity", parseErr)
		}
		scope.DefaultThread = threadID
		scope.DefaultSession = sessionID
		scope.HasDefaultThread = true
	case errors.Is(err, sql.ErrNoRows):
		// No thread yet is a normal state for a freshly bootstrapped
		// repository; report it rather than treating it as a failure.
	default:
		return RepositoryRouteScope{}, classify("resolve route scope default thread", err)
	}

	if threadID.IsZero() {
		return scope, nil
	}
	// One query answers all three outcomes, so a deleted thread, an archived
	// one and one belonging to another repository cannot be told apart by
	// timing or by which query ran.
	var archived, deleted bool
	var threadSession sql.NullString
	admission := repositories.database.sql.QueryRowContext(ctx,
		`SELECT threads.archived_at_unix_micros IS NOT NULL,
		        threads.deleted_at_unix_micros IS NOT NULL,
		        sessions.id
		 FROM threads
		 LEFT JOIN sessions ON sessions.thread_id = threads.id
		 WHERE threads.id = ? AND threads.repository_id = ?
		 ORDER BY sessions.id
		 LIMIT 1`, threadID, repositoryID)
	switch err := admission.Scan(&archived, &deleted, &threadSession); {
	case errors.Is(err, sql.ErrNoRows):
		scope.Thread = ThreadRouteUnavailable
	case err != nil:
		return RepositoryRouteScope{}, classify("resolve route scope thread", err)
	case deleted:
		scope.Thread = ThreadRouteUnavailable
	case archived:
		scope.Thread = ThreadRouteArchived
	default:
		scope.Thread = ThreadRouteAccessible
		if threadSession.Valid {
			sessionID, parseErr := domain.ParseSessionID(threadSession.String)
			if parseErr != nil {
				return RepositoryRouteScope{}, classify(
					"parse route scope thread session", parseErr)
			}
			scope.ThreadSession = sessionID
		}
	}
	return scope, nil
}
