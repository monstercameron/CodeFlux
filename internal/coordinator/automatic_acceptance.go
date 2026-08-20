// Package coordinator: a run nobody needed to review does not sit waiting for
// a reviewer.
//
// THE STATE AND THE LEDGER DISAGREED. reviewableWorkDeliveryDecision stopped
// putting a person in the path for cheap, fully verified work: it records
// human-acceptance and deliver as `skipped`, meaning no person was required.
// The task, meanwhile, still ended in `awaiting-review` -- a state whose entire
// meaning is that a person's decision is outstanding.
//
// So the record said two contradictory things at once. Rung 14 ended
// `awaiting-review` with a verified candidate, 36 satisfied stages, and an
// acceptance row saying nobody was needed. Anything reading task state saw a
// queue that would never drain; anything reading the ledger saw finished work.
// A ladder driver waiting for a terminal decision waits forever, and a person
// opening the review queue finds items nobody is expected to action.
//
// WHY NOT JUST TRANSITION STRAIGHT TO COMPLETED. Because the state machine
// only admits awaiting-review -> completed (domain/states.go), and it is right
// to: the completion candidate, its diff identity, and its plan revision are
// bound at the awaiting-review boundary, and a jump past it would produce a
// completed task with no recorded decision behind it. The run therefore takes
// the ordinary accept path -- the same one a person takes -- immediately after
// reaching awaiting-review.
//
// WHAT IT MUST NOT DO IS IMPERSONATE ONE. The manual path records
// ActorReference "authenticated-local-user". Writing that here would put a
// person's name on a decision no person made, in the durable review record,
// which is worse than the queue it fixes. The automatic path names itself and
// names the policy that authorised it, so an auditor asking "who accepted
// this" gets an answer that is true.
package coordinator

import (
	"context"
	"fmt"

	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/events"
	"codeflux.dev/codeflux/internal/storage"
)

// automaticAcceptanceActor is what the review record names as the actor. It is
// deliberately not a person and deliberately not the string the manual path
// uses: a reader filtering the review log for automatic decisions must be able
// to find them, and one auditing who signed off must not find a human here.
const automaticAcceptanceActor = "codeflux-automatic-acceptance"

// automaticAcceptanceAuthority names the policy, not the actor. The two are
// separate fields because they answer separate questions -- who did it, and
// under what standing permission.
const automaticAcceptanceAuthority = "DeliveryAuthority.BelowHighValueThreshold"

// acceptCompletedRunWithoutAPerson closes a task whose acceptance gate found
// that no person was required.
//
// Best-effort by construction, and the ordering says why: the work is already
// verified, recorded, and frozen at awaiting-review before this runs. If the
// accept transition fails, the task stays exactly where the previous behaviour
// left it -- awaiting a person -- which is a worse outcome than completion and
// a much better one than a half-applied terminal state. Nothing here is
// allowed to make a finished run look unfinished.
//
// It returns the state the task ended in, so the caller records what actually
// happened rather than what it intended.
func (execution *AgentExecution) acceptCompletedRunWithoutAPerson(
	ctx context.Context,
	scope agentScope,
	taskID domain.TaskID,
	runID domain.RunID,
	reason string,
) domain.TaskState {
	task, err := execution.repositories.GetTask(ctx, taskID)
	if err != nil {
		return domain.TaskStateAwaitingReview
	}
	if task.State == domain.TaskStateCompleted {
		return domain.TaskStateCompleted
	}
	// Only from the boundary the state machine admits. A task that moved
	// elsewhere -- a concurrent review, a rollback, a recovery -- is somebody
	// else's decision now, and overwriting it would be this path claiming an
	// authority it was never given.
	if task.State != domain.TaskStateAwaitingReview {
		return task.State
	}
	candidate, err := execution.repositories.GetLatestCompletionCandidateForTask(ctx, taskID)
	if err != nil {
		return task.State
	}
	runRevision, err := execution.repositories.GetRunRevision(ctx, taskID, candidate.RunID)
	if err != nil {
		return task.State
	}
	eventID, err := domain.NewEventID()
	if err != nil {
		return task.State
	}
	key := agentExecutionKey("automatic-acceptance-",
		runID.String(), fmt.Sprintf("%d", candidate.Revision))
	if _, err := execution.repositories.RecordTaskReviewDecision(
		ctx, storage.RecordTaskReviewDecision{
			TaskID:               taskID,
			RunID:                candidate.RunID,
			PlanRevision:         candidate.PlanRevision,
			CompletionRevision:   candidate.Revision,
			ExpectedTaskRevision: task.Revision,
			ExpectedRunRevision:  runRevision,
			Decision:             storage.TaskReviewAccept,
			ActorReference:       automaticAcceptanceActor,
			AuthorityReference:   automaticAcceptanceAuthority,
			ReasonRedacted:       reason,
			EventID:              eventID,
			EventIdempotencyKey:  key + ":task-state-event",
			IdempotencyKey:       key + ":task-review-decision",
		},
	); err != nil {
		execution.say(ctx, scope, events.KindMessageFinal,
			"No person was required to accept this work, but it could not be "+
				"closed automatically, so it stays awaiting review: "+err.Error())
		return domain.TaskStateAwaitingReview
	}
	// The same episode close the manual accept path performs. Without it an
	// automatically accepted run would never close its episode, and the
	// deterministic fact extractors -- which are gated on acceptance, per §31's
	// rule that a run nobody accepted has established nothing -- would never
	// see the one kind of run that now completes most often.
	closeAcceptedEpisodeAfterAutomaticAcceptance(
		ctx, execution.repositories, taskID, candidate.Revision)
	execution.say(ctx, scope, events.KindMessageFinal,
		"Accepted automatically: "+reason+". No person reviewed it.")
	return domain.TaskStateCompleted
}

// closeAcceptedEpisodeAfterAutomaticAcceptance mirrors the manual path's
// episode close. Its errors are swallowed for the reason that path swallows
// them: a failure to learn from a decision must not make the decision itself
// look like it did not happen.
func closeAcceptedEpisodeAfterAutomaticAcceptance(
	ctx context.Context,
	repositories *storage.Repositories,
	taskID domain.TaskID,
	completionRevision uint64,
) {
	closed := closeReviewDecisionEpisode(ctx, repositories, taskID,
		fmt.Sprintf("completion-revision-%d", completionRevision),
		domain.EpisodeOutcomeAccepted)
	// MEM-006 and MEM-008, exactly as the manual accept path calls it: an
	// unclosed episode is a no-op inside the extractor, so there is nothing to
	// guard here beyond what it already guards.
	ExtractDeterministicFactsAtEpisodeClose(ctx, repositories, closed)
}

// automaticAcceptanceReason states why no person was needed, in the terms the
// gate itself used, so the review record and the ledger row agree word for
// word rather than each paraphrasing the policy.
func automaticAcceptanceReason(spend deliverySpendAuthority) string {
	return fmt.Sprintf(
		"every required gate held and the run charged %d %s in minor units, "+
			"at or below the %d that do not wait for a person",
		spend.ChargedMinorUnits, spend.Currency, HighValueDeliveryMinorUnits)
}
