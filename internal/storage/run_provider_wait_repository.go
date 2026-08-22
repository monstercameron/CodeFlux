package storage

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/events"
)

// RunProviderWait is one persisted provider-backpressure wait period (PIPE-072).
// It overlays a run's own RunState rather than replacing a value in it: the
// run keeps reading "running" for the whole time a wait is open.
type RunProviderWait struct {
	ID         domain.RunProviderWaitID
	RunID      domain.RunID
	TaskID     domain.TaskID
	State      domain.RunProviderWaitState
	Reason     string
	StartedAt  time.Time
	ResolvedAt *time.Time
	Revision   uint64
}

// EnterRunProviderWait declares intent to open one wait period against a run
// currently doing ordinary work.
type EnterRunProviderWait struct {
	RunID          domain.RunID
	TaskID         domain.TaskID
	Reason         string
	IdempotencyKey string
}

// ResolveRunProviderWait declares intent to close the run's one open wait
// period, either because the provider answered (To = Resumed) or because the
// run gave up waiting (To = Abandoned).
type ResolveRunProviderWait struct {
	RunID            domain.RunID
	ExpectedRevision uint64
	To               domain.RunProviderWaitState
	Reason           string
}

// EnterRunProviderWait durably records the start of one wait, validated
// against the run's own current RunState (domain.ValidateRunProviderWaitEntry),
// and publishes the durable session event only after the transaction that
// created it commits.
//
// A retry carrying the same idempotency key returns the already-recorded
// wait without writing or publishing again: the event was already published
// on the call that actually created it.
func (repositories *Repositories) EnterRunProviderWait(
	ctx context.Context,
	input EnterRunProviderWait,
	publisher CommittedEventPublisher,
) (RunProviderWait, error) {
	if input.RunID.IsZero() || input.TaskID.IsZero() {
		return RunProviderWait{}, errors.New("run provider wait entry is invalid")
	}
	if publisher == nil {
		return RunProviderWait{}, errors.New("run provider wait publisher is required")
	}
	if err := validateBounded("run provider wait reason", input.Reason, 255); err != nil {
		return RunProviderWait{}, err
	}
	if err := validateBounded("run provider wait idempotency key", input.IdempotencyKey, 255); err != nil {
		return RunProviderWait{}, err
	}
	now, micros := repositories.timestamp()
	var result RunProviderWait
	var event events.SessionEvent
	var published bool
	err := repositories.database.RunInTransaction(ctx, func(transaction *Transaction) error {
		existing, found, err := findRunProviderWaitByIdempotency(
			ctx, transaction.sql, input.TaskID, input.IdempotencyKey,
		)
		if err != nil {
			return err
		}
		if found {
			result = existing
			return nil
		}

		var runState domain.RunState
		var runTaskID domain.TaskID
		if scanErr := transaction.sql.QueryRowContext(
			ctx, `SELECT state, task_id FROM runs WHERE id = ?`, input.RunID,
		).Scan(&runState, &runTaskID); errors.Is(scanErr, sql.ErrNoRows) {
			return typedError(ErrNotFound, "enter run provider wait", scanErr)
		} else if scanErr != nil {
			return classify("load run for provider wait entry", scanErr)
		}
		if runTaskID != input.TaskID {
			return typedError(
				ErrNotFound, "enter run provider wait",
				errors.New("run does not belong to the given task"),
			)
		}
		if entryErr := domain.ValidateRunProviderWaitEntry(runState); entryErr != nil {
			return entryErr
		}

		id, err := domain.NewRunProviderWaitID()
		if err != nil {
			return err
		}
		if _, err := transaction.sql.ExecContext(
			ctx,
			`INSERT INTO run_provider_waits (
				id, run_id, task_id, state, reason, idempotency_key,
				started_at_unix_micros, revision
			) VALUES (?, ?, ?, ?, ?, ?, ?, 0)`,
			id, input.RunID, input.TaskID, string(domain.RunProviderWaitStateWaiting),
			input.Reason, input.IdempotencyKey, micros,
		); err != nil {
			return repositoryWriteError("enter run provider wait", err)
		}

		sessionID, threadID, err := resolveRunProviderWaitSession(ctx, transaction.sql, input.TaskID)
		if err != nil {
			return err
		}

		taskID := input.TaskID
		event, err = repositories.AppendSessionEvent(ctx, transaction, events.NewSessionEvent{
			SessionID: sessionID, ThreadID: threadID, TaskID: &taskID,
			Kind: events.KindRunProviderWaitChanged, Revision: 0, PayloadVersion: 1,
			Payload: events.Payload{RunProviderWaitChanged: &events.RunProviderWaitChanged{
				RunID: input.RunID, To: domain.RunProviderWaitStateWaiting, Reason: input.Reason,
			}},
		})
		if err != nil {
			return err
		}
		published = true

		result = RunProviderWait{
			ID: id, RunID: input.RunID, TaskID: input.TaskID,
			State: domain.RunProviderWaitStateWaiting, Reason: input.Reason,
			StartedAt: now, Revision: 0,
		}
		return nil
	})
	if err != nil {
		return RunProviderWait{}, err
	}
	if published {
		if err := publisher.PublishCommitted(event); err != nil {
			return result, err
		}
	}
	return result, nil
}

// ResolveRunProviderWait durably closes the run's one open wait period,
// validated by domain.ValidateRunProviderWaitTransition and by an optimistic
// concurrency check against ExpectedRevision, and publishes the durable
// session event only after the transaction that closed it commits.
func (repositories *Repositories) ResolveRunProviderWait(
	ctx context.Context,
	input ResolveRunProviderWait,
	publisher CommittedEventPublisher,
) (RunProviderWait, error) {
	if input.RunID.IsZero() {
		return RunProviderWait{}, errors.New("run provider wait resolution is invalid")
	}
	if publisher == nil {
		return RunProviderWait{}, errors.New("run provider wait publisher is required")
	}
	if err := validateBounded("run provider wait resolution reason", input.Reason, 255); err != nil {
		return RunProviderWait{}, err
	}
	_, micros := repositories.timestamp()
	var result RunProviderWait
	var event events.SessionEvent
	err := repositories.database.RunInTransaction(ctx, func(transaction *Transaction) error {
		row := transaction.sql.QueryRowContext(
			ctx,
			`SELECT id, run_id, task_id, state, reason, started_at_unix_micros,
			        resolved_at_unix_micros, revision
			 FROM run_provider_waits
			 WHERE run_id = ? AND state = ?`,
			input.RunID, string(domain.RunProviderWaitStateWaiting),
		)
		current, err := scanRunProviderWait(row)
		if errors.Is(err, sql.ErrNoRows) {
			return typedError(
				ErrNotFound, "resolve run provider wait",
				errors.New("run has no open provider wait"),
			)
		}
		if err != nil {
			return classify("load run provider wait for resolution", err)
		}
		if current.Revision != input.ExpectedRevision {
			return typedError(
				ErrStaleRevision, "resolve run provider wait",
				errors.New("run provider wait revision changed"),
			)
		}
		if transitionErr := domain.ValidateRunProviderWaitTransition(current.State, input.To); transitionErr != nil {
			return transitionErr
		}

		execResult, err := transaction.sql.ExecContext(
			ctx,
			`UPDATE run_provider_waits
			 SET state = ?, resolved_at_unix_micros = ?, revision = revision + 1
			 WHERE id = ? AND revision = ?`,
			string(input.To), micros, current.ID, current.Revision,
		)
		if err != nil {
			return repositoryWriteError("resolve run provider wait", err)
		}
		affected, err := execResult.RowsAffected()
		if err != nil {
			return err
		}
		if affected != 1 {
			return typedError(
				ErrStaleRevision, "resolve run provider wait",
				errors.New("run provider wait revision changed"),
			)
		}

		sessionID, threadID, err := resolveRunProviderWaitSession(ctx, transaction.sql, current.TaskID)
		if err != nil {
			return err
		}

		taskID := current.TaskID
		event, err = repositories.AppendSessionEvent(ctx, transaction, events.NewSessionEvent{
			SessionID: sessionID, ThreadID: threadID, TaskID: &taskID,
			Kind: events.KindRunProviderWaitChanged, Revision: current.Revision + 1, PayloadVersion: 1,
			Payload: events.Payload{RunProviderWaitChanged: &events.RunProviderWaitChanged{
				RunID: current.RunID, From: current.State, To: input.To, Reason: input.Reason,
			}},
		})
		if err != nil {
			return err
		}

		resolvedAt := repositoryTime(micros)
		result = RunProviderWait{
			ID: current.ID, RunID: current.RunID, TaskID: current.TaskID,
			State: input.To, Reason: current.Reason, StartedAt: current.StartedAt,
			ResolvedAt: &resolvedAt, Revision: current.Revision + 1,
		}
		return nil
	})
	if err != nil {
		return RunProviderWait{}, err
	}
	if err := publisher.PublishCommitted(event); err != nil {
		return result, err
	}
	return result, nil
}

// CurrentRunProviderWait returns the run's open wait, if any. A run with no
// row at all -- including every run recorded before this state existed, and
// every run that has never been throttled -- reads back as (zero value,
// false, nil): no error, so the caller renders it exactly as it always has.
func (repositories *Repositories) CurrentRunProviderWait(
	ctx context.Context,
	runID domain.RunID,
) (RunProviderWait, bool, error) {
	if runID.IsZero() {
		return RunProviderWait{}, false, errors.New("run ID must not be empty")
	}
	row := repositories.database.sql.QueryRowContext(
		ctx,
		`SELECT id, run_id, task_id, state, reason, started_at_unix_micros,
		        resolved_at_unix_micros, revision
		 FROM run_provider_waits
		 WHERE run_id = ? AND state = ?`,
		runID, string(domain.RunProviderWaitStateWaiting),
	)
	value, err := scanRunProviderWait(row)
	if errors.Is(err, sql.ErrNoRows) {
		return RunProviderWait{}, false, nil
	}
	if err != nil {
		return RunProviderWait{}, false, classify("load current run provider wait", err)
	}
	return value, true, nil
}

func resolveRunProviderWaitSession(
	ctx context.Context,
	tx *sql.Tx,
	taskID domain.TaskID,
) (domain.SessionID, domain.ThreadID, error) {
	var sessionID domain.SessionID
	var threadID domain.ThreadID
	err := tx.QueryRowContext(ctx, `
		SELECT session.id, task.thread_id
		FROM tasks AS task
		JOIN sessions AS session ON session.thread_id = task.thread_id
		WHERE task.id = ?`, taskID,
	).Scan(&sessionID, &threadID)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.SessionID{}, domain.ThreadID{}, typedError(
			ErrNotFound, "bind run provider wait session", err,
		)
	}
	if err != nil {
		return domain.SessionID{}, domain.ThreadID{}, classify("bind run provider wait session", err)
	}
	return sessionID, threadID, nil
}

func findRunProviderWaitByIdempotency(
	ctx context.Context,
	tx *sql.Tx,
	taskID domain.TaskID,
	idempotencyKey string,
) (RunProviderWait, bool, error) {
	row := tx.QueryRowContext(
		ctx,
		`SELECT id, run_id, task_id, state, reason, started_at_unix_micros,
		        resolved_at_unix_micros, revision
		 FROM run_provider_waits
		 WHERE task_id = ? AND idempotency_key = ?`,
		taskID, idempotencyKey,
	)
	value, err := scanRunProviderWait(row)
	if errors.Is(err, sql.ErrNoRows) {
		return RunProviderWait{}, false, nil
	}
	if err != nil {
		return RunProviderWait{}, false, classify("find run provider wait", err)
	}
	return value, true, nil
}

func scanRunProviderWait(row *sql.Row) (RunProviderWait, error) {
	var value RunProviderWait
	var stateRaw string
	var startedMicros int64
	var resolvedMicros sql.NullInt64
	if err := row.Scan(
		&value.ID, &value.RunID, &value.TaskID, &stateRaw, &value.Reason,
		&startedMicros, &resolvedMicros, &value.Revision,
	); err != nil {
		return RunProviderWait{}, err
	}
	value.State = domain.RunProviderWaitState(stateRaw)
	value.StartedAt = repositoryTime(startedMicros)
	if resolvedMicros.Valid {
		resolved := repositoryTime(resolvedMicros.Int64)
		value.ResolvedAt = &resolved
	}
	return value, nil
}
