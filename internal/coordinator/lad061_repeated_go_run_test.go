package coordinator

import "testing"

func TestLAD061_RepeatedGoRunCommandTestsAreRefused(t *testing.T) {
	worktree := writeWorktree(t, map[string]string{
		"main_test.go": `package main
import (
    "os/exec"
    "testing"
)
func TestFirst(t *testing.T) { _ = exec.Command("go", "run", ".") }
func TestSecond(t *testing.T) { _ = exec.Command("go", "run", ".") }
`,
	})
	found, err := findAntiPatterns(worktree)
	if err != nil {
		t.Fatal(err)
	}
	if !mentions(found, "recompiling the command repeatedly") {
		t.Fatalf("repeated go run calls were not refused: %+v", found)
	}
}

func TestLAD061_GoRunInsideTableLoopIsRefused(t *testing.T) {
	worktree := writeWorktree(t, map[string]string{
		"main_test.go": `package main
import (
    "os/exec"
    "testing"
)
func TestCases(t *testing.T) {
    for range []string{"a", "b"} {
        _ = exec.CommandContext(t.Context(), "go", "run", ".")
    }
}
`,
	})
	found, err := findAntiPatterns(worktree)
	if err != nil {
		t.Fatal(err)
	}
	if !mentions(found, "inside a test loop") {
		t.Fatalf("go run inside a loop was not refused: %+v", found)
	}
}

func TestLAD061_OneRepresentativeGoRunBoundaryIsAllowed(t *testing.T) {
	worktree := writeWorktree(t, map[string]string{
		"main_test.go": `package main
import (
    "os/exec"
    "testing"
)
func TestCommand(t *testing.T) { _ = exec.Command("go", "run", ".") }
`,
	})
	found, err := findAntiPatterns(worktree)
	if err != nil {
		t.Fatal(err)
	}
	if mentions(found, "recompiling the command") {
		t.Fatalf("one representative command boundary was refused: %+v", found)
	}
}
