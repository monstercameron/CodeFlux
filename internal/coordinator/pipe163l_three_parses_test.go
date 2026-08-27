package coordinator

import (
	"os"
	"strings"
	"testing"

	"codeflux.dev/codeflux/internal/pipeline"
)

// PIPE-163l, work item 1: the K5 cross-cut.
//
// "Which tests exercise which function" is answered three ways in this
// package, and until now nothing held the three answers together:
//
//   - testsNamingInFiles (agent_stage_unit_verification.go) walked only
//     Test-prefixed declarations, so a function whose only caller is a fuzz
//     target read as exercised by nothing;
//   - testedNamesInFiles (agent_stage_structure.go) walks the whole test
//     file, so it sees that same call and reads the function as tested;
//   - caseIsTried (agent_stage_cases.go) matches candidate shapes against the
//     whole concatenated test source, with no attribution to a caller at all.
//
// The first two disagreeing is the defect: stage 9 counts a fuzz target as
// its strongest property evidence in the same run in which the completeness
// gate reports the function that target exercises as having no test at all.
// Completeness never escalates, so the run is asked for a test it has already
// written, every attempt — exactly the shape of ladder rung 18.
//
// These pin the relationships between the three, and record K4's whole-source
// shallowness as policy rather than leaving it to be rediscovered.

// threeParsesFixture holds one function per entry-point kind: Total, reached
// only from an ordinary test; Scale, reached only from a fuzz target; and
// Widen, reached only from a benchmark. Each is an exported boundary that
// owes its own test, so the three parses have something to disagree about for
// every kind separately. TestMain is there because a parse keyed on the
// "Test" prefix counted it as a test.
func threeParsesFixture(t *testing.T) string {
	t.Helper()
	return testedNamesFixture(t, map[string]string{
		"main.go": "package main\n\nimport \"fmt\"\n\n" +
			"// Total adds every amount it is given.\n" +
			"func Total(amounts []int) int {\n\tsum := 0\n" +
			"\tfor _, amount := range amounts {\n\t\tsum += amount\n\t}\n" +
			"\treturn sum\n}\n\n" +
			"// Scale multiplies an amount by two.\n" +
			"func Scale(amount int) int {\n\treturn amount * 2\n}\n\n" +
			"// Widen pads an amount by one.\n" +
			"func Widen(amount int) int {\n\treturn amount + 1\n}\n\n" +
			"// main prints a total.\n" +
			"func main() {\n\tfmt.Println(Total([]int{1, 2}))\n}\n",
		"main_test.go": "package main\n\nimport (\n\t\"os\"\n\t\"testing\"\n)\n\n" +
			"func TestTotal(t *testing.T) {\n" +
			"\tfor _, amounts := range [][]int{nil, {1}, {1, 2, 3}} {\n" +
			"\t\t_ = Total(amounts)\n\t}\n}\n\n" +
			"func FuzzScale(f *testing.F) {\n\tf.Add(3)\n" +
			"\tf.Fuzz(func(t *testing.T, amount int) {\n" +
			"\t\t_ = Scale(amount)\n\t})\n}\n\n" +
			"func BenchmarkWiden(b *testing.B) {\n" +
			"\tfor index := 0; index < b.N; index++ {\n" +
			"\t\t_ = Widen(index)\n\t}\n}\n\n" +
			"func TestMain(m *testing.M) {\n\tos.Exit(m.Run())\n}\n",
	})
}

// TestPIPE163l_TheThreeParsesOfWhichTestExercisesWhatAgree is the one
// agreement test the K5 cross-cut asked for.
//
// The three parses answer deliberately different questions and must keep
// deliberately different answers. What they may not do is disagree about
// whether a call happened at all, which is what produced the defect: one
// parse saw FuzzScale call Scale and another did not.
//
// The relationship pinned here:
//
//	testsNamingInFiles  ⊆  testEntryPointsNamingInFiles  ⊆  testedNamesInFiles
//
// Left to right: the executable projection (names `go test -run` can actually
// dispatch and pipe060's package resolver can locate) is contained in the
// naming projection (every entry point `go test` dispatches on, whatever its
// kind), which is contained in the mention view (every call anywhere in a
// test file, including from ordinary helpers the framework never names).
func TestPIPE163l_TheThreeParsesOfWhichTestExercisesWhatAgree(t *testing.T) {
	worktree := threeParsesFixture(t)
	files, err := producedGoFiles(worktree)
	if err != nil {
		t.Fatalf("listing produced files: %v", err)
	}

	executable, err := testsNamingInFiles(worktree, files)
	if err != nil {
		t.Fatalf("executable projection: %v", err)
	}
	naming, err := testEntryPointsNamingInFiles(worktree, files)
	if err != nil {
		t.Fatalf("naming projection: %v", err)
	}
	mentioned, err := testedNamesInFiles(worktree, files)
	if err != nil {
		t.Fatalf("mention view: %v", err)
	}

	// The mention view is the widest: it sees every call, whichever
	// declaration made it.
	for _, name := range []string{"Total", "Scale", "Widen"} {
		if !mentioned[name] {
			t.Errorf("the mention view does not see the call to %s, so the "+
				"fixture no longer exercises what it is meant to", name)
		}
	}

	// The naming projection sees one entry point per kind, classified by the
	// signature go test dispatches on rather than by a name prefix.
	for name, wantKind := range map[string]testEntryPointKind{
		"Total": testEntryPointTest,
		"Scale": testEntryPointFuzz,
		"Widen": testEntryPointBenchmark,
	} {
		callers := naming[name]
		if len(callers) != 1 {
			t.Errorf("the naming projection attributes %d entry point(s) to "+
				"%s, want exactly the one the fixture writes: %+v",
				len(callers), name, callers)
			continue
		}
		if callers[0].Kind != wantKind {
			t.Errorf("%s is exercised by %s, classified %q, want %q",
				name, callers[0].Name, callers[0].Kind, wantKind)
		}
	}

	// Containment, in both directions that must hold.
	for callee, callers := range executable {
		if len(naming[callee]) < len(callers) {
			t.Errorf("the executable projection attributes %d caller(s) to "+
				"%s where the naming projection finds %d: the narrower view "+
				"cannot see more than the wider one", len(callers), callee,
				len(naming[callee]))
		}
	}
	for callee := range naming {
		if !mentioned[callee] {
			t.Errorf("%s is exercised by an entry point the mention view "+
				"does not see, so the two parses disagree that the call "+
				"happened at all", callee)
		}
	}

	// TestMain is dispatched by the testing framework, not by -run, and its
	// body is setup rather than a check of anything. A parse keyed on the
	// "Test" prefix counted it, so a function reached only from TestMain read
	// as verified by a test `go test -run '^(TestMain)$'` cannot select.
	for _, callers := range naming {
		for _, caller := range callers {
			if caller.Name == "TestMain" {
				t.Error("TestMain is classified as an entry point that " +
					"exercises something; it is dispatched by the testing " +
					"framework and cannot be selected by -run")
			}
		}
	}
}

// TestPIPE163l_AFuzzTargetIsNamingEvidenceAndABenchmarkIsNot pins the policy
// split the measured `go test -run` behaviour forces.
//
// Measured, not assumed (the control below pins it): `go test -run
// '^(FuzzX)$'` really does dispatch the target over its seed corpus and
// reports `ok` with no `[no tests to run]` marker, so a fuzz target is a
// check that ran. `go test -run '^(BenchmarkX)$'` reports `ok ... [no tests
// to run]`, which namedTestsCouldNotRun correctly refuses.
//
// So the two kinds are not interchangeable, and this is where that is written
// down: a fuzz target discharges a test obligation, a benchmark is enumerated
// by the one walk and never discharges one. A benchmark measures speed and
// asserts nothing, so counting it would loosen a gate on non-asserting
// evidence — the unsafe direction for a gate whose whole claim is that
// something was checked. Enumerating it anyway is what keeps this a single
// parse rather than a fourth one.
func TestPIPE163l_AFuzzTargetIsNamingEvidenceAndABenchmarkIsNot(t *testing.T) {
	worktree := threeParsesFixture(t)
	files, err := producedGoFiles(worktree)
	if err != nil {
		t.Fatalf("listing produced files: %v", err)
	}
	naming, err := testEntryPointsNamingInFiles(worktree, files)
	if err != nil {
		t.Fatalf("naming projection: %v", err)
	}

	if !entryPointsDischargeATestObligation(naming["Scale"]) {
		t.Error("a fuzz target does not discharge Scale's test obligation, " +
			"so the completeness gate still asks for a test that exists")
	}
	if entryPointsDischargeATestObligation(naming["Widen"]) {
		t.Error("a benchmark discharges Widen's test obligation, so a gate " +
			"whose whole claim is that something was checked is now " +
			"satisfied by a measurement that asserts nothing")
	}
	if !entryPointsDischargeATestObligation(naming["Total"]) {
		t.Error("an ordinary test does not discharge Total's obligation")
	}

	// Stage 9 counts the same fuzz target as property evidence. That is the
	// half of the contradiction that was always right; this asserts the two
	// stages now read one enumeration of it.
	property := checkPropertyTests(worktree)
	targets, recorded := property.Evidence["property_bearing_fuzz_targets"].([]string)
	if !recorded {
		t.Fatalf("stage 9 records no fuzz-target list: %+v", property.Evidence)
	}
	fuzzing := map[string]bool{}
	for _, target := range targets {
		fuzzing[target] = true
	}
	for _, caller := range naming["Scale"] {
		if caller.Kind == testEntryPointFuzz && !fuzzing[caller.Name] {
			t.Errorf("%s exercises Scale as a fuzz target here while stage 9 "+
				"does not count it among %v: two enumerations of one fact",
				caller.Name, targets)
		}
	}
}

// TestPIPE163l_TheCompletenessGateNoLongerAsksForATestAFuzzTargetAlreadyIs is
// the defect, at the gate where it costs an attempt.
//
// findCompletenessGaps reported Scale among UntestedAtoms because its only
// caller is a fuzz target, and Instruction then told the run "Scale has no
// test that calls it directly. Write a test for it." The test existed. The
// gate never escalates, so the run spends every remaining attempt on it.
func TestPIPE163l_TheCompletenessGateNoLongerAsksForATestAFuzzTargetAlreadyIs(t *testing.T) {
	worktree := threeParsesFixture(t)
	settings := pipeline.Settings{RequireTests: true}

	gaps, err := findCompletenessGaps(worktree, settings, changeAttribution{})
	if err != nil {
		t.Fatalf("finding gaps: %v", err)
	}
	untested := map[string]bool{}
	for _, where := range gaps.UntestedAtoms {
		untested[declarationNameOf(where)] = true
	}

	if untested["Scale"] {
		t.Errorf("the completeness gate reports Scale untested while "+
			"FuzzScale exercises it: %v", gaps.UntestedAtoms)
	}
	if untested["Total"] {
		t.Errorf("the completeness gate reports Total untested while "+
			"TestTotal calls it: %v", gaps.UntestedAtoms)
	}
	if !untested["Widen"] {
		t.Errorf("the completeness gate no longer reports Widen untested, "+
			"though only a benchmark reaches it and a benchmark checks "+
			"nothing: %v", gaps.UntestedAtoms)
	}
}

// TestPIPE163l_TheCaseAskSeesTheFuzzTargetItsShapesWereWrittenFor is stage 7's
// half of the same defect.
//
// caseIsTried refuses every candidate outright when the function has no
// naming test, so a fuzz target's seed corpus could satisfy a shape and the
// gate would still report it untried — and the ask (untriedCases) and the
// gate (checkCaseCoverage) would agree with each other while both being wrong
// about the same source.
func TestPIPE163l_TheCaseAskSeesTheFuzzTargetItsShapesWereWrittenFor(t *testing.T) {
	worktree := threeParsesFixture(t)

	naming, err := testsExercisingProducedFunctions(worktree)
	if err != nil {
		t.Fatalf("reading the naming projection: %v", err)
	}
	if len(naming["Scale"]) == 0 {
		t.Fatal("stage 7 still sees no test naming Scale, so every case it " +
			"synthesises for Scale is refused before it is matched")
	}

	// The ask and the gate stay one corpus, which is pipe163k's agreement
	// carried onto a worktree whose only check of one function is a fuzz
	// target.
	owed, err := untriedCases(worktree)
	if err != nil {
		t.Fatalf("reading untried cases: %v", err)
	}
	outcome := checkCaseCoverage(worktree)
	if (len(owed) == 0) != outcome.Held {
		t.Fatalf("the ask says %d function(s) owe cases and the gate says "+
			"held=%t. Gate detail: %s", len(owed), outcome.Held, outcome.Detail)
	}
}

// TestPIPE163l_ControlFuzzTargetsReplayTheirSeedCorpusUnderDashRun is the
// control the unification rests on.
//
// The claim being controlled is narrow and load-bearing: that stage 11's
// runNamedTests would report a real verdict, not a refusal, if a fuzz
// target's name were ever handed to it, and that a benchmark's name would be
// refused. namedTestsCouldNotRun establishes a run positively, from an `ok`
// line without `[no tests to run]`, so the question is exactly what `go test`
// prints for each kind of name.
//
// The outputs below were captured from a real module built for this purpose
// rather than assumed. Re-derive them by running `go test -count=1 -run
// '^(FuzzX)$'` against a package declaring one; the fuzz case prints a plain
// `ok` line and `-v` shows `=== RUN FuzzX/seed#0`, while the benchmark case
// prints `ok ... [no tests to run]`.
func TestPIPE163l_ControlFuzzTargetsReplayTheirSeedCorpusUnderDashRun(t *testing.T) {
	for _, test := range []struct {
		name    string
		output  string
		refused bool
	}{
		{
			"a fuzz target selected by -run replays its seed corpus",
			"ok  \trunprobe\t0.118s\n",
			false,
		},
		{
			"a benchmark selected by -run matches nothing",
			"ok  \trunprobe\t0.063s [no tests to run]\n",
			true,
		},
		{
			"an ordinary test selected by -run runs",
			"ok  \trunprobe\t0.081s\n",
			false,
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			why := namedTestsCouldNotRun(test.output)
			if (why != "") != test.refused {
				t.Errorf("namedTestsCouldNotRun refused=%t (%q), want %t; the "+
					"-run semantics the naming/executable split rests on have "+
					"changed", why != "", why, test.refused)
			}
		})
	}
}

// TestPIPE163l_TheWholeSourceMatcherIsShallowByPolicyAndSaysSo keeps K4 from
// being rediscovered as a defect.
//
// caseIsTried matches candidate shapes against the whole concatenated test
// source, with no attribution of a literal to the test that wrote it. A
// literal written for one function therefore satisfies a shape owed by
// another. That is deliberate — resolving argument positions through the call
// graph is what the mutation stage is for, and the failure mode of being
// shallow is counting a case as covered rather than demanding a test that
// already exists — but it is only defensible while it is written down, so
// every consumer of the shared parse has to state it.
func TestPIPE163l_TheWholeSourceMatcherIsShallowByPolicyAndSaysSo(t *testing.T) {
	// Two functions of identical shape, one of them exercised over a ladder
	// and the other on a single value.
	worktree := testedNamesFixture(t, map[string]string{
		"main.go": "package main\n\nimport \"fmt\"\n\n" +
			"// Left reports the sign of value.\n" +
			"func Left(value int) string {\n" +
			"\tif value < 0 {\n\t\treturn \"negative\"\n\t}\n" +
			"\treturn \"positive\"\n}\n\n" +
			"// Right reports the sign of value too.\n" +
			"func Right(value int) string {\n" +
			"\tif value < 0 {\n\t\treturn \"negative\"\n\t}\n" +
			"\treturn \"positive\"\n}\n\n" +
			"func main() {\n\tfmt.Println(Left(1), Right(1))\n}\n",
		"main_test.go": "package main\n\nimport (\n\t\"math\"\n\t\"testing\"\n)\n\n" +
			"func TestLeft(t *testing.T) {\n" +
			"\tfor _, value := range []int{-1, 0, 1, 42, math.MinInt, math.MaxInt} {\n" +
			"\t\tif Left(value) == \"\" {\n\t\t\tt.Fatal(\"empty\")\n\t\t}\n\t}\n}\n\n" +
			"func TestRight(t *testing.T) {\n" +
			"\tif Right(1) == \"\" {\n\t\tt.Fatal(\"empty\")\n\t}\n}\n",
	})

	owed, err := untriedCases(worktree)
	if err != nil {
		t.Fatalf("reading untried cases: %v", err)
	}
	// Right is exercised on exactly one value and owes the same ladder Left
	// does. It is TestLeft's literals, visible to the matcher through the
	// concatenated source, that clear Right's shapes.
	if len(owed["Right"]) > 0 {
		t.Errorf("Right owes %d case(s) despite TestLeft's literals being "+
			"visible to the whole-source matcher; the documented shallowness "+
			"is gone and every consumer's Interface block now overstates "+
			"it: %v", len(owed["Right"]), owed["Right"])
	}

	// The policy is only defensible while it is stated. Every consumer of the
	// shared parse names the whole-source matcher, either to declare that it
	// applies to them or to declare that it does not, and names the
	// projection it reads — which is the other half of the same statement,
	// because "shallow over the whole source" and "gated by which entry
	// points reach this function" are the two limits together.
	for _, consumer := range []string{
		"agent_stage_cases.go",
		"agent_stage_completeness.go",
		"agent_stage_unit_verification.go",
	} {
		for _, claim := range []string{"whole-source", "PROJECTION"} {
			if !interfaceBlocksInFileMention(t, consumer, claim) {
				t.Errorf("%s consumes the shared test-entry-point parse "+
					"without stating %q in an Interface block", consumer, claim)
			}
		}
	}
}

// interfaceBlocksInFileMention reports whether any "Interface (PIPE-163l)"
// doc block in the named coordinator source file contains the phrase.
//
// The block is taken to run from its heading to the declaration it documents,
// which is how every one of them is written: an unbroken comment group ending
// at a func or type line.
func interfaceBlocksInFileMention(t *testing.T, file, phrase string) bool {
	t.Helper()
	source, err := os.ReadFile(file)
	if err != nil {
		t.Fatalf("reading %s: %v", file, err)
	}
	const heading = "Interface (PIPE-163l)"
	remaining := string(source)
	for {
		start := strings.Index(remaining, heading)
		if start < 0 {
			return false
		}
		remaining = remaining[start:]
		block := remaining
		for index, line := range strings.Split(remaining, "\n") {
			if index > 0 && !strings.HasPrefix(strings.TrimSpace(line), "//") {
				block = strings.Join(strings.Split(remaining, "\n")[:index], "\n")
				break
			}
		}
		if strings.Contains(strings.ToLower(block), strings.ToLower(phrase)) {
			return true
		}
		remaining = remaining[len(heading):]
	}
}

// declarationNameOf strips the file qualifier findCompletenessGaps adds, so a
// reported gap can be compared against a bare declaration name.
func declarationNameOf(where string) string {
	if index := strings.LastIndex(where, ":"); index >= 0 {
		return where[index+1:]
	}
	return where
}
