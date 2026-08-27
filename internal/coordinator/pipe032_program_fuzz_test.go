package coordinator

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"codeflux.dev/codeflux/internal/pipeline"
)

// TestPIPE032_StageIsFiftyFour pins the assigned stage number and name, so a
// later edit to stages.go that silently renumbers or renames it is caught
// here rather than only by the pipeline package's own table tests.
func TestPIPE032_StageIsFiftyFour(t *testing.T) {
	if pipeline.StageProgramFuzz != 54 {
		t.Fatalf("StageProgramFuzz = %d, want 54", pipeline.StageProgramFuzz)
	}
	stage, found := pipeline.StageByNumber(pipeline.StageProgramFuzz)
	if !found {
		t.Fatal("stage 54 is not present in pipeline.Flow")
	}
	if stage.Name != "program-fuzz" {
		t.Fatalf("stage 54 is named %q, want %q", stage.Name, "program-fuzz")
	}
	check, found := pipeline.CheckFor(pipeline.StageProgramFuzz)
	if !found || check.Performer != "AgentExecution.checkProgramFuzz" {
		t.Fatalf("stage 54's Checks entry = %#v, found=%v", check, found)
	}
}

// TestPIPE032_SeededCrashingInputIsFoundAndReported proves the driver
// actually finds a defect, not only that it declines to report good
// behaviour.
//
// The fixture panics only when handed an argument longer than 4096 bytes.
// generateProgramFuzzCase's seed-sweep phase (iteration < len(programFuzz
// Corpus)) tries programFuzzCorpus[1] -- 8192 unmutated 'A' bytes -- as a
// bare argument at iteration 1, deterministically, on every run: this does
// not depend on the randomized mutation phase or on luck.
func TestPIPE032_SeededCrashingInputIsFoundAndReported(t *testing.T) {
	worktree := writeWorktree(t, map[string]string{
		"cmd/crashy/main.go": `package main

import "os"

func main() {
	if len(os.Args) > 1 && len(os.Args[1]) > 4096 {
		panic("boom: argument too large")
	}
}
`,
	})
	execution := &AgentExecution{}
	outcome := execution.checkProgramFuzz(t.Context(), worktree)
	if outcome.Held {
		t.Fatalf("a program that panics on a seeded input was reported held: %s",
			outcome.Detail)
	}
	if !strings.Contains(outcome.Detail, "panicked") {
		t.Fatalf("the finding does not say the program panicked: %s", outcome.Detail)
	}
	// The reproducing input: a person (or a rerun) reading this finding must
	// be able to tell which fuzzed case triggered it, not just that one did.
	if !strings.Contains(outcome.Detail, "seed") {
		t.Errorf("the finding does not carry a reproducing seed: %s", outcome.Detail)
	}
	if !strings.Contains(outcome.Detail, "arguments=") {
		t.Errorf("the finding does not carry the reproducing arguments: %s", outcome.Detail)
	}
	if !strings.Contains(outcome.Detail, "AAAA") {
		t.Errorf("the finding does not preview the actual crashing content: %s",
			outcome.Detail)
	}
}

// TestPIPE032_CorrectRejectionIsNotReportedAsFailing is the discrimination
// PIPE-109/PIPE-110 already established for the adversarial probe, proven
// again for this stage's own driver: a program that examines every input
// this fuzzer throws at it and refuses with a diagnostic must not be
// reported as a finding.
func TestPIPE032_CorrectRejectionIsNotReportedAsFailing(t *testing.T) {
	worktree := writeWorktree(t, map[string]string{
		"cmd/strict/main.go": `package main

import (
	"fmt"
	"os"
)

func main() {
	fmt.Fprintln(os.Stderr, "refusing: invalid input")
	os.Exit(1)
}
`,
	})
	execution := &AgentExecution{}
	outcome := execution.checkProgramFuzz(t.Context(), worktree)
	if !outcome.Held {
		t.Fatalf("a program that legibly refuses every fuzzed input was "+
			"reported as failing: %s", outcome.Detail)
	}
	if !strings.Contains(outcome.Detail, "no failure found within budget") {
		t.Errorf("a held outcome should say no failure was found within the "+
			"budget, not that none exist: %s", outcome.Detail)
	}
}

// TestPIPE032_BudgetIsEnforcedAndRecorded proves both halves of the explicit
// budget PIPE-032 requires: an iteration cap and a wall-clock cap, whichever
// is reached first, and that the actual count and the reason are recorded
// in the stage's evidence.
func TestPIPE032_BudgetIsEnforcedAndRecorded(t *testing.T) {
	t.Run("iteration budget stops the run first", func(t *testing.T) {
		worktree := writeWorktree(t, map[string]string{
			"cmd/fast/main.go": "package main\n\nfunc main() {}\n",
		})
		execution := &AgentExecution{}
		outcome := execution.checkProgramFuzzWithBudget(
			t.Context(), worktree, 3, 10*time.Second)
		if !outcome.Held {
			t.Fatalf("fixture assumption broken: the trivial fixture was not "+
				"held: %s", outcome.Detail)
		}
		// PIPE-164e closeout: depth_per_command is the one representation of
		// how deep this stage got and what stopped it, so the assertion reads
		// the command's own row rather than a sum and a scalar beside it.
		depths, ok := outcome.Evidence["depth_per_command"].([]programFuzzDepth)
		if !ok || len(depths) != 1 {
			t.Fatalf("depth_per_command = %#v, want one command's depth",
				outcome.Evidence["depth_per_command"])
		}
		if depths[0].Attempted != 3 {
			t.Fatalf("attempted = %d, want 3", depths[0].Attempted)
		}
		if depths[0].ExhaustedBy != "iteration-budget" {
			t.Fatalf("exhausted by %q, want %q",
				depths[0].ExhaustedBy, "iteration-budget")
		}
		if budget, ok := outcome.Evidence["iteration_budget"].(int); !ok || budget != 3 {
			t.Fatalf("iteration_budget = %#v, want 3", outcome.Evidence["iteration_budget"])
		}
	})

	t.Run("time budget stops the run first", func(t *testing.T) {
		worktree := writeWorktree(t, map[string]string{
			"cmd/slow/main.go": `package main

import "time"

func main() {
	time.Sleep(300 * time.Millisecond)
}
`,
		})
		execution := &AgentExecution{}
		outcome := execution.checkProgramFuzzWithBudget(
			t.Context(), worktree, 24, 50*time.Millisecond)
		if !outcome.Held {
			t.Fatalf("fixture assumption broken: the trivial slow fixture was "+
				"not held: %s", outcome.Detail)
		}
		// PIPE-164e closeout: the depth and what stopped it are one row
		// per command now, not a sum and a scalar beside it.
		depths, ok := outcome.Evidence["depth_per_command"].([]programFuzzDepth)
		if !ok || len(depths) != 1 {
			t.Fatalf("depth_per_command = %#v, want one command's depth",
				outcome.Evidence["depth_per_command"])
		}
		if depths[0].Attempted >= 24 {
			t.Fatalf("attempted %d, want fewer than the 24-iteration "+
				"budget because each fuzzed run sleeps 300ms against a 50ms "+
				"time budget", depths[0].Attempted)
		}
		if depths[0].ExhaustedBy != "time-budget" {
			t.Fatalf("exhausted by %q, want %q",
				depths[0].ExhaustedBy, "time-budget")
		}
	})
}

// TestPIPE032_FuzzAttemptToWriteOutsideTheWorktreeIsRefused proves the
// containment writeFuzzInputFile applies to the file boundary, mirroring
// PIPE-132's validateCommandDirectory discipline (internal/executor/
// command.go) at the one point in this stage that writes a file before any
// produced program runs.
func TestPIPE032_FuzzAttemptToWriteOutsideTheWorktreeIsRefused(t *testing.T) {
	worktree := t.TempDir()

	// A relative name whose ".." components resolve above the worktree.
	traversal := filepath.Join("..", "..", "..", "evil.txt")
	path, err := writeFuzzInputFile(worktree, traversal, []byte("escaped"))
	if err == nil {
		t.Fatalf("a fuzz input name that escapes the worktree was accepted, "+
			"writing to %s", path)
	}
	if !strings.Contains(err.Error(), "escaped the worktree") {
		t.Errorf("the refusal did not name the reason: %v", err)
	}
	if path != "" {
		t.Errorf("a refused write still returned a path: %q", path)
	}
	// Nothing was written at the naive escape target. ".codeflux-fuzz" plus
	// three ".." components cancels the scratch directory's own level and
	// climbs two levels above the worktree.
	escaped := filepath.Join(filepath.Dir(filepath.Dir(worktree)), "evil.txt")
	if _, statErr := os.Stat(escaped); !os.IsNotExist(statErr) {
		t.Errorf("a file was written outside the worktree at %s", escaped)
	}

	// An absolute path is refused outright, independent of Rel's traversal
	// check, so a candidate that happens to resolve absolute on this
	// platform cannot slip past it either.
	absolute := filepath.Join(worktree, "..", "..", "definitely-outside.txt")
	if !filepath.IsAbs(absolute) {
		absolute = filepath.Join(string(filepath.Separator), "definitely-outside.txt")
	}
	if _, err := writeFuzzInputFile(worktree, absolute, []byte("escaped")); err == nil {
		t.Fatalf("an absolute fuzz input name was accepted")
	}

	// Discrimination: a well-formed, in-worktree name is accepted, so the
	// refusal above is the containment check doing something, not the
	// function refusing to write anything at all.
	safePath, err := writeFuzzInputFile(worktree, "safe-input.bin", []byte("ok"))
	if err != nil {
		t.Fatalf("a fuzz input name that stays inside the worktree was refused: %v", err)
	}
	content, readErr := os.ReadFile(safePath)
	if readErr != nil || string(content) != "ok" {
		t.Fatalf("the safely-named fuzz input file was not written as expected: "+
			"content=%q err=%v", content, readErr)
	}
	if !strings.HasPrefix(safePath, worktree) {
		t.Errorf("the safe fuzz input file %q was not written inside the worktree %q",
			safePath, worktree)
	}
}

// TestPIPE032_NoRunnableCommandIsSkippedNotFailed matches probeProducedCom
// mands' own convention (agent_adversarial.go): a run that produced no
// program has nothing to fuzz, and that is not a failure.
func TestPIPE032_NoRunnableCommandIsSkippedNotFailed(t *testing.T) {
	worktree := writeWorktree(t, map[string]string{
		"lib.go": "package workspace\n\nfunc Noop() {}\n",
	})
	execution := &AgentExecution{}
	outcome := execution.checkProgramFuzz(t.Context(), worktree)
	if !outcome.Skipped {
		t.Fatalf("a run with no runnable command was not skipped: held=%v detail=%s",
			outcome.Held, outcome.Detail)
	}
}

// TestPIPE032_FilesAreOfferedThroughTheMediatedBoundary is a light sanity
// check that the file-boundary path (every third generated case) produces a
// case whose argument list actually contains a path inside the worktree's
// fuzz scratch directory, so "files" is a real third boundary this driver
// exercises and not only documented as one.
func TestPIPE032_FilesAreOfferedThroughTheMediatedBoundary(t *testing.T) {
	worktree := t.TempDir()
	found := false
	for iteration := 0; iteration < programFuzzIterationBudget; iteration++ {
		fuzzCase := generateProgramFuzzCase(worktree, iteration)
		for _, argument := range fuzzCase.arguments {
			if strings.Contains(argument, programFuzzScratchDir) {
				found = true
				expected := filepath.Join(worktree, programFuzzScratchDir,
					fmt.Sprintf("input-%d.bin", iteration))
				if argument != expected {
					t.Errorf("file argument = %q, want %q", argument, expected)
				}
			}
		}
	}
	if !found {
		t.Fatal("no generated fuzz case offered a file argument within the budget")
	}
}
