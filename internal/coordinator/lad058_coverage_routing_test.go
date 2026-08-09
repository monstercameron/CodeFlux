package coordinator

import (
	"reflect"
	"testing"

	"codeflux.dev/codeflux/internal/pipeline"
)

func TestLAD058PathCoverageStartsSemanticAndClimbsOnExactRepeats(t *testing.T) {
	settings := escalationSettings(3)
	tracker := newConvergence(settings)
	const debt = "these lines are uncovered: main.go:190, main.go:191"

	first := tracker.record("path-coverage", debt, debt)
	if first.Routed != settings.ModelLadder[1] {
		t.Fatalf("path coverage started on %q, want Terra-level %q: %+v",
			tracker.currentModel(), settings.ModelLadder[1], first)
	}
	second := tracker.record("path-coverage", debt, debt)
	if second.Escalated != settings.ModelLadder[2] {
		t.Fatalf("the second unchanged full scan did not climb to Sol-low: %+v", second)
	}

	tracker.record("path-coverage", debt, debt)
	fourth := tracker.record("path-coverage", debt, debt)
	if fourth.Escalated != settings.ModelLadder[3] {
		t.Fatalf("the second unchanged Sol-low scan did not climb to Sol-high: %+v", fourth)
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
	if tracker.currentModel() != settings.ModelLadder[1] {
		t.Fatalf("progress changed the semantic family's earned rung: %s",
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
