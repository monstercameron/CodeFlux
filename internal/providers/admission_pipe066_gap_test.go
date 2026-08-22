package providers

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// This file closes the specific PIPE-066 test gaps left after admission.go
// and admission_test.go landed: zero/negative ceilings refused with a typed
// error, context cancellation releasing a slot rather than leaking it, and a
// panicking physical attempt releasing its slot rather than walking the
// executor's effective capacity toward one. AdmissionControllerBounds... and
// RetryExecutorAdmitsEveryPhysicalAttemptThroughOneCeiling already cover
// fan-out under the ceiling and configuration-driven (not hardcoded) sizing.

// TestPIPE066_NewAdmissionControllerRefusesZeroAndNegativeCeilings proves the
// admission point itself -- the interface PIPE-069 and PIPE-070 extend --
// refuses a non-positive ceiling with the same distinguishable sentinel
// rather than silently building an unusable (zero-slot) or nonsensical
// (negative-slot) controller.
func TestPIPE066_NewAdmissionControllerRefusesZeroAndNegativeCeilings(t *testing.T) {
	for _, ceiling := range []int{0, -1, -64} {
		controller, err := NewAdmissionController(ceiling)
		if controller != nil {
			t.Errorf("NewAdmissionController(%d) returned a non-nil controller, want nil on refusal", ceiling)
		}
		if !errors.Is(err, errAdmissionMaximumConcurrency) {
			t.Errorf("NewAdmissionController(%d) err = %v, want errAdmissionMaximumConcurrency", ceiling, err)
		}
	}
}

// TestPIPE066_NewRetryExecutorRefusesNegativeConfiguredConcurrency proves the
// same refusal reaches the public constructor every provider caller actually
// uses: a negative RetryPolicy.MaximumConcurrency is configuration error, not
// "use the default", which is reserved for the zero value.
func TestPIPE066_NewRetryExecutorRefusesNegativeConfiguredConcurrency(t *testing.T) {
	executor, err := NewRetryExecutor(RetryPolicy{MaximumConcurrency: -3}, AttemptRecorderFunctions{
		Prepare:  func(context.Context, PhysicalAttempt) error { return nil },
		Complete: func(context.Context, AttemptRecord) error { return nil },
	})
	if executor != nil {
		t.Fatal("NewRetryExecutor with a negative MaximumConcurrency returned a non-nil executor")
	}
	if err == nil {
		t.Fatal("NewRetryExecutor with a negative MaximumConcurrency did not error")
	}
}

// TestPIPE066_AcquireOnAnAlreadyCanceledContextConsumesNoSlot proves a caller
// that loses the race against ctx before admission never removes a slot from
// the pool: capacity must remain exactly the configured ceiling for whoever
// asks next, not one short because a canceled waiter was still charged.
//
// The controller's sole slot is held by another caller first, so Acquire's
// internal select has no ready slots case at all -- only the canceled ctx.
// Without occupying it first, Acquire's select has both an already-closed
// ctx.Done() and an immediately available slot ready at once, and Go's
// select among several ready cases picks uniformly at random between them;
// asserting a canceled result in that shape would be an intermittently
// self-contradicting test, not a real property of the controller.
func TestPIPE066_AcquireOnAnAlreadyCanceledContextConsumesNoSlot(t *testing.T) {
	controller, err := NewAdmissionController(1)
	if err != nil {
		t.Fatal(err)
	}
	holderRelease, err := controller.Acquire(context.Background())
	if err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if release, acquireErr := controller.Acquire(ctx); !errors.Is(acquireErr, context.Canceled) || release != nil {
		t.Fatalf("Acquire(canceled ctx) = (released=%t, %v), want (released=false, context.Canceled)",
			release != nil, acquireErr)
	}

	holderRelease()

	// The sole slot must still be there once the real holder releases it: a
	// leak from the canceled Acquire above would make the very next caller
	// block forever on a one-slot controller.
	freshCtx, freshCancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer freshCancel()
	release, acquireErr := controller.Acquire(freshCtx)
	if acquireErr != nil {
		t.Fatalf("Acquire after a canceled waiter = %v, want the slot to still be available", acquireErr)
	}
	release()
}

// TestPIPE066_AdmissionControllerContextCancellationWhileQueuedReleasesNoSlotAndUnblocksOthers
// drives real goroutines: one goroutine holds the controller's only slot, a
// second is queued behind it and has its context canceled while still
// waiting, and a third then proves the first release (not the canceled
// waiter) is what admits it -- the canceled waiter must not have taken or
// held the slot in any way that starves a live request behind it.
func TestPIPE066_AdmissionControllerContextCancellationWhileQueuedReleasesNoSlotAndUnblocksOthers(t *testing.T) {
	controller, err := NewAdmissionController(1)
	if err != nil {
		t.Fatal(err)
	}
	holderRelease, err := controller.Acquire(context.Background())
	if err != nil {
		t.Fatal(err)
	}

	queuedCtx, queuedCancel := context.WithCancel(context.Background())
	queuedDone := make(chan error, 1)
	go func() {
		_, queuedErr := controller.Acquire(queuedCtx)
		queuedDone <- queuedErr
	}()
	// Give the queued goroutine time to genuinely block on the empty channel
	// before it is canceled, so this exercises the ctx.Done() branch of
	// Acquire's select rather than winning a race against it starting.
	time.Sleep(20 * time.Millisecond)
	queuedCancel()
	select {
	case queuedErr := <-queuedDone:
		if !errors.Is(queuedErr, context.Canceled) {
			t.Fatalf("queued Acquire returned %v, want context.Canceled", queuedErr)
		}
	case <-time.After(time.Second):
		t.Fatal("canceled queued Acquire never returned")
	}

	holderRelease()

	// The holder's own release, not the canceled waiter, is what must free the
	// slot: a third acquire on a fresh context proves it is available.
	thirdCtx, thirdCancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer thirdCancel()
	thirdRelease, thirdErr := controller.Acquire(thirdCtx)
	if thirdErr != nil {
		t.Fatalf("Acquire after the holder released = %v, want the slot to be available", thirdErr)
	}
	thirdRelease()
}

// TestPIPE066_RetryExecutorReleasesSlotWhenAttemptContextIsCanceled proves the
// admission slot Execute checks out for a physical attempt is released even
// when the attempt is canceled while it is genuinely holding that slot, not
// just on ordinary success or failure. The attempt function blocks until it
// observes ctx.Done(), so cancellation is delivered while the slot is
// checked out, not before Execute ever acquires one. A one-slot executor is
// used so a leak here is directly observable as the next logical request
// hanging.
func TestPIPE066_RetryExecutorReleasesSlotWhenAttemptContextIsCanceled(t *testing.T) {
	executor := retryExecutorFixture(t, RetryPolicy{
		MaximumConcurrency: 1,
	}, func(context.Context, AttemptRecord) error { return nil })

	cancelCtx, cancel := context.WithCancel(context.Background())
	attemptEntered := make(chan struct{})
	execDone := make(chan error, 1)
	go func() {
		_, execErr := executor.Execute(
			cancelCtx,
			providerRetryIdentity(t, false),
			func(attemptCtx context.Context, _ PhysicalAttempt) AttemptOutcome {
				close(attemptEntered)
				<-attemptCtx.Done()
				return AttemptOutcome{Err: attemptCtx.Err()}
			},
		)
		execDone <- execErr
	}()

	select {
	case <-attemptEntered:
	case <-time.After(time.Second):
		t.Fatal("attempt never started: the slot was never admitted")
	}
	// The attempt is now genuinely holding the executor's one and only slot.
	// Cancel while it is checked out, not before.
	cancel()

	select {
	case execErr := <-execDone:
		if !errors.Is(execErr, context.Canceled) {
			t.Fatalf("Execute canceled mid-attempt returned %v, want context.Canceled", execErr)
		}
	case <-time.After(time.Second):
		t.Fatal("Execute never returned after its attempt observed cancellation")
	}

	// The one-slot ceiling must be fully available to the next logical
	// request: if the canceled attempt above ever leaked its slot, this
	// second Execute would block waiting for admission instead of running.
	completed := make(chan struct{})
	admitCtx, admitCancel := context.WithTimeout(context.Background(), time.Second)
	defer admitCancel()
	_, execErr := executor.Execute(
		admitCtx,
		providerRetryIdentity(t, false),
		func(context.Context, PhysicalAttempt) AttemptOutcome {
			close(completed)
			return AttemptOutcome{}
		},
	)
	if execErr != nil {
		t.Fatalf("Execute after the canceled attempt = %v, want it to be admitted and succeed", execErr)
	}
	select {
	case <-completed:
	default:
		t.Fatal("second attempt never ran: the canceled attempt's slot was never released")
	}
}

// TestPIPE066_RetryExecutorReleasesSlotWhenAttemptPanics proves a panicking
// physical attempt -- from a supervisor layer that recovers it above this
// executor, so the process survives -- still releases its admission slot.
// Without the release deferred inside the same closure that runs attempt(),
// a recovered panic permanently removes one slot from the pool, and enough of
// them walk a shared executor's effective concurrency toward zero while every
// later request queues behind capacity nobody holds.
func TestPIPE066_RetryExecutorReleasesSlotWhenAttemptPanics(t *testing.T) {
	const ceiling = 2
	executor := retryExecutorFixture(t, RetryPolicy{
		MaximumConcurrency: ceiling,
	}, func(context.Context, AttemptRecord) error { return nil })

	panicOnce := func() {
		defer func() { _ = recover() }()
		_, _ = executor.Execute(
			context.Background(),
			providerRetryIdentity(t, false),
			func(context.Context, PhysicalAttempt) AttemptOutcome {
				panic("synthetic provider adapter panic")
			},
		)
	}
	// Panic on every slot the ceiling has, one at a time: if even one slot
	// leaks, the executor's capacity is permanently reduced by that many, and
	// the fan-out proof below will observe fewer than ceiling concurrently
	// admitted requests.
	for i := 0; i < ceiling; i++ {
		panicOnce()
	}

	var (
		inFlight int64
		maxSeen  int64
		wg       sync.WaitGroup
	)
	start := make(chan struct{})
	for i := 0; i < ceiling; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			_, execErr := executor.Execute(
				context.Background(),
				providerRetryIdentity(t, false),
				func(context.Context, PhysicalAttempt) AttemptOutcome {
					current := atomic.AddInt64(&inFlight, 1)
					for {
						previous := atomic.LoadInt64(&maxSeen)
						if current <= previous || atomic.CompareAndSwapInt64(&maxSeen, previous, current) {
							break
						}
					}
					time.Sleep(50 * time.Millisecond)
					atomic.AddInt64(&inFlight, -1)
					return AttemptOutcome{}
				},
			)
			if execErr != nil {
				t.Errorf("execute after prior panics: %v", execErr)
			}
		}()
	}
	close(start)
	done := make(chan struct{})
	go func() { wg.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("post-panic fan-out never completed: a panicking attempt leaked its slot")
	}
	if observed := atomic.LoadInt64(&maxSeen); observed != ceiling {
		t.Fatalf(
			"max concurrent admissions after %d prior panics = %d, want exactly the "+
				"undiminished ceiling %d: a panicking attempt leaked a slot",
			ceiling, observed, ceiling,
		)
	}
}
