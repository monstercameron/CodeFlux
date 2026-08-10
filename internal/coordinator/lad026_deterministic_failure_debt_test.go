package coordinator

import (
	"strings"
	"testing"
)

func TestLAD026_MainBoundaryDefectIsDeterministicOutstandingWork(t *testing.T) {
	worktree := testedNamesFixture(t, map[string]string{
		"go.mod": "module codeflux.test/failuredebt\n\ngo 1.26.0\n",
		"main.go": `package main
import (
    "errors"
    "fmt"
    "os"
)
func run() error { return errors.New("failed") }
func main() {
    if err := run(); err != nil { fmt.Fprintln(os.Stderr, err) }
}
`,
	})
	instruction, count := mechanicalFailureHandlingDebt(worktree, true)
	if count != 1 {
		t.Fatalf("failure debt count = %d, instruction:\n%s", count, instruction)
	}
	if !strings.Contains(instruction, "call os.Exit(1)") {
		t.Fatalf("failure debt does not name the executable-boundary remedy:\n%s",
			instruction)
	}
}

func TestNestedClosureOwnsItsFailureCalls(t *testing.T) {
	worktree := testedNamesFixture(t, map[string]string{
		"go.mod": "module codeflux.test/closurefailure\n\ngo 1.26.0\n",
		"main.go": `package main
import "errors"
type operation func() error
func fail() error { return errors.New("failed") }
func install() operation {
	return func() error { return fail() }
}
`,
	})
	instruction, count := mechanicalFailureHandlingDebt(worktree, true)
	if count != 0 {
		t.Fatalf("enclosing closure installer inherited nested failure calls: %d\n%s", count, instruction)
	}
	functions, err := readProducedFunctions(worktree)
	if err != nil {
		t.Fatal(err)
	}
	for _, function := range functions {
		if function.Name == "install" && len(function.Calls) != 0 {
			t.Fatalf("install direct calls = %v, want no calls from nested closure", function.Calls)
		}
	}
}

func TestDirectFailureCallStillBelongsToTheEnclosingFunction(t *testing.T) {
	worktree := testedNamesFixture(t, map[string]string{
		"go.mod": "module codeflux.test/directfailure\n\ngo 1.26.0\n",
		"main.go": `package main
import "errors"
func fail() error { return errors.New("failed") }
func install() { _ = fail() }
`,
	})
	instruction, count := mechanicalFailureHandlingDebt(worktree, true)
	if count != 1 || !strings.Contains(instruction, "install") {
		t.Fatalf("direct failure call escaped: %d\n%s", count, instruction)
	}
}
