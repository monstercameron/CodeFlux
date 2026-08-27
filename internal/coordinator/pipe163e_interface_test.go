package coordinator

import (
	"strings"
	"testing"
)

// PIPE-163l, Round 6's stages. Two interfaces matter here: the three stages
// that judge an atom's tests from three different angles, and the two
// different bars the word "documented" means depending on which stage is
// asking.

// atomShapingFixture holds an exported boundary with a data parameter, a
// private helper main never calls, and a test naming the boundary — enough
// for stages 7, 8 and 9 each to have a non-empty and differently-sized
// population.
func atomShapingFixture(t *testing.T) string {
	t.Helper()
	return testedNamesFixture(t, map[string]string{
		"main.go": "package main\n\nimport \"fmt\"\n\n" +
			"// Total adds every amount it is given.\n" +
			"func Total(amounts []int) int {\n\tsum := 0\n" +
			"\tfor _, amount := range amounts {\n\t\tsum += amount\n\t}\n" +
			"\treturn sum\n}\n\n" +
			"// label renders a total.\n" +
			"func label(count int) string {\n\treturn fmt.Sprint(count)\n}\n\n" +
			"// Report renders the total of amounts.\n" +
			"func Report(amounts []int) string {\n\treturn label(Total(amounts))\n}\n\n" +
			"// main prints the total of a fixed list.\n" +
			"func main() {\n\tfmt.Println(Report([]int{1, 2}))\n}\n",
		"main_test.go": "package main\n\nimport \"testing\"\n\n" +
			"func TestTotal(t *testing.T) {\n" +
			"\tfor _, amounts := range [][]int{nil, {1}, {1, 2, 3}} {\n" +
			"\t\t_ = Total(amounts)\n\t}\n}\n\n" +
			"func TestReport(t *testing.T) {\n" +
			"\tif Report([]int{1}) == \"\" {\n\t\tt.Fatal(\"empty\")\n\t}\n}\n",
	})
}

// TestPIPE163e_TheCaseExampleAndPropertyStagesQuantifyOverOneLadder completes
// the triangle Round 2 started.
//
// Stage 7 asks what inputs are worth trying, per function. Stage 8 asks
// whether each boundary atom is named by a test at all. Stage 9 asks whether
// anything states a property over a set of inputs, once for the whole suite.
// Three questions, three verdict shapes, and one underlying population they
// must not disagree about: what this run produced and which of it owes
// something.
//
// Round 2 pinned that a function stage 7 owes a parameter ladder is one stage
// 9 counts as carrying variable data. The missing edge is stage 8's: every
// atom it holds to a direct test is a declaration stage 7 also considers, so
// a run can never be told to try inputs for a function no stage requires a
// test of, nor be failed for an untested atom stage 7 never examined.
func TestPIPE163e_TheCaseExampleAndPropertyStagesQuantifyOverOneLadder(t *testing.T) {
	worktree := atomShapingFixture(t)
	functions, err := readProducedFunctions(worktree)
	if err != nil {
		t.Fatalf("parsing: %v", err)
	}

	// Stage 7's considered set: the direct-test population, which is what
	// synthesiseCases filters before it builds any ladder.
	considered := map[string]bool{}
	for _, function := range functions {
		if !isTestScaffolding(function) && needsOwnTest(function) {
			considered[function.Name] = true
		}
	}
	if len(considered) == 0 {
		t.Fatal("the fixture is meant to hold at least one boundary")
	}

	// Stage 8's population, read out of its own evidence.
	examples := checkAtomTests(worktree, newProducedFunctionCache(worktree))
	boundaryAtoms, counted := examples.Evidence["boundary_atoms"].(int)
	if !counted {
		t.Fatalf("stage 8 records no boundary-atom count: %+v", examples.Evidence)
	}
	atoms, _ := atomsAndMolecules(functions)
	for _, atom := range atoms {
		if !needsOwnTest(atom) {
			continue
		}
		if !considered[atom.Name] {
			t.Errorf("stage 8 holds %s to a direct test while stage 7 never "+
				"examines it: one of them is wrong about what this run owes",
				atom.Name)
		}
	}
	if boundaryAtoms > len(considered) {
		t.Errorf("stage 8 judges %d atom(s) from a considered population of "+
			"%d", boundaryAtoms, len(considered))
	}

	// Stage 9's population is deliberately wider — it includes private
	// helpers, because one tabular test anywhere discharges it — so the
	// direction that must hold is containment, not equality.
	varying := map[string]bool{}
	for _, name := range functionsTakingVariableData(functions) {
		varying[name] = true
	}
	for _, name := range functionsTakingVariableData(functions) {
		if strings.TrimSpace(name) == "" {
			t.Error("stage 9 recorded an unnamed function in its population")
		}
	}
	for _, atom := range atoms {
		if !needsOwnTest(atom) || len(atom.Parameters) == 0 {
			continue
		}
		if !varying[atom.Name] && atom.Name != "main" {
			// A boundary atom taking data that stage 9 does not count would
			// be the rung-156 contradiction in a third place.
			for _, parameter := range atom.Parameters {
				if !typesThatAreNotAnInputDomain[parameter] &&
					!strings.HasPrefix(parameter, "func(") {
					t.Errorf("%s takes %s, which stage 9 does not count as "+
						"variable data while stage 8 requires a test of it",
						atom.Name, parameter)
				}
			}
		}
	}
}

// TestPIPE163e_DocumentedMeansTwoDifferentThingsAndBothStagesSayWhich is the
// stage 17 to stage 40 interface.
//
// Stage 17 holds when every declaration carries a doc comment. Registration
// eligibility asks a strictly harder question: whether the comment is
// schema-v1 structured atom documentation the registry can admit. A plain
// English sentence satisfies the first and not the second, which is correct
// on both sides — what is not correct is either of them saying "documented"
// without saying which bar it means.
//
// This is the interface Monday's 151cn work found the ledger message lying
// about. It asserts the two populations differ and that each stage names its
// own bar, so a future change cannot quietly collapse them.
func TestPIPE163e_DocumentedMeansTwoDifferentThingsAndBothStagesSayWhich(t *testing.T) {
	worktree := atomShapingFixture(t)
	functions, err := readProducedFunctions(worktree)
	if err != nil {
		t.Fatalf("parsing: %v", err)
	}

	// Every declaration in the fixture carries an ordinary doc comment.
	documentation := checkAtomDocumentation(worktree, newProducedFunctionCache(worktree))
	if !documentation.Held {
		t.Fatalf("every declaration carries a doc comment: %+v", documentation)
	}
	if !strings.Contains(documentation.Detail, "doc comment") {
		t.Errorf("stage 17 does not name the bar it actually applied: %q",
			documentation.Detail)
	}

	// None of them is registrable, because none is schema-v1 structured.
	unregistrable := atomsWithoutRegistrableDocumentation(worktree, functions)
	if len(unregistrable) == 0 {
		t.Fatal("plain doc comments are not registrable documentation; the " +
			"two bars have collapsed and stage 17 now vouches for something " +
			"it does not check")
	}

	// And stage 5, which reads the same structured documentation the registry
	// needs, must not report these as declared contracts.
	contracts := describeContracts(worktree)
	if declared, _ := contracts.Evidence["declared_count"].(int); declared != 0 {
		t.Errorf("stage 5 counted %d declared contract(s) among functions "+
			"carrying only prose comments", declared)
	}
}
