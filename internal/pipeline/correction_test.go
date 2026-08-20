package pipeline

import (
	"context"
	"testing"
)

func TestCorrectionFrontierIncludesOnlyFailureAndTransitiveDependents(t *testing.T) {
	table := []Requirement{
		{Stage: 1},
		{Stage: 2, Requires: []Number{1}},
		{Stage: 3, Requires: []Number{1}},
		{Stage: 4, Requires: []Number{2}},
		{Stage: 5, Requires: []Number{3}},
	}
	got := CorrectionFrontier(table, []Number{2})
	want := []Number{2, 4}
	if len(got) != len(want) {
		t.Fatalf("frontier=%v want=%v", got, want)
	}
	for index := range want {
		if got[index] != want[index] {
			t.Fatalf("frontier=%v want=%v", got, want)
		}
	}
}

func TestIntersectStagesDistinguishesFullFromEmptyCorrection(t *testing.T) {
	candidates := []Number{1, 2, 3}
	if got := IntersectStages(candidates, nil); len(got) != 3 {
		t.Fatalf("full=%v", got)
	}
	if got := IntersectStages(candidates, map[Number]bool{}); len(got) != 0 {
		t.Fatalf("empty=%v", got)
	}
	got := IntersectStages(candidates, map[Number]bool{2: true})
	if len(got) != 1 || got[0] != 2 {
		t.Fatalf("subset=%v", got)
	}
}

func TestCorrectionSchedulerRequiresAuthenticatedExternalPrerequisite(t *testing.T) {
	table := []Requirement{{Stage: 2, Requires: []Number{1}}}
	calls := 0
	runner := func(_ context.Context, _ Number) (State, string, map[string]any) {
		calls++
		return StateSatisfied, "held", nil
	}
	// Without the authenticated prerequisite the stage must not run, and the
	// refusal must be visible: a blocked decision naming the undecidable
	// requirement, not a stage silently absent from the results.
	got := RunConcurrently(context.Background(), table, nil, runner, ScheduleOptions{})
	if calls != 0 {
		t.Fatalf("missing prerequisite ran stage: decisions=%v calls=%d", got, calls)
	}
	if len(got) != 1 || got[0].Stage != 2 || got[0].State != StateBlocked {
		t.Fatalf("missing prerequisite decisions=%v, want stage 2 blocked", got)
	}
	got = RunConcurrently(context.Background(), table, nil, runner, ScheduleOptions{
		PrerequisiteResults: map[Number]Decision{1: {State: StateSatisfied}},
	})
	if len(got) != 1 || got[0].Stage != 2 || calls != 1 {
		t.Fatalf("seeded correction decisions=%v calls=%d", got, calls)
	}
	blocked := RunConcurrently(context.Background(), table, nil, runner, ScheduleOptions{
		PrerequisiteResults: map[Number]Decision{1: {State: StateFailed}},
	})
	if len(blocked) != 1 || blocked[0].State != StateBlocked || calls != 1 {
		t.Fatalf("failed cached prerequisite decisions=%v calls=%d", blocked, calls)
	}
}
