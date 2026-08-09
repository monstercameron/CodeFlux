package coordinator

import (
	"testing"

	"codeflux.dev/codeflux/internal/pipeline"
)

func TestLAD043_IntegrationCoverageCycleEscalates(t *testing.T) {
	tracker := newConvergence(pipeline.DefaultSettings())
	sequence := []struct{ gate, failure string }{
		{"integration-tests", "new direct test fails"},
		{"path-coverage", "six changed lines are uncovered"},
		{"integration-tests", "a different direct test fails"},
	}
	for index, item := range sequence {
		verdict := tracker.record(item.gate, item.failure, item.failure)
		if index < 2 && verdict.Escalated != "" {
			t.Fatalf("verification cycle escalated after %d visit(s): %+v",
				index+1, verdict)
		}
		if index == 2 && verdict.Escalated == "" {
			t.Fatalf("third alternating verification visit did not escalate: %+v",
				verdict)
		}
	}
}

func TestLAD043_OneTransitionAndChangingCoverageRemainProgress(t *testing.T) {
	tracker := newConvergence(pipeline.DefaultSettings())
	for _, item := range []struct{ gate, failure string }{
		{"integration-tests", "one test fails"},
		{"path-coverage", "six lines are uncovered"},
		{"path-coverage", "three different lines are uncovered"},
		{"path-coverage", "one different line is uncovered"},
	} {
		if verdict := tracker.record(
			item.gate, item.failure, item.failure,
		); verdict.Escalated != "" {
			t.Fatalf("ordinary changing verification work escalated: %+v", verdict)
		}
	}
}

func TestLAD043_UnrelatedGateBreaksTheVerificationCycle(t *testing.T) {
	tracker := newConvergence(pipeline.DefaultSettings())
	for _, item := range []struct{ gate, failure string }{
		{"integration-tests", "one test fails"},
		{"path-coverage", "six lines are uncovered"},
		{"adversarial", "hostile input fails"},
		{"integration-tests", "another test fails"},
	} {
		if verdict := tracker.record(
			item.gate, item.failure, item.failure,
		); verdict.Escalated != "" {
			t.Fatalf("interrupted verification sequence escalated: %+v", verdict)
		}
	}
}
