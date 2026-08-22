package pipeline

import (
	"context"
	"strings"
	"sync"
	"testing"
)

// TestPIPE063_DiamondDependencyBlocksOnlyOnTheFailedPrerequisite proves the
// scheduler's blocking decision at a genuine join point: a stage requiring
// TWO prerequisites is blocked when either one fails, even though the other
// held, and the blocked detail names the one that actually failed rather
// than a generic "a requirement failed" or, worse, the one that held.
//
// An entirely unrelated stage — no edge to any of the diamond's stages —
// proves failing a gate does not leak into work the scheduler never gated on
// it in the first place.
func TestPIPE063_DiamondDependencyBlocksOnlyOnTheFailedPrerequisite(t *testing.T) {
	requirements := []Requirement{
		{StageInstructions, nil},                                                         // root
		{StageClarification, []Number{StageInstructions}},                                // left branch: fails
		{StageAtomicInstructions, []Number{StageInstructions}},                           // right branch: holds
		{StageDecompositionCover, []Number{StageClarification, StageAtomicInstructions}}, // join
		{StageAtoms, nil}, // wholly unrelated to the diamond
	}
	classes := map[Number]ResourceClass{
		StageInstructions:       ResourceClassPureAST,
		StageClarification:      ResourceClassPureAST,
		StageAtomicInstructions: ResourceClassPureAST,
		StageDecompositionCover: ResourceClassPureAST,
		StageAtoms:              ResourceClassPureAST,
	}

	var joinCalled sync.Map
	run := func(_ context.Context, stage Number) (State, string, map[string]any) {
		if stage == StageDecompositionCover {
			joinCalled.Store(stage, true)
		}
		if stage == StageClarification {
			return StateFailed, "clarification's own check found a defect", nil
		}
		return StateSatisfied, "", nil
	}

	decisions := RunConcurrently(context.Background(), requirements, classes, run,
		ScheduleOptions{})
	byStage := map[Number]Decision{}
	for _, decision := range decisions {
		byStage[decision.Stage] = decision
	}

	if len(decisions) != len(requirements) {
		t.Fatalf("got %d decisions, want one per declared stage (%d)",
			len(decisions), len(requirements))
	}

	// The failed prerequisite reports failed, and the one that held reports
	// satisfied: the diamond's two prerequisites disagree, and the decisions
	// must say so distinctly rather than both collapsing to one verdict.
	if got := byStage[StageClarification].State; got != StateFailed {
		t.Fatalf("clarification = %v, want failed", got)
	}
	if got := byStage[StageAtomicInstructions].State; got != StateSatisfied {
		t.Fatalf("atomic-instructions = %v, want satisfied (it held; only its "+
			"sibling prerequisite failed)", got)
	}

	// The join point is blocked, its Runner was never called, and the
	// blocked detail names the failed prerequisite specifically -- not the
	// one that held, and not a vague "something failed".
	join := byStage[StageDecompositionCover]
	if join.State != StateBlocked {
		t.Fatalf("decomposition-coverage (the join) = %v, want blocked", join.State)
	}
	if _, invoked := joinCalled.Load(StageDecompositionCover); invoked {
		t.Error("the join stage's Runner was invoked despite one of its two " +
			"prerequisites having failed -- exactly the wasted, misleading " +
			"work PIPE-063 exists to prevent")
	}
	if join.Measured {
		t.Error("the blocked join reports Measured=true for work that never ran")
	}
	if !strings.Contains(join.Detail, "clarification") {
		t.Errorf("blocked detail does not name the failed prerequisite "+
			"(clarification): %q", join.Detail)
	}
	if strings.Contains(join.Detail, "atomic-instructions") {
		t.Errorf("blocked detail names the prerequisite that held rather than "+
			"the one that failed: %q", join.Detail)
	}

	// The wholly unrelated stage ran to completion untouched by the failure
	// on the other side of the graph.
	if got := byStage[StageAtoms].State; got != StateSatisfied {
		t.Errorf("the unrelated stage = %v, want satisfied: a failure "+
			"elsewhere in the graph must not touch a branch with no edge to it",
			got)
	}
	if !byStage[StageAtoms].Measured {
		t.Error("the unrelated stage ran but is not marked measured")
	}
}

// TestPIPE063_TransitiveBlockingNamesTheOriginalFailedGateAtEveryLevel
// extends TestPIPE063_BlockingPropagatesThroughAnAlreadyBlockedStage
// (scheduler_test.go) with the detail assertion that test does not make: a
// stage two levels below the failure must still be able to point at
// something concrete, even though its own immediate requirement never ran
// either.
func TestPIPE063_TransitiveBlockingNamesTheOriginalFailedGateAtEveryLevel(t *testing.T) {
	// A -> B -> C -> D, a straight chain.
	requirements := []Requirement{
		{StageInstructions, nil},
		{StageClarification, []Number{StageInstructions}},
		{StageAtomicInstructions, []Number{StageClarification}},
		{StageDecompositionCover, []Number{StageAtomicInstructions}},
	}
	classes := syntheticClasses()

	run := func(_ context.Context, stage Number) (State, string, map[string]any) {
		if stage == StageInstructions {
			return StateFailed, "the root gate failed", nil
		}
		return StateSatisfied, "should never be reached", nil
	}

	decisions := RunConcurrently(context.Background(), requirements, classes, run,
		ScheduleOptions{})
	byStage := map[Number]Decision{}
	for _, decision := range decisions {
		byStage[decision.Stage] = decision
	}

	// B is blocked directly on the root's failure: its detail names
	// instructions by name.
	if !strings.Contains(byStage[StageClarification].Detail, "instructions") {
		t.Errorf("clarification's blocked detail does not name the failed "+
			"root: %q", byStage[StageClarification].Detail)
	}
	// C and D are each blocked on the stage immediately before them, which
	// is itself blocked -- their own detail names that immediate blocked
	// requirement, which is what a reader follows one hop at a time back to
	// the original failure.
	if !strings.Contains(byStage[StageAtomicInstructions].Detail, "clarification") {
		t.Errorf("atomic-instructions's blocked detail does not name its own "+
			"blocked requirement (clarification): %q",
			byStage[StageAtomicInstructions].Detail)
	}
	if !strings.Contains(byStage[StageDecompositionCover].Detail, "atomic-instructions") {
		t.Errorf("decomposition-coverage's blocked detail does not name its "+
			"own blocked requirement (atomic-instructions): %q",
			byStage[StageDecompositionCover].Detail)
	}
	for _, stage := range []Number{StageClarification, StageAtomicInstructions, StageDecompositionCover} {
		if byStage[stage].Measured {
			t.Errorf("stage %d claims measured despite never running", stage)
		}
	}
}
