package admission

import (
	"errors"
	"sync"
)

// ErrGovernorTargetRequired is returned by NewBackpressureGovernor when no
// ceiling to narrow was supplied.
var ErrGovernorTargetRequired = errors.New(
	"backpressure governor requires a narrowing ceiling to narrow",
)

// NarrowingCeiling is the minimal admission-point seam PIPE-069 needs: a
// concurrency ceiling that can be read and monotonically narrowed.
// internal/providers.AdmissionController satisfies this today without
// admission needing to import internal/providers.
type NarrowingCeiling interface {
	// Ceiling returns the current configured maximum concurrency.
	Ceiling() int
	// Narrow lowers the ceiling to at most newCeiling. Implementations are
	// expected to be monotonically decreasing (a newCeiling at or above the
	// current ceiling is a no-op) and to floor at 1, matching
	// internal/providers.AdmissionController.Narrow.
	Narrow(newCeiling int)
}

// BackpressureGovernor is PIPE-069: narrow the concurrency ceiling for the
// remainder of the run under sustained rate limiting, instead of retrying at
// full width into a limit.
//
// It is a thin, independently testable policy layered on top of a
// NarrowingCeiling: each call to OnSustainedBackpressure retires exactly one
// slot of capacity, floored so the ceiling can never reach zero and deadlock
// every future request. It holds its own lock so concurrent backpressure
// signals from multiple in-flight logical requests narrow safely rather than
// racing each other's read-modify-write of the ceiling.
//
// Recovery is explicit, not automatic: BackpressureGovernor has no widen
// method, on purpose. The ceiling narrows monotonically for the life of the
// NarrowingCeiling it wraps, exactly matching "for the remainder of the run"
// — capacity returns to the configured maximum only when a new run begins
// and constructs a new NarrowingCeiling (and, typically, a new
// BackpressureGovernor over it). A caller that wants recovery mid-run must
// build that policy explicitly on top of this one; nothing here manufactures
// it implicitly.
type BackpressureGovernor struct {
	mu             sync.Mutex
	target         NarrowingCeiling
	floor          int
	events         int
	lastNarrowedTo int
}

// NewBackpressureGovernor builds a governor over target. floor is the lowest
// ceiling OnSustainedBackpressure will ever narrow to; floor below 1 is
// clamped to 1, since a ceiling of zero can never admit another request and
// PIPE-069 requires narrowing to stay bounded below.
func NewBackpressureGovernor(
	target NarrowingCeiling,
	floor int,
) (*BackpressureGovernor, error) {
	if target == nil {
		return nil, ErrGovernorTargetRequired
	}
	if floor < 1 {
		floor = 1
	}
	return &BackpressureGovernor{target: target, floor: floor}, nil
}

// OnSustainedBackpressure narrows the ceiling by exactly one step in
// response to one sustained-backpressure signal (a rate-limited or overload
// response, per internal/providers.isProviderBackpressureFailure's
// vocabulary), never going below the configured floor. Calling it
// concurrently from many goroutines is safe: each signal narrows the ceiling
// by exactly one from whatever the ceiling actually was at the moment it ran,
// so N concurrent signals narrow the ceiling by at most N steps in total,
// never fewer through a lost update and never more.
func (governor *BackpressureGovernor) OnSustainedBackpressure() {
	if governor == nil {
		return
	}
	governor.mu.Lock()
	defer governor.mu.Unlock()
	current := governor.target.Ceiling()
	next := current - 1
	if next < governor.floor {
		next = governor.floor
	}
	governor.target.Narrow(next)
	governor.events++
	governor.lastNarrowedTo = next
}

// Events reports how many sustained-backpressure signals this governor has
// processed, for observability and testing — it is not itself the ceiling,
// since a signal received once the floor is already reached still counts as
// a signal even though the ceiling does not move further.
func (governor *BackpressureGovernor) Events() int {
	if governor == nil {
		return 0
	}
	governor.mu.Lock()
	defer governor.mu.Unlock()
	return governor.events
}

// Floor reports the lowest ceiling this governor will ever narrow to.
func (governor *BackpressureGovernor) Floor() int {
	if governor == nil {
		return 0
	}
	return governor.floor
}
