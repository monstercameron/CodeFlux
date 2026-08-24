package coordinator

import (
	"strings"
	"testing"
)

// TestEssentialModeStillAsksForDocComments pins the carve-out that closed the
// rung-1 failure of 2026-08-24: under essential-only refinement with passing
// tests, the outstanding inventory returned empty — so the atom-documentation
// stage failed on delivered work the model was never sent back to finish.
// The essential early return must still surface exactly the declarations the
// stage itself will judge, once.
func TestEssentialModeStillAsksForDocComments(t *testing.T) {
	worktree := writeWorktree(t, map[string]string{
		"cmd/generated/main.go": "package main\n\n" +
			"import \"fmt\"\n\n" +
			"// documented prints a line. It exists so the ask must single\n" +
			"// out the undocumented declaration rather than naming a file.\n" +
			"func documented() { fmt.Println(\"hi\") }\n\n" +
			"func main() { documented() }\n",
	})

	work := essentialDocumentationDebt(worktree, 0)
	if !work.any() {
		t.Fatal("no outstanding work was returned for an undocumented main")
	}
	if work.gate != "atom-documentation" {
		t.Fatalf("gate = %q, want atom-documentation", work.gate)
	}
	if !work.askedForDocumentation || !work.presented("atom-documentation") {
		t.Fatal("the ask is not countable as a documentation round, so the " +
			"once-only bound cannot hold")
	}
	if !strings.Contains(work.instruction, "main") {
		t.Fatalf("the instruction does not name main: %q", work.instruction)
	}
	if strings.Contains(work.instruction, "documented,") ||
		strings.Contains(work.instruction, ":documented") {
		t.Fatalf("the instruction names a function that already carries a "+
			"doc comment: %q", work.instruction)
	}

	if spent := essentialDocumentationDebt(worktree, 1); spent.any() {
		t.Fatal("a second round was offered; the ask is bounded to one")
	}
}

// TestEssentialModeDocAskAgreesWithTheStage pins that the ask and the
// atom-documentation stage share one scope computation: when the ask reports
// nothing owed, the stage must hold, and vice versa.
func TestEssentialModeDocAskAgreesWithTheStage(t *testing.T) {
	worktree := writeWorktree(t, map[string]string{
		"cmd/generated/main.go": "package main\n\n" +
			"import \"fmt\"\n\n" +
			"// main prints the fixed greeting line and nothing else,\n" +
			"// exiting zero on success.\n" +
			"func main() { fmt.Println(\"hi\") }\n",
	})

	if work := essentialDocumentationDebt(worktree, 0); work.any() {
		t.Fatalf("the ask reports debt on a fully documented worktree: %q",
			work.summary)
	}
	outcome := checkAtomDocumentation(worktree, newProducedFunctionCache(worktree))
	if !outcome.Held {
		t.Fatalf("the stage disagrees with the ask on the same worktree: %s",
			outcome.Detail)
	}
}
