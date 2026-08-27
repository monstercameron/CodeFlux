package coordinator

import (
	"strings"
	"testing"
)

// PIPE-163a, stage 11 (atom-verification). These pin what
// checkAtomVerification is entitled to claim: that a unit's own named tests
// ran and passed. The two failures below are opposite halves of one weakness
// — the first reports an examined population as an absent one, the second
// reports a unit as proven by a test that never executed.
//
// The fixtures write into main.go because testedNamesFixture seeds a
// committed package-main root; a second package name in the same directory
// would fail the build for reasons that have nothing to do with the gate.

// TestPIPE163a_AtomVerificationSkipNamesWhyNothingWasVerified is the
// misattributed skip.
//
// verifyEachUnit drops a private helper that owes no direct test and has
// none, so a run whose atoms are all implementation helpers produces no
// verdicts at all — and the stage then recorded "the run produced no atom to
// verify" about a run that produced two. StageAtoms counts those same atoms
// and reports them, so the two stages describe one source in contradictory
// terms, which is the contradiction verifyEachUnit's discarded-evidence fix
// was written to remove from the other direction.
//
// It is also a bare runtime skip, and the evidence bundle fails a hard gate
// closed on one of those (rung 145). A skip whose population is mechanically
// established as empty carries typed authority and is accepted.
func TestPIPE163a_AtomVerificationSkipNamesWhyNothingWasVerified(t *testing.T) {
	worktree := testedNamesFixture(t, map[string]string{
		"main.go": "package main\n\nimport \"fmt\"\n\n" +
			"func total(amounts []int) int {\n\tsum := 0\n" +
			"\tfor _, amount := range amounts {\n\t\tsum += amount\n\t}\n" +
			"\treturn sum\n}\n\n" +
			"func label(count int) string {\n\treturn fmt.Sprint(count)\n}\n\n" +
			"func report() string {\n\treturn label(total([]int{1, 2}))\n}\n\n" +
			"func main() {\n\tfmt.Println(report())\n}\n",
	})

	outcome := checkAtomVerification(t.Context(), worktree)
	if !outcome.Skipped {
		t.Fatalf("no atom owes or holds a direct test here, so nothing was "+
			"verified: %+v", outcome)
	}
	if strings.Contains(outcome.Detail, "produced no atom") {
		t.Errorf("the run produced two atoms; a skip that denies they exist "+
			"contradicts the atoms stage over the same source: %q",
			outcome.Detail)
	}
	if outcome.Evidence["skip_authority"] != "mechanically-established-empty-population" {
		t.Errorf("a hard gate's skip must carry the typed empty-population "+
			"authority the evidence bundle accepts: %+v", outcome.Evidence)
	}
	if examined, _ := outcome.Evidence["atoms_examined"].(int); examined != 2 {
		t.Errorf("atoms_examined = %v, want the 2 atoms that were read: %+v",
			examined, outcome.Evidence)
	}
}

// TestPIPE163a_AtomVerificationDoesNotProveAUnitByATestThatNeverRan is the
// false pass.
//
// runNamedTests reports a unit proven whenever `go test -run` exits zero, and
// `go test` exits zero when its pattern matches nothing at all. The named
// tests are found by parsing the produced files; the Go build then filters
// those files again, and a test excluded by a build constraint is present to
// the first and absent to the second. The stage recorded "1 test(s) pass:
// TestDouble" for a test the toolchain never compiled — the stage's entire
// claim, asserted from an exit code that means the opposite.
//
// checkFuzzing already draws this distinction for its own runner: a fuzzer
// that could not run has found nothing, and saying it did sends a run looking
// for a defect nobody reported. This is the same rule at the same boundary.
func TestPIPE163a_AtomVerificationDoesNotProveAUnitByATestThatNeverRan(t *testing.T) {
	worktree := testedNamesFixture(t, map[string]string{
		"main.go": "package main\n\nimport \"fmt\"\n\n" +
			"// Double returns twice value.\n" +
			"func Double(value int) int {\n\treturn value * 2\n}\n\n" +
			"func main() {\n\tfmt.Println(Double(2))\n}\n",
		"main_test.go": "//go:build ignore\n\npackage main\n\nimport \"testing\"\n\n" +
			"func TestDouble(t *testing.T) {\n" +
			"\tif Double(2) != 4 {\n\t\tt.Fatal(\"wrong\")\n\t}\n}\n",
	})

	outcome := checkAtomVerification(t.Context(), worktree)
	if outcome.Held {
		t.Fatalf("the only test naming Double is excluded from the build, so "+
			"nothing has checked it: %+v", outcome)
	}
	if !strings.Contains(outcome.Detail, "Double") {
		t.Errorf("the failure does not name the unproven unit: %q", outcome.Detail)
	}
}

// TestPIPE163a_AtomVerificationStillProvesAUnitWhoseTestsRun is the control
// the refusal above needs.
//
// It is also why the rule is written as "some package reported running tests"
// rather than "no package reported having none": a module legitimately holds
// packages without tests, they say so on every run, and reading that as a
// refusal would leave the stage unable to prove anything at all.
func TestPIPE163a_AtomVerificationStillProvesAUnitWhoseTestsRun(t *testing.T) {
	worktree := testedNamesFixture(t, map[string]string{
		"main.go": "package main\n\nimport \"fmt\"\n\n" +
			"// Double returns twice value.\n" +
			"func Double(value int) int {\n\treturn value * 2\n}\n\n" +
			"func main() {\n\tfmt.Println(Double(2))\n}\n",
		"main_test.go": "package main\n\nimport \"testing\"\n\n" +
			"func TestDouble(t *testing.T) {\n" +
			"\tif Double(2) != 4 {\n\t\tt.Fatal(\"wrong\")\n\t}\n}\n",
		"helper/helper.go": "package helper\n\n" +
			"func name() string {\n\treturn \"helper\"\n}\n\n" +
			"var _ = name\n",
	})

	outcome := checkAtomVerification(t.Context(), worktree)
	if !outcome.Held {
		t.Fatalf("a unit whose own test runs and passes is proven: %+v", outcome)
	}
	proven, _ := outcome.Evidence["proven_by"].(map[string]any)
	if _, named := proven["Double"]; !named {
		t.Errorf("the passing unit is not recorded in proven_by: %+v",
			outcome.Evidence)
	}
}
