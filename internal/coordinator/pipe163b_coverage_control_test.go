package coordinator

import (
	"strings"
	"testing"
)

// PIPE-163b, stages 22-25 (control-obligations, control-tests, control-flow,
// path-coverage). Path-coverage churned every rung of the 1-6 ascent, and the
// shapes below are what it churned on: a gate that measured nothing and then
// described the source as though it had measured everything, and skips a hard
// gate cannot use.

// coverageFixtureAttribution is one run answerable for lines 3 to 7 of one
// file, which is all the changed-line arithmetic needs.
func coverageFixtureAttribution(file string) changeAttribution {
	return changeAttribution{
		Established:  true,
		BaseRevision: "0000000000000000000000000000000000000000",
		Ranges: map[string][]changedLineRange{
			file: {{Start: 3, End: 7}},
		},
	}
}

// TestPIPE163b_AChangedFileTheProfileNeverMentionsIsNotNothingToMeasure is the
// silent-drop defect.
//
// coverageOverChangedLines resolves each changed file against the profile and
// moves on when it finds no match. A changed file the coverage run never
// instrumented — a package with no test binary of its own, which is exactly
// what the narrowed selection produces for a package whose tests live
// elsewhere — therefore contributes no coverable lines, no uncovered lines,
// and no trace at all.
//
// The verdict built on that reads "this run changed no line a test could
// exercise", which is a claim about the source and is false: the run changed
// five lines and nothing measured them. A gate that cannot see a file has to
// say so, because "we did not look here" and "there was nothing here" are the
// two readings a reviewer cannot afford to have collapsed into one.
func TestPIPE163b_AChangedFileTheProfileNeverMentionsIsNotNothingToMeasure(t *testing.T) {
	worktree := t.TempDir()
	attribution := coverageFixtureAttribution("cmd/report/main.go")
	// A profile that instrumented a different file entirely.
	profile := "mode: set\ncodeflux.test/workspace/other/lib.go:3.20,5.10 2 1\n"

	outcome := evaluateCoverageProfileContent(worktree, attribution, profile)

	if !outcome.Skipped {
		t.Fatalf("nothing was measured, so this cannot be a verdict: %+v", outcome)
	}
	if strings.Contains(outcome.Detail, "changed no line") {
		t.Errorf("the run changed five lines; a skip saying it changed none "+
			"describes the source wrongly: %q", outcome.Detail)
	}
	if !strings.Contains(outcome.Detail, "cmd/report/main.go") {
		t.Errorf("the skip does not name the file nothing measured: %q",
			outcome.Detail)
	}
	unmeasured, recorded := outcome.Evidence["unmeasured_changed_files"].([]string)
	if !recorded || len(unmeasured) != 1 {
		t.Errorf("the unmeasured files must be evidence a reader can re-check, "+
			"got %v", outcome.Evidence["unmeasured_changed_files"])
	}
}

// TestPIPE163b_EveryCoverageSkipCarriesTheAuthorityTheBundleAccepts is the
// fail-closed half.
//
// path-coverage is a hard gate, and the evidence bundle fails a run closed on
// a hard gate that recorded a bare runtime skip (rung 145). Both of this
// stage's skips were bare: one carried rich evidence and no authority, the
// other carried no evidence at all.
func TestPIPE163b_EveryCoverageSkipCarriesTheAuthorityTheBundleAccepts(t *testing.T) {
	worktree := t.TempDir()
	attribution := coverageFixtureAttribution("cmd/report/main.go")

	for _, test := range []struct {
		name    string
		profile string
	}{
		{"nothing instrumented the changed file", "mode: set\n"},
		{"the changed lines are not statements", "mode: set\ncmd/report/main.go:20.1,22.2 1 1\n"},
	} {
		t.Run(test.name, func(t *testing.T) {
			outcome := evaluateCoverageProfileContent(worktree, attribution, test.profile)
			if !outcome.Skipped {
				t.Fatalf("expected a skip, got %+v", outcome)
			}
			if authority, _ := outcome.Evidence["skip_authority"].(string); authority == "" {
				t.Errorf("a hard gate skip with no authority fails the "+
					"evidence bundle closed: %+v", outcome.Evidence)
			}
			if outcome.Evidence["population"] == nil ||
				outcome.Evidence["established_by"] == nil {
				t.Errorf("the skip does not name the population it examined "+
					"or how it was established: %+v", outcome.Evidence)
			}
		})
	}
}

// TestPIPE163b_ControlFlowSkipCarriesItsEmptyPopulationAuthority is the same
// rule at stage 24.
//
// A program that takes no decision has no path to check, and that is a
// mechanically established empty population rather than a gate declining to
// run. It was recorded as a bare skip, which the bundle refuses.
func TestPIPE163b_ControlFlowSkipCarriesItsEmptyPopulationAuthority(t *testing.T) {
	worktree := testedNamesFixture(t, map[string]string{
		"main.go": "package main\n\nimport \"fmt\"\n\n" +
			"func greet() string {\n\treturn \"hello\"\n}\n\n" +
			"func main() {\n\tfmt.Println(greet())\n}\n",
		"main_test.go": "package main\n\nimport \"testing\"\n\n" +
			"func TestGreet(t *testing.T) {\n" +
			"\tif greet() != \"hello\" {\n\t\tt.Fatal(\"wrong\")\n\t}\n}\n",
	})

	outcome := checkControlFlow(worktree)
	if !outcome.Skipped {
		t.Fatalf("a branch-free program has no path to check: %+v", outcome)
	}
	if outcome.Evidence["skip_authority"] != "mechanically-established-empty-population" {
		t.Errorf("a hard gate skip with no typed authority fails the bundle "+
			"closed: %+v", outcome.Evidence)
	}
}

// TestPIPE163b_TheCoverageAskNeverGoesSilentWhileItsGateStaysHard applies the
// K7 finding to stage 25.
//
// Coverage is better defended than the case ladder was: a debt set that
// changes re-opens the ask, so ordinary progress is never silenced. What is
// left is the identical shape cases had — the SAME uncovered lines three
// rounds running, after which nothing is said and the hard gate keeps
// failing. The remedy is the one decideCaseRefinement already uses: bound the
// teaching, never the debt.
func TestPIPE163b_TheCoverageAskNeverGoesSilentWhileItsGateStaysHard(t *testing.T) {
	const same = "abc123"
	for _, test := range []struct {
		name        string
		uncovered   int
		rounds      int
		fingerprint string
		current     string
		want        coverageRefinement
	}{
		{"nothing uncovered", 0, 0, "", "", coverageRefinementNone},
		{"first round instructs", 3, 0, "", same, coverageRefinementInstruct},
		{"debt that changed instructs again", 3, coverageRoundBackstop + 2, "older", same, coverageRefinementInstruct},
		{"identical debt at the cap is named, not taught", 3, coverageRoundBackstop, same, same, coverageRefinementRemind},
		{"identical debt far past the cap is still named", 3, coverageRoundBackstop + 9, same, same, coverageRefinementRemind},
	} {
		t.Run(test.name, func(t *testing.T) {
			got := decideCoverageRefinement(
				test.uncovered, test.rounds, test.fingerprint, test.current)
			if got != test.want {
				t.Fatalf("decideCoverageRefinement(%d, %d, %q, %q) = %d, want %d",
					test.uncovered, test.rounds, test.fingerprint, test.current,
					got, test.want)
			}
		})
	}
}

// TestPIPE163b_TheCoverageReminderNamesTheGateWithoutRepeatingTheInstruction
// keeps the backstop worth having: the reminder carries which gate and where,
// and none of the instruction the run has already been shown three times.
func TestPIPE163b_TheCoverageReminderNamesTheGateWithoutRepeatingTheInstruction(t *testing.T) {
	uncovered := []string{
		"cmd/report/main.go:12",
		"cmd/report/main.go:13",
		"internal/lib/parse.go:40",
	}
	reminder := uncoveredLineReminder(uncovered)

	for _, wanted := range []string{"path-coverage", "hard gate", "3"} {
		if !strings.Contains(reminder, wanted) {
			t.Errorf("the reminder does not carry %q: %q", wanted, reminder)
		}
	}
	if !strings.Contains(reminder, "cmd/report/main.go:12") {
		t.Errorf("the reminder does not say where the debt is: %q", reminder)
	}
	if len(reminder) >= len(uncoveredLineInstruction(uncovered)) {
		t.Errorf("the reminder is not cheaper than the instruction it "+
			"replaces (%d vs %d bytes)", len(reminder),
			len(uncoveredLineInstruction(uncovered)))
	}
}
