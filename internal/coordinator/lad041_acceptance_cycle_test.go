package coordinator

import (
	"testing"

	"codeflux.dev/codeflux/internal/pipeline"
)

func TestLAD041_AlternatingAcceptanceContractEscalates(t *testing.T) {
	settings := pipeline.DefaultSettings()
	tracker := newConvergence(settings)
	first := tracker.rung

	for _, failure := range []struct {
		gate string
		ask  string
	}{
		{"acceptance-overfit", "remove shortcut at line 10"},
		{"acceptance", "expected four, got an input error"},
		{"acceptance-overfit", "remove shortcut at line 18"},
	} {
		verdict := tracker.record(failure.gate, failure.ask, failure.ask)
		if failure.ask != "remove shortcut at line 18" && verdict.Escalated != "" {
			t.Fatalf("cycle escalated early on %q: %+v", failure.ask, verdict)
		}
		if failure.ask == "remove shortcut at line 18" &&
			verdict.Escalated == "" {
			t.Fatalf("configured acceptance cycle did not escalate: %+v", verdict)
		}
	}
	if tracker.rung == first {
		t.Fatal("acceptance cycle left the model on its original rung")
	}
}

func TestLAD041_ChangingAcceptanceFailuresRemainProgress(t *testing.T) {
	tracker := newConvergence(pipeline.DefaultSettings())
	for _, task := range []string{
		"example one differs", "example two differs", "example three differs",
	} {
		if verdict := tracker.record("acceptance", task, task); verdict.Escalated != "" {
			t.Fatalf("changing same-gate acceptance work escalated: %+v", verdict)
		}
	}
}

func TestLAD041_UnrelatedGateBreaksAcceptanceCycle(t *testing.T) {
	tracker := newConvergence(pipeline.DefaultSettings())
	sequence := []struct{ gate, task string }{
		{"acceptance-overfit", "remove shortcut"},
		{"integration-tests", "repair a failing test"},
		{"acceptance", "restore the required behavior"},
		{"acceptance-overfit", "remove a different shortcut"},
	}
	for _, failure := range sequence {
		if verdict := tracker.record(
			failure.gate, failure.task, failure.task,
		); verdict.Escalated != "" {
			t.Fatalf("interrupted sequence escalated at %q: %+v",
				failure.gate, verdict)
		}
	}
}
