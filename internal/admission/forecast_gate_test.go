package admission

import (
	"errors"
	"sync"
	"sync/atomic"
	"testing"
)

// This file tests ForecastGate entirely on its own — no BudgetGate, no
// Point, no Acquirer — which is the ticket's "forecast enforcement is tested
// separately from hard-budget enforcement" requirement made literal: a
// regression in forecast accounting cannot hide behind, or be masked by, the
// hard-budget gate's own passing tests, and vice versa (see
// budget_gate_test.go, which never constructs a ForecastGate).

func TestPIPE070_NewForecastGateRejectsZeroCap(t *testing.T) {
	gate, err := NewForecastGate(0)
	if gate != nil || err == nil {
		t.Fatalf("NewForecastGate(0) = (%v, %v), want (nil, error)", gate, err)
	}
}

// TestPIPE070_ForecastGateRefusesProjectedOverrunBeforeCommitting proves the
// forecast gate refuses a projection that would exceed its own cap, and that
// the refusal is a distinct type from the hard-budget gate's — a caller
// telling the two apart with errors.As must not need to fall back to string
// matching.
func TestPIPE070_ForecastGateRefusesProjectedOverrunBeforeCommitting(t *testing.T) {
	gate, err := NewForecastGate(500)
	if err != nil {
		t.Fatal(err)
	}
	first, err := gate.Reserve(300)
	if err != nil {
		t.Fatal(err)
	}
	if got := gate.Projected(); got != 300 {
		t.Fatalf("projected after first reservation = %d, want 300", got)
	}

	_, err = gate.Reserve(300) // 300+300 = 600 > 500
	if err == nil {
		t.Fatal("second forecast reservation pushing projected spend to 600 against a cap of 500 was admitted, want refusal")
	}
	var forecastErr *ErrForecastCapExceeded
	if !errors.As(err, &forecastErr) {
		t.Fatalf("refusal error = %#v (%T), want *ErrForecastCapExceeded", err, err)
	}
	if forecastErr.Requested != 300 || forecastErr.Projected != 300 || forecastErr.Cap != 500 {
		t.Fatalf("refusal detail = %#v, want Requested=300 Projected=300 Cap=500", forecastErr)
	}
	// An ErrBudgetCapExceeded is a different concrete type: this must fail.
	var budgetErr *ErrBudgetCapExceeded
	if errors.As(err, &budgetErr) {
		t.Fatalf("forecast refusal also matched *ErrBudgetCapExceeded: %#v", budgetErr)
	}
	if got := gate.Projected(); got != 300 {
		t.Fatalf("projected after a refused reservation = %d, want unchanged 300 (refusal must not touch state)", got)
	}
	first.Cancel()
	if got := gate.Projected(); got != 0 {
		t.Fatalf("projected after canceling the only outstanding reservation = %d, want 0", got)
	}
}

func TestPIPE070_ForecastGateSettleTruesUpProjectedTotal(t *testing.T) {
	gate, err := NewForecastGate(1000)
	if err != nil {
		t.Fatal(err)
	}
	reservation, err := gate.Reserve(400)
	if err != nil {
		t.Fatal(err)
	}
	reservation.Settle(250) // finished cheaper than forecast
	if got := gate.Projected(); got != 250 {
		t.Fatalf("projected after settling under forecast = %d, want 250", got)
	}

	overrun, err := gate.Reserve(200)
	if err != nil {
		t.Fatal(err)
	}
	overrun.Settle(600) // finished dearer than forecast
	if got := gate.Projected(); got != 850 {
		t.Fatalf("projected after settling over forecast = %d, want 250+600=850", got)
	}
}

func TestPIPE070_ForecastReservationDoubleSettleIsASafeNoOp(t *testing.T) {
	gate, err := NewForecastGate(1000)
	if err != nil {
		t.Fatal(err)
	}
	reservation, err := gate.Reserve(100)
	if err != nil {
		t.Fatal(err)
	}
	reservation.Settle(100)
	reservation.Settle(9000)
	reservation.Cancel()
	if got := gate.Projected(); got != 100 {
		t.Fatalf("projected after repeated settle/cancel calls = %d, want unchanged 100", got)
	}
}

// TestPIPE070_ConcurrentForecastReservationsNeverCollectivelyExceedTheForecastCap
// mirrors the hard-budget concurrency test but exercises ForecastGate alone,
// so the "concurrent admissions cannot collectively exceed a cap" property
// is proven for the forecast accounting independently of BudgetGate's own
// mutex ever being involved.
func TestPIPE070_ConcurrentForecastReservationsNeverCollectivelyExceedTheForecastCap(t *testing.T) {
	const forecastCap = 900
	const perRequest = 11
	const attempts = 400 // 400*11 = 4400, far more than 900 allows
	gate, err := NewForecastGate(forecastCap)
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
			reservation, err := gate.Reserve(perRequest)
			if err != nil {
				atomic.AddInt64(&refused, 1)
				return
			}
			atomic.AddInt64(&admitted, 1)
			reservation.Settle(perRequest)
		}()
	}
	close(start)
	wg.Wait()

	if admitted+refused != attempts {
		t.Fatalf("admitted(%d)+refused(%d) = %d, want %d", admitted, refused, admitted+refused, attempts)
	}
	projected := gate.Projected()
	if uint64(projected) > forecastCap {
		t.Fatalf("projected spend %d exceeds the forecast cap %d after %d concurrent reservations",
			projected, forecastCap, attempts)
	}
	if want := Cost(admitted * perRequest); projected != want {
		t.Fatalf("projected spend = %d, want exactly admitted(%d)*perRequest(%d) = %d",
			projected, admitted, perRequest, want)
	}
	if refused == 0 {
		t.Fatal("refused = 0, want at least one of 400 concurrent 11-unit reservations against a 900 cap refused")
	}
}
