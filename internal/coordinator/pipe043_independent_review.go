package coordinator

import (
	"codeflux.dev/codeflux/internal/pipeline"
)

// checkIndependentReview is stage 65's (independent-review, PIPE-043)
// coordinator performer.
//
// pipeline.RunIndependentReviewRounds is real and directly tested (see
// pipe043_independent_review_test.go's own TestPIPE043_* suite in this
// package, which composes its lineage vocabulary with internal/storage's
// and proves, by reflection, that neither it nor anything reachable through
// pipeline.Settings can gate stage 65 off). This wrapper closes the same
// narrow gap the other stage-43-adjacent wrappers above do: the Performer
// named the pipeline-package function itself, which does not resolve
// against internal/coordinator's own declarations.
//
// run being nil, not a bool parameter, is what this wrapper reads as "no
// reviewer round runner has been supplied yet". PIPE-043's own
// TestPIPE043_NoSettingCanDisableIndependentReview asserts that nothing
// reachable from RunIndependentReviewRounds' own signature may accept a
// bool, of any kind, because a bare toggle is exactly the shape a future
// settings field could grow into a switch that skips a required reviewer.
// This wrapper is a different function from the one that test inspects, but
// it exists to call that same function, so it deliberately does not
// introduce the parameter shape PIPE-043 forbids there, even though nothing
// mechanical would catch it here: reviewer.Lineage and run are what this
// wrapper reads, and a nil run function value is a fact about whether a
// caller supplied one, not a knob a caller flips to skip review.
//
// The call site that actually drives a real review of a run's diff against
// its specification round by round remains Unestablished (PIPE-043's own
// checks.go entry): agent_execution.go is reserved for the single wiring
// packet and is not touched here.
func checkIndependentReview(
	reviewer pipeline.IndependentReviewer, run pipeline.IndependentReviewRoundFunc,
) stageOutcome {
	if run == nil {
		return skippedWith(
			"stage 65's independent review has not been driven for this "+
				"run yet: nothing drives an actual review of a run's diff "+
				"against its specification round by round, so there is no "+
				"pipeline.IndependentReviewRoundFunc for "+
				"pipeline.RunIndependentReviewRounds to run",
			map[string]any{"reason": "no independent review round runner was supplied"})
	}
	result, err := pipeline.RunIndependentReviewRounds(reviewer, run)
	if err != nil {
		return broke(
			"independent review could not run: "+err.Error(),
			map[string]any{"error": err.Error()})
	}
	evidence := map[string]any{
		"round_count": len(result.Rounds),
		"stop_reason": string(result.Stop),
	}
	if result.Stop == pipeline.IndependentReviewStopAllResolved {
		return held("every round's findings resolved before the next round began", evidence)
	}
	return broke("independent review stopped without resolving every finding", evidence)
}
