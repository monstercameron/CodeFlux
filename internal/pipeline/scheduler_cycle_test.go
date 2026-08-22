package pipeline

import (
	"context"
	"strings"
	"testing"
)

// PIPE-148e. RunConcurrently documents that a malformed requirements table
// "shows up in the ledger instead of as a stage that silently vanished from the
// results". Vanishing was exactly what a dependency cycle produced: the stages
// were neither ready nor blocked, the loop ran out of work, and they were
// dropped without a Decision.

func satisfyEverything(_ context.Context, _ Number) (State, string, map[string]any) {
	return StateSatisfied, "", nil
}

// TestPIPE148e_ACyclicTableReturnsADecisionForEveryStage is the defect.
func TestPIPE148e_ACyclicTableReturnsADecisionForEveryStage(t *testing.T) {
	// A two-stage cycle, plus one stage that depends on it and one that does
	// not. The independent stage must still run; the other three must all come
	// back with an explicit decision.
	requirements := []Requirement{
		{Stage: StageInstructions, Requires: nil},
		{Stage: StageAtoms, Requires: []Number{StageMolecules}},
		{Stage: StageMolecules, Requires: []Number{StageAtoms}},
		{Stage: StageAssembly, Requires: []Number{StageAtoms}},
	}

	decisions := RunConcurrently(
		context.Background(), requirements, map[Number]ResourceClass{},
		satisfyEverything, ScheduleOptions{},
	)

	if len(decisions) != len(requirements) {
		t.Fatalf("decisions = %d, want one per declared stage (%d); a cyclic stage "+
			"vanished from the results", len(decisions), len(requirements))
	}
	byStage := map[Number]Decision{}
	for _, decision := range decisions {
		byStage[decision.Stage] = decision
	}
	for _, stage := range []Number{StageInstructions, StageAtoms, StageMolecules, StageAssembly} {
		if _, present := byStage[stage]; !present {
			t.Fatalf("stage %d has no decision", stage)
		}
	}
	if byStage[StageInstructions].State != StateSatisfied {
		t.Fatalf("the independent stage did not run: %v", byStage[StageInstructions].State)
	}
	for _, stage := range []Number{StageAtoms, StageMolecules} {
		if got := byStage[stage].State; got != StateBlocked {
			t.Fatalf("cyclic stage %d = %v, want blocked", stage, got)
		}
		if !strings.Contains(byStage[stage].Detail, "never became runnable") {
			t.Fatalf("cyclic stage %d has no explanation: %q", stage, byStage[stage].Detail)
		}
		// The detail names the requirement that was never decided, which is
		// what points at the defect rather than merely reporting it.
		if !strings.Contains(byStage[stage].Detail, "never decided") {
			t.Fatalf("cyclic stage %d does not name the undecided requirement: %q",
				stage, byStage[stage].Detail)
		}
	}
	// A stage depending on the cycle is blocked too, and its blocking
	// propagates through the ordinary path rather than through the sweep.
	if got := byStage[StageAssembly].State; got != StateBlocked {
		t.Fatalf("the dependent stage = %v, want blocked", got)
	}
	// Nothing that could not run is reported measured; a measured decision
	// asserts a check actually executed.
	for _, stage := range []Number{StageAtoms, StageMolecules, StageAssembly} {
		if byStage[stage].Measured {
			t.Fatalf("blocked stage %d claims it was measured", stage)
		}
	}
}

// TestPIPE148e_ASelfCycleIsAlsoDecided. A stage requiring itself is the
// smallest cycle and the one a hand-built table most easily produces.
func TestPIPE148e_ASelfCycleIsAlsoDecided(t *testing.T) {
	decisions := RunConcurrently(
		context.Background(),
		[]Requirement{{Stage: StageAtoms, Requires: []Number{StageAtoms}}},
		map[Number]ResourceClass{}, satisfyEverything, ScheduleOptions{},
	)
	if len(decisions) != 1 {
		t.Fatalf("decisions = %d, want 1", len(decisions))
	}
	if decisions[0].State != StateBlocked {
		t.Fatalf("a self-cycle = %v, want blocked", decisions[0].State)
	}
	if decisions[0].Evidence == nil {
		t.Fatal("the swept decision carries a nil evidence map, which callers dereference")
	}
}

// TestPIPE148e_AWellFormedTableIsUnaffected. The sweep must not change the
// ordinary path: every stage still runs, and none is swept.
func TestPIPE148e_AWellFormedTableIsUnaffected(t *testing.T) {
	requirements := []Requirement{
		{Stage: StageInstructions, Requires: nil},
		{Stage: StageAtoms, Requires: []Number{StageInstructions}},
		{Stage: StageMolecules, Requires: []Number{StageAtoms}},
	}
	decisions := RunConcurrently(
		context.Background(), requirements, map[Number]ResourceClass{},
		satisfyEverything, ScheduleOptions{},
	)
	if len(decisions) != 3 {
		t.Fatalf("decisions = %d, want 3", len(decisions))
	}
	for _, decision := range decisions {
		if decision.State != StateSatisfied {
			t.Fatalf("stage %d = %v in a well-formed table", decision.Stage, decision.State)
		}
		if !decision.Measured {
			t.Fatalf("stage %d ran but is not marked measured", decision.Stage)
		}
	}
}

// TestPIPE148e_PlanWavesCoversEveryRunnableStage is the other half of the
// ticket's verify.
//
// A cyclic stage genuinely cannot appear in a wave -- it never runs -- so the
// claim being checked is that a WELL-FORMED table has every stage in some wave,
// and that a cyclic one does not silently drop the stages that can still run.
func TestPIPE148e_PlanWavesCoversEveryRunnableStage(t *testing.T) {
	wellFormed := []Requirement{
		{Stage: StageInstructions, Requires: nil},
		{Stage: StageAtoms, Requires: []Number{StageInstructions}},
		{Stage: StageMolecules, Requires: []Number{StageAtoms}},
	}
	covered := map[Number]bool{}
	for _, wave := range PlanWaves(wellFormed, map[Number]ResourceClass{}) {
		for _, stage := range wave {
			covered[stage] = true
		}
	}
	for _, requirement := range wellFormed {
		if !covered[requirement.Stage] {
			t.Fatalf("stage %d appears in no wave of a well-formed table", requirement.Stage)
		}
	}

	// With a cycle, the runnable stage is still planned and the cyclic ones are
	// simply absent from the waves -- which is correct, and is why the decision
	// sweep exists to account for them instead.
	cyclic := []Requirement{
		{Stage: StageInstructions, Requires: nil},
		{Stage: StageAtoms, Requires: []Number{StageMolecules}},
		{Stage: StageMolecules, Requires: []Number{StageAtoms}},
	}
	planned := map[Number]bool{}
	for _, wave := range PlanWaves(cyclic, map[Number]ResourceClass{}) {
		for _, stage := range wave {
			planned[stage] = true
		}
	}
	if !planned[StageInstructions] {
		t.Fatal("a cycle elsewhere in the table stopped an independent stage being planned")
	}
	if planned[StageAtoms] || planned[StageMolecules] {
		t.Fatal("a cyclic stage was planned into a wave it can never run in")
	}
}
