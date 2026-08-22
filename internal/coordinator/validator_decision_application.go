package coordinator

import (
	"fmt"
	"sort"
	"strings"
)

// Applying the PIPE-147u decision beyond the interface phase (PIPE-147v).
//
// PIPE-147u measured, and this is what its decision actually means for the
// semantics, architecture, and behaviour validators. It is worth being precise
// about, because "act on the decision" is easy to read as "demote more things",
// and the measurement does not support that.
//
// WHAT THE DECISION SAYS FOR EACH PHASE:
//
//   - semantics: KEEP. Every one of the five retained semantics rejections was
//     a relation role-composition violation -- a structural rule about which
//     roles a relation of a given kind may bind, enforced in
//     planning.ValidateGraph. A frontier that violates it cannot be compiled,
//     so there is nothing for a reviewer to exercise judgement about, and
//     demoting it would move an uncompilable graph downstream. No prose-shape
//     semantics rejection appears anywhere in the window.
//
//   - architecture, behaviour, verification: INSUFFICIENT DATA. Not "fine", not
//     "keep because they are probably good" -- no retained run reached them, so
//     there is no evidence either way. They are retained unchanged, and this
//     file exists partly to make sure that retention is a recorded decision
//     rather than an oversight somebody later reads as approval.
//
// WHY THE APPLICATION IS A REFUSAL RATHER THAN A CHANGE. The honest action on
// "keep" and "insufficient data" is to change nothing and to make the
// non-change enforceable. A demotion applied to a validator nobody measured
// would be the exact reasoning PIPE-147u was written to prevent -- generalising
// the interface finding by analogy -- and it would be indistinguishable, at the
// point of the edit, from doing the work.

// validatorDemotionPermitted reports whether the recorded PIPE-147u decision
// authorises demoting or auto-fixing one validator class.
//
// A caller that wants to demote a gate asks here first. The default is no: an
// unrecorded class is unmeasured, and unmeasured is not permission.
func validatorDemotionPermitted(phase, class string) (bool, string) {
	measurement, found := validatorDecisionFor(phase, class)
	if !found {
		return false, fmt.Sprintf(
			"%s/%s has no recorded PIPE-147u decision, so there is no measurement "+
				"authorising a demotion; measure it first", phase, class)
	}
	switch measurement.Decision {
	case validatorDemote, validatorAutoFix:
		return true, ""
	case validatorInsufficientData:
		return false, fmt.Sprintf(
			"%s/%s was measured and produced no evidence (%s); insufficient data is "+
				"not permission to demote", phase, class, measurement.Evidence)
	case validatorNotAValidator:
		return false, fmt.Sprintf(
			"%s/%s is not a validator (%s); demoting a validator does not recover it",
			phase, class, measurement.Evidence)
	default:
		return false, fmt.Sprintf(
			"%s/%s was measured and kept (%s)", phase, class, measurement.Evidence)
	}
}

// retainedValidatorPhases lists the phases whose validators PIPE-147v leaves
// exactly as they were, with the reason each one is retained.
//
// It is a function rather than a constant so it is derived from the decision
// table: two lists that can disagree is how a decision and its application
// drift apart.
func retainedValidatorPhases() map[string]string {
	retained := map[string]string{}
	for _, measurement := range validatorCostDecisions {
		switch measurement.Decision {
		case validatorKeep, validatorInsufficientData:
			key := measurement.Phase
			if existing, present := retained[key]; present {
				retained[key] = existing + "; " + string(measurement.Decision) + ": " + measurement.Evidence
				continue
			}
			retained[key] = string(measurement.Decision) + ": " + measurement.Evidence
		}
	}
	return retained
}

// summarizeValidatorDecisionApplication renders what PIPE-147v did, which for
// most phases is deliberately nothing.
//
// "Nothing, for these reasons" is a result. Reporting it as an empty section
// would read as work not done rather than as work whose honest outcome was to
// leave the code alone.
func summarizeValidatorDecisionApplication() []string {
	retained := retainedValidatorPhases()
	phases := make([]string, 0, len(retained))
	for phase := range retained {
		phases = append(phases, phase)
	}
	sort.Strings(phases)

	lines := make([]string, 0, len(phases)+1)
	for _, phase := range phases {
		lines = append(lines, fmt.Sprintf("%s: retained unchanged (%s)", phase, retained[phase]))
	}
	demoted := make([]string, 0, len(validatorCostDecisions))
	for _, measurement := range validatorCostDecisions {
		if measurement.Decision == validatorDemote || measurement.Decision == validatorAutoFix {
			demoted = append(demoted, measurement.Phase+"/"+measurement.Class)
		}
	}
	if len(demoted) == 0 {
		lines = append(lines, "no class was demoted or auto-fixed by this application")
		return lines
	}
	lines = append(lines, "demoted or auto-fixed: "+strings.Join(demoted, ", ")+
		" (landed in PIPE-147b and PIPE-147c, before this application)")
	return lines
}
