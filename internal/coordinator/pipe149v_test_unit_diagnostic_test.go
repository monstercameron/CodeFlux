package coordinator

import (
	"strings"
	"testing"
)

// PIPE-149v. The test-unit rule refuses exactly as before; it now says WHICH
// half failed, because one message for two defects is a message a model cannot
// act on. Rung 151's 2026-08-22 pass 17 rejected the same unit four times with
// byte-identical text.

func executionSource(t *testing.T) string {
	t.Helper()
	return readCoordinatorSource(t, "adaptive_planning_execution.go")
}

func TestPIPE149v_TheConflatedMessageIsGone(t *testing.T) {
	if strings.Contains(executionSource(t), "must own tests and no implementation obligations") {
		t.Fatal("the single conflated diagnostic is still raised, so a response cannot tell " +
			"which half of the rule it violated")
	}
}

func TestPIPE149v_EachHalfHasItsOwnDiagnostic(t *testing.T) {
	source := executionSource(t)
	for _, want := range []string{
		"owns implementation obligation(s)",
		"lists no required_tests",
	} {
		if !strings.Contains(source, want) {
			t.Fatalf("missing the distinct diagnostic %q", want)
		}
	}
	// The obligations message must name them, or it is no more actionable than
	// the one it replaced.
	if !strings.Contains(source, "unit.ObligationIDs)") {
		t.Fatal("the obligations diagnostic must name the offending obligations")
	}
}

// The rule itself must still refuse both cases.
func TestPIPE149v_BothConditionsStillRefuse(t *testing.T) {
	source := executionSource(t)
	if !strings.Contains(source, "if len(unit.ObligationIDs) != 0 {") {
		t.Fatal("a test unit carrying obligations must still refuse")
	}
	if !strings.Contains(source, "if len(unit.RequiredTests) == 0 {") {
		t.Fatal("a test unit with no required tests must still refuse")
	}
}
