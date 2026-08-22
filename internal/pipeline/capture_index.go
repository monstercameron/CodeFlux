package pipeline

import (
	"fmt"
	"strings"
)

// The capture index (MEM-074): what a failed stage teaches, stage by stage.
//
// It lives beside Flow rather than in prose so it cannot drift from the flow it
// describes, and a test asserts that every stage in Flow appears here -- an
// added stage that nobody classified is a compile-and-pass hole otherwise.
//
// THE CAPTURE INDEX IS NOT THE INJECTION INDEX. Injection is indexed by the
// four ModelBearing send-back gates, and MEM-020 makes an unknown gate name a
// settings-time error, because a pattern indexed against a stage that sends
// nothing back is a control that silently does nothing. Capture spans all
// forty-one, because a stage that cannot send work back can still observe
// something worth keeping. Keeping the two indexes separate is what stops the
// second rule from quietly weakening the first.

// CaptureClass says what kind of memory a stage's FAILURE can justify.
type CaptureClass string

const (
	// CaptureNothing: this stage's failure teaches nothing durable.
	//
	// Named explicitly rather than left out of the table. "Nobody classified
	// this stage" and "this stage deliberately teaches nothing" are different
	// facts, and only one of them is a gap.
	CaptureNothing CaptureClass = "nothing"

	// CaptureNegative: a reproducible input plus a stable oracle, so the
	// failure can be re-run and will fail the same way.
	//
	// These are the strongest captures and they cluster in the last third of
	// the flow, which is not a coincidence: by then a program exists to run.
	// Three of MEM-014's four promotion conditions are met at capture; the
	// fourth -- an expected outcome -- waits for a person.
	CaptureNegative CaptureClass = "negative"

	// CaptureHypothesis: something was observed, and what it means is not
	// established. Navigation domain, evidence strength none, inert until
	// promoted.
	CaptureHypothesis CaptureClass = "hypothesis"

	// CaptureSpend: a fact about cost or confidence rather than about
	// correctness.
	//
	// FLAKES AND DURATION REGRESSIONS LIVE HERE, and the placement is
	// load-bearing. A flaky test says a run costs more and its result is less
	// trustworthy; it does not say the program is wrong. Routing it to the
	// correctness domain would let a timing artefact block a valid solution,
	// and MEM-030's gate is what makes that structural rather than a
	// convention.
	CaptureSpend CaptureClass = "spend"
)

// IsValid reports whether the capture class is declared.
func (class CaptureClass) IsValid() bool {
	switch class {
	case CaptureNothing, CaptureNegative, CaptureHypothesis, CaptureSpend:
		return true
	default:
		return false
	}
}

// CaptureIndex maps every stage in Flow to what its failure justifies.
//
// Read it as one table, in flow order, the way Flow itself is read. The
// planning third teaches nothing durable, because a failure there is a failure
// to agree on what to build rather than an observation about the code; the
// construction third yields hypotheses, because a failed unit test names a
// symptom whose cause is not yet established; the verification third yields
// negatives, because by then a program exists to re-run.
var CaptureIndex = map[Number]CaptureClass{
	// Planning. A failure here is a disagreement about what to build, and the
	// next attempt starts from a changed request rather than from a fact about
	// the code.
	StageInstructions:       CaptureNothing,
	StageClarification:      CaptureNothing,
	StageAtomicInstructions: CaptureNothing,
	StageDecompositionCover: CaptureNothing,
	StageContracts:          CaptureNothing,
	// Recall failing is a memory-subsystem fact about this project's own
	// registry, which MEM-036's reuse-regret classification already measures
	// directly. Capturing it again here would double-count it.
	StageRecall: CaptureNothing,

	// Construction. Each of these names a symptom in code that exists, but the
	// cause is not established by the failure itself.
	StageAtomCaseSynthesis:      CaptureHypothesis,
	StageAtomExampleTests:       CaptureHypothesis,
	StageAtomPropertyTests:      CaptureHypothesis,
	StageAtoms:                  CaptureHypothesis,
	StageAtomVerification:       CaptureNegative,
	StageAtomFuzz:               CaptureNegative,
	StageAtomMutation:           CaptureHypothesis,
	StageAntiPatterns:           CaptureHypothesis,
	StageAtomOptimization:       CaptureNothing,
	StageAtomComplexity:         CaptureSpend,
	StageAtomDocumentation:      CaptureNothing,
	StageCompositionObligations: CaptureHypothesis,
	StageMoleculeTests:          CaptureHypothesis,
	StageMolecules:              CaptureHypothesis,
	StageMoleculeVerification:   CaptureHypothesis,
	StageControlObligations:     CaptureHypothesis,
	StageControlTests:           CaptureHypothesis,
	StageControlFlow:            CaptureHypothesis,
	StagePathCoverage:           CaptureHypothesis,

	// Verification. A program exists, so a failure here can be re-run.
	StageAssembly:         CaptureNegative,
	StageProgram:          CaptureNegative,
	StageIntegrationTests: CaptureNegative,
	StageEndToEndTests:    CaptureNegative,
	StageGlobalInvariants: CaptureNegative,
	StageAdversarial:      CaptureNegative,
	// Repetition and non-functional are the two the domain rule is about: a
	// flake and a duration regression are facts about cost and confidence.
	StageRepetition:    CaptureSpend,
	StageNonFunctional: CaptureSpend,
	// A platform this host cannot execute reports a fact about the host, not
	// about the program.
	StagePlatformMatrix: CaptureSpend,

	// Delivery. These record what happened rather than observe the program.
	StageEvidenceBundle:       CaptureNothing,
	StageHumanAcceptance:      CaptureNothing,
	StageDeliver:              CaptureNothing,
	StageAcceptanceOracle:     CaptureNegative,
	StageSkipAudit:            CaptureNothing,
	StageAtomRegistration:     CaptureNothing,
	StageMoleculeRegistration: CaptureNothing,
	// A failed rating is a disagreement about how hard the work is, resolved
	// by a person at stage 14's future review — the same kind of fact
	// StageContracts and StageDecompositionCover are, not an observation
	// about code that exists yet.
	StageDifficultyRating: CaptureNothing,
	// A leaked secret or an unvalidated boundary is a reproducible fact
	// about the produced program's actual output, captured against a
	// caller-supplied ThreatModel exactly as StageAdversarial's own
	// hostile-input probe is — the program exists, so the failure can be
	// re-run against the same channels and source.
	StageSecurityVerification: CaptureNegative,
	// A failed declaration is a disagreement about which types the
	// specification introduces, what each holds, and what each rules out,
	// resolved by a person revising the declaration or the decomposed
	// units it is derived from — the same kind of fact StageContracts and
	// StageDifficultyRating are, not an observation about code that exists
	// yet.
	StageDataModel: CaptureNothing,
	// A rejection or a requested revision is a disagreement about what to
	// build — the contracts, data model, and threat model — decided before
	// any code exists, the same kind of fact StageContracts and
	// StageDifficultyRating are, not an observation about code that exists
	// yet.
	StageSpecificationReview: CaptureNothing,
	// A failed declaration is a disagreement about which resources the
	// contracts acquire and where each is released, resolved by a person
	// revising the declaration or the contracts it is derived from — the
	// same kind of fact StageContracts and StageDifficultyRating are, not
	// an observation about code that exists yet.
	StageResourceAndEffectDeclaration: CaptureNothing,
	// A failed threat model is a disagreement about which inputs are
	// untrusted, which boundaries validate them, which secrets exist, and
	// what may never be emitted, resolved by a person revising the
	// declaration or the contracts it is derived from — the same kind of
	// fact StageContracts and StageDifficultyRating are, not an observation
	// about code that exists yet.
	StageThreatModel: CaptureNothing,
	// A failed concurrency model is a disagreement about what runs
	// concurrently, what is shared, and what ordering or atomicity that
	// sharing requires, resolved by a person revising the declaration or
	// the contracts it is derived from — the same kind of fact
	// StageContracts and StageDifficultyRating are, not an observation
	// about code that exists yet.
	StageConcurrencyModel: CaptureNothing,
	// A failed budget is a disagreement about which dependencies are
	// admitted, pinned, or justified, resolved by a person revising the
	// declaration — the same kind of fact StageContracts and
	// StageDifficultyRating are, not an observation about code that
	// exists yet.
	StageDependencyBudget: CaptureNothing,
	// A failed property-test gate names a symptom in code that exists —
	// a composition with no property stated over the join itself — the
	// same kind of fact StageCompositionObligations, StageMoleculeTests,
	// StageMolecules, and StageMoleculeVerification already carry as
	// CaptureHypothesis just above.
	StageMoleculePropertyTests: CaptureHypothesis,
	// A surviving composition mutant names a symptom in code that exists —
	// wiring the composition's own tests did not notice was perturbed — the
	// same kind of fact StageAtomMutation just above carries as
	// CaptureHypothesis, over a disjoint candidate set.
	StageMoleculeMutation: CaptureHypothesis,
	// A kill mid-write that duplicates or loses an effect on restart is a
	// reproducible fact about the built program, captured against the same
	// binary and the same durable state directory exactly as
	// StageAdversarial's own hostile-input probe is — the program exists,
	// so the failure can be re-run.
	StageCrashRecovery: CaptureNegative,
	// A fault that reports without leaving state intact is a reproducible
	// fact about a real production boundary (the SQLite transaction/event-
	// append boundary, the mediated command boundary): arming the same
	// point again reproduces the same result, the same oracle
	// StageCrashRecovery's own entry above gives. The one scenario this
	// stage records as simulated is still reported per-scenario in
	// FaultInjectionReport rather than folded into this classification, so
	// a reader of a captured failure still learns which of the four it was.
	StageFaultInjection: CaptureNegative,
	// A violated ordering or atomicity claim is reproduced by rerunning the
	// same declared claim from the same pinned base seed against the same
	// produced program — a reproducible fact about the built program, the
	// same oracle StageCrashRecovery's and StageFaultInjection's own
	// entries above give. The race detector's own status (measured,
	// unmeasured, or not-required) is reported alongside the claim outcome
	// rather than captured separately: an unmeasured detector on this host
	// is a fact about the host, not a symptom to re-run.
	StageConcurrencyVerification: CaptureNegative,
	// A hash mismatch between two controlled builds of the same input is
	// reproduced by rerunning the same two builds against the same worktree
	// revision and toolchain — a reproducible fact about the built program
	// and the toolchain that produced it, the same oracle
	// StageCrashRecovery's, StageFaultInjection's, and
	// StageConcurrencyVerification's own entries above give.
	StageReproducibleBuild: CaptureNegative,
	// A test newly failing (or newly passing) between the base and the
	// produced revision is reproduced by rerunning the same
	// CaptureBaseRevisionSuiteResult comparison against the same two
	// revisions — a reproducible fact about the built program, the same
	// oracle StageCrashRecovery's, StageFaultInjection's,
	// StageConcurrencyVerification's, and StageReproducibleBuild's own
	// entries above give.
	StageRegression: CaptureNegative,
	// An uncovered changed line is reproduced by rerunning the same
	// coverage measurement against the same produced revision — a
	// reproducible fact about which lines a test actually executes, the
	// same oracle StageRegression's own entry above gives.
	StageChangedLineCoverage: CaptureNegative,
	// A dead export or a broken export is reproduced by rerunning the same
	// ComputeUnusedExports/JudgeAPISurfaceUnbroken pass against the same
	// produced tree and the same base-revision surface — a reproducible
	// fact about the source that exists, the same oracle StageRegression's
	// and StageChangedLineCoverage's own entries above give, over a
	// disjoint kind of comparison against the same base revision.
	StageAPISurface: CaptureNegative,
	// A removed or renumbered wire field, a legacy row promoted to a value
	// it never earned, or an unstated migration direction is reproduced by
	// rerunning ValidateCompatibility against the same declaration -- a
	// reproducible fact about the produced contract and its data, the same
	// oracle StageAPISurface's own entry above gives for a disjoint kind of
	// comparison against the same base revision.
	StageCompatibility: CaptureNegative,
	// An unnamed failure, a collapsed exit code, or a printed secret is a
	// reproducible fact about the built program's own behaviour under a
	// fixed, engineered scenario, captured against the same binary and the
	// same scenario exactly as StageAdversarial's own hostile-input probe
	// is — the program exists, so the failure can be re-run and will
	// misreport itself the same way again.
	StageObservability: CaptureNegative,
	// A declared failure path that could not be forced, or one whose
	// observed behaviour contradicts its own declaration, names a symptom
	// in code that exists -- the same kind of fact StageControlTests and
	// StagePathCoverage above carry as CaptureHypothesis: this stage parses
	// the produced test source and reads the durable registry, but builds
	// and runs nothing, so what the failure's cause actually is remains to
	// be established.
	StageFailurePathInjection: CaptureHypothesis,
	// An open finding an independent reviewer raises against the
	// specification is reproduced by rerunning the same review against
	// the same diff and the same specification — a reproducible fact
	// about the produced program's disagreement with its own
	// specification, the same oracle StageAdversarial's and
	// StageSecurityVerification's own entries above give.
	StageIndependentReview: CaptureNegative,
	// A crash the fuzz driver finds carries the exact reproducing input --
	// the seed, the iteration, and the fuzzed arguments/stdin/file that
	// triggered it -- the same reproducible-input strength StageAtomFuzz's
	// and StageAdversarial's own entries above already carry.
	StageProgramFuzz: CaptureNegative,
	// An unpinned dependency, an unused import, an incompatible licence, or
	// a dependency outside the stage-48 budget is reproduced by rerunning
	// the same audit against the same go.mod/go.sum/source and the same
	// module cache -- a reproducible fact about the assembled program, the
	// same oracle StageAdversarial's and StageSecurityVerification's own
	// entries above give. Each of the four checks' own measured/unmeasured/
	// not-required status is reported alongside its finding rather than
	// captured separately, the same choice StageConcurrencyVerification's
	// own entry above makes for the race detector's status: an unmeasured
	// check -- no offline vulnerability database, no cached licence file --
	// is a fact about this run's evidence, not a symptom to re-run.
	StageDependencyAudit: CaptureNegative,
	// A resource released only on some paths is reproduced by rerunning the
	// same static analysis against the same produced source, naming the
	// same missing return path every time -- a reproducible fact about the
	// produced program, the same oracle StageConcurrencyVerification's and
	// StageDependencyAudit's own entries above give. A goroutine or heap
	// trend the dynamic half flags is likewise re-run against the same
	// repeated verification passes, not a one-off sample.
	StageResourceLifetime: CaptureNegative,
}

// CaptureClassFor reports what a stage's failure justifies.
//
// A stage absent from the index reports CaptureNothing and false. The second
// return value is the whole point: an unclassified stage must be
// distinguishable from one deliberately classified as teaching nothing, or the
// index silently absorbs every stage anybody forgets to add.
func CaptureClassFor(stage Number) (CaptureClass, bool) {
	class, known := CaptureIndex[stage]
	return class, known
}

// CapturesNegatives reports whether this stage's failures are strong enough to
// mint a negative, which is the set MEM-053 captures from today.
func CapturesNegatives(stage Number) bool {
	class, known := CaptureIndex[stage]
	return known && class == CaptureNegative
}

// ValidateAdvisoryPatternGate is MEM-020's settings-time check, expressed here
// beside the index it belongs to.
//
// An advisory pattern is admitted only through the send-back for the gate it is
// indexed under (MEM-018), so a pattern indexed against a stage that cannot
// send work back is a control that silently does nothing. Caught when the name
// is written rather than when the pattern fails to fire, which is the same rule
// -- and the same wording -- StageModels already applies to rung overrides.
//
// It deliberately does NOT accept every stage in the capture index: capture
// spans all forty-one stages, injection spans four, and accepting a
// capture-only stage here would collapse the two indexes into one.
func ValidateAdvisoryPatternGate(stage string) error {
	if ModelBearing(stage) {
		return nil
	}
	return fmt.Errorf("an advisory pattern is indexed against %q, but that stage "+
		"cannot send work back, so the pattern would never be admitted; the "+
		"gates that can are %s", stage, strings.Join(ModelBearingStages(), ", "))
}
