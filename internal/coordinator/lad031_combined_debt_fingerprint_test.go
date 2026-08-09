package coordinator

import (
	"testing"

	"codeflux.dev/codeflux/internal/pipeline"
)

func TestLAD031_ChangingCombinedDebtDoesNotStall(t *testing.T) {
	tracker := newConvergence(pipeline.DefaultSettings())
	for _, reason := range []string{
		"one untested function; 16 uncovered lines.",
		"one untested function; 6 uncovered lines.",
		"one untested function; 2 uncovered lines.",
	} {
		if decision := tracker.record("adversarial", reason, "same long instruction prefix"); decision.Escalated != "" {
			t.Fatalf("changing debt falsely escalated to %s", decision.Escalated)
		}
	}
}

func TestLAD031_IdenticalCombinedDebtStillStalls(t *testing.T) {
	tracker := newConvergence(pipeline.DefaultSettings())
	const reason = "one untested function; 6 uncovered lines."
	escalated := false
	for range pipeline.DefaultSettings().StallBeforeEscalation {
		if tracker.record(
			"adversarial", reason, "same long instruction prefix",
		).Escalated != "" {
			escalated = true
		}
	}
	if !escalated {
		t.Fatal("an identical combined batch did not escalate at the stall threshold")
	}
}
