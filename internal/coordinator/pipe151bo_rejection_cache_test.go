package coordinator

import (
	"fmt"
	"testing"
)

// PIPE-151bo: the durable per-normalized-rejection count is what makes the
// three-strike bound survive cascade re-entries — rung 6's in-memory
// streak started blind three times and the run paid eight turns for one
// unchanged rejection. The identity match is digit-free containment: the
// retry report wraps the validator's rejection verbatim, and attempt
// numbers are the only varying content.
func TestPIPE151boIdenticalRejectionCountingIsDigitFreeContainment(t *testing.T) {
	const rejection = "interface response rejected: acceptance argument 0=\"3\" is not exactly bound"
	report := fmt.Sprintf(
		"Adaptive planning interface attempt %d was rejected and retained for a bounded retry: %s",
		7, rejection)

	history := []string{
		rejection, // attempt 1, cascade entry one
		rejection, // attempt 2
		"architecture response rejected: a different validator refusal entirely",
		rejection, // attempt 4, cascade entry two — interleaving must still count (151br)
		"",        // a row with no usable text counts nothing
	}
	if count := countIdenticalPlanningRejections(history, report); count != 3 {
		t.Fatalf("expected 3 identical rejections counted across interleavings, got %d", count)
	}
	if count := countIdenticalPlanningRejections(history,
		"Adaptive planning interface attempt 9 was rejected and retained for a bounded retry: "+
			"interface response rejected: something this run never saw"); count != 0 {
		t.Fatalf("a fresh rejection must not inherit the history, got %d", count)
	}
}
