package coordinator

// PIPE-174k: whole-document stream framing is structural, not prose.
//
// The first live rung-5 cascade (2026-08-27) was rejected five straight
// times on its interface phase: for a read-one-JSON-document requirement,
// "eof" is the only truthful record delimiter, and the literal-grounding
// rule demanded the requirement text spell it. These pin the narrow ground:
// the grammar's ONLY segment, occurring exactly once, consuming stdin-only
// inputs, may declare "eof" without prose; every other shape keeps the
// grounding demand.

import (
	"strings"
	"testing"
)

func wholeDocumentAnswer(recordDelimiter, occurrence, transport string, extraSegment bool) interfacePhaseAnswer {
	segment := interfaceGrammarSegmentAnswer{
		ID: "segment-json-document", Order: 0, Cardinality: "required-one",
		OccurrencePolicy: occurrence, InputIDs: []string{"in-doc"},
		FieldDelimiter: "unspecified", RecordDelimiter: recordDelimiter,
		Termination: "", Evidence: []string{"reads a JSON array from standard input"},
	}
	segments := []interfaceGrammarSegmentAnswer{segment}
	if extraSegment {
		second := segment
		second.ID, second.Order = "segment-second", 1
		segments = append(segments, second)
	}
	return interfacePhaseAnswer{Interfaces: []interfaceAnswer{{
		ID: "if-doc", Kind: "cli",
		Inputs: []interfaceInputAnswer{{
			ID: "in-doc", Name: "document", Transport: transport,
			Cardinality: "required-one", Domain: "string",
			MissingPolicy: "unspecified", MalformedPolicy: "unspecified",
			Evidence: []string{"reads a JSON array from standard input"},
		}},
		Outputs: []interfaceOutputAnswer{{
			ID: "out-report", Channel: "stdout",
			Evidence: []string{"Print one line per distinct name"},
		}},
		Grammars: []interfaceGrammarAnswer{{
			ID: "grammar-doc", Transport: "stdin",
			Segments: segments,
			Evidence: []string{"reads a JSON array from standard input"},
		}},
	}}}
}

const wholeDocumentRequirement = "Write a command-line program that reads a " +
	"JSON array from standard input where each element is an object. Print " +
	"one line per distinct name. Print nothing else."

func TestPIPE174kSoleStdinDocumentSegmentGroundsEOFStructurally(t *testing.T) {
	answer := wholeDocumentAnswer("eof", "exactly-one", "stdin", false)
	_, err := validateInterfaceEvidenceWithAnnotations(wholeDocumentRequirement, answer)
	if err != nil && strings.Contains(err.Error(), "invents record delimiter") {
		t.Fatalf("the determined whole-document framing was refused as invention: %v", err)
	}
}

func TestPIPE174kTheGroundingDemandSurvivesForEveryOtherShape(t *testing.T) {
	// The argv variant cleanly reaches the delimiter rule; the other two
	// shapes trip adjacent vocabulary first, which is fine -- the property
	// owed here is that none of them is ADMITTED.
	if _, err := validateInterfaceEvidenceWithAnnotations(wholeDocumentRequirement,
		wholeDocumentAnswer("eof", "exactly-one", "argv", false)); err == nil ||
		!strings.Contains(err.Error(), "invents record delimiter") {
		t.Errorf("argv, not stream: an ungrounded eof survived the delimiter rule: %v", err)
	}
	for name, answer := range map[string]interfacePhaseAnswer{
		"two segments": wholeDocumentAnswer("eof", "exactly-one", "stdin", true),
		"repeatable":   wholeDocumentAnswer("eof", "one-or-more", "stdin", false),
	} {
		if _, err := validateInterfaceEvidenceWithAnnotations(wholeDocumentRequirement, answer); err == nil {
			t.Errorf("%s: an ungrounded eof shape was admitted", name)
		}
	}
}
