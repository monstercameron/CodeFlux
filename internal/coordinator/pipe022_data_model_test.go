package coordinator

import (
	"strings"
	"testing"

	"codeflux.dev/codeflux/internal/pipeline"
)

// TestPIPE022_CheckDataModelMapsOutcomes proves checkDataModel maps
// pipeline.ValidateDataModel's own outcomes onto stageOutcome correctly,
// including the case its required input -- a real, derived
// DataModelDeclaration -- has not been supplied: that must report skipped,
// never held, per this wave's own guard against fabricating a declaration
// to make a stage appear satisfied.
func TestPIPE022_CheckDataModelMapsOutcomes(t *testing.T) {
	validDecl := pipeline.DataModelDeclaration{
		Types: []pipeline.DataModelType{{Name: "OrderID", Kind: "distinct-id"}},
		UnrepresentableStates: []pipeline.UnrepresentableState{
			{Type: "OrderID", Statement: "an OrderID mixed up with a UserID"},
		},
	}
	invalidDecl := pipeline.DataModelDeclaration{
		Types: []pipeline.DataModelType{{Name: "OrderID", Kind: "distinct-id"}},
		// No UnrepresentableStates: ValidateDataModel refuses this with
		// NoUnrepresentableStateError.
	}

	t.Run("not declared reports skipped, not held", func(t *testing.T) {
		outcome := checkDataModel(pipeline.DataModelDeclaration{}, false)
		if !outcome.Skipped || outcome.Held {
			t.Fatalf("checkDataModel(zero value, declared=false) = %+v, want Skipped true, Held false", outcome)
		}
		if !strings.Contains(outcome.Detail, "has not been derived") {
			t.Fatalf("skip detail %q does not name the missing input", outcome.Detail)
		}
	})

	t.Run("declared and valid holds", func(t *testing.T) {
		outcome := checkDataModel(validDecl, true)
		if outcome.Skipped || !outcome.Held {
			t.Fatalf("checkDataModel(valid, declared=true) = %+v, want Held true, Skipped false", outcome)
		}
	})

	t.Run("declared and invalid breaks", func(t *testing.T) {
		outcome := checkDataModel(invalidDecl, true)
		if outcome.Held || outcome.Skipped {
			t.Fatalf("checkDataModel(invalid, declared=true) = %+v, want Held false, Skipped false", outcome)
		}
		if !strings.Contains(outcome.Detail, "refused") {
			t.Fatalf("break detail %q does not say the declaration was refused", outcome.Detail)
		}
	})
}
