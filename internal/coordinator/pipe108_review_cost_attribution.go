package coordinator

import (
	"time"

	agentloop "codeflux.dev/codeflux/internal/agent"
	"codeflux.dev/codeflux/internal/domain"
)

// wholeSuiteExecutionPrice is what one whole-suite `go test ./...` execution
// costs, in exact minor units (PIPE-108; AGENTS.md forbids binary floating
// point for currency). Known is false -- never a manufactured zero -- when
// nothing has priced a whole-suite execution: no rate table for
// infrastructure/compute cost exists in this codebase yet, only for provider
// token cost, so the honest default is "unpriced", not "free".
type wholeSuiteExecutionPrice struct {
	Known                  bool
	MinorUnitsPerExecution int64
	Currency               domain.CurrencyCode
}

// defaultWholeSuiteExecutionPrice is what checkMutationsShared prices a
// whole-suite execution at absent any configured rate: unknown. Exists as a
// single named seam so a future ticket that establishes a real
// infrastructure-cost rate changes one function, not every call site.
func defaultWholeSuiteExecutionPrice() wholeSuiteExecutionPrice {
	return wholeSuiteExecutionPrice{}
}

// mutationConsumerCost is one consumer's (critic or ledger) share of a
// run's mutation-analysis cost and wall-clock time (PIPE-108; plan.md §25
// Cost, §26 Benchmark Timing).
//
// PIPE-107's shared result means at most one of the two consumers asking
// about the identical (tree, attribution) question actually triggers the
// whole-suite executions; the other receives that computation's answer for
// free. Before this, the cost was doubled and unattributed -- both callers
// paid for their own full mutation pass and nothing recorded that either had
// -- which is exactly backwards: the true cost was one execution, uncounted,
// rather than two, unattributed. ExecutedHere distinguishes the consumer
// that paid for the shared computation from the one that reused it, so the
// two are never both charged for the same execution (no double count) and
// never both charged nothing (no missing charge).
type mutationConsumerCost struct {
	// Consumer names who this cost describes.
	Consumer mutationResultConsumer
	// ExecutedHere is true when this consumer's call was the one that
	// actually triggered the whole-suite executions PIPE-107's shared
	// result answers; false when it received an already-computed result.
	ExecutedHere bool
	// Executions is the number of whole-suite `go test ./...` runs the
	// shared computation performed: one baseline run plus one per mutant
	// that reached the suite (mutants discarded for failing to build never
	// reach it). Exact when checkMutations completed normally, which always
	// records mutations_applied; a safe non-zero floor of 1 otherwise,
	// because every completed call -- even one that broke on an
	// undoable-restore failure -- ran at least the baseline suite before
	// anything else could happen. Always 0 for a consumer that did not
	// execute here.
	Executions int
	// WallClock is the exact wall-clock duration PIPE-107's shared
	// computation took, attributed only to the consumer that triggered it.
	// A consumer that reused a shared result is charged zero, not the same
	// duration duplicated -- this is §26 Benchmark Timing's attribution: the
	// price of reviewing shown separately from the price of building,
	// rather than the same span counted under both.
	WallClock time.Duration
	// Cost is the same never-manufactured-zero-for-unknown shape the run's
	// other cost figures already use (agentloop.ExactCostSummary, built for
	// provider cost in agent_execution_completion.go's BudgetCompletionSummary):
	// Known is false when no whole-suite execution price has been
	// configured. When a price is known, a consumer that did not execute
	// here is charged a real, known zero (Numerator 0) -- it is not that its
	// cost is unknown, it is that it is exactly nothing, because someone
	// else already paid.
	Cost agentloop.ExactCostSummary
}

// mutationWholeSuiteExecutions is the number of `go test ./...` runs the
// checkMutations call behind outcome performed. See mutationConsumerCost's
// Executions field doc for the exactness guarantee and its one approximated
// edge case.
func mutationWholeSuiteExecutions(outcome stageOutcome) int {
	if outcome.Skipped {
		// Every skip path in checkMutations returns before the baseline
		// suite ever runs (no source, no candidates, or every candidate
		// mechanically equivalent) -- zero whole-suite executions, exactly.
		return 0
	}
	if applied, ok := outcome.Evidence["mutations_applied"].(int); ok {
		return applied + 1 // +1 for the unmutated baseline run.
	}
	// checkMutations completed (not skipped) but left no mutations_applied
	// evidence. Its only such path is the very first broke(): the
	// unmutated baseline suite itself failed, before any mutant was ever
	// sampled. That is exactly one whole-suite execution. A later broke()
	// -- an undoable-restore failure mid-loop -- carries mutations_applied
	// in evidenceBase already built before that return, so it does not
	// reach this branch; this floor is exact for the case that does.
	return 1
}

// attributeMutationCost turns one checkMutationsShared call's outcome into
// this consumer's exact share of the cost (PIPE-108). Arithmetic here is
// integer multiplication only (MinorUnitsPerExecution * executions): see
// TestPIPE108_NoFloatingPointInCostArithmetic, which fails this file's build
// intent if a float type is ever introduced into it.
func attributeMutationCost(
	consumer mutationResultConsumer,
	executedHere bool,
	wallClock time.Duration,
	outcome stageOutcome,
	price wholeSuiteExecutionPrice,
) mutationConsumerCost {
	result := mutationConsumerCost{Consumer: consumer, ExecutedHere: executedHere}
	if !executedHere {
		if price.Known {
			// A real, known zero: this consumer performed no execution, so
			// it owes nothing, and that is a fact rather than an unpriced
			// gap.
			result.Cost = agentloop.ExactCostSummary{
				Known: true, Numerator: 0, Denominator: 1, Currency: price.Currency,
			}
		}
		return result
	}
	result.Executions = mutationWholeSuiteExecutions(outcome)
	result.WallClock = wallClock
	if !price.Known {
		// AGENTS.md's money rule and agentloop.ExactCostSummary's own
		// contract: an unpriced execution is recorded unknown, never as a
		// manufactured zero that would understate what reviewing cost.
		return result
	}
	executions := int64(result.Executions)
	if executions != 0 && price.MinorUnitsPerExecution != 0 &&
		(price.MinorUnitsPerExecution > maxSafeMinorUnits/executions) {
		// Overflow would occur; report unknown rather than an exact-looking
		// number that has silently wrapped. This is not reachable with any
		// price or execution count this codebase can currently produce, but
		// the guard is cheap and the alternative -- a wrapped int64 read as
		// a real charge -- is a worse failure than "unknown".
		return result
	}
	result.Cost = agentloop.ExactCostSummary{
		Known: true, Numerator: price.MinorUnitsPerExecution * executions,
		Denominator: 1, Currency: price.Currency,
	}
	return result
}

// maxSafeMinorUnits bounds attributeMutationCost's overflow guard.
const maxSafeMinorUnits = int64(1) << 62

// withMutationCostEvidence returns outcome with PIPE-108's attribution
// recorded in its Evidence map, so whichever ledger record or finding this
// outcome ends up backing carries the same visible cost split that
// mutationConsumerCost exposes to code. The original Evidence map is never
// mutated in place: outcome may be a cached entry a second, concurrent
// consumer is reading at the same moment, and mutating shared state out from
// under it would be exactly the kind of aliasing bug PIPE-107's sharing must
// not introduce.
func withMutationCostEvidence(outcome stageOutcome, cost mutationConsumerCost) stageOutcome {
	evidence := make(map[string]any, len(outcome.Evidence)+5)
	for key, value := range outcome.Evidence {
		evidence[key] = value
	}
	evidence["mutation_cost_consumer"] = string(cost.Consumer)
	evidence["mutation_cost_executed_here"] = cost.ExecutedHere
	evidence["mutation_cost_executions_here"] = cost.Executions
	evidence["mutation_cost_wall_clock_nanoseconds"] = cost.WallClock.Nanoseconds()
	evidence["mutation_cost_known"] = cost.Cost.Known
	if cost.Cost.Known {
		evidence["mutation_cost_minor_units"] = cost.Cost.Numerator
		evidence["mutation_cost_currency"] = string(cost.Cost.Currency)
	}
	outcome.Evidence = evidence
	return outcome
}
