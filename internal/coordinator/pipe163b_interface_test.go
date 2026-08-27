package coordinator

import (
	"testing"
)

// PIPE-163l, Round 3's stages. The control family is four stages reading one
// fact — which produced functions declare a path — through three different
// call sites, and stage 25 is a gate whose sendback is computed separately
// from its verdict. Both are interfaces, and neither had anything holding the
// sides together.

// controlFamilyFixture holds a branching boundary main calls, a branch-free
// helper, and a test naming the boundary, so every stage below has a
// non-empty population and a non-trivial one.
func controlFamilyFixture(t *testing.T) string {
	t.Helper()
	return testedNamesFixture(t, map[string]string{
		"main.go": "package main\n\nimport \"fmt\"\n\n" +
			"// Classify names the sign of value.\n" +
			"func Classify(value int) string {\n" +
			"\tif value < 0 {\n\t\treturn \"negative\"\n\t}\n" +
			"\tif value == 0 {\n\t\treturn \"zero\"\n\t}\n" +
			"\treturn \"positive\"\n}\n\n" +
			"// label wraps Classify.\n" +
			"func label(value int) string {\n\treturn Classify(value)\n}\n\n" +
			"func main() {\n\tfmt.Println(label(1))\n}\n",
		"main_test.go": "package main\n\nimport \"testing\"\n\n" +
			"func TestClassify(t *testing.T) {\n" +
			"\tfor _, value := range []int{-1, 0, 1} {\n" +
			"\t\tif Classify(value) == \"\" {\n\t\t\tt.Fatal(\"empty\")\n\t\t}\n\t}\n}\n",
	})
}

// TestPIPE163b_TheControlStagesCountOneBranchingFunctionPopulation is the
// agreement stages 22, 23 and 24 have to keep.
//
// control-obligations raises one obligation per branching function,
// control-tests fails when a branching function no test reaches remains, and
// control-flow discharges those obligations. All three read needsOwnTest and
// a non-zero branch count, and if any one of them ever drew the population
// differently the run would be told it owes obligations a later stage cannot
// discharge, or be failed for functions nothing ever raised — the shape
// agent_obligations.go was written to make impossible for the direct-test
// predicate, unenforced here until now.
func TestPIPE163b_TheControlStagesCountOneBranchingFunctionPopulation(t *testing.T) {
	worktree := controlFamilyFixture(t)
	// No durable store: every stage still computes its population and reports
	// it before deciding it cannot record anything, which is exactly the seam
	// this needs and costs no database.
	var scope obligationScope

	obligations := composeControlObligations(t.Context(), worktree, scope)
	raised, counted := obligations.Evidence["branching_functions"].(int)
	if !counted {
		t.Fatalf("stage 22 records no branching-function count: %+v",
			obligations.Evidence)
	}

	tests := checkControlTests(worktree)
	declaring, listed := tests.Evidence["branching_functions"].([]string)
	if !listed {
		t.Fatalf("stage 23 records no branching-function list: %+v",
			tests.Evidence)
	}
	if len(declaring) != raised {
		t.Errorf("stage 22 raises %d obligation(s) and stage 23 judges %d "+
			"function(s): one of them is answering about work the other "+
			"never named (%v)", raised, len(declaring), declaring)
	}

	discharge := dischargeControlFlow(t.Context(), worktree, scope)
	eligible, present := discharge.Evidence["decision_points"].(int)
	if !present {
		t.Fatalf("stage 24 records no eligible decision-point count: %+v",
			discharge.Evidence)
	}
	program, whole := discharge.Evidence["total_program_decision_points"].(int)
	if !whole {
		t.Fatalf("stage 24 does not record the whole-program count beside the "+
			"eligible one: %+v", discharge.Evidence)
	}
	// The aggregate is allowed to be larger — it counts main and the helpers
	// the obligation stages exempt — but never smaller, which would mean the
	// obligations were raised over paths the analysis never saw.
	if program < eligible {
		t.Errorf("stage 24 analysed %d decision point(s) while %d were raised "+
			"as obligations against it", program, eligible)
	}
}

// TestPIPE163b_TheCoverageAskAndTheCoverageGateNameOneDebt keeps stage 25's
// two halves on one vocabulary.
//
// The gate reports uncovered lines as "file:line" and the sendback turns that
// same list into a debt identity keyed on the line's own text, so an
// insertion above an uncovered line cannot read as a regression
// (CL-20260824-025's lesson, and the reason coverageDebtIdentity exists). If
// the gate ever changed how it names a location, the identity would silently
// stop resolving and every debt would read as new work — the monotonicity
// trap in reverse, and just as invisible.
func TestPIPE163b_TheCoverageAskAndTheCoverageGateNameOneDebt(t *testing.T) {
	worktree := testedNamesFixture(t, map[string]string{
		"main.go": "package main\n\nimport \"fmt\"\n\n" +
			"// Classify names the sign of value.\n" +
			"func Classify(value int) string {\n" +
			"\tif value < 0 {\n\t\treturn \"negative\"\n\t}\n" +
			"\treturn \"positive\"\n}\n\n" +
			"func main() {\n\tfmt.Println(Classify(1))\n}\n",
	})
	attribution := coverageFixtureAttribution("main.go")
	// One changed line covered, one not, in the shape the profile really uses.
	profile := "mode: set\n" +
		"main.go:4.1,5.10 1 1\n" +
		"main.go:6.1,7.10 1 0\n"

	outcome := evaluateCoverageProfileContent(worktree, attribution, profile)
	uncovered, reported := outcome.Evidence["uncovered_changed_lines"].([]string)
	if !reported || len(uncovered) == 0 {
		t.Fatalf("the fixture is meant to leave a changed line uncovered: %+v",
			outcome.Evidence)
	}

	identities := coverageDebtIdentity(worktree, uncovered)
	if len(identities) != len(uncovered) {
		t.Fatalf("the ask resolved %d identity/identities for %d uncovered "+
			"line(s); the two halves disagree about what a location is",
			len(identities), len(uncovered))
	}
	for index, identity := range identities {
		if identity == uncovered[index] {
			t.Errorf("identity %q is the raw location, so the gate is naming "+
				"locations the ask cannot resolve to source text", identity)
		}
	}
	if coverageDebtFingerprint(identities) == "" {
		t.Error("a real uncovered set produced no fingerprint, so every " +
			"round would read as new work and the backstop could never apply")
	}
}
