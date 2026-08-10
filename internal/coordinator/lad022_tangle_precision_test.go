package coordinator

import "testing"

func TestLAD022_FlatDispatcherIsNotTangled(t *testing.T) {
	if functionIsUnreadable(producedFunction{
		Branches: 20, ControlDepth: 1, StartLine: 10, EndLine: 100,
	}, 12) {
		t.Fatal("a flat dispatcher was classified as unreadably tangled")
	}
}

func TestLAD022_CompactNestedDispatcherIsNotTangled(t *testing.T) {
	if functionIsUnreadable(producedFunction{
		Branches: 20, ControlDepth: 3, StartLine: 10, EndLine: 65,
	}, 12) {
		t.Fatal("a compact cohesive dispatcher was classified as tangled")
	}
}

func TestLAD022_NestedHighBranchFunctionRemainsRefinable(t *testing.T) {
	if !functionIsUnreadable(producedFunction{
		Branches: 20, ControlDepth: 3, StartLine: 10, EndLine: 100,
		Effects: []string{"io.Reader.consume", "io.Writer.emit"},
	}, 12) {
		t.Fatal("deeply nested high-branch code was not classified as tangled")
	}
}
