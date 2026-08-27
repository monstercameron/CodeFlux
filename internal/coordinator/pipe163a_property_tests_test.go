package coordinator

import (
	"strings"
	"testing"
)

// PIPE-163a, stage 9 (atom-property-tests). These pin checkPropertyTests'
// contract at the three points the rung 1-7 ascent showed it deciding
// wrongly: which functions give the run an input space, whether an
// examined-and-empty obligation set is a decided verdict, and whether the
// failure names something the next attempt can act on.

// TestPIPE163a_PropertyGateReadsInputsOfHelpersMainDoesNotCall is the
// rung-156 inverse failure: the stage reported that none of seventeen
// functions carried variable data.
//
// The population was drawn through needsOwnTest, which answers a different
// question — who owes a direct unit test of their own. A private helper does
// not owe one, so a program whose only boundary takes no arguments hid every
// input space it had behind that filter, and the stage recorded "the produced
// functions were read and none takes variable data" about a program with a
// []int parameter in it. That sentence is a claim about the source, and it
// was false.
//
// One tabular test anywhere in the suite still discharges the gate, so
// widening the population does not manufacture a per-function obligation; it
// only stops the gate from excusing a suite that owed a property.
func TestPIPE163a_PropertyGateReadsInputsOfHelpersMainDoesNotCall(t *testing.T) {
	worktree := testedNamesFixture(t, map[string]string{
		"go.mod": "module codeflux.test/property163a\n\ngo 1.26.0\n",
		"main.go": "package main\n\nimport \"fmt\"\n\n" +
			"func total(amounts []int) int {\n\tsum := 0\n" +
			"\tfor _, amount := range amounts {\n\t\tsum += amount\n\t}\n" +
			"\treturn sum\n}\n\n" +
			"func run() error {\n\tfmt.Println(total([]int{1, 2}))\n\treturn nil\n}\n\n" +
			"func main() {\n\t_ = run()\n}\n",
		"main_test.go": "package main\n\nimport \"testing\"\n\n" +
			"func TestTotal(t *testing.T) {\n" +
			"\tif total([]int{1, 2}) != 3 {\n\t\tt.Fatal(\"wrong\")\n\t}\n}\n",
	})

	outcome := checkPropertyTests(worktree)
	if outcome.Held || outcome.Skipped {
		t.Fatalf("a []int parameter is an input space whoever calls it, so a "+
			"suite of one example over it is the defect this gate exists to "+
			"name, got held=%t skipped=%t: %s",
			outcome.Held, outcome.Skipped, outcome.Detail)
	}
}

// TestPIPE163a_PropertyFailureNamesTheFunctionsWhoseInputsCouldVary is the
// actionable-cause half.
//
// The failure detail is what propertyTestInstruction hands the next attempt,
// and it said only that every test checks one example. A run holding
// seventeen functions is then told a property is missing and not told what it
// would be a property of, which is the shape a run loops on: it revises a
// test file, the same sentence comes back, and nothing in it distinguishes
// the attempt that was closer.
func TestPIPE163a_PropertyFailureNamesTheFunctionsWhoseInputsCouldVary(t *testing.T) {
	worktree := testedNamesFixture(t, map[string]string{
		"go.mod": "module codeflux.test/property163a\n\ngo 1.26.0\n",
		"lib.go": "package lib\n\n" +
			"// Total adds every amount it is given.\n" +
			"func Total(amounts []int) int {\n\tsum := 0\n" +
			"\tfor _, amount := range amounts {\n\t\tsum += amount\n\t}\n" +
			"\treturn sum\n}\n\n" +
			"// Describe names a total.\n" +
			"func Describe(label string, amount int) string {\n" +
			"\treturn label\n}\n",
		"lib_test.go": "package lib\n\nimport \"testing\"\n\n" +
			"func TestTotal(t *testing.T) {\n" +
			"\tif Total([]int{1, 2}) != 3 {\n\t\tt.Fatal(\"wrong\")\n\t}\n}\n",
	})

	outcome := checkPropertyTests(worktree)
	if outcome.Held || outcome.Skipped {
		t.Fatalf("a single-example suite over two functions with input spaces "+
			"must fail: %+v", outcome)
	}
	for _, named := range []string{"Total", "Describe"} {
		if !strings.Contains(outcome.Detail, named) {
			t.Errorf("the failure does not name %s, so the next attempt is "+
				"told a property is missing and not what it would be a "+
				"property of: %q", named, outcome.Detail)
		}
	}
	candidates, _ := outcome.Evidence["functions_with_variable_data"].([]string)
	if len(candidates) != 2 {
		t.Errorf("the evidence should carry the same candidates the detail "+
			"names, got %v", candidates)
	}
}

// TestPIPE163a_PropertyGateHoldsVacuouslyWhenNoInputSpaceExists keeps the
// widened population from turning into the rung-1 churn it replaced.
//
// A program that prints a constant has no set of values for a property to
// range over, and the verdict there is a decided vacuous pass rather than a
// runtime skip — the evidence bundle fails a hard gate closed on the latter
// (rung 145). property_tests_no_input_space_test.go's two fixtures assert the
// same rule from the other side.
func TestPIPE163a_PropertyGateHoldsVacuouslyWhenNoInputSpaceExists(t *testing.T) {
	worktree := testedNamesFixture(t, map[string]string{
		"go.mod": "module codeflux.test/property163a\n\ngo 1.26.0\n",
		"main.go": "package main\n\nimport \"fmt\"\n\n" +
			"func greet() string {\n\treturn \"hello\"\n}\n\n" +
			"func main() {\n\tfmt.Println(greet())\n}\n",
		"main_test.go": "package main\n\nimport \"testing\"\n\n" +
			"func TestGreet(t *testing.T) {\n" +
			"\tif greet() != \"hello\" {\n\t\tt.Fatal(\"wrong\")\n\t}\n}\n",
	})

	outcome := checkPropertyTests(worktree)
	if !outcome.Held || outcome.Skipped {
		t.Fatalf("an examined-and-empty property obligation set is a decided "+
			"vacuous verdict, not a skip: %+v", outcome)
	}
	if examined, _ := outcome.Evidence["functions_examined"].(int); examined == 0 {
		t.Errorf("the vacuous pass claims the produced functions were read, "+
			"so the count it read must be evidence: %+v", outcome.Evidence)
	}
}

// TestPIPE163a_AFuzzTargetStatesAPropertyOverASetOfInputs is the loop
// TestAUDIT009f2's flow reproduces without a provider.
//
// Its program is two functions and a suite that already contains
// FuzzReviewLine: f.Add for seeds, f.Fuzz asserting that a present argument
// always comes back with the "review: " prefix. That is a statement which
// stays true as the input varies over a generated set — the definition
// propertyTestInstruction gives when it asks for one, and a stronger form of
// it than the table the instruction shows.
//
// The stage counted only Test-prefixed declarations, so the run was told "no
// test states a property over a set of inputs" with the property sitting in
// the same file. There is nothing the demand asks for that the suite does not
// already do, so revising the suite cannot change the verdict: the attempt
// edits files, the identical sentence returns, and the run spends its
// ceiling. A correct program must not be able to loop on a gate forever.
func TestPIPE163a_AFuzzTargetStatesAPropertyOverASetOfInputs(t *testing.T) {
	worktree := testedNamesFixture(t, map[string]string{
		"go.mod": "module codeflux.test/property163a\n\ngo 1.26.0\n",
		"main.go": "package main\n\n" +
			"import (\n\t\"errors\"\n\t\"fmt\"\n\t\"os\"\n)\n\n" +
			"func reviewLine(args []string) (string, error) {\n" +
			"\tif len(args) < 1 {\n" +
			"\t\treturn \"\", errors.New(\"missing required name argument\")\n\t}\n" +
			"\treturn \"review: \" + args[0], nil\n}\n\n" +
			"func main() {\n\tline, err := reviewLine(os.Args[1:])\n" +
			"\tif err != nil {\n\t\tos.Exit(1)\n\t}\n\tfmt.Println(line)\n}\n",
		"main_test.go": "package main\n\nimport \"testing\"\n\n" +
			"func TestReviewLinePresent(t *testing.T) {\n" +
			"\tgot, err := reviewLine([]string{\"world\"})\n" +
			"\tif err != nil || got != \"review: world\" {\n" +
			"\t\tt.Fatalf(\"reviewLine([world]) = %q, %v\", got, err)\n\t}\n}\n\n" +
			"func FuzzReviewLine(f *testing.F) {\n" +
			"\tf.Add(\"world\")\n\tf.Add(\"\")\n" +
			"\tf.Fuzz(func(t *testing.T, arg string) {\n" +
			"\t\tgot, err := reviewLine([]string{arg})\n" +
			"\t\tif err != nil || got != \"review: \"+arg {\n" +
			"\t\t\tt.Fatalf(\"reviewLine([%q]) = %q\", arg, got)\n\t\t}\n\t})\n}\n",
	})

	outcome := checkPropertyTests(worktree)
	if !outcome.Held {
		t.Fatalf("a fuzz target asserts a relationship across a generated set "+
			"of inputs, which is the property this gate asks for: %+v", outcome)
	}
	if over, _ := outcome.Evidence["over_a_set_of_cases"].(int); over == 0 {
		t.Errorf("the fuzz target was not counted as examining a set: %+v",
			outcome.Evidence)
	}
}

// TestPIPE163a_PropertyGateDoesNotDemandAPropertyOverAnOutputSink is the
// direction rule, restated over the shape the widened population newly
// reaches: an unexported writer-only helper.
//
// Varying an io.Writer varies where output goes, not what the function is
// given, so it is not an input space — and a run handed one owes no property.
// Without this the widening would re-open rung 1's thirteen-patch loop for
// every program that pushed its effects to the edge.
func TestPIPE163a_PropertyGateDoesNotDemandAPropertyOverAnOutputSink(t *testing.T) {
	worktree := testedNamesFixture(t, map[string]string{
		"go.mod": "module codeflux.test/property163a\n\ngo 1.26.0\n",
		"main.go": "package main\n\nimport (\n\t\"fmt\"\n\t\"io\"\n\t\"os\"\n)\n\n" +
			"func writeGreeting(w io.Writer) error {\n" +
			"\t_, err := fmt.Fprintln(w, \"hello\")\n\treturn err\n}\n\n" +
			"func main() {\n\t_ = writeGreeting(os.Stdout)\n}\n",
		"main_test.go": "package main\n\n" +
			"import (\n\t\"bytes\"\n\t\"testing\"\n)\n\n" +
			"func TestWriteGreeting(t *testing.T) {\n" +
			"\tif err := writeGreeting(&bytes.Buffer{}); err != nil {\n" +
			"\t\tt.Fatal(err)\n\t}\n}\n",
	})

	outcome := checkPropertyTests(worktree)
	if !outcome.Held || outcome.Skipped {
		t.Fatalf("an injected output sink is a destination, not an input "+
			"space, so this gate has nothing to demand: %+v", outcome)
	}
}
