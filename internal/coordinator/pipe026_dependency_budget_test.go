package coordinator

import (
	"strings"
	"testing"

	"codeflux.dev/codeflux/internal/pipeline"
)

// TestPIPE026_CheckDependencyBudgetMapsOutcomes proves checkDependencyBudget
// maps pipeline.NewDependencyBudget's own outcomes onto stageOutcome
// correctly, including the case its required input has not been supplied,
// which must report skipped, never held.
func TestPIPE026_CheckDependencyBudgetMapsOutcomes(t *testing.T) {
	valid := []pipeline.DependencyBudgetEntry{
		{
			Name: "example.com/lib", Admitted: true,
			Pin:           pipeline.DependencyPin{Version: "v1.2.3", Mechanism: "go.sum"},
			Justification: "avoids re-implementing TLS session resumption",
		},
	}
	invalid := []pipeline.DependencyBudgetEntry{
		{Name: "example.com/lib", Admitted: true},
	}

	t.Run("not declared reports skipped, not held", func(t *testing.T) {
		outcome := checkDependencyBudget(nil, false)
		if !outcome.Skipped || outcome.Held {
			t.Fatalf("checkDependencyBudget(nil, declared=false) = %+v, want Skipped true, Held false", outcome)
		}
		if !strings.Contains(outcome.Detail, "has not been derived") {
			t.Fatalf("skip detail %q does not name the missing input", outcome.Detail)
		}
	})

	t.Run("declared and valid holds", func(t *testing.T) {
		outcome := checkDependencyBudget(valid, true)
		if outcome.Skipped || !outcome.Held {
			t.Fatalf("checkDependencyBudget(valid, declared=true) = %+v, want Held true", outcome)
		}
	})

	t.Run("declared and invalid breaks", func(t *testing.T) {
		outcome := checkDependencyBudget(invalid, true)
		if outcome.Held || outcome.Skipped {
			t.Fatalf("checkDependencyBudget(invalid, declared=true) = %+v, want Held false, Skipped false", outcome)
		}
	})
}
