package coordinator

import (
	"strings"
	"testing"
)

// --- PIPE-151bt: essential mode carries a blocked verification review ---
//
// Rungs 156 and 157 measured the cost of the alternative: a blocked
// verification review routes into the canonical repair epochs, candidates
// stage and never promote, the frontier freezes, and the cascade is traded
// for a parser monolith. Under essential refinement the findings are
// carried as advisories; strict mode still blocks.

func TestPIPE151bt_TheDemotionIsWiredAndScoped(t *testing.T) {
	source := readCoordinatorSource(t, "adaptive_planning_review.go")
	hook := strings.Index(source, `review.Status == "blocked" && refinementEssentialOnly() &&`)
	scope := strings.Index(source, "turn.Phase == planning.PhaseVerification")
	if hook < 0 || scope < 0 {
		t.Fatal("the essential-mode verification-review demotion is gone " +
			"(PIPE-151bt); a blocked verification review freezes the cascade " +
			"in the unpromotable repair epochs again")
	}
	if !strings.Contains(source, `review.Status = "cleared"`) ||
		!strings.Contains(source, "DemotedFindings: findings") {
		t.Fatal("the demotion must rewrite THE one review AND persist its " +
			"findings as typed rows (PIPE-151by); nil'ing them made 'carried " +
			"as advisories' prose beside 'hostile findings retained: 0'")
	}
	// The demotion must be LOUD: a coordinator-authored cleared review that
	// names the demotion, and a say() carrying the original report.
	for _, marker := range []string{
		`"essential-mode-demotion"`,
		"carried as essential-mode advisories",
		"Original blocked report: ",
	} {
		if !strings.Contains(source, marker) {
			t.Fatalf("the demotion lost its visibility marker %q — demotion "+
				"must never be silent", marker)
		}
	}
}
