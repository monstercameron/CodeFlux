package coordinator

import (
	"testing"

	agentloop "codeflux.dev/codeflux/internal/agent"
	"codeflux.dev/codeflux/internal/storage"
)

// TestLAD003_ReorderedStepsStillBindByFileScope is the LAD-003 reproduction
// shape: a run's freshly planned steps, this time in a different order than
// the durable plan already recorded them in.
//
// Rung 18's own wording edit did not touch file names -- LAD-001's fallback
// (later, decomposition-named) layout is what decides ExpectedFiles, and
// nothing about defining a word the requirement already used changes which
// files a step names. pairStepIdentities used to trust position alone, so a
// later attempt whose steps came back in a different order silently bound
// step N's durable identity to whatever the recorded plan happened to hold
// at index N -- the wrong work, resolving without error. Pairing on file
// scope first means an order change cannot do that: each step finds the
// durable row that actually names its own files.
func TestLAD003_ReorderedStepsStillBindByFileScope(t *testing.T) {
	durable := []storage.AgentPlanStep{
		{ID: "stp_result", ExpectedFiles: []string{"fp/result.go"}},
		{ID: "stp_parse", ExpectedFiles: []string{"reserve/parse.go"}},
		{ID: "stp_mean", ExpectedFiles: []string{"reserve/mean.go"}},
	}
	// A later attempt's fresh plan names the same three files, but the
	// decomposition returned them in a different order -- exactly what a
	// re-plan driven by a reworded requirement can do without changing what
	// work exists.
	steps := []agentloop.PlanStep{
		{ID: "local-mean", ExpectedFiles: []string{"reserve/mean.go"}},
		{ID: "local-result", ExpectedFiles: []string{"fp/result.go"}},
		{ID: "local-parse", ExpectedFiles: []string{"reserve/parse.go"}},
	}

	paired := pairStepIdentities(steps, durable)
	want := map[string]string{
		"local-mean": "stp_mean", "local-result": "stp_result",
		"local-parse": "stp_parse",
	}
	for local, durableID := range want {
		if paired[local] != durableID {
			t.Errorf("%s paired to %q, want %q: reordering rebound a step to "+
				"the wrong recorded work", local, paired[local], durableID)
		}
	}
}

// TestLAD003_AnAddedBehaviourIsDroppedNotMisbound covers the other half of
// rung 18's reproduction: a later attempt whose requirement gained a sentence
// planned one more behaviour than the plan already recorded (18 versus 16 in
// the ladder's own numbers). The new step cannot be attributed to a plan that
// never recorded it -- pairing must leave it unmapped so
// adoptDurablePlanSteps drops it with a trace, rather than binding it by
// position to a recorded step that names different files, which would
// silently misattribute two unrelated pieces of work.
func TestLAD003_AnAddedBehaviourIsDroppedNotMisbound(t *testing.T) {
	durable := []storage.AgentPlanStep{
		{ID: "stp_parse", ExpectedFiles: []string{"reserve/parse.go"}},
		{ID: "stp_mean", ExpectedFiles: []string{"reserve/mean.go"}},
	}
	steps := []agentloop.PlanStep{
		{ID: "local-parse", ExpectedFiles: []string{"reserve/parse.go"}},
		{ID: "local-mean", ExpectedFiles: []string{"reserve/mean.go"}},
		// The behaviour the reworded requirement added, naming a file no
		// recorded step covers.
		{ID: "local-round-trip", ExpectedFiles: []string{"reserve/roundtrip.go"}},
	}

	paired := pairStepIdentities(steps, durable)
	if paired["local-parse"] != "stp_parse" || paired["local-mean"] != "stp_mean" {
		t.Fatalf("the two unaffected steps must still bind correctly: %v", paired)
	}
	if _, present := paired["local-round-trip"]; present {
		t.Error("a step the durable plan never recorded was given a durable " +
			"identity instead of being left for adoptDurablePlanSteps to drop")
	}

	adopted := adoptDurablePlanSteps(steps, durablePlan{Steps: paired})
	if len(adopted) != 2 {
		t.Fatalf("want the two recorded steps kept and the new one dropped, "+
			"got %d: %+v", len(adopted), adopted)
	}
	for _, step := range adopted {
		if step.ID == "local-round-trip" {
			t.Error("the unrecorded step survived adoption; every read of its " +
				"state will be refused by the store as \"step does not belong " +
				"to run plan\"")
		}
	}
}

// TestLAD003_ASemanticallyNeutralWordingChangeDoesNotDisturbBinding is the
// ticket's control case: a plan whose steps are unchanged in shape, file
// scope, and order binds exactly as it would have before the wording edit —
// content pairing degenerates to the same answer as the old positional
// pairing when nothing about the plan's structure moved.
func TestLAD003_ASemanticallyNeutralWordingChangeDoesNotDisturbBinding(t *testing.T) {
	durable := []storage.AgentPlanStep{
		{ID: "stp_result", ExpectedFiles: []string{"fp/result.go"}},
		{ID: "stp_parse", ExpectedFiles: []string{"reserve/parse.go"}},
	}
	steps := []agentloop.PlanStep{
		{ID: "local-result", ExpectedFiles: []string{"fp/result.go"}},
		{ID: "local-parse", ExpectedFiles: []string{"reserve/parse.go"}},
	}
	paired := pairStepIdentities(steps, durable)
	if paired["local-result"] != "stp_result" || paired["local-parse"] != "stp_parse" {
		t.Fatalf("an unchanged plan shape must bind deterministically: %v", paired)
	}
}

// TestLAD003_AmbiguousFileScopeFallsBackToPosition documents the boundary of
// content pairing: when more than one step in either list shares the same
// file scope (or names none), files alone cannot disambiguate them, and
// pairing falls back to the position-based behaviour every other test in
// this package already relies on for the common case where every fixture
// step carries no ExpectedFiles at all.
func TestLAD003_AmbiguousFileScopeFallsBackToPosition(t *testing.T) {
	durable := []storage.AgentPlanStep{
		{ID: "stp_a"}, {ID: "stp_b"},
	}
	steps := []agentloop.PlanStep{
		{ID: "local-a"}, {ID: "local-b"},
	}
	paired := pairStepIdentities(steps, durable)
	if paired["local-a"] != "stp_a" || paired["local-b"] != "stp_b" {
		t.Fatalf("two file-less steps must still fall back to position: %v", paired)
	}
}
