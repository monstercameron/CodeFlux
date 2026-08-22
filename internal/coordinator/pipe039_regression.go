// Package coordinator: PIPE-039 is the regression stage the flow's own
// produced-file scoping leaves uncovered.
//
// Every gate from contracts through end-to-end is answerable only for what
// this run itself produced or changed (PIPE-111/PIPE-111a) -- a run is
// judged on the declaration it touched, not on the other twenty-nine in the
// same file. That scoping is exactly what makes every one of those gates
// fair, and exactly what leaves this question open: nothing in the flow
// ever asks whether the pre-existing code the run did NOT touch still
// behaves the way it did before the run started. A refactor or a dependency
// bump that silently breaks pre-existing, untouched code passes every
// produced-file-scoped gate in the flow and still ships a regression.
//
// This file answers that question by reusing, rather than rebuilding, the
// two pieces PIPE-136 and PIPE-119 already established:
//
//   - CaptureBaseRevisionSuiteResult (pipe136_base_revision_suite.go)
//     captures a pipeline.PreChangeSuiteResult bound to an exact, clean
//     revision. It is not "base"-specific despite its name: the doc comment
//     on pipeline.PreChangeSuiteResult itself says "the candidate side is
//     the same shape, captured the same way, at the run's own produced
//     revision" -- so this file calls the exact same function a second
//     time, at the produced revision, rather than writing a second capture.
//   - pipeline.JudgePreChangeSuiteUnchanged (pre_change_suite_oracle.go)
//     is the only place "passing unchanged" is stated. This file calls it
//     directly; it does not restate what "unchanged" means a second time.
package coordinator

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"codeflux.dev/codeflux/internal/pipeline"
)

// checkRegression is StageRegression's performer (PIPE-039).
//
// base is the base-revision result, captured once before this run's own
// work began -- by whoever wires this in, since capturing it that early
// requires a call site inside AgentExecution.Run this lane does not own
// (see checks.go's own Unestablished marker on this stage). A zero-value
// base (no revision recorded) is reported honestly as skipped rather than
// as a pass or a failure: there is nothing to compare the produced revision
// against, and inventing a comparison would fabricate a result nobody
// measured.
//
// baseWorktree, when non-empty, names a location that still holds the base
// revision untouched -- a scratch clone kept for the run's duration, not
// this run's own (mutated) worktree. When given, checkRegression re-checks
// BaseRevisionResultStillBoundTo against it before trusting base at all:
// that is PIPE-136's own seam for refusing a captured result nothing has
// re-verified is still what it claims to be, and PIPE-039's regression
// stage is the caller its doc comment names directly. An empty baseWorktree
// skips that re-check rather than refusing outright, because not every
// caller keeps such a clone around; it is a strengthening this stage takes
// when it is offered, not a requirement it imposes.
func checkRegression(
	ctx context.Context, worktree, baseWorktree string, base pipeline.PreChangeSuiteResult,
) stageOutcome {
	return checkRegressionWithRunner(ctx, worktree, baseWorktree, base, directVerificationStageRunner)
}

func checkRegressionWithRunner(
	ctx context.Context, worktree, baseWorktree string, base pipeline.PreChangeSuiteResult,
	runner verificationStageRunner,
) stageOutcome {
	if strings.TrimSpace(base.Revision) == "" {
		return skippedWith(
			"no base-revision suite result was captured for this run "+
				"(PIPE-136); the regression stage has nothing to compare "+
				"the produced revision's suite against",
			map[string]any{"base_available": false})
	}

	if strings.TrimSpace(baseWorktree) != "" {
		if err := BaseRevisionResultStillBoundTo(ctx, baseWorktree, base); err != nil {
			return broke(fmt.Sprintf(
				"the captured base-revision result is no longer trustworthy "+
					"as this run's base-side oracle: %v", err),
				map[string]any{"base_still_bound": false})
		}
	}

	candidateRevision, err := gitHeadRevision(ctx, worktree)
	if err != nil {
		return broke(fmt.Sprintf(
			"resolving the produced revision to capture its suite: %v", err), nil)
	}
	if candidateRevision == base.Revision {
		return skippedWith(fmt.Sprintf(
			"the worktree has not advanced past the base revision %s; "+
				"there is no produced revision yet to regress-test",
			base.Revision),
			map[string]any{"base_revision": base.Revision})
	}
	dirty, err := gitWorktreeDirty(ctx, worktree)
	if err != nil {
		return broke(fmt.Sprintf(
			"checking whether the produced revision is clean: %v", err), nil)
	}
	if dirty {
		return broke(
			"the worktree carries uncommitted change on top of its own "+
				"produced revision; the regression stage compares committed "+
				"revisions only, so this run's own work must be committed first",
			map[string]any{"produced_revision": candidateRevision, "dirty": true})
	}

	candidate, err := CaptureBaseRevisionSuiteResult(ctx, worktree, candidateRevision, runner)
	if err != nil {
		return broke(fmt.Sprintf(
			"capturing the produced revision's suite at %s: %v",
			candidateRevision, err), nil)
	}

	evidence := map[string]any{
		"base_revision":          base.Revision,
		"base_build_failed":      base.BuildFailed,
		"candidate_revision":     candidate.Revision,
		"candidate_build_failed": candidate.BuildFailed,
	}

	judgeErr := pipeline.JudgePreChangeSuiteUnchanged(base, candidate)
	if judgeErr == nil {
		return held(fmt.Sprintf(
			"the pre-existing suite's failing set at the produced revision "+
				"(%s) equals its failing set at the base revision (%s)",
			candidate.Revision, base.Revision), evidence)
	}

	var changed *pipeline.SuiteBehaviourChangedError
	if errors.As(judgeErr, &changed) {
		evidence["newly_failing"] = changed.NewlyFailing
		evidence["newly_passing"] = changed.NewlyPassing
		return stageOutcome{
			Held:     false,
			Detail:   changed.Error(),
			Cause:    "regression",
			Evidence: evidence,
		}
	}
	return broke(fmt.Sprintf("regression oracle could not compare: %v", judgeErr), evidence)
}
