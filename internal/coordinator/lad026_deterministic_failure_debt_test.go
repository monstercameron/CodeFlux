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
