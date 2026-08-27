package coordinator

import (
	"strings"
	"testing"

	"codeflux.dev/codeflux/internal/pipeline"
)

// composeAndParts is the fixture module shared across this file's tests: A
// and B are atoms (they call nothing else produced), and Combine is the one
// molecule (it calls both). Every test below writes this module plus a
// different test file over it, so the only thing that varies between cases
// is what the tests actually exercise.
const composeAndParts = "package main\n\n" +
	"// A doubles value.\nfunc A(value int) int { return value * 2 }\n\n" +
	"// B negates value.\nfunc B(value int) int { return -value }\n\n" +
	"// Combine composes A and B; joining them cancels A's doubling back to\n" +
	"// value itself, which is the property a test over the composition can\n" +
	"// state and a test over either part alone cannot.\n" +
	"func Combine(value int) int { return A(value) + B(value) }\n\n" +
	"func main() {}\n"

// TestPIPE027_CompositionObligationWithAQualifyingPropertyIsSatisfied covers
// the happy path: a table-driven test that calls the molecule's own name
// directly satisfies the composition obligation Combine raises.
func TestPIPE027_CompositionObligationWithAQualifyingPropertyIsSatisfied(t *testing.T) {
	worktree := writeWorktree(t, map[string]string{
		"cmd/thing/main.go": composeAndParts,
		"cmd/thing/main_test.go": "package main\n\nimport \"testing\"\n\n" +
			"func TestCombineIsIdentityOverItsRange(t *testing.T) {\n" +
			"\tfor _, value := range []int{1, 2, 3, -5, 0} {\n" +
			"\t\tif got := Combine(value); got != value {\n" +
			"\t\t\tt.Fatalf(\"Combine(%d) = %d, want %d\", value, got, value)\n" +
			"\t\t}\n\t}\n}\n",
	})
	outcome := checkMoleculePropertyTests(worktree)
	if !outcome.Held {
		t.Fatalf("a table-driven test that calls the molecule directly should "+
			"satisfy its composition obligation, got held=%t skipped=%t: %s",
			outcome.Held, outcome.Skipped, outcome.Detail)
	}
	satisfied, _ := outcome.Evidence["satisfied_molecules"].([]string)
	if len(satisfied) != 1 || satisfied[0] != "Combine" {
		t.Errorf("evidence does not credit Combine as satisfied: %#v", outcome.Evidence["satisfied_molecules"])
	}
}

// TestPIPE027_CompositionObligationWithNoPropertyFailsNamingIt covers the
// zero-properties case: nothing in the suite ever calls Combine at all, so
// its composition obligation has no property stated over it, and the
// failure names the obligation rather than reporting a bare "no" the run
// cannot act on.
func TestPIPE027_CompositionObligationWithNoPropertyFailsNamingIt(t *testing.T) {
	worktree := writeWorktree(t, map[string]string{
		"cmd/thing/main.go": composeAndParts,
		"cmd/thing/main_test.go": "package main\n\nimport \"testing\"\n\n" +
			"func TestParts(t *testing.T) {\n" +
			"\tif A(2) != 4 {\n\t\tt.Fatal(\"A is wrong\")\n\t}\n" +
			"\tif B(2) != -2 {\n\t\tt.Fatal(\"B is wrong\")\n\t}\n}\n",
	})
	outcome := checkMoleculePropertyTests(worktree)
	if outcome.Held {
		t.Fatal("a suite that never calls the molecule was reported as satisfying its obligation")
	}
	if !strings.Contains(outcome.Detail, "Combine") {
		t.Errorf("the failure does not name the open obligation: %q", outcome.Detail)
	}
}

// TestPIPE027_APropertyOverOnlyOnePartDoesNotSatisfyTheCompositionObligation
// is the discriminator this ticket exists to prove: a table-driven test —
// so it is genuinely a property, not a single example — that ranges over
// cases for A alone, and never calls Combine, must not be credited as a
// property of the composition. It is an atom property wearing a molecule's
// obligation, which is exactly what "stated over the composition rather
// than over its parts" rules out.
func TestPIPE027_APropertyOverOnlyOnePartDoesNotSatisfyTheCompositionObligation(t *testing.T) {
	worktree := writeWorktree(t, map[string]string{
		"cmd/thing/main.go": composeAndParts,
		"cmd/thing/main_test.go": "package main\n\nimport \"testing\"\n\n" +
			"func TestAOverASetOfCases(t *testing.T) {\n" +
			"\tfor _, value := range []int{1, 2, 3} {\n" +
			"\t\tif A(value) != value*2 {\n\t\t\tt.Fatalf(\"A(%d)\", value)\n\t\t}\n\t}\n}\n",
	})
	outcome := checkMoleculePropertyTests(worktree)
	if outcome.Held {
		t.Fatal("a table-driven test over a single part alone was credited as a composition property")
	}
	open, _ := outcome.Evidence["open_molecules"].([]string)
	if len(open) != 1 || open[0] != "Combine" {
		t.Errorf("Combine should still be reported open: %#v", outcome.Evidence["open_molecules"])
	}
	// The same fixture proves the check does not merely require "any table
	// somewhere in the suite": checkPropertyTests (the atom-level gate) would
	// hold on this exact worktree, because a table-driven test does exist.
	// This stage must disagree, because that table is over a part.
	if atomLevel := checkPropertyTests(worktree); !atomLevel.Held {
		t.Fatalf("fixture sanity: expected the atom-level property gate to "+
			"hold here so the contrast is real, got held=%t: %s",
			atomLevel.Held, atomLevel.Detail)
	}
}

// TestPIPE027_NoMoleculesReportsHonestlyRatherThanFailing covers a program
// with nothing composed: there is no composition obligation to have a
// property over, and the gate must say so rather than recording a failure
// no run could ever have avoided.
func TestPIPE027_NoMoleculesReportsHonestlyRatherThanFailing(t *testing.T) {
	worktree := writeWorktree(t, map[string]string{
		"cmd/thing/main.go": "package main\n\n" +
			"// A doubles value.\nfunc A(value int) int { return value * 2 }\n\n" +
			"func main() {}\n",
		"cmd/thing/main_test.go": "package main\n\nimport \"testing\"\n\n" +
			"func TestAOverASetOfCases(t *testing.T) {\n" +
			"\tfor _, value := range []int{1, 2, 3} {\n" +
			"\t\tif A(value) != value*2 {\n\t\t\tt.Fatalf(\"A(%d)\", value)\n\t\t}\n\t}\n}\n",
	})
	outcome := checkMoleculePropertyTests(worktree)
	if outcome.Held {
		t.Fatal("a program with no molecule should not report a held composition property")
	}
	if !outcome.Skipped {
		t.Fatalf("a program with no molecule should report skipped, not failed: held=%t skipped=%t: %s",
			outcome.Held, outcome.Skipped, outcome.Detail)
	}
}

// TestPIPE027_StageIsFortyNineAndWiredIntoTheFlowsOwnTables pins the stage's
// position and its bindings in the tables docs/plan.md §33 and PIPE-058/
// PIPE-059/MEM-074 established for every other stage, the same shape
// pipe085_stage_position_test.go pins for StageDifficultyRating.
func TestPIPE027_StageIsFortyNineAndWiredIntoTheFlowsOwnTables(t *testing.T) {
	stage, found := pipeline.StageByNumber(pipeline.StageMoleculePropertyTests)
	if !found {
		t.Fatal("StageMoleculePropertyTests is not in pipeline.Flow")
	}
	if pipeline.StageMoleculePropertyTests != 49 {
		t.Fatalf("StageMoleculePropertyTests = %d, want 49", pipeline.StageMoleculePropertyTests)
	}
	if stage.Name != "molecule-property-tests" {
		t.Fatalf("stage 49 is named %q, want molecule-property-tests", stage.Name)
	}
	if _, bound := pipeline.CheckFor(pipeline.StageMoleculePropertyTests); !bound {
		t.Error("stage 49 has no entry in pipeline.Checks")
	}
	if _, bound := pipeline.RequirementFor(pipeline.StageMoleculePropertyTests); !bound {
		t.Error("stage 49 has no entry in pipeline.Requirements")
	}
	if _, bound := pipeline.ResourceClassFor(pipeline.StageMoleculePropertyTests); !bound {
		t.Error("stage 49 has no entry in pipeline.ResourceClasses")
	}
	if _, bound := pipeline.CaptureClassFor(pipeline.StageMoleculePropertyTests); !bound {
		t.Error("stage 49 has no entry in pipeline.CaptureIndex")
	}
	if phase, bound := pipeline.PhaseOf(pipeline.StageMoleculePropertyTests); !bound || phase != pipeline.PhaseMolecules {
		t.Errorf("stage 49 phase = %q, bound=%t, want %q", phase, bound, pipeline.PhaseMolecules)
	}
	if _, declared := refinementGates[stage.Name]; !declared {
		t.Error("molecule-property-tests is not declared in refinementGates")
	}
}
