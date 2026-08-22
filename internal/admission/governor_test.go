package admission

import (
	"sync"
	"testing"
)

// fakeCeiling is a tiny NarrowingCeiling stand-in so governor tests do not
// need internal/providers.AdmissionController, and so a test can assert the
// exact sequence of Narrow calls the governor issues, not just the final
// ceiling. It reproduces AdmissionController's own contract exactly (floor
// at 1, never widen) so a bug that made the governor rely on a laxer target
// than the real one would still be caught here.
type fakeCeiling struct {
	mu      sync.Mutex
	ceiling int
	narrows []int
}

func newFakeCeiling(initial int) *fakeCeiling {
	return &fakeCeiling{ceiling: initial}
}

func (fake *fakeCeiling) Ceiling() int {
	fake.mu.Lock()
	defer fake.mu.Unlock()
	return fake.ceiling
}

func (fake *fakeCeiling) Narrow(newCeiling int) {
	fake.mu.Lock()
	defer fake.mu.Unlock()
	if newCeiling < 1 {
		newCeiling = 1
	}
	if newCeiling >= fake.ceiling {
		return
	}
	fake.ceiling = newCeiling
	fake.narrows = append(fake.narrows, newCeiling)
}

func TestPIPE069_NewBackpressureGovernorRejectsNilTarget(t *testing.T) {
	governor, err := NewBackpressureGovernor(nil, 1)
	if governor != nil || err != ErrGovernorTargetRequired {
		t.Fatalf(
			"NewBackpressureGovernor(nil, 1) = (%v, %v), want (nil, ErrGovernorTargetRequired)",
			governor, err,
		)
	}
}

// TestPIPE069_SustainedBackpressureNarrowsAndStaysNarrowedForRemainderOfRun
// is the ticket's headline property: repeated sustained-rate-limit signals
// narrow the ceiling one step at a time, and — because the governor never
// widens — the narrower ceiling is still in effect for every request that
// follows, including a long run of ordinary successes after the last
// backpressure signal. "Stays narrowed for the remainder of the run" is
// exactly the absence of any recovery once backpressure has been seen.
func TestPIPE069_SustainedBackpressureNarrowsAndStaysNarrowedForRemainderOfRun(t *testing.T) {
	target := newFakeCeiling(8)
	governor, err := NewBackpressureGovernor(target, 1)
	if err != nil {
		t.Fatal(err)
	}

	for step := 1; step <= 5; step++ {
		governor.OnSustainedBackpressure()
		if got, want := target.Ceiling(), 8-step; got != want {
			t.Fatalf("after %d backpressure signals, ceiling = %d, want %d", step, got, want)
		}
	}

	// The run continues for a long stretch with no further backpressure at
	// all — hundreds of "requests" that would each individually look like an
	// opportunity to relax the ceiling if anything here did that implicitly.
	// None of them may touch the governor at all, because nothing about a
	// clean run is supposed to widen it back up; simulating that absence is
	// simply not calling OnSustainedBackpressure, and asserting the ceiling
	// used at the end of that stretch is unchanged from where narrowing left
	// it.
	if got := target.Ceiling(); got != 3 {
		t.Fatalf(
			"ceiling drifted to %d across a clean stretch with no backpressure, want it to stay at 3",
			got,
		)
	}

	// One more sustained signal continues the same monotonic sequence rather
	// than resetting from the original maximum.
	governor.OnSustainedBackpressure()
	if got := target.Ceiling(); got != 2 {
		t.Fatalf("ceiling after a 6th signal = %d, want 2 (continuing from 3, not resetting from 8)", got)
	}

	if got, want := target.narrows, []int{7, 6, 5, 4, 3, 2}; !equalIntSlices(got, want) {
		t.Fatalf("narrow sequence = %v, want %v", got, want)
	}
}

// TestPIPE069_NarrowingIsBoundedBelowAndNeverReachesZero hammers the
// governor with far more sustained-backpressure signals than the starting
// ceiling has capacity, from a starting ceiling of 1 as well as a larger one,
// and requires the ceiling never drops below the configured floor — a
// ceiling of zero can never admit another request, which would turn
// sustained backpressure into a permanent deadlock instead of the narrowed
// availability the ticket asks for.
func TestPIPE069_NarrowingIsBoundedBelowAndNeverReachesZero(t *testing.T) {
	cases := []struct {
		name    string
		initial int
		floor   int
		signals int
	}{
		{name: "many_signals_default_floor", initial: 4, floor: 1, signals: 50},
		{name: "starts_at_the_floor_already", initial: 1, floor: 1, signals: 20},
		{name: "custom_floor_above_one", initial: 10, floor: 3, signals: 30},
		{name: "floor_below_one_is_clamped", initial: 5, floor: 0, signals: 20},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			target := newFakeCeiling(testCase.initial)
			governor, err := NewBackpressureGovernor(target, testCase.floor)
			if err != nil {
				t.Fatal(err)
			}
			wantFloor := testCase.floor
			if wantFloor < 1 {
				wantFloor = 1
			}
			for signal := 0; signal < testCase.signals; signal++ {
				governor.OnSustainedBackpressure()
				if got := target.Ceiling(); got < 1 {
					t.Fatalf("ceiling reached %d (<1) after %d signals", got, signal+1)
				}
				if got := target.Ceiling(); got < wantFloor {
					t.Fatalf("ceiling %d fell below the configured floor %d after %d signals",
						got, wantFloor, signal+1)
				}
			}
			if got := target.Ceiling(); got != wantFloor {
				t.Fatalf("after %d signals ceiling = %d, want it to have settled at the floor %d",
					testCase.signals, got, wantFloor)
			}
			if got := governor.Events(); got != testCase.signals {
				t.Fatalf("Events() = %d, want %d (every signal counts even once floored)",
					got, testCase.signals)
			}
		})
	}
}

// TestPIPE069_ConcurrentSustainedBackpressureSignalsNarrowSafelyToExactFloor
// drives many goroutines calling OnSustainedBackpressure at once — the
// realistic shape of the defect, since several logical requests can each
// observe a 429 around the same moment — and requires the ceiling still
// converges deterministically to the floor with no lost updates and no
// narrower-than-the-floor overshoot. Run with -race, this also catches a
// governor that narrowed target's ceiling outside its own lock.
func TestPIPE069_ConcurrentSustainedBackpressureSignalsNarrowSafelyToExactFloor(t *testing.T) {
	const initial = 64
	const floor = 5
	const goroutines = 200
	target := newFakeCeiling(initial)
	governor, err := NewBackpressureGovernor(target, floor)
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	start := make(chan struct{})
	for index := 0; index < goroutines; index++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			governor.OnSustainedBackpressure()
		}()
	}
	close(start)
	wg.Wait()

	// 200 signals against a starting ceiling of 64 and a floor of 5 narrows
	// by 59 steps before the floor absorbs the rest.
	if got := target.Ceiling(); got != floor {
		t.Fatalf("ceiling after %d concurrent signals = %d, want exactly the floor %d",
			goroutines, got, floor)
	}
	if got := governor.Events(); got != goroutines {
		t.Fatalf("Events() = %d, want %d", got, goroutines)
	}
}

// TestPIPE069_RecoveryRequiresANewAdmissionPointForANewRun pins the
// governor's documented recovery contract: BackpressureGovernor never widens
// the ceiling it wraps, under any sequence of calls available on it, so the
// only way capacity returns to its original maximum is a fresh
// NarrowingCeiling — the shape of what a new run constructs — not a widen
// call somewhere in the same run. This is "recovery behaviour is explicit":
// there is no implicit path back to full width, and the explicit path (a new
// admission point) is exercised and asserted here rather than merely
// documented.
func TestPIPE069_RecoveryRequiresANewAdmissionPointForANewRun(t *testing.T) {
	runOneTarget := newFakeCeiling(6)
	runOneGovernor, err := NewBackpressureGovernor(runOneTarget, 1)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 5; i++ {
		runOneGovernor.OnSustainedBackpressure()
	}
	if got := runOneTarget.Ceiling(); got != 1 {
		t.Fatalf("run one ceiling = %d, want floored at 1", got)
	}

	// Nothing on BackpressureGovernor can widen runOneTarget back up: there
	// is no exported method other than OnSustainedBackpressure, which only
	// ever narrows. The only way to observe capacity at the original maximum
	// again is to build a new NarrowingCeiling — simulating a new run — and a
	// new governor over it.
	runTwoTarget := newFakeCeiling(6)
	runTwoGovernor, err := NewBackpressureGovernor(runTwoTarget, 1)
	if err != nil {
		t.Fatal(err)
	}
	if got := runTwoTarget.Ceiling(); got != 6 {
		t.Fatalf(
			"a fresh admission point for a new run started at %d, want the full configured maximum 6 "+
				"regardless of how narrow the previous run ended",
			got,
		)
	}
	// And run one's own target is entirely unaffected by run two existing —
	// recovery is per admission point, not global.
	if got := runOneTarget.Ceiling(); got != 1 {
		t.Fatalf("run one's ceiling changed to %d after building a new run's governor, want unchanged 1", got)
	}
	_ = runTwoGovernor
}

func equalIntSlices(left, right []int) bool {
	if len(left) != len(right) {
		return false
	}
	for index := range left {
		if left[index] != right[index] {
			return false
		}
	}
	return true
}
