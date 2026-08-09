package coordinator

import (
	"strings"
	"testing"
)

func TestLAD032_BuiltInInputProgramIsRejected(t *testing.T) {
	worktree := testedNamesFixture(t, map[string]string{
		"go.mod": "module codeflux.test/input-overfit\n\ngo 1.26.0\n",
		"main.go": `package main
import ("io"; "os"; "strings")
func main() { var in io.Reader = os.Stdin; in = strings.NewReader("deposit 70\nbalance\nwithdraw 100\nbalance\n"); _ = in }
`,
	})
	requirement := "read account commands from standard input" + acceptanceOpen + `
stdin: DEPOSIT 100\nWITHDRAW 30\nBALANCE\n
expected:
70
` + acceptanceClose
	found := acceptanceInputShortcuts(
		worktree, requirement, parseAcceptanceExamples(requirement))
	if len(found) != 1 || !strings.Contains(found[0], "replaces standard input") {
		t.Fatalf("shortcuts = %v", found)
	}
}

func TestLAD032_RequirementNamedBuiltInScriptIsAllowed(t *testing.T) {
	const script = "PING\nQUIT\n"
	worktree := testedNamesFixture(t, map[string]string{
		"go.mod": "module codeflux.test/builtin\n\ngo 1.26.0\n",
		"main.go": `package main
import "strings"
func main() { _ = strings.NewReader("PING\nQUIT\n") }
`,
	})
	requirement := "use the fixed built-in script PING\nQUIT\n; do not read standard input" + acceptanceOpen + `
stdin: ignored
expected:
done
` + acceptanceClose
	if found := acceptanceInputShortcuts(
		worktree, requirement, parseAcceptanceExamples(requirement)); len(found) != 0 {
		t.Fatalf("requirement-named script was rejected: %v", found)
	}
	_ = script
}
