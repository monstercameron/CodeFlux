package coordinator

import (
	"strings"
	"testing"

	"codeflux.dev/codeflux/internal/pipeline"
)

// TestPIPE024_CheckThreatModelMapsOutcomes proves checkThreatModel maps
// pipeline.NewThreatModel's own outcomes onto stageOutcome correctly,
// including the case its required input has not been supplied, which must
// report skipped, never held.
func TestPIPE024_CheckThreatModelMapsOutcomes(t *testing.T) {
	valid := threatModelDeclaration{
		Boundaries: []pipeline.TrustBoundary{
			{Name: "repo-text", Crosses: "repository text into the prompt", Validates: "resolved and refused on traversal"},
		},
	}
	invalid := threatModelDeclaration{
		Inputs: []pipeline.UntrustedInput{
			{Name: "repo-text", Boundary: "no-such-boundary"},
		},
	}

	t.Run("not declared reports skipped, not held", func(t *testing.T) {
		outcome := checkThreatModel(threatModelDeclaration{}, false)
		if !outcome.Skipped || outcome.Held {
			t.Fatalf("checkThreatModel(zero, declared=false) = %+v, want Skipped true, Held false", outcome)
		}
		if !strings.Contains(outcome.Detail, "has not been derived") {
			t.Fatalf("skip detail %q does not name the missing input", outcome.Detail)
		}
	})

	t.Run("declared and valid holds", func(t *testing.T) {
		outcome := checkThreatModel(valid, true)
		if outcome.Skipped || !outcome.Held {
			t.Fatalf("checkThreatModel(valid, declared=true) = %+v, want Held true", outcome)
		}
	})

	t.Run("declared and invalid breaks", func(t *testing.T) {
		outcome := checkThreatModel(invalid, true)
		if outcome.Held || outcome.Skipped {
			t.Fatalf("checkThreatModel(invalid, declared=true) = %+v, want Held false, Skipped false", outcome)
		}
	})
}
