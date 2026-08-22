package admission

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"

	"codeflux.dev/codeflux/internal/providers"
)

// countingAcquirer wraps another Acquirer and counts how many times Acquire
// actually ran, so a test can assert admission never reached the concurrency
// step (and therefore never reached the provider I/O beyond it) when an
// earlier gate refused.
type countingAcquirer struct {
	inner Acquirer
	calls int64
}

func (acquirer *countingAcquirer) Acquire(ctx context.Context) (func(), error) {
	atomic.AddInt64(&acquirer.calls, 1)
	return acquirer.inner.Acquire(ctx)
}

func newRealAcquirer(t *testing.T, ceiling int) *providers.AdmissionController {
	t.Helper()
	controller, err := providers.NewAdmissionController(ceiling)
	if err != nil {
		t.Fatal(err)
	}
	return controller
}

func TestPIPE070_NewPointRejectsNilAcquirer(t *testing.T) {
	point, err := NewPoint(nil, nil, nil)
	if point != nil || err != errPointAcquirerRequired {
		t.Fatalf("NewPoint(nil, nil, nil) = (%v, %v), want (nil, errPointAcquirerRequired)", point, err)
	}
}

// TestPIPE070_PointEnforcesBudgetAndForecastBeforeConcurrencyAdmission proves
// the required order: a request refused by the forecast gate never reaches
// the budget gate or the concurrency acquirer, and a request refused by the
// budget gate never reaches the acquirer — so the acquirer (the last step
// before real provider I/O in a caller built on top of Point) is only ever
// invoked once every budget concern has already cleared.
func TestPIPE070_PointEnforcesBudgetAndForecastBeforeConcurrencyAdmission(t *testing.T) {
	t.Run("ForecastRefusalNeverReachesBudgetOrAcquirer", func(t *testing.T) {
		forecast, err := NewForecastGate(100)
		if err != nil {
			t.Fatal(err)
		}
		budget, err := NewBudgetGate(1000)
		if err != nil {
			t.Fatal(err)
		}
		acquirer := &countingAcquirer{inner: newRealAcquirer(t, 4)}
		point, err := NewPoint(acquirer, budget, forecast)
		if err != nil {
			t.Fatal(err)
		}

		_, err = point.Admit(context.Background(), 500, 10) // forecast cost 500 > cap 100
		var forecastErr *ErrForecastCapExceeded
		if !errors.As(err, &forecastErr) {
			t.Fatalf("Admit error = %#v, want *ErrForecastCapExceeded", err)
		}
		if got := atomic.LoadInt64(&acquirer.calls); got != 0 {
			t.Fatalf("acquirer.calls = %d, want 0: a forecast refusal must never reach the concurrency step", got)
		}
		if got := budget.Committed(); got != 0 {
			t.Fatalf("budget committed = %d, want 0: a forecast refusal must never reach the budget gate", got)
		}
	})

	t.Run("BudgetRefusalNeverReachesAcquirerAndUnwindsForecast", func(t *testing.T) {
		forecast, err := NewForecastGate(1000)
		if err != nil {
			t.Fatal(err)
		}
		budget, err := NewBudgetGate(50)
		if err != nil {
			t.Fatal(err)
		}
		acquirer := &countingAcquirer{inner: newRealAcquirer(t, 4)}
		point, err := NewPoint(acquirer, budget, forecast)
		if err != nil {
			t.Fatal(err)
		}

		_, err = point.Admit(context.Background(), 20, 60) // hard bound 60 > cap 50
		var budgetErr *ErrBudgetCapExceeded
		if !errors.As(err, &budgetErr) {
			t.Fatalf("Admit error = %#v, want *ErrBudgetCapExceeded", err)
		}
		if got := atomic.LoadInt64(&acquirer.calls); got != 0 {
			t.Fatalf("acquirer.calls = %d, want 0: a budget refusal must never reach the concurrency step", got)
		}
		// The forecast reservation Admit took before reaching the budget gate
		// must have been unwound, or a refused request would permanently leak
		// forecast headroom every time it happened.
		if got := forecast.Projected(); got != 0 {
			t.Fatalf("forecast projected after an unwound budget refusal = %d, want 0", got)
		}
	})
}

// TestPIPE070_PointRefusesEntirelyBeforeCallerCanPerformProviderIO makes the
// "before any provider I/O" property literal at the composed level: the
// caller's I/O function is only ever invoked inside the block guarded by a
// successful Admit, exactly as production code would structure it, and the
// test counts how many times it actually ran against how many times it
// should have been refused.
func TestPIPE070_PointRefusesEntirelyBeforeCallerCanPerformProviderIO(t *testing.T) {
	budget, err := NewBudgetGate(30)
	if err != nil {
		t.Fatal(err)
	}
	point, err := NewPoint(newRealAcquirer(t, 8), budget, nil)
	if err != nil {
		t.Fatal(err)
	}
	var ioCalls, refusals int
	performRequest := func(cost Cost) {
		admission, err := point.Admit(context.Background(), 0, cost)
		if err != nil {
			refusals++
			return
		}
		ioCalls++ // only reachable past a successful Admit
		admission.Release(cost)
	}
	for i := 0; i < 10; i++ { // 10 requests * 10 units = 100, cap is 30
		performRequest(10)
	}
	if ioCalls != 3 {
		t.Fatalf("ioCalls = %d, want exactly 3 (30/10) admitted before the cap was exhausted", ioCalls)
	}
	if refusals != 7 {
		t.Fatalf("refusals = %d, want exactly 7", refusals)
	}
}

// TestPIPE070_PointComposesWithRealAdmissionControllerNeitherCapIsCrossed
// drives real goroutines through a Point built on top of a genuine
// providers.AdmissionController — not a fake — with both a hard budget and a
// concurrency ceiling configured, and requires that neither bound is ever
// crossed collectively: this is the full PIPE-070 property ("enforce budget
// and forecast at the admission point so concurrent stages cannot each
// believe they are inside the cap while collectively exceeding it") proven
// against the actual seam PIPE-069/066 already ship, not a stand-in for it.
func TestPIPE070_PointComposesWithRealAdmissionControllerNeitherCapIsCrossed(t *testing.T) {
	const ceiling = 3
	const budgetCap = 500
	const perRequest = 9
	const attempts = 300 // far more than either bound allows
	budget, err := NewBudgetGate(budgetCap)
	if err != nil {
		t.Fatal(err)
	}
	realAdmission := newRealAcquirer(t, ceiling)
	point, err := NewPoint(realAdmission, budget, nil)
	if err != nil {
		t.Fatal(err)
	}

	var (
		inFlight int64
		maxSeen  int64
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
			admission, err := point.Admit(context.Background(), 0, perRequest)
			if err != nil {
				atomic.AddInt64(&refused, 1)
				return
			}
			atomic.AddInt64(&admitted, 1)
			current := atomic.AddInt64(&inFlight, 1)
			for {
				previous := atomic.LoadInt64(&maxSeen)
				if current <= previous {
					break
				}
				if atomic.CompareAndSwapInt64(&maxSeen, previous, current) {
					break
				}
			}
			atomic.AddInt64(&inFlight, -1)
			admission.Release(perRequest)
		}()
	}
	close(start)
	wg.Wait()

	if admitted+refused != attempts {
		t.Fatalf("admitted(%d)+refused(%d) = %d, want %d", admitted, refused, admitted+refused, attempts)
	}
	if observed := atomic.LoadInt64(&maxSeen); observed > ceiling {
		t.Fatalf("max concurrent admissions = %d, exceeds the concurrency ceiling %d", observed, ceiling)
	}
	spent := budget.Committed()
	if uint64(spent) > budgetCap {
		t.Fatalf("committed spend %d exceeds the hard budget cap %d", spent, budgetCap)
	}
	if want := Cost(admitted * perRequest); spent != want {
		t.Fatalf("committed spend = %d, want exactly admitted(%d)*perRequest(%d) = %d",
			spent, admitted, perRequest, want)
	}
	if refused == 0 {
		t.Fatal("refused = 0, want the 500-unit budget cap to have refused some of 300 concurrent 9-unit requests")
	}
}

func TestPIPE070_AdmissionReleaseIsIdempotent(t *testing.T) {
	budget, err := NewBudgetGate(100)
	if err != nil {
		t.Fatal(err)
	}
	point, err := NewPoint(newRealAcquirer(t, 2), budget, nil)
	if err != nil {
		t.Fatal(err)
	}
	admission, err := point.Admit(context.Background(), 0, 20)
	if err != nil {
		t.Fatal(err)
	}
	admission.Release(20)
	admission.Release(9999) // second call must be a no-op
	if got := budget.Committed(); got != 20 {
		t.Fatalf("committed after a repeated Release = %d, want unchanged 20", got)
	}
}
