package coordinator

import "testing"

func TestLAD036_UnchangedCoverageDebtStopsAtBackstop(t *testing.T) {
	debt := []string{"account.go:19", "main.go:8"}
	fingerprint := coverageDebtFingerprint(debt)
	if coverageRefinementAvailableForDebt(
		coverageRoundBackstop, fingerprint, debt,
	) {
		t.Fatal("an unchanged uncovered-line set must stop at its backstop")
	}
}

func TestLAD036_ChangedCoverageDebtGetsABoundedRepairOpportunity(t *testing.T) {
	previous := coverageDebtFingerprint([]string{"main.go:8", "main.go:9"})
	for _, debt := range [][]string{
		{"main.go:8"},
		{"main.go:8", "main.go:14"},
	} {
		if !coverageRefinementAvailableForDebt(
			coverageRoundBackstop, previous, debt,
		) {
			t.Fatalf("changed debt %v must receive a repair opportunity", debt)
		}
	}
}

func TestLAD036_CoverageDebtFingerprintIsASet(t *testing.T) {
	first := coverageDebtFingerprint([]string{
		"main.go:9", "account.go:19", "main.go:9",
	})
	second := coverageDebtFingerprint([]string{
		"account.go:19", "main.go:9",
	})
	if first != second {
		t.Fatalf("fingerprints differ for the same set: %q != %q", first, second)
	}
}
