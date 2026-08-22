package coordinator

import (
	"strings"
	"testing"

	"codeflux.dev/codeflux/internal/pipeline"
)

// TestPIPE085_CheckDifficultyRatingMapsOutcomes proves checkDifficultyRating
// maps pipeline.RateDifficultyFromContract's own outcome onto stageOutcome
// correctly, including the case its required input has not been supplied,
// which must report skipped, never held.
func TestPIPE085_CheckDifficultyRatingMapsOutcomes(t *testing.T) {
	t.Run("not computed reports skipped, not held", func(t *testing.T) {
		outcome := checkDifficultyRating(pipeline.ContractProperties{}, false)
		if !outcome.Skipped || outcome.Held {
			t.Fatalf("checkDifficultyRating(zero, computed=false) = %+v, want Skipped true, Held false", outcome)
		}
		if !strings.Contains(outcome.Detail, "has not been computed") {
			t.Fatalf("skip detail %q does not name the missing input", outcome.Detail)
		}
	})

	t.Run("computed holds and reports the tier rated", func(t *testing.T) {
		outcome := checkDifficultyRating(
			pipeline.ContractProperties{NonLocalInvariant: "search"}, true)
		if outcome.Skipped || !outcome.Held {
			t.Fatalf("checkDifficultyRating(algorithmic, computed=true) = %+v, want Held true", outcome)
		}
		tier, _ := outcome.Evidence["tier"].(string)
		if strings.TrimSpace(tier) == "" {
			t.Fatalf("evidence carries no tier: %+v", outcome.Evidence)
		}
	})

	t.Run("computed with no branching or invariant still holds at the low tier", func(t *testing.T) {
		outcome := checkDifficultyRating(pipeline.ContractProperties{}, true)
		if outcome.Skipped || !outcome.Held {
			t.Fatalf("checkDifficultyRating(direct, computed=true) = %+v, want Held true", outcome)
		}
	})
}
