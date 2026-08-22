package coordinator

import (
	"strings"
	"testing"

	"codeflux.dev/codeflux/internal/pipeline"
)

// TestPIPE041_CheckCompatibilityMapsOutcomes proves checkCompatibility maps
// pipeline.ValidateCompatibility's own outcomes onto stageOutcome
// correctly, including the case its required input has not been supplied,
// which must report skipped, never held -- distinct from a genuinely empty
// compatibility declaration, which ValidateCompatibility itself accepts as
// a real pass.
func TestPIPE041_CheckCompatibilityMapsOutcomes(t *testing.T) {
	valid := pipeline.CompatibilityDeclaration{
		FieldSurface: []pipeline.FieldSurfaceEntry{
			{Message: "Run", Field: "id", PreviousNumber: 1, CurrentNumber: 1},
		},
	}
	invalid := pipeline.CompatibilityDeclaration{
		FieldSurface: []pipeline.FieldSurfaceEntry{
			{Message: "Run", Field: "id", PreviousNumber: 1, CurrentNumber: 0},
		},
	}

	t.Run("not declared reports skipped, not held", func(t *testing.T) {
		outcome := checkCompatibility(pipeline.CompatibilityDeclaration{}, false)
		if !outcome.Skipped || outcome.Held {
			t.Fatalf("checkCompatibility(zero, declared=false) = %+v, want Skipped true, Held false", outcome)
		}
		if !strings.Contains(outcome.Detail, "has not been derived") {
			t.Fatalf("skip detail %q does not name the missing input", outcome.Detail)
		}
	})

	t.Run("declared and valid holds", func(t *testing.T) {
		outcome := checkCompatibility(valid, true)
		if outcome.Skipped || !outcome.Held {
			t.Fatalf("checkCompatibility(valid, declared=true) = %+v, want Held true", outcome)
		}
	})

	t.Run("declared and invalid breaks", func(t *testing.T) {
		outcome := checkCompatibility(invalid, true)
		if outcome.Held || outcome.Skipped {
			t.Fatalf("checkCompatibility(invalid, declared=true) = %+v, want Held false, Skipped false", outcome)
		}
	})
}
