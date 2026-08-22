package coordinator

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"
)

// mutationResultConsumer names who is asking checkMutations a question, so
// PIPE-108's cost attribution can tell whether this call triggered the real
// whole-suite executions or received PIPE-107's shared result someone else
// already paid for.
type mutationResultConsumer string

const (
	// mutationResultConsumerCritic is agent_adversarial_review.go's
	// findUnkilledMutants: the adversary's blind-spot finder.
	mutationResultConsumerCritic mutationResultConsumer = "critic"
	// mutationResultConsumerLedger is agent_stage_runner.go's
	// examineStructure: the pipeline ledger's atom-mutation gate.
	mutationResultConsumerLedger mutationResultConsumer = "ledger"
)

// mutationResultKey identifies one whole-suite mutation computation:
// checkMutations is a pure function of the produced tree's exact content and
// the attribution scoping which of its lines are eligible to mutate, so two
// calls sharing both may safely share the answer.
//
// Deliberately NOT keyed on worktree content alone. The critic currently
// calls checkMutations with the zero-value changeAttribution (PIPE-114's
// documented fallback: it has no task-scoped attribution to hand in), while
// the ledger's atom-mutation gate calls it with the run's real, established
// attribution. Those are different questions -- "does anything in the whole
// produced tree go undetected" versus "does anything THIS RUN CHANGED go
// undetected" -- and can select different mutation candidates even on an
// identical tree. Keying on attribution's own identity means the two only
// ever share a result when they are asking the identical question, which is
// exactly the case plan.md's Refinement Adversary section describes (both
// calls landing on the same finished tree with attribution either both
// established identically or both unresolved) -- never a case where sharing
// would substitute one scope's answer for the other's.
func mutationResultKey(worktree, treeDigest string, attribution changeAttribution) string {
	var key strings.Builder
	key.WriteString(worktree)
	key.WriteByte(0)
	key.WriteString(treeDigest)
	key.WriteByte(0)
	if !attribution.Established {
		key.WriteString("unestablished")
	} else {
		key.WriteString("established\x00")
		key.WriteString(attribution.BaseRevision)
		files := make([]string, 0, len(attribution.Ranges))
		for file := range attribution.Ranges {
			files = append(files, file)
		}
		sort.Strings(files)
		for _, file := range files {
			key.WriteByte(0)
			key.WriteString(file)
			for _, span := range attribution.Ranges[file] {
				fmt.Fprintf(&key, ":%d-%d", span.Start, span.End)
			}
		}
	}
	digest := sha256.Sum256([]byte(key.String()))
	return hex.EncodeToString(digest[:])
}

// sharedMutationEntry is one computed (or in-flight) mutation result, held
// exactly once per key regardless of how many consumers ask for it.
type sharedMutationEntry struct {
	once     sync.Once
	outcome  stageOutcome
	duration time.Duration
	// firstConsumer names whichever caller's request actually triggered the
	// computation, for PIPE-108's cost attribution below.
	firstConsumer mutationResultConsumer
}

// sharedMutationResultStore memoizes checkMutations per (worktree, tree
// content, attribution) key within one run (PIPE-107), so the critic and
// the pipeline ledger's atom-mutation gate -- the two call sites plan.md's
// Refinement Adversary section names as independently repeating roughly
// twelve whole-suite executions each -- see the identical result of one
// execution rather than each paying for their own.
//
// Keyed by content rather than by call order or attempt number: a
// checkpoint restore between the critic's last review and the ledger's
// structural pass changes the tree on disk, and sharing a result across
// that boundary would let the ledger's gate report on a program that no
// longer exists. Keying on the tree digest makes a changed tree a cache
// miss -- a fresh, correct computation -- rather than a stale answer.
type sharedMutationResultStore struct {
	mu      sync.Mutex
	entries map[string]*sharedMutationEntry
	// executions counts how many times the underlying computation actually
	// ran, as opposed to being served from an entry already present. This is
	// the discriminating assertion PIPE-107's test requires: two consumers
	// receiving equal stageOutcome values is not enough evidence that the
	// suite ran once, because two independent runs of a deterministic check
	// can also produce equal values. The counter is unambiguous.
	executions int
}

// newSharedMutationResultStore builds an empty store. Safe for concurrent
// use; every AgentExecution gets its own via mutationResults() below.
func newSharedMutationResultStore() *sharedMutationResultStore {
	return &sharedMutationResultStore{entries: map[string]*sharedMutationEntry{}}
}

// Executions reports how many distinct whole-suite mutation computations
// this store has actually performed.
func (store *sharedMutationResultStore) Executions() int {
	store.mu.Lock()
	defer store.mu.Unlock()
	return store.executions
}

// resultFor returns the mutation outcome for key, computing it with compute
// at most once. Every subsequent caller with the same key -- including one
// racing a computation already in flight -- blocks on that one computation
// and receives its exact result, success or failure alike: a run that broke
// (an infrastructure failure, or genuine survivors found) is cached and
// handed back exactly as broke to every consumer, never silently replaced
// by a synthetic success for the caller that did not trigger it.
func (store *sharedMutationResultStore) resultFor(
	key string,
	consumer mutationResultConsumer,
	compute func() stageOutcome,
) (outcome stageOutcome, duration time.Duration, firstConsumer mutationResultConsumer, executedHere bool) {
	store.mu.Lock()
	entry, present := store.entries[key]
	if !present {
		entry = &sharedMutationEntry{}
		store.entries[key] = entry
	}
	store.mu.Unlock()

	entry.once.Do(func() {
		started := time.Now()
		entry.outcome = compute()
		entry.duration = time.Since(started)
		entry.firstConsumer = consumer
		executedHere = true
		store.mu.Lock()
		store.executions++
		store.mu.Unlock()
	})
	return entry.outcome, entry.duration, entry.firstConsumer, executedHere
}

// mutationResults returns this execution's shared mutation-result store,
// creating it on first use. Guarded by a package-level mutex rather than a
// sync.Once field on AgentExecution: the struct is defined and heavily
// edited elsewhere (agent_execution.go), and a package-level mutex protects
// the same invariant -- initialize at most once -- without adding to that
// file's import set or its contended region.
func (execution *AgentExecution) mutationResults() *sharedMutationResultStore {
	mutationResultsInitMu.Lock()
	defer mutationResultsInitMu.Unlock()
	if execution.mutationResultsStore == nil {
		execution.mutationResultsStore = newSharedMutationResultStore()
	}
	return execution.mutationResultsStore
}

var mutationResultsInitMu sync.Mutex

// checkMutationsShared is checkMutations, deduplicated across every caller
// within this run that asks the identical (worktree content, attribution)
// question (PIPE-107). The critic (agent_adversarial_review.go) and the
// pipeline ledger's atom-mutation gate (agent_stage_runner.go) both call
// this instead of checkMutations directly, each naming itself as consumer
// so PIPE-108's cost attribution below can tell whether its call was the one
// that paid for the whole-suite executions or reused a result someone else
// already computed.
func (execution *AgentExecution) checkMutationsShared(
	ctx context.Context,
	worktree string,
	attribution changeAttribution,
	consumer mutationResultConsumer,
) (stageOutcome, mutationConsumerCost) {
	store := execution.mutationResults()
	key := mutationResultKey(worktree, producedTreeDigest(worktree), attribution)
	outcome, duration, _, executedHere := store.resultFor(key, consumer, func() stageOutcome {
		return execution.checkMutations(ctx, worktree, attribution)
	})
	cost := attributeMutationCost(consumer, executedHere, duration, outcome, defaultWholeSuiteExecutionPrice())
	return withMutationCostEvidence(outcome, cost), cost
}
