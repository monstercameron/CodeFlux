package coordinator

import (
	"strings"
	"testing"
)

// PIPE-149w. Two sides that both ADDED the same element merge element by
// element; a genuine add/remove still refuses.
//
// Coordinator-derived nodes are named deterministically from the revision --
// applyModelVerificationPhase builds verification-acceptance-r<N> and
// verification-properties-r<N> on every patch -- so any two repair groups in
// one batch necessarily both contain them. Refusing the whole node discarded
// an integration over content the two sides mostly agreed on. Rung 151's
// 2026-08-22 pass 18 died on $/Nodes[verification-acceptance-r9].

func TestPIPE149w_TwoAdditionsThatAgreeMergeCleanly(t *testing.T) {
	left := map[string]any{"ID": "verification-acceptance-r9", "Strategy": "exact-acceptance", "Positive": true}
	right := map[string]any{"ID": "verification-acceptance-r9", "Strategy": "exact-acceptance", "Positive": true}
	merged, exists, err := mergePlanningPresence(nil, false, left, true, right, true, "$/Nodes[verification-acceptance-r9]")
	if err != nil {
		t.Fatalf("identical additions must merge: %v", err)
	}
	if !exists || merged == nil {
		t.Fatal("the merged element must be present")
	}
}

// Disagreement still conflicts, but at the leaf that differs rather than the
// whole node.
func TestPIPE149w_TwoAdditionsThatDisagreeConflictAtTheLeaf(t *testing.T) {
	left := map[string]any{"ID": "verification-acceptance-r9", "Strategy": "exact-acceptance", "Positive": true}
	right := map[string]any{"ID": "verification-acceptance-r9", "Strategy": "property-feasibility", "Positive": true}
	_, _, err := mergePlanningPresence(nil, false, left, true, right, true, "$/Nodes[verification-acceptance-r9]")
	if err == nil {
		t.Fatal("two additions that genuinely disagree must still conflict")
	}
	if !strings.Contains(err.Error(), "Strategy") {
		t.Fatalf("the conflict must name the leaf that differs, got %q", err)
	}
}

// Where the two additions agree on everything but one key, the agreeing keys
// must not be what fails.
func TestPIPE149w_AgreementIsNotWhatFails(t *testing.T) {
	left := map[string]any{"ID": "n", "Shared": "same", "Differs": "a"}
	right := map[string]any{"ID": "n", "Shared": "same", "Differs": "b"}
	_, _, err := mergePlanningPresence(nil, false, left, true, right, true, "$/Nodes[n]")
	if err == nil {
		t.Fatal("the differing key must conflict")
	}
	if strings.Contains(err.Error(), "Shared") {
		t.Fatalf("an agreed key must not be reported as the conflict, got %q", err)
	}
}

// A genuine add/remove -- one side has it, the other does not, and the base
// disagrees with both -- must still refuse.
func TestPIPE149w_AGenuineAddRemoveStillRefuses(t *testing.T) {
	base := map[string]any{"ID": "n", "Field": "base"}
	left := map[string]any{"ID": "n", "Field": "changed"}
	if _, _, err := mergePlanningPresence(base, true, left, true, nil, false, "$/Nodes[n]"); err == nil {
		t.Fatal("one side changing an element while the other removes it must refuse")
	}
}
