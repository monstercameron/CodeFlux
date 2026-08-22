package pipeline

import "fmt"

// PIPE-091. docs/plan.md §33 "The Reviewer": the model that reviews is
// chosen from measurement, not from the rating (TierSeedRungIndex /
// SeedRungForTier, pipe092_tier_seed_rung.go, which is the RATING path this
// file deliberately does not consult). By review time the code exists and
// the flow has already computed what it is: branch counts and loop nesting
// (producedFunction.Branches / .LoopDepth, agent_stage_structure.go, the
// same facts PIPE-135's complexityQualificationFor names the limits of),
// path coverage (StagePathCoverage's changed-line coverage percentage,
// agent_stage_unit_verification.go), and -- most directly -- which
// deliberate defects the tests failed to catch: the surviving mutants from
// the shared mutation result pipe107_shared_mutation_result.go computes
// once per run for both the critic and the pipeline ledger's atom-mutation
// gate to consume, already split by mutation_classification.go's
// classify-before-score discipline into Distinct/Unknown/Equivalent.
//
// That last input is the ticket's whole point, in the order the ticket
// states it: "and above all which deliberate defects survived." A surviving
// mutant is not automatically evidence of a blind spot -- only a surviving
// DISTINCT mutant is: mutation_classification.go's ClassificationEquivalent
// mutants are, by construction, changes that cannot produce an observable
// difference, so their survival proves nothing about whether the tests can
// see a real defect. A surviving UNKNOWN mutant (never classified either
// way) is treated as real but weaker evidence here -- see
// escalationStepsPerSurvivingUnknownMutant's comment for why that
// conservative call was made rather than either extreme (ignoring it, or
// weighting it the same as a confirmed distinct survivor).
//
// ReviewingRungFromMeasurement is kept a pure function of already-measured
// inputs on purpose: it takes counts, not a stageOutcome or a run, so it is
// testable without executing anything and cannot itself trigger a second
// mutation run -- pipe107's shared result is computed once and this
// function only ever reads a summary of it. Wiring it to that shared
// result and to StageStructure/StagePathCoverage's own facts is a call site
// change in agent_execution.go, which this ticket set reserves for a single
// wiring packet; this file is the clean seam that call site is asked to
// use.

// ReviewMeasurements is everything ReviewingRungFromMeasurement reads.
//
// Measured must be set true by a caller that actually populated the other
// fields from a real run. The zero value (Measured: false) is what an
// absent measurement set looks like, and ReviewingRungFromMeasurement
// refuses it explicitly (EmptyReviewMeasurementsError) rather than reading
// every field as zero and silently returning the cheapest rung: a genuinely
// trivial function (no branches, no nesting, full coverage, no survivors)
// and a measurement set nobody ever computed are not the same fact, and
// only one of them licenses spending the least on review.
type ReviewMeasurements struct {
	// Measured is the explicit "this was actually computed" flag, the same
	// role changeAttribution.Established plays for attribution: distinguishing
	// a populated, all-clear measurement from one that was never taken.
	Measured bool
	// Branches mirrors producedFunction.Branches: the number of decision
	// points in the produced body.
	Branches int
	// LoopDepth mirrors producedFunction.LoopDepth: the deepest nesting of
	// loops in the produced body.
	LoopDepth int
	// PathCoveragePercent is StagePathCoverage's changed-line coverage
	// percentage for the produced code, 0-100.
	PathCoveragePercent float64
	// SurvivingDistinctMutants is how many mutants classified
	// mutation_classification.go's ClassificationDistinct were NOT caught
	// by the suite -- a real, unresolved obligation the tests currently
	// cannot see.
	SurvivingDistinctMutants int
	// SurvivingUnknownMutants is how many mutants reached scoring still
	// classified ClassificationUnknown -- never resolved either way.
	SurvivingUnknownMutants int
	// SurvivingEquivalentMutants is how many mutants classified
	// ClassificationEquivalent survived. It is carried here for
	// completeness and reporting only: ReviewingRungFromMeasurement never
	// adds it to the escalation total, because an equivalent mutant is
	// defined as one that changed nothing observable, so its survival is
	// not evidence the tests are blind to anything.
	SurvivingEquivalentMutants int
}

// EmptyReviewMeasurementsError is returned when ReviewingRungFromMeasurement
// is asked to choose a reviewing rung from a measurement set nobody
// populated (ReviewMeasurements.Measured is false). Defaulting an absent
// measurement to the cheapest rung would silently spend the least on review
// exactly when there is no basis for believing that is safe, which is the
// failure this ticket exists to close on the rating side (PIPE-087's "bias
// low where two tiers fit" is a documented, deliberate choice; an absent
// measurement collapsing to the cheapest rung would be the same outcome by
// accident, with none of the justification).
type EmptyReviewMeasurementsError struct{}

func (EmptyReviewMeasurementsError) Error() string {
	return "review measurements are empty (Measured is false); a reviewing " +
		"rung cannot be chosen from an absent measurement set without " +
		"silently defaulting to the cheapest rung"
}

// Escalation weights, named and separated by kind rather than folded into
// one formula, so each can be read, disputed, and tested on its own:
//
//   - The structural proxies (branch count, loop nesting, missing path
//     coverage) are cheap signals about how hard code is to review. Each
//     converts a raw measurement into whole escalation steps by integer
//     division against a declared "how much of this raw measurement equals
//     one step" divisor, so the mapping is exact and reproducible rather
//     than a smoothed curve nobody can re-derive by hand.
//   - The mutation-evidence weights are deliberately larger per occurrence
//     than any single structural step: a surviving distinct mutant is not a
//     proxy for review difficulty, it is a specific, already-observed
//     defect the tests failed to see, which the plan names as the strongest
//     signal available ("most directly ... which deliberate defects
//     survived").
const (
	// branchesPerEscalationStep: every full multiple of this many decision
	// points in the produced body adds one escalation step.
	branchesPerEscalationStep = 3
	// loopDepthPerEscalationStep: every full multiple of this many levels
	// of loop nesting adds one escalation step. Kept at 1 -- unlike branch
	// count, each additional level of loop nesting is itself a
	// multiplicative jump in the number of paths through the code, so it is
	// not diluted the way a flat branch count is.
	loopDepthPerEscalationStep = 1
	// uncoveredPercentPerEscalationStep: every full multiple of this many
	// percentage points of MISSING path coverage (100 - PathCoveragePercent)
	// adds one escalation step.
	uncoveredPercentPerEscalationStep = 25.0

	// escalationStepsPerSurvivingUnknownMutant is the per-mutant weight for
	// a surviving mutant that was never classified either way. Treated
	// conservatively: real evidence a defect might be invisible to the
	// tests (an unresolved mutant is not evidence the suite is adequate --
	// see MutationScore's own doc comment, which holds unknown mutants in
	// the denominator for exactly this reason), but not certain evidence of
	// one the way a confirmed distinct survivor is, so it is weighted at
	// half of escalationStepsPerSurvivingDistinctMutant rather than either
	// being ignored (which would treat "never resolved" as "resolved
	// clean", the opposite of the ledger's own conservative default) or
	// counted equally to a confirmed distinct survivor (which would let an
	// unresolved classification carry as much weight as a resolved one,
	// rewarding under-classification).
	escalationStepsPerSurvivingUnknownMutant = 2
	// escalationStepsPerSurvivingDistinctMutant is the per-mutant weight
	// for a surviving mutant confirmed to be a genuine behavioral
	// obligation. Deliberately large enough on its own -- with the default
	// four-rung ladder -- to push a single occurrence to the top rung
	// without any other signal firing at all: one confirmed, unseen defect
	// is reason enough by itself to spend the most on review, regardless of
	// how simple the surrounding structure otherwise measures.
	escalationStepsPerSurvivingDistinctMutant = 4
)

// reviewEscalationSteps totals how many rungs of escalation measurements
// justify, before clamping to a specific ladder's length.
//
// SurvivingEquivalentMutants is read nowhere in this function. That
// omission is the ticket's central claim made structural rather than
// merely documented: an equivalent mutant cannot raise the reviewing rung,
// however many of them survive.
func reviewEscalationSteps(measurements ReviewMeasurements) int {
	steps := measurements.Branches / branchesPerEscalationStep
	steps += measurements.LoopDepth / loopDepthPerEscalationStep

	missingCoverage := 100 - measurements.PathCoveragePercent
	if missingCoverage > 0 {
		steps += int(missingCoverage / uncoveredPercentPerEscalationStep)
	}

	steps += measurements.SurvivingUnknownMutants * escalationStepsPerSurvivingUnknownMutant
	steps += measurements.SurvivingDistinctMutants * escalationStepsPerSurvivingDistinctMutant
	return steps
}

// ReviewingRungFromMeasurement chooses the rung a review should run at from
// measured evidence about the produced code -- never from the difficulty
// rating (SeedRungForTier reads the rating; this reads what actually got
// built and tested, and the two can disagree, per §33 "The Reviewer").
//
// ladder is ordered cheapest first, exactly as DefaultLadder and
// Settings.ModelLadder are (the same convention SeedRungForTier uses): the
// escalation total from reviewEscalationSteps is an ordinal index into it,
// clamped to the ladder's own top rung rather than indexing past it, so a
// short or long ladder still resolves every measurement to some rung.
//
// Refuses with EmptyReviewMeasurementsError when measurements.Measured is
// false, and with a plain error when ladder is empty -- neither refusal
// defaults to the cheapest rung, because both are "there is no basis for a
// decision" rather than "the basis says spend the least."
func ReviewingRungFromMeasurement(measurements ReviewMeasurements, ladder []string) (Rung, error) {
	if !measurements.Measured {
		return Rung{}, EmptyReviewMeasurementsError{}
	}
	if len(ladder) == 0 {
		return Rung{}, fmt.Errorf("cannot choose a reviewing rung from an empty ladder")
	}
	index := reviewEscalationSteps(measurements)
	if index >= len(ladder) {
		index = len(ladder) - 1
	}
	if index < 0 {
		index = 0
	}
	return ParseRung(ladder[index])
}
