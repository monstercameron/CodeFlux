package coordinator

import (
	"slices"
	"testing"

	"codeflux.dev/codeflux/internal/planning"
)

// PIPE-148u. TestExecutionRequiresDirectionDiscriminatingReferenceTest was red
// since e06d13e because its hand-built vector set RawOutput.Value and left
// ExactOracle false, while executionRequiredTests binds a transcript only when
// ExactOracle is true. The ticket asked which side was wrong.
//
// The fixture was. planning.validInterfaceSpecification REFUSES a vector whose
// RawOutput has an empty channel, an empty value, or ExactOracle false, and the
// only constructor in the product sets all three. A value-only raw output
// therefore cannot reach any frontier the system would store — only a struct
// literal can carry that shape.
//
// These tests exist so that decision does not get quietly reversed the next
// time the same symptom appears. Relaxing the guard would make
// executionRequiredTests derive a required test from a shape nothing can
// produce, which is how a check comes to pass while establishing nothing.

func TestPIPE148uExactOracleIsWhatBindsARequiredTest(t *testing.T) {
	vector := func(exact bool) planning.InterfaceAcceptanceVector {
		return planning.InterfaceAcceptanceVector{
			RawInput:  &planning.InterfaceAcceptanceRawInput{Value: "4\n"},
			RawOutput: &planning.InterfaceAcceptanceRawOutput{Channel: "stdout", Value: "8", Bytes: "8", Terminator: "none", ExactOracle: exact},
		}
	}
	frontier := func(exact bool) planning.Graph {
		return planning.Graph{Nodes: []planning.Node{{
			State:     planning.NodeAccepted,
			Interface: &planning.InterfaceSpecification{AcceptanceVectors: []planning.InterfaceAcceptanceVector{vector(exact)}},
		}}}
	}

	const expected = "stdin \"4\\n\" must produce stdout \"8\""

	bound := executionRequiredTests(frontier(true))
	if !slices.Contains(bound, expected) {
		t.Fatalf("an exact-oracle vector bound no required test: %v", bound)
	}

	unbound := executionRequiredTests(frontier(false))
	if slices.Contains(unbound, expected) {
		t.Fatalf("a vector that is not an exact oracle bound a required test anyway: %v; "+
			"the guard was relaxed, so execution now owes a transcript derived from a "+
			"shape planning refuses to store", unbound)
	}
	if len(unbound) != 0 {
		t.Fatalf("required tests = %v, want none: the only vector present is not an "+
			"exact oracle", unbound)
	}
}

func TestPIPE148uTheOnlyProducerAlwaysSealsAnExactOracle(t *testing.T) {
	// The other half of the decision: "sealed frontiers always carry
	// ExactOracle" is only true if the thing that builds them always sets it.
	// If this ever stops holding, the fixture correction above stops being the
	// right call and the guard has to be revisited rather than the fixture.
	answer := interfaceAnswer{
		ID:      "if-cli",
		Kind:    "cli",
		Inputs:  []interfaceInputAnswer{{ID: "in-count", Transport: "stdin", Domain: "integer"}},
		Outputs: []interfaceOutputAnswer{{ID: "out-time", Channel: "stdout", Domain: "integer"}},
		Grammars: []interfaceGrammarAnswer{{ID: "grammar", Segments: []interfaceGrammarSegmentAnswer{{
			ID: "segment-count", Order: 0, Cardinality: "required-one", OccurrencePolicy: "exactly-one",
			RecordDelimiter: "line", FieldDelimiter: "none", Packing: "fields-once", Termination: "fixed",
			InputIDs: []string{"in-count"},
		}}}},
	}
	candidate, ok := acceptanceCandidate(acceptanceExample{Stdin: "4\n", Expected: "8"}, answer)
	if !ok {
		t.Fatal("the acceptance example was refused, so this test would prove nothing")
	}
	if candidate.RawOutput == nil {
		t.Fatal("the produced vector carries no raw output at all")
	}
	if !candidate.RawOutput.ExactOracle || candidate.RawOutput.Channel == "" || candidate.RawOutput.Value == "" {
		t.Fatalf("the produced raw output is not a sealed exact oracle: %+v; "+
			"executionRequiredTests' guard and PIPE-148u's fixture correction both "+
			"rest on this holding", candidate.RawOutput)
	}
}
