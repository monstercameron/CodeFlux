package pipeline

import (
	"fmt"
	"sort"
)

// PIPE-089. Until PIPE-018a lets a run build each unit independently and
// therefore seed a rung per unit, a run has exactly one starting rung, and
// the only defensible choice — per docs/plan.md §33 "The Rating" — is the
// hardest rated unit's: seeding from anything softer would start the run
// under-provisioned for the one unit that actually needs the rung.
// PIPE-087's own low bias governs a single unit's own AMBIGUOUS rating; it
// does not apply here, because choosing the maximum over several already-
// decided ratings is not itself an ambiguous rating.
//
// internal/coordinator/pipe018a_unit_rung.go already names this file's
// output as the seam it is waiting on: "PIPE-089's own scope is naming
// which units are hard once the rating stage exists ... When the rating
// stage lands, its verdict is the natural per-unit input to fold in here."

// UnitDifficulty names one decomposition unit and the tier
// RateDifficultyFromContract gave its contract.
type UnitDifficulty struct {
	// Name identifies the unit the way the decomposition itself does — the
	// same name a later stage cites against StageAtomicInstructions'
	// output — so a reader of the run's decomposition can find the hard
	// units by name, not merely by count.
	Name string
	// Tier is the rating RateDifficultyFromContract gave this unit's
	// contract: one of TierDirect, TierConditional, TierStructural, or
	// TierAlgorithmic.
	Tier string
}

// tierRank orders §33's four tiers cheapest first, matching
// TierSeedRungIndex exactly — it is computed from KnownTiers() rather than a
// second literal ordering, so the two tables cannot drift apart.
func tierRank(tier string) (int, bool) {
	for index, known := range KnownTiers() {
		if tier == known {
			return index, true
		}
	}
	return -1, false
}

// RunStartingRungFromUnits picks a run's single starting rung from the
// hardest unit in its decomposition, and names every unit that earned that
// hardest tier (PIPE-089).
//
// The starting rung is resolved through pipe092's own SeedRungForTier
// against the hardest tier found, so a run seeded this way is seeded
// exactly the way any single unit's rating would seed it (PIPE-088):
// the ladder itself is untouched, and only the index a run starts climbing
// from changes.
//
// hardUnitNames is every unit whose tier equals the hardest one found, not
// only the first — a decomposition naming three algorithmic units should
// show all three, since a rung chosen for "the hardest unit" is really
// chosen for whichever of them turn out to matter, and a reader deciding
// where to look first needs the whole set. The names are sorted so the
// result does not depend on decomposition order.
func RunStartingRungFromUnits(units []UnitDifficulty, ladder []string) (
	rung string, hardestTier string, hardUnitNames []string, err error,
) {
	if len(units) == 0 {
		return "", "", nil, fmt.Errorf(
			"the decomposition names no units, so there is no rating to " +
				"start the run's rung from")
	}

	hardestRank := -1
	for _, unit := range units {
		rank, known := tierRank(unit.Tier)
		if !known {
			return "", "", nil, &UnknownDifficultyTierError{Value: unit.Tier}
		}
		if rank > hardestRank {
			hardestRank = rank
			hardestTier = unit.Tier
		}
	}

	for _, unit := range units {
		if unit.Tier == hardestTier {
			hardUnitNames = append(hardUnitNames, unit.Name)
		}
	}
	sort.Strings(hardUnitNames)

	rung, err = SeedRungForTier(hardestTier, ladder)
	if err != nil {
		return "", "", nil, err
	}
	return rung, hardestTier, hardUnitNames, nil
}
