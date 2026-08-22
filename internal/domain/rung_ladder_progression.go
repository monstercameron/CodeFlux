package domain

// PIPE-084. A run's ladder progression is recorded once, at the point its
// outcome is known, carrying the rung the difficulty rating predicted, the
// rung seeding actually started the run on, and the rung it finished on --
// so the ladder's own settings can be calibrated against what runs actually
// needed rather than against an argument in a document (docs/plan.md §33,
// "Every rating is recorded beside what actually happened").

// RungLadderProgressionID identifies one recorded run's PIPE-084 rung
// progression row. A run has at most one, which the schema's UNIQUE(run_id)
// enforces; the row still carries its own identity rather than reusing
// RunID, matching this schema's convention that every table's primary key is
// its own typed identity.
type RungLadderProgressionID struct {
	typedID[rungLadderProgressionIDKind]
}

type rungLadderProgressionIDKind struct{}

func (rungLadderProgressionIDKind) prefix() string { return "rlp" }
func (rungLadderProgressionIDKind) label() string  { return "run rung ladder progression" }

// ParseRungLadderProgressionID parses a canonical rung-ladder-progression identity.
func ParseRungLadderProgressionID(raw string) (RungLadderProgressionID, error) {
	value, err := parseTypedID[rungLadderProgressionIDKind](raw)
	return RungLadderProgressionID{value}, err
}

// NewRungLadderProgressionID generates a locally unique, time-sortable identity.
func NewRungLadderProgressionID() (RungLadderProgressionID, error) {
	value, err := newTypedID[rungLadderProgressionIDKind]()
	return RungLadderProgressionID{value}, err
}

// RungLadderOutcome says whether the run this progression describes
// succeeded or failed. It is distinct from RunState: this is the terminal
// fact recorded once, beside the three rungs, not the run's live lifecycle.
type RungLadderOutcome string

const (
	RungLadderOutcomeSucceeded RungLadderOutcome = "succeeded"
	RungLadderOutcomeFailed    RungLadderOutcome = "failed"
)

// Valid reports whether the outcome is one of the two the schema's CHECK
// constraint admits.
func (outcome RungLadderOutcome) Valid() bool {
	switch outcome {
	case RungLadderOutcomeSucceeded, RungLadderOutcomeFailed:
		return true
	}
	return false
}

// SeedingDisposition says whether a run's starting rung came from MEM-028's
// declared exploration fraction or from the prior it exists to keep
// falsifiable. "Unknown" is the honest default while MEM-028 does not exist:
// a caller that cannot say which arm a run was on must not guess, because
// guessing "seeded" would report the exploring population's cost as though
// it were the seeded population's, which is the exact confusion MEM-029
// exists to prevent.
type SeedingDisposition string

const (
	SeedingDispositionSeeded    SeedingDisposition = "seeded"
	SeedingDispositionExploring SeedingDisposition = "exploring"
	SeedingDispositionUnknown   SeedingDisposition = "unknown"
)

// Valid reports whether the disposition is one of the three the schema's
// CHECK constraint admits.
func (disposition SeedingDisposition) Valid() bool {
	switch disposition {
	case SeedingDispositionSeeded, SeedingDispositionExploring, SeedingDispositionUnknown:
		return true
	}
	return false
}
