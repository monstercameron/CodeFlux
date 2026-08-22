package coordinator

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"codeflux.dev/codeflux/internal/domain"
)

func mustCurrency(t *testing.T, code string) domain.CurrencyCode {
	t.Helper()
	currency, err := domain.ParseCurrencyCode(code)
	if err != nil {
		t.Fatalf("ParseCurrencyCode(%q): %v", code, err)
	}
	return currency
}

// TestPIPE108_ExecutingConsumerIsChargedExactPriceTimesExecutions proves the
// priced side of attribution: a consumer that triggered the shared
// computation is charged exactly price * executions, in integer minor
// units, with executions read from the real evidence checkMutations
// produces (mutations_applied + the baseline run).
func TestPIPE108_ExecutingConsumerIsChargedExactPriceTimesExecutions(t *testing.T) {
	usd := mustCurrency(t, "USD")
	outcome := broke("the tests caught 4 of 6 deliberate defects", map[string]any{
		"mutations_applied": 5,
	})
	cost := attributeMutationCost(
		mutationResultConsumerCritic, true, 250*time.Millisecond, outcome,
		wholeSuiteExecutionPrice{Known: true, MinorUnitsPerExecution: 7, Currency: usd},
	)
	if !cost.Cost.Known {
		t.Fatalf("cost.Known = false with a configured price, want true: %+v", cost)
	}
	// executions = mutations_applied (5) + 1 baseline = 6; 6 * 7 = 42.
	const want = int64(42)
	if cost.Cost.Numerator != want || cost.Cost.Denominator != 1 {
		t.Fatalf("cost = %d/%d, want %d/1", cost.Cost.Numerator, cost.Cost.Denominator, want)
	}
	if cost.Executions != 6 {
		t.Fatalf("cost.Executions = %d, want 6", cost.Executions)
	}
	if cost.Cost.Currency != usd {
		t.Fatalf("cost.Currency = %q, want %q", cost.Cost.Currency, usd)
	}
	if cost.WallClock != 250*time.Millisecond {
		t.Fatalf("cost.WallClock = %s, want 250ms", cost.WallClock)
	}
}

// TestPIPE108_ReusingConsumerIsChargedKnownZeroNotUnknown covers the other
// half of "the totals reconcile exactly": a consumer that reused
// PIPE-107's shared result performed no execution of its own, and when a
// price IS configured that is a real, known zero -- distinct from "unknown"
// -- because the question "what would this have cost" has a definite
// answer here: nothing, because somebody else already paid.
func TestPIPE108_ReusingConsumerIsChargedKnownZeroNotUnknown(t *testing.T) {
	usd := mustCurrency(t, "USD")
	outcome := held("caught everything", map[string]any{"mutations_applied": 5})
	cost := attributeMutationCost(
		mutationResultConsumerLedger, false, 0, outcome,
		wholeSuiteExecutionPrice{Known: true, MinorUnitsPerExecution: 7, Currency: usd},
	)
	if !cost.Cost.Known {
		t.Fatalf("a reusing consumer under a known price must report a known zero, got unknown: %+v", cost)
	}
	if cost.Cost.Numerator != 0 {
		t.Fatalf("cost.Numerator = %d, want 0", cost.Cost.Numerator)
	}
	if cost.Executions != 0 {
		t.Fatalf("cost.Executions = %d, want 0 -- this consumer did not execute", cost.Executions)
	}
	if cost.WallClock != 0 {
		t.Fatalf("cost.WallClock = %s, want 0", cost.WallClock)
	}
}

// TestPIPE108_UnknownPriceIsRecordedUnknownNotZero is the repo's money rule
// (AGENTS.md, and agentloop.ExactCostSummary's own doc: "never serializes an
// unknown amount as zero") applied to this new cost path directly: with no
// price configured, the executing consumer's cost must come back Known:
// false, never a manufactured Numerator of 0 that would misreport "free" as
// if it were a measured fact.
func TestPIPE108_UnknownPriceIsRecordedUnknownNotZero(t *testing.T) {
	outcome := held("caught everything", map[string]any{"mutations_applied": 3})
	cost := attributeMutationCost(
		mutationResultConsumerCritic, true, 100*time.Millisecond, outcome,
		wholeSuiteExecutionPrice{}, // Known: false -- no price configured.
	)
	if cost.Cost.Known {
		t.Fatalf("cost.Known = true with no configured price, want false (unknown, not zero): %+v", cost.Cost)
	}
	if cost.Cost.Numerator != 0 {
		t.Fatalf("an unknown cost must not carry a stray non-zero numerator either: %+v", cost.Cost)
	}
	// Execution count and wall clock are still exact facts, independent of
	// whether a price exists to convert them into money.
	if cost.Executions != 4 || cost.WallClock != 100*time.Millisecond {
		t.Fatalf("execution facts must remain exact even when price is unknown: %+v", cost)
	}
}

// TestPIPE108_DefaultPriceIsUnknown proves the production wiring's actual
// default (checkMutationsShared calls defaultWholeSuiteExecutionPrice) is
// itself honest: no infrastructure-cost rate table exists in this codebase
// yet, so the shipped default must be unknown, not an invented zero or an
// invented non-zero rate nobody configured.
func TestPIPE108_DefaultPriceIsUnknown(t *testing.T) {
	price := defaultWholeSuiteExecutionPrice()
	if price.Known {
		t.Fatalf("defaultWholeSuiteExecutionPrice() = %+v, want Known: false", price)
	}
}

// TestPIPE108_CriticAndLedgerCostsReconcileExactly is the ticket's explicit
// heavy-test requirement: critic cost is attributed to the critic and NOT
// double-counted into build/ledger cost. Simulates the real pairing
// checkMutationsShared produces -- one executing consumer, one reusing
// consumer, over the identical outcome -- and asserts the sum equals
// exactly one execution's price, never two.
func TestPIPE108_CriticAndLedgerCostsReconcileExactly(t *testing.T) {
	usd := mustCurrency(t, "USD")
	price := wholeSuiteExecutionPrice{Known: true, MinorUnitsPerExecution: 11, Currency: usd}
	outcome := held("caught everything", map[string]any{"mutations_applied": 2})

	criticCost := attributeMutationCost(mutationResultConsumerCritic, true, 400*time.Millisecond, outcome, price)
	ledgerCost := attributeMutationCost(mutationResultConsumerLedger, false, 0, outcome, price)

	// executions = 2 + 1 baseline = 3; one execution's price = 3 * 11 = 33.
	const onePricedExecution = int64(33)
	total := criticCost.Cost.Numerator + ledgerCost.Cost.Numerator
	if total != onePricedExecution {
		t.Fatalf("critic(%d) + ledger(%d) = %d, want exactly %d (one execution's price, not two)",
			criticCost.Cost.Numerator, ledgerCost.Cost.Numerator, total, onePricedExecution)
	}
	if criticCost.Cost.Numerator != onePricedExecution {
		t.Fatalf("the executing consumer must carry the whole price, got %d", criticCost.Cost.Numerator)
	}
	if ledgerCost.Cost.Numerator != 0 {
		t.Fatalf("the reusing consumer must carry none of it, got %d", ledgerCost.Cost.Numerator)
	}
	totalWallClock := criticCost.WallClock + ledgerCost.WallClock
	if totalWallClock != 400*time.Millisecond {
		t.Fatalf("total wall clock = %s, want exactly the one execution's 400ms (not doubled)", totalWallClock)
	}
}

// TestPIPE108_OverflowGuardReturnsUnknownRatherThanWrappedInteger proves the
// exact-integer arithmetic refuses to silently wrap: a price and execution
// count large enough to overflow int64 must come back Known: false rather
// than a wrapped, wrong-looking-exact number.
func TestPIPE108_OverflowGuardReturnsUnknownRatherThanWrappedInteger(t *testing.T) {
	usd := mustCurrency(t, "USD")
	outcome := held("ok", map[string]any{"mutations_applied": 1_000_000_000})
	cost := attributeMutationCost(
		mutationResultConsumerCritic, true, time.Second, outcome,
		wholeSuiteExecutionPrice{Known: true, MinorUnitsPerExecution: 1 << 40, Currency: usd},
	)
	if cost.Cost.Known {
		t.Fatalf("an overflowing computation must report unknown rather than a wrapped value: %+v", cost.Cost)
	}
}

// TestPIPE108_ExecutionCountFloorsToOneOnEvidencelessBreak covers
// mutationWholeSuiteExecutions' one approximated edge: checkMutations'
// earliest broke() (the unmutated baseline suite itself failed) carries no
// evidence map at all, yet the baseline run genuinely happened. The count
// must floor to 1, never silently read as 0 (which would understate cost)
// or panic on the missing evidence key.
func TestPIPE108_ExecutionCountFloorsToOneOnEvidencelessBreak(t *testing.T) {
	outcome := broke("the unmutated baseline suite failed, so mutation evidence "+
		"cannot distinguish a planted defect", nil)
	if count := mutationWholeSuiteExecutions(outcome); count != 1 {
		t.Fatalf("mutationWholeSuiteExecutions = %d, want 1 for an evidence-less broke", count)
	}
}

// TestPIPE108_ExecutionCountIsZeroForASkip covers the other end: every skip
// path in checkMutations returns before the baseline suite ever runs.
func TestPIPE108_ExecutionCountIsZeroForASkip(t *testing.T) {
	outcome := skipped("the run produced no source to mutate")
	if count := mutationWholeSuiteExecutions(outcome); count != 0 {
		t.Fatalf("mutationWholeSuiteExecutions = %d, want 0 for a skip", count)
	}
}

// TestPIPE108_SharedCallSitesRecordCostEvidence is the integration proof:
// driven through checkMutationsShared exactly as the critic and the ledger
// call it, the returned outcome's Evidence carries PIPE-108's attribution,
// distinguishing the executing call from the reusing one, and honestly
// reports the cost as unknown under the shipped default price.
func TestPIPE108_SharedCallSitesRecordCostEvidence(t *testing.T) {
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
	criticOutcome, _ := execution.checkMutationsShared(
		t.Context(), worktree, attribution, mutationResultConsumerCritic)
	ledgerOutcome, _ := execution.checkMutationsShared(
		t.Context(), worktree, attribution, mutationResultConsumerLedger)

	if criticOutcome.Evidence["mutation_cost_consumer"] != "critic" {
		t.Fatalf("critic evidence mutation_cost_consumer = %v, want \"critic\"",
			criticOutcome.Evidence["mutation_cost_consumer"])
	}
	if criticOutcome.Evidence["mutation_cost_executed_here"] != true {
		t.Fatalf("critic evidence mutation_cost_executed_here = %v, want true",
			criticOutcome.Evidence["mutation_cost_executed_here"])
	}
	if ledgerOutcome.Evidence["mutation_cost_consumer"] != "ledger" {
		t.Fatalf("ledger evidence mutation_cost_consumer = %v, want \"ledger\"",
			ledgerOutcome.Evidence["mutation_cost_consumer"])
	}
	if ledgerOutcome.Evidence["mutation_cost_executed_here"] != false {
		t.Fatalf("ledger evidence mutation_cost_executed_here = %v, want false",
			ledgerOutcome.Evidence["mutation_cost_executed_here"])
	}
	if criticOutcome.Evidence["mutation_cost_known"] != false {
		t.Fatalf("mutation_cost_known = %v, want false under the shipped unknown-price default",
			criticOutcome.Evidence["mutation_cost_known"])
	}
	if _, present := criticOutcome.Evidence["mutation_cost_minor_units"]; present {
		t.Fatal("an unknown cost must not carry a mutation_cost_minor_units key at all")
	}
	// The two consumers' own underlying Evidence (survivors, mutations_applied,
	// etc.) must still be present and identical -- augmenting with cost fields
	// must not have dropped or diverged the original checkMutations evidence.
	if criticOutcome.Evidence["mutations_applied"] != ledgerOutcome.Evidence["mutations_applied"] {
		t.Fatalf("mutations_applied diverged between the two consumers: critic=%v ledger=%v",
			criticOutcome.Evidence["mutations_applied"], ledgerOutcome.Evidence["mutations_applied"])
	}
}

// TestPIPE108_WithMutationCostEvidenceDoesNotMutateTheSharedEntry proves
// withMutationCostEvidence copies rather than mutates outcome.Evidence in
// place. The cached entry inside sharedMutationResultStore is read by every
// consumer of a given key; if augmenting one consumer's copy mutated the
// map backing the cache, a second consumer's read could race with it or
// observe fields it never asked for.
func TestPIPE108_WithMutationCostEvidenceDoesNotMutateTheSharedEntry(t *testing.T) {
	original := held("ok", map[string]any{"mutations_applied": 1})
	cost := mutationConsumerCost{Consumer: mutationResultConsumerCritic, ExecutedHere: true}
	augmented := withMutationCostEvidence(original, cost)

	if _, present := original.Evidence["mutation_cost_consumer"]; present {
		t.Fatal("withMutationCostEvidence must not mutate the original Evidence map in place")
	}
	if _, present := augmented.Evidence["mutation_cost_consumer"]; !present {
		t.Fatal("the returned outcome must carry the new attribution fields")
	}
	if len(original.Evidence) != 1 {
		t.Fatalf("original Evidence map grew from the augmentation: %+v", original.Evidence)
	}
}

// TestPIPE108_NoFloatingPointInCostArithmetic is the ticket's explicit
// requirement: a test that fails if a float enters the path. Static rather
// than behavioural on purpose -- a behavioural test can only catch a float
// that happens to lose precision on the specific numbers it tries, while
// this catches the type itself being introduced at all, in either file
// PIPE-108 added.
func TestPIPE108_NoFloatingPointInCostArithmetic(t *testing.T) {
	_, thisFile, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("could not resolve this test file's own path")
	}
	directory := filepath.Dir(thisFile)
	for _, name := range []string{
		"pipe108_review_cost_attribution.go",
		"pipe107_shared_mutation_result.go",
	} {
		content, err := os.ReadFile(filepath.Join(directory, name))
		if err != nil {
			t.Fatalf("reading %s: %v", name, err)
		}
		for _, forbidden := range []string{"float32", "float64"} {
			if strings.Contains(string(content), forbidden) {
				t.Errorf("%s contains %q: cost arithmetic must be exact integers throughout", name, forbidden)
			}
		}
	}
}
