package storage

import (
	"context"
	"database/sql"
	"errors"

	"codeflux.dev/codeflux/internal/domain"
)

// R36-SPINE-009. A guarded reconciliation from recovery-required directly to
// awaiting-review, for the one case that makes it safe: the task's own
// already-SEALED final evidence report proves an exact verified tree (its
// diff identity equals what the caller observes right now) and the full
// hard-gate set it recorded already passed outright. Nothing here re-runs a
// check, re-observes live validation state, or infers the tree from a
// compiled plan -- it reuses the sealed evidence exactly as R36-SPINE-008
// requires recovery to reuse a pre-synthesis baseline, applied to the
// candidate side instead of the base side.
//
// The guard is the whole ticket. This function touches ONLY task_events,
// tasks.state, and runs.state. It never writes to acceptance_reviews,
// acceptance_decisions, acceptance_review_resolutions, or any other
// acceptance-authority table -- reaching awaiting-review here grants a human
// reviewer somewhere TO review, and nothing more. Acceptance and delivery
// remain exactly what they already were: acts a person takes afterward,
// through the ordinary acceptance package flow.

var (
	// ErrRecoveryReconciliationNoSealedEvidence means the task has no sealed
	// final evidence report to reuse at all -- there is nothing this
	// reconciliation could safely reuse, so it refuses rather than fabricate
	// one.
	ErrRecoveryReconciliationNoSealedEvidence = errors.New(
		"recovery reconciliation: task has no sealed final evidence report to reuse")
	// ErrRecoveryReconciliationTreeMismatch means the caller's observed tree
	// does not exactly equal the sealed report's diff identity -- the tree
	// is not what the recorded hard-gate set was ever tested against.
	ErrRecoveryReconciliationTreeMismatch = errors.New(
		"recovery reconciliation: observed tree does not exactly match the sealed evidence's tree")
	// ErrRecoveryReconciliationHardGateNotSatisfied means at least one
	// required check in the sealed report's hard-gate set is not exactly
	// "passed" -- waived, failed, skipped, unavailable, cancelled, and
	// invalidated all refuse, because every one of those still requires a
	// human acknowledgement this reconciliation must never supply on a
	// person's behalf.
	ErrRecoveryReconciliationHardGateNotSatisfied = errors.New(
		"recovery reconciliation: the sealed hard-gate set is not fully passed")
)

// ReconcileRecoveryRequiredToAwaitingReview declares intent for one guarded
// reconciliation.
type ReconcileRecoveryRequiredToAwaitingReview struct {
	EventID              domain.EventID
	TaskID               domain.TaskID
	RunID                domain.RunID
	ExpectedTaskRevision uint64
	ExpectedRunRevision  uint64
	// ObservedDiffIdentity is the exact current worktree's diff identity,
	// computed by the caller (this package never shells out to git or reads
	// a worktree). It must equal the sealed report's own diff identity
	// bit-for-bit.
	ObservedDiffIdentity string
	IdempotencyKey       string
}

// ReconcileRecoveryRequiredToAwaitingReview moves a recovery-required
// task/run directly to awaiting-review (task) / completed (run) when, and
// only when, the guard above holds. It never sets accepted or delivered:
// see the package-level doc comment above for exactly which tables this
// touches.
func (repositories *Repositories) ReconcileRecoveryRequiredToAwaitingReview(
	ctx context.Context,
	input ReconcileRecoveryRequiredToAwaitingReview,
) (TaskControlSnapshot, error) {
	if input.EventID.IsZero() || input.TaskID.IsZero() || input.RunID.IsZero() {
		return TaskControlSnapshot{}, errors.New(
			"recovery reconciliation to awaiting-review identities are required")
	}
	if !lowerDigest(input.ObservedDiffIdentity) {
		return TaskControlSnapshot{}, errors.New(
			"recovery reconciliation to awaiting-review observed tree identity is invalid")
	}
	if err := validateControlText(
		"recovery reconciliation to awaiting-review idempotency key", input.IdempotencyKey, 255,
	); err != nil {
		return TaskControlSnapshot{}, err
	}
	if err := domain.ValidateTaskTransition(domain.TaskTransition{
		From: domain.TaskStateRecoveryRequired, To: domain.TaskStateAwaitingReview,
	}); err != nil {
		return TaskControlSnapshot{}, err
	}
	if err := domain.ValidateRunTransition(
		domain.RunStateRecoveryRequired, domain.RunStateCompleted,
	); err != nil {
		return TaskControlSnapshot{}, err
	}

	payload := mustControlJSON(map[string]any{
		"observed_diff_identity": input.ObservedDiffIdentity,
		"task_revision":          input.ExpectedTaskRevision,
		"run_revision":           input.ExpectedRunRevision,
	})
	return repositories.mutateTaskControl(ctx, controlMutation{
		eventID: input.EventID, taskID: input.TaskID, runID: input.RunID,
		expectedTaskRevision: input.ExpectedTaskRevision,
		expectedRunRevision:  input.ExpectedRunRevision,
		eventType:            "task.recovery-reconciled-to-awaiting-review",
		payloadJSON:          payload,
		idempotencyKey:       input.IdempotencyKey,
		apply: func(
			ctx context.Context,
			transaction *Transaction,
			current TaskControlSnapshot,
			micros int64,
		) error {
			if current.TaskState != domain.TaskStateRecoveryRequired ||
				current.RunState != domain.RunStateRecoveryRequired {
				return typedError(
					ErrStaleRevision, "reconcile recovery to awaiting-review",
					errors.New("task and run are not recovery-required"),
				)
			}
			reportID, sealedDiffIdentity, err := latestSealedEvidenceReportBinding(
				ctx, transaction.sql, input.TaskID,
			)
			if err != nil {
				return err
			}
			if reportID == "" {
				return typedError(
					ErrConstraint, "reconcile recovery to awaiting-review",
					ErrRecoveryReconciliationNoSealedEvidence,
				)
			}
			if sealedDiffIdentity != input.ObservedDiffIdentity {
				return typedError(
					ErrConstraint, "reconcile recovery to awaiting-review",
					ErrRecoveryReconciliationTreeMismatch,
				)
			}
			satisfied, err := sealedHardGateSetFullyPassed(ctx, transaction.sql, reportID)
			if err != nil {
				return err
			}
			if !satisfied {
				return typedError(
					ErrConstraint, "reconcile recovery to awaiting-review",
					ErrRecoveryReconciliationHardGateNotSatisfied,
				)
			}

			taskResult, err := transaction.sql.ExecContext(
				ctx,
				`UPDATE tasks
				    SET state = 'awaiting-review', invalidation_reason = NULL,
				        updated_at_unix_micros = ?, revision = revision + 1
				  WHERE id = ? AND revision = ? AND state = 'recovery-required'`,
				micros, input.TaskID, input.ExpectedTaskRevision,
			)
			if err != nil {
				return repositoryWriteError("reconcile recovery task to awaiting-review", err)
			}
			if err := requireControlAffected(
				taskResult, "reconcile recovery task to awaiting-review",
			); err != nil {
				return err
			}

			runResult, err := transaction.sql.ExecContext(
				ctx,
				`UPDATE runs
				    SET state = 'completed', updated_at_unix_micros = ?, revision = revision + 1
				  WHERE id = ? AND task_id = ? AND revision = ? AND state = 'recovery-required'`,
				micros, input.RunID, input.TaskID, input.ExpectedRunRevision,
			)
			if err != nil {
				return repositoryWriteError("reconcile recovery run to completed", err)
			}
			return requireControlAffected(runResult, "reconcile recovery run to completed")
		},
	})
}

// latestSealedEvidenceReportBinding returns the newest sealed final evidence
// report's ID and diff identity for taskID, or ("", "", nil) when none is
// sealed.
func latestSealedEvidenceReportBinding(
	ctx context.Context,
	queries acceptanceQuerier,
	taskID domain.TaskID,
) (reportID, diffIdentity string, err error) {
	row := queries.QueryRowContext(
		ctx,
		`SELECT report.id, report.diff_identity
		 FROM final_evidence_reports AS report
		 JOIN final_evidence_report_seals AS seal ON seal.report_id = report.id
		 WHERE report.task_id = ?
		 ORDER BY report.created_at_unix_micros DESC, report.id DESC
		 LIMIT 1`,
		taskID,
	)
	scanErr := row.Scan(&reportID, &diffIdentity)
	if errors.Is(scanErr, sql.ErrNoRows) {
		return "", "", nil
	}
	if scanErr != nil {
		return "", "", classify("load latest sealed evidence report binding", scanErr)
	}
	return reportID, diffIdentity, nil
}

// sealedHardGateSetFullyPassed reports whether reportID's sealed hard-gate
// set (its required checks, as recorded when the report was sealed -- never
// re-observed against live validation state) is non-empty and every member
// is exactly "passed". Waived and failed both still require a human
// acknowledgement (see internal/acceptance.EvaluateAcceptance), which this
// reconciliation must never supply; skipped, unavailable, cancelled, and
// invalidated are outright blocking. An empty required-check set is treated
// as NOT satisfied: a report that named no hard gates at all does not
// certify anything for this reconciliation to reuse.
func sealedHardGateSetFullyPassed(
	ctx context.Context,
	queries acceptanceQuerier,
	reportID string,
) (bool, error) {
	rows, err := queries.QueryContext(
		ctx,
		`SELECT status FROM final_evidence_report_validations
		 WHERE report_id = ? AND required = 1`,
		reportID,
	)
	if err != nil {
		return false, classify("load sealed hard-gate set", err)
	}
	defer rows.Close()
	count := 0
	for rows.Next() {
		var status string
		if err := rows.Scan(&status); err != nil {
			return false, classify("scan sealed hard-gate set", err)
		}
		count++
		if status != "passed" {
			return false, nil
		}
	}
	if err := rows.Err(); err != nil {
		return false, classify("iterate sealed hard-gate set", err)
	}
	return count > 0, nil
}
