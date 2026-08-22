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

// WorkerToolExecutionOutcome is the closed vocabulary migration 000100
// enforces for worker_tool_execution_attributions.outcome.
type WorkerToolExecutionOutcome string

const (
	WorkerToolExecutionAttributed WorkerToolExecutionOutcome = "attributed"
	WorkerToolExecutionDenied     WorkerToolExecutionOutcome = "denied"
)

// WorkerToolExecutionDenialReason is the closed vocabulary migration 000100
// enforces for worker_tool_execution_attributions.denial_reason.
type WorkerToolExecutionDenialReason string

const (
	// DenialUngranted means no durable decision named this exact action at
	// all -- nobody approved it, once or for the task.
	DenialUngranted WorkerToolExecutionDenialReason = "ungranted"
	// DenialSubstituted means the caller named a real granted decision, but
	// the command actually about to run does not hash to what that decision
	// approved -- the substitution M10-G02 exists to refuse.
	DenialSubstituted WorkerToolExecutionDenialReason = "substituted"
	// DenialReplayed means an allow-once decision already has a consumption
	// row.
	DenialReplayed WorkerToolExecutionDenialReason = "replayed"
	// DenialExpired means the decision's task has already reached a
	// terminal state -- M10-024's "expire task-scoped permissions when the
	// task ends".
	DenialExpired WorkerToolExecutionDenialReason = "expired"
)

// ErrWorkerToolExecutionUnattributed means the named lease has no durably
// recorded worker process to attribute the command to.
//
// Distinct from every denial reason below: this is refused before any grant
// is even considered, and no row is written, because a row is not
// representable without a worker_process_id (AUDIT-013's "a command with no
// attributable worker is refused").
var ErrWorkerToolExecutionUnattributed = errors.New(
	"worker tool execution has no attributable worker process")

// ErrWorkerToolExecutionUngranted means no durable decision authorizes this
// exact action.
var ErrWorkerToolExecutionUngranted = errors.New(
	"worker tool execution names no durable grant for this exact action")

// ErrWorkerToolExecutionSubstituted means the named decision does not
// authorize the exact command about to run.
var ErrWorkerToolExecutionSubstituted = errors.New(
	"worker tool execution command does not match its claimed durable grant")

// ErrWorkerToolExecutionReplayed means an allow-once decision was already
// consumed.
var ErrWorkerToolExecutionReplayed = errors.New(
	"worker tool execution grant was already consumed")

// ErrWorkerToolExecutionExpired means the decision's task already reached a
// terminal state.
var ErrWorkerToolExecutionExpired = errors.New(
	"worker tool execution grant's task has already ended")

// WorkerToolExecutionAttribution is one durable row: either a command
// attributed to a worker's PID and lease (and, when a grant applied, the
// exact grant consumed to authorize it), or a denial recorded for the same
// exact action.
type WorkerToolExecutionAttribution struct {
	ID                   string
	TaskID               domain.TaskID
	LeaseID              string
	WorkerProcessID      int
	ToolName             string
	ActionSHA256         string
	PermissionDecisionID *string
	Outcome              WorkerToolExecutionOutcome
	DenialReason         *string
	ExitRecorded         bool
	ExitSucceeded        *bool
	ExitSummary          *string
	CreatedAt            time.Time
	CompletedAt          *time.Time
}

// ConsumeGrantForAttributedExecution is one worker's claim that it is about
// to run an exact command, attributed to its own lease and process, whose
// authority (if any is required) is the exact named durable decision.
type ConsumeGrantForAttributedExecution struct {
	ID       string
	TaskID   domain.TaskID
	LeaseID  string
	ToolName string
	// ActionSHA256 must be executor.ActionSHA256 of the request about to
	// run, computed by the caller from the exact argument array -- never
	// from what a decision or a model claims the command is. Substitution
	// is caught by comparing this value against the named decision's own
	// stored action_sha256 inside this transaction, not by trusting a
	// pre-computed match.
	ActionSHA256 string
	// MatchedPermissionDecisionID is the decision the caller's policy
	// classification believes authorizes this exact action, or empty when
	// the tool needed no grant at all (an automatic, read-only action).
	MatchedPermissionDecisionID string
	RequireGrant                bool
	IdempotencyKey              string
}

// RecordWorkerToolExecutionOutcome attaches the subprocess result to a row
// ConsumeGrantForAttributedExecution already created, exactly once.
type RecordWorkerToolExecutionOutcome struct {
	ID        string
	Succeeded bool
	Summary   string
}

// WorkerToolExecutionOperations groups the worker-attributed command
// execution facts AUDIT-013 and AUDIT-015 exist to make durable.
type WorkerToolExecutionOperations interface {
	ConsumeGrantForAttributedExecution(
		context.Context, ConsumeGrantForAttributedExecution,
	) (WorkerToolExecutionAttribution, error)
	RecordWorkerToolExecutionOutcome(
		context.Context, RecordWorkerToolExecutionOutcome,
	) (WorkerToolExecutionAttribution, error)
	ListWorkerToolExecutionAttributions(
		context.Context, domain.TaskID,
	) ([]WorkerToolExecutionAttribution, error)
}

// ConsumeGrantForAttributedExecution binds one worker's execution of an
// exact command to its own lease and OS process, and -- in the same
// transaction -- consumes the exact durable grant that authorizes it. Grant
// consumption and the attribution record commit together or not at all: a
// grant is never left consumed with no attributed execution to show for it,
// and an attributed execution is never recorded without its grant (when one
// was required) actually being spent.
//
// The lease must already have a durably recorded process id (via
// RecordWorkerProcessStarted) or this refuses before writing anything --
// there is no attribution row to write for a worker that cannot yet be named
// (ErrWorkerToolExecutionUnattributed). A denial, by contrast, is always
// durably recorded even though the command never ran: AUDIT-015 requires an
// ungranted command's refusal to be provable later, not merely returned once
// to whichever caller asked.
func (repositories *Repositories) ConsumeGrantForAttributedExecution(
	ctx context.Context,
	input ConsumeGrantForAttributedExecution,
) (WorkerToolExecutionAttribution, error) {
	if err := validateConsumeGrantForAttributedExecution(input); err != nil {
		return WorkerToolExecutionAttribution{}, err
	}
	var value WorkerToolExecutionAttribution
	// denialErr is set, rather than returned, by every branch below that
	// durably records a denial. RunInTransaction rolls back everything the
	// closure did when the closure itself returns a non-nil error, and a
	// denial is a successful, committed outcome of this call -- the row
	// naming it must survive -- not a failed transaction. denialErr is
	// therefore returned to the caller only after the transaction holding
	// its row has actually committed.
	var denialErr error
	err := repositories.database.RunInTransaction(ctx, func(transaction *Transaction) error {
		var processID sql.NullInt64
		var leaseState string
		if err := transaction.sql.QueryRowContext(
			ctx,
			`SELECT process_id, state FROM worker_leases
			 WHERE id = ? AND task_id = ?`,
			input.LeaseID, input.TaskID,
		).Scan(&processID, &leaseState); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return typedError(ErrConstraint,
					"consume grant for attributed execution",
					fmt.Errorf("%w: no lease named %q belongs to this task",
						ErrWorkerToolExecutionUnattributed, input.LeaseID))
			}
			return classify("read worker lease for attribution", err)
		}
		if !processID.Valid || processID.Int64 < 1 {
			return typedError(ErrConstraint,
				"consume grant for attributed execution",
				fmt.Errorf("%w: lease %q has no durably recorded process id yet",
					ErrWorkerToolExecutionUnattributed, input.LeaseID))
		}
		if leaseState == string(WorkerLeaseExited) || leaseState == string(WorkerLeaseCrashed) ||
			leaseState == string(WorkerLeaseExpired) {
			return typedError(ErrConstraint,
				"consume grant for attributed execution",
				fmt.Errorf("%w: lease %q is already terminal",
					ErrWorkerToolExecutionUnattributed, input.LeaseID))
		}

		if !input.RequireGrant {
			return insertWorkerToolExecutionAttribution(
				ctx, repositories, transaction, input, int(processID.Int64),
				WorkerToolExecutionAttributed, nil, nil, &value,
			)
		}

		decisionID := strings.TrimSpace(input.MatchedPermissionDecisionID)
		if decisionID == "" {
			reason := string(DenialUngranted)
			if err := insertWorkerToolExecutionAttribution(
				ctx, repositories, transaction, input, int(processID.Int64),
				WorkerToolExecutionDenied, nil, &reason, &value,
			); err != nil {
				return err
			}
			denialErr = typedError(ErrNotFound, "consume grant for attributed execution",
				fmt.Errorf("%w: no decision was named for this exact action",
					ErrWorkerToolExecutionUngranted))
			return nil
		}

		var decisionTaskID domain.TaskID
		var decision, toolName, actionSHA256 string
		var grantMode sql.NullString
		err := transaction.sql.QueryRowContext(
			ctx,
			`SELECT task_id, decision, tool_name, action_sha256, grant_mode
			 FROM permission_decisions WHERE id = ?`,
			decisionID,
		).Scan(&decisionTaskID, &decision, &toolName, &actionSHA256, &grantMode)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return classify("read permission decision for attribution", err)
		}
		found := err == nil
		matches := found && decisionTaskID == input.TaskID && decision == "granted" &&
			toolName == input.ToolName && actionSHA256 == input.ActionSHA256
		if !found {
			reason := string(DenialUngranted)
			if writeErr := insertWorkerToolExecutionAttribution(
				ctx, repositories, transaction, input, int(processID.Int64),
				WorkerToolExecutionDenied, nil, &reason, &value,
			); writeErr != nil {
				return writeErr
			}
			denialErr = typedError(ErrNotFound, "consume grant for attributed execution",
				fmt.Errorf("%w: %q names no durable decision",
					ErrWorkerToolExecutionUngranted, decisionID))
			return nil
		}
		if !matches {
			reason := string(DenialSubstituted)
			if writeErr := insertWorkerToolExecutionAttribution(
				ctx, repositories, transaction, input, int(processID.Int64),
				WorkerToolExecutionDenied, &decisionID, &reason, &value,
			); writeErr != nil {
				return writeErr
			}
			denialErr = typedError(ErrConflict, "consume grant for attributed execution",
				fmt.Errorf("%w: decision %q does not authorize this exact command",
					ErrWorkerToolExecutionSubstituted, decisionID))
			return nil
		}

		var taskState string
		if err := transaction.sql.QueryRowContext(
			ctx, `SELECT state FROM tasks WHERE id = ?`, input.TaskID,
		).Scan(&taskState); err != nil {
			return classify("read task state for attribution", err)
		}
		if taskState == "completed" || taskState == "failed" ||
			taskState == "cancelled" || taskState == "rolled-back" {
			reason := string(DenialExpired)
			if writeErr := insertWorkerToolExecutionAttribution(
				ctx, repositories, transaction, input, int(processID.Int64),
				WorkerToolExecutionDenied, &decisionID, &reason, &value,
			); writeErr != nil {
				return writeErr
			}
			denialErr = typedError(ErrConflict, "consume grant for attributed execution",
				fmt.Errorf("%w: task %q already reached state %q",
					ErrWorkerToolExecutionExpired, input.TaskID.String(), taskState))
			return nil
		}

		if grantMode.Valid && grantMode.String == "allow-once" {
			var used int
			if err := transaction.sql.QueryRowContext(
				ctx,
				`SELECT count(*) FROM permission_grant_uses
				 WHERE permission_decision_id = ?`,
				decisionID,
			).Scan(&used); err != nil {
				return classify("check grant consumption for attribution", err)
			}
			if used != 0 {
				reason := string(DenialReplayed)
				if writeErr := insertWorkerToolExecutionAttribution(
					ctx, repositories, transaction, input, int(processID.Int64),
					WorkerToolExecutionDenied, &decisionID, &reason, &value,
				); writeErr != nil {
					return writeErr
				}
				denialErr = typedError(ErrConflict, "consume grant for attributed execution",
					fmt.Errorf("%w: decision %q was already consumed",
						ErrWorkerToolExecutionReplayed, decisionID))
				return nil
			}
			_, useMicros := repositories.timestamp()
			if _, err := transaction.sql.ExecContext(
				ctx,
				`INSERT INTO permission_grant_uses (
					permission_decision_id, task_id, action_sha256,
					used_at_unix_micros
				) VALUES (?, ?, ?, ?)`,
				decisionID, input.TaskID, input.ActionSHA256, useMicros,
			); err != nil {
				return repositoryWriteError("consume grant for attribution", err)
			}
		}

		return insertWorkerToolExecutionAttribution(
			ctx, repositories, transaction, input, int(processID.Int64),
			WorkerToolExecutionAttributed, &decisionID, nil, &value,
		)
	})
	if err != nil {
		return WorkerToolExecutionAttribution{}, err
	}
	if denialErr != nil {
		return value, denialErr
	}
	return value, nil
}

// insertWorkerToolExecutionAttribution writes the one row this package ever
// creates per attempted execution -- attributed or denied -- inside the
// caller's transaction, so it commits or rolls back with everything else
// that transaction did.
func insertWorkerToolExecutionAttribution(
	ctx context.Context,
	repositories *Repositories,
	transaction *Transaction,
	input ConsumeGrantForAttributedExecution,
	processID int,
	outcome WorkerToolExecutionOutcome,
	decisionID *string,
	denialReason *string,
	out *WorkerToolExecutionAttribution,
) error {
	now, micros := repositories.timestamp()
	_, err := transaction.sql.ExecContext(
		ctx,
		`INSERT INTO worker_tool_execution_attributions (
			id, task_id, lease_id, worker_process_id, tool_name,
			action_sha256, permission_decision_id, outcome, denial_reason,
			idempotency_key, created_at_unix_micros
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		input.ID, input.TaskID, input.LeaseID, processID, input.ToolName,
		input.ActionSHA256, nullableString(decisionID), string(outcome),
		nullableString(denialReason), input.IdempotencyKey, micros,
	)
	if err != nil {
		return repositoryWriteError("record worker tool execution attribution", err)
	}
	*out = WorkerToolExecutionAttribution{
		ID: input.ID, TaskID: input.TaskID, LeaseID: input.LeaseID,
		WorkerProcessID: processID, ToolName: input.ToolName,
		ActionSHA256: input.ActionSHA256, PermissionDecisionID: decisionID,
		Outcome: outcome, DenialReason: denialReason, CreatedAt: now,
	}
	return nil
}

// RecordWorkerToolExecutionOutcome attaches the subprocess result to an
// attributed row exactly once. It refuses a denied row (nothing ran) and a
// row that already has an outcome, both durably enforced by migration
// 000100's triggers as well as checked here.
func (repositories *Repositories) RecordWorkerToolExecutionOutcome(
	ctx context.Context,
	input RecordWorkerToolExecutionOutcome,
) (WorkerToolExecutionAttribution, error) {
	if err := validateBounded("worker tool execution id", input.ID, 255); err != nil {
		return WorkerToolExecutionAttribution{}, err
	}
	var value WorkerToolExecutionAttribution
	err := repositories.database.RunInTransaction(ctx, func(transaction *Transaction) error {
		current, err := getWorkerToolExecutionAttribution(ctx, transaction.sql, input.ID)
		if err != nil {
			return err
		}
		if current.Outcome != WorkerToolExecutionAttributed {
			return typedError(ErrConstraint, "record worker tool execution outcome",
				errors.New("a denied execution has no subprocess outcome to record"))
		}
		if current.ExitRecorded {
			return typedError(ErrConflict, "record worker tool execution outcome",
				errors.New("outcome was already recorded"))
		}
		_, micros := repositories.timestamp()
		succeeded := 0
		if input.Succeeded {
			succeeded = 1
		}
		result, err := transaction.sql.ExecContext(
			ctx,
			`UPDATE worker_tool_execution_attributions SET
				exit_recorded = 1, exit_succeeded = ?, exit_summary = ?,
				completed_at_unix_micros = ?
			 WHERE id = ? AND exit_recorded = 0`,
			succeeded, nullableString(&input.Summary), micros, input.ID,
		)
		if err != nil {
			return repositoryWriteError("record worker tool execution outcome", err)
		}
		changed, _ := result.RowsAffected()
		if changed != 1 {
			return typedError(ErrConflict, "record worker tool execution outcome",
				errors.New("outcome was already recorded"))
		}
		value, err = getWorkerToolExecutionAttribution(ctx, transaction.sql, input.ID)
		return err
	})
	if err != nil {
		return WorkerToolExecutionAttribution{}, err
	}
	return value, nil
}

// ListWorkerToolExecutionAttributions returns one task's attributed and
// denied executions, oldest first.
func (repositories *Repositories) ListWorkerToolExecutionAttributions(
	ctx context.Context,
	taskID domain.TaskID,
) ([]WorkerToolExecutionAttribution, error) {
	if taskID.IsZero() {
		return nil, errors.New("task ID must not be empty")
	}
	rows, err := repositories.database.sql.QueryContext(
		ctx,
		`SELECT id, task_id, lease_id, worker_process_id, tool_name,
		        action_sha256, permission_decision_id, outcome, denial_reason,
		        exit_recorded, exit_succeeded, exit_summary,
		        created_at_unix_micros, completed_at_unix_micros
		 FROM worker_tool_execution_attributions
		 WHERE task_id = ?
		 ORDER BY created_at_unix_micros, id`,
		taskID,
	)
	if err != nil {
		return nil, classify("list worker tool execution attributions", err)
	}
	defer rows.Close()
	var out []WorkerToolExecutionAttribution
	for rows.Next() {
		attribution, err := scanWorkerToolExecutionAttribution(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, attribution)
	}
	if err := rows.Err(); err != nil {
		return nil, classify("iterate worker tool execution attributions", err)
	}
	return out, nil
}

func getWorkerToolExecutionAttribution(
	ctx context.Context, queryer rowQueryer, id string,
) (WorkerToolExecutionAttribution, error) {
	row := queryer.QueryRowContext(
		ctx,
		`SELECT id, task_id, lease_id, worker_process_id, tool_name,
		        action_sha256, permission_decision_id, outcome, denial_reason,
		        exit_recorded, exit_succeeded, exit_summary,
		        created_at_unix_micros, completed_at_unix_micros
		 FROM worker_tool_execution_attributions WHERE id = ?`,
		id,
	)
	attribution, err := scanWorkerToolExecutionAttribution(row)
	if errors.Is(err, sql.ErrNoRows) {
		return WorkerToolExecutionAttribution{}, typedError(
			ErrNotFound, "read worker tool execution attribution", err)
	}
	return attribution, err
}

func scanWorkerToolExecutionAttribution(row rowScanner) (WorkerToolExecutionAttribution, error) {
	var attribution WorkerToolExecutionAttribution
	var decisionID, denialReason, exitSummary sql.NullString
	var exitSucceeded sql.NullInt64
	var exitRecorded int
	var outcome string
	var createdMicros int64
	var completedMicros sql.NullInt64
	err := row.Scan(
		&attribution.ID, &attribution.TaskID, &attribution.LeaseID,
		&attribution.WorkerProcessID, &attribution.ToolName,
		&attribution.ActionSHA256, &decisionID, &outcome,
		&denialReason, &exitRecorded, &exitSucceeded, &exitSummary,
		&createdMicros, &completedMicros,
	)
	if err != nil {
		return WorkerToolExecutionAttribution{}, classify(
			"scan worker tool execution attribution", err)
	}
	attribution.Outcome = WorkerToolExecutionOutcome(outcome)
	attribution.CreatedAt = repositoryTime(createdMicros)
	attribution.ExitRecorded = exitRecorded == 1
	if decisionID.Valid {
		value := decisionID.String
		attribution.PermissionDecisionID = &value
	}
	if denialReason.Valid {
		value := denialReason.String
		attribution.DenialReason = &value
	}
	if exitSucceeded.Valid {
		value := exitSucceeded.Int64 == 1
		attribution.ExitSucceeded = &value
	}
	if exitSummary.Valid {
		value := exitSummary.String
		attribution.ExitSummary = &value
	}
	if completedMicros.Valid {
		value := repositoryTime(completedMicros.Int64)
		attribution.CompletedAt = &value
	}
	return attribution, nil
}

func validateConsumeGrantForAttributedExecution(input ConsumeGrantForAttributedExecution) error {
	if err := validateBounded("worker tool execution id", input.ID, 255); err != nil {
		return err
	}
	if input.TaskID.IsZero() {
		return errors.New("task ID must not be empty")
	}
	if err := validateBounded("worker lease id", input.LeaseID, 255); err != nil {
		return err
	}
	if err := validateBounded("tool name", input.ToolName, 255); err != nil {
		return err
	}
	if err := validateSHA256("action hash", input.ActionSHA256); err != nil {
		return err
	}
	if err := validateBounded("idempotency key", input.IdempotencyKey, 255); err != nil {
		return err
	}
	return nil
}
