package pipeline

import "fmt"

// PIPE-092. This file declares the difficulty-tier vocabulary and the
// tier-to-rung mapping documented in docs/plan.md §33 "The Rating", and
// nothing else. It does not implement the rating stage that assigns a tier
// to a unit (PIPE-085/086/087, a closed-set rubric biased low, owned
// elsewhere) or the call path that seeds a run's ladder from a rating
// (PIPE-088, also owned elsewhere). What it fixes in one place is the data a
// rubric change and a cost change must share: which tier seeds which rung.
// TestPIPE092_CodeMappingMatchesTheDocumentedTable reads §33's own table out
// of docs/plan.md and fails if this map diverges from it, which is the
// property PIPE-092 exists to guarantee -- a rubric change and a cost change
// are the same edit and cannot drift apart because nothing else defines this
// mapping a second time.

// Tier names PIPE-086's closed difficulty-rating set, cheapest work first,
// exactly as docs/plan.md §33 "The Rating" defines it.
const (
	TierDirect      = "direct"
	TierConditional = "conditional"
	TierStructural  = "structural"
	TierAlgorithmic = "algorithmic"
)

// KnownTiers is every difficulty tier PIPE-086 may name, cheapest first.
func KnownTiers() []string {
	return []string{TierDirect, TierConditional, TierStructural, TierAlgorithmic}
}

// ValidateTier reports whether a tier is one of KnownTiers.
func ValidateTier(tier string) error {
	for _, known := range KnownTiers() {
		if tier == known {
			return nil
		}
	}
	return fmt.Errorf("%q is not a known difficulty tier; known tiers are %v", tier, KnownTiers())
}

// TierSeedRungIndex is docs/plan.md §33 "The Rating"'s tier-to-rung mapping:
// the ordinal position, cheapest first, in a configured ladder that each
// tier seeds. It is an index rather than a named rung because seeding must
// survive a ladder whose models or efforts changed shape -- the same reason
// MEM-024 seeds "leaving every rung above the seed intact" rather than
// naming an absolute model.
//
// This is the single declaration the doc test binds against. Changing a
// tier's seed rung means editing this map and docs/plan.md §33 together;
// TestPIPE092_CodeMappingMatchesTheDocumentedTable fails otherwise.
var TierSeedRungIndex = map[string]int{
	TierDirect:      0,
	TierConditional: 1,
	TierStructural:  2,
	TierAlgorithmic: 3,
}

// SeedRungForTier resolves a tier to the rung it seeds within a given ladder
// (cheapest first, as DefaultLadder and Settings.ModelLadder are both
// ordered), clamping to the ladder's own top rung when the ladder is shorter
// than the index the tier names rather than indexing past it.
func SeedRungForTier(tier string, ladder []string) (string, error) {
	if len(ladder) == 0 {
		return "", fmt.Errorf("cannot seed a rung from an empty ladder")
	}
	index, known := TierSeedRungIndex[tier]
	if !known {
		return "", fmt.Errorf("%q is not a known difficulty tier; known tiers are %v", tier, KnownTiers())
	}
	if index >= len(ladder) {
		index = len(ladder) - 1
	}
	return ladder[index], nil
}
