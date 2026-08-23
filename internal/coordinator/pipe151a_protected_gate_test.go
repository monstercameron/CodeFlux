package coordinator

import (
	"os"
	"strings"
	"testing"

	"codeflux.dev/codeflux/internal/pipeline"
)

// PIPE-151a: the rung-151 audit found a risk=protected task whose protected
// stages were almost entirely not-implemented, with nothing between that
// state and automatic acceptance. These tests pin the shape of the gate.

func TestPIPE151a_ProtectedProfileStagesAreTheAppendedAssuranceStages(t *testing.T) {
	stages := protectedProfileStages()
	if len(stages) == 0 {
		t.Fatal("no protected-profile stages enumerated; the gate would " +
			"always pass and PIPE-151a would be decorative")
	}
	names := map[string]bool{}
	for _, stage := range stages {
		if stage.Number < protectedProfileFloor {
			t.Fatalf("stage %d (%s) is below the protected floor %d",
				stage.Number, stage.Name, protectedProfileFloor)
		}
		names[stage.Name] = true
	}
	// The audit's P0 rows must be inside the enumerated set: a floor that
	// silently excluded the threat model or security verification would
	// re-open the exact hole being closed.
	for _, required := range []string{
		"threat-model", "concurrency-model", "concurrency-verification",
		"security-verification", "independent-review",
	} {
		if !names[required] {
			t.Fatalf("protected stage %q is not enumerated by the gate", required)
		}
	}
}

// TestPIPE151a_TheStrictPathBlocksBeforeTheDeliveryDecision walks the source
// the way the ordering meta-tests do: for a protected task, the gap ruling
// must sit before reviewableWorkDeliveryDecision in the clean-and-verified
// branch, and the strict path must leave the switch without setting
// automatic acceptance.
func TestPIPE151a_TheStrictPathBlocksBeforeTheDeliveryDecision(t *testing.T) {
	source, err := os.ReadFile("agent_execution.go")
	if err != nil {
		t.Fatal(err)
	}
	body := string(source)
	gate := strings.Index(body, "execution.protectedProfileGap(")
	decision := strings.Index(body, "acceptance, delivery := reviewableWorkDeliveryDecision(")
	if gate < 0 {
		t.Fatal("the protected-profile gate is gone from the acceptance branch")
	}
	if decision < 0 {
		t.Fatal("the delivery decision could not be found; if it moved, move " +
			"this meta-test's anchor with it")
	}
	if gate > decision {
		t.Fatalf("the protected gate (offset %d) sits after the delivery "+
			"decision (offset %d): a protected task with no protected "+
			"assurance is again eligible for automatic acceptance", gate, decision)
	}
}

func TestPIPE151a_TheProtectedFloorIsTheFirstAppendedStage(t *testing.T) {
	if protectedProfileFloor != pipeline.StageDifficultyRating {
		t.Fatalf("protected floor moved to %d; the audit's 42-65 range "+
			"starts at difficulty-rating", protectedProfileFloor)
	}
}
