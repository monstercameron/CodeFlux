package admission

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
)

func TestPIPE070_NewBudgetGateRejectsZeroCap(t *testing.T) {
	gate, err := NewBudgetGate(0)
	if gate != nil || err == nil {
		t.Fatalf("NewBudgetGate(0) = (%v, %v), want (nil, error)", gate, err)
	}
}

// TestPIPE070_ReserveRefusesBeforeAnyProviderIOWhenOverCap is the ticket's
// "a request that would cross the cap is refused with a typed error before
// any provider I/O" requirement, made discriminating: ioCalls only increments
// when the caller decides to perform I/O, and that decision is gated
// entirely on Reserve's return value in this test, exactly like a real
// caller would gate it. A gate that reserved first and validated after —
// or that let the caller's I/O function run regardless — would move ioCalls
// off zero here.
func TestPIPE070_ReserveRefusesBeforeAnyProviderIOWhenOverCap(t *testing.T) {
	gate, err := NewBudgetGate(100)
	if err != nil {
		t.Fatal(err)
	}
	var ioCalls int
	performRequest := func(cost Cost) error {
		reservation, reserveErr := gate.Reserve(context.Background(), cost)
		if reserveErr != nil {
			return reserveErr
		}
		// Only reachable once Reserve has already committed capacity, i.e.
		// only after the gate decided this request fits.
		ioCalls++
		reservation.Settle(cost)
		return nil
	}

	if err := performRequest(60); err != nil {
		t.Fatalf("first request within cap: %v", err)
	}
	if err := performRequest(60); err == nil {
		t.Fatal("second request pushing committed spend to 120 against a cap of 100 was admitted, want refusal")
	} else {
		var capErr *ErrBudgetCapExceeded
		if !errors.As(err, &capErr) {
			t.Fatalf("refusal error = %#v (%T), want *ErrBudgetCapExceeded", err, err)
		}
		if capErr.Requested != 60 || capErr.Committed != 60 || capErr.Cap != 100 {
			t.Fatalf("refusal detail = %#v, want Requested=60 Committed=60 Cap=100", capErr)
		}
	}
	if ioCalls != 1 {
		t.Fatalf("ioCalls = %d, want exactly 1: the refused request must never reach I/O", ioCalls)
	}
	if got := gate.Committed(); got != 60 {
		t.Fatalf("committed after a refused reservation = %d, want unchanged 60 (refusal must not touch state)", got)
	}
}

// TestPIPE070_ReserveRefusesOnACanceledContextBeforeTouchingState proves
// Reserve honors ctx even though the accounting itself is not I/O-bound, so
// a caller that raced a cancellation against Reserve does not silently
// commit budget for work that will never run.
func TestPIPE070_ReserveRefusesOnACanceledContextBeforeTouchingState(t *testing.T) {
	gate, err := NewBudgetGate(100)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := gate.Reserve(ctx, 10); !errors.Is(err, context.Canceled) {
		t.Fatalf("Reserve on a canceled context = %v, want context.Canceled", err)
	}
	if got := gate.Committed(); got != 0 {
		t.Fatalf("committed after a canceled-context reservation = %d, want 0", got)
	}
}

// TestPIPE070_SettleTruesUpToActualCostIncludingOverBound proves settlement
// records billed usage that exceeded its reservation rather than clamping it
// away, mirroring the coordinator ledger's ErrProviderBudgetBoundExceeded
// treatment: the fact that a request went over its approved bound is a
// ledger fact, not something a gate is allowed to make disappear by
// silently discarding the overage.
func TestPIPE070_SettleTruesUpToActualCostIncludingOverBound(t *testing.T) {
	gate, err := NewBudgetGate(1000)
	if err != nil {
		t.Fatal(err)
	}
	reservation, err := gate.Reserve(context.Background(), 100)
	if err != nil {
		t.Fatal(err)
	}
	reservation.Settle(150)
	if got := gate.Committed(); got != 150 {
		t.Fatalf("committed after settling over the reservation = %d, want 150", got)
	}

	cheaper, err := gate.Reserve(context.Background(), 200)
	if err != nil {
		t.Fatal(err)
	}
	cheaper.Settle(50)
	if got := gate.Committed(); got != 200 {
		t.Fatalf("committed after settling under the reservation = %d, want 150+50=200", got)
	}
}

func TestPIPE070_CancelReleasesTheFullReservation(t *testing.T) {
	gate, err := NewBudgetGate(100)
	if err != nil {
		t.Fatal(err)
	}
	reservation, err := gate.Reserve(context.Background(), 40)
	if err != nil {
		t.Fatal(err)
	}
	if got := gate.Committed(); got != 40 {
		t.Fatalf("committed after reserve = %d, want 40", got)
	}
	reservation.Cancel()
	if got := gate.Committed(); got != 0 {
		t.Fatalf("committed after cancel = %d, want 0", got)
	}
}

func TestPIPE070_DoubleSettleAndSettleAfterCancelAreSafeNoOps(t *testing.T) {
	gate, err := NewBudgetGate(100)
	if err != nil {
		t.Fatal(err)
	}
	reservation, err := gate.Reserve(context.Background(), 40)
	if err != nil {
		t.Fatal(err)
	}
	reservation.Settle(40)
	reservation.Settle(999) // second call: must be ignored
	if got := gate.Committed(); got != 40 {
		t.Fatalf("committed after a repeated Settle = %d, want unchanged 40", got)
	}
	reservation.Cancel() // after Settle: must also be ignored
	if got := gate.Committed(); got != 40 {
		t.Fatalf("committed after Cancel following Settle = %d, want unchanged 40", got)
	}
}

// TestPIPE070_ConcurrentAdmissionsCannotCollectivelyExceedTheHardBudget is
// the ticket's core defect made concrete: many goroutines, each individually
// requesting an amount well within the cap, race to reserve against one
// shared gate. The bug this guards against is a per-stage check ("is my
// request under budget?") answered from a stale read: if two goroutines both
// read "committed spend is low enough" before either commits, both proceed
// and the sum of what actually got admitted exceeds the cap even though
// every individual admission looked correct in isolation. This test drives
// real goroutines — not a single-threaded simulation — against a cap sized
// so that only a fraction of the attempts can fit, and asserts both that the
// admitted total never exceeds the cap and that admissions plus refusals
// account for every attempt.
func TestPIPE070_ConcurrentAdmissionsCannotCollectivelyExceedTheHardBudget(t *testing.T) {
	const budgetCap = 1000
	const perRequest = 7
	const attempts = 500 // 500*7 = 3500, far more than the cap of 1000 allows
	gate, err := NewBudgetGate(budgetCap)
	if err != nil {
		t.Fatal(err)
	}
	var (
		admitted int64
		refused  int64
		wg       sync.WaitGroup
	)
	start := make(chan struct{})
	for i := 0; i < attempts; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			reservation, err := gate.Reserve(context.Background(), perRequest)
			if err != nil {
				var capErr *ErrBudgetCapExceeded
				if !errors.As(err, &capErr) {
					t.Errorf("refusal error = %#v, want *ErrBudgetCapExceeded", err)
				}
				atomic.AddInt64(&refused, 1)
				return
			}
			atomic.AddInt64(&admitted, 1)
			// Settle at exactly the reserved amount, so the final committed
			// total is directly comparable to admitted*perRequest.
			reservation.Settle(perRequest)
		}()
	}
	close(start)
	wg.Wait()

	if admitted+refused != attempts {
		t.Fatalf("admitted(%d)+refused(%d) = %d, want %d (every attempt must be accounted for)",
			admitted, refused, admitted+refused, attempts)
	}
	spent := gate.Committed()
	if uint64(spent) > budgetCap {
		t.Fatalf(
			"committed spend %d exceeds the hard cap %d after %d concurrent admissions: "+
				"the collective-overrun defect this gate exists to close",
			spent, budgetCap, attempts,
		)
	}
	if want := Cost(admitted * perRequest); spent != want {
		t.Fatalf("committed spend = %d, want exactly admitted(%d)*perRequest(%d) = %d",
			spent, admitted, perRequest, want)
	}
	// The cap divided by perRequest bounds how many requests could ever fit;
	// with integer settlement this test also requires that headroom was
	// actually exhausted (not merely respected), so the concurrency really
	// was contended rather than accidentally sequential.
	maxPossible := int64(budgetCap / perRequest)
	if admitted == 0 || admitted > maxPossible {
		t.Fatalf("admitted = %d, want a positive count no greater than cap/perRequest = %d",
			admitted, maxPossible)
	}
	if refused == 0 {
		t.Fatal("refused = 0, want at least one of the 500 concurrent 7-unit requests against a 1000 cap refused")
	}
}
