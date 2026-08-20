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
