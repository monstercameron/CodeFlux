package coordinator

import (
	"strings"
	"testing"
)

// TestContradictoryConditionIsAnAntiPattern pins the rung-2 defect class: a
// guard whose && chain constrains one identifier to an empty range is dead,
// and the anti-patterns stage must name it BEFORE mutation plants unkillable
// mutants inside it.
func TestContradictoryConditionIsAnAntiPattern(t *testing.T) {
	worktree := writeWorktree(t, map[string]string{
		"go.mod": "module workspace\n\ngo 1.26\n",
		"cmd/generated/main.go": "package main\n\n" +
			"import \"fmt\"\n\n" +
			"// guard reports whether adding value to total overflows.\n" +
			"func guard(total, value int64) bool {\n" +
			"\treturn (value > 0 && total > 100-value) &&\n" +
			"\t\t(value < 0 && total < -100-value)\n" +
			"}\n\n" +
			"// main demonstrates the guard.\n" +
			"func main() { fmt.Println(guard(1, 2)) }\n",
	})
	found, err := findAntiPatternsInFiles(worktree, []string{"cmd/generated/main.go"})
	if err != nil {
		t.Fatal(err)
	}
	contradiction := false
	for _, pattern := range found {
		if strings.Contains(pattern.What, "empty range") {
			contradiction = true
			if !strings.Contains(pattern.What, "value") {
				t.Errorf("the finding does not name the contradicted identifier: %s", pattern.What)
			}
		}
	}
	if !contradiction {
		t.Fatal("the dead && guard was not reported")
	}

	sound := writeWorktree(t, map[string]string{
		"go.mod": "module workspace\n\ngo 1.26\n",
		"cmd/generated/main.go": "package main\n\n" +
			"import \"fmt\"\n\n" +
			"// inRange reports whether v sits inside (0, 10).\n" +
			"func inRange(v int64) bool { return v > 0 && v < 10 }\n\n" +
			"// overflowSafe is the CORRECT form of the rung-2 guard: the two\n" +
			"// sign cases are joined by ||, each internally consistent.\n" +
			"func overflowSafe(total, value int64) bool {\n" +
			"\treturn (value > 0 && total > 100-value) ||\n" +
			"\t\t(value < 0 && total < -100-value)\n" +
			"}\n\n" +
			"// main demonstrates both.\n" +
			"func main() { fmt.Println(inRange(5), overflowSafe(1, 2)) }\n",
	})
	found, err = findAntiPatternsInFiles(sound, []string{"cmd/generated/main.go"})
	if err != nil {
		t.Fatal(err)
	}
	for _, pattern := range found {
		if strings.Contains(pattern.What, "empty range") {
			t.Fatalf("a satisfiable guard was reported as contradictory: %s", pattern.What)
		}
	}
}
