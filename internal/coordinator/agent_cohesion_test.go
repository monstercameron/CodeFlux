package coordinator

import "testing"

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
