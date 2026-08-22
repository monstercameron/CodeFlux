// PIPE-139m closes the gap its own ticket text names: existing task/run
// recovery preserves durable EXECUTION facts, but verifiedCheckpoint
// (verified_checkpoint.go) and the outstanding repair frontier
// (agent_outstanding.go's `outstanding` type, produced by
// (*AgentExecution).outstandingWork) are process-local. A crash between
// attempts loses both, and until this file existed, the only way a restarted
// coordinator could learn what a run still owed was to re-run every
// deterministic check outstandingWork calls -- contracts, coverage,
// mutation, fuzz, adversarial -- from scratch. That IS "repeating planning
// and synthesis" in the ticket's own words, just paid again instead of
// avoided.
//
// This file is the seam: it converts between `outstanding` (this package's
// private type) and internal/storage.SemanticCheckpointFrontierWork (that
// package's exported, JSON-shaped mirror of the same fields), and composes
// the storage repository's Persist/Resume pair the same way
// r36spine008_baseline_persistence.go composes
// RecordPreSynthesisAcceptanceOracleBaseline.
//
// Wiring this seam's write side into the run's own attempt loop -- the point
// after verifiedCheckpoint.capture succeeds and bestOutstanding is updated,
// both inside internal/coordinator/agent_execution.go -- is NOT done here:
// that file is excluded this session (another lane is mid-edit; see the
// fan-out's shared exclusion list). The two blocked call sites are:
//
//  1. Write: immediately after `checkpoint.capture(scope.worktree, reason)`
//     succeeds and `bestOutstanding` is assigned the new verified frontier
//     (agent_execution.go, near the `bestOutstanding = outstanding`
//     assignment in the refinement loop), call
//     PersistVerifiedSemanticCheckpointFrontier with that same checkpoint
//     and bestOutstanding.
//  2. Read: wherever a restarted coordinator currently reconstructs a run's
//     attempt state before resuming its refinement loop, call
//     ResumeOrRecomputeSemanticFrontier in place of an unconditional
//     outstandingWork(...) call, so a durably recorded frontier short-
//     circuits recomputation instead of always paying for it.
//
// This file gives both call sites everything they need once wiring is
// unblocked, and gives a caller that already has a store today (tests, or
// any other reader) the read path now.
package coordinator

import (
	"context"
	"errors"

	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/storage"
)

// ErrNoSemanticCheckpointFrontier is returned when a caller asks to resume a
// run's verified checkpoint and frontier and none was ever recorded -- every
// run that predates this seam, and every run whose write call site has not
// been wired yet. It is never papered over with a re-derived substitute.
var ErrNoSemanticCheckpointFrontier = errors.New(
	"no verified semantic checkpoint frontier was recorded for this run")

// SemanticCheckpointFrontierStore is the narrow storage seam this file
// composes with; it neither knows nor cares how the row got there.
type SemanticCheckpointFrontierStore interface {
	PersistSemanticCheckpointFrontier(
		context.Context, storage.PersistSemanticCheckpointFrontier,
	) (storage.SemanticCheckpointFrontier, error)
	ResumeSemanticCheckpointFrontier(
		context.Context, domain.RunID, storage.SemanticCheckpointBinding,
	) (storage.SemanticCheckpointFrontier, bool, error)
}

// toStorageFrontierWork exports `outstanding`'s private fields as the plain
// primitives internal/storage persists. blockingCategories is not carried
// separately: it is always len(blockingCategoryNames) in outstandingWork's
// own construction, and the storage layer re-derives and enforces that same
// count as its completeness invariant (blocking_category_count), so keeping
// a second copy here would only be a second place for the two to disagree.
func (work outstanding) toStorageFrontierWork() storage.SemanticCheckpointFrontierWork {
	return storage.SemanticCheckpointFrontierWork{
		Gate:                   work.gate,
		Because:                work.because,
		Summary:                work.summary,
		BlockingSummary:        work.blockingSummary,
		BlockingCategoryNames:  append([]string(nil), work.blockingCategoryNames...),
		BlockingCategoryDebt:   copyCategoryDebt(work.blockingCategoryDebt),
		Instruction:            work.instruction,
		PresentedCategoryNames: append([]string(nil), work.presentedCategoryNames...),
		AskedForCases:          work.askedForCases,
		AskedForDocumentation:  work.askedForDocumentation,
		AskedForCoverage:       work.askedForCoverage,
		CoverageFingerprint:    work.coverageFingerprint,
		AskedForAdversarial:    work.askedForAdversarial,
		AskedForMutation:       work.askedForMutation,
		AskedForFuzzTarget:     work.askedForFuzzTarget,
		AskedForFuzzRepair:     work.askedForFuzzRepair,
		AskedForProperty:       work.askedForProperty,
		OwedCases:              work.owedCases,
	}
}

// semanticCheckpointFrontierWorkFromStorage is the inverse conversion. The
// caller (ResumeVerifiedSemanticCheckpointFrontier / storage's own
// ResumeSemanticCheckpointFrontier) has already refused a mismatched or
// truncated snapshot before this runs, so blockingCategories here is always
// exactly len(BlockingCategoryNames) of a frontier already proven complete --
// never a guess and never a value that could silently drop an obligation.
func semanticCheckpointFrontierWorkFromStorage(value storage.SemanticCheckpointFrontierWork) outstanding {
	return outstanding{
		gate:                   value.Gate,
		because:                value.Because,
		summary:                value.Summary,
		blockingSummary:        value.BlockingSummary,
		blockingCategories:     len(value.BlockingCategoryNames),
		blockingCategoryNames:  append([]string(nil), value.BlockingCategoryNames...),
		blockingCategoryDebt:   copyCategoryDebt(value.BlockingCategoryDebt),
		instruction:            value.Instruction,
		presentedCategoryNames: append([]string(nil), value.PresentedCategoryNames...),
		askedForCases:          value.AskedForCases,
		askedForDocumentation:  value.AskedForDocumentation,
		askedForCoverage:       value.AskedForCoverage,
		coverageFingerprint:    value.CoverageFingerprint,
		askedForAdversarial:    value.AskedForAdversarial,
		askedForMutation:       value.AskedForMutation,
		askedForFuzzTarget:     value.AskedForFuzzTarget,
		askedForFuzzRepair:     value.AskedForFuzzRepair,
		askedForProperty:       value.AskedForProperty,
		owedCases:              value.OwedCases,
	}
}

func copyCategoryDebt(debt map[string]int) map[string]int {
	if debt == nil {
		return nil
	}
	copied := make(map[string]int, len(debt))
	for name, count := range debt {
		copied[name] = count
	}
	return copied
}

// PersistVerifiedSemanticCheckpointFrontier durably persists (or advances)
// the run's verified checkpoint together with its complete outstanding
// frontier. checkpoint must have already captured something
// (checkpoint.taken) -- an unverified checkpoint has nothing sound to bind a
// frontier to, mirroring verifiedCheckpoint.restore's own "never taken must
// never be restored" invariant.
func PersistVerifiedSemanticCheckpointFrontier(
	ctx context.Context,
	store SemanticCheckpointFrontierStore,
	runID domain.RunID,
	taskID domain.TaskID,
	requirementRevision uint64,
	graphRevision uint64,
	graphHash string,
	checkpoint *verifiedCheckpoint,
	work outstanding,
	expectedRevision uint64,
) (storage.SemanticCheckpointFrontier, error) {
	if store == nil {
		return storage.SemanticCheckpointFrontier{}, errors.New(
			"semantic checkpoint frontier store is required")
	}
	if checkpoint == nil || !checkpoint.taken {
		return storage.SemanticCheckpointFrontier{}, errors.New(
			"a verified checkpoint must be captured before its frontier can be persisted")
	}
	return store.PersistSemanticCheckpointFrontier(
		ctx,
		storage.PersistSemanticCheckpointFrontier{
			RunID: runID, TaskID: taskID,
			Binding: storage.SemanticCheckpointBinding{
				RequirementRevision: requirementRevision,
				GraphRevision:       graphRevision,
				GraphHash:           graphHash,
				TreeDigest:          checkpoint.digest,
			},
			CheckpointReason: checkpoint.reason,
			Work:             work.toStorageFrontierWork(),
			ExpectedRevision: expectedRevision,
		},
	)
}

// ResumeVerifiedSemanticCheckpointFrontier returns the run's durably
// persisted verified checkpoint and complete outstanding frontier, converted
// back into this package's `outstanding` type, or ErrNoSemanticCheckpointFrontier
// when none was ever recorded. A mismatched binding or a truncated frontier
// propagates the storage layer's own typed error unchanged: this function
// never falls back to a re-derived substitute for either failure.
func ResumeVerifiedSemanticCheckpointFrontier(
	ctx context.Context,
	store SemanticCheckpointFrontierStore,
	runID domain.RunID,
	observed storage.SemanticCheckpointBinding,
) (outstanding, storage.SemanticCheckpointFrontier, error) {
	if store == nil {
		return outstanding{}, storage.SemanticCheckpointFrontier{}, errors.New(
			"semantic checkpoint frontier store is required")
	}
	snapshot, found, err := store.ResumeSemanticCheckpointFrontier(ctx, runID, observed)
	if err != nil {
		return outstanding{}, storage.SemanticCheckpointFrontier{}, err
	}
	if !found {
		return outstanding{}, storage.SemanticCheckpointFrontier{}, ErrNoSemanticCheckpointFrontier
	}
	return semanticCheckpointFrontierWorkFromStorage(snapshot.Work), snapshot, nil
}

// ResumeOrRecomputeSemanticFrontier is the seam call site 2 in this file's
// package doc comment should call in place of an unconditional
// outstandingWork(...) recomputation.
//
// When a durable checkpoint exists and its binding matches the run being
// resumed, this returns the persisted frontier and NEVER calls recompute --
// that is the entire ticket: a restarted coordinator resumes certification
// without repeating planning and synthesis. recompute runs, and its result is
// returned, only when no checkpoint was ever recorded for this run
// (ErrNoSemanticCheckpointFrontier), which is the honest state for every run
// that predates this seam. A mismatched or truncated checkpoint is neither
// silently ignored nor silently recomputed around: its typed error is
// returned to the caller unchanged, never masked by falling through to
// recompute, because resuming against evidence that disagrees with the run,
// or is missing part of itself, is worse than refusing outright.
func ResumeOrRecomputeSemanticFrontier(
	ctx context.Context,
	store SemanticCheckpointFrontierStore,
	runID domain.RunID,
	observed storage.SemanticCheckpointBinding,
	recompute func() (outstanding, error),
) (work outstanding, resumed bool, err error) {
	resumedWork, _, resumeErr := ResumeVerifiedSemanticCheckpointFrontier(ctx, store, runID, observed)
	if resumeErr == nil {
		return resumedWork, true, nil
	}
	if !errors.Is(resumeErr, ErrNoSemanticCheckpointFrontier) {
		return outstanding{}, false, resumeErr
	}
	if recompute == nil {
		return outstanding{}, false, errors.New(
			"no recompute function was supplied for a run with no recorded checkpoint")
	}
	work, err = recompute()
	return work, false, err
}
