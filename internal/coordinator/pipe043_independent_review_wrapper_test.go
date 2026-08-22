package coordinator

import (
	"strings"
	"testing"

	"codeflux.dev/codeflux/internal/pipeline"
)

func independentReviewer() pipeline.IndependentReviewer {
	return pipeline.IndependentReviewer{
		Lineage: pipeline.IndependentReviewLineageIndependentCritic,
		Basis:   pipeline.IndependentReviewBasisSpecification,
	}
}

// TestPIPE043_CheckIndependentReviewMapsOutcomes proves checkIndependentReview
// maps pipeline.RunIndependentReviewRounds' own outcomes onto stageOutcome
// correctly, including the case its required input -- a real round runner
// -- has not been supplied, which must report skipped, never held.
func TestPIPE043_CheckIndependentReviewMapsOutcomes(t *testing.T) {
	t.Run("no round runner reports skipped, not held", func(t *testing.T) {
		outcome := checkIndependentReview(independentReviewer(), nil)
		if !outcome.Skipped || outcome.Held {
			t.Fatalf("checkIndependentReview(reviewer, nil) = %+v, want Skipped true, Held false", outcome)
		}
		if !strings.Contains(outcome.Detail, "has not been driven") {
			t.Fatalf("skip detail %q does not name the missing input", outcome.Detail)
		}
	})

	t.Run("every finding resolved holds", func(t *testing.T) {
		run := func(round int) (pipeline.IndependentReviewRoundResult, error) {
			if round == 1 {
				return pipeline.IndependentReviewRoundResult{StillOpen: 0, Raised: 2}, nil
			}
			t.Fatalf("round %d ran; the review should have stopped after round 1", round)
			return pipeline.IndependentReviewRoundResult{}, nil
		}
		outcome := checkIndependentReview(independentReviewer(), run)
		if outcome.Skipped || !outcome.Held {
			t.Fatalf("checkIndependentReview(reviewer, all-resolved) = %+v, want Held true", outcome)
		}
	})

	t.Run("no progress breaks", func(t *testing.T) {
		run := func(round int) (pipeline.IndependentReviewRoundResult, error) {
			return pipeline.IndependentReviewRoundResult{StillOpen: 3, Raised: 3}, nil
		}
		outcome := checkIndependentReview(independentReviewer(), run)
		if outcome.Held || outcome.Skipped {
			t.Fatalf("checkIndependentReview(reviewer, no-progress) = %+v, want Held false, Skipped false", outcome)
		}
	})
}
