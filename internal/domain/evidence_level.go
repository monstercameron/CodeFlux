package domain

import "fmt"

// EvidenceLevel carries §10's guarantee-provenance vocabulary for one
// satisfied pipeline stage (PIPE-144), together with a fact AssuranceLevel
// alone cannot express: whether a level was recorded at all.
//
// docs/plan.md §9 gives the vocabulary as fully evaluated, contract checked,
// model verified, and runtime only, and §22's CI rule reads it to decide
// whether a stage's evidence has dropped below policy. Before this existed a
// "satisfied" row meant four different things -- an exhaustively checked
// property, a contract match, a model's agreement, or a bare runtime
// observation -- with nothing distinguishing them.
//
// AssuranceLevel's zero value is the empty string, which is not one of its
// five valid values. A caller that defaulted every unset call site to one of
// the five would either fail validation everywhere or have to pick one of
// them to mean "nothing was recorded" -- and picking the strongest,
// fully-evaluated, is exactly the failure this ticket exists to prevent: a
// legacy row silently promoted to the best possible claim. EvidenceLevel
// keeps "unknown" a distinct, first-class state instead.
type EvidenceLevel struct {
	level AssuranceLevel
	known bool
}

// EvidenceLevelUnknown is what a satisfied stage carries until something
// records a level for it, and what a legacy row -- written before this
// column existed, or by a build that predates this ticket -- reads back as.
var EvidenceLevelUnknown = EvidenceLevel{}

// NewEvidenceLevel wraps one of §10's assurance levels as a recorded,
// known evidence level. It refuses anything AssuranceLevel.IsValid rejects,
// including AssuranceLevelInvalidated: a stage does not satisfy its gate
// carrying evidence that has since been invalidated, so recording that as
// the level of a *satisfied* stage is a caller error, not a legitimate case.
func NewEvidenceLevel(level AssuranceLevel) (EvidenceLevel, error) {
	if !level.IsValid() || level == AssuranceLevelInvalidated {
		return EvidenceLevel{}, &ValueError{
			Field:  "evidence_level",
			Reason: fmt.Sprintf("%q is not a level a satisfied stage may record", string(level)),
		}
	}
	return EvidenceLevel{level: level, known: true}, nil
}

// MustEvidenceLevel is NewEvidenceLevel for a caller passing a compile-time
// constant. It panics on an invalid level, which at a constant call site is
// a programming error rather than a runtime condition to handle.
func MustEvidenceLevel(level AssuranceLevel) EvidenceLevel {
	value, err := NewEvidenceLevel(level)
	if err != nil {
		panic(err)
	}
	return value
}

// IsKnown reports whether a level was actually recorded, as opposed to this
// being the zero value or a legacy read.
func (value EvidenceLevel) IsKnown() bool {
	return value.known
}

// Level returns the recorded assurance level and whether one was recorded.
// Callers that must not silently treat "unknown" as a level should always
// check the second result.
func (value EvidenceLevel) Level() (AssuranceLevel, bool) {
	return value.level, value.known
}

// String renders the level for storage and display. It never returns the
// empty string, so a blank or truncated read is visibly wrong rather than
// silently parsing back as unknown by coincidence.
func (value EvidenceLevel) String() string {
	if !value.known {
		return "unknown"
	}
	return string(value.level)
}

// ParseEvidenceLevel reads back a stored value. The empty string, the literal
// "unknown", and any value that is not one of §10's levels all read as
// EvidenceLevelUnknown rather than being refused: a legacy row, a row from a
// build that recognized a different vocabulary, or a genuinely corrupt read
// must not be silently promoted to the strongest claim, and this function's
// callers are readers, not validators of what was written.
func ParseEvidenceLevel(raw string) EvidenceLevel {
	if raw == "" || raw == "unknown" {
		return EvidenceLevelUnknown
	}
	level := AssuranceLevel(raw)
	if !level.IsValid() {
		return EvidenceLevelUnknown
	}
	value, err := NewEvidenceLevel(level)
	if err != nil {
		// AssuranceLevelInvalidated: valid as a general AssuranceLevel but
		// refused by NewEvidenceLevel for a satisfied stage. A row that
		// somehow recorded it reads as unknown for the same reason any other
		// uninterpretable value does, rather than panicking a reader.
		return EvidenceLevelUnknown
	}
	return value
}

// AtLeast reports whether this level meets or exceeds a required floor in
// §10's ordering. An unknown level meets no floor, including the weakest
// one: "we never recorded whether this ran" is not evidence that it did.
func (value EvidenceLevel) AtLeast(required AssuranceLevel) bool {
	requiredRank, requiredRanked := required.rank()
	if !requiredRanked {
		return false
	}
	if !value.known {
		return false
	}
	recordedRank, _ := value.level.rank()
	return recordedRank >= requiredRank
}

// EvidencePolicyShortfallError reports that a stage's recorded evidence
// level does not meet a policy's required floor -- §22's CI rule that a
// required obligation's evidence dropping below policy fails the gate.
type EvidencePolicyShortfallError struct {
	// Stage optionally names what the shortfall was found on. Callers that
	// have no natural stage label (a pure policy check) may leave it empty.
	Stage    string
	Required AssuranceLevel
	Recorded EvidenceLevel
}

func (e *EvidencePolicyShortfallError) Error() string {
	subject := "recorded evidence"
	if e.Stage != "" {
		subject = fmt.Sprintf("%s's recorded evidence", e.Stage)
	}
	return fmt.Sprintf("%s (%s) does not meet the required level %q",
		subject, e.Recorded.String(), string(e.Required))
}

// Unwrap allows errors.Is(err, ErrInvalidDomainValue): a policy shortfall is
// itself an invalid-for-purpose domain value, the recorded level for what
// the policy demanded.
func (e *EvidencePolicyShortfallError) Unwrap() error {
	return ErrInvalidDomainValue
}

// RequireEvidenceLevel refuses with a typed error when recorded does not
// meet required, and returns nil when it does. required must itself be one
// of §10's positive levels; an invalid or unrecognized required floor is
// refused as a caller error distinct from a genuine shortfall.
func RequireEvidenceLevel(recorded EvidenceLevel, required AssuranceLevel) error {
	if _, ranked := required.rank(); !ranked || required == AssuranceLevelInvalidated {
		return &ValueError{
			Field:  "required_evidence_level",
			Reason: fmt.Sprintf("%q is not a level a policy may require", string(required)),
		}
	}
	if recorded.AtLeast(required) {
		return nil
	}
	return &EvidencePolicyShortfallError{Required: required, Recorded: recorded}
}
