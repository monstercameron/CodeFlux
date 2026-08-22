// R36-SPINE-008 closes the gap PIPE-136's own package doc names but does not
// fill: internal/coordinator/pipe136_base_revision_suite.go can CAPTURE the
// pre-synthesis pipeline.PreChangeSuiteResult, but nothing durably records
// it. Before this file, the only way to answer "what did the base revision's
// suite look like" after a crash was to re-verify the CURRENT worktree
// against the captured value (BaseRevisionResultStillBoundTo) -- which
// legitimately refuses once a crash has left the worktree anywhere other
// than exactly where synthesis started, even though the base revision's
// suite result itself never changed. This file is the seam that persists
// the captured value once, and the seam recovery reads back through instead
// of re-deriving it from a compiled plan or the (possibly mutated) worktree.
//
// Wiring this seam's write side into the actual pre-synthesis call site --
// the point in the run's own attempt loop, immediately before the first
// change is made -- is NOT done here: that call site is inside
// internal/coordinator/agent_execution.go, which is excluded this session
// (another lane is mid-edit; see the fan-out's shared exclusion list). This
// file gives that call site everything it needs to call once wiring is
// unblocked, and gives recovery the read path today.
package coordinator

import (
	"context"
	"errors"
	"fmt"

	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/pipeline"
	"codeflux.dev/codeflux/internal/storage"
)

// ErrNoPreSynthesisAcceptanceOracleBaseline is returned when recovery asks
// for a run's pre-synthesis baseline and none was ever recorded -- every run
// that predates this seam, and every run whose capture call site has not
// been wired yet. It is never papered over with a re-derived substitute.
var ErrNoPreSynthesisAcceptanceOracleBaseline = errors.New(
	"no pre-synthesis acceptance-oracle baseline was recorded for this run")

// PreSynthesisAcceptanceOracleBaselineStore is the narrow storage seam this
// file composes with: it neither knows nor cares how the row got there.
type PreSynthesisAcceptanceOracleBaselineStore interface {
	RecordPreSynthesisAcceptanceOracleBaseline(
		context.Context, storage.RecordPreSynthesisAcceptanceOracleBaseline,
	) (storage.AcceptanceOracleBaseline, error)
	GetPreSynthesisAcceptanceOracleBaseline(
		context.Context, domain.RunID,
	) (storage.AcceptanceOracleBaseline, bool, error)
}

// CaptureAndRecordPreSynthesisAcceptanceOracleBaseline runs PIPE-136's
// capture against worktree at expectedRevision and durably records exactly
// what it observed, bound to requirementRevision, before synthesis makes any
// change.
//
// This is the ONLY place a pre-synthesis baseline may be produced: capture
// happens once, its result is persisted once (RecordPreSynthesisAcceptance
// OracleBaseline enforces "once" itself -- a disagreeing retry is refused),
// and nothing downstream of this call ever re-captures for the same run.
func CaptureAndRecordPreSynthesisAcceptanceOracleBaseline(
	ctx context.Context,
	store PreSynthesisAcceptanceOracleBaselineStore,
	runner verificationStageRunner,
	worktree, expectedRevision string,
	taskID domain.TaskID,
	runID domain.RunID,
	requirementRevision uint64,
) (storage.AcceptanceOracleBaseline, error) {
	if store == nil {
		return storage.AcceptanceOracleBaseline{}, errors.New(
			"pre-synthesis acceptance-oracle baseline store is required")
	}
	suite, err := CaptureBaseRevisionSuiteResult(ctx, worktree, expectedRevision, runner)
	if err != nil {
		return storage.AcceptanceOracleBaseline{}, fmt.Errorf(
			"capture pre-synthesis acceptance-oracle baseline: %w", err)
	}
	return store.RecordPreSynthesisAcceptanceOracleBaseline(
		ctx,
		storage.RecordPreSynthesisAcceptanceOracleBaseline{
			TaskID: taskID, RunID: runID,
			RequirementRevision: requirementRevision, Suite: suite,
		},
	)
}

// RecoveredPreSynthesisAcceptanceOracleSuite returns the exact durably
// recorded pre-synthesis pipeline.PreChangeSuiteResult for a run undergoing
// recovery.
//
// It never calls CaptureBaseRevisionSuiteResult or BaseRevisionResultStillBoundTo,
// and never reads the worktree or a compiled plan: recovery must REUSE the
// evidence captured before synthesis began (R36-SPINE-008), not re-derive it
// from whatever the worktree or a planning.CompiledPlan look like after a
// crash has already let either of them move.
func RecoveredPreSynthesisAcceptanceOracleSuite(
	ctx context.Context,
	store PreSynthesisAcceptanceOracleBaselineStore,
	runID domain.RunID,
) (pipeline.PreChangeSuiteResult, uint64, error) {
	if store == nil {
		return pipeline.PreChangeSuiteResult{}, 0, errors.New(
			"pre-synthesis acceptance-oracle baseline store is required")
	}
	baseline, found, err := store.GetPreSynthesisAcceptanceOracleBaseline(ctx, runID)
	if err != nil {
		return pipeline.PreChangeSuiteResult{}, 0, err
	}
	if !found {
		return pipeline.PreChangeSuiteResult{}, 0, ErrNoPreSynthesisAcceptanceOracleBaseline
	}
	return baseline.Suite, baseline.RequirementRevision, nil
}
