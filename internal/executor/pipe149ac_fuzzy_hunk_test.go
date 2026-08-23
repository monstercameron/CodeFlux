package executor

import "testing"

// PIPE-149ac. A context-carrying hunk whose only defect is retyped whitespace
// applies on a unique normalized match; ambiguity and real mismatches refuse.

func TestPIPE149ac_TrailingAndLeadingWhitespaceAreTolerated(t *testing.T) {
	content := "func a() {\n\tone()\n\ttwo()\n}\n"
	// The model retyped tabs as spaces and added a trailing space.
	before := "func a() {\n    one() \n    two()\n}\n"
	start, end, count := whitespaceTolerantSpan(content, before)
	if count != 1 {
		t.Fatalf("count = %d, want 1", count)
	}
	if content[start:end] != content {
		t.Fatalf("span = %q, want the whole block", content[start:end])
	}
}

func TestPIPE149ac_AmbiguityStillRefuses(t *testing.T) {
	content := "x()\ny()\n\nx()\ny()\n"
	before := "x()\ny()\n"
	if _, _, count := whitespaceTolerantSpan(content, before); count != 2 {
		t.Fatalf("count = %d, want 2 so the caller refuses", count)
	}
}

func TestPIPE149ac_ARealMismatchStillRefuses(t *testing.T) {
	content := "alpha()\nbeta()\n"
	before := "alpha()\ngamma()\n"
	if _, _, count := whitespaceTolerantSpan(content, before); count != 0 {
		t.Fatalf("count = %d, want 0: content differences are not whitespace", count)
	}
}

func TestPIPE149ac_CarriageReturnsAreNormalized(t *testing.T) {
	content := "one()\r\ntwo()\r\n"
	before := "one()\ntwo()\n"
	if _, _, count := whitespaceTolerantSpan(content, before); count != 1 {
		t.Fatalf("count = %d, want 1: CRLF against LF is whitespace", count)
	}
}
