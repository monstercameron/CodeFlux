// Package coordinator: MEM-017's remaining half.
//
// MEM-040 renamed the send-back catch-all from "last-test-run-output" to
// "work-this-attempt-must-do" (internal/coordinator/agent_execution.go:1425-1443,
// worth reading in full) after a mislabeled compiler-log name cost a real run six
// attempts on rung 2 (docs/memory-subsystem.md §4.20, L1). That rename fixed the
// one gate it was written against. It did not fix the mechanism: sendBack still
// assigns EVERY gate's instruction -- a compiler diagnostic, a missing test, an
// acceptance mismatch, an adversarial finding, a mutation survivor, all of it --
// to the one variable `failure`, under the one name "work-this-attempt-must-do".
// TODOS.md:7152 (MEM-017): that single item "carries compiler errors,
// completeness gaps, acceptance failures, and adversarial findings ... under one
// name that is accurate for none of them."
//
// This file is the classification MEM-017 asks for: what a send-back gate's
// content actually IS, so the label a model reads can be accurate for the gate
// that actually fired rather than generically accurate for none of them.
//
// WHY THIS IS A SEAM RATHER THAN A WIRED FIX. The one call site that would use
// this -- internal/coordinator/agent_execution.go:1442-1443,
// `context = append(context, agentContextItem("work-this-attempt-must-do", failure))`
// -- is inside a file this session's sibling-coordination rules hard-exclude
// (another agent session is mid-edit there). Per AGENTS.md's concurrency
// discipline and this task's own instructions, the correct response to a ticket
// that cannot be finished without an excluded file is to build the classifying
// logic here, prove it correct on the exact gate vocabulary that file uses, and
// report the wiring as blocked -- not to edit the excluded file. RepairContextItemForGate
// below is what the excluded call site would call in place of the single
// unconditional agentContextItem("work-this-attempt-must-do", failure): replace
// that one line with
// `context = append(context, RepairContextItemForGate(gate, failure))`
// once the file is no longer excluded.
package coordinator

import (
	"strings"

	agentloop "codeflux.dev/codeflux/internal/agent"
)

// RepairEvidenceKind names what a send-back gate's content actually is, so the
// label a run reads can carry that rather than the generic "test output" frame
// that cost six attempts on rung 2.
type RepairEvidenceKind string

const (
	// RepairEvidenceCompilerDiagnostic: the attempt does not build. Strongest
	// possible signal -- deterministic, reproducible by running the compiler
	// again, and true regardless of what the attempt intended.
	RepairEvidenceCompilerDiagnostic RepairEvidenceKind = "compiler-diagnostic"
	// RepairEvidenceMalformedModelTurn: the provider's own turn could not be
	// parsed into an action. Not a claim about the program at all.
	RepairEvidenceMalformedModelTurn RepairEvidenceKind = "malformed-model-turn"
	// RepairEvidenceLoopRefusal: the agent loop itself refused the turn (a tool
	// boundary, a policy, a malformed patch) before any gate ran.
	RepairEvidenceLoopRefusal RepairEvidenceKind = "loop-refusal"
	// RepairEvidenceRequirementSplit: not a failure at all -- the requirement is
	// being decomposed into smaller pieces. Informational, not corrective.
	RepairEvidenceRequirementSplit RepairEvidenceKind = "requirement-split"
	// RepairEvidenceContractGap: a produced unit is missing a contract-level
	// obligation (signature, precondition, postcondition, effect, error case).
	RepairEvidenceContractGap RepairEvidenceKind = "contract-gap"
	// RepairEvidenceCompletenessGap: a function exists without the doc comment
	// or the directly-calling test §31's completeness gate requires.
	RepairEvidenceCompletenessGap RepairEvidenceKind = "completeness-gap"
	// RepairEvidenceCaseGap: an atom's input ladder (degenerate, edge, complex,
	// wrong, pathological) is missing a case a test should have tried.
	RepairEvidenceCaseGap RepairEvidenceKind = "case-gap"
	// RepairEvidenceSuiteRegression: an existing test suite no longer passes,
	// or was not re-run after the edit that would have broken it.
	RepairEvidenceSuiteRegression RepairEvidenceKind = "suite-regression"
	// RepairEvidenceAcceptanceMismatch: the built program does not reproduce a
	// declared acceptance example byte for byte.
	RepairEvidenceAcceptanceMismatch RepairEvidenceKind = "acceptance-mismatch"
	// RepairEvidenceAcceptanceShortcut: the acceptance example is satisfied by a
	// literal shortcut rather than the general behavior it stands for.
	RepairEvidenceAcceptanceShortcut RepairEvidenceKind = "acceptance-shortcut"
	// RepairEvidencePatternViolation: the source itself violates a named
	// anti-pattern (swallowed error, shadowed name, unchecked assertion, ...).
	RepairEvidencePatternViolation RepairEvidenceKind = "pattern-violation"
	// RepairEvidenceArithmeticRisk: an unguarded arithmetic step can overflow,
	// wrap, truncate, or divide by zero at a named boundary.
	RepairEvidenceArithmeticRisk RepairEvidenceKind = "arithmetic-risk"
	// RepairEvidenceDocumentationGap: a verified atom is missing the schema-v1
	// doc comment a later run needs to find and reuse it.
	RepairEvidenceDocumentationGap RepairEvidenceKind = "documentation-gap"
	// RepairEvidenceFailureHandlingGap: an operation error is not propagated to
	// the command boundary, reported, and tested with an injected failure.
	RepairEvidenceFailureHandlingGap RepairEvidenceKind = "failure-handling-gap"
	// RepairEvidenceCoverageGap: a changed branch is not reached by any test.
	RepairEvidenceCoverageGap RepairEvidenceKind = "coverage-gap"
	// RepairEvidenceMutationSurvivor: a deliberately wrong result still passes
	// the suite -- the tests execute the line without observing its behavior.
	RepairEvidenceMutationSurvivor RepairEvidenceKind = "mutation-survivor"
	// RepairEvidencePropertyGap: a postcondition is demonstrated only by
	// examples, with no property asserted over a varied input set.
	RepairEvidencePropertyGap RepairEvidenceKind = "property-gap"
	// RepairEvidenceFuzzFinding: a parsing boundary is unfuzzed or a fuzz run
	// found a panic- or hang-inducing input.
	RepairEvidenceFuzzFinding RepairEvidenceKind = "fuzz-finding"
	// RepairEvidenceInvariantViolation: a property meant to span the whole
	// program does not hold across every run.
	RepairEvidenceInvariantViolation RepairEvidenceKind = "invariant-violation"
	// RepairEvidenceAdversarialFinding: hostile input produced a violation, or a
	// sensitive value reached the output. §31's strongest correctness signal
	// short of a delivered regression case -- reproducible and demonstrated.
	RepairEvidenceAdversarialFinding RepairEvidenceKind = "adversarial-finding"
	// RepairEvidenceOptimizationGap: loop-invariant or otherwise avoidable
	// hot-loop work was left in place after mutation evidence could protect it.
	RepairEvidenceOptimizationGap RepairEvidenceKind = "optimization-gap"
	// RepairEvidenceComplexityGap: a claimed time or space bound disagrees with
	// measured multi-size growth, or opaque library work was left out of it.
	RepairEvidenceComplexityGap RepairEvidenceKind = "complexity-gap"
	// RepairEvidencePlanIncomplete: planned files do not all exist yet, so no
	// behavioral gate has judged anything — the work owed is the remainder of
	// the plan itself (PIPE-150d).
	RepairEvidencePlanIncomplete RepairEvidenceKind = "plan-incomplete"
	// RepairEvidenceUnclassified is the explicit fallback for a gate name this
	// classifier does not recognise. Named honestly rather than guessed into one
	// of the kinds above: an unclassified item is a gap in this table, not
	// license to mislabel it as whichever kind happens to be most common.
	RepairEvidenceUnclassified RepairEvidenceKind = "unclassified-repair-instruction"
)

// repairGateClassification is one row: what a send-back gate's content is, and
// the machine label a context item's Path should carry so it reads distinctly
// from every other gate rather than collapsing into one undifferentiated item.
var repairGateClassification = map[string]RepairEvidenceKind{
	"model-turn":            RepairEvidenceMalformedModelTurn,
	"assembly":              RepairEvidenceCompilerDiagnostic,
	"implementation":        RepairEvidenceLoopRefusal,
	"acceptance-overfit":    RepairEvidenceAcceptanceShortcut,
	"adversarial-review":    RepairEvidenceAdversarialFinding,
	"contracts":             RepairEvidenceContractGap,
	"acceptance":            RepairEvidenceAcceptanceMismatch,
	"integration-tests":     RepairEvidenceSuiteRegression,
	"completeness":          RepairEvidenceCompletenessGap,
	"atom-case-synthesis":   RepairEvidenceCaseGap,
	"adversarial":           RepairEvidenceAdversarialFinding,
	"anti-patterns":         RepairEvidencePatternViolation,
	"arithmetic-safety":     RepairEvidenceArithmeticRisk,
	"atom-documentation":    RepairEvidenceDocumentationGap,
	"failure-handling":      RepairEvidenceFailureHandlingGap,
	"path-coverage":         RepairEvidenceCoverageGap,
	"atom-mutation":         RepairEvidenceMutationSurvivor,
	"atom-property-tests":   RepairEvidencePropertyGap,
	"atom-fuzz":             RepairEvidenceFuzzFinding,
	"global-invariants":     RepairEvidenceInvariantViolation,
	"atom-optimization":     RepairEvidenceOptimizationGap,
	"atom-complexity":       RepairEvidenceComplexityGap,
	"assembly-loop-refusal": RepairEvidenceLoopRefusal,
	"split":                 RepairEvidenceRequirementSplit,
	"plan-incomplete":       RepairEvidencePlanIncomplete,
}

// ClassifyRepairEvidence maps a send-back gate name to what its content is.
// An unrecognised gate returns RepairEvidenceUnclassified explicitly rather
// than being guessed into one of the named kinds -- a wrong specific label is
// worse than an honest generic one, because it teaches a run to disregard
// content that was filed under the wrong claim.
func ClassifyRepairEvidence(gate string) RepairEvidenceKind {
	if kind, known := repairGateClassification[strings.TrimSpace(gate)]; known {
		return kind
	}
	return RepairEvidenceUnclassified
}

// RepairContextItemForGate is what agent_execution.go's send-back path should
// call in place of the single unconditional
// agentContextItem("work-this-attempt-must-do", failure): the content is
// unchanged (the instruction text was already correct; MEM-040 established
// that), but the Path now carries an accurate, gate-specific label instead of
// one name shared by every gate.
//
// The "work-this-attempt-must-do" prefix is kept so existing tooling that
// greps for it (engine_refinement_test.go,
// pipe099_100_102_adversarial_sendback_test.go, transport/memory_rendering.go)
// continues to find the item by prefix while the suffix carries the new,
// distinguishing information.
func RepairContextItemForGate(gate, instruction string) agentloop.RepositoryContextItem {
	kind := ClassifyRepairEvidence(gate)
	return agentContextItem("work-this-attempt-must-do/"+string(kind), instruction)
}
