package pipeline

import "testing"

// MEM-074. The capture index lives beside Flow so it cannot drift from the flow
// it describes, and these tests are what make "cannot drift" true rather than
// aspirational.

// TestCaptureIndexCoversEveryStage is the anti-drift test: a stage added to
// Flow with no classification is a hole that would otherwise compile and pass.
func TestCaptureIndexCoversEveryStage(t *testing.T) {
	for _, stage := range Flow {
		class, known := CaptureClassFor(stage.Number)
		if !known {
			t.Errorf("stage %d (%s) has no capture classification: add one, or classify it as CaptureNothing on purpose",
				stage.Number, stage.Name)
			continue
		}
		if !class.IsValid() {
			t.Errorf("stage %s carries undeclared capture class %q", stage.Name, class)
		}
	}
	if len(CaptureIndex) != len(Flow) {
		t.Errorf("capture index has %d entries against %d stages: an entry names a stage the flow does not have",
			len(CaptureIndex), len(Flow))
	}
}

// TestCaptureClassForDistinguishesUnclassifiedFromNothing: "nobody classified
// this" and "this teaches nothing" are different facts, and only one is a gap.
func TestCaptureClassForDistinguishesUnclassifiedFromNothing(t *testing.T) {
	class, known := CaptureClassFor(StageInstructions)
	if !known || class != CaptureNothing {
		t.Fatalf("instructions = (%q, %v), want a deliberate nothing", class, known)
	}
	if _, known := CaptureClassFor(Number(9999)); known {
		t.Fatal("a stage the flow does not have reported a classification")
	}
}

// TestFlakesAndDurationAreSpendNotCorrectness is the rule the ticket calls out.
//
// A flaky test says a run costs more and its result is less trustworthy; it
// does not say the program is wrong. Routing it to correctness would let a
// timing artefact block a valid solution.
func TestFlakesAndDurationAreSpendNotCorrectness(t *testing.T) {
	for _, stage := range []Number{StageRepetition, StageNonFunctional, StagePlatformMatrix, StageAtomComplexity} {
		class, known := CaptureClassFor(stage)
		if !known || class != CaptureSpend {
			t.Errorf("stage %d = %q, want spend: a cost fact must never reach a correctness gate", stage, class)
		}
	}
}

// TestTheStrongestNegativesComeFromTheVerificationThird: by then a program
// exists, so a failure can be re-run and will fail the same way.
func TestTheStrongestNegativesComeFromTheVerificationThird(t *testing.T) {
	for _, stage := range []Number{
		StageAtomVerification, StageEndToEndTests, StageAdversarial,
		StageAssembly, StageIntegrationTests, StageGlobalInvariants,
	} {
		if !CapturesNegatives(stage) {
			class, _ := CaptureClassFor(stage)
			t.Errorf("stage %d = %q, want negative", stage, class)
		}
	}
	// And the planning third yields none of them: a failure there is a
	// disagreement about what to build, not an observation about code.
	for _, stage := range []Number{
		StageInstructions, StageClarification, StageAtomicInstructions,
		StageDecompositionCover, StageContracts, StageRecall,
	} {
		if CapturesNegatives(stage) {
			t.Errorf("planning stage %d mints negatives: there is no program to re-run yet", stage)
		}
	}
}

// TestEveryModelBearingGateCapturesNegatives connects the two indexes without
// merging them: the four gates that can send work back are exactly the ones
// whose failure is worth learning from most, and all four must be strong
// captures. The converse does not hold, and must not: capture spans all
// forty-one stages while injection spans four.
func TestEveryModelBearingGateCapturesNegatives(t *testing.T) {
	for _, name := range ModelBearingStages() {
		var found bool
		for _, stage := range Flow {
			if stage.Name != name {
				continue
			}
			found = true
			if !CapturesNegatives(stage.Number) {
				class, _ := CaptureClassFor(stage.Number)
				t.Errorf("send-back gate %s captures %q, want negative", name, class)
			}
		}
		if !found {
			t.Errorf("model-bearing stage %s is not in the flow", name)
		}
	}
	var negatives int
	for _, class := range CaptureIndex {
		if class == CaptureNegative {
			negatives++
		}
	}
	if negatives <= len(ModelBearingStages()) {
		t.Fatalf("%d negative-capturing stages against %d send-back gates: the capture index has collapsed into the injection index",
			negatives, len(ModelBearingStages()))
	}
}

// TestValidateAdvisoryPatternGate_RefusesAStageThatCannotSendWorkBack is
// MEM-020's rule and MEM-074's second half.
//
// A pattern indexed against a stage that sends nothing back is a control that
// silently does nothing, and catching it when the name is written is the whole
// point of doing it at settings time.
func TestValidateAdvisoryPatternGate_RefusesAStageThatCannotSendWorkBack(t *testing.T) {
	for _, gate := range ModelBearingStages() {
		if err := ValidateAdvisoryPatternGate(gate); err != nil {
			t.Errorf("send-back gate %s was refused: %v", gate, err)
		}
	}
	// A real stage that captures memory but cannot send work back is exactly
	// the case that must be refused: it proves the two indexes stay separate.
	if err := ValidateAdvisoryPatternGate("repetition"); err == nil {
		t.Fatal("a capture-only stage was accepted as an injection gate")
	}
	if err := ValidateAdvisoryPatternGate("not-a-stage-at-all"); err == nil {
		t.Fatal("an unknown stage name was accepted")
	}
	if err := ValidateAdvisoryPatternGate(""); err == nil {
		t.Fatal("an empty gate name was accepted")
	}
}
