package pipeline

import (
	"errors"
	"fmt"
)

// SpecificationReviewAction is the closed set of decisions a person may
// record against stage 43, specification-review (PIPE-021): whether the
// contracts, data model, and threat model a specification declares are
// accepted before any code is written, rejected, or sent back for a
// revision.
//
// It deliberately reuses the delivery review's own three-way vocabulary —
// ReviewMutationService.AcceptChange, RejectChange, and RequestRepair
// (internal/coordinator/review_mutations.go) express exactly this same
// three-way decision over a produced diff, and StageHumanAcceptance's gate
// in stages.go states it in prose as "accepted... rejected it, or asked for
// a change" — rather than inventing new words for the same kind of human
// authority applied earlier in the flow, before any diff exists to review.
// The concrete accept/reject/repair machinery in review_mutations.go is
// bound to a task's evidence report and git diff and cannot run before code
// exists, so this stage's own action type is a light, self-contained
// restatement of that vocabulary rather than a reuse of that machinery's
// types, which is why it lives here rather than in internal/acceptance or
// internal/transport.
type SpecificationReviewAction string

const (
	// SpecificationReviewAccept records that a person accepted the
	// contracts, data model, and threat model as written.
	SpecificationReviewAccept SpecificationReviewAction = "accept"
	// SpecificationReviewReject records that a person rejected them
	// outright.
	SpecificationReviewReject SpecificationReviewAction = "reject"
	// SpecificationReviewRevise records that a person asked for a change —
	// the same decision StageHumanAcceptance's gate names "asked for a
	// change" and RequestRepair performs for a produced diff.
	SpecificationReviewRevise SpecificationReviewAction = "revise"
)

// ErrUnknownSpecificationReviewAction is returned for any action outside the
// closed three-way set above. An unrecognised action must be refused rather
// than silently defaulted to accept or reject — the same discipline
// State.Valid enforces for a stage's outcome, and RequiredCheck.Status
// enforces for the delivery review's own checks.
var ErrUnknownSpecificationReviewAction = errors.New(
	"unknown specification-review action")

// Valid reports whether the action is one of the three the gate recognises.
func (action SpecificationReviewAction) Valid() bool {
	switch action {
	case SpecificationReviewAccept, SpecificationReviewReject, SpecificationReviewRevise:
		return true
	default:
		return false
	}
}

// ParseSpecificationReviewAction parses the wire/CLI form of a person's
// decision at stage 43, refusing anything outside the closed set with
// ErrUnknownSpecificationReviewAction rather than defaulting to accept or
// reject.
func ParseSpecificationReviewAction(value string) (SpecificationReviewAction, error) {
	action := SpecificationReviewAction(value)
	if !action.Valid() {
		return "", fmt.Errorf("%w: %q", ErrUnknownSpecificationReviewAction, value)
	}
	return action, nil
}
