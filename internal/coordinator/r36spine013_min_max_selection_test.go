package coordinator

import "testing"

// TestR36SPINE013_MinMaxSelectionReturnTieIsEquivalent proves the positive
// half of R36-SPINE-013: a return-based min selection --
//
//	func Min(a, b int) int {
//	    if a < b {
//	        return a
//	    }
//	    return b
//	}
//
// -- has exactly one mutation candidate (the `<`), and widening it to `<=`
// only changes which of the two equal operands is returned when a == b.
// That is a proven pure tie, so it must be mechanically classified
// equivalent rather than graded as a live defect the tests were expected to
// catch.
func TestR36SPINE013_MinMaxSelectionReturnTieIsEquivalent(t *testing.T) {
	worktree, base := newAttributionFixture(t, map[string]string{
		"go.mod": "module codeflux.test/r36spine013-min\n\ngo 1.26.0\n",
	})
	writeAttributionFile(t, worktree, "min.go", `package minmax
func Min(a, b int) int {
	if a < b {
		return a
	}
	return b
}
`, true)
	writeAttributionFile(t, worktree, "min_test.go", `package minmax
import "testing"
func TestMin(t *testing.T) {
	if Min(2, 5) != 2 {
		t.Fatal("wrong min")
	}
}
`, true)
	attribution := deriveChangeAttribution(t.Context(), worktree, base)
	if !attribution.Established {
		t.Fatal("attribution was not established")
	}

	candidates := discoverASTMutationCandidates(worktree, "min.go", attribution)
	if len(candidates) != 1 {
		t.Fatalf("discovered %d candidates, want exactly 1: %+v", len(candidates), candidates)
	}
	if candidates[0].EquivalentReason == "" {
		t.Fatalf("min-selection tie mutant was not classified equivalent: %+v", candidates[0])
	}

	outcome := (&AgentExecution{}).checkMutations(t.Context(), worktree, attribution)
	if !outcome.Skipped || outcome.Held {
		t.Fatalf("the proven-equivalent min-selection mutant was graded as a viable defect: %+v", outcome)
	}
	if got, _ := outcome.Evidence["mutations_equivalent_structural"].(int); got != 1 {
		t.Fatalf("equivalent mutation count = %d, want 1: %+v", got, outcome.Evidence)
	}
}

// TestR36SPINE013_ResourceLimitBoundaryMutationRemainsAHardObligation is the
// deliberate negative fixture the ticket requires alongside the positive
// one: a resource-limit check shaped similarly to the min-selection tie --
// same comparison, same "return something after an if" silhouette -- but
// returning an ERROR rather than one of the two compared operands. Widening
// `>` to `>=` genuinely changes behaviour at count == maxAllowed (a request
// exactly at the limit flips from admitted to rejected), so this must NOT be
// excused by equivalentMinMaxSelectionReturn or any other equivalence rule:
// it has to remain a live mutant, and with a test that never exercises the
// boundary, it must survive and cause the mutation gate to fail rather than
// being silently absorbed into the equivalent-mutant count.
func TestR36SPINE013_ResourceLimitBoundaryMutationRemainsAHardObligation(t *testing.T) {
	worktree, base := newAttributionFixture(t, map[string]string{
		"go.mod": "module codeflux.test/r36spine013-limit\n\ngo 1.26.0\n",
	})
	writeAttributionFile(t, worktree, "limit.go", `package limiter
import "errors"
func Admit(count, maxAllowed int) error {
	if count > maxAllowed {
		return errors.New("limit exceeded")
	}
	return nil
}
`, true)
	// Deliberately blind: never checks count == maxAllowed, so the mutant
	// (count >= maxAllowed) is not caught.
	writeAttributionFile(t, worktree, "limit_test.go", `package limiter
import "testing"
func TestAdmit(t *testing.T) {
	if err := Admit(5, 10); err != nil {
		t.Fatal("expected no error under the limit")
	}
}
`, true)
	attribution := deriveChangeAttribution(t.Context(), worktree, base)
	if !attribution.Established {
		t.Fatal("attribution was not established")
	}

	candidates := discoverASTMutationCandidates(worktree, "limit.go", attribution)
	if len(candidates) != 1 {
		t.Fatalf("discovered %d candidates, want exactly 1: %+v", len(candidates), candidates)
	}
	if candidates[0].EquivalentReason != "" {
		t.Fatalf("a resource-limit boundary mutation was wrongly excused as equivalent: %+v", candidates[0])
	}

	outcome := (&AgentExecution{}).checkMutations(t.Context(), worktree, attribution)
	if outcome.Held || outcome.Skipped {
		t.Fatalf("a surviving resource-limit mutant was not graded as a hard obligation: %+v", outcome)
	}
	if got, _ := outcome.Evidence["mutations_equivalent_structural"].(int); got != 0 {
		t.Fatalf("resource-limit mutant was excused as equivalent (count=%d), want 0: %+v", got, outcome.Evidence)
	}
	applied, _ := outcome.Evidence["mutations_applied"].(int)
	caught, _ := outcome.Evidence["mutations_caught"].(int)
	if applied != 1 || caught != 0 {
		t.Fatalf("applied=%d caught=%d, want applied=1 caught=0 (the blind test must not catch the boundary flip)", applied, caught)
	}
	survivors, _ := outcome.Evidence["survivors"].([]string)
	if len(survivors) != 1 {
		t.Fatalf("survivors = %v, want exactly 1 retained as a hard obligation", survivors)
	}
}
