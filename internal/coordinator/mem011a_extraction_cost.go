// Package coordinator: MEM-011a -- deterministic extraction's own cost line.
//
// §25 Cost tracks "model tokens and price," "tool and infrastructure cost,"
// and "agent coordination overhead" as separate figures, and "total cost per
// accepted change" is supposed to account for all of it. Deterministic
// extraction (MEM-006 through MEM-011, ExtractDeterministicFactsAtEpisodeClose)
// calls no priced provider -- it is pure SQLite reads/writes and Go -- so its
// price has never been a token or currency figure the run's existing
// accounting could represent, and DeterministicExtractionSummary.Duration
// (episode_lifecycle.go) measures its wall-clock cost but nothing ever turns
// that measurement into a reported cost line. Five extractors running on
// every closed episode is exactly the "unaccounted work in a milestone that
// accounts for everything else" this ticket names.
//
// This mirrors PIPE-108's already-established shape for the SAME kind of
// problem (mutation testing's whole-suite executions, also infrastructure
// compute with no configured price) almost exactly:
// pipe108_review_cost_attribution.go's wholeSuiteExecutionPrice/
// defaultWholeSuiteExecutionPrice/attributeMutationCost. That precedent is
// followed here rather than re-derived, because the answer to "what is an
// unpriced infrastructure cost worth" cannot honestly differ between the two
// call sites: AGENTS.md's money rule (never a binary float) and
// agentloop.ExactCostSummary's own contract (Known false, never a
// manufactured zero, when nothing has priced the work) apply identically.
package coordinator

import (
	agentloop "codeflux.dev/codeflux/internal/agent"
	"codeflux.dev/codeflux/internal/domain"
)

// extractionPrice is what one ExtractDeterministicFactsAtEpisodeClose call
// costs, in exact minor units (AGENTS.md: no binary floating point for
// currency).
//
// Known is false -- never a manufactured zero -- when nothing has priced
// deterministic-extraction infrastructure work: no compute/infrastructure
// rate table exists in this codebase yet, only provider_pricing_revisions
// for token cost (internal/storage/provider_accounting_repository.go), and
// extraction calls no priced provider at all. Reporting Known:true,
// Numerator:0 here would claim "this cost nothing," which is a different,
// stronger, and currently unsupported claim than "nothing has priced it."
type extractionPrice struct {
	Known             bool
	MinorUnitsPerPass int64
	Currency          domain.CurrencyCode
}

// defaultExtractionPrice is what production prices one extraction pass at,
// absent any configured infrastructure rate: unknown. A single named seam,
// mirroring defaultWholeSuiteExecutionPrice, so a future ticket that
// establishes a real infrastructure-cost rate changes one function rather
// than every call site.
func defaultExtractionPrice() extractionPrice {
	return extractionPrice{}
}

// attributeExtractionCost turns one extraction pass into MEM-011a's own cost
// line: an agentloop.ExactCostSummary in the exact same shape every other
// per-mechanism cost figure in a run uses (mutationConsumerCost.Cost,
// BudgetCompletionSummary's own four fields), so a caller that already knows
// how to fold one of those into a total can fold this one in the same way --
// ordinary integer addition on Numerator/Denominator once Currency agrees,
// never float arithmetic, and never treating an unknown component as a zero
// contribution.
//
// count is how many extraction passes this cost line covers (normally 1,
// ExtractDeterministicFactsAtEpisodeClose's own single call); it exists so a
// caller aggregating cost across an episode's several closes -- MEM-011a's
// own "five extractors over an eight-attempt episode" -- can price the whole
// episode's extraction work with one exact multiplication rather than
// float-accumulating per-call amounts.
func attributeExtractionCost(price extractionPrice, count int64) agentloop.ExactCostSummary {
	if !price.Known || count == 0 {
		return agentloop.ExactCostSummary{}
	}
	if price.MinorUnitsPerPass != 0 && count != 0 &&
		(price.MinorUnitsPerPass > maxSafeMinorUnits/count ||
			price.MinorUnitsPerPass < -maxSafeMinorUnits/count) {
		// Overflow would occur; report unknown rather than a wrapped int64
		// read as a real charge. Not reachable with any price or pass count
		// this codebase can currently produce; the guard is cheap and the
		// alternative is a worse failure than "unknown". Reuses
		// pipe108_review_cost_attribution.go's maxSafeMinorUnits rather than
		// declaring a second bound for the identical purpose.
		return agentloop.ExactCostSummary{}
	}
	return agentloop.ExactCostSummary{
		Known: true, Numerator: price.MinorUnitsPerPass * count,
		Denominator: 1, Currency: price.Currency,
	}
}
