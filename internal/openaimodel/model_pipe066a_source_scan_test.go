package openaimodel

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"strings"
	"testing"
)

// TestPIPE066a_ObserveThinkSourceRoutesThroughTheRetryExecutorNotABareClientDo
// is the source-level half of the PIPE-066a proof the ticket asks for,
// alongside the behavioural TestObserveThink_BoundsConcurrentRequestsThroughTheSharedAdmissionPoint
// in model_pipe066a_test.go.
//
// The behavioural test proves the concurrency ceiling holds today, against
// today's implementation. It cannot, by itself, prove ObserveThink is what
// enforces it rather than some other layer, and it would keep passing even
// if a future edit routed one code path through model.retries.Execute while
// leaving a second, easier-to-reach path issuing a bare
// model.options.Client.Do(...) directly — the original PIPE-066a defect,
// where internal/providers.RetryExecutor and AdmissionController existed,
// fully tested, with zero production callers. This test reads the actual
// source of (*Model).ObserveThink and asserts, textually, that its body
// calls the shared retry executor and contains no direct
// "Client.Do(" invocation, so that regression is caught by inspecting the
// function itself rather than only by how it happens to behave today.
func TestPIPE066a_ObserveThinkSourceRoutesThroughTheRetryExecutorNotABareClientDo(t *testing.T) {
	body := observeThinkSourceBody(t)

	if !strings.Contains(body, "model.retries.Execute(") {
		t.Fatalf(
			"ObserveThink's source does not call model.retries.Execute(...): "+
				"every physical attempt must be admitted through the shared "+
				"providers.RetryExecutor / AdmissionController, not issued "+
				"directly.\n--- ObserveThink source ---\n%s", body,
		)
	}
	for _, forbidden := range []string{
		"options.Client.Do(",
		"model.options.Client.Do(",
		".Client.Do(",
	} {
		if strings.Contains(body, forbidden) {
			t.Fatalf(
				"ObserveThink's source contains %q: a direct HTTP client call "+
					"bypasses the admission point and retry policy entirely, the "+
					"exact PIPE-066a defect.\n--- ObserveThink source ---\n%s",
				forbidden, body,
			)
		}
	}
}

// observeThinkSourceBody parses model.go and returns the exact source text of
// (*Model).ObserveThink's body, so the assertions above check what the
// compiler actually built rather than a copy that could drift from it.
func observeThinkSourceBody(t *testing.T) string {
	t.Helper()
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "model.go", nil, parser.ParseComments)
	if err != nil {
		t.Fatalf("parse model.go: %v", err)
	}
	var target *ast.FuncDecl
	ast.Inspect(file, func(node ast.Node) bool {
		decl, ok := node.(*ast.FuncDecl)
		if !ok || decl.Name.Name != "ObserveThink" || decl.Recv == nil {
			return true
		}
		target = decl
		return false
	})
	if target == nil || target.Body == nil {
		t.Fatal("could not find func (*Model) ObserveThink in model.go " +
			"(source-level scan cannot be performed against a package it " +
			"cannot locate the function in)")
	}
	start := fset.Position(target.Body.Pos()).Offset
	end := fset.Position(target.Body.End()).Offset
	source, err := readModelGoSource(t)
	if err != nil {
		t.Fatalf("read model.go: %v", err)
	}
	if start < 0 || end > len(source) || start > end {
		t.Fatalf("ObserveThink body offsets [%d:%d] out of range for a %d-byte file",
			start, end, len(source))
	}
	return source[start:end]
}

// readModelGoSource reads model.go's raw bytes so the offsets computed
// against the parsed AST above index into exactly the same text.
func readModelGoSource(t *testing.T) (string, error) {
	t.Helper()
	raw, err := os.ReadFile("model.go")
	if err != nil {
		return "", err
	}
	return string(raw), nil
}
