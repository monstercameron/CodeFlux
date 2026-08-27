package coordinator

import (
	"testing"
)

// PIPE-163f, the molecule and program family. What these pin is the same
// thing the probe family needed: where a stage got the idea that there is, or
// is not, anything here to examine.

// wiredMoleculeFixture composes through return values, which is how Go
// programs actually wire their parts together.
func wiredMoleculeFixture(t *testing.T) (string, changeAttribution) {
	t.Helper()
	worktree := testedNamesFixture(t, map[string]string{
		"main.go": "package main\n\nimport \"fmt\"\n\n" +
			"// Span returns the text between two bounds.\n" +
			"func Span(low int, high int) int {\n\treturn high - low\n}\n\n" +
			"// Report renders the span of a pair.\n" +
			"func Report(low int, high int) string {\n" +
			"\twidth := Span(low, high)\n" +
			"\treturn fmt.Sprint(width)\n}\n\n" +
			"// main prints one span.\n" +
			"func main() {\n\tfmt.Println(Report(1, 4))\n}\n",
	})
	return worktree, changeAttribution{}
}

// TestPIPE163f_AMoleculeThatComposesThroughReturnValuesIsWorthMutating is
// rung 6's skip, at its source.
//
// discoverWithinMolecule collects only calls that are BARE EXPRESSION
// STATEMENTS -- doThing(x) alone on its line, return value discarded -- and
// returns nothing at all when a molecule has none. An idiomatic Go
// composition has none: it writes width := Span(low, high), or returns
// format(parse(x)), or puts the call in an if-statement initialiser. So the
// stage reported "the run produced molecules but none of their wiring was
// worth mutating" about a molecule wired in the ordinary way.
//
// That sentence reads as a judgment and is a syntactic accident. Argument
// swap in particular needs only a call whose callee declares two parameters
// of the same type; whether the caller discards the result has nothing to do
// with whether swapping them is a defect a test should catch.
func TestPIPE163f_AMoleculeThatComposesThroughReturnValuesIsWorthMutating(t *testing.T) {
	worktree, attribution := wiredMoleculeFixture(t)
	functions, err := readProducedFunctions(worktree)
	if err != nil {
		t.Fatalf("parsing: %v", err)
	}
	_, molecules := atomsAndMolecules(functions)
	if len(molecules) == 0 {
		t.Fatal("the fixture is meant to produce a molecule")
	}
	declared := map[string]bool{}
	byName := map[string]producedFunction{}
	for _, function := range functions {
		declared[function.Name] = true
		byName[function.Name] = function
	}

	var found []compositionMutationCandidate
	for _, molecule := range molecules {
		found = append(found, discoverCompositionMutationCandidates(
			worktree, molecule.File, attribution,
			[]producedFunction{molecule}, declared, byName)...)
	}

	swaps := 0
	for _, candidate := range found {
		if candidate.Kind == compositionMutationArgumentSwap {
			swaps++
		}
	}
	if swaps == 0 {
		t.Errorf("Report wires Span(low, high) -- two parameters of the same "+
			"declared type -- and no argument-swap mutant was discovered, so "+
			"the stage will report that none of this wiring was worth "+
			"mutating: %d candidate(s) found", len(found))
	}
}

// TestPIPE163f_ABareStatementSequenceStillGetsItsSequencingMutants is the
// control. Call-drop and call-reorder are about a SEQUENCE of effects, which
// is what a bare statement is, and they must keep applying exactly where they
// always did.
func TestPIPE163f_ABareStatementSequenceStillGetsItsSequencingMutants(t *testing.T) {
	worktree := testedNamesFixture(t, map[string]string{
		"main.go": "package main\n\nimport \"fmt\"\n\n" +
			"// Announce prints a label.\n" +
			"func Announce(label string) {\n\tfmt.Println(label)\n}\n\n" +
			"// Warn prints a warning.\n" +
			"func Warn(label string) {\n\tfmt.Println(\"warn: \" + label)\n}\n\n" +
			"// Report announces then warns.\n" +
			"func Report() {\n\tAnnounce(\"a\")\n\tWarn(\"b\")\n}\n\n" +
			"// main reports.\n" +
			"func main() {\n\tReport()\n}\n",
	})
	functions, err := readProducedFunctions(worktree)
	if err != nil {
		t.Fatalf("parsing: %v", err)
	}
	declared := map[string]bool{}
	byName := map[string]producedFunction{}
	for _, function := range functions {
		declared[function.Name] = true
		byName[function.Name] = function
	}
	_, molecules := atomsAndMolecules(functions)
	var report []producedFunction
	for _, molecule := range molecules {
		if molecule.Name == "Report" {
			report = append(report, molecule)
		}
	}
	if len(report) != 1 {
		t.Fatalf("the fixture is meant to hold one Report molecule, got %d",
			len(report))
	}

	found := discoverCompositionMutationCandidates(
		worktree, report[0].File, changeAttribution{}, report, declared, byName)
	kinds := map[compositionMutationKind]int{}
	for _, candidate := range found {
		kinds[candidate.Kind]++
	}
	if kinds[compositionMutationCallDrop] == 0 {
		t.Error("a sequence of bare calls lost its call-drop mutants")
	}
	if kinds[compositionMutationCallReorder] == 0 {
		t.Error("a sequence of bare calls lost its call-reorder mutants")
	}
}

// TestPIPE163f_TheCompositionObligationStageSaysWhatItCannotMeasure is stage
// 18's baseline, in the shape stage 5's was pinned.
//
// The obligation this stage raises is that a direct named test executes each
// composition. What nothing here measures is whether the GENERATOR omitted a
// relationship worth stating -- whether the set of obligations is complete.
// That is unmeasurable today, and the stage says so rather than letting a
// satisfied row imply it.
func TestPIPE163f_TheCompositionObligationStageSaysWhatItCannotMeasure(t *testing.T) {
	worktree, _ := wiredMoleculeFixture(t)
	var scope obligationScope

	outcome := composeCompositionObligations(t.Context(), worktree, scope)
	if outcome.Evidence["obligation_generation_completeness"] != "unknown-not-measured" {
		t.Errorf("stage 18 does not record that the completeness of its own "+
			"generated obligation set is unmeasured: %+v", outcome.Evidence)
	}
	// composition_examined since PIPE-164d: the subject names the population
	// rather than a bare plural a reader has to guess the meaning of.
	compositions, counted := outcome.Evidence["composition_examined"].(int)
	if !counted {
		t.Fatalf("stage 18 records no composition count: %+v", outcome.Evidence)
	}
	// And the disclaimer is data now, not only prose in the detail.
	if unmeasured, named := outcome.Evidence["claims_unmeasured"].([]string); !named ||
		len(unmeasured) == 0 {
		t.Errorf("stage 18 names nothing it did not measure: %+v", outcome.Evidence)
	}
	if compositions == 0 {
		t.Fatal("the fixture is meant to raise at least one obligation")
	}
}
