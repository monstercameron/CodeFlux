package coordinator

import (
	"encoding/json"
	"strings"
	"testing"

	"codeflux.dev/codeflux/internal/planning"
)

// PIPE-147c. Demoting a gate is only honest if its enforcement moves to hostile
// review. These tests hold both halves of that claim: the host really stops
// refusing, and a review that catches the same defect really blocks.
//
// The failure this guards against is the attractive one: delete the refusal,
// call the run faster, and discover later that nothing was checking. So the
// adversarial fixture below carries a literal the requirement never mentions --
// exactly the input the demoted gate used to reject -- and follows it all the
// way to a blocking verdict.

// literalSentinel is the token both fixtures below declare.
//
// The same literal is used for the fabricated and the grounded case, and only
// the requirement differs. That is what makes the pair discriminating: a
// literal that could never be grounded under any requirement -- "###", which
// the punctuation grammar has no vocabulary for -- would make the annotation
// look correct while proving nothing about grounding.
const literalSentinel = "END"

// fabricatedLiteralCandidate is a candidate whose stdin sentinel is invented.
// The requirement never says END; a program built on this waits for a token the
// user never agreed to send, and hangs.
func fabricatedLiteralCandidate() (string, interfacePhaseAnswer) {
	requirement := "Read the commands from standard input and print the total on one line."
	return requirement, literalCandidate("Read the commands from standard input")
}

// groundedLiteralCandidate declares the same sentinel against a requirement
// that states it.
func groundedLiteralCandidate() (string, interfacePhaseAnswer) {
	requirement := "Read the commands from standard input until a line containing END, then print the total on one line."
	return requirement, literalCandidate("until a line containing END")
}

func literalCandidate(evidence string) interfacePhaseAnswer {
	return interfacePhaseAnswer{Interfaces: []interfaceAnswer{{
		ID:   "if-cli",
		Kind: "cli",
		Inputs: []interfaceInputAnswer{{
			ID: "in-separator", Name: "separator", Transport: "stdin", Position: -1,
			Cardinality: "required-one", Domain: "literal", Literal: literalSentinel,
			MissingPolicy: "unspecified", MalformedPolicy: "unspecified",
			Evidence: []string{evidence},
		}},
		Outputs: []interfaceOutputAnswer{{
			ID: "out-total", Channel: "stdout", Domain: "integer",
			Cardinality: "required-one", Framing: "one line", TerminatorPolicy: "unspecified",
			Evidence: []string{"print the total on one line"},
		}},
	}}}
}

// TestPIPE147c_TheHostStopsRefusingAFabricatedLiteral is the demotion itself.
// The candidate is admitted, and the objection survives as an annotation rather
// than as a refusal that costs a provider turn.
func TestPIPE147c_TheHostStopsRefusingAFabricatedLiteral(t *testing.T) {
	requirement, answer := fabricatedLiteralCandidate()

	annotations, err := validateInterfaceEvidenceWithAnnotations(requirement, answer)
	if err != nil {
		t.Fatalf("the demoted gate still refuses: %v", err)
	}
	found := false
	for _, annotation := range annotations {
		if annotation.Gate == "literal-grounding" && annotation.TargetID == "in-separator" {
			if annotation.Class != interfaceGateAdvisoryAnnotate {
				t.Fatalf("literal-grounding annotation carries class %q", annotation.Class)
			}
			found = true
		}
	}
	if !found {
		t.Fatalf("the fabricated literal left no annotation at all: %v", annotations)
	}
}

// TestPIPE147c_TheReviewerIsToldTheDemotedGatesAreTheirs is the other half. A
// demotion nobody was told about is a deletion.
func TestPIPE147c_TheReviewerIsToldTheDemotedGatesAreTheirs(t *testing.T) {
	instruction := planningReviewInstruction(planning.PhaseInterface, `{"type":"object"}`)
	for _, required := range []string{
		"WHAT THE HOST NO LONGER REFUSES, AND YOU NOW OWN",
		"UNGROUNDED LITERALS",
		"A literal the requirement never names is fabricated",
		"INVENTED BYTE-LEVEL POLICY",
		"Asserting one without authority is a defect and is yours to reject",
	} {
		if !strings.Contains(instruction, required) {
			t.Fatalf("the reviewer was not given the demoted gates: missing %q", required)
		}
	}

	// And the direction is kept straight. Without this the clause reintroduces
	// the rung-151 failure it is written to avoid: a reviewer that DEMANDS a
	// byte policy blocks work no repair can unblock.
	for _, required := range []string{
		"KEEP THE DIRECTION STRAIGHT",
		"DEMANDING one the requirement never stated is NOT a finding",
		`"One line" does not specify a byte terminator`,
		"Do not confirm a finding whose requested repair would violate it",
	} {
		if !strings.Contains(instruction, required) {
			t.Fatalf("the demotion clause lost its guard against the opposite error: missing %q", required)
		}
	}
}

// TestPIPE148y_EveryCascadeReviewerOwnsTheDemotedGates is the coverage check
// PIPE-147c's demotion owes. Only the interface schema has literal and
// terminator-policy fields, but any phase's candidate can assert a fabricated
// token or an invented byte policy in its own text, so every cascade reviewer
// receives the clause -- with the direction guard intact everywhere. Depth and
// intent are routing turns, not candidate frontiers, and get none.
func TestPIPE148y_EveryCascadeReviewerOwnsTheDemotedGates(t *testing.T) {
	cascade := []planning.PhaseKind{
		planning.PhaseInterface,
		planning.PhaseSemantics,
		planning.PhaseArchitecture,
		planning.PhaseBehavior,
		planning.PhaseVerification,
		planning.PhaseExecution,
	}
	for _, phase := range cascade {
		instruction := planningReviewInstruction(phase, `{"type":"object"}`)
		for _, required := range []string{
			"WHAT THE HOST NO LONGER REFUSES, AND YOU NOW OWN",
			"UNGROUNDED LITERALS",
			"A literal the requirement never names is fabricated",
			"INVENTED BYTE-LEVEL POLICY",
			"Asserting one without authority is a defect and is yours to reject",
			"KEEP THE DIRECTION STRAIGHT",
			"DEMANDING one the requirement never stated is NOT a finding",
		} {
			if !strings.Contains(instruction, required) {
				t.Fatalf("%s reviewer was not given the demoted gates: missing %q", phase, required)
			}
		}
	}
	for _, phase := range []planning.PhaseKind{planning.PhaseDepth, planning.PhaseIntent} {
		if scope := planningReviewDemotedGateScope(phase); scope != "" {
			t.Fatalf("%s turn was given candidate-gate scope: %q", phase, scope)
		}
	}
}

// TestPIPE148y_TheLaterPhaseClauseSpeaksToCandidateTextNotInterfaceFields keeps
// the generalised wording honest: it must not promise findings against fields
// those phases do not have.
func TestPIPE148y_TheLaterPhaseClauseSpeaksToCandidateTextNotInterfaceFields(t *testing.T) {
	scope := planningReviewDemotedGateScope(planning.PhaseBehavior)
	if strings.Contains(scope, "An input may declare") {
		t.Fatal("the later-phase clause still speaks in interface-field vocabulary")
	}
	for _, phase := range []planning.PhaseKind{
		planning.PhaseSemantics, planning.PhaseArchitecture,
		planning.PhaseBehavior, planning.PhaseVerification, planning.PhaseExecution,
	} {
		scope := planningReviewDemotedGateScope(phase)
		if !strings.Contains(scope, string(phase)+" candidate") {
			t.Fatalf("the %s clause does not name its own phase: %q", phase, scope)
		}
	}
}

// TestPIPE148y_AFabricatedLiteralReachesAConfirmedBlockingFindingAtEveryPhase
// is the ticket's adversarial half: the enforcement moved rather than vanished
// AT EACH PHASE THAT ADMITS THE DEFECT. The review decode path is shared, so a
// reviewer naming a fabricated literal with a concrete counterexample must
// block identically no matter which frontier it was reviewing.
func TestPIPE148y_AFabricatedLiteralReachesAConfirmedBlockingFindingAtEveryPhase(t *testing.T) {
	reply, err := json.Marshal(map[string]any{
		"verdict": "blocked",
		"report":  "The candidate asserts the sentinel END; the requirement never states it.",
		"findings": []map[string]any{{
			"id":             "LIT-1",
			"severity":       "blocker",
			"disposition":    "confirmed",
			"artifact_span":  "the asserted END sentinel",
			"invariant":      "every literal token a candidate asserts appears in the requirement text",
			"counterexample": "a user following only the stated requirement never sends END, so the program waits forever",
			"regression":     "reject a literal that no exact requirement fragment names",
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, phase := range []planning.PhaseKind{
		planning.PhaseInterface,
		planning.PhaseSemantics,
		planning.PhaseArchitecture,
		planning.PhaseBehavior,
		planning.PhaseVerification,
		planning.PhaseExecution,
	} {
		decoded, decodeErr := decodePlanningReviewAnswer(string(reply))
		if decodeErr != nil {
			t.Fatalf("%s: decode review: %v", phase, decodeErr)
		}
		if decoded.Verdict != "blocked" || len(decoded.Findings) != 1 ||
			decoded.Findings[0].Disposition != "confirmed" || decoded.Findings[0].Severity != "blocker" {
			t.Fatalf("%s: a confirmed fabricated-literal finding did not block: %#v", phase, decoded)
		}
	}
}

// TestPIPE147c_AFabricatedLiteralStillReachesAConfirmedBlockingFinding is the
// ticket's own verification: the enforcement moved rather than vanished.
//
// It drives the reviewer's decode path, which is where a finding becomes a
// verdict. A review naming the fabricated literal, with a real counterexample,
// must come back blocking -- the same outcome the deleted refusal used to
// produce, now reached by the enforcement that the retained runs show actually
// finds defects.
func TestPIPE147c_AFabricatedLiteralStillReachesAConfirmedBlockingFinding(t *testing.T) {
	requirement, answer := fabricatedLiteralCandidate()
	if _, err := validateInterfaceEvidenceWithAnnotations(requirement, answer); err != nil {
		t.Fatalf("the fixture no longer exercises the demoted path: %v", err)
	}

	reply, err := json.Marshal(map[string]any{
		"verdict": "blocked",
		"report":  "The stdin separator is invented.",
		"findings": []map[string]any{{
			"id":             "IF-LITERAL-1",
			"severity":       "blocker",
			"disposition":    "confirmed",
			"artifact_span":  "in-separator.literal = " + literalSentinel,
			"invariant":      "every declared literal token appears in the requirement text",
			"counterexample": "stdin holding two add commands and then end-of-input never contains END, so the program blocks forever",
			"regression":     "reject a literal that no exact requirement fragment names",
		}},
	})
	if err != nil {
		t.Fatal(err)
	}

	decoded, decodeErr := decodePlanningReviewAnswer(string(reply))
	if decodeErr != nil {
		t.Fatalf("decode review: %v", decodeErr)
	}
	if decoded.Verdict != "blocked" {
		t.Fatalf("verdict = %q, want blocked; the demoted gate's enforcement did not move", decoded.Verdict)
	}
	if len(decoded.Findings) != 1 {
		t.Fatalf("findings = %d, want the confirmed literal blocker: %#v", len(decoded.Findings), decoded.Findings)
	}
	finding := decoded.Findings[0]
	if !strings.Contains(finding.ArtifactSpan, literalSentinel) {
		t.Fatalf("the surviving finding does not name the fabricated literal: %#v", finding)
	}
	if finding.Disposition != "confirmed" || finding.Severity != "blocker" {
		t.Fatalf("the finding was downgraded on the way through: %#v", finding)
	}
}

// TestPIPE147c_AReviewWithoutACounterexampleStillDoesNotBlock keeps the
// demotion from becoming a licence. Moving enforcement to review does not lower
// review's own bar: a reviewer that asserts the literal is wrong without
// demonstrating it is still not a finding, and the frontier still clears.
func TestPIPE147c_AReviewWithoutACounterexampleStillDoesNotBlock(t *testing.T) {
	reply, err := json.Marshal(map[string]any{
		"verdict": "blocked",
		"report":  "The separator looks suspicious.",
		"findings": []map[string]any{{
			"id":            "IF-LITERAL-2",
			"severity":      "blocker",
			"disposition":   "confirmed",
			"artifact_span": "in-separator.literal",
			"invariant":     "literals must be grounded",
			// No counterexample and no regression.
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	decoded, decodeErr := decodePlanningReviewAnswer(string(reply))
	if decodeErr != nil {
		t.Fatalf("decode review: %v", decodeErr)
	}
	if decoded.Verdict != "cleared" {
		t.Fatalf("verdict = %q; an unevidenced assertion blocked the frontier", decoded.Verdict)
	}
	if len(decoded.Findings) != 0 {
		t.Fatalf("an unevidenced finding was retained: %#v", decoded.Findings)
	}
}

// TestPIPE147c_AGroundedLiteralIsNotAnnotatedAtAll. The demotion must not turn
// every literal into noise: a reviewer handed an annotation for a literal the
// requirement does state would learn to ignore the class.
func TestPIPE147c_AGroundedLiteralIsNotAnnotatedAtAll(t *testing.T) {
	requirement, answer := groundedLiteralCandidate()

	annotations, err := validateInterfaceEvidenceWithAnnotations(requirement, answer)
	if err != nil {
		t.Fatalf("a grounded literal was refused: %v", err)
	}
	for _, annotation := range annotations {
		if annotation.Gate == "literal-grounding" {
			t.Fatalf("a grounded literal was annotated anyway: %#v", annotation)
		}
	}
}
