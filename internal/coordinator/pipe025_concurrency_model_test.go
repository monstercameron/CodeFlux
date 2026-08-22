package coordinator

import (
	"strings"
	"testing"

	"codeflux.dev/codeflux/internal/pipeline"
)

// TestPIPE025_CheckConcurrencyModelMapsOutcomes proves checkConcurrencyModel
// maps pipeline.ValidateConcurrencyModel's own outcomes onto stageOutcome
// correctly, including the case its required input has not been supplied,
// which must report skipped, never held -- distinct from a genuinely
// sequential model with zero units, which ValidateConcurrencyModel itself
// accepts as a real pass.
func TestPIPE025_CheckConcurrencyModelMapsOutcomes(t *testing.T) {
	valid := pipeline.ConcurrencyModel{
		Units:  []pipeline.ConcurrentUnit{{Name: "worker", Description: "processes the queue"}},
		Shared: []pipeline.SharedItem{{Name: "queue", Description: "the work queue"}},
		Ordering: []pipeline.OrderingClaim{
			{Shared: "queue", Requirement: "enqueue happens before dequeue"},
		},
	}
	invalid := pipeline.ConcurrencyModel{
		Shared: []pipeline.SharedItem{{Name: "queue", Description: "the work queue"}},
		// No ordering or atomicity claim naming "queue": refused.
	}

	t.Run("not declared reports skipped, not held", func(t *testing.T) {
		outcome := checkConcurrencyModel(pipeline.ConcurrencyModel{}, false)
		if !outcome.Skipped || outcome.Held {
			t.Fatalf("checkConcurrencyModel(zero, declared=false) = %+v, want Skipped true, Held false", outcome)
		}
		if !strings.Contains(outcome.Detail, "has not been derived") {
			t.Fatalf("skip detail %q does not name the missing input", outcome.Detail)
		}
	})

	t.Run("declared and valid holds", func(t *testing.T) {
		outcome := checkConcurrencyModel(valid, true)
		if outcome.Skipped || !outcome.Held {
			t.Fatalf("checkConcurrencyModel(valid, declared=true) = %+v, want Held true", outcome)
		}
	})

	t.Run("declared and invalid breaks", func(t *testing.T) {
		outcome := checkConcurrencyModel(invalid, true)
		if outcome.Held || outcome.Skipped {
			t.Fatalf("checkConcurrencyModel(invalid, declared=true) = %+v, want Held false, Skipped false", outcome)
		}
	})
}
