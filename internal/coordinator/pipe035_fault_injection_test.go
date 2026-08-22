package coordinator

import (
	"strings"
	"testing"

	"codeflux.dev/codeflux/internal/pipeline"
)

func soundFaultScenarios() []pipeline.FaultScenarioResult {
	return []pipeline.FaultScenarioResult{
		{Scenario: pipeline.FaultScenarioFullDisk, Reported: true, StateIntact: true, PostCondition: "no half-written event"},
		{Scenario: pipeline.FaultScenarioTimeout, Reported: true, StateIntact: true, PostCondition: "no orphaned lock"},
		{Scenario: pipeline.FaultScenarioPartition, Reported: true, StateIntact: true, PostCondition: "simulated seam", Simulated: true},
		{Scenario: pipeline.FaultScenarioFailingDependency, Reported: true, StateIntact: true, PostCondition: "no torn file"},
	}
}

// TestPIPE035_CheckFaultInjectionMapsOutcomes proves checkFaultInjection
// maps pipeline.EvaluateFaultInjection's own outcomes onto stageOutcome
// correctly, including the case its required input -- an assembled report
// -- has not been supplied, which must report skipped, never broke (an
// unassembled report is not the same as four scenarios that ran and found
// corruption).
func TestPIPE035_CheckFaultInjectionMapsOutcomes(t *testing.T) {
	t.Run("not assembled reports skipped, not held or broken", func(t *testing.T) {
		outcome := checkFaultInjection(pipeline.FaultInjectionReport{}, false)
		if !outcome.Skipped || outcome.Held {
			t.Fatalf("checkFaultInjection(zero, assembled=false) = %+v, want Skipped true, Held false", outcome)
		}
		if !strings.Contains(outcome.Detail, "has not been assembled") {
			t.Fatalf("skip detail %q does not name the missing input", outcome.Detail)
		}
	})

	t.Run("assembled and sound holds", func(t *testing.T) {
		report := pipeline.FaultInjectionReport{Scenarios: soundFaultScenarios()}
		outcome := checkFaultInjection(report, true)
		if outcome.Skipped || !outcome.Held {
			t.Fatalf("checkFaultInjection(sound, assembled=true) = %+v, want Held true", outcome)
		}
	})

	t.Run("assembled and corrupted breaks", func(t *testing.T) {
		scenarios := soundFaultScenarios()
		scenarios[0].StateIntact = false // reported but state torn
		report := pipeline.FaultInjectionReport{Scenarios: scenarios}
		outcome := checkFaultInjection(report, true)
		if outcome.Held || outcome.Skipped {
			t.Fatalf("checkFaultInjection(corrupted, assembled=true) = %+v, want Held false, Skipped false", outcome)
		}
	})

	t.Run("assembled and missing a required scenario breaks", func(t *testing.T) {
		scenarios := soundFaultScenarios()[:3] // drop failing-dependency
		report := pipeline.FaultInjectionReport{Scenarios: scenarios}
		outcome := checkFaultInjection(report, true)
		if outcome.Held || outcome.Skipped {
			t.Fatalf("checkFaultInjection(incomplete, assembled=true) = %+v, want Held false, Skipped false", outcome)
		}
	})
}
