package domain

// PIPE-090. A unit difficulty tier outcome records one decomposition unit's
// PIPE-086 difficulty tier beside what actually happened building it, so the
// calibration question can be answered directly: of the units rated
// structural, how many did the cheapest rung handle unaided?

// TierOutcomeID identifies one recorded unit's PIPE-090 tier-outcome row.
type TierOutcomeID struct{ typedID[tierOutcomeIDKind] }

type tierOutcomeIDKind struct{}

func (tierOutcomeIDKind) prefix() string { return "dto" }
func (tierOutcomeIDKind) label() string  { return "unit difficulty tier outcome" }

// ParseTierOutcomeID parses a canonical tier-outcome identity.
func ParseTierOutcomeID(raw string) (TierOutcomeID, error) {
	value, err := parseTypedID[tierOutcomeIDKind](raw)
	return TierOutcomeID{value}, err
}

// NewTierOutcomeID generates a locally unique, time-sortable identity.
func NewTierOutcomeID() (TierOutcomeID, error) {
	value, err := newTypedID[tierOutcomeIDKind]()
	return TierOutcomeID{value}, err
}
