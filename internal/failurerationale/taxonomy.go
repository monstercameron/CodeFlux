// Package failurerationale explains why work was refused.
//
// PIPE-170a. The pipeline already records WHAT happened -- a stage failed, a
// planning phase was rejected, an obligation went unmet. It records the reason
// as prose, in a different shape at every judgment site, which is why reading
// a dead run has meant reading a multi-megabyte report and reconstructing the
// argument by hand. This package turns those durable rows into one typed shape
// so the reason can be grouped, counted, and compared instead of only read.
//
// DERIVATION-FIRST. Nothing here instruments a judgment site that already
// writes its reasoning to SQLite, which is almost all of them. The rationale
// record is a projection over rows the run already wrote, in the PIPE-168a
// pattern, so it costs nothing at run time and works on every database already
// on disk -- including runs that finished before this package existed.
package failurerationale

import "sort"

// FailureClass is the closed taxonomy of why a judgment refused something.
//
// CLOSED, AND EVERY MEMBER IS BACKED BY A REAL INSTANCE. The ticket sketched a
// candidate list; two of its entries did not survive contact with the
// evidence. "population-mismatch" names a comparison between two populations
// that nothing in this repository computes -- the nearest real concept is
// SkipAuthorityEmptyPopulation, which is a different fact. "mechanism-not-
// attached" exists only as a comment in agent_stage_mutation.go and an OPEN
// operator decision (PIPE-163o, "today those skips are bare"). Both were
// dropped rather than shipped as classes nothing can produce, because a
// taxonomy with unreachable members teaches a reader to distrust the whole
// set.
//
// The rule this package enforces mechanically instead: every class carries the
// evidence that it happens, and TestPIPE170a_EveryFailureClassIsBacked fails
// if one does not. Growing the taxonomy therefore means finding an instance
// first, which is the discipline the campaign asked for.
type FailureClass string

const (
	// ClassValidatorRefusedShape is a validator rejecting the SHAPE of a
	// proposal rather than doubting its content.
	ClassValidatorRefusedShape FailureClass = "validator-refused-shape"
	// ClassDecodeRejected is a reply that could not be read at all.
	ClassDecodeRejected FailureClass = "decode-rejected"
	// ClassEvidenceMissing is a gate needing evidence that does not exist.
	ClassEvidenceMissing FailureClass = "evidence-missing"
	// ClassVerificationInsufficient is evidence that exists and does not
	// reach the bar: surviving mutants, uncovered changed lines, untried
	// synthesised cases, decoding boundaries with no fuzz target.
	ClassVerificationInsufficient FailureClass = "verification-insufficient"
	// ClassScopeViolation is work that reached outside what it was allowed
	// to touch.
	ClassScopeViolation FailureClass = "scope-violation"
	// ClassNonMonotonic is a repair that moved the work backwards.
	ClassNonMonotonic FailureClass = "non-monotonic"
	// ClassBudgetBackstop is a bound stopping the work rather than a judgment
	// about the work.
	ClassBudgetBackstop FailureClass = "budget-backstop"
	// ClassProviderUnanswered is the model never replying.
	ClassProviderUnanswered FailureClass = "provider-unanswered"
	// ClassUpstreamBlocked is a stage that never ran because something it
	// depended on had already failed.
	ClassUpstreamBlocked FailureClass = "upstream-blocked"
	// ClassUnclassified is the escape hatch, copied deliberately from
	// mem017's unclassified-repair-instruction. A closed set with no honest
	// "I do not know" forces every unrecognised reason into the nearest
	// member, which silently corrupts every count taken over it.
	ClassUnclassified FailureClass = "unclassified"
)

// ClassBacking is the evidence that one class describes something real.
//
// Source is where the class can arise in code; Instance is where it was
// actually observed. Both are required: a class reachable in principle that
// has never fired is a hypothesis, and this taxonomy is not a place for them.
type ClassBacking struct {
	Class    FailureClass
	Source   string
	Instance string
}

// rung6 is the retained ladder database every measured claim below was taken
// from, read-only, on 2026-08-27.
const rung6 = ".artifacts/ladder/20260824T155346Z-isolated-rung-6-1005401659"

// failureClassBacking is the registry the conformance test reads.
var failureClassBacking = []ClassBacking{
	{
		Class:  ClassValidatorRefusedShape,
		Source: "internal/coordinator/interface_gate_policy.go:interfaceGateSemanticBlock",
		Instance: rung6 + " planning_phase_turns: 8 rows, phase=interface, " +
			"semantic_result=rejected, decode_result=accepted, every one 455 " +
			"bytes and byte-identical (interface response rejected, 7 " +
			"interface contract violations)",
	},
	{
		Class:  ClassDecodeRejected,
		Source: "internal/domain/repair_durable.go:RepairFailureDecode",
		Instance: "internal/coordinator/adaptive_planning_execution.go:182 writes " +
			"the decode error to planning_phase_turns.rejection_redacted; the " +
			"decode_result column carries its own rejected verdict, distinct " +
			"from the semantic one that fired in rung 6",
	},
	{
		Class:  ClassEvidenceMissing,
		Source: "internal/storage/gate_failure_obligation_repository.go:RaiseGateFailureObligation",
		Instance: rung6 + " gate_failure_obligations: stages 40 and 41, 9 rows " +
			"each, state=open from attempt 29 through attempt 213 (no " +
			"produced atom or molecule reached the registry)",
	},
	{
		Class:  ClassVerificationInsufficient,
		Source: "internal/coordinator/mem017_repair_evidence_classification.go:RepairEvidenceKind",
		Instance: rung6 + " pipeline_stage_records state=failed: atom-mutation " +
			"4 (the tests caught 6 of 12 deliberate defects), " +
			"changed-line-coverage 4, path-coverage 3, atom-case-synthesis 1",
	},
	{
		Class:  ClassScopeViolation,
		Source: "internal/domain/repair_durable.go:RepairFailureScopeViolation and internal/domain/repair_epoch.go:PatchOutcomeScopeViolation",
		Instance: "internal/repair/patch.go:CheckPatchScope returns ScopeRefusal " +
			"UNDECLARED_WRITE and FORBIDDEN_WRITE. NOT DURABLE TODAY: see " +
			"InstrumentationGaps -- the class is real and its reason is " +
			"discarded, which is precisely the gap this ticket names",
	},
	{
		Class:  ClassNonMonotonic,
		Source: "internal/coordinator/agent_execution.go:2224 rejected non-monotonic refinement",
		Instance: "internal/coordinator/agent_outstanding.go:529 publishes that " +
			"the last repair was rejected because it was non-monotonic; the " +
			"CL-20260824-025 path-coverage-on-fresh-lines incident is the " +
			"catalogued occurrence",
	},
	{
		Class:  ClassBudgetBackstop,
		Source: "internal/pipeline/retry_bounds_table.go (the K7 ask backstops) and internal/agent/loop_types.go:OutcomeBudgetExhausted",
		Instance: rung6 + " messages: the adaptive planning retry budget is " +
			"exhausted at this unchanged frontier, 19 occurrences",
	},
	{
		Class:  ClassProviderUnanswered,
		Source: "internal/coordinator/agent_narration.go provider-did-not-answer narration",
		Instance: rung6 + " messages: the provider did not answer, so I am " +
			"revising the files -- 11 occurrences per attempt number across " +
			"five consecutive attempt numbers, one signature once digits are " +
			"normalized away",
	},
	{
		Class:  ClassUpstreamBlocked,
		Source: "internal/storage/pipeline_stage_repository.go rationale_code upstream-blocked",
		Instance: rung6 + " pipeline_stage_records: 64 rows state=blocked with " +
			"rationale_code upstream-blocked (human-acceptance, deliver and " +
			"specification-review, 13 each)",
	},
	{
		Class:  ClassUnclassified,
		Source: "internal/coordinator/mem017_repair_evidence_classification.go unclassified-repair-instruction",
		Instance: "by construction: Classify returns it for any reason no rule " +
			"recognises, and the detector counts it so a rising unclassified " +
			"share is visible as taxonomy drift rather than hidden behind a " +
			"tidy set of buckets",
	},
}

// FailureClasses is the closed set, sorted.
func FailureClasses() []FailureClass {
	classes := make([]FailureClass, 0, len(failureClassBacking))
	for _, backing := range failureClassBacking {
		classes = append(classes, backing.Class)
	}
	sort.Slice(classes, func(i, j int) bool { return classes[i] < classes[j] })
	return classes
}

// FailureClassBacking exposes the registry for the conformance test and for a
// reader asking why a class exists at all.
func FailureClassBacking() []ClassBacking {
	out := make([]ClassBacking, len(failureClassBacking))
	copy(out, failureClassBacking)
	return out
}

// Valid reports whether a class is a member of the closed set.
func (class FailureClass) Valid() bool {
	for _, backing := range failureClassBacking {
		if backing.Class == class {
			return true
		}
	}
	return false
}
