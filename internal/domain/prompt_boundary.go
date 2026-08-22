package domain

import (
	"errors"
	"fmt"
	"strings"
)

// PIPE-139cl. Rung 33's prompt-audit lane advances a run by actual model
// prompt boundaries, not by every deterministic pipeline stage. This file is
// the typed vocabulary for that: which boundaries exist, and the one-shot
// decision each must carry before a later boundary in the same run may run.
//
// A "boundary" here is exactly one provider turn worth retaining in full:
// structured planning, initial implementation, or one distinct repair-
// category projection. Deterministic stages that never call a model are
// deliberately NOT a kind in this vocabulary -- they remain ordered evidence
// elsewhere (pipeline_stage_records and friends), never a fake prompt stage
// invented to pad this one out.

// PromptBoundaryID identifies one retained model-prompt boundary.
type PromptBoundaryID struct{ typedID[promptBoundaryIDKind] }

type promptBoundaryIDKind struct{}

func (promptBoundaryIDKind) prefix() string { return "pbd" }
func (promptBoundaryIDKind) label() string  { return "prompt boundary" }

// ParsePromptBoundaryID parses a canonical prompt-boundary identity.
func ParsePromptBoundaryID(raw string) (PromptBoundaryID, error) {
	value, err := parseTypedID[promptBoundaryIDKind](raw)
	return PromptBoundaryID{value}, err
}

// NewPromptBoundaryID generates a locally unique, time-sortable identity.
func NewPromptBoundaryID() (PromptBoundaryID, error) {
	value, err := newTypedID[promptBoundaryIDKind]()
	return PromptBoundaryID{value}, err
}

// PromptBoundaryReviewFindingID identifies one PIPE-139cm hostile-review
// finding recorded against one boundary.
type PromptBoundaryReviewFindingID struct {
	typedID[promptBoundaryReviewFindingIDKind]
}

type promptBoundaryReviewFindingIDKind struct{}

func (promptBoundaryReviewFindingIDKind) prefix() string { return "pbf" }
func (promptBoundaryReviewFindingIDKind) label() string  { return "prompt boundary review finding" }

// ParsePromptBoundaryReviewFindingID parses a canonical finding identity.
func ParsePromptBoundaryReviewFindingID(raw string) (PromptBoundaryReviewFindingID, error) {
	value, err := parseTypedID[promptBoundaryReviewFindingIDKind](raw)
	return PromptBoundaryReviewFindingID{value}, err
}

// NewPromptBoundaryReviewFindingID generates a locally unique identity.
func NewPromptBoundaryReviewFindingID() (PromptBoundaryReviewFindingID, error) {
	value, err := newTypedID[promptBoundaryReviewFindingIDKind]()
	return PromptBoundaryReviewFindingID{value}, err
}

// PromptBoundaryKind is the closed vocabulary of actual model prompt
// boundaries the Rung 33 audit lane advances by (PIPE-139cl).
type PromptBoundaryKind string

const (
	// PromptBoundaryKindStructuredPlanning is the planning turn that produces
	// the plan a run then executes against.
	PromptBoundaryKindStructuredPlanning PromptBoundaryKind = "structured-planning"
	// PromptBoundaryKindInitialImplementation is the first coding turn that
	// attempts to satisfy the plan.
	PromptBoundaryKindInitialImplementation PromptBoundaryKind = "initial-implementation"
	// PromptBoundaryKindRepairCategoryProjection is one distinct repair
	// category's projection back to the model. Each named repair category
	// (e.g. "coverage", "path-coverage") is its OWN boundary, carried in
	// RepairCategory -- two different categories are two different
	// boundaries, never one generic "repair" bucket.
	PromptBoundaryKindRepairCategoryProjection PromptBoundaryKind = "repair-category-projection"
)

var promptBoundaryKinds = []PromptBoundaryKind{
	PromptBoundaryKindStructuredPlanning,
	PromptBoundaryKindInitialImplementation,
	PromptBoundaryKindRepairCategoryProjection,
}

// AllPromptBoundaryKinds returns the complete declared kind set.
func AllPromptBoundaryKinds() []PromptBoundaryKind {
	return append([]PromptBoundaryKind(nil), promptBoundaryKinds...)
}

// IsValid reports whether kind is one of the declared boundary kinds. A
// legacy or malformed value is never guessed into one of these -- it simply
// fails IsValid, matching pipeline_epoch_kind's "unknown, never guessed"
// stance for a different typed-kind seam.
func (kind PromptBoundaryKind) IsValid() bool {
	return containsState(promptBoundaryKinds, kind)
}

// ErrInvalidPromptBoundary classifies a boundary identity, sequencing, or
// retained-content shape that cannot correspond to an actual model prompt
// boundary.
var ErrInvalidPromptBoundary = errors.New("invalid prompt boundary")

// ErrPromptBoundaryOutOfSequence classifies an attempt to begin a boundary
// before its predecessor in the same run survived independent hostile
// review, or without a coherent predecessor at all.
var ErrPromptBoundaryOutOfSequence = errors.New("prompt boundary out of sequence")

const maximumRepairCategoryLength = 64

// ValidatePromptBoundaryIdentity refuses a boundary kind/repair-category
// pairing that cannot correspond to an actual boundary: only
// PromptBoundaryKindRepairCategoryProjection carries a repair category name,
// and every other kind must carry none.
func ValidatePromptBoundaryIdentity(kind PromptBoundaryKind, repairCategory string) error {
	if !kind.IsValid() {
		return fmt.Errorf("%w: unknown prompt boundary kind %q", ErrInvalidPromptBoundary, kind)
	}
	trimmed := strings.TrimSpace(repairCategory)
	if kind == PromptBoundaryKindRepairCategoryProjection {
		if trimmed == "" || trimmed != repairCategory || len(trimmed) > maximumRepairCategoryLength {
			return fmt.Errorf(
				"%w: %s boundary requires a bounded, trimmed repair category name",
				ErrInvalidPromptBoundary, kind,
			)
		}
		return nil
	}
	if repairCategory != "" {
		return fmt.Errorf(
			"%w: %s boundary must not carry a repair category name", ErrInvalidPromptBoundary, kind,
		)
	}
	return nil
}

// PromptBoundaryDecisionState is the per-boundary partial-decision record
// PIPE-139cl requires. Every retained boundary starts Pending -- retained,
// but not yet reviewed -- and is decided exactly once, by PIPE-139cm's
// independent hostile review, into Passed or Refused. Pending is
// deliberately distinguishable from either terminal state: a boundary with
// no decision yet is not the same fact as one that was decided.
type PromptBoundaryDecisionState string

const (
	PromptBoundaryDecisionStatePending PromptBoundaryDecisionState = "pending"
	PromptBoundaryDecisionStatePassed  PromptBoundaryDecisionState = "passed"
	PromptBoundaryDecisionStateRefused PromptBoundaryDecisionState = "refused"
)

var promptBoundaryDecisionStates = []PromptBoundaryDecisionState{
	PromptBoundaryDecisionStatePending,
	PromptBoundaryDecisionStatePassed,
	PromptBoundaryDecisionStateRefused,
}

// AllPromptBoundaryDecisionStates returns the complete declared state set.
func AllPromptBoundaryDecisionStates() []PromptBoundaryDecisionState {
	return append([]PromptBoundaryDecisionState(nil), promptBoundaryDecisionStates...)
}

func (state PromptBoundaryDecisionState) IsValid() bool {
	return containsState(promptBoundaryDecisionStates, state)
}

// IsDecided reports whether state is one of the two terminal outcomes.
func (state PromptBoundaryDecisionState) IsDecided() bool {
	return state == PromptBoundaryDecisionStatePassed || state == PromptBoundaryDecisionStateRefused
}

// A boundary decision is entered directly into Pending (there is no prior
// decision to transition from) and leaves it exactly once, into whichever
// terminal state independent hostile review actually reached.
var promptBoundaryDecisionTransitions = transitions(
	[2]PromptBoundaryDecisionState{PromptBoundaryDecisionStatePending, PromptBoundaryDecisionStatePassed},
	[2]PromptBoundaryDecisionState{PromptBoundaryDecisionStatePending, PromptBoundaryDecisionStateRefused},
)

// ValidatePromptBoundaryDecisionTransition validates one boundary's terminal
// decision.
func ValidatePromptBoundaryDecisionTransition(from, to PromptBoundaryDecisionState) error {
	return validateTransition(
		"prompt boundary decision",
		from,
		to,
		PromptBoundaryDecisionState.IsValid,
		promptBoundaryDecisionTransitions,
	)
}

// ValidatePromptBoundarySequenceEntry refuses to start a new boundary until
// its predecessor in the same run's actual sequence survived independent
// hostile review (PIPE-139cl: "No later prompt boundary may run until the
// current boundary survives independent hostile review"). previousExists and
// previousDecision describe the run's most recently retained boundary, and
// sameSlotAsPrevious reports whether the boundary being started names the
// SAME (kind, repair category) as that predecessor.
//
// A refused predecessor is not a dead end: PIPE-139cm's hostile review
// expects "a discriminating regression, repair, and clean re-review", so the
// only way forward out of Refused is a same-slot retry (a repair of the
// exact boundary that failed) -- moving on to a genuinely different boundary
// is refused until that repair lands and passes. Symmetrically, a boundary
// that already Passed is not retried again in place; only a different slot
// may follow it. A Pending predecessor blocks everything: its review has not
// concluded at all yet.
func ValidatePromptBoundarySequenceEntry(
	previousExists bool,
	previousDecision PromptBoundaryDecisionState,
	sameSlotAsPrevious bool,
) error {
	if !previousExists {
		return nil
	}
	switch previousDecision {
	case PromptBoundaryDecisionStatePending:
		return fmt.Errorf(
			"%w: predecessor boundary is still pending independent hostile review",
			ErrPromptBoundaryOutOfSequence,
		)
	case PromptBoundaryDecisionStateRefused:
		if !sameSlotAsPrevious {
			return fmt.Errorf(
				"%w: predecessor boundary was refused and must be repaired (a same-slot retry) "+
					"before a different boundary may run",
				ErrPromptBoundaryOutOfSequence,
			)
		}
		return nil
	case PromptBoundaryDecisionStatePassed:
		if sameSlotAsPrevious {
			return fmt.Errorf(
				"%w: predecessor boundary already passed; the same slot is not retried again",
				ErrPromptBoundaryOutOfSequence,
			)
		}
		return nil
	default:
		return fmt.Errorf(
			"%w: predecessor boundary carries an unknown decision state %q",
			ErrInvalidPromptBoundary, previousDecision,
		)
	}
}
