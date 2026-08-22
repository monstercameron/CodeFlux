// Package storage: MEM-029's cost summary. MEM-028 records, per run, whether
// it was SEEDED (trusted the prior) or EXPLORING (bypassed it and went to
// the ladder's bottom regardless). This file reads that recorded population
// split back out and reports it as two separate costed populations, plus the
// observed exploration fraction, so a reader is never handed the seeded
// population's cost as though it were everyone's -- the exact confusion the
// ticket exists to prevent.
//
// AGENTS.md forbids binary floating point for currency: every cost here is
// exact integer minor units (ExactMinorCost), and a run whose price is
// unknown is counted as unknown, never folded in as a zero that would
// silently understate what a population actually cost.
package storage

import (
	"context"
	"fmt"

	"codeflux.dev/codeflux/internal/domain"
)

// SeedingPopulationCost is one population's (seeded, exploring,
// unclassified, or every run together) run count and exact cost.
type SeedingPopulationCost struct {
	RunCount int
	// KnownCost is the exact sum of every run in this population whose price
	// was known. Nil when not a single run in the population had a known
	// price -- distinct from a population whose known total happens to be
	// zero.
	KnownCost *ExactMinorCost
	// UnknownCostRunCount is how many runs in this population had no known
	// price, named rather than silently folded into KnownCost as a zero.
	UnknownCostRunCount int
}

// SeedingCostSummary is MEM-029's report: MEM-028's seeded and exploring
// populations, reported on separate lines, plus the observed exploration
// fraction over the runs this summary could classify.
type SeedingCostSummary struct {
	// ObservedExplorationFraction is Exploring.RunCount divided by
	// (Seeded.RunCount + Exploring.RunCount).
	// ObservedExplorationFractionKnown is false when that denominator is
	// zero: an empty or entirely-unclassified summary reports no fraction,
	// never a fabricated one.
	ObservedExplorationFraction      float64
	ObservedExplorationFractionKnown bool

	Seeded    SeedingPopulationCost
	Exploring SeedingPopulationCost
	// Unclassified holds every run recorded with
	// domain.SeedingDispositionUnknown -- a row written before MEM-028 ran,
	// or by a caller that genuinely could not say which arm a run was on.
	// Reported on its own line: never merged into Seeded, which would
	// misrepresent an unclassified run as though the prior had been
	// deliberately trusted, and never dropped, which would break Overall's
	// exact-sum property below.
	Unclassified SeedingPopulationCost
	// Overall is every recorded run together. Seeded, Exploring, and
	// Unclassified sum to Overall exactly, in both run count and known
	// cost -- this is asserted by test, not merely arranged by convention.
	Overall SeedingPopulationCost
}

// RunCostLookup supplies one run's exact cost, or nil when that run's price
// is unknown. It is a function rather than a map so a caller can back it
// with whatever accounting it already has on hand without this file needing
// to know that shape.
type RunCostLookup func(domain.RunID) *ExactMinorCost

// ReportSeedingCostSummary reads MEM-028's per-run seeded/exploring
// disposition from every recorded run_rung_ladder_progressions row and folds
// each run's cost, from costOf, into MEM-029's cost summary.
//
// costOf is consulted once per recorded run. A nil return for a run records
// that run's price as unknown rather than a fabricated zero.
func (repositories *Repositories) ReportSeedingCostSummary(
	ctx context.Context,
	costOf RunCostLookup,
) (SeedingCostSummary, error) {
	if costOf == nil {
		return SeedingCostSummary{}, fmt.Errorf(
			"a run cost lookup must be supplied, even one that always returns unknown")
	}
	rows, err := repositories.database.sql.QueryContext(
		ctx, `SELECT run_id, seeding_disposition FROM run_rung_ladder_progressions`,
	)
	if err != nil {
		return SeedingCostSummary{}, classify("report seeding cost summary", err)
	}
	defer rows.Close()

	var summary SeedingCostSummary
	for rows.Next() {
		var rawRunID, disposition string
		if scanErr := rows.Scan(&rawRunID, &disposition); scanErr != nil {
			return SeedingCostSummary{}, classify("report seeding cost summary", scanErr)
		}
		runID, parseErr := domain.ParseRunID(rawRunID)
		if parseErr != nil {
			return SeedingCostSummary{}, classify("report seeding cost summary", parseErr)
		}
		typedDisposition := domain.SeedingDisposition(disposition)
		if !typedDisposition.Valid() {
			return SeedingCostSummary{}, fmt.Errorf(
				"%q is not a valid seeding disposition", disposition)
		}

		cost := costOf(runID)
		if err := addSeedingCostRun(&summary.Overall, cost); err != nil {
			return SeedingCostSummary{}, err
		}
		var target *SeedingPopulationCost
		switch typedDisposition {
		case domain.SeedingDispositionSeeded:
			target = &summary.Seeded
		case domain.SeedingDispositionExploring:
			target = &summary.Exploring
		default:
			target = &summary.Unclassified
		}
		if err := addSeedingCostRun(target, cost); err != nil {
			return SeedingCostSummary{}, err
		}
	}
	if err := rows.Err(); err != nil {
		return SeedingCostSummary{}, classify("report seeding cost summary", err)
	}

	classified := summary.Seeded.RunCount + summary.Exploring.RunCount
	if classified > 0 {
		summary.ObservedExplorationFractionKnown = true
		summary.ObservedExplorationFraction =
			float64(summary.Exploring.RunCount) / float64(classified)
	}
	return summary, nil
}

// addSeedingCostRun folds one run's cost into a population, keeping a
// missing price as an unknown count rather than a zero, and summing known
// costs exactly (addExactCosts, budget_repository.go) rather than as
// floating point.
func addSeedingCostRun(target *SeedingPopulationCost, cost *ExactMinorCost) error {
	target.RunCount++
	if cost == nil {
		target.UnknownCostRunCount++
		return nil
	}
	normalized, err := normalizeExactCost(*cost)
	if err != nil {
		return err
	}
	if target.KnownCost == nil {
		target.KnownCost = &normalized
		return nil
	}
	summed, err := addExactCosts(*target.KnownCost, normalized)
	if err != nil {
		return err
	}
	target.KnownCost = &summed
	return nil
}
