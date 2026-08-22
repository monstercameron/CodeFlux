package coordinator

import (
	"errors"
	"fmt"
	"strings"
)

// Batched planning diagnostics (PIPE-147e).
//
// A validator that returns on its first violation makes the run pay one
// provider turn per defect. Rung 151 is the worked example: five interface
// attempts, each fixing exactly what the previous diagnostic named and
// discovering the next one, none of them wrong about anything the host had not
// yet mentioned.
//
// The fix is not to relax the validator. It is to say everything in one
// breath. A response that corrects five violations at once costs one turn; five
// responses correcting one violation each cost five, and the last four were
// avoidable by the host, not by the model.
//
// THIS IS THE SHARED HELPER THE TICKET ASKS FOR. The interface validator got
// this treatment first and grew its own copy of the wording; that copy is now
// this, and the semantics decoder uses the same one. Two validators phrasing
// the same instruction differently teaches a model that the instruction is
// decorative.

// maximumBatchedViolations bounds one diagnostic.
//
// A pathological candidate can violate a per-item rule once per item, and a
// diagnostic listing four hundred of them is not more useful than one listing
// twenty -- it is less useful, because it will not fit in the response the
// model is composing against. The count is always stated in full even when the
// list is trimmed, so the model is never told there were twenty when there were
// four hundred.
const maximumBatchedViolations = 20

// batchedPlanningRefusal renders every collected violation as one diagnostic.
//
// It returns nil for an empty set, so a caller can end its validation with
// `return batchedPlanningRefusal(...)` rather than branching on the length --
// which is the shape that stops a later edit from forgetting to check.
func batchedPlanningRefusal(subject string, refusals []error) error {
	if len(refusals) == 0 {
		return nil
	}
	listed := refusals
	trimmed := 0
	if len(listed) > maximumBatchedViolations {
		trimmed = len(listed) - maximumBatchedViolations
		listed = listed[:maximumBatchedViolations]
	}
	messages := make([]string, 0, len(listed))
	for _, refusal := range listed {
		if refusal == nil {
			continue
		}
		messages = append(messages, refusal.Error())
	}
	if len(messages) == 0 {
		return nil
	}
	body := strings.Join(messages, "; ")
	if trimmed > 0 {
		body += fmt.Sprintf("; and %d further violation(s) not listed", trimmed)
	}
	return fmt.Errorf(
		"%d %s violation(s) in this proposal; correct every one in the SAME response: %s",
		len(refusals), subject, body,
	)
}

// collectPlanningRefusal appends a violation to a batch.
//
// It exists so a converted call site reads as a statement rather than as an
// append expression, and so the nil check lives in one place: a validator that
// accidentally collected a nil would otherwise produce a diagnostic with a gap
// in the middle of it.
func collectPlanningRefusal(refusals []error, format string, arguments ...any) []error {
	if strings.TrimSpace(format) == "" {
		return append(refusals, errors.New("an unnamed violation was recorded"))
	}
	return append(refusals, fmt.Errorf(format, arguments...))
}
