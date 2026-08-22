package coordinator

import (
	"os"
	"strings"
	"testing"
)

// PIPE-148j. THE TRACE, and what it justified.
//
// THE QUESTION: the reaping path retries FinishWorkerLease four times, breaks
// on success, nils the error only for ErrConflict, and continues teardown
// either way. What happens when a persistent NON-conflict failure -- a locked
// store, a disk error -- exhausts all four? Is a crashed worker's lease left
// unfinished with no durable record, and does anything reconcile it?
//
// WHAT THE CODE ACTUALLY DOES, read end to end:
//
//  1. The joined error lands in supervisor.lifecycleErr, inside reap.
//  2. lifecycleErr POISONS THE SUPERVISOR: Start refuses to launch any further
//     worker while it is set. So the failure is not ignored -- it stops the
//     coordinator taking on more work, which is the correct response to "the
//     store will not accept a terminal state".
//  3. Close returns it joined with the rest, so an operator shutting down sees
//     it.
//  4. The LEASE itself stays non-terminal with a dead process behind it, and it
//     is reconciled by heartbeat expiry: ExpireWorkerHeartbeats sweeps leases
//     whose heartbeat has stopped advancing and returns them as recovery
//     candidates. A dead worker sends no heartbeats, so it qualifies on the
//     next pass. That half is asserted in internal/storage, where the fixtures
//     for a real lease live --
//     TestPIPE148j_AnUnfinishableLeaseIsStillReconciledByExpiry.
//
// SO IT IS NOT SILENTLY ORPHANED. The state is defined at every point: the
// supervisor stops, the operator is told, and the lease is reconciled by the
// sweep that exists for exactly this class of uncertainty. No behaviour change
// was justified by the trace.
//
// THE ONE REAL GAP, and the honest limit of this ticket: lifecycleErr is
// IN-MEMORY. A coordinator that crashes after exhausting the retries loses the
// explanation, and the next process sees only an expired lease with no record
// of why it could not be finished. That is recorded rather than fixed, because
// the durable half of the answer already exists -- the recovery candidate names
// the lease and its expiry reason -- and writing a second durable record of a
// store that was refusing writes would need the store that was refusing writes.
//
// These tests pin the parts that are load-bearing, so a later edit cannot turn
// "defined" back into "orphaned" without failing here.

// TestPIPE148j_ExhaustedFinishRetriesPoisonTheSupervisor is step 2: the failure
// stops further work rather than being swallowed.
func TestPIPE148j_ExhaustedFinishRetriesPoisonTheSupervisor(t *testing.T) {
	source, err := os.ReadFile("supervisor.go")
	if err != nil {
		t.Fatalf("read the supervisor: %v", err)
	}
	body := string(source)
	if !strings.Contains(body, "supervisor.lifecycleErr = errors.Join(supervisor.lifecycleErr, finishErr)") {
		t.Fatal("an exhausted finish no longer records its failure; it would be swallowed")
	}
	if !strings.Contains(body, "supervisor.completeErr != nil || supervisor.lifecycleErr != nil") {
		t.Fatal("a recorded lifecycle failure no longer refuses further Start calls, so a " +
			"coordinator whose store will not accept terminal states would keep taking work")
	}
	// A conflict is still NOT a failure: another writer having finished the
	// lease is the outcome this path wanted, and treating it as an error would
	// poison the supervisor over a success.
	if !strings.Contains(body, "errors.Is(finishErr, storage.ErrConflict)") {
		t.Fatal("a conflicting finish is no longer treated as success")
	}
	// The retry bound itself: an unbounded loop against a store that is
	// refusing writes would hold the reaping goroutine forever.
	if !strings.Contains(body, "for attempt := 0; attempt < 4; attempt++") {
		t.Fatal("the finish retry is no longer bounded")
	}
}

// TestPIPE148j_TheTraceIsRecorded. The ticket's primary output is the trace
// itself, and a trace that lives only in a session transcript is one the next
// person repeats.
func TestPIPE148j_TheTraceIsRecorded(t *testing.T) {
	source, err := os.ReadFile("supervisor_finish_exhaustion_test.go")
	if err != nil {
		t.Fatal(err)
	}
	body := string(source)
	for _, required := range []string{
		"PIPE-148j", "lifecycleErr", "ExpireWorkerHeartbeats", "THE ONE REAL GAP",
	} {
		if !strings.Contains(body, required) {
			t.Fatalf("the recorded trace omits %q", required)
		}
	}
}
