package coordinator

import (
	"testing"

	"codeflux.dev/codeflux/internal/pipeline"
)

func TestLAD038_EnrichmentDoesNotResetBlockingDebt(t *testing.T) {
	settings := pipeline.DefaultSettings()
	tracker := newConvergence(settings)
	threshold := exactFailureThreshold("deterministic-refinement", settings.StallBeforeEscalation)
	for visit := 1; visit <= threshold; visit++ {
		work := outstanding{
			blockingSummary:    "five functions untested; sixty-two lines uncovered",
			blockingCategories: 2,
			summary: "five functions untested; sixty-two lines uncovered; " +
				counted(threshold-visit, "atom schema") + " missing",
		}
		decision := tracker.record(work.convergenceGate(), work.convergenceReason(), work.convergenceReason())
		if visit < threshold && decision.Escalated != "" {
			t.Fatalf("enrichment-only change escalated early on visit %d", visit)
		}
		if visit == threshold && decision.Escalated == "" {
			t.Fatal("enrichment-only changes hid an unchanged blocking stall")
		}
	}
}

func TestLAD038_ChangingCorrectnessDebtIsProgress(t *testing.T) {
	tracker := newConvergence(pipeline.DefaultSettings())
	for _, blocking := range []string{
		"five functions untested; sixty-two lines uncovered",
		"two functions untested; fourteen lines uncovered",
		"four lines uncovered",
	} {
		work := outstanding{blockingSummary: blocking, blockingCategories: 2, summary: blocking + "; one atom schema missing"}
		if decision := tracker.record(work.convergenceGate(), work.convergenceReason(), work.convergenceReason()); decision.Escalated != "" {
			t.Fatalf("changing correctness debt falsely escalated to %s", decision.Escalated)
		}
	}
}
