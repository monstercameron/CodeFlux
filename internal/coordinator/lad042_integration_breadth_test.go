package coordinator

import (
	"testing"

	"codeflux.dev/codeflux/internal/pipeline"
)

func TestLAD042_DistinctSuiteFailuresEscalateAtTheConfiguredThreshold(t *testing.T) {
	tracker := newConvergence(pipeline.DefaultSettings())
	for index, failure := range []string{
		"TestFirst failed", "TestSecond failed", "TestThird failed",
	} {
		verdict := tracker.record("integration-tests", failure, failure)
		if index < 2 && verdict.Escalated != "" {
			t.Fatalf("distinct suite work escalated after %d visit(s): %+v",
				index+1, verdict)
		}
		if index == 2 && verdict.Escalated == "" {
			t.Fatalf("third distinct suite failure did not escalate: %+v", verdict)
		}
	}
}

func TestLAD042_ChangingResearchAndAcceptanceFailuresRemainProgress(t *testing.T) {
	for _, gate := range []string{"path-coverage", "acceptance"} {
		tracker := newConvergence(pipeline.DefaultSettings())
		for _, failure := range []string{"first debt", "second debt", "third debt"} {
			if verdict := tracker.record(gate, failure, failure); verdict.Escalated != "" {
				t.Fatalf("changing %s work escalated: %+v", gate, verdict)
			}
		}
	}
}
