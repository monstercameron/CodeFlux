package coordinator

import (
	"strings"
	"testing"
)

// PIPE-163k, stage 8 (atom-case-synthesis). These pin which functions
// synthesiseCases demands a case ladder from, and which rungs of that ladder a
// given function can actually be held to.
//
// The live case is TestAUDIT009f2's program. Its scripted model has three
// turns; from the fourth attempt on it returns "implementation complete" and
// writes nothing, so the worktree content is frozen while the sendback
// "2 function(s) have inputs nothing tries" repeats. Every demand this stage
// makes of that frozen content therefore has to be justified on its own
// terms — there is no revision coming that could satisfy an unjustified one.

// auditReviewProgramFixture reproduces that program and its suite: the two
// functions, both branches, the fuzz target, both benchmarks. Written here
// rather than shared with the engine fixture so this stays a unit test over
// the stage, but kept faithful to it, because what is under test is the
// verdict this stage reaches on exactly that content.
func auditReviewProgramFixture(t *testing.T) string {
	t.Helper()
	return testedNamesFixture(t, map[string]string{
		"main.go": "package main\n\n" +
			"import (\n\t\"errors\"\n\t\"fmt\"\n\t\"io\"\n\t\"os\"\n)\n\n" +
			"// reviewLine decodes the first argument into the review line.\n" +
			"func reviewLine(args []string) (string, error) {\n" +
			"\tif len(args) < 1 {\n" +
			"\t\treturn \"\", errors.New(\"missing required name argument\")\n\t}\n" +
			"\treturn \"review: \" + args[0], nil\n}\n\n" +
			"// writeReviewLine writes line to w, terminated by a newline.\n" +
			"func writeReviewLine(w io.Writer, line string) error {\n" +
			"\t_, err := fmt.Fprintln(w, line)\n\treturn err\n}\n\n" +
			"func main() {\n" +
			"\tline, err := reviewLine(os.Args[1:])\n" +
			"\tif err == nil {\n\t\terr = writeReviewLine(os.Stdout, line)\n\t}\n" +
			"\tif err != nil {\n\t\tfmt.Fprintln(os.Stderr, err)\n\t\tos.Exit(1)\n\t}\n}\n",
		"main_test.go": "package main\n\n" +
			"import (\n\t\"bytes\"\n\t\"errors\"\n\t\"fmt\"\n\t\"strings\"\n\t\"testing\"\n)\n\n" +
			"func TestReviewLinePresent(t *testing.T) {\n" +
			"\tgot, err := reviewLine([]string{\"world\"})\n" +
			"\tif err != nil || got != \"review: world\" {\n" +
			"\t\tt.Fatalf(\"reviewLine([world]) = %q, %v\", got, err)\n\t}\n}\n\n" +
			"func TestReviewLineMissing(t *testing.T) {\n" +
			"\tif _, err := reviewLine(nil); err == nil {\n" +
			"\t\tt.Fatal(\"reviewLine(nil) error = nil, want an error\")\n\t}\n}\n\n" +
			"func FuzzReviewLine(f *testing.F) {\n" +
			"\tf.Add(\"world\")\n\tf.Add(\"\")\n" +
			"\tf.Fuzz(func(t *testing.T, arg string) {\n" +
			"\t\tgot, err := reviewLine([]string{arg})\n" +
			"\t\tif err != nil || got != \"review: \"+arg {\n" +
			"\t\t\tt.Fatalf(\"reviewLine([%q]) = %q\", arg, got)\n\t\t}\n\t})\n}\n\n" +
			"func BenchmarkReviewLine(b *testing.B) {\n" +
			"\tfor _, size := range []int{1, 8, 64, 512} {\n" +
			"\t\targument := strings.Repeat(\"a\", size)\n" +
			"\t\tb.Run(fmt.Sprintf(\"size=%d\", size), func(b *testing.B) {\n" +
			"\t\t\tfor i := 0; i < b.N; i++ {\n" +
			"\t\t\t\t_, _ = reviewLine([]string{argument})\n" +
			"\t\t\t}\n\t\t})\n\t}\n}\n\n" +
			"func TestWriteReviewLineSucceeds(t *testing.T) {\n" +
			"\tvar buf bytes.Buffer\n" +
			"\tif err := writeReviewLine(&buf, \"review: world\"); err != nil {\n" +
			"\t\tt.Fatalf(\"writeReviewLine() error = %v\", err)\n\t}\n" +
			"\tif buf.String() != \"review: world\\n\" {\n" +
			"\t\tt.Fatalf(\"writeReviewLine() wrote %q\", buf.String())\n\t}\n}\n\n" +
			"type failingWriter struct{}\n\n" +
			"func (failingWriter) Write([]byte) (int, error) {\n" +
			"\treturn 0, errors.New(\"write failed\")\n}\n\n" +
			"func TestWriteReviewLineReportsWriteFailure(t *testing.T) {\n" +
			"\tif err := writeReviewLine(failingWriter{}, \"review: world\"); err == nil {\n" +
			"\t\tt.Fatal(\"writeReviewLine() error = nil, want a write failure\")\n\t}\n}\n",
	})
}

// TestPIPE163k_ACollectionNeverIteratedOwesNoElementRelationshipCases is the
// first half of the frozen sendback.
//
// reviewLine(args []string) reads len(args) and args[0]. It never traverses
// the slice, so no behaviour of its can depend on how many elements follow the
// first, on their order, or on whether any repeat — and the ladder demanded
// exactly those: []string{"a", "b", "c"} for several ordinary values and
// []string{"c", "a"} for order-sensitive behaviour. Two tests that cannot
// distinguish anything the function does, demanded of a suite that already
// tries both sides of the only decision it takes.
//
// The empty and single-element rungs stay. Those are the cardinality boundary
// the function does branch on, and dropping them would blind the stage to the
// missing-argument case that is the whole of reviewLine's failure path.
func TestPIPE163k_ACollectionNeverIteratedOwesNoElementRelationshipCases(t *testing.T) {
	worktree := auditReviewProgramFixture(t)

	owed, err := untriedCases(worktree)
	if err != nil {
		t.Fatalf("reading untried cases: %v", err)
	}
	if cases, still := owed["reviewLine"]; still {
		shapes := make([]string, 0, len(cases))
		for _, candidate := range cases {
			shapes = append(shapes, string(candidate.Class)+" "+candidate.Shape)
		}
		t.Errorf("reviewLine never iterates args, so it owes no case about "+
			"how its elements relate; still demanded: %s",
			strings.Join(shapes, "; "))
	}
}

// TestPIPE163k_AStraightLineSinkOwesNoInputLadder is the second half.
//
// writeReviewLine(w io.Writer, line string) error hands line to fmt.Fprintln
// and returns what that says. No branch, no loop, nothing parsed, and no
// result but the error: there is no path through it for an input shape to
// select and no value derived from line for a case to check. It was
// nonetheless owed the whole string ladder, and the two rungs its suite did
// not happen to contain — text with mixed separators, and a hundred-thousand
// character string — became half of "2 function(s) have inputs nothing tries".
//
// This is the rung-1 lesson in this stage's own terms. Stage 9 already
// declines to demand a property over an injected sink; the difference kept
// deliberately between the two stages is that a failure arriving through a
// dependency is still a case worth trying, and that case survives here: the
// error obligation is untouched, and writeReviewLine's failing-writer test is
// what discharges it.
func TestPIPE163k_AStraightLineSinkOwesNoInputLadder(t *testing.T) {
	worktree := auditReviewProgramFixture(t)

	functions, err := readProducedFunctions(worktree)
	if err != nil {
		t.Fatalf("parsing: %v", err)
	}
	corpus := synthesiseCases(functions)
	for _, candidate := range corpus["writeReviewLine"] {
		if candidate.Class == caseWrong {
			continue
		}
		t.Errorf("a straight-line sink returning only error owes no ladder "+
			"over its input, still synthesised: [%s] %s",
			candidate.Class, candidate.Shape)
	}
	if len(corpus["writeReviewLine"]) == 0 {
		t.Error("the failure-path obligation must survive: a writer that " +
			"refuses is still a case worth trying")
	}
}

// TestPIPE163k_TheFrozenAuditProgramReachesAVerdictItCanSatisfy is the win
// condition, stated as a unit test.
//
// From attempt four TestAUDIT009f2 writes nothing at all — its scripted model
// is out of turns and answers "implementation complete" — so this content is
// what every later attempt is judged on. A hard gate that cannot hold here
// cannot ever hold, and the run spends its ceiling discovering that.
func TestPIPE163k_TheFrozenAuditProgramReachesAVerdictItCanSatisfy(t *testing.T) {
	worktree := auditReviewProgramFixture(t)

	outcome := checkCaseCoverage(worktree)
	if !outcome.Held {
		t.Fatalf("a correct two-function program with both branches tested, a "+
			"fuzz target and two benchmarks cannot be told its inputs are "+
			"untried forever: %s", outcome.Detail)
	}
}

// TestPIPE163k_AnIteratingCollectionStillOwesItsElementCases is the control
// that keeps the traversal rule from becoming a hole.
//
// A function that ranges over its argument genuinely behaves differently on an
// empty slice, a one-element slice, several elements and a duplicate, and the
// ladder is the only stage that asks for those by name.
func TestPIPE163k_AnIteratingCollectionStillOwesItsElementCases(t *testing.T) {
	worktree := testedNamesFixture(t, map[string]string{
		"main.go": "package main\n\nimport \"fmt\"\n\n" +
			"// Total adds every amount it is given.\n" +
			"func Total(amounts []int) int {\n\tsum := 0\n" +
			"\tfor _, amount := range amounts {\n\t\tsum += amount\n\t}\n" +
			"\treturn sum\n}\n\n" +
			"func main() {\n\tfmt.Println(Total([]int{1}))\n}\n",
		"main_test.go": "package main\n\nimport \"testing\"\n\n" +
			"func TestTotal(t *testing.T) {\n" +
			"\tif Total([]int{1}) != 1 {\n\t\tt.Fatal(\"wrong\")\n\t}\n}\n",
	})

	functions, err := readProducedFunctions(worktree)
	if err != nil {
		t.Fatalf("parsing: %v", err)
	}
	corpus := synthesiseCases(functions)
	if len(corpus["Total"]) == 0 {
		t.Fatal("a function that ranges over its argument owes the ladder")
	}
	owed, err := untriedCases(worktree)
	if err != nil {
		t.Fatalf("reading untried cases: %v", err)
	}
	if len(owed["Total"]) == 0 {
		t.Error("a suite trying one one-element slice has not tried the " +
			"empty case, and this gate exists to say so")
	}
}
