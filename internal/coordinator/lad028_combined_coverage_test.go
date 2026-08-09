package coordinator

import "testing"

func TestLAD028_ExistingDebtDoesNotSuppressCoverage(t *testing.T) {
	if !coverageRefinementAvailable(true, 0) {
		t.Fatal("coverage must join a deterministic refinement batch that already has debt")
	}
}

func TestLAD028_CoverageRefinementRemainsBounded(t *testing.T) {
	if coverageRefinementAvailable(false, coverageRoundBackstop) {
		t.Fatal("coverage must stop at its round backstop")
	}
}
