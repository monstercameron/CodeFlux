package coordinator

import (
	"strings"
	"testing"
)

// PIPE-149v. Production ownership and verification traceability are distinct.
// A model-proposed obligation on a test unit is normalized away as an invalid
// second implementation owner, then the host attaches the complete verified
// obligation closure to the compiled test node.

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

func TestPIPE149v_TestUnitsReceiveHostVerifiedObligationClosure(t *testing.T) {
	source := executionSource(t)
	for _, want := range []string{"unit.ObligationIDs = nil", "VerifiedObligationIDs: verifiedObligations", "lists no required_tests"} {
		if !strings.Contains(source, want) {
			t.Fatalf("missing test-unit ownership/verification invariant %q", want)
		}
	}
}

func TestPIPE149v_OnlyMissingUnderivableTestsStillRefuse(t *testing.T) {
	source := executionSource(t)
	if strings.Contains(source, "if len(unit.ObligationIDs) != 0 {") {
		t.Fatal("model-supplied test ownership must be normalized, not treated as durable implementation authority")
	}
	if !strings.Contains(source, "if len(unit.RequiredTests) == 0 {") {
		t.Fatal("a test unit with no required tests must still refuse")
	}
}
