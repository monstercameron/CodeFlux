package pipeline

import (
	"errors"
	"fmt"
)

// MEM-028a (docs/plan.md §31, docs/memory-subsystem.md §4.18). A prior that
// keeps being right should cost steadily less to keep falsifiable, so the
// exploration fraction MEM-028 draws against decays toward a declared
// minimum as a routing key's own interval tightens -- and NEVER to zero,
// because a prior nothing contradicts is a prior nothing tests, and an
// unfalsifiable prior is exactly what MEM-028 exists to prevent.
//
// DecayExplorationFraction does not compute the interval itself -- that is
// the routing evidence's own statistics, keyed by MEM-022's projection,
// built elsewhere. It only decides what a given interval width COSTS.

// ErrExplorationMinimumNotPositive is refused when the declared minimum is
// zero or negative: MEM-028a's own wording is "never to zero", and a
// declared minimum that is itself zero would let the floor become an
// unfalsifiable prior the moment the interval fully tightens -- precisely
// what this ticket forbids.
var ErrExplorationMinimumNotPositive = errors.New(
	"declared minimum exploration fraction must be greater than zero")

// ErrExplorationMinimumExceedsBase is refused when the declared minimum
// would decay a key's fraction ABOVE its own declared base -- a floor above
// the ceiling is not a declared policy, it is a contradiction.
var ErrExplorationMinimumExceedsBase = errors.New(
	"declared minimum exploration fraction must not exceed the base fraction")

// ErrIntervalWidthOutOfRange is refused when intervalWidth falls outside its
// declared [0, 1] domain.
var ErrIntervalWidthOutOfRange = errors.New(
	"interval width must be between 0 and 1 inclusive")

// DecayExplorationFraction implements MEM-028a: as a routing key's prior
// interval tightens, the exploration fraction MEM-028 draws against for that
// key decays toward the declared minimum, and a widening interval walks it
// back up toward base.
//
// intervalWidth is the prior's own interval width for this key, normalised
// to [0, 1]: 1 means "as wide as the interval can be" (no evidence yet, or
// evidence that disagrees with itself) and 0 means "maximally tight"
// (nothing has ever been observed to contradict the prior). The mapping
// between the two declared endpoints is linear -- base at intervalWidth ==
// 1, minimum at intervalWidth == 0 -- deliberately: the routing evidence's
// own statistics decide what "tight" means, and this function only decides
// what tight costs, so it stays auditable without asserting any particular
// statistical shape is correct.
//
// The result never falls below minimum (minimum > 0 is enforced, so the
// result never reaches zero either) and never exceeds base. Decay runs in
// both directions along the same line: a widening interval increases the
// fraction back toward base, which is what "the floor is a review point,
// not a one-way ratchet" requires.
func DecayExplorationFraction(
	base ExplorationFraction,
	minimum ExplorationFraction,
	intervalWidth float64,
) (ExplorationFraction, error) {
	if !base.Valid() {
		return 0, fmt.Errorf("%w: base %v", ErrExplorationFractionInvalid, float64(base))
	}
	if !minimum.Valid() {
		return 0, fmt.Errorf("%w: minimum %v", ErrExplorationFractionInvalid, float64(minimum))
	}
	if minimum <= 0 {
		return 0, ErrExplorationMinimumNotPositive
	}
	if minimum > base {
		return 0, fmt.Errorf("%w: minimum %v, base %v",
			ErrExplorationMinimumExceedsBase, float64(minimum), float64(base))
	}
	if intervalWidth < 0 || intervalWidth > 1 {
		return 0, fmt.Errorf("%w: got %v", ErrIntervalWidthOutOfRange, intervalWidth)
	}

	decayed := minimum + (base-minimum)*ExplorationFraction(intervalWidth)
	return decayed, nil
}
