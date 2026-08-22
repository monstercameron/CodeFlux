package coordinator

import (
	"strings"
	"testing"
)

// TestPIPE135_RecursiveFunctionCarriesAQualification is the ticket's own
// example: a recursive function with no visible loop reads off loop
// nesting as O(1), exactly like a genuinely constant function. Before this
// file existed nothing distinguished the two; now the label carries a
// named qualification rather than staying a bare, unqualified "constant"
// claim.
func TestPIPE135_RecursiveFunctionCarriesAQualification(t *testing.T) {
	worktree := writeWorktree(t, map[string]string{
		"cmd/thing/main.go": "package main\n\n" +
			"func factorial(n int) int {\n" +
			"\tif n <= 1 {\n\t\treturn 1\n\t}\n" +
			"\treturn n * factorial(n-1)\n" +
			"}\n",
	})
	functions, err := attributedFunctions(worktree, changeAttribution{})
	if err != nil {
		t.Fatalf("attributedFunctions: %v", err)
	}
	factorial := mustFindProducedFunction(t, functions, "factorial")
	if factorial.TimeComplexity != "O(1)" {
		t.Fatalf("expected the bare structural label to remain O(1) (loop "+
			"nesting genuinely sees none), got %q", factorial.TimeComplexity)
	}
	if factorial.ComplexityQualification == "" {
		t.Fatal("a recursive function's label carried no qualification at all")
	}
	if !strings.Contains(factorial.ComplexityQualification, "recurses") {
		t.Errorf("the qualification does not name recursion: %q",
			factorial.ComplexityQualification)
	}
}

// TestPIPE135_NonRecursiveConstantFunctionCarriesNoQualification is the
// discriminating negative case: a genuinely constant function must not pick
// up a qualification it did not earn, or the qualification would stop
// meaning anything.
func TestPIPE135_NonRecursiveConstantFunctionCarriesNoQualification(t *testing.T) {
	worktree := writeWorktree(t, map[string]string{
		"cmd/thing/main.go": "package main\n\n" +
			"func addOne(n int) int {\n\treturn n + 1\n}\n",
	})
	functions, err := attributedFunctions(worktree, changeAttribution{})
	if err != nil {
		t.Fatalf("attributedFunctions: %v", err)
	}
	addOne := mustFindProducedFunction(t, functions, "addOne")
	if addOne.TimeComplexity != "O(1)" {
		t.Fatalf("expected O(1), got %q", addOne.TimeComplexity)
	}
	if addOne.ComplexityQualification != "" {
		t.Errorf("a genuinely constant, non-recursive function carried an "+
			"unearned qualification: %q", addOne.ComplexityQualification)
	}
}

// TestPIPE135_OpaqueLibrarySortCallCarriesAQualification is the ticket's
// other named example: a call to a library sort. sort.Slice and friends are
// already recognized by comparisonSortCall and already produce a non-
// constant label with a basis naming the call (locked down by the second
// half of this test); a call to a THIRD-PARTY or hand-rolled sort -- named
// like one, but not one of the recognized standard-library comparison sorts
// -- is invisible to that recognition and is exactly the case that used to
// read as O(1) unqualified.
func TestPIPE135_OpaqueLibrarySortCallCarriesAQualification(t *testing.T) {
	worktree := writeWorktree(t, map[string]string{
		"go.mod": "module codeflux.test/opaquesort\n\ngo 1.26.0\n",
		"thirdparty/thirdparty.go": "package thirdparty\n\n" +
			"func SortDescending(values []int) {}\n",
		"cmd/thing/main.go": "package main\n\n" +
			"import \"codeflux.test/opaquesort/thirdparty\"\n\n" +
			"func rank(values []int) {\n\tthirdparty.SortDescending(values)\n}\n",
	})
	functions, err := attributedFunctions(worktree, changeAttribution{})
	if err != nil {
		t.Fatalf("attributedFunctions: %v", err)
	}
	rank := mustFindProducedFunction(t, functions, "rank")
	if rank.TimeComplexity != "O(1)" {
		t.Fatalf("expected the bare structural label to remain O(1) (no "+
			"visible loop, no recognized sort), got %q", rank.TimeComplexity)
	}
	if rank.ComplexityQualification == "" {
		t.Fatal("a call to an unrecognized library sort carried no " +
			"qualification at all")
	}
	if !strings.Contains(rank.ComplexityQualification, "SortDescending") {
		t.Errorf("the qualification does not name the opaque call: %q",
			rank.ComplexityQualification)
	}
}

// TestPIPE135_RecognizedStandardLibrarySortIsAlreadyQualifiedByItsBasis
// locks in the other half of the ticket's example: a call to sort.Slice (a
// recognized standard-library comparison sort) never read as a bare
// constant label in the first place -- comparisonSortCall already gives it
// a non-constant label and a basis naming the call. This is pre-existing
// behavior, pinned here as part of PIPE-135's own coverage rather than left
// to be taken on faith.
func TestPIPE135_RecognizedStandardLibrarySortIsAlreadyQualifiedByItsBasis(t *testing.T) {
	worktree := writeWorktree(t, map[string]string{
		"cmd/thing/main.go": "package main\n\nimport \"sort\"\n\n" +
			"func rank(values []int) {\n" +
			"\tsort.Slice(values, func(i, j int) bool { return values[i] < values[j] })\n" +
			"}\n",
	})
	functions, err := attributedFunctions(worktree, changeAttribution{})
	if err != nil {
		t.Fatalf("attributedFunctions: %v", err)
	}
	rank := mustFindProducedFunction(t, functions, "rank")
	if rank.TimeComplexity == "O(1)" {
		t.Fatalf("a recognized library sort call was labelled constant: %+v", rank)
	}
	if !strings.Contains(rank.ComplexityBasis, "sort.Slice") {
		t.Errorf("the basis does not name the recognized sort call: %q",
			rank.ComplexityBasis)
	}
}

// TestPIPE135_QualificationSurvivesComposition proves the qualification is
// not lost when a thin caller delegates to a recursive leaf: the composition
// fixed point in scalableAtoms/attributedFunctions already carries the
// callee's stronger label and basis forward, and must carry its
// qualification with them, or a reviewer looking at the caller's own row
// would see none. sumWithLoop carries a real loop (exponent 1) as well as
// recursion, so the composition fixed point -- which only overwrites a
// caller's label when the callee's exponent strictly dominates its own --
// actually has a reason to propagate sumWithLoop's facts into
// computeTotal, which itself has neither a loop nor recursion of its own.
func TestPIPE135_QualificationSurvivesComposition(t *testing.T) {
	worktree := writeWorktree(t, map[string]string{
		"cmd/thing/main.go": "package main\n\n" +
			"func sumWithLoop(values []int) int {\n" +
			"\ttotal := 0\n" +
			"\tfor _, value := range values {\n\t\ttotal += value\n\t}\n" +
			"\tif len(values) == 0 {\n\t\treturn total\n\t}\n" +
			"\treturn total + sumWithLoop(values[1:])\n" +
			"}\n\n" +
			"func computeTotal(values []int) int {\n\treturn sumWithLoop(values)\n}\n",
	})
	functions, err := attributedFunctions(worktree, changeAttribution{})
	if err != nil {
		t.Fatalf("attributedFunctions: %v", err)
	}
	callee := mustFindProducedFunction(t, functions, "sumWithLoop")
	if callee.ComplexityQualification == "" {
		t.Fatalf("sumWithLoop itself carried no qualification: %+v", callee)
	}
	caller := mustFindProducedFunction(t, functions, "computeTotal")
	if caller.TimeComplexity != callee.TimeComplexity {
		t.Fatalf("composition did not propagate at all -- caller %q, callee %q",
			caller.TimeComplexity, callee.TimeComplexity)
	}
	if caller.ComplexityQualification == "" {
		t.Fatalf("a caller composing a recursive, looping callee lost the "+
			"callee's qualification: %+v", caller)
	}
	if !strings.Contains(caller.ComplexityQualification, "recurses") {
		t.Errorf("the composed qualification does not name recursion: %q",
			caller.ComplexityQualification)
	}
}

// TestPIPE135_EvidenceCarriesPerAtomQualifications proves the qualification
// reaches the gate's own evidence, not merely the intermediate
// producedFunction value -- a reviewer reading the ledger, not the source,
// is who PIPE-135 is for. SumRecursive is exported (needsOwnTest requires
// it, absent a command boundary calling it) and takes a []int parameter, so
// scalableAtoms (which checkComplexityWithRunner calls) treats it as a
// scalable core rather than filtering it out.
func TestPIPE135_EvidenceCarriesPerAtomQualifications(t *testing.T) {
	worktree := writeWorktree(t, map[string]string{
		"cmd/thing/main.go": "package main\n\n" +
			"func SumRecursive(values []int) int {\n" +
			"\tif len(values) == 0 {\n\t\treturn 0\n\t}\n" +
			"\treturn values[0] + SumRecursive(values[1:])\n" +
			"}\n",
	})
	outcome := checkComplexityWithRunner(
		t.Context(), worktree, changeAttribution{}, directVerificationStageRunner)
	qualifications, ok := outcome.Evidence["complexity_qualifications"].(map[string]string)
	if !ok {
		t.Fatalf("evidence carries no complexity_qualifications map: %+v",
			outcome.Evidence)
	}
	qualification, present := qualifications["SumRecursive"]
	if !present {
		t.Fatalf("evidence has no qualification entry for SumRecursive: %+v",
			qualifications)
	}
	if !strings.Contains(qualification, "recurses") {
		t.Errorf("the evidence qualification does not name recursion: %q", qualification)
	}
}

func mustFindProducedFunction(t *testing.T, functions []producedFunction, name string) producedFunction {
	t.Helper()
	for _, function := range functions {
		if function.Name == name {
			return function
		}
	}
	t.Fatalf("no produced function named %q among %d", name, len(functions))
	return producedFunction{}
}
