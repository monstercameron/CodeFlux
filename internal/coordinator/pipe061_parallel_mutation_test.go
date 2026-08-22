package coordinator

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// fakeMutationAdmission is a minimal, deterministic stand-in for
// providers.AdmissionController: a buffered channel used purely as a
// counting semaphore, so runMutationFanOut's concurrency mechanics can be
// tested directly without depending on that package's concrete type or
// spawning real `go build`/`go test` processes.
type fakeMutationAdmission struct {
	slots chan struct{}
}

func newFakeMutationAdmission(ceiling int) *fakeMutationAdmission {
	return &fakeMutationAdmission{slots: make(chan struct{}, ceiling)}
}

func (admission *fakeMutationAdmission) Acquire(ctx context.Context) (func(), error) {
	select {
	case admission.slots <- struct{}{}:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	return func() { <-admission.slots }, nil
}

// TestPIPE061_FanOutNeverExceedsTheConfiguredCeiling is the ticket's
// concurrency-ceiling requirement, proven deterministically: nine candidates
// fanned out through a ceiling of three must never have more than three
// evaluate calls in flight at once, and -- so this cannot pass by
// accidentally staying serial -- must actually REACH three at once.
func TestPIPE061_FanOutNeverExceedsTheConfiguredCeiling(t *testing.T) {
	const ceiling = 3
	const candidateCount = 9
	admission := newFakeMutationAdmission(ceiling)
	var current, peak int32
	release := make(chan struct{})
	evaluate := func(ctx context.Context, candidate astMutationCandidate) mutationCandidateOutcome {
		now := atomic.AddInt32(&current, 1)
		for {
			old := atomic.LoadInt32(&peak)
			if now <= old || atomic.CompareAndSwapInt32(&peak, old, now) {
				break
			}
		}
		<-release
		atomic.AddInt32(&current, -1)
		return mutationCandidateOutcome{candidate: candidate}
	}
	sample := make([]astMutationCandidate, candidateCount)

	done := make(chan []mutationCandidateOutcome, 1)
	go func() {
		done <- runMutationFanOut(context.Background(), sample, admission, evaluate)
	}()

	// Give every goroutine a chance to reach evaluate, or to block behind
	// the ceiling, before inspecting in-flight count.
	deadline := time.Now().Add(2 * time.Second)
	for atomic.LoadInt32(&current) < ceiling && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if got := atomic.LoadInt32(&current); got != ceiling {
		t.Fatalf("in-flight = %d, want exactly the ceiling %d (fewer means real "+
			"parallelism never happened; more means the ceiling was not enforced)",
			got, ceiling)
	}
	close(release)

	select {
	case outcomes := <-done:
		if len(outcomes) != candidateCount {
			t.Fatalf("got %d outcomes, want %d", len(outcomes), candidateCount)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("runMutationFanOut did not return")
	}
	if got := atomic.LoadInt32(&peak); got > ceiling {
		t.Fatalf("peak concurrency = %d, exceeded the configured ceiling %d", got, ceiling)
	} else if got != ceiling {
		t.Fatalf("peak concurrency = %d, want exactly %d (the ceiling was never actually reached)",
			got, ceiling)
	}
}

// TestPIPE061_ContextCancellationStopsTheFanOutAndLeaksNoGoroutine proves
// cancelling ctx mid-fan-out both returns promptly (no goroutine hangs
// forever waiting on a slot it will never get) and prevents candidates still
// waiting for admission from ever starting evaluate.
func TestPIPE061_ContextCancellationStopsTheFanOutAndLeaksNoGoroutine(t *testing.T) {
	const ceiling = 2
	const candidateCount = 20
	admission := newFakeMutationAdmission(ceiling)
	ctx, cancel := context.WithCancel(context.Background())
	var started int32
	block := make(chan struct{})
	evaluate := func(evalCtx context.Context, candidate astMutationCandidate) mutationCandidateOutcome {
		atomic.AddInt32(&started, 1)
		<-block
		return mutationCandidateOutcome{candidate: candidate}
	}
	sample := make([]astMutationCandidate, candidateCount)

	before := runtime.NumGoroutine()
	done := make(chan []mutationCandidateOutcome, 1)
	go func() {
		done <- runMutationFanOut(ctx, sample, admission, evaluate)
	}()

	deadline := time.Now().Add(2 * time.Second)
	for atomic.LoadInt32(&started) < ceiling && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	// Cancel while most candidates are still queued behind the ceiling, then
	// release the few already in flight so the whole fan-out can finish.
	cancel()
	close(block)

	select {
	case outcomes := <-done:
		if len(outcomes) != candidateCount {
			t.Fatalf("got %d outcomes, want %d", len(outcomes), candidateCount)
		}
		var cancelled int
		for _, outcome := range outcomes {
			if outcome.infrastructureErr != nil {
				cancelled++
			}
		}
		if cancelled == 0 {
			t.Fatal("cancellation never prevented any queued candidate from " +
				"acquiring a slot -- either every candidate raced in before " +
				"cancel(), or cancellation was not honored at all")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("runMutationFanOut did not return after cancellation -- a goroutine leaked")
	}

	leakDeadline := time.Now().Add(2 * time.Second)
	for runtime.NumGoroutine() > before+2 && time.Now().Before(leakDeadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if got := runtime.NumGoroutine(); got > before+2 {
		t.Fatalf("goroutine count after completion = %d, before = %d -- goroutines leaked", got, before)
	}
}

// TestPIPE061_AFailureInOneCandidateDoesNotCorruptAnothers proves each
// candidate's outcome lives in its own index-owned slot: one candidate's
// simulated infrastructure failure must leave every other candidate's
// verdict exactly as its own evaluate call reported it.
func TestPIPE061_AFailureInOneCandidateDoesNotCorruptAnothers(t *testing.T) {
	admission := newFakeMutationAdmission(4)
	sample := make([]astMutationCandidate, 4)
	for index := range sample {
		sample[index] = astMutationCandidate{Line: index + 1}
	}
	evaluate := func(ctx context.Context, candidate astMutationCandidate) mutationCandidateOutcome {
		if candidate.Line == 2 {
			return mutationCandidateOutcome{
				candidate: candidate, infrastructureErr: errors.New("simulated isolated-copy failure"),
			}
		}
		return mutationCandidateOutcome{
			candidate: candidate, applied: true, caught: candidate.Line != 3,
		}
	}
	outcomes := runMutationFanOut(context.Background(), sample, admission, evaluate)

	if outcomes[1].infrastructureErr == nil {
		t.Fatalf("candidate 2's simulated failure was not recorded: %+v", outcomes[1])
	}
	if !outcomes[0].applied || !outcomes[0].caught {
		t.Fatalf("candidate 1's verdict was corrupted by candidate 2's failure: %+v", outcomes[0])
	}
	if !outcomes[3].applied || !outcomes[3].caught {
		t.Fatalf("candidate 4's verdict was corrupted by candidate 2's failure: %+v", outcomes[3])
	}
	if !outcomes[2].applied || outcomes[2].caught {
		t.Fatalf("candidate 3's own survivor verdict was corrupted: %+v", outcomes[2])
	}
}

// TestPIPE061_ParallelMutationScoreMatchesSerialOnARealFixture is the
// ticket's correctness-preserved claim, against real Git worktrees, a real
// build and a real suite: checkMutationsParallel, evaluating candidates on
// isolated copies, must report the identical verdict and the identical
// underlying counts checkMutations reports evaluating the same candidates
// serially in place.
func TestPIPE061_ParallelMutationScoreMatchesSerialOnARealFixture(t *testing.T) {
	worktree, base := newAttributionFixture(t, map[string]string{
		"lib.go": "package lib\n\nfunc Existing() int {\n\treturn 0\n}\n",
	})
	writeAttributionFile(t, worktree, "lib.go", "package lib\n\n"+
		"func Existing() int {\n\treturn 0\n}\n\n"+
		"func Between(value, low, high int) bool {\n"+
		"\treturn value >= low && value <= high\n"+
		"}\n", true)
	writeAttributionFile(t, worktree, "lib_test.go",
		"package lib\n\nimport \"testing\"\n\n"+
			"func TestBetween(t *testing.T) {\n"+
			"\tcases := []struct {\n"+
			"\t\tvalue, low, high int\n"+
			"\t\twant              bool\n"+
			"\t}{\n"+
			"\t\t{5, 1, 10, true}, {1, 1, 10, true}, {10, 1, 10, true},\n"+
			"\t\t{0, 1, 10, false}, {11, 1, 10, false},\n"+
			"\t}\n"+
			"\tfor _, c := range cases {\n"+
			"\t\tif got := Between(c.value, c.low, c.high); got != c.want {\n"+
			"\t\t\tt.Fatalf(\"Between(%d,%d,%d) = %v, want %v\", c.value, c.low, c.high, got, c.want)\n"+
			"\t\t}\n"+
			"\t}\n"+
			"}\n", true)

	attribution := deriveChangeAttribution(t.Context(), worktree, base)
	if !attribution.Established {
		t.Fatal("attribution was not established")
	}

	execution := &AgentExecution{}
	serial := execution.checkMutations(t.Context(), worktree, attribution)
	parallel := execution.checkMutationsParallel(t.Context(), worktree, attribution)

	if !serial.Held {
		t.Fatalf("fixture must genuinely pass mutation testing to be a "+
			"meaningful equivalence proof: %+v", serial)
	}
	if serial.Held != parallel.Held {
		t.Fatalf("verdict differs: serial Held=%v (%s) parallel Held=%v (%s)",
			serial.Held, serial.Detail, parallel.Held, parallel.Detail)
	}
	for _, key := range []string{
		"mutations_candidates", "mutations_sampled", "mutations_applied",
		"mutations_caught", "score_percent",
	} {
		if fmt.Sprint(serial.Evidence[key]) != fmt.Sprint(parallel.Evidence[key]) {
			t.Fatalf("evidence %q differs: serial=%v parallel=%v",
				key, serial.Evidence[key], parallel.Evidence[key])
		}
	}

	// The isolated copies must have left nothing behind in the original
	// worktree: it is exactly what checkMutations' own restore-in-place
	// leaves it as.
	content, err := os.ReadFile(filepath.Join(worktree, "lib.go"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(content), "value >= low && value <= high") {
		t.Fatalf("the original worktree's file was left mutated: %s", content)
	}
}

// TestPIPE061_IsolatedCopiesDoNotShareMutatedState directly proves isolation
// itself, independent of the mutation-scoring logic: mutating one isolated
// copy must never be observable in the original worktree or in a second,
// independent isolated copy taken from the same snapshot.
func TestPIPE061_IsolatedCopiesDoNotShareMutatedState(t *testing.T) {
	worktree, _ := newAttributionFixture(t, map[string]string{
		"lib.go": "package lib\n\nfunc Value() int {\n\treturn 1\n}\n",
	})

	snapshot, err := snapshotMutationWorktree(t.Context(), worktree)
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	t.Cleanup(func() { snapshot.release(t.Context()) })

	copyA, err := createMutationIsolatedCopy(t.Context(), snapshot)
	if err != nil {
		t.Fatalf("create copy A: %v", err)
	}
	t.Cleanup(func() { copyA.release(t.Context(), worktree) })
	copyB, err := createMutationIsolatedCopy(t.Context(), snapshot)
	if err != nil {
		t.Fatalf("create copy B: %v", err)
	}
	t.Cleanup(func() { copyB.release(t.Context(), worktree) })

	if err := os.WriteFile(filepath.Join(copyA.path, "lib.go"),
		[]byte("package lib\n\nfunc Value() int {\n\treturn 999\n}\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	original, err := os.ReadFile(filepath.Join(worktree, "lib.go"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(original), "999") {
		t.Fatal("mutating the isolated copy changed the ORIGINAL worktree -- isolation is not real")
	}
	copyBContent, err := os.ReadFile(filepath.Join(copyB.path, "lib.go"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(copyBContent), "999") {
		t.Fatal("mutating copy A changed copy B -- the copies share state instead of being isolated")
	}
}

// TestPIPE061_FallsBackToSerialWhenIsolationCannotBeEstablished proves the
// refusal side of PIPE-061's correctness constraint: when a Git snapshot
// cannot be taken (here, a repository with no HEAD commit at all -- `git
// rev-parse HEAD` fails while `git status`, which prepareMutationSample
// depends on, still works), checkMutationsParallel must never run mutants
// concurrently against the shared, unisolated worktree. It falls back to
// the already-proven serial evaluator instead of crashing, hanging, or
// silently corrupting the worktree.
func TestPIPE061_FallsBackToSerialWhenIsolationCannotBeEstablished(t *testing.T) {
	worktree := t.TempDir()
	run := func(arguments ...string) {
		t.Helper()
		command := exec.CommandContext(t.Context(), "git", arguments...)
		command.Dir = worktree
		if output, err := command.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", arguments, err, output)
		}
	}
	run("init", "--initial-branch=main")
	if err := os.WriteFile(filepath.Join(worktree, "go.mod"),
		[]byte("module codeflux.test/nohead\n\ngo 1.26.0\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(worktree, "lib.go"),
		[]byte("package lib\n\nfunc Value(x int) bool {\n\treturn x >= 1\n}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	// Deliberately no commit: HEAD does not exist yet.

	if _, err := snapshotMutationWorktree(t.Context(), worktree); err == nil {
		t.Fatal("snapshotting a worktree with no HEAD commit must fail")
	}

	execution := &AgentExecution{}
	outcome := execution.checkMutationsParallel(t.Context(), worktree, changeAttribution{})
	// The fixture has no test file at all, so the honest verdict is a
	// failing score (nothing catches the one planted defect) -- the point
	// under test is that it got there through the serial fallback rather
	// than hanging, panicking, or mutating the shared worktree in parallel.
	if outcome.Held {
		t.Fatalf("a fixture with no tests at all cannot have genuinely held: %+v", outcome)
	}
}

// TestPIPE061_MutationParallelismDefaultIsBoundedAndSane guards the
// configured-ceiling requirement's other half: the default must never be
// zero (which would deadlock providers.NewAdmissionController) and must stay
// within a small, deliberate bound rather than scaling unbounded with the
// host's CPU count.
func TestPIPE061_MutationParallelismDefaultIsBoundedAndSane(t *testing.T) {
	value := defaultMutationParallelism()
	if value < 1 {
		t.Fatalf("defaultMutationParallelism() = %d, must be at least 1", value)
	}
	if value > 4 {
		t.Fatalf("defaultMutationParallelism() = %d, must not exceed the "+
			"documented cap of 4", value)
	}
}

// TestPIPE061_TallyMutationOutcomesMatchesSerialAccounting proves
// tallyMutationOutcomes folds a fan-out's outcomes into the same
// mutationEvaluationTally shape the serial loop builds incrementally: an
// applied-and-caught candidate increments applied and caught; an applied
// survivor increments applied and records its site/detail but not caught; a
// discarded-uncompilable candidate increments only that counter; and an
// infrastructure failure or an unevaluated candidate increments neither.
func TestPIPE061_TallyMutationOutcomesMatchesSerialAccounting(t *testing.T) {
	outcomes := []mutationCandidateOutcome{
		{applied: true, caught: true},
		{applied: true, caught: false, survivorSite: "a.go:1", survivorDetail: "a.go:1 survived"},
		{discardedUncompilable: true},
		{infrastructureErr: errors.New("boom")},
	}
	tally := tallyMutationOutcomes(outcomes)
	if tally.evaluated != 4 {
		t.Fatalf("evaluated = %d, want 4", tally.evaluated)
	}
	if tally.applied != 2 {
		t.Fatalf("applied = %d, want 2", tally.applied)
	}
	if tally.caught != 1 {
		t.Fatalf("caught = %d, want 1", tally.caught)
	}
	if tally.discardedUncompilable != 1 {
		t.Fatalf("discardedUncompilable = %d, want 1", tally.discardedUncompilable)
	}
	if len(tally.survivors) != 1 || len(tally.survivorSites) != 1 {
		t.Fatalf("survivors = %+v, survivorSites = %+v, want exactly one of each",
			tally.survivors, tally.survivorSites)
	}
}
