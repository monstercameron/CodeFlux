package pipeline

import "testing"

// TestEveryStageOfTheFlowBelongsToExactlyOnePhase is the load-bearing check for
// phase attribution.
//
// A cost summary grouped by phase is only as trustworthy as this mapping: a
// stage with no phase drops its spend out of the totals, and a stage in two
// phases counts its spend twice. Driving the assertion from Flow rather than
// from a fixed list means a stage added later fails here instead of quietly
// disappearing from the summary.
func TestEveryStageOfTheFlowBelongsToExactlyOnePhase(t *testing.T) {
	seen := make(map[Number]Phase, len(Flow))
	for _, stage := range Flow {
		phase, found := PhaseOf(stage.Number)
		if !found {
			t.Errorf("stage %d (%s) belongs to no phase", stage.Number, stage.Name)
			continue
		}
		if !phase.Valid() {
			t.Errorf("stage %d (%s) reports unknown phase %q",
				stage.Number, stage.Name, phase)
		}
		seen[stage.Number] = phase
	}
	if len(seen) != len(Flow) {
		t.Fatalf("phased %d stages of %d", len(seen), len(Flow))
	}

	// Every named phase must own at least one stage, or the constant describes
	// a movement of the flow that no longer exists.
	owned := make(map[Phase]int, len(Phases))
	for _, phase := range seen {
		owned[phase]++
	}
	for _, phase := range Phases {
		if owned[phase] == 0 {
			t.Errorf("phase %q owns no stage", phase)
		}
	}
}

// TestPhasesRunInFlowOrderWithoutInterleaving proves the phases partition the
// flow into contiguous runs.
//
// Phase boundaries are held as "last stage number" bounds, which is only
// correct while each phase is one unbroken run of stages. If a later change
// interleaved them, grouping spend by phase would summarise a sequence nobody
// executed.
func TestPhasesRunInFlowOrderWithoutInterleaving(t *testing.T) {
	position := make(map[Phase]int, len(Phases))
	for index, phase := range Phases {
		position[phase] = index
	}
	previous := -1
	for stage := StageInstructions; stage <= StageSkipAudit; stage++ {
		phase, found := PhaseOf(stage)
		if !found {
			t.Fatalf("stage %d has no phase", stage)
		}
		current := position[phase]
		if current < previous {
			t.Fatalf("stage %d is in phase %q, which precedes the phase of stage %d",
				stage, phase, stage-1)
		}
		previous = current
	}
}

// TestStagesOutsideTheFlowAreUnattributedRatherThanDefaulted proves an
// out-of-range stage is refused instead of being filed under a phase.
func TestStagesOutsideTheFlowAreUnattributedRatherThanDefaulted(t *testing.T) {
	// The first number genuinely outside the flow is derived from Flow
	// itself — one past the highest Number any stage actually carries —
	// rather than pinned to a stage constant. A fixed constant here has
	// gone stale on every wave that appended a stage past the one before
	// it (StageDifficultyRating, then StageMoleculeRegistration, then
	// StageSkipAudit, then StageMoleculePropertyTests, each superseded by
	// the next append); deriving it from the table's own maximum cannot go
	// stale the same way, because it is recomputed from whatever Flow
	// actually holds each time this test runs.
	highest := Flow[0].Number
	for _, stage := range Flow {
		if stage.Number > highest {
			highest = stage.Number
		}
	}
	for _, stage := range []Number{-1, 0, highest + 1, 1000} {
		if phase, found := PhaseOf(stage); found {
			t.Errorf("stage %d was attributed to phase %q", stage, phase)
		}
	}
	if Phase("atom").Valid() {
		t.Error("a phase name that is not in the flow validated")
	}
}

// TestAppendedRegistrationStagesAreAttributedToTheirOwnPhases proves the two
// registry-writing stages appended past StageDeliver are filed under the
// movements whose work they record, not under delivery where their numbers
// happen to sit. Before appendedStagePhases, both fell to the numeric
// delivery bound and per-phase spend summaries billed delivery for atom and
// molecule work.
func TestAppendedRegistrationStagesAreAttributedToTheirOwnPhases(t *testing.T) {
	for _, expectation := range []struct {
		stage Number
		phase Phase
	}{
		{StageAtomRegistration, PhaseAtoms},
		{StageMoleculeRegistration, PhaseMolecules},
		// The oracle and the skip audit were accepted into delivery when they
		// were appended; moving them is PIPE-045's renumbering to decide.
		{StageAcceptanceOracle, PhaseDelivery},
		{StageSkipAudit, PhaseDelivery},
	} {
		phase, found := PhaseOf(expectation.stage)
		if !found {
			t.Errorf("stage %d belongs to no phase", expectation.stage)
			continue
		}
		if phase != expectation.phase {
			t.Errorf("stage %d attributed to %q, want %q",
				expectation.stage, phase, expectation.phase)
		}
	}
}
