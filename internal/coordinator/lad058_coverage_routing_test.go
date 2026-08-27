package coordinator

import (
	"reflect"
	"testing"

	"codeflux.dev/codeflux/internal/pipeline"
)

// Path coverage is the COVERAGE family now, not the semantic one
// (refinementGateFamily): it starts cheaply with the exact locations and
// preservation bundle, one repeated unchanged batch may earn Terra, and the
// route is intentionally capped there -- never Sol. Rung 28 measured why the
// earlier semantic-start pin was wrong: Sol-high spent a full request bound
// without a tool call on twelve named lines and one benchmark.
func TestLAD058PathCoverageStartsCheapAndIsCappedAtTerra(t *testing.T) {
	settings := escalationSettings(3)
	tracker := newConvergence(settings)
	const debt = "these lines are uncovered: main.go:190, main.go:191"

	first := tracker.record("path-coverage", debt, debt)
	if first.Routed != "" && first.Routed != settings.ModelLadder[0] {
		t.Fatalf("path coverage did not start on the cheapest rung: %+v", first)
	}
	if tracker.currentModel() != settings.ModelLadder[0] {
		t.Fatalf("path coverage started on %q, want the cheapest %q",
			tracker.currentModel(), settings.ModelLadder[0])
	}
	second := tracker.record("path-coverage", debt, debt)
	third := tracker.record("path-coverage", debt, debt)
	climbed := second.Escalated
	if climbed == "" {
		climbed = third.Escalated
	}
	if climbed != settings.ModelLadder[1] {
		t.Fatalf("repeated unchanged batches did not earn Terra: second=%+v third=%+v", second, third)
	}
	// The cap: however many identical batches repeat, the coverage family
	// never climbs past Terra onto Sol.
	for range 6 {
		tracker.record("path-coverage", debt, debt)
	}
	if tracker.currentModel() != settings.ModelLadder[1] {
		t.Fatalf("the coverage family climbed past its Terra cap onto %q", tracker.currentModel())
	}
}

func TestLAD058ChangedCoverageDebtIsProgress(t *testing.T) {
	settings := escalationSettings(3)
	tracker := newConvergence(settings)

	tracker.record("path-coverage", "uncovered: main.go:10 main.go:20",
		"cover main.go:10 and main.go:20")
	changed := tracker.record("path-coverage", "uncovered: main.go:20",
		"cover main.go:20")
	if changed.Escalated != "" || changed.Decompose {
		t.Fatalf("a shrinking coverage batch was treated as a stall: %+v", changed)
	}
	if tracker.currentModel() != settings.ModelLadder[0] {
		t.Fatalf("progress changed the coverage family's cheap rung: %s",
			tracker.currentModel())
	}
}

func TestLAD058UsesTheDeclaredFourRungLadder(t *testing.T) {
	want := []string{
		pipeline.ModelLuna + ":low",
		pipeline.ModelTerra + ":low",
		pipeline.ModelSol + ":low",
		pipeline.ModelSol + ":high",
	}
	if got := pipeline.DefaultSettings().ModelLadder; !reflect.DeepEqual(got, want) {
		t.Fatalf("default model ladder = %v, want %v", got, want)
	}
}
