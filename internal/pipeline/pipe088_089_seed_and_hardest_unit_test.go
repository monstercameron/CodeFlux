package pipeline

import (
	"errors"
	"slices"
	"testing"
)

// PIPE-088's mechanism — SeedRungForTier and TierSeedRungIndex — already
// exists in pipe092_tier_seed_rung.go, built by the lane that also wrote
// docs/plan.md §33: an index-based seed into the ladder AS GIVEN, clamped to
// the top rung rather than indexed past it, which is exactly "seed rather
// than replace". What that file's own header explicitly disclaims owning is
// PIPE-088's actual claim — that seeding this way keeps the correction path
// intact in both directions — and nothing tested that claim directly before
// this file. These tests close that gap against the real function, not a
// reimplementation of it.

// TestPIPE088_SeedingLeavesEveryRungAboveTheSeedIntact is PIPE-088's literal
// wording: the ladder itself is untouched by seeding, so a rung above the
// seed is still there, in the same order, reachable by the same
// Settings.NextRung a run uses whether or not it was seeded.
func TestPIPE088_SeedingLeavesEveryRungAboveTheSeedIntact(t *testing.T) {
	settings := DefaultSettings()
	original := slices.Clone(settings.ModelLadder)

	seeded, err := SeedRungForTier(TierConditional, settings.ModelLadder)
	if err != nil {
		t.Fatalf("SeedRungForTier: %v", err)
	}

	if !slices.Equal(settings.ModelLadder, original) {
		t.Fatalf("the ladder changed after seeding: got %v, want %v",
			settings.ModelLadder, original)
	}
	if seeded != original[TierSeedRungIndex[TierConditional]] {
		t.Fatalf("seeded rung = %q, want ladder[%d] = %q",
			seeded, TierSeedRungIndex[TierConditional], original[TierSeedRungIndex[TierConditional]])
	}

	// Every rung above the seed is still exactly where it was, reachable
	// through the ordinary climbing function, not a seed-aware substitute.
	current := seeded
	var climbed []string
	for {
		next, ok := settings.NextRung(current)
		if !ok {
			break
		}
		climbed = append(climbed, next)
		current = next
	}
	wantAbove := original[TierSeedRungIndex[TierConditional]+1:]
	if !slices.Equal(climbed, wantAbove) {
		t.Fatalf("climbed %v above the seed, want %v", climbed, wantAbove)
	}
}

// TestPIPE088_TopRungRatingShortCircuits proves the other half of the same
// sentence: a rating at the top rung has nowhere left to climb, and that is
// a short circuit, not an error.
func TestPIPE088_TopRungRatingShortCircuits(t *testing.T) {
	settings := DefaultSettings()
	seeded, err := SeedRungForTier(TierAlgorithmic, settings.ModelLadder)
	if err != nil {
		t.Fatalf("SeedRungForTier: %v", err)
	}
	top := settings.ModelLadder[len(settings.ModelLadder)-1]
	if seeded != top {
		t.Fatalf("algorithmic seeded %q, want the ladder's own top rung %q", seeded, top)
	}
	if _, ok := settings.NextRung(seeded); ok {
		t.Fatal("a rung above the seeded top rung was reported, so it did not short-circuit")
	}
}

// TestPIPE088_AnUnderRatedUnitStillCorrectsByTheNormalPath is PIPE-088's
// "a wrong rating still corrects": a unit rated Direct that turns out to
// need every rung climbs the identical sequence, through the identical
// Settings.NextRung, that an entirely unseeded run climbing from the bottom
// would have used.
func TestPIPE088_AnUnderRatedUnitStillCorrectsByTheNormalPath(t *testing.T) {
	settings := DefaultSettings()

	seeded, err := SeedRungForTier(TierDirect, settings.ModelLadder)
	if err != nil {
		t.Fatalf("SeedRungForTier: %v", err)
	}
	if seeded != settings.FirstRung() {
		t.Fatalf("direct seeded %q, want the unseeded first rung %q", seeded, settings.FirstRung())
	}

	seededClimb := []string{seeded}
	current := seeded
	for {
		next, ok := settings.NextRung(current)
		if !ok {
			break
		}
		seededClimb = append(seededClimb, next)
		current = next
	}

	unseededClimb := []string{settings.FirstRung()}
	current = settings.FirstRung()
	for {
		next, ok := settings.NextRung(current)
		if !ok {
			break
		}
		unseededClimb = append(unseededClimb, next)
		current = next
	}

	if !slices.Equal(seededClimb, unseededClimb) {
		t.Fatalf("an under-rated seed climbed %v, an unseeded run climbed %v; "+
			"a wrong rating did not correct by the same path", seededClimb, unseededClimb)
	}
	if !slices.Equal(seededClimb, settings.ModelLadder) {
		t.Fatalf("the climb %v did not reach every rung of the ladder %v",
			seededClimb, settings.ModelLadder)
	}
}

// TestPIPE088_AnOverRatedUnitStillCorrectsByTheNormalPath is PIPE-088's
// whole claim, tested directly, the other direction: a unit deliberately
// rated Algorithmic (the top rung) when the true rating should have been
// Direct is not stuck in some seed-only state with no recourse. If that top
// rung ALSO fails — for a reason that has nothing to do with the rating
// being wrong — the run reaches the exact same "nothing left to climb"
// signal (NextRung's ok=false) that an unseeded run legitimately arriving at
// the top after three escalations would reach, which is what
// DecomposeWhenExhausted (settings.go) and the decomposition path (PIPE-076)
// are already built to key off. Seeding never bypasses that path or invents
// a different one for a rung it happened to start on rather than climb to.
func TestPIPE088_AnOverRatedUnitStillCorrectsByTheNormalPath(t *testing.T) {
	settings := DefaultSettings()

	overRated, err := SeedRungForTier(TierAlgorithmic, settings.ModelLadder)
	if err != nil {
		t.Fatalf("SeedRungForTier: %v", err)
	}

	// Climb to the top the ordinary, unseeded way, so this test does not
	// merely restate what SeedRungForTier returned.
	current := settings.FirstRung()
	for {
		next, ok := settings.NextRung(current)
		if !ok {
			break
		}
		current = next
	}
	climbedTop := current

	if overRated != climbedTop {
		t.Fatalf("the over-rated seed %q is not the same rung an ordinary "+
			"climb reaches (%q); seeding must land on a real rung of the "+
			"unmodified ladder, not a separate state", overRated, climbedTop)
	}

	// Whatever the run does next when this rung ALSO fails is identical
	// whether the run arrived here by seeding or by climbing: NextRung
	// reports exhausted either way, because it is a pure function of the
	// rung's position in the one, unmodified ladder — never told whether it
	// was reached by seeding.
	_, seededOK := settings.NextRung(overRated)
	_, climbedOK := settings.NextRung(climbedTop)
	if seededOK || climbedOK {
		t.Fatalf("the top rung reported a next rung (seeded=%t climbed=%t); "+
			"the normal exhaustion path this over-rating relies on did not fire",
			seededOK, climbedOK)
	}
}

// TestPIPE088_UnknownTierIsRefused keeps seeding from silently defaulting to
// the bottom rung when it is handed something outside the closed set.
func TestPIPE088_UnknownTierIsRefused(t *testing.T) {
	if _, err := SeedRungForTier("moderate", DefaultLadder()); err == nil {
		t.Fatal("an unknown tier was accepted for seeding")
	}
}

// TestPIPE089_RunStartingRungEqualsHardestUnitsAndNamesThem is PIPE-089's
// own gate: the run's single starting rung is the hardest rated unit's, and
// every unit sharing that hardest tier is named, not merely counted.
func TestPIPE089_RunStartingRungEqualsHardestUnitsAndNamesThem(t *testing.T) {
	ladder := DefaultLadder()
	units := []UnitDifficulty{
		{Name: "ParseHeader", Tier: TierDirect},
		{Name: "ValidateRequest", Tier: TierConditional},
		{Name: "MergeTrees", Tier: TierStructural},
		{Name: "RankCandidates", Tier: TierAlgorithmic},
		{Name: "StableSort", Tier: TierAlgorithmic},
	}

	rung, hardestTier, hardUnits, err := RunStartingRungFromUnits(units, ladder)
	if err != nil {
		t.Fatalf("RunStartingRungFromUnits: %v", err)
	}
	if hardestTier != TierAlgorithmic {
		t.Fatalf("hardest tier = %q, want %q", hardestTier, TierAlgorithmic)
	}
	wantRung, err := SeedRungForTier(TierAlgorithmic, ladder)
	if err != nil {
		t.Fatalf("SeedRungForTier: %v", err)
	}
	if rung != wantRung {
		t.Fatalf("starting rung = %q, want the hardest unit's seeded rung %q", rung, wantRung)
	}
	wantNames := []string{"RankCandidates", "StableSort"}
	if !slices.Equal(hardUnits, wantNames) {
		t.Fatalf("hard units = %v, want %v (both algorithmic units, sorted)", hardUnits, wantNames)
	}
}

// TestPIPE089_ASingleUnitStillNamesItselfAsTheHardOne is the boundary case:
// one unit, whatever its tier, is still named as the (only) hard one, and
// the starting rung is exactly what a lone unit's own rating would seed.
func TestPIPE089_ASingleUnitStillNamesItselfAsTheHardOne(t *testing.T) {
	ladder := DefaultLadder()
	units := []UnitDifficulty{{Name: "OnlyUnit", Tier: TierStructural}}

	rung, hardestTier, hardUnits, err := RunStartingRungFromUnits(units, ladder)
	if err != nil {
		t.Fatalf("RunStartingRungFromUnits: %v", err)
	}
	if hardestTier != TierStructural {
		t.Fatalf("hardest tier = %q, want %q", hardestTier, TierStructural)
	}
	if !slices.Equal(hardUnits, []string{"OnlyUnit"}) {
		t.Fatalf("hard units = %v, want [OnlyUnit]", hardUnits)
	}
	wantRung, _ := SeedRungForTier(TierStructural, ladder)
	if rung != wantRung {
		t.Fatalf("starting rung = %q, want %q", rung, wantRung)
	}
}

// TestPIPE089_UnknownTierInTheDecompositionIsRefused keeps a typo in one
// unit's tier from silently being ignored while the rest of the
// decomposition sets the run's starting rung anyway.
func TestPIPE089_UnknownTierInTheDecompositionIsRefused(t *testing.T) {
	units := []UnitDifficulty{
		{Name: "Fine", Tier: TierDirect},
		{Name: "Typo", Tier: "midling"},
	}
	_, _, _, err := RunStartingRungFromUnits(units, DefaultLadder())
	if err == nil {
		t.Fatal("a decomposition with an unknown tier was accepted")
	}
	var unknownErr *UnknownDifficultyTierError
	if !errors.As(err, &unknownErr) {
		t.Fatalf("refused with %T, want *UnknownDifficultyTierError", err)
	}
	if unknownErr.Value != "midling" {
		t.Fatalf("error names %q, want the offending tier %q", unknownErr.Value, "midling")
	}
}

// TestPIPE089_EmptyDecompositionIsRefused keeps a run from silently seeding
// off a decomposition that named no units at all.
func TestPIPE089_EmptyDecompositionIsRefused(t *testing.T) {
	if _, _, _, err := RunStartingRungFromUnits(nil, DefaultLadder()); err == nil {
		t.Fatal("an empty decomposition was accepted")
	}
}
