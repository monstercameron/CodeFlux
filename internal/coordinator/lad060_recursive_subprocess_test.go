package coordinator

import "testing"

func TestLAD060_RecursiveSelfTestSubprocessIsRefused(t *testing.T) {
	worktree := writeWorktree(t, map[string]string{
		"main_test.go": `package main
import (
    "os"
    "os/exec"
    "testing"
)
func TestMainProgram(t *testing.T) {
    if os.Getenv("CHILD") == "1" {
        main()
    }
    command := exec.Command(os.Args[0], "-test.run=^TestMainProgram$")
    _ = command
}
`,
	})
	found, err := findAntiPatterns(worktree)
	if err != nil {
		t.Fatal(err)
	}
	if !mentions(found, "recursively spawn") {
		t.Fatalf("fall-through self-test subprocess was not refused: %+v", found)
	}
}

func TestLAD060_ReturningChildSelfTestSubprocessIsAllowed(t *testing.T) {
	worktree := writeWorktree(t, map[string]string{
		"main_test.go": `package main
import (
    "os"
    "os/exec"
    "testing"
)
func TestMainProgram(t *testing.T) {
    if os.Getenv("CHILD") == "1" {
        main()
        return
    }
    command := exec.Command(os.Args[0], "-test.run=^TestMainProgram$")
    _ = command
}
`,
	})
	found, err := findAntiPatterns(worktree)
	if err != nil {
		t.Fatal(err)
	}
	if mentions(found, "recursively spawn") {
		t.Fatalf("terminating child branch was refused: %+v", found)
	}
}
