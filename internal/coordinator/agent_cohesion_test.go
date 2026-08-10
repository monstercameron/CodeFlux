package coordinator

import (
	"go/ast"
	"go/parser"
	"go/token"
	"testing"
)

func TestCohesivePureInterpreterIsNotForcedIntoMicroHelpers(t *testing.T) {
	interpreter := producedFunction{
		Name: "Evaluate", Pure: true, Branches: 14, ControlDepth: 4,
		StartLine: 1, EndLine: 120,
	}
	if functionIsUnreadable(interpreter, 8) {
		t.Fatal("a cohesive pure interpreter was ordered to split solely from size and nesting")
	}

	mixedEffectOrchestrator := interpreter
	mixedEffectOrchestrator.Pure = false
	mixedEffectOrchestrator.Effects = []string{"io.Reader.consume", "io.Writer.emit"}
	if !functionIsUnreadable(mixedEffectOrchestrator, 8) {
		t.Fatal("a deeply tangled mixed-effect orchestrator escaped the bounded split signal")
	}
}

func TestCohesiveMixedEffectDispatcherIsNotForcedIntoMicroHelpers(t *testing.T) {
	dispatcher := producedFunction{
		Name: "executeInstruction", Pure: false,
		Branches: 14, ControlDepth: 4, DispatchCases: 5,
		StartLine: 1, EndLine: 120,
		Effects: []string{"stack.mutate", "io.Writer.emit"},
	}
	if functionIsUnreadable(dispatcher, 8) {
		t.Fatal("a cohesive mixed-effect instruction dispatcher was ordered to split into operation wrappers")
	}

	tangled := dispatcher
	tangled.Branches = 20
	if !functionIsUnreadable(tangled, 8) {
		t.Fatal("a dispatcher with extensive nested control inside its cases escaped the split signal")
	}
}

func TestAtomDocumentationDoesNotInflateCohesionSize(t *testing.T) {
	function := producedFunction{
		Name: "processCommand", Pure: false, Branches: 14, ControlDepth: 4,
		StartLine: 1, EndLine: 120, ExecutableLines: 24,
		Effects: []string{"cache.mutate", "io.Writer.emit"},
	}
	if functionIsUnreadable(function, 8) {
		t.Fatal("a short implementation was called tangled because its atom documentation made the declaration span long")
	}
}

func TestLargestDispatchCaseCountReadsSwitchShape(t *testing.T) {
	tree, err := parser.ParseFile(token.NewFileSet(), "dispatcher.go", `package p
func dispatch(op string) {
	switch op { case "a": case "b": case "c": case "d": default: }
}`, 0)
	if err != nil {
		t.Fatal(err)
	}
	function := tree.Decls[0].(*ast.FuncDecl)
	if got := largestDispatchCaseCount(function); got != 5 {
		t.Fatalf("dispatch cases = %d, want 5", got)
	}
}
