package coordinator

import (
	"fmt"
	"sort"
	"strings"
)

// Validator cost measurement and its recorded decision (PIPE-147u).
//
// THE QUESTION, ASKED DIRECTLY: does the framework rely too much on
// deterministic prose validation, and pay for it in stalled runs? The epoch
// that opened this ticket assumed the answer was yes and acted on it in
// Cluster A. The ticket exists so the assumption can be refuted by data rather
// than confirmed by preference, and it says so explicitly: if the validators
// are earning their keep, Cluster A was misdirected and this file says so.
//
// WHAT WAS MEASURED. Every `rejection:` line retained in the twenty-six
// run-report.txt files under .artifacts/ladder for 2026-08-13 through
// 2026-08-21 -- thirty-seven of them -- classified through the same
// interface-gate policy a live attempt-death event uses. The counts are
// recomputed from the reports by
// TestPIPE147u_TheRecordedMeasurementStillMatchesTheRetainedReports, so the
// numbers below are checked rather than remembered.
//
// WHAT IT FOUND, INCLUDING THE PART THAT CUTS AGAINST THE HYPOTHESIS:
//
//	 15 of 37 (41%)  atomic interface repair target or field does not exist
//	  9 of 37 (24%)  prose-shape gates Cluster A has since demoted or automated
//	  8 of 37 (22%)  structural invalidity in the proposed frontier
//	  5 of 37 (14%)  semantics relation role composition
//	  0 of 37        architecture, behaviour, or verification validators
//
// THE CONCENTRATION MATTERS MORE THAN THE HEADLINE, and reading only the
// headline gets the answer wrong.
//
// Eighteen of the thirty-seven rejections -- nearly half -- come from ONE run,
// 20260820T202623Z-isolated-rung-15-1939434639, and fifteen of those eighteen
// are the repair-target failure. So the largest bucket is not a cost every run
// pays; it is one run's pathology, and reporting it as the systemic answer
// would send the next person to fix the wrong thing.
//
// Excluding that run, nineteen rejections remain across the other
// twenty-five reports, and SEVEN of those nineteen -- 37% -- are prose-shape.
// That is the number the epoch's hypothesis is actually about, and it is
// roughly double what the raw total suggests.
//
// So the honest reading is two findings, not one:
//
//   1. For the ordinary run, prose-shape gates ARE the largest single validator
//      cost, at more than a third of rejections. Cluster A was aimed correctly.
//   2. The single most expensive event in the window was not a validator at
//      all. It was an atomic repair naming a surface identifier that does not
//      exist, fifteen times in one run. No validator demotion recovers any of
//      it, and it belongs to the transactional repair lane.
//
// The zero is the honest part. The retained runs died before architecture,
// behaviour, or verification validation rejected anything, so there is no
// evidence about those validators at all, and this file records
// insufficient-data rather than extending the interface finding to them by
// analogy. PIPE-147v consumes these decisions; extending a demotion to a
// validator nobody has measured is exactly what it must not do.

// validatorDecision is what PIPE-147u concluded about one class of validator.
type validatorDecision string

const (
	// validatorKeep: the class refuses real invalidity and stays blocking.
	validatorKeep validatorDecision = "keep"
	// validatorDemote: the class enforces prose shape; it annotates and
	// hostile review owns the substance.
	validatorDemote validatorDecision = "demote"
	// validatorAutoFix: the class's own diagnostic names the corrected value,
	// so the host applies it rather than spending a turn asking for it.
	validatorAutoFix validatorDecision = "auto-fix"
	// validatorInsufficientData: no retained run exercised this class. The
	// decision is recorded as absent evidence, not inferred from a neighbour.
	validatorInsufficientData validatorDecision = "insufficient-data"
	// validatorNotAValidator: the cost is real and belongs to another lane.
	// Recorded so the largest measured cost is not silently dropped from the
	// table just because it is nobody's validator.
	validatorNotAValidator validatorDecision = "not-a-validator"
)

// validatorClassMeasurement binds one class to what the retained runs showed
// and to the decision that follows from it.
type validatorClassMeasurement struct {
	// Phase is the planning phase whose validator this is.
	Phase string
	// Class names the family of rejection, not one gate: the decision is per
	// class because that is the unit PIPE-147v applies.
	Class string
	// RetainedRejections is how many of the thirty-seven this class accounts
	// for.
	RetainedRejections int
	// ReviewWouldCatch records whether hostile review would have caught the
	// same defect, which is the question that decides demote versus keep.
	ReviewWouldCatch bool
	// CompliantInSubstance records whether the rejected answers were correct
	// about the program and wrong only about how they said it.
	CompliantInSubstance bool
	Decision             validatorDecision
	// Evidence is the one-line justification a reader can check against the
	// retained reports.
	Evidence string
}

// validatorCostDecisions is the recorded outcome of PIPE-147u.
//
// It is data rather than prose because PIPE-147v consumes it: a decision that
// exists only in a ledger entry cannot be applied by code, and a decision
// applied by code that disagrees with the ledger is worse than either.
var validatorCostDecisions = []validatorClassMeasurement{
	{
		Phase: "interface", Class: "prose-shape",
		RetainedRejections: 9, ReviewWouldCatch: true, CompliantInSubstance: true,
		Decision: validatorDemote,
		Evidence: "4 literal-grounding, 4 one-line-framing, 1 unauthorized-byte-terminator; every one " +
			"was satisfied by rewording an answer that was already right about the program. Seven of " +
			"the nine fall outside the single pathological run, where they are 37% of all rejections",
	},
	{
		Phase: "interface", Class: "structural-validity",
		RetainedRejections: 8, ReviewWouldCatch: false, CompliantInSubstance: false,
		Decision: validatorKeep,
		Evidence: "invalid interface typing, unknown unresolved scope, obligation with no active source; " +
			"these name a frontier that cannot be compiled, which review cannot repair by judgement",
	},
	{
		Phase: "interface", Class: "atomic-repair-target",
		RetainedRejections: 15, ReviewWouldCatch: false, CompliantInSubstance: false,
		Decision: validatorNotAValidator,
		Evidence: "the largest count in the retained window and not a validator at all: an atomic " +
			"repair named a surface identifier or field that does not exist. All fifteen come from " +
			"ONE run, so this is a pathology rather than a per-run cost. Belongs to the transactional " +
			"repair lane (PIPE-145/PIPE-146), and no validator demotion recovers any of it",
	},
	{
		Phase: "semantics", Class: "relation-role-composition",
		RetainedRejections: 5, ReviewWouldCatch: false, CompliantInSubstance: false,
		Decision: validatorKeep,
		Evidence: "all five rejections were role-composition rule violations, which are structural; " +
			"no prose-shape semantics rejection appears in the retained window",
	},
	{
		Phase: "architecture", Class: "all",
		RetainedRejections: 0, ReviewWouldCatch: false, CompliantInSubstance: false,
		Decision: validatorInsufficientData,
		Evidence: "no retained run reached architecture validation; there is no evidence either way",
	},
	{
		Phase: "behavior", Class: "all",
		RetainedRejections: 0, ReviewWouldCatch: false, CompliantInSubstance: false,
		Decision: validatorInsufficientData,
		Evidence: "no retained run reached behaviour validation; there is no evidence either way",
	},
	{
		Phase: "verification", Class: "all",
		RetainedRejections: 0, ReviewWouldCatch: false, CompliantInSubstance: false,
		Decision: validatorInsufficientData,
		Evidence: "no retained run reached verification validation; there is no evidence either way",
	},
}

// retainedRejectionsMeasured is the total the decisions above account for. A
// decision table that silently stops summing to the measurement is a table
// somebody has edited without re-measuring.
const retainedRejectionsMeasured = 37

// validatorDecisionFor returns the recorded decision for one phase and class.
func validatorDecisionFor(phase, class string) (validatorClassMeasurement, bool) {
	for _, measurement := range validatorCostDecisions {
		if measurement.Phase == phase && measurement.Class == class {
			return measurement, true
		}
	}
	return validatorClassMeasurement{}, false
}

// validatorDecisionsForPhase returns every recorded decision for one phase.
func validatorDecisionsForPhase(phase string) []validatorClassMeasurement {
	var matches []validatorClassMeasurement
	for _, measurement := range validatorCostDecisions {
		if measurement.Phase == phase {
			matches = append(matches, measurement)
		}
	}
	return matches
}

// summarizeValidatorCostDecisions renders the table for a run report or a
// ledger entry, largest measured cost first.
func summarizeValidatorCostDecisions() []string {
	ordered := append([]validatorClassMeasurement(nil), validatorCostDecisions...)
	sort.SliceStable(ordered, func(left, right int) bool {
		if ordered[left].RetainedRejections != ordered[right].RetainedRejections {
			return ordered[left].RetainedRejections > ordered[right].RetainedRejections
		}
		if ordered[left].Phase != ordered[right].Phase {
			return ordered[left].Phase < ordered[right].Phase
		}
		return ordered[left].Class < ordered[right].Class
	})
	lines := make([]string, 0, len(ordered))
	for _, measurement := range ordered {
		lines = append(lines, fmt.Sprintf(
			"%s/%s: %d of %d retained rejection(s) -> %s (%s)",
			measurement.Phase, measurement.Class, measurement.RetainedRejections,
			retainedRejectionsMeasured, measurement.Decision, measurement.Evidence,
		))
	}
	return lines
}

// classifyRetainedRejection maps one retained `rejection:` line to the phase
// and class the decision table is keyed by.
//
// It is deliberately separate from attributeAttemptDeathToGate: that function
// answers "which gate refused", which is a finer question than "which class of
// validator was this", and several classes here have no gate at all. Keeping
// them apart is what lets the table account for the fourteen repair-target
// rejections, which no gate policy will ever match.
func classifyRetainedRejection(phase, cause string) (string, string) {
	lower := strings.ToLower(cause)
	switch {
	case strings.Contains(lower, "atomic interface repair"):
		return "interface", "atomic-repair-target"
	case strings.Contains(phase, "semantics"):
		return "semantics", "relation-role-composition"
	}
	if _, matched := interfaceGateClassFor(cause); matched {
		policy, _ := interfaceGateClassFor(cause)
		switch policy.Class {
		case interfaceGateAdvisoryAnnotate, interfaceGateMechanicalCorrectable:
			return "interface", "prose-shape"
		default:
			return "interface", "structural-validity"
		}
	}
	return "interface", "structural-validity"
}
