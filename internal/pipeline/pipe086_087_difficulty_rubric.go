package pipeline

import (
	"fmt"
	"strconv"
	"strings"
)

// PIPE-086/PIPE-087. The difficulty-rating rubric stage 8 (PIPE-085) applies
// to one unit's contract, and the low bias that governs it.
//
// docs/plan.md §33 "The Rating" names the closed set — direct, conditional,
// structural, algorithmic, already declared as TierDirect/TierConditional/
// TierStructural/TierAlgorithmic in pipe092_tier_seed_rung.go — and defines
// each tier by a property of the CONTRACT, not of the implementation that
// will eventually satisfy it:
//
//	Direct       one transformation, no branching on the shape of the data.
//	Conditional  branches or accumulation over input, each case independent.
//	Structural   parsing or building a shape not known until runtime.
//	Algorithmic  correctness rests on a non-local invariant: search,
//	             ordering with ties, concurrency, numeric stability.
//
// This file does not re-declare the tier vocabulary; it consumes it. What it
// adds is the rating itself (RateDifficultyFromContract) and the refusal a
// numeric score needs (ParseRatedTier), neither of which pipe092's mapping
// file provides — pipe092's own header says as much: it declares the
// tier-to-rung mapping and explicitly defers the rating stage "owned
// elsewhere".

// ContractProperties is the shape RateDifficultyFromContract reads: facts a
// contract states about itself (stage 5, StageContracts) rather than facts
// about a body that has not been written yet. A caller adapting
// describeContracts' own map[string]any evidence into this shape is the
// clean seam this ticket set is asked to expose rather than to wire.
type ContractProperties struct {
	// Branches is how many independent cases the contract's postcondition
	// declares over the shape of the input — each precondition or error
	// case that leads to a materially different postcondition counts once.
	// Zero or one means the contract states a single transformation with,
	// at most, one guard around it, which §33 still calls Direct: a single
	// case is not yet branching.
	Branches int
	// AccumulatesOverInput is set when the postcondition is stated as an
	// accumulation across a collection — a sum, a fold, a per-element
	// mapping into a same-shaped result — where each element's
	// contribution is independent of the others'. §33 names this
	// Conditional's second case, distinct from Branches but rated the
	// same tier.
	AccumulatesOverInput bool
	// ShapeKnownAtRuntimeOnly is set when the postcondition parses or
	// constructs a data shape whose TOPOLOGY — not merely its length — is
	// not fixed by the signature: a tree, a graph, a recursively nested
	// structure, or a shape read out of the input bytes themselves. A
	// flat, uniformly-typed collection whose length varies is
	// AccumulatesOverInput, not this: variable length is not the runtime
	// shape §33 means, and conflating the two is exactly the over-eager
	// reading PIPE-087 asks this rubric to refuse.
	ShapeKnownAtRuntimeOnly bool
	// NonLocalInvariant names the property class the contract states, when
	// the contract states one of the four §33 lists as Algorithmic:
	// "search", "ordering-with-ties", "concurrency", or
	// "numeric-stability". Empty when the contract states none of them —
	// including when the implementation will, in fact, turn out to need
	// one; PIPE-086 rates the contract, not a guess about the body.
	NonLocalInvariant string
}

// nonLocalInvariants is the closed set of property classes §33 accepts as
// Algorithmic evidence. Anything else recorded in NonLocalInvariant is not a
// non-local invariant by this rubric's own definition, however hard the
// underlying work sounds — the whole point of naming the set is to keep
// "sounds hard" out of a rating that spends money.
var nonLocalInvariants = map[string]bool{
	"search":             true,
	"ordering-with-ties": true,
	"concurrency":        true,
	"numeric-stability":  true,
}

// RateDifficultyFromContract rates one unit's contract against §33's closed
// set, citing the contract property that earns the tier (PIPE-086), and
// biased low at every boundary where a careless reading could justify the
// tier above it (PIPE-087): where two tiers both fit — a single declared
// case that could pass for branching, a variable-length result that could
// pass for a runtime shape, a deeply-nested parse that could pass for a
// non-local invariant merely because it looks hard — this always returns the
// lower one. Climbing from an under-rating is visible and cheap; correcting
// an over-rating is neither, so the rubric never spends the doubt upward.
//
// It returns a tier and, always, a justification naming the contract
// property that earned it — never a number: PIPE-086 refuses a numeric
// score outright, in ParseRatedTier, because a number here looks measured,
// is noise through the middle of the range, and would make a binding cost
// decision on that noise.
func RateDifficultyFromContract(props ContractProperties) (tier string, justification string) {
	switch {
	case nonLocalInvariants[props.NonLocalInvariant]:
		// Checked first, and only for the four named classes: a contract
		// that is merely structurally elaborate — deep parsing, wide
		// fan-out — does not qualify here unless it also states one of
		// these, which is exactly the Structural/Algorithmic boundary
		// PIPE-087 asks this rubric to hold the line on.
		return TierAlgorithmic, fmt.Sprintf(
			"the contract's correctness rests on %s, a non-local invariant "+
				"that cannot be checked case by case", props.NonLocalInvariant)

	case props.ShapeKnownAtRuntimeOnly:
		return TierStructural, "the contract parses or builds a data shape " +
			"whose topology is not known until runtime, rather than a shape " +
			"the signature already names in full"

	case props.Branches > 1:
		return TierConditional, fmt.Sprintf(
			"the contract declares %d independent branches over the shape "+
				"of the input, each case standing alone", props.Branches)

	case props.AccumulatesOverInput:
		return TierConditional, "the contract's postcondition accumulates " +
			"over the input, each element's contribution independent of " +
			"the others'"

	default:
		return TierDirect, "the contract states one transformation with no " +
			"branching on the shape of the data"
	}
}

// NumericDifficultyScoreError is returned when a candidate rating is a bare
// number rather than one of §33's named tiers (PIPE-086).
//
// It is its own type, distinguishable with errors.As from
// UnknownDifficultyTierError, because the two refusals say different
// things: a number was read and rejected on principle regardless of its
// value, where an unrecognised name might simply be a typo of a real tier.
type NumericDifficultyScoreError struct {
	// Value is exactly what was offered as a rating, unmodified, so the
	// message can show the caller what was refused.
	Value string
}

func (err *NumericDifficultyScoreError) Error() string {
	return fmt.Sprintf(
		"%q is a numeric difficulty score, which this rubric refuses: a "+
			"number looks measured, is noise through the middle of the "+
			"range, and would make a binding cost decision on that noise — "+
			"name one of the closed set instead: %s",
		err.Value, strings.Join(KnownTiers(), ", "))
}

// UnknownDifficultyTierError is returned when a candidate rating names
// something that is neither a number nor one of §33's four tiers.
type UnknownDifficultyTierError struct {
	Value string
}

func (err *UnknownDifficultyTierError) Error() string {
	return fmt.Sprintf("%q is not one of the closed set of difficulty tiers: %s",
		err.Value, strings.Join(KnownTiers(), ", "))
}

// ParseRatedTier reads a candidate rating exactly as PIPE-086 requires: a
// bare numeric string is refused with *NumericDifficultyScoreError before
// the closed set is even consulted, and anything else outside §33's four
// names is refused with *UnknownDifficultyTierError. pipe092's ValidateTier
// reports only the second of these — it exists to validate an already-typed
// tier constant, not to police what an untrusted caller (a model's answer, a
// stored setting) offered as one — so this is the entry point anything
// reading a rating from outside the binary's own source should call first.
func ParseRatedTier(value string) (string, error) {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return "", &UnknownDifficultyTierError{Value: value}
	}
	if _, err := strconv.ParseFloat(trimmed, 64); err == nil {
		return "", &NumericDifficultyScoreError{Value: value}
	}
	if err := ValidateTier(trimmed); err != nil {
		return "", &UnknownDifficultyTierError{Value: value}
	}
	return trimmed, nil
}
