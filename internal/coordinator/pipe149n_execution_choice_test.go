package coordinator

import (
	"strings"
	"testing"
)

// PIPE-149n. Partial resolution of the implementation-choice set is accepted
// and stated; an inadmissible answer is dropped rather than refusing the whole
// decomposition.

func TestPIPE149n_TheSubjectStatesCompleteCoverage(t *testing.T) {
	subject := executionChoiceSubject(50, 50, nil)
	if !strings.Contains(subject, "50 of 50 resolved") {
		t.Fatalf("a complete decomposition must say so, got %q", subject)
	}
	if strings.Contains(subject, "left open") || strings.Contains(subject, "dropped") {
		t.Fatalf("a complete decomposition must report no shortfall, got %q", subject)
	}
}

// The rung-151 pass-7 case: 4 of 50, which used to refuse the whole thing.
func TestPIPE149n_TheSubjectStatesTheShortfall(t *testing.T) {
	subject := executionChoiceSubject(4, 50, nil)
	for _, want := range []string{"4 of 50 resolved", "46 left open"} {
		if !strings.Contains(subject, want) {
			t.Fatalf("the shortfall must be stated, %q missing from %q", want, subject)
		}
	}
}

func TestPIPE149n_DroppedAnswersAreNamed(t *testing.T) {
	subject := executionChoiceSubject(2, 10, []string{
		"unresolved-signup-terminator (invalid production/test ownership)",
		"unresolved-error-channel (invalid production/test ownership)",
	})
	if !strings.Contains(subject, "host dropped 2 inadmissible answer(s)") {
		t.Fatalf("the count of dropped answers must be stated, got %q", subject)
	}
	if !strings.Contains(subject, "unresolved-signup-terminator") {
		t.Fatalf("a dropped answer must be named, got %q", subject)
	}
}

// A pathological response must not produce an unbounded subject.
func TestPIPE149n_TheDroppedListIsBounded(t *testing.T) {
	many := make([]string, 0, 40)
	for index := 0; index < 40; index++ {
		many = append(many, "unresolved-"+strings.Repeat("x", 20))
	}
	subject := executionChoiceSubject(0, 40, many)
	if !strings.Contains(subject, "host dropped 40 inadmissible answer(s)") {
		t.Fatalf("the full count must survive truncation, got %q", subject)
	}
	if !strings.HasSuffix(subject, ", ...") {
		t.Fatalf("a truncated list must be marked as truncated, got %q", subject)
	}
	if strings.Count(subject, "unresolved-") > 3 {
		t.Fatalf("at most three dropped answers may be listed, got %q", subject)
	}
}

// The demotions must be exactly two, and the refusals they replaced must be
// gone from the source: leaving either in place would keep the stall.
func TestPIPE149n_TheTwoRefusalsAreGone(t *testing.T) {
	source := readCoordinatorSource(t, "adaptive_planning_execution.go")
	for _, gone := range []string{
		"execution decomposition covers %d of %d implementation choices",
		"execution choice %q has invalid production/test ownership",
	} {
		if strings.Contains(source, "Errorf(\""+gone) {
			t.Fatalf("the refusal %q is still raised; PIPE-149n replaces it with a drop", gone)
		}
	}
	// The ownership RULE itself must survive as the condition that drops.
	if !strings.Contains(source, "test.Role != planning.FileTestSource") {
		t.Fatal("the production/test ownership rule is gone entirely; " +
			"an answered choice must still bind real units with the right roles")
	}
}
