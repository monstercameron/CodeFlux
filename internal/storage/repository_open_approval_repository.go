package storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"codeflux.dev/codeflux/internal/domain"
)

// RepositoryOpenApprovalScope is how long one grant admits a path.
//
// There is no wildcard scope and no prefix scope. The value of the row is that
// a person reading it can see which directory was admitted; a grant that
// admitted a parent's children would be one whose reach nobody read.
type RepositoryOpenApprovalScope string

const (
	// RepositoryOpenApprovalSingleUse is spent by the first open.
	RepositoryOpenApprovalSingleUse RepositoryOpenApprovalScope = "single-use"
	// RepositoryOpenApprovalPersistent admits the path until revoked.
	RepositoryOpenApprovalPersistent RepositoryOpenApprovalScope = "persistent"
)

func (value RepositoryOpenApprovalScope) valid() bool {
	switch value {
	case RepositoryOpenApprovalSingleUse, RepositoryOpenApprovalPersistent:
		return true
	default:
		return false
	}
}

// RepositoryOpenApproval is one durable permission to open a directory.
type RepositoryOpenApproval struct {
	ID            string
	ProjectID     domain.ProjectID
	CanonicalPath string
	Scope         RepositoryOpenApprovalScope
	GrantedBy     string
	GrantedAt     time.Time
	RevokedAt     *time.Time
}

// Active reports whether this grant may still admit an open.
//
// Revocation alone is decided here. Whether a single-use grant has been spent
// depends on the consumption table and is decided inside the consuming
// transaction, so that the check and the write cannot drift apart.
func (approval RepositoryOpenApproval) Active() bool {
	return approval.RevokedAt == nil
}

// GrantRepositoryOpenApproval records a person admitting one directory.
type GrantRepositoryOpenApproval struct {
	ID            string
	ProjectID     domain.ProjectID
	CanonicalPath string
	Scope         RepositoryOpenApprovalScope
	GrantedBy     string
}

// ErrRepositoryOpenNotApproved means no live grant admits the path.
//
// A distinct value rather than a generic not-found, because the caller must be
// able to tell "nobody approved this" from "the store failed". The first is an
// answer a person can act on by approving it; the second is not.
var ErrRepositoryOpenNotApproved = errors.New("repository open is not approved")

// ErrRepositoryOpenApprovalSpent means a single-use grant was already consumed.
//
// Distinct from ErrRepositoryOpenNotApproved on purpose: a spent grant tells
// the caller a person did approve this path once, which is a different thing to
// explain and a different thing to fix.
var ErrRepositoryOpenApprovalSpent = errors.New("repository open approval already consumed")

// GrantRepositoryOpenApproval stores a grant, or returns the live one already
// recorded for the same project, path, and scope.
//
// Idempotent on that triple because a second grant for the same three facts is
// the same decision restated. A revoked grant does not block a new one: that is
// a person changing their mind back, and it produces a new row so both
// decisions stay in the record.
func (repositories *Repositories) GrantRepositoryOpenApproval(
	ctx context.Context,
	input GrantRepositoryOpenApproval,
) (RepositoryOpenApproval, error) {
	if err := validateGrantRepositoryOpenApproval(input); err != nil {
		return RepositoryOpenApproval{}, err
	}
	var value RepositoryOpenApproval
	err := repositories.database.RunInTransaction(ctx, func(transaction *Transaction) error {
		existing, found, err := findRepositoryOpenApproval(
			ctx, transaction.sql, input.ProjectID, input.CanonicalPath, input.Scope)
		if err != nil {
			return err
		}
		if found && existing.Active() {
			value = existing
			return nil
		}
		if found {
			// The unique key is (project, path, scope) and a revoked row still
			// occupies it. Re-granting therefore replaces the revoked row with
			// a fresh grant rather than resurrecting it: resurrection would
			// erase the fact that it was ever withdrawn.
			if _, err := transaction.sql.ExecContext(ctx,
				`DELETE FROM repository_open_approvals
                  WHERE id = ?
                    AND revoked_at_unix_micros IS NOT NULL
                    AND NOT EXISTS (
                        SELECT 1 FROM repository_open_approval_consumptions
                         WHERE approval_id = ?
                    )`, existing.ID, existing.ID); err != nil {
				return typedError(ErrConflict, "replace revoked repository open approval", err)
			}
		}
		grantedAt, grantedMicros := repositories.timestamp()
		if _, err := transaction.sql.ExecContext(ctx,
			`INSERT INTO repository_open_approvals (
                id, project_id, canonical_path, scope, granted_by,
                granted_at_unix_micros
             ) VALUES (?, ?, ?, ?, ?, ?)`,
			input.ID, input.ProjectID.String(), input.CanonicalPath,
			string(input.Scope), input.GrantedBy, grantedMicros,
		); err != nil {
			return typedError(ErrConflict, "grant repository open approval", err)
		}
		value = RepositoryOpenApproval{
			ID: input.ID, ProjectID: input.ProjectID,
			CanonicalPath: input.CanonicalPath, Scope: input.Scope,
			GrantedBy: input.GrantedBy, GrantedAt: grantedAt,
		}
		return nil
	})
	if err != nil {
		return RepositoryOpenApproval{}, err
	}
	return value, nil
}

// RevokeRepositoryOpenApproval withdraws a grant.
//
// The row is stamped rather than deleted, and the stamp only ever goes from
// absent to a time. A withdrawn permission is part of the history of what was
// permitted, and deleting it would leave a consumption row pointing at nothing.
func (repositories *Repositories) RevokeRepositoryOpenApproval(
	ctx context.Context, approvalID string,
) error {
	return repositories.database.RunInTransaction(ctx, func(transaction *Transaction) error {
		revokedAt, revokedMicros := repositories.timestamp()
		_ = revokedAt
		result, err := transaction.sql.ExecContext(ctx,
			`UPDATE repository_open_approvals
                SET revoked_at_unix_micros = ?
              WHERE id = ? AND revoked_at_unix_micros IS NULL`,
			revokedMicros, approvalID)
		if err != nil {
			return typedError(ErrConflict, "revoke repository open approval", err)
		}
		affected, err := result.RowsAffected()
		if err != nil {
			return typedError(ErrUnreadable, "revoke repository open approval", err)
		}
		if affected == 0 {
			// Already revoked, or never existed. Both are "not live now", which
			// is what the caller asked for, so this is not an error.
			return nil
		}
		return nil
	})
}

// ConsumeRepositoryOpenApprovalForPath admits one open and records that it did.
//
// The whole decision happens in one transaction: find a live grant for the
// exact path, refuse a single-use grant that is already spent, and write the
// consumption bound to the repository the open produced. Splitting those would
// let a check pass and its write happen against a grant that changed in
// between.
func (repositories *Repositories) ConsumeRepositoryOpenApprovalForPath(
	ctx context.Context,
	projectID domain.ProjectID,
	canonicalPath string,
	repositoryID domain.RepositoryID,
	consumptionID string,
) (RepositoryOpenApproval, error) {
	if projectID.IsZero() || strings.TrimSpace(canonicalPath) == "" || repositoryID.IsZero() {
		return RepositoryOpenApproval{}, typedError(
			ErrConstraint, "consume repository open approval",
			errors.New("project, path, and repository must all be named"))
	}
	var value RepositoryOpenApproval
	err := repositories.database.RunInTransaction(ctx, func(transaction *Transaction) error {
		// Persistent is preferred over single-use when both admit the same
		// path, so an open does not spend a one-shot grant while a standing one
		// would have served. Spending the scarcer permission when the abundant
		// one applies is a surprise nobody asked for.
		for _, scope := range []RepositoryOpenApprovalScope{
			RepositoryOpenApprovalPersistent, RepositoryOpenApprovalSingleUse,
		} {
			approval, found, err := findRepositoryOpenApproval(
				ctx, transaction.sql, projectID, canonicalPath, scope)
			if err != nil {
				return err
			}
			if !found || !approval.Active() {
				continue
			}
			if scope == RepositoryOpenApprovalSingleUse {
				spent, err := repositoryOpenApprovalIsSpent(ctx, transaction.sql, approval.ID, repositoryID)
				if err != nil {
					return err
				}
				if spent {
					return typedError(ErrConflict, "consume repository open approval",
						ErrRepositoryOpenApprovalSpent)
				}
			}
			_, consumedMicros := repositories.timestamp()
			if _, err := transaction.sql.ExecContext(ctx,
				`INSERT OR IGNORE INTO repository_open_approval_consumptions (
                    id, approval_id, repository_id, consumed_at_unix_micros
                 ) VALUES (?, ?, ?, ?)`,
				consumptionID, approval.ID, repositoryID.String(), consumedMicros,
			); err != nil {
				return typedError(ErrConflict, "record repository open consumption", err)
			}
			value = approval
			return nil
		}
		return typedError(ErrNotFound, "consume repository open approval",
			fmt.Errorf("%w: no live grant admits this path in this project",
				ErrRepositoryOpenNotApproved))
	})
	if err != nil {
		return RepositoryOpenApproval{}, err
	}
	return value, nil
}

// ListRepositoryOpenApprovals returns a project's grants, newest first.
func (repositories *Repositories) ListRepositoryOpenApprovals(
	ctx context.Context, projectID domain.ProjectID, limit int,
) ([]RepositoryOpenApproval, error) {
	if limit <= 0 || limit > 200 {
		limit = 200
	}
	rows, err := repositories.database.sql.QueryContext(ctx,
		`SELECT id, canonical_path, scope, granted_by,
                granted_at_unix_micros, revoked_at_unix_micros
           FROM repository_open_approvals
          WHERE project_id = ?
          ORDER BY granted_at_unix_micros DESC, id
          LIMIT ?`, projectID.String(), limit)
	if err != nil {
		return nil, typedError(ErrUnreadable, "list repository open approvals", err)
	}
	defer rows.Close()
	var values []RepositoryOpenApproval
	for rows.Next() {
		value := RepositoryOpenApproval{ProjectID: projectID}
		var scope string
		var grantedMicros int64
		var revokedMicros sql.NullInt64
		if err := rows.Scan(&value.ID, &value.CanonicalPath, &scope,
			&value.GrantedBy, &grantedMicros, &revokedMicros); err != nil {
			return nil, typedError(ErrUnreadable, "read repository open approval", err)
		}
		value.Scope = RepositoryOpenApprovalScope(scope)
		value.GrantedAt = time.UnixMicro(grantedMicros).UTC()
		if revokedMicros.Valid {
			revoked := time.UnixMicro(revokedMicros.Int64).UTC()
			value.RevokedAt = &revoked
		}
		values = append(values, value)
	}
	if err := rows.Err(); err != nil {
		return nil, typedError(ErrUnreadable, "read repository open approvals", err)
	}
	return values, nil
}

func repositoryOpenApprovalIsSpent(
	ctx context.Context,
	queryer interface {
		QueryRowContext(context.Context, string, ...any) *sql.Row
	},
	approvalID string,
	repositoryID domain.RepositoryID,
) (bool, error) {
	var count int
	// A consumption by the SAME repository is not "spent": re-opening a
	// repository this grant already admitted is the same act, and refusing it
	// would make an idempotent retry look like an attack.
	if err := queryer.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM repository_open_approval_consumptions
          WHERE approval_id = ? AND repository_id <> ?`,
		approvalID, repositoryID.String()).Scan(&count); err != nil {
		return false, typedError(ErrUnreadable, "read repository open consumption", err)
	}
	return count > 0, nil
}

func findRepositoryOpenApproval(
	ctx context.Context,
	queryer interface {
		QueryRowContext(context.Context, string, ...any) *sql.Row
	},
	projectID domain.ProjectID,
	canonicalPath string,
	scope RepositoryOpenApprovalScope,
) (RepositoryOpenApproval, bool, error) {
	value := RepositoryOpenApproval{
		ProjectID: projectID, CanonicalPath: canonicalPath, Scope: scope,
	}
	var grantedMicros int64
	var revokedMicros sql.NullInt64
	err := queryer.QueryRowContext(ctx,
		`SELECT id, granted_by, granted_at_unix_micros, revoked_at_unix_micros
           FROM repository_open_approvals
          WHERE project_id = ? AND canonical_path = ? AND scope = ?`,
		projectID.String(), canonicalPath, string(scope),
	).Scan(&value.ID, &value.GrantedBy, &grantedMicros, &revokedMicros)
	if errors.Is(err, sql.ErrNoRows) {
		return RepositoryOpenApproval{}, false, nil
	}
	if err != nil {
		return RepositoryOpenApproval{}, false, typedError(
			ErrUnreadable, "find repository open approval", err)
	}
	value.GrantedAt = time.UnixMicro(grantedMicros).UTC()
	if revokedMicros.Valid {
		revoked := time.UnixMicro(revokedMicros.Int64).UTC()
		value.RevokedAt = &revoked
	}
	return value, true, nil
}

func validateGrantRepositoryOpenApproval(input GrantRepositoryOpenApproval) error {
	fail := func(err error) error {
		return typedError(ErrConstraint, "grant repository open approval", err)
	}
	switch {
	case len(input.ID) < 8 || len(input.ID) > 64:
		return fail(errors.New("approval ID must be between 8 and 64 characters"))
	case input.ProjectID.IsZero():
		return fail(errors.New("project ID must not be empty"))
	case strings.TrimSpace(input.CanonicalPath) == "":
		return fail(errors.New("canonical path must not be empty"))
	case len(input.CanonicalPath) > 4096:
		return fail(errors.New("canonical path must be at most 4096 characters"))
	case strings.Contains(input.CanonicalPath, ".."):
		// Refused rather than cleaned. A path carrying a traversal segment was
		// not canonicalized by its caller, and silently canonicalizing it here
		// would record a grant for a directory nobody named.
		return fail(errors.New(
			"canonical path must already be canonical: it contains \"..\", so " +
				"the directory it admits is not the directory it names"))
	case !input.Scope.valid():
		return fail(fmt.Errorf("unknown approval scope %q", input.Scope))
	case strings.TrimSpace(input.GrantedBy) == "" || len(input.GrantedBy) > 128:
		return fail(errors.New("granted-by must be a bounded non-empty label"))
	}
	return nil
}
