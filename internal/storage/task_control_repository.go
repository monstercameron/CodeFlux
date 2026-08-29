package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"codeflux.dev/codeflux/internal/domain"
)

// TaskControlDisposition is the durable execution gate reconstructed from the
// task and its latest run.
type TaskControlDisposition string

const (
	TaskControlActive         TaskControlDisposition = "active"
	TaskControlPauseRequested TaskControlDisposition = "pause-requested"
	TaskControlPaused         TaskControlDisposition = "paused"
	TaskControlCancelled      TaskControlDisposition = "cancelled"
	TaskControlRecovery       TaskControlDisposition = "recovery-required"
)

// TaskControlSnapshot is the complete optimistic-control identity for one
// task and its latest run.
type TaskControlSnapshot struct {
	TaskID             domain.TaskID
	RunID              domain.RunID
	TaskState          domain.TaskState
	RunState           domain.RunState
	TaskRevision       uint64
	RunRevision        uint64
	RunAttempt         uint64
	Disposition        TaskControlDisposition
	PauseReason        domain.PauseReason
	CancellationReason domain.CancellationReason
	UpdatedAt          time.Time
}

// TaskControlReplayOperation identifies one externally retriable control RPC.
type TaskControlReplayOperation string

const (
	TaskControlReplayPause              TaskControlReplayOperation = "pause"
	TaskControlReplayResume             TaskControlReplayOperation = "resume"
	TaskControlReplayCancel             TaskControlReplayOperation = "cancel"
	TaskControlReplaySafeResumeRecovery TaskControlReplayOperation = "safe-resume-recovery"
)

// TaskControlReplayRequest is the canonical transport request identity used
// to resolve a completed mutation before optimistic revision validation.
type TaskControlReplayRequest struct {
	TaskID               domain.TaskID
	Operation            TaskControlReplayOperation
	ExpectedTaskRevision uint64
	ReasonRedacted       string
	IdempotencyKey       string
}

// TaskControlReplay is a durable completed RPC result. Blocked is set for a
// resume that was durably classified as requiring reconciliation.
type TaskControlReplay struct {
	Found        bool
	Blocked      bool
	Control      TaskControlSnapshot
	AssessmentID string
	CheckpointID *domain.CheckpointID
}

// RequestTaskPause durably closes the new-action gate before in-flight work is
// cancelled or allowed to finish.
type RequestTaskPause struct {
	EventID              domain.EventID
	TaskID               domain.TaskID
	RunID                domain.RunID
	ExpectedTaskRevision uint64
	ExpectedRunRevision  uint64
	Reason               domain.PauseReason
	ReasonRedacted       string
	IdempotencyKey       string
}

// CompleteTaskPause records the checkpoint-backed paused state after the
// coordinator has applied the active-action policy.
type CompleteTaskPause struct {
	EventID              domain.EventID
	TaskID               domain.TaskID
	RunID                domain.RunID
	ExpectedTaskRevision uint64
	ExpectedRunRevision  uint64
	Reason               domain.PauseReason
	ReasonRedacted       string
	CheckpointID         domain.CheckpointID
	IdempotencyKey       string
}

// CancelControlledTask records terminal cancellation without rewriting any
// already committed action result.
type CancelControlledTask struct {
	EventID              domain.EventID
	TaskID               domain.TaskID
	RunID                domain.RunID
	ExpectedTaskRevision uint64
	ExpectedRunRevision  uint64
	Reason               domain.CancellationReason
	ReasonRedacted       string
	IdempotencyKey       string
}

// ResumeControlledTask starts a new execution attempt only after the
// coordinator has verified compatibility and classified paused edits.
type ResumeControlledTask struct {
	EventID              domain.EventID
	TaskID               domain.TaskID
	RunID                domain.RunID
	ExpectedTaskRevision uint64
	ExpectedRunRevision  uint64
	NonOverlappingFiles  []string
	IdempotencyKey       string
}

// RecoverReviewedPlanningBoundary restores only an accepted adaptive-planning
// frontier to the paused review boundary it had durably reached. It is not a
// general missing-checkpoint escape: the exact accepted turn and immutable
// sealed clearance must exist, and no provider turn may be live.
type RecoverReviewedPlanningBoundary struct {
	EventID              domain.EventID
	TaskID               domain.TaskID
	RunID                domain.RunID
	GraphID              string
	FrontierRevision     uint64
	PhaseTurnID          string
	PhaseReviewID        string
	ExpectedTaskRevision uint64
	ExpectedRunRevision  uint64
	ReasonRedacted       string
	IdempotencyKey       string
}

// RecoverCanonicalPlanningRepairBoundary restores a task whose durable
// checkpoint is an open canonical repair epoch rather than a legacy phase
// review. The epoch, graph frontier, authority and repair lifecycle are the
// checkpoint; no generated planning stage is replayed.
type RecoverCanonicalPlanningRepairBoundary struct {
	EventID              domain.EventID
	TaskID               domain.TaskID
	RunID                domain.RunID
	ProjectID            domain.ProjectID
	EpochID              domain.RepairEpochID
	GraphID              string
	FrontierRevision     uint64
	ExpectedTaskRevision uint64
	ExpectedRunRevision  uint64
	ReasonRedacted       string
	IdempotencyKey       string
}

type RecoverAwaitingPlanningReviewBoundary struct {
	EventID                                                     domain.EventID
	TaskID                                                      domain.TaskID
	RunID                                                       domain.RunID
	GraphID                                                     string
	FrontierRevision, ExpectedTaskRevision, ExpectedRunRevision uint64
	ReasonRedacted, IdempotencyKey                              string
}

// RecoverRejectedPlanningBoundary restores a fully retained, safely rejected
// planning turn to a paused retry boundary. It is deliberately narrower than
// general recovery: corrupt evidence, a live/accepted successor, a moved
// frontier, or an exhausted retry budget all fail closed.
type RecoverRejectedPlanningBoundary struct {
	EventID                                                     domain.EventID
	TaskID                                                      domain.TaskID
	RunID                                                       domain.RunID
	GraphID                                                     string
	PhaseTurnID                                                 string
	FrontierRevision, ExpectedTaskRevision, ExpectedRunRevision uint64
	ReasonRedacted, IdempotencyKey                              string
}

func (repositories *Repositories) RecoverRejectedPlanningBoundary(ctx context.Context, input RecoverRejectedPlanningBoundary) (TaskControlSnapshot, error) {
	if input.EventID.IsZero() || input.TaskID.IsZero() || input.RunID.IsZero() || strings.TrimSpace(input.GraphID) == "" || strings.TrimSpace(input.PhaseTurnID) == "" || input.FrontierRevision == 0 {
		return TaskControlSnapshot{}, errors.New("rejected planning recovery identities are required")
	}
	if err := validateControlText("rejected planning recovery reason", input.ReasonRedacted, 2048); err != nil {
		return TaskControlSnapshot{}, err
	}
	payload := mustControlJSON(map[string]any{"graph_id": input.GraphID, "frontier_revision": input.FrontierRevision, "phase_turn_id": input.PhaseTurnID, "reason_redacted": input.ReasonRedacted})
	return repositories.mutateTaskControl(ctx, controlMutation{eventID: input.EventID, taskID: input.TaskID, runID: input.RunID, expectedTaskRevision: input.ExpectedTaskRevision, expectedRunRevision: input.ExpectedRunRevision, eventType: "task.planning-rejection-boundary-recovered", payloadJSON: payload, idempotencyKey: input.IdempotencyKey, apply: func(ctx context.Context, transaction *Transaction, current TaskControlSnapshot, micros int64) error {
		if current.TaskState != domain.TaskStateRecoveryRequired || current.RunState != domain.RunStateRecoveryRequired {
			return typedError(ErrStaleRevision, "recover rejected planning boundary", errors.New("task and run are not recovery-required"))
		}
		var providerPrompt, providerSHA, replayPrompt, replaySHA, schemaBody, schemaSHA, replyBody, replySHA, eventBody, eventSHA string
		var rejectedCount int
		err := transaction.sql.QueryRowContext(ctx, `SELECT turn.provider_prompt_redacted,turn.provider_prompt_sha256,turn.replay_prompt_redacted,turn.replay_prompt_sha256,turn.schema_redacted_json,turn.schema_sha256,turn.reply_redacted,turn.reply_sha256,turn.event_redacted,turn.event_sha256,
		 (SELECT count(*) FROM planning_phase_turns prior WHERE prior.graph_id=graph.id AND prior.predecessor_revision=graph.current_revision AND prior.phase=turn.phase AND prior.state='rejected')
		 FROM planning_graphs graph JOIN planning_phase_turns turn ON turn.graph_id=graph.id
		 WHERE graph.id=? AND graph.task_id=? AND graph.run_id=? AND graph.state='planning' AND graph.current_revision=?
		 AND turn.id=? AND turn.predecessor_revision=graph.current_revision AND turn.phase IN ('interface','semantics','architecture') AND turn.state='rejected'
		 AND turn.rejection_redacted IS NOT NULL
		 AND turn.id=(SELECT latest.id FROM planning_phase_turns latest WHERE latest.graph_id=graph.id AND latest.predecessor_revision=graph.current_revision AND latest.phase=turn.phase AND latest.state='rejected' ORDER BY latest.updated_at_unix_micros DESC,latest.id DESC LIMIT 1)
		 AND NOT EXISTS (SELECT 1 FROM planning_phase_turns live WHERE live.graph_id=graph.id AND live.state IN ('dispatched','responded','accepted'))`,
			input.GraphID, input.TaskID, input.RunID, input.FrontierRevision, input.PhaseTurnID).Scan(&providerPrompt, &providerSHA, &replayPrompt, &replaySHA, &schemaBody, &schemaSHA, &replyBody, &replySHA, &eventBody, &eventSHA, &rejectedCount)
		if err != nil {
			return typedError(ErrConflict, "recover rejected planning boundary", err)
		}
		if rejectedCount >= planningRejectedRetryBudget || planningBodySHA(providerPrompt) != providerSHA || planningBodySHA(replayPrompt) != replaySHA || planningBodySHA(schemaBody) != schemaSHA || planningBodySHA(replyBody) != replySHA || planningBodySHA(eventBody) != eventSHA {
			return typedError(ErrConflict, "recover rejected planning boundary", errors.New("rejected turn evidence is corrupt or retry budget is exhausted"))
		}
		runResult, err := transaction.sql.ExecContext(ctx, `UPDATE runs SET state='paused',updated_at_unix_micros=?,revision=revision+1 WHERE id=? AND task_id=? AND state='recovery-required' AND revision=?`, micros, input.RunID, input.TaskID, input.ExpectedRunRevision)
		if err != nil {
			return err
		}
		if err = requireControlAffected(runResult, "pause recovered rejected planning run"); err != nil {
			return err
		}
		taskResult, err := transaction.sql.ExecContext(ctx, `UPDATE tasks SET state='paused',pause_reason=?,invalidation_reason=NULL,updated_at_unix_micros=?,revision=revision+1 WHERE id=? AND state='recovery-required' AND revision=?`, domain.PauseReasonRecoveryUncertain, micros, input.TaskID, input.ExpectedTaskRevision)
		if err != nil {
			return err
		}
		return requireControlAffected(taskResult, "pause recovered rejected planning task")
	}})
}

type RecoverSealedVerificationBoundary struct {
	EventID                                                     domain.EventID
	TaskID                                                      domain.TaskID
	RunID                                                       domain.RunID
	GraphID                                                     string
	FrontierRevision, ExpectedTaskRevision, ExpectedRunRevision uint64
	ReasonRedacted, IdempotencyKey                              string
}

type RecoverCompiledPlanningBoundary struct {
	EventID                                                     domain.EventID
	TaskID                                                      domain.TaskID
	RunID                                                       domain.RunID
	GraphID                                                     string
	FrontierRevision, ExpectedTaskRevision, ExpectedRunRevision uint64
	ReasonRedacted, IdempotencyKey                              string
}

// RecoverStoppedExecutionBoundary reopens one user-authorized, fully stopped
// coding boundary that has no checkpoint, including a terminal failed boundary
// whose retained tree has since been explicitly repaired. It grants no verification or
// completion authority: it only moves the exact recovery-required pair to
// paused so the ordinary resume path can rebuild and reverify the hash-bound
// worktree. Live workers and unresolved tool effects fail closed.
type RecoverStoppedExecutionBoundary struct {
	EventID                                   domain.EventID
	TaskID                                    domain.TaskID
	RunID                                     domain.RunID
	ExpectedTaskRevision, ExpectedRunRevision uint64
	ProducedTreeSHA256, ReasonRedacted        string
	IdempotencyKey                            string
}

func (repositories *Repositories) RecoverStoppedExecutionBoundary(ctx context.Context, input RecoverStoppedExecutionBoundary) (TaskControlSnapshot, error) {
	if input.EventID.IsZero() || input.TaskID.IsZero() || input.RunID.IsZero() ||
		!validSHA256(input.ProducedTreeSHA256) {
		return TaskControlSnapshot{}, errors.New("stopped execution recovery identities are required")
	}
	if err := validateControlText("stopped execution recovery reason", input.ReasonRedacted, 2048); err != nil {
		return TaskControlSnapshot{}, err
	}
	payload := mustControlJSON(map[string]any{
		"produced_tree_sha256": input.ProducedTreeSHA256,
		"reason_redacted":      input.ReasonRedacted,
	})
	return repositories.mutateTaskControl(ctx, controlMutation{
		eventID: input.EventID, taskID: input.TaskID, runID: input.RunID,
		expectedTaskRevision: input.ExpectedTaskRevision,
		expectedRunRevision:  input.ExpectedRunRevision,
		eventType:            "task.stopped-execution-boundary-recovered",
		payloadJSON:          payload, idempotencyKey: input.IdempotencyKey,
		apply: func(ctx context.Context, transaction *Transaction, current TaskControlSnapshot, micros int64) error {
			recoveryPair := current.TaskState == domain.TaskStateRecoveryRequired && current.RunState == domain.RunStateRecoveryRequired
			failedPair := current.TaskState == domain.TaskStateFailed && current.RunState == domain.RunStateFailed
			if !recoveryPair && !failedPair {
				return typedError(ErrStaleRevision, "recover stopped execution boundary", errors.New("task and run are not an exact stopped recovery or failed pair"))
			}
			var activeLeases, unresolvedTools, boundPlans int
			if err := transaction.sql.QueryRowContext(ctx, `SELECT count(*) FROM worker_leases WHERE task_id=? AND run_id=? AND state IN ('starting','running','paused','stopping')`, input.TaskID, input.RunID).Scan(&activeLeases); err != nil {
				return err
			}
			if err := transaction.sql.QueryRowContext(ctx, `SELECT count(*) FROM agent_tool_requests request LEFT JOIN agent_tool_results result ON result.tool_request_id=request.id WHERE request.task_id=? AND request.run_id=? AND result.id IS NULL`, input.TaskID, input.RunID).Scan(&unresolvedTools); err != nil {
				return err
			}
			if err := transaction.sql.QueryRowContext(ctx, `SELECT count(*) FROM run_plan_bindings binding JOIN agent_plan_steps step ON step.task_id=binding.task_id AND step.plan_revision=binding.plan_revision WHERE binding.task_id=? AND binding.run_id=?`, input.TaskID, input.RunID).Scan(&boundPlans); err != nil {
				return err
			}
			// A planner-only run never binds a coding plan: its plan IS the
			// active adaptive planning graph. Rung 100 r16's fifth resume
			// stopped mid-architecture-cascade with both repair epochs
			// promoted, so no epoch-recovery route claimed the pair and this
			// gate refused the only remaining one as "unplanned" (2026-08-29).
			// An active planning graph makes the pair recoverable; a coding
			// run without a bound plan still fails closed.
			if boundPlans == 0 {
				if err := transaction.sql.QueryRowContext(ctx, `SELECT count(*) FROM planning_graphs WHERE task_id=? AND run_id=? AND state='planning'`, input.TaskID, input.RunID).Scan(&boundPlans); err != nil {
					return err
				}
			}
			if activeLeases != 0 || unresolvedTools != 0 || boundPlans == 0 {
				return typedError(ErrConflict, "recover stopped execution boundary", errors.New("execution boundary is live, ambiguous, or unplanned"))
			}
			runResult, err := transaction.sql.ExecContext(ctx, `UPDATE runs SET state='paused',updated_at_unix_micros=?,revision=revision+1 WHERE id=? AND task_id=? AND state IN ('recovery-required','failed') AND revision=?`, micros, input.RunID, input.TaskID, input.ExpectedRunRevision)
			if err != nil {
				return err
			}
			if err = requireControlAffected(runResult, "pause recovered stopped run"); err != nil {
				return err
			}
			taskResult, err := transaction.sql.ExecContext(ctx, `UPDATE tasks SET state='paused',pause_reason=?,invalidation_reason=NULL,updated_at_unix_micros=?,revision=revision+1 WHERE id=? AND state IN ('recovery-required','failed') AND revision=?`, domain.PauseReasonRecoveryUncertain, micros, input.TaskID, input.ExpectedTaskRevision)
			if err != nil {
				return err
			}
			return requireControlAffected(taskResult, "pause recovered stopped task")
		},
	})
}

func (repositories *Repositories) RecoverCompiledPlanningBoundary(ctx context.Context, input RecoverCompiledPlanningBoundary) (TaskControlSnapshot, error) {
	if input.EventID.IsZero() || input.TaskID.IsZero() || input.RunID.IsZero() || strings.TrimSpace(input.GraphID) == "" || input.FrontierRevision == 0 {
		return TaskControlSnapshot{}, errors.New("compiled planning recovery identities are required")
	}
	payload := mustControlJSON(map[string]any{"graph_id": input.GraphID, "frontier_revision": input.FrontierRevision, "reason_redacted": input.ReasonRedacted})
	return repositories.mutateTaskControl(ctx, controlMutation{eventID: input.EventID, taskID: input.TaskID, runID: input.RunID, expectedTaskRevision: input.ExpectedTaskRevision, expectedRunRevision: input.ExpectedRunRevision, eventType: "task.compiled-planning-boundary-recovered", payloadJSON: payload, idempotencyKey: input.IdempotencyKey, apply: func(ctx context.Context, transaction *Transaction, current TaskControlSnapshot, micros int64) error {
		if current.TaskState != domain.TaskStateRecoveryRequired || current.RunState != domain.RunStateRecoveryRequired {
			return typedError(ErrStaleRevision, "recover compiled planning boundary", errors.New("task and run are not recovery-required"))
		}
		var valid int
		if err := transaction.sql.QueryRowContext(ctx, `SELECT count(*) FROM planning_graphs graph
			JOIN planning_frontier_revisions frontier ON frontier.graph_id=graph.id AND frontier.revision=graph.current_revision
			WHERE graph.id=? AND graph.task_id=? AND graph.run_id=? AND graph.state='compiled' AND graph.current_revision=?
			AND (frontier.compiled_plan_sha256 IS NOT NULL OR EXISTS (
				SELECT 1 FROM planning_frontier_compilations compilation
				WHERE compilation.graph_id=frontier.graph_id AND compilation.frontier_revision=frontier.revision))
			AND EXISTS (SELECT 1 FROM planning_phase_reviews review JOIN planning_phase_review_seals seal ON seal.review_id=review.id
				WHERE review.graph_id=graph.id AND review.frontier_revision=graph.current_revision AND review.status='cleared')`, input.GraphID, input.TaskID, input.RunID, input.FrontierRevision).Scan(&valid); err != nil {
			return err
		}
		if valid != 1 {
			return typedError(ErrConflict, "recover compiled planning boundary", errors.New("exact compiled boundary is not recoverable"))
		}
		runResult, err := transaction.sql.ExecContext(ctx, `UPDATE runs SET state='paused',updated_at_unix_micros=?,revision=revision+1 WHERE id=? AND task_id=? AND state='recovery-required' AND revision=?`, micros, input.RunID, input.TaskID, input.ExpectedRunRevision)
		if err != nil {
			return err
		}
		if err = requireControlAffected(runResult, "pause recovered compiled run"); err != nil {
			return err
		}
		taskResult, err := transaction.sql.ExecContext(ctx, `UPDATE tasks SET state='paused',pause_reason=?,invalidation_reason=NULL,updated_at_unix_micros=?,revision=revision+1 WHERE id=? AND state='recovery-required' AND revision=?`, domain.PauseReasonRecoveryUncertain, micros, input.TaskID, input.ExpectedTaskRevision)
		if err != nil {
			return err
		}
		return requireControlAffected(taskResult, "pause recovered compiled task")
	}})
}

func (repositories *Repositories) RecoverSealedVerificationBoundary(ctx context.Context, input RecoverSealedVerificationBoundary) (TaskControlSnapshot, error) {
	if input.EventID.IsZero() || input.TaskID.IsZero() || input.RunID.IsZero() || strings.TrimSpace(input.GraphID) == "" || input.FrontierRevision == 0 {
		return TaskControlSnapshot{}, errors.New("sealed verification recovery identities are required")
	}
	payload := mustControlJSON(map[string]any{"graph_id": input.GraphID, "frontier_revision": input.FrontierRevision, "reason_redacted": input.ReasonRedacted})
	return repositories.mutateTaskControl(ctx, controlMutation{eventID: input.EventID, taskID: input.TaskID, runID: input.RunID, expectedTaskRevision: input.ExpectedTaskRevision, expectedRunRevision: input.ExpectedRunRevision, eventType: "task.sealed-verification-boundary-recovered", payloadJSON: payload, idempotencyKey: input.IdempotencyKey, apply: func(ctx context.Context, transaction *Transaction, current TaskControlSnapshot, micros int64) error {
		if current.TaskState != domain.TaskStateRecoveryRequired || current.RunState != domain.RunStateRecoveryRequired {
			return typedError(ErrStaleRevision, "recover sealed verification boundary", errors.New("task and run are not recovery-required"))
		}
		var valid int
		if err := transaction.sql.QueryRowContext(ctx, `SELECT count(*) FROM planning_graphs graph
			JOIN planning_frontier_revisions frontier ON frontier.graph_id=graph.id AND frontier.revision=graph.current_revision
			WHERE graph.id=? AND graph.task_id=? AND graph.run_id=? AND graph.state='planning' AND graph.current_revision=?
			AND EXISTS (SELECT 1 FROM planning_frontier_revisions prior JOIN planning_phase_reviews review ON review.graph_id=prior.graph_id AND review.frontier_revision=prior.revision JOIN planning_phase_review_seals seal ON seal.review_id=review.id WHERE prior.graph_id=graph.id AND prior.revision=graph.current_revision-1 AND review.status='cleared')
			AND NOT EXISTS (SELECT 1 FROM planning_phase_turns live WHERE live.graph_id=graph.id AND live.state IN ('dispatched','responded'))`, input.GraphID, input.TaskID, input.RunID, input.FrontierRevision).Scan(&valid); err != nil {
			return err
		}
		if valid != 1 {
			return typedError(ErrConflict, "recover sealed verification boundary", errors.New("exact promoted boundary is not recoverable"))
		}
		runResult, err := transaction.sql.ExecContext(ctx, `UPDATE runs SET state='paused',updated_at_unix_micros=?,revision=revision+1 WHERE id=? AND task_id=? AND state='recovery-required' AND revision=?`, micros, input.RunID, input.TaskID, input.ExpectedRunRevision)
		if err != nil {
			return err
		}
		if err = requireControlAffected(runResult, "pause recovered verification run"); err != nil {
			return err
		}
		taskResult, err := transaction.sql.ExecContext(ctx, `UPDATE tasks SET state='paused',pause_reason=?,invalidation_reason=NULL,updated_at_unix_micros=?,revision=revision+1 WHERE id=? AND state='recovery-required' AND revision=?`, domain.PauseReasonRecoveryUncertain, micros, input.TaskID, input.ExpectedTaskRevision)
		if err != nil {
			return err
		}
		return requireControlAffected(taskResult, "pause recovered verification task")
	}})
}

func (repositories *Repositories) RecoverReviewedPlanningBoundary(
	ctx context.Context,
	input RecoverReviewedPlanningBoundary,
) (TaskControlSnapshot, error) {
	if input.EventID.IsZero() || input.TaskID.IsZero() || input.RunID.IsZero() ||
		strings.TrimSpace(input.GraphID) == "" || input.FrontierRevision == 0 ||
		strings.TrimSpace(input.PhaseTurnID) == "" || strings.TrimSpace(input.PhaseReviewID) == "" {
		return TaskControlSnapshot{}, errors.New("reviewed planning recovery identities are required")
	}
	if err := validateControlText("reviewed planning recovery reason", input.ReasonRedacted, 2048); err != nil {
		return TaskControlSnapshot{}, err
	}
	payload := mustControlJSON(map[string]any{
		"graph_id": input.GraphID, "frontier_revision": input.FrontierRevision,
		"phase_turn_id": input.PhaseTurnID, "phase_review_id": input.PhaseReviewID,
		"reason_redacted": input.ReasonRedacted,
	})
	return repositories.mutateTaskControl(ctx, controlMutation{
		eventID: input.EventID, taskID: input.TaskID, runID: input.RunID,
		expectedTaskRevision: input.ExpectedTaskRevision,
		expectedRunRevision:  input.ExpectedRunRevision,
		eventType:            "task.planning-review-boundary-recovered", payloadJSON: payload,
		idempotencyKey: input.IdempotencyKey,
		apply: func(ctx context.Context, transaction *Transaction, current TaskControlSnapshot, micros int64) error {
			if current.TaskState != domain.TaskStateRecoveryRequired || current.RunState != domain.RunStateRecoveryRequired {
				return typedError(ErrStaleRevision, "recover reviewed planning boundary", errors.New("task and run are not recovery-required"))
			}
			var valid int
			if err := transaction.sql.QueryRowContext(ctx, `SELECT count(*)
				FROM planning_graphs graph
				JOIN planning_phase_turns turn ON turn.graph_id = graph.id
				JOIN planning_phase_reviews review ON review.graph_id = graph.id
				 AND review.phase_turn_id = turn.id AND review.frontier_revision = turn.accepted_revision
				JOIN planning_phase_review_seals seal ON seal.review_id = review.id
				WHERE graph.id = ? AND graph.task_id = ? AND graph.run_id = ?
				 AND graph.state = 'planning' AND graph.current_revision = ?
				 AND turn.id = ? AND turn.state = 'accepted' AND turn.accepted_revision = ?
				 AND review.id = ? AND review.status IN ('cleared','blocked')
				 AND ((review.status='cleared' AND seal.finding_count=0 AND NOT EXISTS
				   (SELECT 1 FROM planning_hostile_reviews finding WHERE finding.phase_review_id=review.id AND finding.blocks_successors=1))
				  OR (review.status='blocked' AND seal.finding_count>0 AND EXISTS
				   (SELECT 1 FROM planning_hostile_reviews finding WHERE finding.phase_review_id=review.id AND finding.disposition='confirmed' AND finding.blocks_successors=1)))
				 AND NOT EXISTS (SELECT 1 FROM planning_phase_turns live
				   WHERE live.graph_id = graph.id AND live.state IN ('dispatched','responded')
				   AND NOT EXISTS (SELECT 1 FROM repair_planning_turn_bindings binding
				     JOIN repair_group_attempts attempt ON attempt.id=binding.attempt_id
				     WHERE binding.turn_id=live.id AND attempt.state IN ('retryable','failed','consumed')))`,
				input.GraphID, input.TaskID, input.RunID, input.FrontierRevision,
				input.PhaseTurnID, input.FrontierRevision, input.PhaseReviewID).Scan(&valid); err != nil {
				return classify("verify reviewed planning recovery boundary", err)
			}
			if valid != 1 {
				return typedError(ErrConflict, "recover reviewed planning boundary", errors.New("exact sealed planning boundary is not recoverable"))
			}
			runResult, err := transaction.sql.ExecContext(ctx, `UPDATE runs
				SET state = 'paused', updated_at_unix_micros = ?, revision = revision + 1
				WHERE id = ? AND task_id = ? AND state = 'recovery-required' AND revision = ?`,
				micros, input.RunID, input.TaskID, input.ExpectedRunRevision)
			if err != nil {
				return repositoryWriteError("pause recovered planning run", err)
			}
			if err := requireControlAffected(runResult, "pause recovered planning run"); err != nil {
				return err
			}
			taskResult, err := transaction.sql.ExecContext(ctx, `UPDATE tasks
				SET state = 'paused', pause_reason = ?, invalidation_reason = NULL,
				 updated_at_unix_micros = ?, revision = revision + 1
				WHERE id = ? AND state = 'recovery-required' AND revision = ?`,
				domain.PauseReasonRecoveryUncertain, micros, input.TaskID, input.ExpectedTaskRevision)
			if err != nil {
				return repositoryWriteError("pause recovered planning task", err)
			}
			return requireControlAffected(taskResult, "pause recovered planning task")
		},
	})
}

func (repositories *Repositories) RecoverCanonicalPlanningRepairBoundary(ctx context.Context, input RecoverCanonicalPlanningRepairBoundary) (TaskControlSnapshot, error) {
	if input.EventID.IsZero() || input.TaskID.IsZero() || input.RunID.IsZero() || input.ProjectID.IsZero() || input.EpochID.IsZero() || strings.TrimSpace(input.GraphID) == "" || input.FrontierRevision == 0 {
		return TaskControlSnapshot{}, errors.New("canonical planning repair recovery identities are required")
	}
	if err := validateControlText("canonical planning repair recovery reason", input.ReasonRedacted, 2048); err != nil {
		return TaskControlSnapshot{}, err
	}
	payload := mustControlJSON(map[string]any{"epoch_id": input.EpochID, "graph_id": input.GraphID, "frontier_revision": input.FrontierRevision, "reason_redacted": input.ReasonRedacted})
	return repositories.mutateTaskControl(ctx, controlMutation{eventID: input.EventID, taskID: input.TaskID, runID: input.RunID, expectedTaskRevision: input.ExpectedTaskRevision, expectedRunRevision: input.ExpectedRunRevision, eventType: "task.canonical-planning-repair-boundary-recovered", payloadJSON: payload, idempotencyKey: input.IdempotencyKey, apply: func(ctx context.Context, transaction *Transaction, current TaskControlSnapshot, micros int64) error {
		if current.TaskState != domain.TaskStateRecoveryRequired || current.RunState != domain.RunStateRecoveryRequired {
			return typedError(ErrStaleRevision, "recover canonical planning repair boundary", errors.New("task and run are not recovery-required"))
		}
		var valid int
		if err := transaction.sql.QueryRowContext(ctx, `SELECT count(*) FROM repair_epochs epoch
			JOIN planning_graphs graph ON graph.id=epoch.graph_id AND graph.current_revision=epoch.frontier_revision
			JOIN repair_project_authority_heads authority ON authority.project_id=epoch.project_id AND authority.authority_sha256=epoch.authority_manifest_sha256
			WHERE epoch.id=? AND epoch.project_id=? AND epoch.task_id=? AND epoch.run_id=? AND epoch.graph_id=? AND epoch.frontier_revision=?
			AND epoch.state IN ('epoch-open','reviewing','patching','validating','promotable') AND graph.state='planning'
			AND NOT EXISTS (
			  SELECT 1 FROM repair_group_attempts attempt
			  JOIN repair_groups repair_group ON repair_group.id=attempt.group_id
			  JOIN repair_planning_turn_bindings binding ON binding.attempt_id=attempt.id
			  LEFT JOIN planning_phase_turns turn ON turn.id=binding.turn_id
			  WHERE repair_group.epoch_id=epoch.id AND attempt.state IN ('running','result-persisted')
			    AND (turn.id IS NULL OR turn.graph_id<>epoch.graph_id OR turn.state NOT IN ('dispatched','responded'))
			)`, input.EpochID, input.ProjectID, input.TaskID, input.RunID, input.GraphID, input.FrontierRevision).Scan(&valid); err != nil {
			return classify("verify canonical planning repair recovery boundary", err)
		}
		if valid != 1 {
			return typedError(ErrConflict, "recover canonical planning repair boundary", errors.New("exact canonical repair epoch is not recoverable"))
		}
		runResult, err := transaction.sql.ExecContext(ctx, `UPDATE runs SET state='paused',updated_at_unix_micros=?,revision=revision+1 WHERE id=? AND task_id=? AND state='recovery-required' AND revision=?`, micros, input.RunID, input.TaskID, input.ExpectedRunRevision)
		if err != nil {
			return repositoryWriteError("pause recovered canonical repair run", err)
		}
		if err := requireControlAffected(runResult, "pause recovered canonical repair run"); err != nil {
			return err
		}
		taskResult, err := transaction.sql.ExecContext(ctx, `UPDATE tasks SET state='paused',pause_reason=?,invalidation_reason=NULL,updated_at_unix_micros=?,revision=revision+1 WHERE id=? AND state='recovery-required' AND revision=?`, domain.PauseReasonRecoveryUncertain, micros, input.TaskID, input.ExpectedTaskRevision)
		if err != nil {
			return repositoryWriteError("pause recovered canonical repair task", err)
		}
		return requireControlAffected(taskResult, "pause recovered canonical repair task")
	}})
}

// RecoverAwaitingPlanningReviewBoundary restores an accepted execution plan
// that is waiting for its independent hostile review. It is a planning
// checkpoint, not a stopped coding attempt, so no worktree checkpoint exists.
func (repositories *Repositories) RecoverAwaitingPlanningReviewBoundary(ctx context.Context, input RecoverAwaitingPlanningReviewBoundary) (TaskControlSnapshot, error) {
	if input.EventID.IsZero() || input.TaskID.IsZero() || input.RunID.IsZero() || strings.TrimSpace(input.GraphID) == "" || input.FrontierRevision == 0 {
		return TaskControlSnapshot{}, errors.New("awaiting planning review recovery identities are required")
	}
	if err := validateControlText("awaiting planning review recovery reason", input.ReasonRedacted, 2048); err != nil {
		return TaskControlSnapshot{}, err
	}
	payload := mustControlJSON(map[string]any{"graph_id": input.GraphID, "frontier_revision": input.FrontierRevision, "reason_redacted": input.ReasonRedacted})
	return repositories.mutateTaskControl(ctx, controlMutation{eventID: input.EventID, taskID: input.TaskID, runID: input.RunID, expectedTaskRevision: input.ExpectedTaskRevision, expectedRunRevision: input.ExpectedRunRevision, eventType: "task.awaiting-planning-review-boundary-recovered", payloadJSON: payload, idempotencyKey: input.IdempotencyKey, apply: func(ctx context.Context, transaction *Transaction, current TaskControlSnapshot, micros int64) error {
		if current.TaskState != domain.TaskStateRecoveryRequired || current.RunState != domain.RunStateRecoveryRequired {
			return typedError(ErrStaleRevision, "recover awaiting planning review boundary", errors.New("task and run are not recovery-required"))
		}
		var valid int
		if err := transaction.sql.QueryRowContext(ctx, `SELECT count(*) FROM planning_graphs graph
			JOIN planning_phase_turns turn ON turn.graph_id=graph.id AND turn.accepted_revision=graph.current_revision
			WHERE graph.id=? AND graph.task_id=? AND graph.run_id=? AND graph.current_revision=? AND graph.state='awaiting-final-review'
			AND turn.phase='execution' AND turn.state='accepted'
			AND NOT EXISTS(SELECT 1 FROM planning_phase_reviews review WHERE review.graph_id=graph.id AND review.frontier_revision=graph.current_revision)
			AND NOT EXISTS(SELECT 1 FROM planning_phase_turns live WHERE live.graph_id=graph.id AND live.state IN ('dispatched','responded')
			  AND NOT EXISTS(SELECT 1 FROM repair_planning_turn_bindings binding JOIN repair_group_attempts attempt ON attempt.id=binding.attempt_id WHERE binding.turn_id=live.id AND attempt.state IN ('retryable','failed','consumed')))`, input.GraphID, input.TaskID, input.RunID, input.FrontierRevision).Scan(&valid); err != nil {
			return classify("verify awaiting planning review recovery boundary", err)
		}
		if valid != 1 {
			return typedError(ErrConflict, "recover awaiting planning review boundary", errors.New("exact awaiting-review boundary is not recoverable"))
		}
		runResult, err := transaction.sql.ExecContext(ctx, `UPDATE runs SET state='paused',updated_at_unix_micros=?,revision=revision+1 WHERE id=? AND task_id=? AND state='recovery-required' AND revision=?`, micros, input.RunID, input.TaskID, input.ExpectedRunRevision)
		if err != nil {
			return repositoryWriteError("pause awaiting-review run", err)
		}
		if err := requireControlAffected(runResult, "pause awaiting-review run"); err != nil {
			return err
		}
		taskResult, err := transaction.sql.ExecContext(ctx, `UPDATE tasks SET state='paused',pause_reason=?,invalidation_reason=NULL,updated_at_unix_micros=?,revision=revision+1 WHERE id=? AND state='recovery-required' AND revision=?`, domain.PauseReasonRecoveryUncertain, micros, input.TaskID, input.ExpectedTaskRevision)
		if err != nil {
			return repositoryWriteError("pause awaiting-review task", err)
		}
		return requireControlAffected(taskResult, "pause awaiting-review task")
	}})
}

// AuthorizeSafeResumeRecovery atomically binds a user recovery decision and
// started attempt to the exact safe-resume assessment, transitions recovery
// state to a paused execution boundary, and appends its durable event.
type AuthorizeSafeResumeRecovery struct {
	EventID              domain.EventID
	TaskID               domain.TaskID
	RunID                domain.RunID
	ExpectedTaskRevision uint64
	ExpectedRunRevision  uint64
	AssessmentID         string
	CheckpointID         domain.CheckpointID
	ReasonRedacted       string
	IdempotencyKey       string
	Decision             RecordRecoveryDecision
	Started              RecordRecoveryAttempt
}

// CommitRecoveryReconciliation atomically records the successful terminal
// recovery attempt, transitions the exact recovery-required task/run to a
// paused boundary, and appends the revision-bound recovery event.
type CommitRecoveryReconciliation struct {
	EventID                domain.EventID
	TaskID                 domain.TaskID
	RunID                  domain.RunID
	ExpectedTaskRevision   uint64
	ExpectedRunRevision    uint64
	AssessmentID           string
	PreviousCheckpointID   domain.CheckpointID
	ReconciledCheckpointID domain.CheckpointID
	ReasonRedacted         string
	IdempotencyKey         string
	TerminalAttemptID      string
	TerminalIdempotencyKey string
}

// RecordTaskResumeBlocked persists why direct resume requires reconciliation
// or a new plan revision while leaving the paused state unchanged.
type RecordTaskResumeBlocked struct {
	EventID              domain.EventID
	TaskID               domain.TaskID
	RunID                domain.RunID
	ExpectedTaskRevision uint64
	ExpectedRunRevision  uint64
	ReasonRedacted       string
	ChangedFiles         []string
	ConflictFiles        []string
	IdempotencyKey       string
}

// MarkTaskControlRecoveryRequired compensates a resume whose worker could not
// be reacquired after the durable resume transition.
type MarkTaskControlRecoveryRequired struct {
	EventID              domain.EventID
	TaskID               domain.TaskID
	RunID                domain.RunID
	ExpectedTaskRevision uint64
	ExpectedRunRevision  uint64
	ReasonRedacted       string
	IdempotencyKey       string
}

// TaskControlOperations is the durable pause, cancel, and resume repository
// boundary.
type TaskControlOperations interface {
	ReadTaskControl(context.Context, domain.TaskID) (TaskControlSnapshot, error)
	RequestTaskPause(context.Context, RequestTaskPause) (TaskControlSnapshot, error)
	CompleteTaskPause(context.Context, CompleteTaskPause) (TaskControlSnapshot, error)
	CancelControlledTask(context.Context, CancelControlledTask) (TaskControlSnapshot, error)
	ResumeControlledTask(context.Context, ResumeControlledTask) (TaskControlSnapshot, error)
	AuthorizeSafeResumeRecovery(context.Context, AuthorizeSafeResumeRecovery) (TaskControlSnapshot, error)
	RecordTaskResumeBlocked(context.Context, RecordTaskResumeBlocked) (TaskEvent, error)
	MarkTaskControlRecoveryRequired(context.Context, MarkTaskControlRecoveryRequired) (TaskControlSnapshot, error)
	ReadTaskControlReplay(context.Context, TaskControlReplayRequest) (TaskControlReplay, error)
}

// ReadTaskControlReplay resolves a completed command by durable event key
// before callers compare a now-stale optimistic revision.
func (repositories *Repositories) ReadTaskControlReplay(
	ctx context.Context,
	input TaskControlReplayRequest,
) (TaskControlReplay, error) {
	if input.TaskID.IsZero() || input.ExpectedTaskRevision == 0 ||
		strings.TrimSpace(input.IdempotencyKey) != input.IdempotencyKey ||
		input.IdempotencyKey == "" {
		return TaskControlReplay{}, errors.New(
			"task control replay identity is invalid",
		)
	}
	var key, eventType string
	switch input.Operation {
	case TaskControlReplayPause:
		key, eventType = input.IdempotencyKey+"/requested",
			"task.pause-requested"
	case TaskControlReplayResume:
		return repositories.readResumeControlReplay(ctx, input)
	case TaskControlReplaySafeResumeRecovery:
		return repositories.readSafeResumeRecoveryReplay(ctx, input)
	case TaskControlReplayCancel:
		key, eventType = input.IdempotencyKey, "task.cancelled"
	default:
		return TaskControlReplay{}, errors.New(
			"task control replay operation is invalid",
		)
	}
	payload, found, err := repositories.readControlReplayEvent(
		ctx, input.TaskID, key, eventType,
	)
	if err != nil || !found {
		return TaskControlReplay{}, err
	}
	if err := validateTaskControlReplayPayload(
		payload,
		input.ExpectedTaskRevision,
		input.ReasonRedacted,
		input.Operation != TaskControlReplayResume,
	); err != nil {
		return TaskControlReplay{}, err
	}
	if input.Operation == TaskControlReplayPause {
		_, completed, err := repositories.readControlReplayEvent(
			ctx,
			input.TaskID,
			input.IdempotencyKey+"/paused",
			"task.paused",
		)
		if err != nil || !completed {
			return TaskControlReplay{}, err
		}
	}
	current, err := repositories.ReadTaskControl(ctx, input.TaskID)
	if err != nil {
		return TaskControlReplay{}, err
	}
	return TaskControlReplay{Found: true, Control: current}, nil
}

func (repositories *Repositories) readSafeResumeRecoveryReplay(
	ctx context.Context,
	input TaskControlReplayRequest,
) (TaskControlReplay, error) {
	payload, found, err := repositories.readControlReplayEvent(
		ctx, input.TaskID, input.IdempotencyKey+"/authorized",
		"task.recovery-safe-resume-authorized",
	)
	if err != nil || !found {
		return TaskControlReplay{}, err
	}
	var value struct {
		TaskRevision   uint64              `json:"task_revision"`
		ReasonRedacted string              `json:"reason_redacted"`
		AssessmentID   string              `json:"assessment_id"`
		CheckpointID   domain.CheckpointID `json:"checkpoint_id"`
	}
	if err := json.Unmarshal([]byte(payload), &value); err != nil ||
		value.TaskRevision != input.ExpectedTaskRevision ||
		value.ReasonRedacted != input.ReasonRedacted ||
		value.AssessmentID == "" || value.CheckpointID.IsZero() {
		return TaskControlReplay{}, typedError(
			ErrConflict, "read safe recovery resume replay",
			errors.New("safe recovery resume idempotency key was reused"),
		)
	}
	attempt, terminalFound, err := findRecoveryAttemptByIdempotency(
		ctx, repositories.database.sql, input.TaskID,
		input.IdempotencyKey+"/terminal",
	)
	if err != nil {
		return TaskControlReplay{}, err
	}
	if !terminalFound {
		return TaskControlReplay{}, typedError(
			ErrConflict, "read safe recovery resume replay",
			errors.New("safe recovery resume outcome is not yet durable"),
		)
	}
	if attempt.Outcome != RecoveryAttemptSucceeded ||
		attempt.AssessmentID != value.AssessmentID ||
		attempt.CheckpointID == nil || *attempt.CheckpointID != value.CheckpointID {
		return TaskControlReplay{}, typedError(
			ErrConflict, "read safe recovery resume replay",
			errors.New("safe recovery resume previously did not succeed"),
		)
	}
	current, err := repositories.ReadTaskControl(ctx, input.TaskID)
	if err != nil {
		return TaskControlReplay{}, err
	}
	checkpointID := value.CheckpointID
	return TaskControlReplay{
		Found: true, Control: current, AssessmentID: value.AssessmentID,
		CheckpointID: &checkpointID,
	}, nil
}

func (repositories *Repositories) readResumeControlReplay(
	ctx context.Context,
	input TaskControlReplayRequest,
) (TaskControlReplay, error) {
	for _, candidate := range []struct {
		suffix  string
		kind    string
		blocked bool
	}{
		{suffix: "/resumed", kind: "task.resumed"},
		{suffix: "/blocked", kind: "task.resume-blocked", blocked: true},
	} {
		payload, found, err := repositories.readControlReplayEvent(
			ctx,
			input.TaskID,
			input.IdempotencyKey+candidate.suffix,
			candidate.kind,
		)
		if err != nil {
			return TaskControlReplay{}, err
		}
		if !found {
			continue
		}
		if err := validateTaskControlReplayPayload(
			payload,
			input.ExpectedTaskRevision,
			"",
			false,
		); err != nil {
			return TaskControlReplay{}, err
		}
		current, err := repositories.ReadTaskControl(ctx, input.TaskID)
		if err != nil {
			return TaskControlReplay{}, err
		}
		return TaskControlReplay{
			Found: true, Blocked: candidate.blocked, Control: current,
		}, nil
	}
	return TaskControlReplay{}, nil
}

func (repositories *Repositories) readControlReplayEvent(
	ctx context.Context,
	taskID domain.TaskID,
	key string,
	eventType string,
) (string, bool, error) {
	var payload, observedType string
	err := repositories.database.sql.QueryRowContext(
		ctx,
		`SELECT event_type, payload_json
		   FROM task_events
		  WHERE task_id = ? AND idempotency_key = ?`,
		taskID,
		key,
	).Scan(&observedType, &payload)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, classify("read task control replay", err)
	}
	if observedType != eventType {
		return "", false, typedError(
			ErrConflict,
			"read task control replay",
			errors.New("task control idempotency key was reused"),
		)
	}
	return payload, true, nil
}

func validateTaskControlReplayPayload(
	payload string,
	expectedTaskRevision uint64,
	reason string,
	checkReason bool,
) error {
	var value struct {
		TaskRevision   uint64 `json:"task_revision"`
		ReasonRedacted string `json:"reason_redacted"`
	}
	if err := json.Unmarshal([]byte(payload), &value); err != nil {
		return typedError(
			ErrCorrupt,
			"read task control replay",
			errors.New("task control event payload is invalid"),
		)
	}
	if value.TaskRevision != expectedTaskRevision ||
		(checkReason && value.ReasonRedacted != reason) {
		return typedError(
			ErrConflict,
			"read task control replay",
			errors.New("task control idempotency key was reused"),
		)
	}
	return nil
}

func (repositories *Repositories) ReadTaskControl(
	ctx context.Context,
	taskID domain.TaskID,
) (TaskControlSnapshot, error) {
	if taskID.IsZero() {
		return TaskControlSnapshot{}, errors.New("task control task is required")
	}
	return scanTaskControl(repositories.database.sql.QueryRowContext(
		ctx,
		`SELECT task.id, run.id, task.state, run.state,
		        task.revision, run.revision, run.attempt,
		        task.pause_reason, task.cancellation_reason,
		        task.updated_at_unix_micros
		   FROM tasks AS task
		   JOIN runs AS run ON run.task_id = task.id
		  WHERE task.id = ?
		  ORDER BY run.attempt DESC
		  LIMIT 1`,
		taskID,
	), "read task control")
}

func (repositories *Repositories) RequestTaskPause(
	ctx context.Context,
	input RequestTaskPause,
) (TaskControlSnapshot, error) {
	if err := validatePauseRequest(input); err != nil {
		return TaskControlSnapshot{}, err
	}
	payload := mustControlJSON(map[string]any{
		"reason": input.Reason, "reason_redacted": input.ReasonRedacted,
		"task_revision": input.ExpectedTaskRevision,
		"run_revision":  input.ExpectedRunRevision,
	})
	return repositories.mutateTaskControl(
		ctx,
		controlMutation{
			eventID: input.EventID, taskID: input.TaskID, runID: input.RunID,
			expectedTaskRevision: input.ExpectedTaskRevision,
			expectedRunRevision:  input.ExpectedRunRevision,
			eventType:            "task.pause-requested", payloadJSON: payload,
			idempotencyKey: input.IdempotencyKey,
			apply: func(
				ctx context.Context,
				transaction *Transaction,
				_ TaskControlSnapshot,
				micros int64,
			) error {
				result, err := transaction.sql.ExecContext(
					ctx,
					`UPDATE runs
					    SET state = 'pausing', updated_at_unix_micros = ?,
					        revision = revision + 1
					  WHERE id = ? AND task_id = ? AND revision = ?
					    AND state IN ('running','validating')`,
					micros, input.RunID, input.TaskID,
					input.ExpectedRunRevision,
				)
				if err != nil {
					return repositoryWriteError("request task pause", err)
				}
				return requireControlAffected(result, "request task pause")
			},
		},
	)
}

func (repositories *Repositories) CompleteTaskPause(
	ctx context.Context,
	input CompleteTaskPause,
) (TaskControlSnapshot, error) {
	if err := validateCompletePause(input); err != nil {
		return TaskControlSnapshot{}, err
	}
	payload := mustControlJSON(map[string]any{
		"reason": input.Reason, "reason_redacted": input.ReasonRedacted,
		"checkpoint_id": input.CheckpointID,
	})
	return repositories.mutateTaskControl(
		ctx,
		controlMutation{
			eventID: input.EventID, taskID: input.TaskID, runID: input.RunID,
			expectedTaskRevision: input.ExpectedTaskRevision,
			expectedRunRevision:  input.ExpectedRunRevision,
			eventType:            "task.paused", payloadJSON: payload,
			idempotencyKey: input.IdempotencyKey,
			apply: func(
				ctx context.Context,
				transaction *Transaction,
				current TaskControlSnapshot,
				micros int64,
			) error {
				if current.RunState != domain.RunStatePausing {
					return typedError(
						ErrStaleRevision, "complete task pause",
						errors.New("run is not pause-requested"),
					)
				}
				runResult, err := transaction.sql.ExecContext(
					ctx,
					`UPDATE runs
					    SET state = 'paused', updated_at_unix_micros = ?,
					        revision = revision + 1
					  WHERE id = ? AND task_id = ? AND revision = ?
					    AND state = 'pausing'`,
					micros, input.RunID, input.TaskID,
					input.ExpectedRunRevision,
				)
				if err != nil {
					return repositoryWriteError("complete paused run", err)
				}
				if err := requireControlAffected(
					runResult, "complete paused run",
				); err != nil {
					return err
				}
				taskResult, err := transaction.sql.ExecContext(
					ctx,
					`UPDATE tasks
					    SET state = 'paused', pause_reason = ?,
					        updated_at_unix_micros = ?, revision = revision + 1
					  WHERE id = ? AND revision = ?
					    AND state IN ('running','validating')`,
					input.Reason, micros, input.TaskID,
					input.ExpectedTaskRevision,
				)
				if err != nil {
					return repositoryWriteError("complete paused task", err)
				}
				return requireControlAffected(taskResult, "complete paused task")
			},
		},
	)
}

func (repositories *Repositories) CancelControlledTask(
	ctx context.Context,
	input CancelControlledTask,
) (TaskControlSnapshot, error) {
	if err := validateCancelTask(input); err != nil {
		return TaskControlSnapshot{}, err
	}
	payload := mustControlJSON(map[string]any{
		"reason": input.Reason, "reason_redacted": input.ReasonRedacted,
		"task_revision": input.ExpectedTaskRevision,
		"run_revision":  input.ExpectedRunRevision,
	})
	return repositories.mutateTaskControl(
		ctx,
		controlMutation{
			eventID: input.EventID, taskID: input.TaskID, runID: input.RunID,
			expectedTaskRevision: input.ExpectedTaskRevision,
			expectedRunRevision:  input.ExpectedRunRevision,
			eventType:            "task.cancelled", payloadJSON: payload,
			idempotencyKey: input.IdempotencyKey,
			apply: func(
				ctx context.Context,
				transaction *Transaction,
				_ TaskControlSnapshot,
				micros int64,
			) error {
				runResult, err := transaction.sql.ExecContext(
					ctx,
					`UPDATE runs
					    SET state = 'cancelled', updated_at_unix_micros = ?,
					        revision = revision + 1
					  WHERE id = ? AND task_id = ? AND revision = ?
					    AND state NOT IN ('completed','failed','cancelled')`,
					micros, input.RunID, input.TaskID,
					input.ExpectedRunRevision,
				)
				if err != nil {
					return repositoryWriteError("cancel controlled run", err)
				}
				if err := requireControlAffected(
					runResult, "cancel controlled run",
				); err != nil {
					return err
				}
				taskResult, err := transaction.sql.ExecContext(
					ctx,
					`UPDATE tasks
					    SET state = 'cancelled', cancellation_reason = ?,
					        updated_at_unix_micros = ?, revision = revision + 1
					  WHERE id = ? AND revision = ?
					    AND state NOT IN (
					      'completed','cancelled','rolled-back'
					    )`,
					input.Reason, micros, input.TaskID,
					input.ExpectedTaskRevision,
				)
				if err != nil {
					return repositoryWriteError("cancel controlled task", err)
				}
				return requireControlAffected(taskResult, "cancel controlled task")
			},
		},
	)
}

func (repositories *Repositories) ResumeControlledTask(
	ctx context.Context,
	input ResumeControlledTask,
) (TaskControlSnapshot, error) {
	if err := validateResumeTask(input); err != nil {
		return TaskControlSnapshot{}, err
	}
	payload := mustControlJSON(map[string]any{
		"non_overlapping_files": input.NonOverlappingFiles,
		"task_revision":         input.ExpectedTaskRevision,
		"run_revision":          input.ExpectedRunRevision,
	})
	return repositories.mutateTaskControl(
		ctx,
		controlMutation{
			eventID: input.EventID, taskID: input.TaskID, runID: input.RunID,
			expectedTaskRevision: input.ExpectedTaskRevision,
			expectedRunRevision:  input.ExpectedRunRevision,
			eventType:            "task.resumed", payloadJSON: payload,
			idempotencyKey: input.IdempotencyKey,
			apply: func(
				ctx context.Context,
				transaction *Transaction,
				current TaskControlSnapshot,
				micros int64,
			) error {
				if current.TaskState != domain.TaskStatePaused ||
					current.RunState != domain.RunStatePaused {
					return typedError(
						ErrStaleRevision, "resume controlled task",
						errors.New("task and run are not paused"),
					)
				}
				runResult, err := transaction.sql.ExecContext(
					ctx,
					`UPDATE runs
					    SET state = 'starting', updated_at_unix_micros = ?,
					        revision = revision + 1
					  WHERE id = ? AND task_id = ? AND revision = ?
					    AND state = 'paused'`,
					micros, input.RunID, input.TaskID,
					input.ExpectedRunRevision,
				)
				if err != nil {
					return repositoryWriteError("resume controlled run", err)
				}
				if err := requireControlAffected(
					runResult, "resume controlled run",
				); err != nil {
					return err
				}
				taskResult, err := transaction.sql.ExecContext(
					ctx,
					`UPDATE tasks
					    SET state = 'running', pause_reason = NULL,
					        updated_at_unix_micros = ?, revision = revision + 1
					  WHERE id = ? AND revision = ? AND state = 'paused'`,
					micros, input.TaskID, input.ExpectedTaskRevision,
				)
				if err != nil {
					return repositoryWriteError("resume controlled task", err)
				}
				return requireControlAffected(taskResult, "resume controlled task")
			},
		},
	)
}

// CommitRecoveryReconciliation never reports success unless the new
// checkpoint, terminal attempt, state transition, and ordered task event all
// commit in the same SQLite transaction.
func (repositories *Repositories) CommitRecoveryReconciliation(
	ctx context.Context,
	input CommitRecoveryReconciliation,
) (TaskControlSnapshot, error) {
	if input.EventID.IsZero() || input.TaskID.IsZero() || input.RunID.IsZero() ||
		input.PreviousCheckpointID.IsZero() || input.ReconciledCheckpointID.IsZero() {
		return TaskControlSnapshot{}, errors.New("recovery reconciliation identities are required")
	}
	for label, value := range map[string]string{
		"recovery reconciliation assessment":       input.AssessmentID,
		"recovery reconciliation reason":           input.ReasonRedacted,
		"recovery reconciliation idempotency key":  input.IdempotencyKey,
		"recovery reconciliation terminal attempt": input.TerminalAttemptID,
		"recovery reconciliation terminal key":     input.TerminalIdempotencyKey,
	} {
		if err := validateControlText(label, value, 2048); err != nil {
			return TaskControlSnapshot{}, err
		}
	}
	previous := input.PreviousCheckpointID
	terminal := RecordRecoveryAttempt{
		ID: input.TerminalAttemptID, AssessmentID: input.AssessmentID,
		TaskID: input.TaskID, RunID: input.RunID, CheckpointID: &previous,
		Action: RecoveryActionReconcile, Outcome: RecoveryAttemptSucceeded,
		ReasonRedacted: input.ReasonRedacted,
		IdempotencyKey: input.TerminalIdempotencyKey,
	}
	if err := validateRecordRecoveryAttempt(terminal); err != nil {
		return TaskControlSnapshot{}, err
	}
	payload := mustControlJSON(map[string]any{
		"assessment_id":            input.AssessmentID,
		"previous_checkpoint_id":   input.PreviousCheckpointID,
		"reconciled_checkpoint_id": input.ReconciledCheckpointID,
		"reason_redacted":          input.ReasonRedacted,
		"task_revision":            input.ExpectedTaskRevision,
		"run_revision":             input.ExpectedRunRevision,
	})
	return repositories.mutateTaskControl(ctx, controlMutation{
		eventID: input.EventID, taskID: input.TaskID, runID: input.RunID,
		expectedTaskRevision: input.ExpectedTaskRevision,
		expectedRunRevision:  input.ExpectedRunRevision,
		eventType:            "task.recovery-reconciled", payloadJSON: payload,
		idempotencyKey: input.IdempotencyKey,
		apply: func(
			ctx context.Context,
			transaction *Transaction,
			current TaskControlSnapshot,
			micros int64,
		) error {
			if current.TaskState != domain.TaskStateRecoveryRequired ||
				current.RunState != domain.RunStateRecoveryRequired {
				return typedError(
					ErrStaleRevision, "commit recovery reconciliation",
					errors.New("task and run are not recovery-required"),
				)
			}
			if err := verifyRecoveryCheckpointBinding(
				ctx, transaction.sql, input.TaskID, input.RunID,
				&input.ReconciledCheckpointID,
			); err != nil {
				return err
			}
			if err := verifyRecoveryAssessmentBinding(
				ctx, transaction.sql, input.AssessmentID, input.TaskID,
				input.RunID, &previous,
			); err != nil {
				return err
			}
			var decisionCount int
			if err := transaction.sql.QueryRowContext(
				ctx,
				`SELECT count(*) FROM checkpoint_recovery_decisions
				 WHERE assessment_id = ? AND task_id = ? AND run_id = ?
				   AND checkpoint_id = ? AND actor = 'user' AND action = 'reconcile'`,
				input.AssessmentID, input.TaskID, input.RunID,
				input.PreviousCheckpointID,
			).Scan(&decisionCount); err != nil {
				return classify("verify recovery reconciliation authority", err)
			}
			if decisionCount != 1 {
				return typedError(
					ErrConstraint, "verify recovery reconciliation authority",
					errors.New("durable reconcile decision is missing"),
				)
			}
			existing, found, err := findRecoveryAttemptByIdempotency(
				ctx, transaction.sql, input.TaskID, input.TerminalIdempotencyKey,
			)
			if err != nil {
				return err
			}
			if found {
				if !sameRecoveryAttempt(existing, recoveryAttemptRecord(terminal, micros)) {
					return typedError(ErrConflict, "commit recovery reconciliation", errors.New("terminal attempt identity was reused"))
				}
			} else if err := insertRecoveryAttempt(ctx, transaction.sql, terminal, micros); err != nil {
				return err
			}
			runResult, err := transaction.sql.ExecContext(
				ctx,
				`UPDATE runs SET state = 'paused', updated_at_unix_micros = ?, revision = revision + 1
				 WHERE id = ? AND task_id = ? AND revision = ? AND state = 'recovery-required'`,
				micros, input.RunID, input.TaskID, input.ExpectedRunRevision,
			)
			if err != nil {
				return repositoryWriteError("pause reconciled run", err)
			}
			if err := requireControlAffected(runResult, "pause reconciled run"); err != nil {
				return err
			}
			taskResult, err := transaction.sql.ExecContext(
				ctx,
				`UPDATE tasks SET state = 'paused', pause_reason = ?, invalidation_reason = NULL,
				 updated_at_unix_micros = ?, revision = revision + 1
				 WHERE id = ? AND revision = ? AND state = 'recovery-required'`,
				domain.PauseReasonRecoveryUncertain, micros,
				input.TaskID, input.ExpectedTaskRevision,
			)
			if err != nil {
				return repositoryWriteError("pause reconciled task", err)
			}
			return requireControlAffected(taskResult, "pause reconciled task")
		},
	})
}

// AuthorizeSafeResumeRecovery commits the authority boundary before the
// coordinator reacquires a worker. Its event is also the durable replay key
// for a response lost after a later successful terminal attempt.
func (repositories *Repositories) AuthorizeSafeResumeRecovery(
	ctx context.Context,
	input AuthorizeSafeResumeRecovery,
) (TaskControlSnapshot, error) {
	if input.EventID.IsZero() || input.TaskID.IsZero() || input.RunID.IsZero() ||
		input.CheckpointID.IsZero() || input.AssessmentID == "" {
		return TaskControlSnapshot{}, errors.New("safe recovery resume identities are required")
	}
	if input.Decision.Action != RecoveryActionResume ||
		input.Started.Action != RecoveryActionResume ||
		input.Started.Outcome != RecoveryAttemptStarted ||
		input.Decision.AssessmentID != input.AssessmentID ||
		input.Started.AssessmentID != input.AssessmentID ||
		input.Decision.TaskID != input.TaskID || input.Started.TaskID != input.TaskID ||
		input.Decision.RunID != input.RunID || input.Started.RunID != input.RunID ||
		input.Decision.CheckpointID == nil || input.Started.CheckpointID == nil ||
		*input.Decision.CheckpointID != input.CheckpointID ||
		*input.Started.CheckpointID != input.CheckpointID {
		return TaskControlSnapshot{}, errors.New("safe recovery resume authority is inconsistent")
	}
	if err := validateRecordRecoveryDecision(input.Decision); err != nil {
		return TaskControlSnapshot{}, err
	}
	if err := validateRecordRecoveryAttempt(input.Started); err != nil {
		return TaskControlSnapshot{}, err
	}
	if err := validateControlText("safe recovery resume reason", input.ReasonRedacted, 2048); err != nil {
		return TaskControlSnapshot{}, err
	}
	payload := mustControlJSON(map[string]any{
		"assessment_id":   input.AssessmentID,
		"checkpoint_id":   input.CheckpointID,
		"reason_redacted": input.ReasonRedacted,
		"task_revision":   input.ExpectedTaskRevision,
		"run_revision":    input.ExpectedRunRevision,
	})
	return repositories.mutateTaskControl(ctx, controlMutation{
		eventID: input.EventID, taskID: input.TaskID, runID: input.RunID,
		expectedTaskRevision: input.ExpectedTaskRevision,
		expectedRunRevision:  input.ExpectedRunRevision,
		eventType:            "task.recovery-safe-resume-authorized", payloadJSON: payload,
		idempotencyKey: input.IdempotencyKey + "/authorized",
		apply: func(
			ctx context.Context,
			transaction *Transaction,
			current TaskControlSnapshot,
			micros int64,
		) error {
			if current.TaskState != domain.TaskStateRecoveryRequired ||
				current.RunState != domain.RunStateRecoveryRequired {
				return typedError(ErrStaleRevision, "authorize safe recovery resume", errors.New("task and run are not recovery-required"))
			}
			assessment, err := scanRecoveryAssessment(transaction.sql.QueryRowContext(
				ctx,
				`SELECT id, task_id, run_id, checkpoint_id, classification,
				        findings_redacted_json, divergences_redacted_json,
				        observation_sha256, patch_available, patch_locator,
				        patch_path, idempotency_key, created_at_unix_micros
				 FROM checkpoint_recovery_assessments WHERE id = ?`,
				input.AssessmentID,
			))
			if err != nil {
				return err
			}
			if assessment.TaskID != input.TaskID || assessment.RunID != input.RunID ||
				assessment.CheckpointID == nil || *assessment.CheckpointID != input.CheckpointID ||
				assessment.Classification != RecoveryClassificationSafeResume {
				return typedError(ErrConflict, "authorize safe recovery resume", errors.New("assessment is not the exact safe-resume assessment"))
			}
			decisionRecord := recoveryDecisionRecord(input.Decision, micros)
			existingDecision, decisionFound, err := findRecoveryDecisionByIdempotency(
				ctx, transaction.sql, input.TaskID, input.Decision.IdempotencyKey,
			)
			if err != nil {
				return err
			}
			startedRecord := recoveryAttemptRecord(input.Started, micros)
			existingStarted, startedFound, err := findRecoveryAttemptByIdempotency(
				ctx, transaction.sql, input.TaskID, input.Started.IdempotencyKey,
			)
			if err != nil {
				return err
			}
			if decisionFound || startedFound {
				if !decisionFound || !startedFound ||
					!sameRecoveryDecision(existingDecision, decisionRecord) ||
					!sameRecoveryAttempt(existingStarted, startedRecord) {
					return typedError(ErrConflict, "authorize safe recovery resume", errors.New("safe recovery resume identity was reused"))
				}
			} else {
				if err := insertRecoveryDecision(ctx, transaction.sql, input.Decision, micros); err != nil {
					return err
				}
				if err := insertRecoveryAttempt(ctx, transaction.sql, input.Started, micros); err != nil {
					return err
				}
			}
			runResult, err := transaction.sql.ExecContext(
				ctx,
				`UPDATE runs SET state = 'paused', updated_at_unix_micros = ?, revision = revision + 1
				 WHERE id = ? AND task_id = ? AND revision = ? AND state = 'recovery-required'`,
				micros, input.RunID, input.TaskID, input.ExpectedRunRevision,
			)
			if err != nil {
				return repositoryWriteError("authorize safe recovery run", err)
			}
			if err := requireControlAffected(runResult, "authorize safe recovery run"); err != nil {
				return err
			}
			taskResult, err := transaction.sql.ExecContext(
				ctx,
				`UPDATE tasks SET state = 'paused', pause_reason = ?, invalidation_reason = NULL,
				 updated_at_unix_micros = ?, revision = revision + 1
				 WHERE id = ? AND revision = ? AND state = 'recovery-required'`,
				domain.PauseReasonRecoveryUncertain, micros, input.TaskID, input.ExpectedTaskRevision,
			)
			if err != nil {
				return repositoryWriteError("authorize safe recovery task", err)
			}
			return requireControlAffected(taskResult, "authorize safe recovery task")
		},
	})
}

func (repositories *Repositories) RecordTaskResumeBlocked(
	ctx context.Context,
	input RecordTaskResumeBlocked,
) (TaskEvent, error) {
	if input.EventID.IsZero() || input.TaskID.IsZero() ||
		input.RunID.IsZero() {
		return TaskEvent{}, errors.New(
			"resume-blocked task, run, and event are required",
		)
	}
	if err := validateControlText(
		"resume-blocked reason", input.ReasonRedacted, 2048,
	); err != nil {
		return TaskEvent{}, err
	}
	if !normalizedControlPaths(input.ChangedFiles, 256) ||
		!normalizedControlPaths(input.ConflictFiles, 256) {
		return TaskEvent{}, errors.New(
			"resume-blocked changed files are not canonical",
		)
	}
	payload := mustControlJSON(map[string]any{
		"reason_redacted": input.ReasonRedacted,
		"changed_files":   input.ChangedFiles,
		"conflict_files":  input.ConflictFiles,
		"task_revision":   input.ExpectedTaskRevision,
		"run_revision":    input.ExpectedRunRevision,
	})
	return repositories.AppendTaskEvent(ctx, AppendTaskEvent{
		ID: input.EventID, TaskID: input.TaskID, RunID: &input.RunID,
		EventType: "task.resume-blocked", PayloadJSON: payload,
		IdempotencyKey: input.IdempotencyKey,
	})
}

func (repositories *Repositories) MarkTaskControlRecoveryRequired(
	ctx context.Context,
	input MarkTaskControlRecoveryRequired,
) (TaskControlSnapshot, error) {
	if input.EventID.IsZero() || input.TaskID.IsZero() ||
		input.RunID.IsZero() {
		return TaskControlSnapshot{}, errors.New(
			"task-control recovery identities are required",
		)
	}
	if err := validateControlText(
		"task-control recovery reason", input.ReasonRedacted, 2048,
	); err != nil {
		return TaskControlSnapshot{}, err
	}
	payload := mustControlJSON(map[string]any{
		"reason_redacted": input.ReasonRedacted,
	})
	return repositories.mutateTaskControl(
		ctx,
		controlMutation{
			eventID: input.EventID, taskID: input.TaskID, runID: input.RunID,
			expectedTaskRevision: input.ExpectedTaskRevision,
			expectedRunRevision:  input.ExpectedRunRevision,
			eventType:            "task.control-recovery-required",
			payloadJSON:          payload, idempotencyKey: input.IdempotencyKey,
			apply: func(
				ctx context.Context,
				transaction *Transaction,
				_ TaskControlSnapshot,
				micros int64,
			) error {
				runResult, err := transaction.sql.ExecContext(
					ctx,
					`UPDATE runs
					    SET state = 'recovery-required',
					        updated_at_unix_micros = ?,
					        revision = revision + 1
					  WHERE id = ? AND task_id = ? AND revision = ?
					    AND state NOT IN (
					      'completed','failed','cancelled','recovery-required'
					    )`,
					micros, input.RunID, input.TaskID,
					input.ExpectedRunRevision,
				)
				if err != nil {
					return repositoryWriteError(
						"mark control run recovery required", err,
					)
				}
				if err := requireControlAffected(
					runResult, "mark control run recovery required",
				); err != nil {
					return err
				}
				taskResult, err := transaction.sql.ExecContext(
					ctx,
					`UPDATE tasks
					    SET state = 'recovery-required',
					        invalidation_reason = ?,
					        updated_at_unix_micros = ?,
					        revision = revision + 1
					  WHERE id = ? AND revision = ?
					    AND state NOT IN (
					      'completed','cancelled','rolled-back',
					      'recovery-required'
					    )`,
					input.ReasonRedacted, micros, input.TaskID,
					input.ExpectedTaskRevision,
				)
				if err != nil {
					return repositoryWriteError(
						"mark control task recovery required", err,
					)
				}
				return requireControlAffected(
					taskResult, "mark control task recovery required",
				)
			},
		},
	)
}

type controlMutation struct {
	eventID              domain.EventID
	taskID               domain.TaskID
	runID                domain.RunID
	expectedTaskRevision uint64
	expectedRunRevision  uint64
	eventType            string
	payloadJSON          string
	idempotencyKey       string
	apply                func(
		context.Context,
		*Transaction,
		TaskControlSnapshot,
		int64,
	) error
}

func (repositories *Repositories) mutateTaskControl(
	ctx context.Context,
	mutation controlMutation,
) (TaskControlSnapshot, error) {
	if err := validateControlText(
		"task control idempotency key", mutation.idempotencyKey, 255,
	); err != nil {
		return TaskControlSnapshot{}, err
	}
	var snapshot TaskControlSnapshot
	err := repositories.database.RunInTransaction(
		ctx,
		func(transaction *Transaction) error {
			existing, found, err := findTaskEventByIdempotency(
				ctx, transaction, mutation.taskID,
				mutation.idempotencyKey,
			)
			if err != nil {
				return err
			}
			if found {
				if existing.EventType != mutation.eventType ||
					existing.PayloadJSON != mutation.payloadJSON ||
					existing.RunID == nil ||
					*existing.RunID != mutation.runID {
					return typedError(
						ErrConflict, "retry task control",
						errors.New(
							"idempotency key belongs to another control",
						),
					)
				}
				snapshot, err = scanTaskControl(
					transaction.sql.QueryRowContext(
						ctx,
						taskControlSelect+
							` WHERE task.id = ? AND run.id = ?`,
						mutation.taskID, mutation.runID,
					),
					"read idempotent task control",
				)
				return err
			}
			current, err := scanTaskControl(
				transaction.sql.QueryRowContext(
					ctx,
					taskControlSelect+
						` WHERE task.id = ? AND run.id = ?`,
					mutation.taskID, mutation.runID,
				),
				"read task control for mutation",
			)
			if err != nil {
				return err
			}
			if current.TaskRevision != mutation.expectedTaskRevision ||
				current.RunRevision != mutation.expectedRunRevision {
				return typedError(
					ErrStaleRevision, "mutate task control",
					errors.New("task or run revision changed"),
				)
			}
			now, micros := repositories.timestamp()
			if err := mutation.apply(
				ctx, transaction, current, micros,
			); err != nil {
				return err
			}
			if _, err := appendTaskEventTransaction(
				ctx,
				transaction,
				AppendTaskEvent{
					ID: mutation.eventID, TaskID: mutation.taskID,
					RunID: &mutation.runID, EventType: mutation.eventType,
					PayloadJSON:    mutation.payloadJSON,
					IdempotencyKey: mutation.idempotencyKey,
				},
				now,
				micros,
			); err != nil {
				return err
			}
			snapshot, err = scanTaskControl(
				transaction.sql.QueryRowContext(
					ctx,
					taskControlSelect+
						` WHERE task.id = ? AND run.id = ?`,
					mutation.taskID, mutation.runID,
				),
				"read mutated task control",
			)
			return err
		},
	)
	return snapshot, err
}

const taskControlSelect = `SELECT task.id, run.id, task.state, run.state,
       task.revision, run.revision, run.attempt,
       task.pause_reason, task.cancellation_reason,
       task.updated_at_unix_micros
  FROM tasks AS task
  JOIN runs AS run ON run.task_id = task.id`

func scanTaskControl(
	row rowScanner,
	operation string,
) (TaskControlSnapshot, error) {
	var (
		value              TaskControlSnapshot
		pauseReason        sql.NullString
		cancellationReason sql.NullString
		updatedMicros      int64
	)
	if err := row.Scan(
		&value.TaskID, &value.RunID,
		&value.TaskState, &value.RunState,
		&value.TaskRevision, &value.RunRevision, &value.RunAttempt,
		&pauseReason, &cancellationReason, &updatedMicros,
	); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return TaskControlSnapshot{},
				typedError(ErrNotFound, operation, err)
		}
		return TaskControlSnapshot{}, classify(operation, err)
	}
	if pauseReason.Valid {
		value.PauseReason = domain.PauseReason(pauseReason.String)
	}
	if cancellationReason.Valid {
		value.CancellationReason =
			domain.CancellationReason(cancellationReason.String)
	}
	value.UpdatedAt = repositoryTime(updatedMicros)
	value.Disposition = taskControlDisposition(value)
	return value, nil
}

func taskControlDisposition(
	value TaskControlSnapshot,
) TaskControlDisposition {
	switch {
	case value.TaskState == domain.TaskStateCancelled ||
		value.RunState == domain.RunStateCancelled:
		return TaskControlCancelled
	case value.TaskState == domain.TaskStateRecoveryRequired ||
		value.RunState == domain.RunStateRecoveryRequired:
		return TaskControlRecovery
	case value.RunState == domain.RunStatePausing:
		return TaskControlPauseRequested
	case value.TaskState == domain.TaskStatePaused ||
		value.RunState == domain.RunStatePaused:
		return TaskControlPaused
	default:
		return TaskControlActive
	}
}

func validatePauseRequest(input RequestTaskPause) error {
	if input.EventID.IsZero() || input.TaskID.IsZero() ||
		input.RunID.IsZero() || !input.Reason.IsValid() {
		return errors.New("pause request identities and reason are required")
	}
	if err := validateControlText(
		"pause reason", input.ReasonRedacted, 2048,
	); err != nil {
		return err
	}
	return validateControlText(
		"pause idempotency key", input.IdempotencyKey, 255,
	)
}

func validateCompletePause(input CompleteTaskPause) error {
	if err := validatePauseRequest(RequestTaskPause{
		EventID: input.EventID, TaskID: input.TaskID, RunID: input.RunID,
		ExpectedTaskRevision: input.ExpectedTaskRevision,
		ExpectedRunRevision:  input.ExpectedRunRevision,
		Reason:               input.Reason, ReasonRedacted: input.ReasonRedacted,
		IdempotencyKey: input.IdempotencyKey,
	}); err != nil {
		return err
	}
	if input.CheckpointID.IsZero() {
		return errors.New("pause checkpoint is required")
	}
	return nil
}

func validateCancelTask(input CancelControlledTask) error {
	if input.EventID.IsZero() || input.TaskID.IsZero() ||
		input.RunID.IsZero() || !input.Reason.IsValid() {
		return errors.New(
			"cancel request identities and reason are required",
		)
	}
	if err := validateControlText(
		"cancellation reason", input.ReasonRedacted, 2048,
	); err != nil {
		return err
	}
	return validateControlText(
		"cancel idempotency key", input.IdempotencyKey, 255,
	)
}

func validateResumeTask(input ResumeControlledTask) error {
	if input.EventID.IsZero() || input.TaskID.IsZero() ||
		input.RunID.IsZero() {
		return errors.New("resume request identities are required")
	}
	if !normalizedControlPaths(input.NonOverlappingFiles, 256) {
		return errors.New("resume non-overlapping files are not canonical")
	}
	return validateControlText(
		"resume idempotency key", input.IdempotencyKey, 255,
	)
}

func validateControlText(label, value string, maximum int) error {
	if strings.TrimSpace(value) != value || value == "" ||
		len(value) > maximum || strings.ContainsRune(value, 0) {
		return fmt.Errorf("%s is invalid", label)
	}
	return nil
}

func normalizedControlPaths(values []string, maximum int) bool {
	if len(values) > maximum {
		return false
	}
	previous := ""
	for index, value := range values {
		if value == "" || strings.TrimSpace(value) != value ||
			strings.Contains(value, "\\") ||
			strings.HasPrefix(value, "/") ||
			strings.Contains(value, "/../") ||
			value == ".." || strings.HasPrefix(value, "../") ||
			(index > 0 && value <= previous) {
			return false
		}
		previous = value
	}
	return true
}

func requireControlAffected(
	result sql.Result,
	operation string,
) error {
	affected, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if affected != 1 {
		return typedError(
			ErrStaleRevision, operation,
			errors.New("task control state or revision changed"),
		)
	}
	return nil
}

func mustControlJSON(value any) string {
	encoded, err := json.Marshal(value)
	if err != nil {
		panic(err)
	}
	return string(encoded)
}

var _ TaskControlOperations = (*Repositories)(nil)

// StaleRunningTask is a task left active by a process that is no longer there.
type StaleRunningTask struct {
	TaskID   domain.TaskID
	State    domain.TaskState
	Revision uint64
	// UpdatedAt is when anything last happened to it, which is how staleness is
	// judged.
	UpdatedAt time.Time
}

// ListStaleRunningTasks finds tasks that have been active with nothing
// happening to them for longer than a run plausibly takes.
//
// A crash, a kill, or a database failure mid-transition leaves a task marked
// running with no process behind it. Nothing retries it, nothing reports it,
// and whatever is waiting on it waits forever — the same invisibility a run
// that returns without an ending produces, arrived at from the outside.
//
// Judged on time since the last change rather than on a heartbeat, because that
// is the signal this schema already carries and a heartbeat nobody writes is
// worse than a timestamp everybody does.
func (repositories *Repositories) ListStaleRunningTasks(
	ctx context.Context,
	olderThan time.Duration,
	limit int,
) ([]StaleRunningTask, error) {
	if olderThan <= 0 {
		olderThan = time.Hour
	}
	if limit < 1 || limit > 1000 {
		limit = 100
	}
	cutoff := time.Now().Add(-olderThan).UnixMicro()
	rows, err := repositories.database.sql.QueryContext(ctx,
		`SELECT id, state, revision, updated_at_unix_micros
		   FROM tasks
		  WHERE state IN ('running', 'validating')
		    AND updated_at_unix_micros < ?
		  ORDER BY updated_at_unix_micros
		  LIMIT ?`, cutoff, limit)
	if err != nil {
		return nil, classify("find stale running tasks", err)
	}
	defer func() { _ = rows.Close() }()

	var stale []StaleRunningTask
	for rows.Next() {
		var (
			identifier string
			state      string
			revision   uint64
			updated    int64
		)
		if err := rows.Scan(&identifier, &state, &revision, &updated); err != nil {
			return nil, classify("scan stale running task", err)
		}
		taskID, parseErr := domain.ParseTaskID(identifier)
		if parseErr != nil {
			continue
		}
		stale = append(stale, StaleRunningTask{
			TaskID:    taskID,
			State:     domain.TaskState(state),
			Revision:  revision,
			UpdatedAt: time.UnixMicro(updated),
		})
	}
	if err := rows.Err(); err != nil {
		return nil, classify("read stale running tasks", err)
	}
	return stale, nil
}
