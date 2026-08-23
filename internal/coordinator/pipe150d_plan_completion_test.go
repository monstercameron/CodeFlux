package coordinator

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	agentloop "codeflux.dev/codeflux/internal/agent"
)

// --- PIPE-150d: acceptance waits for the plan ---
//
// Pass 30 of rung 151 spent seven acceptance verdicts over ~17 minutes before
// main.go existed, because the acceptance gate judged every attempt
// regardless of plan completeness and the degraded plan emits the entrypoint
// last. These tests pin the two halves of the fix: the missing-file
// measurement itself, and the gate ordering that makes step order irrelevant
// to acceptance.

func TestPIPE150d_UnlandedPlanFilesNamesOnlyMissingWriteTargets(t *testing.T) {
	worktree := t.TempDir()
	if err := os.MkdirAll(filepath.Join(worktree, "domain"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(
		filepath.Join(worktree, "domain", "account.go"),
		[]byte("package domain\n\nconst Version = 1\n"), 0o644,
	); err != nil {
		t.Fatal(err)
	}
	// A seeded scaffold EXISTS from minute zero — materializePlannedLayout
	// creates every planned Go file with just its package clause before the
	// first model turn — so existence alone must not count as landing. Rung
	// 151 pass 31's stage audit showed a stub main that built and printed
	// nothing while an existence-only check called the plan complete.
	if err := os.MkdirAll(filepath.Join(worktree, "web"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(
		filepath.Join(worktree, "web", "handler.go"),
		[]byte("// File responsibility: serve the routes.\npackage web\n"), 0o644,
	); err != nil {
		t.Fatal(err)
	}
	steps := []agentloop.PlanStep{
		{ID: "edit-1", Kind: agentloop.StepKindEdit, MaterialEdit: true,
			ExpectedFiles: []string{"domain/account.go"}},
		{ID: "edit-2", Kind: agentloop.StepKindEdit, MaterialEdit: true,
			ExpectedFiles: []string{"store/store.go"}},
		{ID: "edit-3", Kind: agentloop.StepKindEdit, MaterialEdit: true,
			ExpectedFiles: []string{"web/handler.go"}},
		{ID: "edit-4", Kind: agentloop.StepKindEdit, MaterialEdit: true,
			ExpectedFiles: []string{"main.go"}},
		// A duplicate declaration of an already-counted file must not be
		// reported twice.
		{ID: "edit-5", Kind: agentloop.StepKindPatch, MaterialEdit: true,
			ExpectedFiles: []string{"store/store.go"}},
		// A non-material step names no write target, whatever files it reads.
		{ID: "verify", Kind: agentloop.StepKindTest,
			ExpectedFiles: []string{"never/looked/at.go"}},
	}
	missing := unlandedPlanFiles(worktree, steps)
	want := []string{"store/store.go", "web/handler.go", "main.go"}
	if len(missing) != len(want) {
		t.Fatalf("unlandedPlanFiles = %v, want %v", missing, want)
	}
	for index, file := range want {
		if missing[index] != file {
			t.Fatalf("unlandedPlanFiles = %v, want %v", missing, want)
		}
	}
}

func TestPIPE150d_UnlandedPlanFilesIsEmptyOnceEveryPlannedFileExists(t *testing.T) {
	worktree := t.TempDir()
	if err := os.WriteFile(
		filepath.Join(worktree, "main.go"),
		[]byte("package main\n\nimport \"fmt\"\n\nfunc main() { fmt.Println(\"work\") }\n"), 0o644,
	); err != nil {
		t.Fatal(err)
	}
	steps := []agentloop.PlanStep{
		{ID: "edit-1", Kind: agentloop.StepKindPatch, MaterialEdit: true,
			ExpectedFiles: []string{"main.go"}},
	}
	if missing := unlandedPlanFiles(worktree, steps); len(missing) != 0 {
		t.Fatalf("every planned file exists, yet unlandedPlanFiles = %v", missing)
	}
}

func TestPIPE150d_PlanIncompleteInstructionNamesEveryMissingFile(t *testing.T) {
	steps := []agentloop.PlanStep{
		{ID: "edit-1", MaterialEdit: true,
			ExpectedFiles:   []string{"store/store.go"},
			SummaryRedacted: "Write store/store.go — persist accounts in SQLite"},
		{ID: "edit-2", MaterialEdit: true,
			ExpectedFiles: []string{"main.go"}},
	}
	instruction := planIncompleteInstruction(
		[]string{"store/store.go", "main.go"}, steps)
	for _, file := range []string{"store/store.go", "main.go"} {
		if !strings.Contains(instruction, file) {
			t.Fatalf("instruction does not name %q:\n%s", file, instruction)
		}
	}
	// A forcing lead plus the whole ordered batch: pass 35 showed an
	// unordered menu makes the model narrate, so the demand begins with one
	// concrete file — and rung 153's clock audit showed one-file-per-attempt
	// paid a full codex round-trip per file while its attempt 7 landed three
	// ordered writes in one turn, so the whole remainder is demanded THIS
	// turn.
	if !strings.Contains(instruction, "Begin with store/store.go") {
		t.Fatalf("the first missing file is not the forcing lead:\n%s",
			instruction)
	}
	if !strings.Contains(instruction, "In THIS turn, write every file below") {
		t.Fatalf("the whole ordered remainder is not demanded:\n%s", instruction)
	}
	// The named file carries its step's responsibility line (PIPE-150c lite).
	if !strings.Contains(instruction, "persist accounts in SQLite") {
		t.Fatalf("the target's step responsibility is missing:\n%s", instruction)
	}
	// The instruction is the convergence fingerprint: it must change as the
	// missing set shrinks, so a run making progress is not judged a stall.
	shrunk := planIncompleteInstruction([]string{"main.go"}, steps)
	if instruction == shrunk {
		t.Fatalf("the instruction does not change with the missing set, so " +
			"progress would fingerprint as a stall")
	}
}

func TestPIPE150d_PlanIncompleteGateIsClassified(t *testing.T) {
	if kind := ClassifyRepairEvidence("plan-incomplete"); kind != RepairEvidencePlanIncomplete {
		t.Fatalf("ClassifyRepairEvidence(plan-incomplete) = %q, want %q",
			kind, RepairEvidencePlanIncomplete)
	}
}

// TestPIPE150d_AcceptanceIsJudgedOnlyAfterThePlanIsComplete walks the source
// the same way the PIPE-147h meta-test does: the plan-completion gate must
// stand between the test gate and the acceptance gate in the attempt loop, so
// no acceptance verdict can be rendered against the prefix of a program. A
// unit test cannot hold this ordering — only the source can.
func TestPIPE150d_AcceptanceIsJudgedOnlyAfterThePlanIsComplete(t *testing.T) {
	source, err := os.ReadFile("agent_execution.go")
	if err != nil {
		t.Fatal(err)
	}
	body := string(source)
	gate := strings.Index(body, "unlandedPlanFiles(scope.worktree, steps)")
	acceptance := strings.Index(body, "execution.checkAcceptance(")
	if gate < 0 {
		t.Fatal("the plan-completion gate is gone from agent_execution.go")
	}
	if acceptance < 0 {
		t.Fatal("the acceptance gate could not be found; if it moved, move " +
			"this meta-test's anchor with it")
	}
	if gate > acceptance {
		t.Fatalf("the plan-completion gate (offset %d) sits after the "+
			"acceptance gate (offset %d): acceptance is again judging "+
			"attempts whose planned files do not all exist", gate, acceptance)
	}
}

// TestPIPE150d_ASeededStubMainIsNotLanded pins the rung-154 hole: the seeded
// entrypoint is `package main` plus an empty func main — one declaration, so
// the bare-package-clause test called it landed and the plan read complete
// over a binary that printed nothing.
func TestPIPE150d_ASeededStubMainIsNotLanded(t *testing.T) {
	worktree := t.TempDir()
	if err := os.WriteFile(filepath.Join(worktree, "main.go"),
		[]byte("// File responsibility: run the demonstration.\npackage main\n\nfunc main() {}\n"),
		0o644); err != nil {
		t.Fatal(err)
	}
	steps := []agentloop.PlanStep{
		{ID: "edit-1", Kind: agentloop.StepKindPatch, MaterialEdit: true,
			ExpectedFiles: []string{"main.go"}},
	}
	missing := unlandedPlanFiles(worktree, steps)
	if len(missing) != 1 || missing[0] != "main.go" {
		t.Fatalf("a stub main counted as landed: missing = %v", missing)
	}
	if err := os.WriteFile(filepath.Join(worktree, "main.go"),
		[]byte("package main\n\nimport \"fmt\"\n\nfunc main() { fmt.Println(\"work\") }\n"),
		0o644); err != nil {
		t.Fatal(err)
	}
	if missing := unlandedPlanFiles(worktree, steps); len(missing) != 0 {
		t.Fatalf("a real main counted as unlanded: %v", missing)
	}
}
