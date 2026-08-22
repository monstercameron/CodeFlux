package pipeline

import (
	"strings"
	"testing"
)

// soundReport is a report where all four required scenarios reported their
// fault and held their post-condition -- the fixture every test below
// starts from and deliberately breaks one field of.
func soundReport() FaultInjectionReport {
	return FaultInjectionReport{Scenarios: []FaultScenarioResult{
		{
			Scenario: FaultScenarioFullDisk, Reported: true, StateIntact: true,
			PostCondition: "the faulted append's idempotency key resolves to no row",
		},
		{
			Scenario: FaultScenarioTimeout, Reported: true, StateIntact: true,
			PostCondition: "a transaction started immediately afterward succeeds",
		},
		{
			Scenario: FaultScenarioPartition, Reported: true, StateIntact: true,
			PostCondition: "no external effect was recorded twice", Simulated: true,
			Detail: "no production network boundary is wired; run through the generic ledger",
		},
		{
			Scenario: FaultScenarioFailingDependency, Reported: true, StateIntact: true,
			PostCondition: "the dependency's output file was never created",
		},
	}}
}

// TestPIPE035_AllFourSoundScenariosSatisfy covers the ticket's stated Verify
// clause directly: the stage sits at 57, and all four faults independently
// produce a reported failure with an intact post-condition.
func TestPIPE035_AllFourSoundScenariosSatisfy(t *testing.T) {
	if StageFaultInjection != 57 {
		t.Fatalf("StageFaultInjection = %d, want 57", StageFaultInjection)
	}
	stage, ok := StageByNumber(57)
	if !ok || stage.Name != "fault-injection" {
		t.Fatalf("StageByNumber(57) = %+v, %v; want the fault-injection stage", stage, ok)
	}

	report := soundReport()
	if !report.AllSound() {
		t.Fatalf("AllSound() = false for a report where every scenario is sound: %+v", report)
	}
	state, message := EvaluateFaultInjection(report)
	if state != StateSatisfied {
		t.Fatalf("state = %q, want satisfied: %s", state, message)
	}
	if !strings.Contains(message, "partition") {
		t.Fatalf("message %q does not name the simulated scenario", message)
	}
}

// TestPIPE035_AReportedFaultThatLeavesStateTornFailsAndIsNamed is the
// discrimination proof this ticket's design notes ask for directly: "An
// injected fault that returns a clean error while leaving a truncated file
// on disk has failed this stage, and that is exactly the case worth
// building." A scenario with Reported true and StateIntact false is exactly
// that case, and EvaluateFaultInjection must fail it and name it rather
// than reading it as sound because an error came back.
func TestPIPE035_AReportedFaultThatLeavesStateTornFailsAndIsNamed(t *testing.T) {
	report := soundReport()
	corrupt := report.Scenarios
	for i := range corrupt {
		if corrupt[i].Scenario == FaultScenarioFailingDependency {
			corrupt[i].StateIntact = false
			corrupt[i].PostCondition = "the dependency's output file was torn: contained " +
				"\"PARTIAL-BEFORE-SLEEP\" instead of the complete write"
		}
	}
	report.Scenarios = corrupt

	if report.AllSound() {
		t.Fatal("AllSound() = true for a report carrying a torn-state scenario")
	}
	findings := report.CorruptionFindings()
	if len(findings) != 1 {
		t.Fatalf("CorruptionFindings() = %v, want exactly one finding", findings)
	}
	if !strings.Contains(findings[0], "failing-dependency") ||
		!strings.Contains(findings[0], "torn") {
		t.Fatalf("finding %q does not name the corrupted scenario", findings[0])
	}
	state, message := EvaluateFaultInjection(report)
	if state != StateFailed {
		t.Fatalf("state = %q, want failed for a torn-state scenario", state)
	}
	if !strings.Contains(message, "failing-dependency") {
		t.Fatalf("failure message %q does not name what was corrupted", message)
	}
}

// TestPIPE035_AnUnreportedFaultFails proves the other half of the gate: a
// fault that never surfaced as a failure at all -- Reported false -- is
// also unsound, independent of the StateIntact bit.
func TestPIPE035_AnUnreportedFaultFails(t *testing.T) {
	report := soundReport()
	unreported := report.Scenarios
	for i := range unreported {
		if unreported[i].Scenario == FaultScenarioTimeout {
			unreported[i].Reported = false
			unreported[i].Detail = "the armed point never fired"
		}
	}
	report.Scenarios = unreported

	if report.Scenarios[1].Sound() {
		t.Fatal("Sound() = true for a scenario that never reported")
	}
	state, message := EvaluateFaultInjection(report)
	if state != StateFailed {
		t.Fatalf("state = %q, want failed for an unreported fault", state)
	}
	if !strings.Contains(message, "timeout") {
		t.Fatalf("failure message %q does not name the unreported scenario", message)
	}
}

// TestPIPE035_AMissingScenarioFailsRatherThanVacuouslyPassing covers the
// vacuity guard: a report that never ran one of the four required
// scenarios must not read the same as one that ran all four and found them
// sound, the same PIPE-010/PIPE-011 principle StageSkipAudit's own empty-
// ledger guard already applies.
func TestPIPE035_AMissingScenarioFailsRatherThanVacuouslyPassing(t *testing.T) {
	report := soundReport()
	// Drop the partition scenario entirely, rather than marking it unsound.
	var kept []FaultScenarioResult
	for _, scenario := range report.Scenarios {
		if scenario.Scenario != FaultScenarioPartition {
			kept = append(kept, scenario)
		}
	}
	report.Scenarios = kept

	missing := report.MissingFaultScenarios()
	if len(missing) != 1 || missing[0] != FaultScenarioPartition {
		t.Fatalf("MissingFaultScenarios() = %v, want [partition]", missing)
	}
	if report.AllSound() {
		t.Fatal("AllSound() = true for a report missing a required scenario")
	}
	state, message := EvaluateFaultInjection(report)
	if state != StateFailed {
		t.Fatalf("state = %q, want failed for a report missing a scenario", state)
	}
	if !strings.Contains(message, "partition") {
		t.Fatalf("failure message %q does not name the missing scenario", message)
	}

	// An entirely empty report is the strongest form of the same guard.
	empty := FaultInjectionReport{}
	if empty.AllSound() {
		t.Fatal("AllSound() = true for an entirely empty report")
	}
	if state, _ := EvaluateFaultInjection(empty); state != StateFailed {
		t.Fatalf("empty report state = %q, want failed", state)
	}
}

// TestPIPE035_SimulatedScenariosAreNamedNotHidden proves a simulated
// scenario is visible in the report's own vocabulary rather than being
// indistinguishable from one that reached a real production boundary --
// the honesty requirement the ticket's coordination note states directly:
// "if a given fault can only be simulated at a fake seam, say so plainly in
// the evidence rather than implying production coverage."
func TestPIPE035_SimulatedScenariosAreNamedNotHidden(t *testing.T) {
	report := soundReport()
	simulated := report.SimulatedScenarios()
	if len(simulated) != 1 || simulated[0] != string(FaultScenarioPartition) {
		t.Fatalf("SimulatedScenarios() = %v, want [partition]", simulated)
	}

	// A report with nothing simulated says so too: EvaluateFaultInjection's
	// message must differ so a reader does not have to open the report to
	// tell full production coverage from partial.
	allReal := soundReport()
	for i := range allReal.Scenarios {
		if allReal.Scenarios[i].Scenario == FaultScenarioPartition {
			allReal.Scenarios[i].Simulated = false
		}
	}
	_, allRealMessage := EvaluateFaultInjection(allReal)
	if strings.Contains(allRealMessage, "simulated") {
		t.Fatalf("message %q claims a simulated seam when none is recorded", allRealMessage)
	}
	_, mixedMessage := EvaluateFaultInjection(report)
	if !strings.Contains(mixedMessage, "simulated") {
		t.Fatalf("message %q for a mixed report does not flag the simulated scenario", mixedMessage)
	}
}
