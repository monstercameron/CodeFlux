package coordinator

import (
	"testing"
)

// PIPE-163l, Round 1's stages. Every fact two stages both read is an
// interface, and the rung-6 contradictions were all invisible breaks in one:
// a stage recording zero of something another stage was probing, a stage
// denying a population another stage had just counted. A shared fact with no
// executable agreement between its readers is a contradiction waiting for a
// rung to surface it.
//
// These pin the agreements Round 1's four stages take part in. They are
// deliberately cheap — one fixture, two performers, one comparison — because
// their value is that they run on every change to either side, not that they
// exercise anything deeply.

// interfaceAgreementFixture is one worktree both sides of every agreement
// below read. It holds an exported boundary with a data parameter, a private
// helper main never calls, a test naming the boundary, and a fuzz target, so
// each stage has a non-empty population to disagree about.
func interfaceAgreementFixture(t *testing.T) string {
	t.Helper()
	return testedNamesFixture(t, map[string]string{
		"main.go": "package main\n\nimport \"fmt\"\n\n" +
			"// Total adds every amount it is given.\n" +
			"func Total(amounts []int) int {\n\tsum := 0\n" +
			"\tfor _, amount := range amounts {\n\t\tsum += amount\n\t}\n" +
			"\treturn sum\n}\n\n" +
			"// label names a total.\n" +
			"func label(count int) string {\n\treturn fmt.Sprint(count)\n}\n\n" +
			"// Report renders the total of amounts.\n" +
			"func Report(amounts []int) string {\n\treturn label(Total(amounts))\n}\n\n" +
			"func main() {\n\tfmt.Println(Report([]int{1, 2}))\n}\n",
		"main_test.go": "package main\n\nimport \"testing\"\n\n" +
			"func TestTotal(t *testing.T) {\n" +
			"\tfor _, amounts := range [][]int{nil, {1}, {1, 2, 3}} {\n" +
			"\t\t_ = Total(amounts)\n\t}\n}\n\n" +
			"func TestReport(t *testing.T) {\n" +
			"\tif Report([]int{1}) == \"\" {\n\t\tt.Fatal(\"empty\")\n\t}\n}\n\n" +
			"func FuzzTotal(f *testing.F) {\n\tf.Add(3)\n" +
			"\tf.Fuzz(func(t *testing.T, amount int) {\n" +
			"\t\t_ = Total([]int{amount})\n\t})\n}\n",
	})
}

// TestPIPE163a_StageAtomsAndStageAtomVerificationCountOneAtomPopulation is the
// agreement the summariseUnits repair restored.
//
// Both stages classify the produced source through atomsAndMolecules. Stage 11
// then narrows to the atoms it can verify, which is a smaller set and
// legitimately so — what it must never do is describe the population itself
// differently. It did: a run whose atoms were all private helpers had stage 10
// count and report them while stage 11 recorded "the run produced no atom to
// verify" about the same source.
//
// Pinned on the examined count rather than the verified one, because that is
// the number the two stages are talking about when they talk about the same
// thing.
func TestPIPE163a_StageAtomsAndStageAtomVerificationCountOneAtomPopulation(t *testing.T) {
	worktree := interfaceAgreementFixture(t)

	functions, err := readProducedFunctions(worktree)
	if err != nil {
		t.Fatalf("parsing: %v", err)
	}
	atoms, _ := atomsAndMolecules(functions)

	verification := checkAtomVerification(t.Context(), worktree)
	examined, recorded := verification.Evidence["atoms_examined"].(int)
	if !recorded {
		t.Fatalf("stage 11 records no examined population, so no agreement "+
			"with stage 10 can be checked at all: %+v", verification.Evidence)
	}
	if examined != len(atoms) {
		t.Errorf("stage 11 examined %d atom(s) where atomsAndMolecules "+
			"classifies %d: the two stages are describing one source in "+
			"different terms", examined, len(atoms))
	}

	structural := checkAtoms(worktree, newProducedFunctionCache(worktree))
	counted, present := structural.Evidence["atoms"].(int)
	if !present {
		t.Fatalf("stage 10 records no atom count: %+v", structural.Evidence)
	}
	if counted != examined {
		t.Errorf("stage 10 reports %d atom(s) and stage 11 examined %d over "+
			"the same worktree", counted, examined)
	}
}

// TestPIPE163a_OneFuzzTargetEnumerationFeedsStage9AndStage12 pins the
// interface Round 1 created.
//
// A fuzz target now discharges stage 9's property obligation, which makes
// stage 12's enumeration a fact stage 9 depends on. Two enumerations would
// drift — a target counted as a property but not fuzzed, or fuzzed but not
// counted — so both sides read fuzzTargetsInFiles over the produced files, and
// this is what says so.
func TestPIPE163a_OneFuzzTargetEnumerationFeedsStage9AndStage12(t *testing.T) {
	worktree := interfaceAgreementFixture(t)

	files, err := producedGoFiles(worktree)
	if err != nil {
		t.Fatalf("listing produced files: %v", err)
	}
	targets := fuzzTargetsInFiles(worktree, files)
	if len(targets) == 0 {
		t.Fatal("the fixture is meant to declare a fuzz target")
	}

	property := checkPropertyTests(worktree)
	counted, recorded := property.Evidence["property_bearing_fuzz_targets"].([]string)
	if !recorded {
		t.Fatalf("stage 9 does not record which fuzz targets it counted, so "+
			"the two stages cannot be held to one enumeration: %+v",
			property.Evidence)
	}
	if len(counted) != len(targets) {
		t.Errorf("stage 9 counted %d fuzz target(s) and fuzzTargetsInFiles "+
			"finds %d; stage 12 fuzzes the second set", len(counted),
			len(targets))
	}
	for index, target := range targets {
		if index < len(counted) && counted[index] != target.Name {
			t.Errorf("target %d is %q to stage 12 and %q to stage 9",
				index, target.Name, counted[index])
		}
	}
}

// TestPIPE163a_AMutationVerdictNeverOutrunsTheMutantsThatReachedOne is the
// agreement between stage 13 and the decision telemetry that grades it.
//
// agent_decision_telemetry.go raises this stage's evidence to "strong" partly
// on mutations_unrun being zero. That is only a guard if the number can be
// non-zero, and it could not: every evaluator counted a candidate as evaluated
// before trying to splice it. The two keys have to describe one plan — sampled
// is what was planned, reached-a-verdict is what was measured, and unrun is
// exactly the difference.
func TestPIPE163a_AMutationVerdictNeverOutrunsTheMutantsThatReachedOne(t *testing.T) {
	prep := mutationPreparationFixture(6)
	tally := mutationEvaluationTally{evaluated: 6, applied: 3, caught: 3,
		discardedUncompilable: 1}

	outcome := aggregateMutationOutcome(t.TempDir(), changeAttribution{}, prep, tally)

	sampled, _ := outcome.Evidence["mutations_sampled"].(int)
	reached, _ := outcome.Evidence["mutations_reached_verdict"].(int)
	unrun, _ := outcome.Evidence["mutations_unrun"].(int)
	applied, _ := outcome.Evidence["mutations_applied"].(int)
	discarded, _ := outcome.Evidence["mutations_discarded_uncompilable"].(int)

	if reached != applied+discarded {
		t.Errorf("reached_verdict = %d but only %d applied and %d discarded "+
			"were ever tried", reached, applied, discarded)
	}
	if sampled != reached+unrun {
		t.Errorf("the plan does not add up: %d sampled, %d reached a verdict, "+
			"%d unrun", sampled, reached, unrun)
	}
	if conclusive, _ := outcome.Evidence["conclusive_pass"].(bool); conclusive != (unrun == 0) {
		t.Errorf("conclusive_pass = %t with %d unrun mutant(s); the two "+
			"describe the same fact", conclusive, unrun)
	}
}
