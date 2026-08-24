package coordinator

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWrapDocCommentForcesTheNamePrefixAndCommentMarkers(t *testing.T) {
	wrapped := wrapDocComment("main",
		"Reads standard input, counts words, and writes the sorted counts.")
	if !strings.HasPrefix(wrapped, "// main Reads standard input") {
		t.Fatalf("the function name must lead the comment; got %q", wrapped)
	}
	for _, line := range strings.Split(wrapped, "\n") {
		if !strings.HasPrefix(line, "// ") || len(line) > 79 {
			t.Fatalf("every line must be a comment line within width; got %q", line)
		}
	}
}

func TestInsertPlainDocCommentsAttachesAboveTheDeclaration(t *testing.T) {
	worktree := writeWorktree(t, map[string]string{
		"cmd/generated/main.go": "package main\n\nfunc helper() int {\n\treturn 1\n}\n\nfunc main() {\n\t_ = helper()\n}\n",
	})
	functions, err := readProducedFunctions(worktree)
	if err != nil {
		t.Fatal(err)
	}
	var target producedFunction
	for _, function := range functions {
		if function.Name == "main" {
			target = function
		}
	}
	if target.Name != "main" {
		t.Fatal("fixture did not read main")
	}
	inserted, err := insertPlainDocComments(worktree,
		[]producedFunction{target},
		func(producedFunction) (string, bool) {
			return wrapDocComment("main",
				"main runs the word counter over standard input and reports failures on standard error."), true
		})
	if err != nil || inserted != 1 {
		t.Fatalf("insert: %d, %v", inserted, err)
	}
	rewritten, err := os.ReadFile(filepath.Join(worktree, "cmd/generated/main.go"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(rewritten),
		"// main runs the word counter over standard input") ||
		!strings.Contains(string(rewritten), "standard error.\nfunc main() {") {
		t.Fatalf("the comment must sit immediately above the declaration:\n%s",
			rewritten)
	}
}
