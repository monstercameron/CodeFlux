package coordinator

import (
	"strings"
	"testing"

	"codeflux.dev/codeflux/internal/pipeline"
)

// TestPIPE023_CheckResourceAndEffectDeclarationMapsOutcomes proves
// checkResourceAndEffectDeclaration maps
// pipeline.DeclareResourcesAndEffects' own outcomes onto stageOutcome
// correctly, including the case its required input has not been supplied,
// which must report skipped, never held.
func TestPIPE023_CheckResourceAndEffectDeclarationMapsOutcomes(t *testing.T) {
	valid := []pipeline.DeclaredResource{
		{Name: "dbHandle", Kind: pipeline.ResourceKindDatabaseTransaction, ReleasePath: "defer tx.Rollback()"},
	}
	invalid := []pipeline.DeclaredResource{
		{Name: "dbHandle", Kind: pipeline.ResourceKindDatabaseTransaction},
	}

	t.Run("not declared reports skipped, not held", func(t *testing.T) {
		outcome := checkResourceAndEffectDeclaration(nil, false)
		if !outcome.Skipped || outcome.Held {
			t.Fatalf("checkResourceAndEffectDeclaration(nil, declared=false) = %+v, want Skipped true, Held false", outcome)
		}
		if !strings.Contains(outcome.Detail, "has not been derived") {
			t.Fatalf("skip detail %q does not name the missing input", outcome.Detail)
		}
	})

	t.Run("declared and valid holds", func(t *testing.T) {
		outcome := checkResourceAndEffectDeclaration(valid, true)
		if outcome.Skipped || !outcome.Held {
			t.Fatalf("checkResourceAndEffectDeclaration(valid, declared=true) = %+v, want Held true", outcome)
		}
	})

	t.Run("declared and invalid breaks", func(t *testing.T) {
		outcome := checkResourceAndEffectDeclaration(invalid, true)
		if outcome.Held || outcome.Skipped {
			t.Fatalf("checkResourceAndEffectDeclaration(invalid, declared=true) = %+v, want Held false, Skipped false", outcome)
		}
	})
}
