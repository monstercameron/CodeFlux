package coordinator

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// This file extends PIPE-132's launch-directory bound
// (validateCommandDirectory in internal/executor/command.go) with the three
// escape shapes the ticket names explicitly: a `..`-traversal path, a
// symlink planted inside the worktree that resolves outside it, and a
// legitimate write that must still be permitted. TestPIPE132_... in
// pipe131_mediation_test.go already covers the fourth (a plain absolute
// path outside the worktree) and TestPIPE131_MutationBuildAndSuiteRunThroughTheMediatedBoundary
// already covers a legitimate build and a legitimate test run succeeding
// under mediation; what is added here is the missing legitimate-write case
// and the two escape shapes that plain-absolute-path does not exercise,
// because validateCommandDirectory calls filepath.Clean and
// filepath.EvalSymlinks before comparing, and a test built entirely out of
// already-clean absolute paths never exercises either call.

// TestPIPE132_PathTraversalOutsideTheWorktreeIsRefused proves the bound
// holds when the working directory is expressed as a `..`-traversal out of
// the worktree, not as an already-resolved absolute path elsewhere. The
// traversal string is built by hand (not with filepath.Join, which would
// clean the `..` away before validateCommandDirectory ever saw it) so the
// literal `..` component is what actually reaches the boundary.
func TestPIPE132_PathTraversalOutsideTheWorktreeIsRefused(t *testing.T) {
	worktree := writeWorktree(t, nil)
	outside := t.TempDir()
	if filepath.Clean(outside) == filepath.Clean(worktree) {
		t.Fatal("fixture assumption broken: the outside directory equals the worktree")
	}
	if filepath.Dir(outside) != filepath.Dir(worktree) {
		t.Fatalf("fixture assumption broken: t.TempDir() calls within this test "+
			"were not created as siblings, so a one-level `..` does not reach "+
			"outside: worktree=%q outside=%q", worktree, outside)
	}

	traversalPath := worktree + string(filepath.Separator) + ".." +
		string(filepath.Separator) + filepath.Base(outside)
	if !strings.Contains(traversalPath, "..") {
		t.Fatal("fixture assumption broken: the traversal path lost its `..` component")
	}
	if filepath.Clean(traversalPath) != filepath.Clean(outside) {
		t.Fatalf("fixture assumption broken: traversal path %q does not resolve "+
			"to the outside directory %q", traversalPath, outside)
	}

	execution := &AgentExecution{}
	_, err := execution.runMediatedVerificationCommand(
		t.Context(), worktree, traversalPath, "pipe132-traversal-probe",
		[]string{"go", "env"}, "", 30*time.Second, nil)
	if err == nil {
		t.Fatal("the mediated boundary launched a verification command whose " +
			"working directory was expressed as a `..`-traversal out of the " +
			"task worktree")
	}
	if !strings.Contains(err.Error(), "escaped the task worktree") {
		t.Errorf("the refusal did not name the reason: %v", err)
	}

	// Discrimination: the identical traversal path, launched the unmediated
	// way -- exec.Command with Dir set directly, no boundary in front of it.
	raw := exec.CommandContext(t.Context(), "go", "env")
	raw.Dir = traversalPath
	if output, err := raw.CombinedOutput(); err != nil {
		t.Fatalf("fixture assumption broken: the command does not even run "+
			"unmediated via the traversal path, so the refusal above proves "+
			"nothing: %v\n%s", err, output)
	}
}

// TestPIPE132_SymlinkEscapeFromInsideTheWorktreeIsRefused proves the bound
// holds when the working directory is a path that lives inside the
// worktree by name but is a symlink resolving outside it --
// validateCommandDirectory's filepath.EvalSymlinks call is what this
// exercises; a test built only out of non-symlinked paths never reaches it.
//
// Creating a symlink on Windows needs SeCreateSymbolicLinkPrivilege
// (Developer Mode enabled, or an elevated process); an unprivileged
// developer machine does not have it, and os.Symlink fails with "A required
// privilege is not held by the client." That is an environment limitation
// of this specific host, not a gap in validateCommandDirectory's own logic
// (which already calls EvalSymlinks unconditionally, on every platform) --
// recorded honestly with a Skip rather than silently reporting coverage
// this run could not actually exercise.
func TestPIPE132_SymlinkEscapeFromInsideTheWorktreeIsRefused(t *testing.T) {
	worktree := writeWorktree(t, nil)
	outside := t.TempDir()
	if filepath.Clean(outside) == filepath.Clean(worktree) {
		t.Fatal("fixture assumption broken: the outside directory equals the worktree")
	}

	symlinkPath := filepath.Join(worktree, "escape-link")
	if err := os.Symlink(outside, symlinkPath); err != nil {
		if runtime.GOOS == "windows" && strings.Contains(err.Error(), "A required privilege is not held by the client") {
			t.Skipf("recorded, not covered: cannot create a symlink on this "+
				"Windows host to exercise the escape -- os.Symlink needs "+
				"SeCreateSymbolicLinkPrivilege (Developer Mode or an elevated "+
				"process), which this test environment does not have: %v", err)
		}
		t.Fatalf("could not create the symlink fixture: %v", err)
	}

	execution := &AgentExecution{}
	_, err := execution.runMediatedVerificationCommand(
		t.Context(), worktree, symlinkPath, "pipe132-symlink-escape-probe",
		[]string{"go", "env"}, "", 30*time.Second, nil)
	if err == nil {
		t.Fatal("the mediated boundary launched a verification command whose " +
			"working directory was a symlink inside the worktree resolving " +
			"outside it")
	}
	if !strings.Contains(err.Error(), "escaped the task worktree") {
		t.Errorf("the refusal did not name the reason: %v", err)
	}

	// Discrimination: the identical symlinked path, launched the unmediated
	// way -- exec.Command with Dir set directly, no boundary in front of it.
	raw := exec.CommandContext(t.Context(), "go", "env")
	raw.Dir = symlinkPath
	if output, err := raw.CombinedOutput(); err != nil {
		t.Fatalf("fixture assumption broken: the command does not even run "+
			"unmediated via the symlink, so the refusal above proves nothing: "+
			"%v\n%s", err, output)
	}
}

// TestPIPE132_LegitimateInWorktreeWriteIsPermitted is the no-false-refusal
// counterpart to the two escape tests above: a mediated command whose
// working directory is the worktree itself, doing nothing more than
// writing a file inside it, must succeed. TestPIPE131_MutationBuildAndSuiteRunThroughTheMediatedBoundary
// already proves a legitimate build and a legitimate test run are permitted
// under mediation; this proves a legitimate write is too, closing the
// third leg PIPE-132's "bound what a program may reach" claim would
// otherwise leave unstated -- a boundary that is real also has to not fire
// on the ordinary case.
func TestPIPE132_LegitimateInWorktreeWriteIsPermitted(t *testing.T) {
	written := filepath.Join("artifacts", "written-inside.txt")
	worktree := writeWorktree(t, map[string]string{
		"main.go": fmt.Sprintf(`package main

import (
	"os"
	"path/filepath"
)

func main() {
	target := filepath.FromSlash(%q)
	if err := os.MkdirAll(filepath.Dir(target), 0o750); err != nil {
		panic(err)
	}
	if err := os.WriteFile(target, []byte("written-inside-the-worktree\n"), 0o600); err != nil {
		panic(err)
	}
}
`, filepath.ToSlash(written)),
	})

	execution := &AgentExecution{}
	result, err := execution.runMediatedVerificationCommand(
		t.Context(), worktree, worktree, "pipe132-legitimate-write",
		[]string{"go", "run", "."}, "", 30*time.Second, goToolchainEnvironmentNames)
	if err != nil {
		t.Fatalf("a legitimate in-worktree write was refused: %v (output: %s)",
			err, result.Combined)
	}
	if !result.Succeeded {
		t.Fatalf("a legitimate in-worktree write did not succeed under "+
			"mediation: %s", result.Combined)
	}

	content, readErr := os.ReadFile(filepath.Join(worktree, written))
	if readErr != nil {
		t.Fatalf("the legitimate in-worktree write did not land: %v", readErr)
	}
	if strings.TrimSpace(string(content)) != "written-inside-the-worktree" {
		t.Fatalf("written file content = %q, want the fixture's marker", content)
	}
}
