package coordinator

import (
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// TestPIPE107_SharedStoreExecutesComputeExactlyOnceAcrossConsumers is the
// ticket's headline requirement: the mutation suite executes ONCE and both
// consumers see the identical result. An execution counter is asserted, not
// just equal returned values -- two independent computations of a
// deterministic check can also produce equal values, so equality alone
// would pass against the old, doubled-cost code too.
func TestPIPE107_SharedStoreExecutesComputeExactlyOnceAcrossConsumers(t *testing.T) {
	store := newSharedMutationResultStore()
	var computeCalls int32
	compute := func() stageOutcome {
		atomic.AddInt32(&computeCalls, 1)
		return held("caught every planted defect", map[string]any{"mutations_applied": 3})
	}

	criticOutcome, _, _, criticExecutedHere := store.resultFor("tree-a", mutationResultConsumerCritic, compute)
	if !criticExecutedHere {
		t.Fatal("the first consumer for a key must be the one that executes")
	}
	ledgerOutcome, _, firstConsumer, ledgerExecutedHere := store.resultFor("tree-a", mutationResultConsumerLedger, compute)

	if computeCalls != 1 {
		t.Fatalf("compute ran %d times, want exactly 1", computeCalls)
	}
	if store.Executions() != 1 {
		t.Fatalf("store.Executions() = %d, want 1", store.Executions())
	}
	if ledgerExecutedHere {
		t.Fatal("a second consumer arriving after the first must not re-run the computation")
	}
	if firstConsumer != mutationResultConsumerCritic {
		t.Fatalf("firstConsumer = %q, want %q", firstConsumer, mutationResultConsumerCritic)
	}
	if criticOutcome.Detail != ledgerOutcome.Detail || !ledgerOutcome.Held {
		t.Fatalf("both consumers must see the identical result: critic=%+v ledger=%+v",
			criticOutcome, ledgerOutcome)
	}
}

// TestPIPE107_ASecondConsumerArrivingAfterTheFirstDoesNotReRun restates the
// ticket's explicit second requirement as its own test: a THIRD arrival,
// well after the first two, still must not trigger another computation.
func TestPIPE107_ASecondConsumerArrivingAfterTheFirstDoesNotReRun(t *testing.T) {
	store := newSharedMutationResultStore()
	var computeCalls int32
	compute := func() stageOutcome {
		atomic.AddInt32(&computeCalls, 1)
		return held("ok", nil)
	}
	store.resultFor("k", mutationResultConsumerCritic, compute)
	store.resultFor("k", mutationResultConsumerLedger, compute)
	// A third, later arrival for the same key -- e.g. a repeat call from the
	// same consumer -- must also be served from the existing entry.
	_, _, _, executedHere := store.resultFor("k", mutationResultConsumerLedger, compute)
	if executedHere {
		t.Fatal("a later arrival must not re-run an already-computed key")
	}
	if computeCalls != 1 {
		t.Fatalf("compute ran %d times across three arrivals, want 1", computeCalls)
	}
}

// TestPIPE107_AFailedMutationRunIsNotCachedAsSuccess proves the shared store
// does not launder a broke() outcome into a synthetic success for the
// consumer that did not trigger the computation. Held defaults false on the
// zero value, so a buggy cache that dropped the outcome entirely would
// already fail this -- the test also checks Detail and Evidence survive
// unmodified, which a naive "just return stageOutcome{}" bug would not.
func TestPIPE107_AFailedMutationRunIsNotCachedAsSuccess(t *testing.T) {
	store := newSharedMutationResultStore()
	compute := func() stageOutcome {
		return broke("the tests caught 3 of 8 deliberate defects (38%; threshold 50%)",
			map[string]any{"survivors": []string{"a.go:1: equality inverted"}})
	}
	first, _, _, _ := store.resultFor("k", mutationResultConsumerCritic, compute)
	second, _, _, executedHere := store.resultFor("k", mutationResultConsumerLedger, compute)

	if first.Held || second.Held {
		t.Fatalf("a failed run must not be cached or returned as held: first=%+v second=%+v", first, second)
	}
	if executedHere {
		t.Fatal("the second consumer must reuse the cached failure, not recompute it")
	}
	if second.Detail != first.Detail {
		t.Fatalf("second consumer's detail = %q, want the cached failure's exact detail %q",
			second.Detail, first.Detail)
	}
	survivors, ok := second.Evidence["survivors"].([]string)
	if !ok || len(survivors) != 1 {
		t.Fatalf("second consumer lost the cached failure's evidence: %+v", second.Evidence)
	}
}

// TestPIPE107_ConcurrentCallersForSameKeyShareOneComputation exercises
// sync.Once's own guarantee under this store's specific usage: N goroutines
// racing resultFor for the identical key must still produce exactly one
// compute() call, with every goroutine receiving that one result.
func TestPIPE107_ConcurrentCallersForSameKeyShareOneComputation(t *testing.T) {
	store := newSharedMutationResultStore()
	var computeCalls int32
	release := make(chan struct{})
	compute := func() stageOutcome {
		atomic.AddInt32(&computeCalls, 1)
		<-release // hold every racing caller here until all have arrived
		return held("caught every planted defect", nil)
	}

	const goroutines = 8
	var wg sync.WaitGroup
	results := make([]stageOutcome, goroutines)
	for index := 0; index < goroutines; index++ {
		wg.Add(1)
		go func(index int) {
			defer wg.Done()
			outcome, _, _, _ := store.resultFor("k", mutationResultConsumerCritic, compute)
			results[index] = outcome
		}(index)
	}
	// Give every goroutine a chance to reach compute (or to block behind
	// the one that got there first) before releasing it.
	time.Sleep(20 * time.Millisecond)
	close(release)
	wg.Wait()

	if computeCalls != 1 {
		t.Fatalf("compute ran %d times across %d concurrent callers, want 1", computeCalls, goroutines)
	}
	if store.Executions() != 1 {
		t.Fatalf("store.Executions() = %d, want 1", store.Executions())
	}
	for index, result := range results {
		if !result.Held {
			t.Fatalf("goroutine %d did not receive the shared held result: %+v", index, result)
		}
	}
}

// TestPIPE107_DifferentKeysEachComputeIndependently guards against an
// over-eager cache that ignores its key: two genuinely different questions
// (different tree content, or different attribution scope) must each be
// computed, never conflated into one shared answer.
func TestPIPE107_DifferentKeysEachComputeIndependently(t *testing.T) {
	store := newSharedMutationResultStore()
	var computeCalls int32
	compute := func() stageOutcome {
		atomic.AddInt32(&computeCalls, 1)
		return held("ok", nil)
	}
	store.resultFor("tree-a", mutationResultConsumerCritic, compute)
	store.resultFor("tree-b", mutationResultConsumerLedger, compute)
	if computeCalls != 2 {
		t.Fatalf("compute ran %d times for two distinct keys, want 2", computeCalls)
	}
	if store.Executions() != 2 {
		t.Fatalf("store.Executions() = %d, want 2", store.Executions())
	}
}

// TestPIPE107_MutationResultKeyDiffersOnEstablishedAttribution proves the
// key used in production distinguishes the critic's zero-value attribution
// from the ledger's established one: sharing must never substitute one
// scope's answer for the other's, and the key is where that guarantee lives.
func TestPIPE107_MutationResultKeyDiffersOnEstablishedAttribution(t *testing.T) {
	unestablished := mutationResultKey("/work", "digest-x", changeAttribution{})
	established := mutationResultKey("/work", "digest-x", changeAttribution{
		Established: true, BaseRevision: "abc123",
		Ranges: map[string][]changedLineRange{"a.go": {{Start: 1, End: 3}}},
	})
	if unestablished == established {
		t.Fatal("unresolved and established attribution must not collide in the key")
	}
}

// TestPIPE107_MutationResultKeyMatchesOnIdenticalEstablishedAttribution is
// the positive half: two independently-derived but structurally identical
// established attributions -- exactly what the critic and the ledger would
// each compute if the critic were later given real attribution -- must key
// identically, which is what makes sharing possible at all in that case.
func TestPIPE107_MutationResultKeyMatchesOnIdenticalEstablishedAttribution(t *testing.T) {
	attributionA := changeAttribution{
		Established: true, BaseRevision: "abc123",
		Ranges: map[string][]changedLineRange{"a.go": {{Start: 1, End: 3}}, "b.go": {{Start: 10, End: 12}}},
	}
	attributionB := changeAttribution{
		Established: true, BaseRevision: "abc123",
		Ranges: map[string][]changedLineRange{"b.go": {{Start: 10, End: 12}}, "a.go": {{Start: 1, End: 3}}},
	}
	if mutationResultKey("/work", "digest-x", attributionA) !=
		mutationResultKey("/work", "digest-x", attributionB) {
		t.Fatal("map iteration order must not change the key for identical attribution content")
	}
}

// TestPIPE107_MutationResultKeyDiffersOnTreeDigest proves a checkpoint
// restore (or any other write) between two calls that changes the produced
// tree is a cache miss rather than a stale share -- the correctness property
// the key is built around, not just an efficiency one.
func TestPIPE107_MutationResultKeyDiffersOnTreeDigest(t *testing.T) {
	before := mutationResultKey("/work", "digest-before", changeAttribution{})
	after := mutationResultKey("/work", "digest-after", changeAttribution{})
	if before == after {
		t.Fatal("a changed tree digest must produce a different key")
	}
}

// TestPIPE107_CriticAndLedgerShareOneRealMutationExecution is the
// integration proof against the real checkMutations: driven through
// checkMutationsShared exactly as agent_adversarial_review.go and
// agent_stage_runner.go call it, on a real git worktree fixture, with both
// consumers asking with the identical established attribution (the case
// where their questions genuinely coincide). One real whole-suite mutation
// pass must answer both.
func TestPIPE107_CriticAndLedgerShareOneRealMutationExecution(t *testing.T) {
	worktree, base := newAttributionFixture(t, map[string]string{
		"lib.go": "package lib\n\nfunc Existing() int {\n\treturn 0\n}\n",
	})
	writeAttributionFile(t, worktree, "lib.go", "package lib\n\n"+
		"func Existing() int {\n\treturn 0\n}\n\n"+
		"func WithinLimit(value, limit int) bool {\n"+
		"\treturn value <= limit\n"+
		"}\n", true)
	writeAttributionFile(t, worktree, "lib_test.go",
		"package lib\n\nimport \"testing\"\n\n"+
			"func TestWithinLimit(t *testing.T) {\n"+
			"\tif !WithinLimit(5, 5) {\n\t\tt.Fatal(\"5 should be within limit 5\")\n\t}\n"+
			"\tif WithinLimit(6, 5) {\n\t\tt.Fatal(\"6 should not be within limit 5\")\n\t}\n"+
			"}\n", true)

	attribution := deriveChangeAttribution(t.Context(), worktree, base)
	if !attribution.Established {
		t.Fatal("attribution was not established")
	}

	execution := &AgentExecution{}
	criticOutcome, criticCost := execution.checkMutationsShared(
		t.Context(), worktree, attribution, mutationResultConsumerCritic)
	ledgerOutcome, ledgerCost := execution.checkMutationsShared(
		t.Context(), worktree, attribution, mutationResultConsumerLedger)

	if execution.mutationResults().Executions() != 1 {
		t.Fatalf("real mutation analysis ran %d times for the critic and the "+
			"ledger asking the identical question, want 1",
			execution.mutationResults().Executions())
	}
	if !criticCost.ExecutedHere {
		t.Fatal("the critic asked first and must be the one attributed the real execution")
	}
	if ledgerCost.ExecutedHere {
		t.Fatal("the ledger reused the critic's result and must not be charged an execution")
	}
	if ledgerCost.WallClock != 0 {
		t.Fatalf("a reusing consumer's wall clock must be zero, got %s", ledgerCost.WallClock)
	}
	if criticOutcome.Detail != ledgerOutcome.Detail {
		t.Fatalf("both consumers must see the identical outcome detail: critic=%q ledger=%q",
			criticOutcome.Detail, ledgerOutcome.Detail)
	}
}

// TestPIPE107_DifferingAttributionScopesDoNotFalselyShare proves the
// current, honest state of the wiring: the critic still calls with the
// zero-value changeAttribution{} (PIPE-114's documented whole-file
// fallback) while a caller with real, established attribution asks a
// narrower question. These must NOT share a result -- doing so would
// silently substitute the wrong scope's answer, which would be worse than
// the doubled cost this ticket exists to fix.
func TestPIPE107_DifferingAttributionScopesDoNotFalselyShare(t *testing.T) {
	worktree, base := newAttributionFixture(t, map[string]string{
		"lib.go": "package lib\n\nfunc Existing() int {\n\treturn 0\n}\n",
	})
	writeAttributionFile(t, worktree, "lib.go", "package lib\n\n"+
		"func Existing() int {\n\treturn 0\n}\n\n"+
		"func WithinLimit(value, limit int) bool {\n"+
		"\treturn value <= limit\n"+
		"}\n", true)
	writeAttributionFile(t, worktree, "lib_test.go",
		"package lib\n\nimport \"testing\"\n\n"+
			"func TestWithinLimit(t *testing.T) {\n"+
			"\tif !WithinLimit(5, 5) {\n\t\tt.Fatal(\"5 should be within limit 5\")\n\t}\n"+
			"\tif WithinLimit(6, 5) {\n\t\tt.Fatal(\"6 should not be within limit 5\")\n\t}\n"+
			"}\n", true)

	established := deriveChangeAttribution(t.Context(), worktree, base)
	if !established.Established {
		t.Fatal("attribution was not established")
	}

	execution := &AgentExecution{}
	_, criticCost := execution.checkMutationsShared(
		t.Context(), worktree, changeAttribution{}, mutationResultConsumerCritic)
	_, ledgerCost := execution.checkMutationsShared(
		t.Context(), worktree, established, mutationResultConsumerLedger)

	if !criticCost.ExecutedHere || !ledgerCost.ExecutedHere {
		t.Fatalf("two different attribution scopes must each execute independently: "+
			"critic=%+v ledger=%+v", criticCost, ledgerCost)
	}
	if execution.mutationResults().Executions() != 2 {
		t.Fatalf("two genuinely different questions ran %d real computations, want 2",
			execution.mutationResults().Executions())
	}
}
