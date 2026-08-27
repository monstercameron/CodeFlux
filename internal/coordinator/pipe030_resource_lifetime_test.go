package coordinator

import (
	"context"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

// noopVerificationRunner never actually shells out; used wherever a test
// wants checkResourceLifetimeWithRunner's dynamic half to run harmlessly (or
// to prove it was never reached at all, paired with a growth stub that
// fails the test if invoked).
func noopVerificationRunner(
	context.Context, string, string, []string, time.Duration,
) (string, bool, bool, error) {
	return "", true, false, nil
}

// noGrowthStub is a growth measurer that reports a clean repetition, used to
// isolate the static half of checkResourceLifetimeWithRunner from the real
// (and slower) dynamic half in a test that is only about the static claim.
func noGrowthStub(int, func()) resourceGrowthReport {
	return resourceGrowthReport{Detail: "stub: no growth"}
}

// growingStub is a growth measurer that always reports growth, used to prove
// the dynamic half's verdict actually reaches the stage's own outcome.
func growingStub(int, func()) resourceGrowthReport {
	return resourceGrowthReport{
		GoroutineGrowing: true,
		Detail:           "stub: goroutines 1 -> 21 over 20 repetition(s) (growth 20, flagged=true)",
	}
}

// TestPIPE030_ReleasedOnEveryPathHolds is the ticket's own first case: a
// resource released on all paths passes. The acquisition guard is the
// canonical `f, err := os.Open(name); if err != nil { return err }`, and the
// defer registered immediately after it covers every later return,
// including a second, unrelated error check further down the function --
// exactly the shape a linear read of the source, and this stage's static
// analysis, both recognize as safe.
func TestPIPE030_ReleasedOnEveryPathHolds(t *testing.T) {
	worktree := writeWorktree(t, map[string]string{
		"lib.go": `package lib

import "os"

func readAll(name string) ([]byte, error) {
	f, err := os.Open(name)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	buf := make([]byte, info.Size())
	_, err = f.Read(buf)
	if err != nil {
		return nil, err
	}
	return buf, nil
}
`,
	})

	// The growth stub reports a stub result rather than a fake failure, so
	// this test's PASS is a genuine assertion about the static half; the
	// dynamic half is exercised by its own tests below.
	outcome := checkResourceLifetimeWithRunner(
		t.Context(), worktree, noopVerificationRunner, noGrowthStub)
	if !outcome.Held {
		t.Fatalf("expected held, got broke/skipped: %s", outcome.Detail)
	}
	if outcome.Skipped {
		t.Fatal("a real declared resource was reported skipped")
	}
	declared, _ := outcome.Evidence["resources_examined"].(int)
	if declared != 1 {
		t.Fatalf("evidence names %d declared resource(s), want 1: %#v",
			declared, outcome.Evidence)
	}
}

// TestPIPE030_ReleasedOnlyOnHappyPathFailsAndNamesTheMissingPath is the
// ticket's own second case: a resource released only on the happy path
// fails and names the missing path. `defer f.Close()` is registered only
// after the SECOND error check, so the second check's own early return
// leaks `f` -- a real, common Go bug shape, not a contrived one.
//
// This also proves the two techniques are properly wedged together: the
// growth stub passed in fails the test if it is ever called, which it must
// not be once the static half has already found a violation.
func TestPIPE030_ReleasedOnlyOnHappyPathFailsAndNamesTheMissingPath(t *testing.T) {
	worktree := writeWorktree(t, map[string]string{
		"lib.go": `package lib

import "os"

func readAll(name string) ([]byte, error) {
	f, err := os.Open(name)
	if err != nil {
		return nil, err
	}
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	defer f.Close()
	buf := make([]byte, info.Size())
	_, err = f.Read(buf)
	if err != nil {
		return nil, err
	}
	return buf, nil
}
`,
	})

	dynamicHalfCalled := false
	failIfCalled := func(int, func()) resourceGrowthReport {
		dynamicHalfCalled = true
		return resourceGrowthReport{}
	}

	outcome := checkResourceLifetimeWithRunner(
		t.Context(), worktree, noopVerificationRunner, failIfCalled)
	if outcome.Held {
		t.Fatal("a resource released only on the happy path was held")
	}
	if outcome.Skipped {
		t.Fatal("a real leak was reported skipped rather than failed")
	}
	if dynamicHalfCalled {
		t.Fatal("the dynamic half ran after the static half already found a violation")
	}
	if !strings.Contains(outcome.Detail, "readAll") || !strings.Contains(outcome.Detail, "f") {
		t.Fatalf("detail does not name the leaking resource: %q", outcome.Detail)
	}
	if !strings.Contains(outcome.Detail, "unreleased") {
		t.Fatalf("detail does not name the missing release: %q", outcome.Detail)
	}
	violations, _ := outcome.Evidence["resource_violations"].([]string)
	if len(violations) != 1 {
		t.Fatalf("evidence names %d violation(s), want 1: %#v", len(violations), outcome.Evidence)
	}
}

// TestPIPE030_ZeroDeclaredResourcesReportsHonestly is the ticket's own third
// case: a program with zero declared resources reports honestly rather than
// failing.
func TestPIPE030_ZeroDeclaredResourcesReportsHonestly(t *testing.T) {
	worktree := writeWorktree(t, map[string]string{
		"lib.go": `package lib

func Add(a, b int) int {
	return a + b
}
`,
	})

	failIfCalled := func(int, func()) resourceGrowthReport {
		t.Fatal("the dynamic half ran with no declared resource to verify")
		return resourceGrowthReport{}
	}

	outcome := checkResourceLifetimeWithRunner(
		t.Context(), worktree, noopVerificationRunner, failIfCalled)
	if outcome.Held {
		t.Fatal("a program with no declared resource was held rather than skipped")
	}
	if !outcome.Skipped {
		t.Fatalf("a program with no declared resource was failed rather than skipped: %s",
			outcome.Detail)
	}
}

// TestPIPE030_DirectCallCancelPatternIsRecognized broadens the static
// detector's coverage past a plain `x.Close()`: a captured
// context.CancelFunc released by calling the variable itself, covered by an
// unconditional defer, is also recognized as released on every path.
func TestPIPE030_DirectCallCancelPatternIsRecognized(t *testing.T) {
	worktree := writeWorktree(t, map[string]string{
		"lib.go": `package lib

import "context"

func run(parent context.Context) error {
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	_ = ctx
	return nil
}
`,
	})

	outcome := checkResourceLifetimeWithRunner(
		t.Context(), worktree, noopVerificationRunner, noGrowthStub)
	if !outcome.Held {
		t.Fatalf("expected held, got: %s", outcome.Detail)
	}
	declared, _ := outcome.Evidence["resources_examined"].(int)
	if declared != 1 {
		t.Fatalf("evidence names %d declared resource(s), want 1: %#v",
			declared, outcome.Evidence)
	}
}

// TestPIPE030_DynamicGrowthFailsTheStageAfterStaticPasses proves the dynamic
// half's own verdict actually reaches the stage's outcome: a resource
// released on every path (the static half holds) still fails the stage
// overall when the growth measurer reports unreclaimed growth.
func TestPIPE030_DynamicGrowthFailsTheStageAfterStaticPasses(t *testing.T) {
	worktree := writeWorktree(t, map[string]string{
		"lib.go": `package lib

import "os"

func readAll(name string) ([]byte, error) {
	f, err := os.Open(name)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return nil, nil
}
`,
	})

	outcome := checkResourceLifetimeWithRunner(
		t.Context(), worktree, noopVerificationRunner, growingStub)
	if outcome.Held {
		t.Fatal("a stage with growth reported by the dynamic half was held")
	}
	if outcome.Skipped {
		t.Fatal("a real declared resource with reported growth was skipped")
	}
	if !strings.Contains(outcome.Detail, "growth") {
		t.Fatalf("detail does not mention growth: %q", outcome.Detail)
	}
}

// TestPIPE030_LeakedGoroutineUnderRepetitionIsDetected is the ticket's own
// fourth case: a leaked goroutine under repetition is detected. Every call
// leaks one goroutine blocked on a channel receive; growth must track the
// repetition count. The leaked goroutines are this test's own responsibility
// (AGENTS.md: every background goroutine has an owner, a cancellation path,
// and a test) -- closing stop releases every one of them once the
// measurement the test needs has already been taken, and the test waits,
// bounded, for the goroutine count to fall back before returning.
func TestPIPE030_LeakedGoroutineUnderRepetitionIsDetected(t *testing.T) {
	baseline := runtime.NumGoroutine()
	stop := make(chan struct{})
	var wg sync.WaitGroup
	leakOneGoroutine := func() {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-stop
		}()
	}

	report := measureResourceGrowth(20, leakOneGoroutine)

	close(stop)
	wg.Wait()
	deadline := time.Now().Add(2 * time.Second)
	for runtime.NumGoroutine() > baseline && time.Now().Before(deadline) {
		runtime.Gosched()
	}

	if !report.GoroutineGrowing {
		t.Fatalf("a goroutine leaked once per repetition was not flagged: %s", report.Detail)
	}
	if report.GoroutineGrowth < 10 {
		t.Fatalf("goroutine growth is %d over 20 repetitions, want it to scale with repetition: %s",
			report.GoroutineGrowth, report.Detail)
	}
}

// TestPIPE030_GrowthThresholdDoesNotFalsePositiveOnGCJitter is the ticket's
// own fifth case: the growth threshold does not false-positive on ordinary
// GC jitter. The action allocates and immediately discards garbage on every
// call -- real allocator churn, forcibly collected before each sample -- and
// must not be flagged as either a goroutine or a heap leak.
func TestPIPE030_GrowthThresholdDoesNotFalsePositiveOnGCJitter(t *testing.T) {
	churnGarbage := func() {
		garbage := make([][]byte, 64)
		for i := range garbage {
			garbage[i] = make([]byte, 8*1024)
			garbage[i][0] = byte(i)
		}
		_ = garbage
	}

	report := measureResourceGrowth(20, churnGarbage)

	if report.GoroutineGrowing {
		t.Fatalf("ordinary allocation churn was flagged as a goroutine leak: %s", report.Detail)
	}
	if report.HeapGrowing {
		t.Fatalf("ordinary allocation churn was flagged as a heap leak: %s", report.Detail)
	}
}
