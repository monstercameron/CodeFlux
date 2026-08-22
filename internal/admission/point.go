package admission

import (
	"context"
	"errors"
	"fmt"
	"sync"
)

// Acquirer is the minimal admission-point seam Point needs: something that
// blocks until a concurrency slot is admitted, or the context is done, and
// returns a release function. internal/providers.AdmissionController
// satisfies this today without admission needing to import
// internal/providers.
type Acquirer interface {
	Acquire(ctx context.Context) (func(), error)
}

var errPointAcquirerRequired = errors.New(
	"admission point requires a concurrency acquirer",
)

// Point is the single call PIPE-070 asks for: a request is admitted only
// after it has cleared forecast, then hard budget, then the concurrency
// ceiling, in that order, and a refusal at any step happens before Admit
// returns — so before the caller can perform any provider I/O — and unwinds
// every reservation already taken so a refused request leaves no partial
// hold behind.
//
// Budget and Forecast are both optional: a Point built with only an
// Acquirer enforces concurrency alone, exactly like calling the Acquirer
// directly, so a caller that does not yet have a budget or forecast cap
// configured is not forced to fabricate one.
type Point struct {
	acquirer Acquirer
	budget   *BudgetGate
	forecast *ForecastGate
}

// NewPoint builds a Point over a required Acquirer and optional budget and
// forecast gates.
func NewPoint(
	acquirer Acquirer,
	budget *BudgetGate,
	forecast *ForecastGate,
) (*Point, error) {
	if acquirer == nil {
		return nil, errPointAcquirerRequired
	}
	return &Point{acquirer: acquirer, budget: budget, forecast: forecast}, nil
}

// Admission is a live admitted request: the caller must call Release exactly
// once when the request finishes, with its actual cost, whether or not the
// request succeeded.
type Admission struct {
	once     sync.Once
	release  func()
	budget   *Reservation
	forecast *ForecastReservation
}

// Admit reserves forecastCost against the forecast gate (if configured),
// then hardBoundCost against the budget gate (if configured), then a
// concurrency slot from the acquirer, refusing before any provider I/O runs
// the moment any step does not clear, and releasing every reservation
// already taken before returning the error.
func (point *Point) Admit(
	ctx context.Context,
	forecastCost Cost,
	hardBoundCost Cost,
) (*Admission, error) {
	if point == nil {
		return nil, errors.New("admission point is required")
	}
	if point.acquirer == nil {
		return nil, errPointAcquirerRequired
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	var forecastReservation *ForecastReservation
	if point.forecast != nil {
		reservation, err := point.forecast.Reserve(forecastCost)
		if err != nil {
			return nil, err
		}
		forecastReservation = reservation
	}

	var budgetReservation *Reservation
	if point.budget != nil {
		reservation, err := point.budget.Reserve(ctx, hardBoundCost)
		if err != nil {
			if forecastReservation != nil {
				forecastReservation.Cancel()
			}
			return nil, err
		}
		budgetReservation = reservation
	}

	release, err := point.acquirer.Acquire(ctx)
	if err != nil {
		if budgetReservation != nil {
			budgetReservation.Cancel()
		}
		if forecastReservation != nil {
			forecastReservation.Cancel()
		}
		return nil, fmt.Errorf("admit through concurrency ceiling: %w", err)
	}

	return &Admission{
		release:  release,
		budget:   budgetReservation,
		forecast: forecastReservation,
	}, nil
}

// Release returns the admission's concurrency slot and settles its budget
// and forecast reservations, if any, to actualCost. It is safe to call more
// than once; only the first call has any effect.
func (admission *Admission) Release(actualCost Cost) {
	if admission == nil {
		return
	}
	admission.once.Do(func() {
		if admission.release != nil {
			admission.release()
		}
		if admission.budget != nil {
			admission.budget.Settle(actualCost)
		}
		if admission.forecast != nil {
			admission.forecast.Settle(actualCost)
		}
	})
}
