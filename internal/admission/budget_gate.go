package admission

import (
	"context"
	"errors"
	"fmt"
	"sync"
)

// Cost is a non-negative spend magnitude in whatever single unit the caller
// has already normalized every request's cost to before calling Reserve —
// for example minor currency units of one fixed currency, or a provider's
// own billed-token-cost points. BudgetGate deliberately does not know about
// currencies, pricing tables, or storage, matching
// internal/providers.AdmissionController's own "independent of the pricing,
// budget, and storage packages" design: it enforces one numeric cap
// atomically, and the caller is responsible for producing a comparable Cost
// for every request it admits through the same gate.
type Cost uint64

// ErrBudgetCapExceeded is returned before any provider I/O runs when
// admitting a request would push committed spend past the gate's cap. No
// state changes when it is returned: the gate's committed total is exactly
// what it was before the refused call.
type ErrBudgetCapExceeded struct {
	Requested Cost
	Committed Cost
	Cap       Cost
}

func (err *ErrBudgetCapExceeded) Error() string {
	return fmt.Sprintf(
		"provider budget cap exceeded: requested %d would bring committed "+
			"spend from %d to %d, cap is %d",
		err.Requested, err.Committed, uint64(err.Committed)+uint64(err.Requested), err.Cap,
	)
}

var errBudgetGateRequired = errors.New("budget gate is required")

// BudgetGate is PIPE-070's hard-budget half: enforce budget at the admission
// point so concurrent stages cannot each believe they are inside the cap
// while collectively exceeding it.
//
// The defect this closes is a check-then-act race: if every stage reads
// "committed spend so far" and separately decides it has headroom, two
// stages can both read the same under-cap total, both decide to proceed, and
// together spend past the cap even though each one individually looked fine
// at the moment it checked. BudgetGate closes that by making the check and
// the commit the same atomic step under one mutex — Reserve either commits
// the requested amount and returns a live Reservation, or refuses and
// commits nothing, and no caller ever observes a state in between.
type BudgetGate struct {
	mu        sync.Mutex
	cap       Cost
	committed Cost
}

// NewBudgetGate builds a gate with a positive hard cap.
func NewBudgetGate(cap Cost) (*BudgetGate, error) {
	if cap == 0 {
		return nil, errors.New("budget gate cap must be positive")
	}
	return &BudgetGate{cap: cap}, nil
}

// Reserve atomically admits amount against the gate's remaining headroom
// before any provider I/O runs. On success it returns a Reservation the
// caller must settle exactly once, by calling either Settle with the
// request's actual cost once it is known, or Cancel if the request never
// ran. On refusal it returns *ErrBudgetCapExceeded and changes no state —
// the caller must not perform the provider I/O the reservation would have
// covered.
func (gate *BudgetGate) Reserve(ctx context.Context, amount Cost) (*Reservation, error) {
	if gate == nil {
		return nil, errBudgetGateRequired
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	gate.mu.Lock()
	defer gate.mu.Unlock()
	if gate.committed+amount > gate.cap {
		return nil, &ErrBudgetCapExceeded{
			Requested: amount, Committed: gate.committed, Cap: gate.cap,
		}
	}
	gate.committed += amount
	return &Reservation{gate: gate, amount: amount}, nil
}

// Committed reports the gate's current committed spend.
func (gate *BudgetGate) Committed() Cost {
	if gate == nil {
		return 0
	}
	gate.mu.Lock()
	defer gate.mu.Unlock()
	return gate.committed
}

// Cap reports the gate's configured hard cap.
func (gate *BudgetGate) Cap() Cost {
	if gate == nil {
		return 0
	}
	return gate.cap
}

// Reservation is a live hold against a BudgetGate's cap. It must be settled
// exactly once; a second Settle or Cancel call, or a Cancel after a Settle,
// is a safe no-op rather than a double release.
type Reservation struct {
	mu      sync.Mutex
	gate    *BudgetGate
	amount  Cost
	settled bool
}

// Settle trues the reservation up to the request's actual cost, which may be
// less than what was reserved (the request finished cheaper than its
// approved bound) or more (billed usage that already happened is recorded
// against the gate rather than silently dropped, mirroring the
// coordinator-level ledger's ErrProviderBudgetBoundExceeded treatment: an
// over-bound settlement is still recorded, and it is what pushes the gate
// over its cap for whoever asks next — it is not swallowed to keep the
// books looking clean).
func (reservation *Reservation) Settle(actual Cost) {
	if reservation == nil {
		return
	}
	reservation.resolve(actual)
}

// Cancel releases the full reservation because the request it was held for
// never ran.
func (reservation *Reservation) Cancel() {
	if reservation == nil {
		return
	}
	reservation.resolve(0)
}

func (reservation *Reservation) resolve(actual Cost) {
	reservation.mu.Lock()
	defer reservation.mu.Unlock()
	if reservation.settled {
		return
	}
	reservation.settled = true
	gate := reservation.gate
	gate.mu.Lock()
	defer gate.mu.Unlock()
	// committed -= reserved, then += actual, computed in a wider signed type
	// so a Settle(0) (the Cancel path) can never underflow the unsigned
	// Cost even transiently.
	remaining := int64(gate.committed) - int64(reservation.amount) + int64(actual)
	if remaining < 0 {
		remaining = 0
	}
	gate.committed = Cost(remaining)
}
