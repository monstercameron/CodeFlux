package pipeline

import (
	"errors"
	"testing"
)

// TestPIPE091_DeterministicForIdenticalMeasurements proves
// ReviewingRungFromMeasurement is a pure function: the same measurements
// against the same ladder always produce the same rung, called repeatedly
// rather than merely by construction.
func TestPIPE091_DeterministicForIdenticalMeasurements(t *testing.T) {
	ladder := DefaultLadder()
	measurements := ReviewMeasurements{
		Measured:                   true,
		Branches:                   5,
		LoopDepth:                  1,
		PathCoveragePercent:        70,
		SurvivingDistinctMutants:   1,
		SurvivingUnknownMutants:    1,
		SurvivingEquivalentMutants: 9,
	}
	first, err := ReviewingRungFromMeasurement(measurements, ladder)
	if err != nil {
		t.Fatalf("first call: %v", err)
	}
	for attempt := 0; attempt < 5; attempt++ {
		again, err := ReviewingRungFromMeasurement(measurements, ladder)
		if err != nil {
			t.Fatalf("attempt %d: %v", attempt, err)
		}
		if again != first {
			t.Fatalf("attempt %d = %v, want %v (identical measurements must "+
				"always produce the same rung)", attempt, again, first)
		}
	}
}

// TestPIPE091_SurvivingDistinctMutantRaisesTheRung and
// TestPIPE091_SurvivingEquivalentMutantDoesNotRaiseTheRung are the pair the
// ticket asks for directly: two fixtures identical in every measured way
// except which classification the one surviving mutant carries. Only the
// distinct one may move the rung.
func TestPIPE091_SurvivingDistinctMutantRaisesTheRung(t *testing.T) {
	ladder := DefaultLadder()
	baseline := ReviewMeasurements{Measured: true, Branches: 1, LoopDepth: 0, PathCoveragePercent: 100}
	withDistinctSurvivor := baseline
	withDistinctSurvivor.SurvivingDistinctMutants = 1

	baselineRung, err := ReviewingRungFromMeasurement(baseline, ladder)
	if err != nil {
		t.Fatalf("baseline: %v", err)
	}
	raisedRung, err := ReviewingRungFromMeasurement(withDistinctSurvivor, ladder)
	if err != nil {
		t.Fatalf("with distinct survivor: %v", err)
	}
	baselineCost, err := rungIndex(ladder, baselineRung)
	if err != nil {
		t.Fatal(err)
	}
	raisedCost, err := rungIndex(ladder, raisedRung)
	if err != nil {
		t.Fatal(err)
	}
	if raisedCost <= baselineCost {
		t.Fatalf("a surviving DISTINCT mutant did not raise the rung: "+
			"baseline %v (index %d), with survivor %v (index %d)",
			baselineRung, baselineCost, raisedRung, raisedCost)
	}
}

func TestPIPE091_SurvivingEquivalentMutantDoesNotRaiseTheRung(t *testing.T) {
	ladder := DefaultLadder()
	baseline := ReviewMeasurements{Measured: true, Branches: 1, LoopDepth: 0, PathCoveragePercent: 100}
	withEquivalentSurvivors := baseline
	// A large count on purpose: even many equivalent survivors must not
	// move the rung, not merely one.
	withEquivalentSurvivors.SurvivingEquivalentMutants = 50

	baselineRung, err := ReviewingRungFromMeasurement(baseline, ladder)
	if err != nil {
		t.Fatalf("baseline: %v", err)
	}
	withEquivalentRung, err := ReviewingRungFromMeasurement(withEquivalentSurvivors, ladder)
	if err != nil {
		t.Fatalf("with equivalent survivors: %v", err)
	}
	if withEquivalentRung != baselineRung {
		t.Fatalf("surviving EQUIVALENT mutants raised the rung: baseline %v, "+
			"with 50 equivalent survivors %v -- an equivalent mutant changed "+
			"nothing observable and must never be treated as evidence of a "+
			"blind spot", baselineRung, withEquivalentRung)
	}
}

// TestPIPE091_HigherBranchCountRaisesTheRung and
// TestPIPE091_DeeperLoopNestingRaisesTheRung cover the two structural
// proxies by name.
func TestPIPE091_HigherBranchCountRaisesTheRung(t *testing.T) {
	ladder := DefaultLadder()
	low := ReviewMeasurements{Measured: true, Branches: 1, PathCoveragePercent: 100}
	high := ReviewMeasurements{Measured: true, Branches: 12, PathCoveragePercent: 100}

	lowRung, err := ReviewingRungFromMeasurement(low, ladder)
	if err != nil {
		t.Fatal(err)
	}
	highRung, err := ReviewingRungFromMeasurement(high, ladder)
	if err != nil {
		t.Fatal(err)
	}
	lowIndex, err := rungIndex(ladder, lowRung)
	if err != nil {
		t.Fatal(err)
	}
	highIndex, err := rungIndex(ladder, highRung)
	if err != nil {
		t.Fatal(err)
	}
	if highIndex <= lowIndex {
		t.Fatalf("branch count 12 did not raise the rung over branch count 1: "+
			"low %v (index %d), high %v (index %d)", lowRung, lowIndex, highRung, highIndex)
	}
}

func TestPIPE091_DeeperLoopNestingRaisesTheRung(t *testing.T) {
	ladder := DefaultLadder()
	shallow := ReviewMeasurements{Measured: true, LoopDepth: 0, PathCoveragePercent: 100}
	deep := ReviewMeasurements{Measured: true, LoopDepth: 3, PathCoveragePercent: 100}

	shallowRung, err := ReviewingRungFromMeasurement(shallow, ladder)
	if err != nil {
		t.Fatal(err)
	}
	deepRung, err := ReviewingRungFromMeasurement(deep, ladder)
	if err != nil {
		t.Fatal(err)
	}
	shallowIndex, err := rungIndex(ladder, shallowRung)
	if err != nil {
		t.Fatal(err)
	}
	deepIndex, err := rungIndex(ladder, deepRung)
	if err != nil {
		t.Fatal(err)
	}
	if deepIndex <= shallowIndex {
		t.Fatalf("loop nesting depth 3 did not raise the rung over depth 0: "+
			"shallow %v (index %d), deep %v (index %d)",
			shallowRung, shallowIndex, deepRung, deepIndex)
	}
}

// TestPIPE091_LowPathCoverageRaisesTheRung covers the path-coverage proxy.
func TestPIPE091_LowPathCoverageRaisesTheRung(t *testing.T) {
	ladder := DefaultLadder()
	fullyCovered := ReviewMeasurements{Measured: true, PathCoveragePercent: 100}
	poorlyCovered := ReviewMeasurements{Measured: true, PathCoveragePercent: 20}

	fullRung, err := ReviewingRungFromMeasurement(fullyCovered, ladder)
	if err != nil {
		t.Fatal(err)
	}
	poorRung, err := ReviewingRungFromMeasurement(poorlyCovered, ladder)
	if err != nil {
		t.Fatal(err)
	}
	fullIndex, err := rungIndex(ladder, fullRung)
	if err != nil {
		t.Fatal(err)
	}
	poorIndex, err := rungIndex(ladder, poorRung)
	if err != nil {
		t.Fatal(err)
	}
	if poorIndex <= fullIndex {
		t.Fatalf("20%% path coverage did not raise the rung over 100%%: "+
			"full %v (index %d), poor %v (index %d)", fullRung, fullIndex, poorRung, poorIndex)
	}
}

// TestPIPE091_MeasuredRungCanDisagreeWithAndOverridesTheRatedRung is the
// ticket's central claim asserted directly: the reviewing rung comes from
// measurement, and it can name a different rung than the rating would have
// seeded, because the two read different evidence (§33 "The Reviewer" vs
// "The Rating"). ReviewingRungFromMeasurement never reads a tier at all, so
// there is nothing for the rating to override -- the measured rung is
// simply the only answer this function ever gives.
func TestPIPE091_MeasuredRungCanDisagreeWithAndOverridesTheRatedRung(t *testing.T) {
	ladder := DefaultLadder()

	// A contract rated Direct -- the cheapest tier -- seeds the cheapest
	// rung under the RATING path.
	ratedRung, err := SeedRungForTier(TierDirect, ladder)
	if err != nil {
		t.Fatalf("SeedRungForTier: %v", err)
	}
	if ratedRung != ladder[0] {
		t.Fatalf("TierDirect seeded %q, want the ladder's cheapest rung %q", ratedRung, ladder[0])
	}

	// The SAME unit, once built and tested, measures as anything but
	// simple: a surviving distinct mutant, on top of real structural
	// weight. The rating had no way to know this in advance -- that is
	// exactly why §33 keeps the two paths separate.
	measured := ReviewMeasurements{
		Measured:                 true,
		Branches:                 9,
		LoopDepth:                2,
		PathCoveragePercent:      55,
		SurvivingDistinctMutants: 1,
	}
	measuredRung, err := ReviewingRungFromMeasurement(measured, ladder)
	if err != nil {
		t.Fatalf("ReviewingRungFromMeasurement: %v", err)
	}

	if measuredRung.String() == ratedRung {
		t.Fatalf("measured rung %q did not disagree with the rated rung %q; "+
			"this fixture is supposed to demonstrate divergence", measuredRung, ratedRung)
	}
	measuredIndex, err := rungIndex(ladder, measuredRung)
	if err != nil {
		t.Fatal(err)
	}
	ratedRungValue, err := ParseRung(ratedRung)
	if err != nil {
		t.Fatal(err)
	}
	ratedIndex, err := rungIndex(ladder, ratedRungValue)
	if err != nil {
		t.Fatal(err)
	}
	if measuredIndex <= ratedIndex {
		t.Fatalf("measured rung (index %d) did not exceed the rated rung "+
			"(index %d); the measured rung is supposed to win when the two "+
			"disagree", measuredIndex, ratedIndex)
	}
	// The win is structural, not a tiebreak this test computed: this
	// function's signature never accepts a tier or a rated rung as input at
	// all, so nothing here could have deferred to SeedRungForTier's answer
	// even if the two happened to match.
}

// TestPIPE091_EmptyMeasurementsAreRefused proves an absent measurement set
// is refused with a typed error rather than silently resolving to the
// cheapest rung.
func TestPIPE091_EmptyMeasurementsAreRefused(t *testing.T) {
	_, err := ReviewingRungFromMeasurement(ReviewMeasurements{}, DefaultLadder())
	if err == nil {
		t.Fatal("empty measurements were accepted; want a refusal")
	}
	var emptyErr EmptyReviewMeasurementsError
	if !errors.As(err, &emptyErr) {
		t.Fatalf("refused with %T, want EmptyReviewMeasurementsError", err)
	}
}

// TestPIPE091_EmptyLadderIsRefused covers the other refusal path: even a
// populated measurement set cannot choose a rung from nothing to choose
// among.
func TestPIPE091_EmptyLadderIsRefused(t *testing.T) {
	measurements := ReviewMeasurements{Measured: true, Branches: 1}
	if _, err := ReviewingRungFromMeasurement(measurements, nil); err == nil {
		t.Fatal("empty ladder was accepted; want a refusal")
	}
}

// TestPIPE091_DistinctMutantWeighsMoreThanAnyStructuralProxyAlone locks in
// the ticket's ordering claim ("and above all which deliberate defects
// survived") as a property of the weights themselves, not merely their
// doc comments: a single surviving distinct mutant, with otherwise
// trivial structural measurements, must outrank every structural proxy
// firing at once without one.
func TestPIPE091_DistinctMutantWeighsMoreThanAnyStructuralProxyAlone(t *testing.T) {
	if escalationStepsPerSurvivingDistinctMutant <= escalationStepsPerSurvivingUnknownMutant {
		t.Fatalf("a surviving DISTINCT mutant (weight %d) must outweigh a "+
			"surviving UNKNOWN mutant (weight %d)",
			escalationStepsPerSurvivingDistinctMutant, escalationStepsPerSurvivingUnknownMutant)
	}

	ladder := DefaultLadder()
	structuralOnly := ReviewMeasurements{
		Measured:            true,
		Branches:            branchesPerEscalationStep*3 - 1, // just under 3 structural steps
		LoopDepth:           loopDepthPerEscalationStep*2 - 1,
		PathCoveragePercent: 100 - (uncoveredPercentPerEscalationStep*2 - 1),
	}
	distinctOnly := ReviewMeasurements{
		Measured:                 true,
		PathCoveragePercent:      100,
		SurvivingDistinctMutants: 1,
	}
	structuralRung, err := ReviewingRungFromMeasurement(structuralOnly, ladder)
	if err != nil {
		t.Fatal(err)
	}
	distinctRung, err := ReviewingRungFromMeasurement(distinctOnly, ladder)
	if err != nil {
		t.Fatal(err)
	}
	structuralIndex, err := rungIndex(ladder, structuralRung)
	if err != nil {
		t.Fatal(err)
	}
	distinctIndex, err := rungIndex(ladder, distinctRung)
	if err != nil {
		t.Fatal(err)
	}
	if distinctIndex < structuralIndex {
		t.Fatalf("one surviving distinct mutant (index %d) ranked below "+
			"structural proxies alone (index %d)", distinctIndex, structuralIndex)
	}
}

// rungIndex resolves rung's ordinal position within ladder, for tests that
// need to compare two chosen rungs by cost rather than by identity (a
// ladder can, in general, name the same rung at more than one position,
// though DefaultLadder does not).
func rungIndex(ladder []string, rung Rung) (int, error) {
	rendered := rung.String()
	for index, candidate := range ladder {
		if candidate == rendered {
			return index, nil
		}
	}
	return 0, errors.New("rung " + rendered + " is not on the ladder")
}
