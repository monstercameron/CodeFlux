package coordinator

import (
	"fmt"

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
//
// Interface (PIPE-163l/PIPE-163j).
//
// Population: the findings the reviewer raises against the specification,
// accumulated across rounds. Named helpers: the coordinator's own
// independentReviewRounds closure holds the open set, keyed by the
// reviewer's chosen finding ID; pipeline.RunIndependentReviewRounds owns
// when to stop, from the StillOpen counts alone.
//
// Consumed upstream facts: reviewer.Lineage and reviewer.Basis, both
// ASSERTED by the struct literal that constructs the reviewer rather than
// established about the model that ran; the rendered change set
// (independentReviewChangeText); and the settings' planning rung, which
// escalates through the same ladder the implementer used.
//
// Produced states: skipped when no round runner was supplied; broke when
// the reviewer errors or the loop stops without progress; held, separating a
// review that raised NO finding from one that raised findings and closed
// them -- one sentence used to describe both. Evidence (PIPE-164 envelope):
// review_rounds_examined and established_by from the population -- which
// replaced round_count, a writer-local key with no cross-run reader --
// claims_measured/claims_unmeasured carrying the two gaps below as data, and
// the Extra keys stop_reason, rounds (per-round number, still_open, raised),
// findings_raised.
//
// Skip-authority shape: bare, deliberately. "No round runner was supplied"
// is an unwired gate, not an empty population.
//
// Adjacent-stage invariants, pinned in pipe163j_audit_tail_test.go: a
// finding is resolved by the SAME actor that raised it and, through the
// coding loop, the same lineage that wrote the code -- checks.go's own
// honest-gaps note calls this self-adjudication, and neither the round
// result nor the loop's signature has anywhere for a second actor's
// confirmation to live. The verdict carries no independence provenance
// either: no reviewer model, no context-isolation fact, no digest of the
// source read. Both are recorded rather than repaired; the redesign is not
// this ticket's.
func checkIndependentReview(
	reviewer pipeline.IndependentReviewer, run pipeline.IndependentReviewRoundFunc,
) stageOutcome {
	if run == nil {
		// STAYS BARE (PIPE-164c): no round runner is an unwired gate, not an
		// empty population, so it carries no StageSkip and fails the bundle
		// closed.
		return skippedEnvelope(
			"stage 65's independent review has not been driven for this "+
				"run yet: nothing drives an actual review of a run's diff "+
				"against its specification round by round, so there is no "+
				"pipeline.IndependentReviewRoundFunc for "+
				"pipeline.RunIndependentReviewRounds to run",
			pipeline.StageEvidence{
				Extra: map[string]any{
					"reason": "no independent review round runner was supplied",
				},
			})
	}
	result, err := pipeline.RunIndependentReviewRounds(reviewer, run)
	if err != nil {
		return brokeEnvelope(
			"independent review could not run: "+err.Error(),
			pipeline.StageEvidence{Extra: map[string]any{"error": err.Error()}})
	}
	// THE ROUND-BY-ROUND HISTORY IS THE EVIDENCE, NOT ITS LENGTH.
	// IndependentReviewRound's own doc comment says it is kept beside its
	// number "so the full round-by-round history can be reported as evidence
	// rather than collapsed into only the final count", and round_count was
	// exactly that collapse: two reviews that found nothing and that found
	// five blockers and closed them recorded the same number of rounds and
	// nothing else (PIPE-163j).
	rounds := make([]map[string]any, 0, len(result.Rounds))
	raised := 0
	for _, round := range result.Rounds {
		raised += round.Raised
		rounds = append(rounds, map[string]any{
			"round": round.Number, "still_open": round.StillOpen,
			"raised": round.Raised,
		})
	}
	// The rounds are the population: round_count is gone, because
	// review_rounds_examined is the canonical spelling for exactly the number
	// it carried (PIPE-164c; the key had no cross-run reader).
	//
	// WHAT INDEPENDENT REVIEW DOES NOT ESTABLISH, as data. Two gaps the
	// PIPE-163j audit recorded in prose: a finding is resolved by the same
	// actor that raised it, and the reviewer's independence is asserted by
	// the call site's struct literal rather than measured. A row that says
	// "every finding resolved" without them reads as a much stronger result
	// than this stage can support.
	envelope := pipeline.StageEvidence{
		Population: &pipeline.StagePopulation{
			Subject:    "review_rounds",
			Examined:   len(result.Rounds),
			Derivation: pipeline.DerivationDerived,
			EstablishedBy: "pipeline.RunIndependentReviewRounds, one round " +
				"per model turn until every finding resolved or a round " +
				"closed nothing",
		},
		Claims: &pipeline.StageClaims{
			Measured: []string{
				"findings raised against the specification, per round",
				"findings still open at the end of each round",
			},
			Unmeasured: []string{
				"whether a finding's resolution was confirmed by any actor " +
					"other than the reviewer that raised it",
				"the reviewer's independence: no reviewer model, " +
					"context-isolation fact, or source digest is recorded, " +
					"and the lineage is declared by the call site",
			},
		},
		Extra: map[string]any{
			"stop_reason":     string(result.Stop),
			"rounds":          rounds,
			"findings_raised": raised,
		},
	}
	if result.Stop == pipeline.IndependentReviewStopAllResolved {
		// A review that raised nothing and a review that raised findings and
		// closed them are the two most different things this stage can
		// establish, and one sentence described both. Neither claim is
		// weakened here -- they are separated, because "every round's
		// findings resolved" said of a review with no findings is a sentence
		// about work nobody did.
		if raised == 0 {
			return heldEnvelope(fmt.Sprintf(
				"the independent reviewer raised no finding against the "+
					"specification across %d round(s)", len(result.Rounds)),
				envelope)
		}
		return heldEnvelope(fmt.Sprintf(
			"%d finding(s) were raised across %d round(s) and every one was "+
				"resolved before the next round began", raised, len(result.Rounds)),
			envelope)
	}
	return brokeEnvelope(
		"independent review stopped without resolving every finding", envelope)
}
