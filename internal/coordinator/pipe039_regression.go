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
//
// Interface (PIPE-163l/PIPE-163j).
//
// Population: the whole pre-existing suite, observed at two revisions and
// reduced to a set of failing test identifiers. Named helpers:
// CaptureBaseRevisionSuiteResult on both sides (never a second capture),
// failingTestsFromGoTestJSON for the identity -- "package.Test" from every
// `go test -json` event whose Action is fail and whose Test field is
// non-empty, so a subtest is its own identity and a package rollup is not an
// identity at all -- and pipeline.JudgePreChangeSuiteUnchanged, the only
// place "unchanged" is stated.
//
// Consumed upstream facts: the pre-synthesis baseline
// (GetPreSynthesisAcceptanceOracleBaseline, read by regressionStageOutcome),
// gitHeadRevision, gitWorktreeDirty, and BaseRevisionResultStillBoundTo when
// a base worktree is offered -- which the live flow never does, passing "".
//
// Produced states: held when the two failing sets are equal; broke with
// Cause "regression" carrying newly_failing and newly_passing; broke for an
// untrustworthy base, an unresolvable or dirty produced revision, or a
// failed capture; skipped when no base was captured, or when the worktree
// has not advanced past it. Evidence (PIPE-164 envelope):
// pre_existing_failing_tests_examined and established_by from the population,
// claims_measured/claims_unmeasured on the held path, and the Extra keys
// base_revision, base_build_failed, candidate_revision,
// candidate_build_failed, newly_failing, newly_passing, base_available,
// base_still_bound, produced_revision, dirty.
//
// Skip-authority shape: deliberately BARE, and it must stay that way. Both
// skips mean the comparison was not performed, not that a population was
// mechanically empty, so the evidence bundle fails closed on them --
// stamping an authority would launder an unperformed comparison into a
// vacuous pass (pinned in pipe163j_interface_test.go).
//
// Adjacent-stage invariants, pinned in pipe163j_audit_tail_test.go: the
// comparison is over SETS, so repairing one pre-existing failure while
// introducing another does not cancel out and is refused by name; and it is
// over the FAILING set only, so the test POPULATION is never observed -- a
// pre-existing test that passed at the base revision and does not exist at
// the produced one leaves no trace on either side.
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
		// STAYS BARE (PIPE-164c). No StageSkip: "nothing captured a base"
		// means nothing looked, which is not one of the two authorities the
		// evidence bundle accepts, and the envelope is not a way to dress it
		// as one. The 163o decision owns whether a third authority should
		// exist; until it lands, this skip fails the bundle closed, as it
		// must.
		return skippedEnvelope(
			"no base-revision suite result was captured for this run "+
				"(PIPE-136); the regression stage has nothing to compare "+
				"the produced revision's suite against",
			pipeline.StageEvidence{
				Extra: map[string]any{"base_available": false},
			})
	}

	if strings.TrimSpace(baseWorktree) != "" {
		if err := BaseRevisionResultStillBoundTo(ctx, baseWorktree, base); err != nil {
			return brokeEnvelope(fmt.Sprintf(
				"the captured base-revision result is no longer trustworthy "+
					"as this run's base-side oracle: %v", err),
				pipeline.StageEvidence{
					Extra: map[string]any{"base_still_bound": false},
				})
		}
	}

	candidateRevision, err := gitHeadRevision(ctx, worktree)
	if err != nil {
		return broke(fmt.Sprintf(
			"resolving the produced revision to capture its suite: %v", err), nil)
	}
	if candidateRevision == base.Revision {
		// Bare for the same reason as above: the comparison was not
		// performed, which is not an empty population.
		return skippedEnvelope(fmt.Sprintf(
			"the worktree has not advanced past the base revision %s; "+
				"there is no produced revision yet to regress-test",
			base.Revision),
			pipeline.StageEvidence{
				Extra: map[string]any{"base_revision": base.Revision},
			})
	}
	dirty, err := gitWorktreeDirty(ctx, worktree)
	if err != nil {
		return broke(fmt.Sprintf(
			"checking whether the produced revision is clean: %v", err), nil)
	}
	if dirty {
		return brokeEnvelope(
			"the worktree carries uncommitted change on top of its own "+
				"produced revision; the regression stage compares committed "+
				"revisions only, so this run's own work must be committed first",
			pipeline.StageEvidence{
				Extra: map[string]any{
					"produced_revision": candidateRevision, "dirty": true,
				},
			})
	}

	candidate, err := CaptureBaseRevisionSuiteResult(ctx, worktree, candidateRevision, runner)
	if err != nil {
		return broke(fmt.Sprintf(
			"capturing the produced revision's suite at %s: %v",
			candidateRevision, err), nil)
	}

	// The population is the base revision's failing set: that is the thing
	// this stage counts and compares. Its EstablishedBy names the capture,
	// so a reader can re-run it.
	envelope := pipeline.StageEvidence{
		Population: &pipeline.StagePopulation{
			Subject:    "pre_existing_failing_tests",
			Examined:   len(base.Failing),
			Derivation: pipeline.DerivationDerived,
			EstablishedBy: "go test -json over the whole suite at the base " +
				"revision, captured before this run's own work began",
		},
		Extra: map[string]any{
			"base_revision":          base.Revision,
			"base_build_failed":      base.BuildFailed,
			"candidate_revision":     candidate.Revision,
			"candidate_build_failed": candidate.BuildFailed,
		},
	}

	judgeErr := pipeline.JudgePreChangeSuiteUnchanged(base, candidate)
	if judgeErr == nil {
		// WHAT THIS VERDICT DOES NOT MEASURE, as data rather than as a
		// sentence in a test's doc comment (PIPE-163j found it; PIPE-164
		// gives it a shape). The oracle compares FAILING SETS. A test that
		// passed at the base revision and no longer exists at the produced
		// one is absent from both sets, so deleting passing tests is
		// invisible to this gate -- and "the pre-existing suite passes
		// unchanged" is exactly the sentence a reader would take to exclude
		// that.
		envelope.Claims = &pipeline.StageClaims{
			Measured: []string{
				"the set of failing tests at the base and produced revisions",
				"the build status at both revisions",
			},
			Unmeasured: []string{
				"the pre-existing test population: a test that passed at the " +
					"base revision and does not exist at the produced one is " +
					"absent from both failing sets and leaves them equal",
			},
		}
		return heldEnvelope(fmt.Sprintf(
			"the pre-existing suite's failing set at the produced revision "+
				"(%s) equals its failing set at the base revision (%s)",
			candidate.Revision, base.Revision), envelope)
	}

	var changed *pipeline.SuiteBehaviourChangedError
	if errors.As(judgeErr, &changed) {
		envelope.Extra["newly_failing"] = changed.NewlyFailing
		envelope.Extra["newly_passing"] = changed.NewlyPassing
		return stageOutcome{
			Held:     false,
			Detail:   changed.Error(),
			Cause:    "regression",
			Evidence: envelope.Flatten(),
		}
	}
	return brokeEnvelope(fmt.Sprintf(
		"regression oracle could not compare: %v", judgeErr), envelope)
}
