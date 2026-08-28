package coordinator

import "testing"

func TestRung50CountedPatternBlockCompilesToSentinelBoundaryAndChecksCount(t *testing.T) {
	requirement := "reads a count N, then N patterns one per line, then a line holding a single question mark, then one line of text"
	answer := interfacePhaseAnswer{Interfaces: []interfaceAnswer{{
		ID: "if-command", Kind: "cli",
		Inputs: []interfaceInputAnswer{
			{ID: "in-count", Name: "pattern count", Transport: "stdin", Domain: "integer", Cardinality: "required-one", Evidence: []string{"a count N"}},
			{ID: "in-pattern", Name: "pattern", Transport: "stdin", Domain: "opaque-string", Cardinality: "variadic", Evidence: []string{"N patterns one per line"}},
			{ID: "in-sentinel", Name: "question mark", Transport: "stdin", Domain: "opaque-string", Cardinality: "required-one", Literal: "?", Evidence: []string{"a single question mark"}},
			{ID: "in-text", Name: "text", Transport: "stdin", Domain: "opaque-string", Cardinality: "required-one", Evidence: []string{"one line of text"}},
		},
		Grammars: []interfaceGrammarAnswer{{ID: "grammar-stdin", Transport: "stdin", Framing: "ordered-records", LineEndingPolicy: "unspecified", FinalTerminatorPolicy: "unspecified", Evidence: []string{requirement}, Segments: []interfaceGrammarSegmentAnswer{
			{ID: "segment-count", Order: 0, Cardinality: "required-one", OccurrencePolicy: "exactly-one", Packing: "fields-once", InputIDs: []string{"in-count"}, FieldDelimiter: "none", RecordDelimiter: "line", Termination: "fixed", Evidence: []string{requirement}},
			{ID: "segment-patterns", Order: 1, Cardinality: "variadic", OccurrencePolicy: "unspecified", Packing: "fields-once", InputIDs: []string{"in-pattern"}, FieldDelimiter: "none", RecordDelimiter: "line", Termination: "unspecified", TerminatorInputID: "in-sentinel", Evidence: []string{"N patterns one per line"}},
			{ID: "segment-sentinel", Order: 2, Cardinality: "required-one", OccurrencePolicy: "exactly-one", Packing: "fields-once", InputIDs: []string{"in-sentinel"}, FieldDelimiter: "none", RecordDelimiter: "line", Termination: "fixed", Evidence: []string{"a line holding a single question mark"}},
			{ID: "segment-text", Order: 3, Cardinality: "required-one", OccurrencePolicy: "exactly-one", Packing: "fields-once", InputIDs: []string{"in-text"}, FieldDelimiter: "none", RecordDelimiter: "line", Termination: "fixed", Evidence: []string{"one line of text"}},
		}}},
	}}}
	normalized := normalizeInterfaceUncertainty(requirement, answer)
	patterns := normalized.Interfaces[0].Grammars[0].Segments[1]
	if patterns.Cardinality != "repeated" || patterns.Termination != "before-literal-input" || patterns.TerminatorInputID != "in-sentinel" || patterns.OccurrencePolicy != "counted-by-input" || patterns.CountInputID != "in-count" {
		t.Fatalf("counted pattern block was not normalized: %#v", patterns)
	}
	for _, unresolved := range normalized.Interfaces[0].Unresolved {
		if unresolved.ScopeID == patterns.ID && unresolved.PolicyKind == "occurrence" {
			t.Fatalf("a requirement-bound count must not survive as an implementation choice: %#v", unresolved)
		}
	}
	if _, err := parseStdinAcceptance("3\nhe\nshe\nhis\n?\nushers\n", normalized.Interfaces[0]); err != nil {
		t.Fatalf("valid Rung 50 acceptance did not parse: %v", err)
	}
	if _, err := parseStdinAcceptance("2\nhe\nshe\nhis\n?\nushers\n", normalized.Interfaces[0]); err == nil {
		t.Fatal("count/pattern mismatch was accepted")
	}
}
