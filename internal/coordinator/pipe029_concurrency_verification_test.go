package coordinator

import (
	"context"
	"fmt"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"codeflux.dev/codeflux/internal/pipeline"
)

// TestPIPE029_ProgramDeclaringNoConcurrencyReportsNotRequired proves the
// TESTS-bar case "a program declaring no concurrency reports not-required":
// PIPE-025's own zero-value ConcurrencyModel -- no ConcurrentUnit, no
// SharedItem -- is a fully sequential program's honest declaration, and this
// stage answers it with skipped rather than treating it as an untested claim.
func TestPIPE029_ProgramDeclaringNoConcurrencyReportsNotRequired(t *testing.T) {
	execution := &AgentExecution{}
	outcome := execution.checkConcurrencyVerification(
		context.Background(), t.TempDir(), pipeline.ConcurrencyModel{}, nil, 0, 0, nil)

	if !outcome.Skipped {
		t.Fatalf("outcome = %+v, want Skipped for a model with no units and no shared state", outcome)
	}
	if outcome.Held {
		t.Fatalf("outcome = %+v, want Held false alongside Skipped -- not-required is not a pass", outcome)
	}
	if !strings.Contains(outcome.Detail, "not-required") {
		t.Fatalf("detail = %q, want it to say not-required", outcome.Detail)
	}
}

// atomicCheckThenAct is the CORRECT fixture: the check and the act are one
// critical section under a single mutex acquisition, so "record at most
// once" is genuinely atomic no matter how the two goroutines below are
// scheduled.
type atomicCheckThenAct struct {
	mu       sync.Mutex
	recorded bool
	value    int
}

func (c *atomicCheckThenAct) attempt() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.recorded {
		c.recorded = true
		c.value++
	}
}

// brokenCheckThenAct is the BROKEN fixture, deliberately shaped after the
// exact defect pipe025_concurrency_model.go's own doc comment names as this
// repository's live example: pipelineLedger.recordMeasured's "already
// recorded" read happens under a mutex and the claim is set only after a
// second, separate step, so the check and the act are individually race-free
// but the sequence between them is not atomic.
type brokenCheckThenAct struct {
	mu       sync.Mutex
	recorded bool
	value    int
}

// attempt reads `recorded` under the lock, releases it, waits on release
// (an injected scheduling point, not a timing guess), and only then decides
// whether to act. Two callers racing this method can therefore both observe
// recorded == false before either one sets it.
func (c *brokenCheckThenAct) attempt(release <-chan struct{}) {
	c.mu.Lock()
	already := c.recorded
	c.mu.Unlock()
	<-release
	if !already {
		c.mu.Lock()
		c.recorded = true
		c.value++
		c.mu.Unlock()
	}
}

// runTwoWayRace launches two goroutines against attempt, using a
// sync.WaitGroup as an injected scheduling point (PIPE-029's chosen
// technique: a deterministic interleaving harness, not sleep-based timing)
// to guarantee both goroutines complete their read of `recorded` before
// either is allowed to act. This makes the broken fixture's violation
// reproduce on every single call, not merely often.
func runTwoWayRace(counter *brokenCheckThenAct) int {
	var arrived sync.WaitGroup
	arrived.Add(2)
	release := make(chan struct{})
	var wait sync.WaitGroup
	for i := 0; i < 2; i++ {
		wait.Add(1)
		go func() {
			defer wait.Done()
			counter.mu.Lock()
			already := counter.recorded
			counter.mu.Unlock()
			_ = already
			arrived.Done()
			<-release
			if !already {
				counter.mu.Lock()
				counter.recorded = true
				counter.value++
				counter.mu.Unlock()
			}
		}()
	}
	arrived.Wait()
	close(release)
	wait.Wait()
	return counter.value
}

// TestPIPE029_HeldAtomicityClaimPassesUnderInterleaving proves the
// TESTS-bar case "a declared ordering claim that holds passes" for an
// atomicity claim: the correct fixture's own critical section makes
// "recorded at most once" genuinely atomic, so every one of the launched
// interleavings holds and the stage reports Held.
func TestPIPE029_HeldAtomicityClaimPassesUnderInterleaving(t *testing.T) {
	probe := func(seed int64) error {
		counter := &atomicCheckThenAct{}
		var wait sync.WaitGroup
		for i := 0; i < 2; i++ {
			wait.Add(1)
			go func() {
				defer wait.Done()
				counter.attempt()
			}()
		}
		wait.Wait()
		if counter.value != 1 {
			return fmt.Errorf("recorded %d times, want exactly 1", counter.value)
		}
		return nil
	}

	model := pipeline.ConcurrencyModel{
		Units:  []pipeline.ConcurrentUnit{{Name: "writerA", Description: "test fixture"}, {Name: "writerB", Description: "test fixture"}},
		Shared: []pipeline.SharedItem{{Name: "counter", Description: "test fixture"}},
		Atomicity: []pipeline.AtomicityClaim{{
			Shared:      "counter",
			Requirement: "recording must happen at most once even under concurrent attempts",
		}},
	}
	probes := map[string]ClaimProbe{concurrencyClaimKey("atomicity", "counter"): probe}

	execution := &AgentExecution{}
	outcome := execution.checkConcurrencyVerification(
		context.Background(), t.TempDir(), model, probes, 32, 1, nil)

	if !outcome.Held {
		t.Fatalf("outcome = %+v, want Held for a genuinely atomic fixture", outcome)
	}
	if outcome.Skipped {
		t.Fatalf("outcome = %+v, want Skipped false for a fully measured, passing claim", outcome)
	}
	claims, ok := outcome.Evidence["claims"].([]ClaimOutcome)
	if !ok || len(claims) != 1 {
		t.Fatalf("evidence claims = %#v, want exactly one ClaimOutcome", outcome.Evidence["claims"])
	}
	if claims[0].Evidence.Status != ResourceMeasured || !claims[0].Held {
		t.Fatalf("claim = %+v, want Status measured and Held true", claims[0])
	}
	if err := claims[0].Evidence.Validate(); err != nil {
		t.Fatalf("claim evidence fails its own Validate: %v", err)
	}
}

// TestPIPE029_ViolatedAtomicityClaimFailsAndNamesTheClaim proves the
// TESTS-bar case "one that is violated under interleaving fails and names
// the claim". runTwoWayRace's injected scheduling point guarantees the
// broken fixture's check-then-act defect reproduces on every call, so this
// is a deterministic discrimination proof, not a flaky one: reverting the
// fixture to atomicCheckThenAct's shape (proven passing just above) is the
// same discrimination pair PROVE DISCRIMINATION asks for, expressed as two
// independent tests over two independent fixtures rather than a break/
// revert of shared production code, because the claim being tested here is
// the interleaving harness's own discrimination power, not a guard line in
// a file other sessions share.
func TestPIPE029_ViolatedAtomicityClaimFailsAndNamesTheClaim(t *testing.T) {
	probe := func(seed int64) error {
		counter := &brokenCheckThenAct{}
		if value := runTwoWayRace(counter); value != 1 {
			return fmt.Errorf("check-then-act ran %d times concurrently, want exactly 1 "+
				"(mirrors pipelineLedger.recordMeasured's own check-then-claim defect)", value)
		}
		return nil
	}

	model := pipeline.ConcurrencyModel{
		Units:  []pipeline.ConcurrentUnit{{Name: "writerA", Description: "test fixture"}, {Name: "writerB", Description: "test fixture"}},
		Shared: []pipeline.SharedItem{{Name: "counter", Description: "test fixture"}},
		Atomicity: []pipeline.AtomicityClaim{{
			Shared:      "counter",
			Requirement: "recording must happen at most once even under concurrent attempts",
		}},
	}
	probes := map[string]ClaimProbe{concurrencyClaimKey("atomicity", "counter"): probe}

	execution := &AgentExecution{}
	outcome := execution.checkConcurrencyVerification(
		context.Background(), t.TempDir(), model, probes, 8, 1, nil)

	if outcome.Held {
		t.Fatalf("outcome = %+v, want Held false for a genuinely broken fixture", outcome)
	}
	if outcome.Skipped {
		t.Fatalf("outcome = %+v, want a measured failure (Skipped false), not an unmeasured one", outcome)
	}
	if !strings.Contains(outcome.Detail, `atomicity claim on "counter"`) {
		t.Fatalf("detail = %q, does not name the violated claim", outcome.Detail)
	}
	claims, ok := outcome.Evidence["claims"].([]ClaimOutcome)
	if !ok || len(claims) != 1 {
		t.Fatalf("evidence claims = %#v, want exactly one ClaimOutcome", outcome.Evidence["claims"])
	}
	// The claim was measured and found violated -- never "unmeasured" and
	// never silently marked Held, the exact distinction the TESTS bar draws
	// between a claim that was tested and failed and one nothing exercised.
	if claims[0].Evidence.Status != ResourceMeasured {
		t.Fatalf("claim status = %q, want measured (a violation is a real finding, not an absence of one)", claims[0].Evidence.Status)
	}
	if claims[0].Held {
		t.Fatalf("claim = %+v, want Held false", claims[0])
	}
	if err := claims[0].Evidence.Validate(); err != nil {
		t.Fatalf("claim evidence fails its own Validate: %v", err)
	}
}

// TestPIPE029_ClaimWithNoRegisteredProbeReportsUnmeasuredNeverHeld covers
// the abuse/boundary case this stage's own doc comment calls out: a
// declared claim PIPE-025 named but no probe was ever registered for must
// not be silently assumed to hold.
func TestPIPE029_ClaimWithNoRegisteredProbeReportsUnmeasuredNeverHeld(t *testing.T) {
	model := pipeline.ConcurrencyModel{
		Units:  []pipeline.ConcurrentUnit{{Name: "worker", Description: "test fixture"}},
		Shared: []pipeline.SharedItem{{Name: "file", Description: "test fixture"}},
		Ordering: []pipeline.OrderingClaim{{
			Shared:      "file",
			Requirement: "the write must complete before the read observes it",
		}},
	}

	execution := &AgentExecution{}
	outcome := execution.checkConcurrencyVerification(
		context.Background(), t.TempDir(), model, nil, 8, 1, nil)

	if outcome.Held {
		t.Fatalf("outcome = %+v, want Held false for a claim nothing exercised", outcome)
	}
	if !outcome.Skipped {
		t.Fatalf("outcome = %+v, want Skipped true (unmeasured), not a claimed pass or a claimed failure", outcome)
	}
	if !strings.Contains(outcome.Detail, "no interleaving probe is registered") {
		t.Fatalf("detail = %q, does not explain the gap", outcome.Detail)
	}
	claims, ok := outcome.Evidence["claims"].([]ClaimOutcome)
	if !ok || len(claims) != 1 {
		t.Fatalf("evidence claims = %#v, want exactly one ClaimOutcome", outcome.Evidence["claims"])
	}
	if claims[0].Evidence.Status != ResourceUnmeasured {
		t.Fatalf("claim status = %q, want unmeasured", claims[0].Evidence.Status)
	}
	if claims[0].Held {
		t.Fatalf("claim = %+v, Held must not be true when nothing was measured", claims[0])
	}
	if err := claims[0].Evidence.Validate(); err != nil {
		t.Fatalf("claim evidence fails its own Validate: %v", err)
	}
}

// TestPIPE029_RaceDetectorCapabilityMatchesRunRacesOwnPlatformGate pins
// raceDetectorCapability against cmd/codeflux-dev's own runRace gate
// (main.go): windows/arm64 -- this repository's declared development
// machine -- is unsupported, and every other platform this test might run
// on is treated as supported, the same asymmetry runRace itself encodes.
func TestPIPE029_RaceDetectorCapabilityMatchesRunRacesOwnPlatformGate(t *testing.T) {
	supported, reason := raceDetectorCapability()
	wantSupported := !(runtime.GOOS == "windows" && runtime.GOARCH == "arm64")

	if supported != wantSupported {
		t.Fatalf("supported = %v, want %v for %s/%s", supported, wantSupported, runtime.GOOS, runtime.GOARCH)
	}
	if wantSupported {
		if reason != "" {
			t.Fatalf("a supported platform names a reason it should not need: %q", reason)
		}
		return
	}
	if reason == "" {
		t.Fatal("an unsupported platform names no reason")
	}
	if !strings.Contains(reason, "windows/arm64") {
		t.Fatalf("reason = %q, does not name the unsupported platform", reason)
	}
}

// TestPIPE029_RaceDetectorAbsenceReportsUnmeasuredNeverPassed proves the
// TESTS-bar case "the race detector's absence reports unmeasured with a
// reason and never passed" -- and proves it structurally, not just by
// checking the returned status: the injected runner records whether it was
// ever invoked, and an unsupported platform must never call it at all.
func TestPIPE029_RaceDetectorAbsenceReportsUnmeasuredNeverPassed(t *testing.T) {
	called := false
	poison := func(ctx context.Context, worktree, stage string, arguments []string, timeout time.Duration) (string, bool, bool, error) {
		called = true
		return "", true, false, nil
	}

	report := runRaceDetector(context.Background(), t.TempDir(), false,
		"go test -race is unavailable on windows/arm64 (this host); it runs only "+
			"in the declared Ubuntu amd64 CI job", poison)

	if called {
		t.Fatal("the race runner was invoked on a platform reported unsupported")
	}
	if report.Status != ResourceUnmeasured {
		t.Fatalf("status = %q, want %q -- absence must never read as measured/passed", report.Status, ResourceUnmeasured)
	}
	if !strings.Contains(report.Detail, "windows/arm64") {
		t.Fatalf("detail = %q, does not carry the reason", report.Detail)
	}
	if err := report.Validate(); err != nil {
		t.Fatalf("unmeasured report fails its own Validate: %v", err)
	}
}

// TestPIPE029_RaceDetectorSupportedHostInvokesTheMediatedRunner covers the
// capable-host branch on any host, including this repository's own
// windows/arm64 development machine where raceDetectorCapability itself can
// never report supported: runRaceDetector's own capable/incapable branching
// is exercised directly by passing supported=true and a fake runner,
// independent of what this host's real detector support is.
func TestPIPE029_RaceDetectorSupportedHostInvokesTheMediatedRunner(t *testing.T) {
	tests := []struct {
		name       string
		output     string
		succeeded  bool
		timedOut   bool
		runErr     error
		wantStatus ResourceMeasurementStatus
		wantSubstr string
	}{
		{
			name: "clean run", output: "ok  \tpkg\t0.010s", succeeded: true,
			wantStatus: ResourceMeasured, wantSubstr: "no reported data race",
		},
		{
			name:       "reported data race",
			output:     "==================\nWARNING: DATA RACE\nRead at 0x00c0000123 by goroutine 7\n==================\nFAIL\tpkg\t0.020s",
			succeeded:  false,
			wantStatus: ResourceMeasured, wantSubstr: "reported a data race",
		},
		{
			name: "ordinary test failure, not a race", output: "--- FAIL: TestSomething\nFAIL\tpkg\t0.020s",
			succeeded: false, wantStatus: ResourceMeasured, wantSubstr: "other than a reported",
		},
		{
			name: "timed out", timedOut: true,
			wantStatus: ResourceUnmeasured, wantSubstr: "timeout",
		},
		{
			name: "runner failed to start", runErr: fmt.Errorf("permission denied"),
			wantStatus: ResourceUnmeasured, wantSubstr: "could not be started",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			var capturedArgs []string
			runner := func(ctx context.Context, worktree, stage string, arguments []string, timeout time.Duration) (string, bool, bool, error) {
				capturedArgs = arguments
				return test.output, test.succeeded, test.timedOut, test.runErr
			}
			report := runRaceDetector(context.Background(), t.TempDir(), true, "", runner)
			if report.Status != test.wantStatus {
				t.Fatalf("status = %q, want %q (detail: %s)", report.Status, test.wantStatus, report.Detail)
			}
			if !strings.Contains(report.Detail, test.wantSubstr) {
				t.Fatalf("detail = %q, want it to contain %q", report.Detail, test.wantSubstr)
			}
			if err := report.Validate(); err != nil {
				t.Fatalf("report fails its own Validate: %v", err)
			}
			if len(capturedArgs) > 0 {
				joined := strings.Join(capturedArgs, " ")
				if !strings.Contains(joined, "-race") {
					t.Fatalf("arguments = %v, want -race among them", capturedArgs)
				}
			}
		})
	}
}

// TestPIPE029_NoRunnerSuppliedOnASupportedPlatformReportsUnmeasured covers
// the case a capable platform is told to check but is handed no way to
// actually invoke the detector -- still unmeasured, never a fabricated
// pass.
func TestPIPE029_NoRunnerSuppliedOnASupportedPlatformReportsUnmeasured(t *testing.T) {
	report := runRaceDetector(context.Background(), t.TempDir(), true, "", nil)
	if report.Status != ResourceUnmeasured {
		t.Fatalf("status = %q, want unmeasured when no runner was supplied", report.Status)
	}
	if err := report.Validate(); err != nil {
		t.Fatalf("report fails its own Validate: %v", err)
	}
}
