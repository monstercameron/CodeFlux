package coordinator

import (
	"strings"
	"testing"
)

func TestLAD024_DerivedAcceptanceLiteralIsRejected(t *testing.T) {
	worktree := testedNamesFixture(t, map[string]string{
		"go.mod": "module codeflux.test/overfit\n\ngo 1.26.0\n",
		"main.go": `package main
import ("fmt"; "os")
func main() { if len(os.Args) == 1 { fmt.Fprintln(os.Stdout, 25) } }
`,
	})
	requirement := "execute the integer stack program" + acceptanceOpen + `
stdin: PUSH 2\nPUSH 3\nADD\nDUP\nMUL\nPRINT\n
expected:
25
` + acceptanceClose
	found := acceptanceOutputShortcuts(
		worktree, requirement, parseAcceptanceExamples(requirement))
	if len(found) != 1 || !strings.Contains(found[0], `prints acceptance output "25"`) {
		t.Fatalf("shortcuts = %v", found)
	}
}

func TestLAD024_RequirementNamedFixedOutputIsAllowed(t *testing.T) {
	worktree := testedNamesFixture(t, map[string]string{
		"go.mod": "module codeflux.test/fixed\n\ngo 1.26.0\n",
		"main.go": `package main
import "fmt"
func main() { fmt.Println("READY") }
`,
	})
	requirement := "print READY for every supplied argument" + acceptanceOpen + `
args: input
expected:
READY
` + acceptanceClose
	found := acceptanceOutputShortcuts(
		worktree, requirement, parseAcceptanceExamples(requirement))
	if len(found) != 0 {
		t.Fatalf("fixed output named by requirement was rejected: %v", found)
	}
}

func TestRequirementNamedSignedLiteralIsNotAcceptanceOverfit(t *testing.T) {
	worktree := testedNamesFixture(t, map[string]string{
		"go.mod": "module codeflux.test/signed-fixed\n\ngo 1.26.0\n",
		"main.go": `package main
import "fmt"
func main() { fmt.Println("-1") }
`,
	})
	requirement := "print -1 when a key is absent" + acceptanceOpen + `
stdin: GET missing
expected:
-1
` + acceptanceClose
	if found := acceptanceOutputShortcuts(
		worktree, requirement, parseAcceptanceExamples(requirement),
	); len(found) != 0 {
		t.Fatalf("required signed output was called an acceptance shortcut: %v", found)
	}
	if requirementNamesLiteral("print -10", "-1") {
		t.Fatal("-1 was manufactured from the longer literal -10")
	}
}
