package admission

import (
	"errors"
	"fmt"
	"sync"
)

// ErrForecastCapExceeded is returned before any provider I/O runs when
// admitting a request would push projected spend past the forecast gate's
// cap. It is a distinct type from *ErrBudgetCapExceeded on purpose: a
// forecast breach ("this run is projected to cost more than planned") and a
// hard-budget breach ("this request would spend money that was never
// approved") are different facts, and a caller must be able to tell them
// apart with errors.As rather than by string-matching an error message.
type ErrForecastCapExceeded struct {
	Requested Cost
	Projected Cost
	Cap       Cost
}

func (err *ErrForecastCapExceeded) Error() string {
	return fmt.Sprintf(
		"provider forecast cap exceeded: requested %d would bring projected "+
			"spend from %d to %d, forecast cap is %d",
		err.Requested, err.Projected, uint64(err.Projected)+uint64(err.Requested), err.Cap,
	)
}

var errForecastGateRequired = errors.New("forecast gate is required")

// ForecastGate is PIPE-070's forecast half: enforce a look-ahead projection
// at the admission point, separately from BudgetGate's hard-budget
// enforcement.
//
// Where BudgetGate reserves each request's already-approved, hard usage
// bound (what ExecuteBudgetedProviderRequest.ApprovedUsagePerAttempt
// documents as "a hard usage bound, not the forecast"), ForecastGate reserves
// each request's estimated cost against a separate cap and a separate
// running total — the same shape of atomic check-and-commit BudgetGate uses,
// applied to a different number. Keeping the two totals independent is what
// lets a caller run a tighter forecast cap as an early warning without it
// ever being confused for, or substituting for, the hard cap that actually
// bounds what can be spent: a request can clear the forecast gate and still
// be refused by the budget gate, and the reverse, and each refusal is its
// own typed error.
type ForecastGate struct {
	mu        sync.Mutex
	cap       Cost
	projected Cost
}

// NewForecastGate builds a gate with a positive forecast cap.
func NewForecastGate(cap Cost) (*ForecastGate, error) {
	if cap == 0 {
		return nil, errors.New("forecast gate cap must be positive")
	}
	return &ForecastGate{cap: cap}, nil
}

// ForecastReservation is a live hold against a ForecastGate's cap.
type ForecastReservation struct {
	mu      sync.Mutex
	gate    *ForecastGate
	amount  Cost
	settled bool
}

// Reserve atomically admits a forecasted amount against the gate's remaining
// projected headroom. On success it returns a ForecastReservation the caller
// must settle exactly once. On refusal it returns *ErrForecastCapExceeded
// and changes no state.
func (gate *ForecastGate) Reserve(amount Cost) (*ForecastReservation, error) {
	if gate == nil {
		return nil, errForecastGateRequired
	}
	gate.mu.Lock()
	defer gate.mu.Unlock()
	if gate.projected+amount > gate.cap {
		return nil, &ErrForecastCapExceeded{
			Requested: amount, Projected: gate.projected, Cap: gate.cap,
		}
	}
	gate.projected += amount
	return &ForecastReservation{gate: gate, amount: amount}, nil
}

// Projected reports the gate's current projected spend.
func (gate *ForecastGate) Projected() Cost {
	if gate == nil {
		return 0
	}
	gate.mu.Lock()
	defer gate.mu.Unlock()
	return gate.projected
}

// Cap reports the gate's configured forecast cap.
func (gate *ForecastGate) Cap() Cost {
	if gate == nil {
		return 0
	}
	return gate.cap
}

// Settle trues the forecast reservation up to actual, mirroring
// Reservation.Settle: a forecast that ran cheaper or dearer than projected
// corrects the running total rather than leaving stale headroom behind for
// the next admission decision.
func (reservation *ForecastReservation) Settle(actual Cost) {
	if reservation == nil {
		return
	}
	reservation.resolve(actual)
}

// Cancel releases the full forecast reservation because the request it was
// held for never ran.
func (reservation *ForecastReservation) Cancel() {
	if reservation == nil {
		return
	}
	reservation.resolve(0)
}

func (reservation *ForecastReservation) resolve(actual Cost) {
	reservation.mu.Lock()
	defer reservation.mu.Unlock()
	if reservation.settled {
		return
	}
	reservation.settled = true
	gate := reservation.gate
	gate.mu.Lock()
	defer gate.mu.Unlock()
	remaining := int64(gate.projected) - int64(reservation.amount) + int64(actual)
	if remaining < 0 {
		remaining = 0
	}
	gate.projected = Cost(remaining)
}
