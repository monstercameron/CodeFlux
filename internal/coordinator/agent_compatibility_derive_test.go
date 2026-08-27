package coordinator

import (
	"testing"

	"codeflux.dev/codeflux/internal/pipeline"
)

func TestDeriveCompatibilityAllAdditiveOnAFreshTree(t *testing.T) {
	worktree := writeWorktree(t, map[string]string{
		"cmd/generated/main.go": "package main\n\ntype entry struct {\n\tName   string `json:\"name\"`\n\tAmount int64  `json:\"amount\"`\n\tSkip   string `json:\"-\"`\n}\n\nfunc main() {}\n",
	})
	declaration, derived := deriveCompatibilityDeclaration(worktree, "")
	if !derived {
		t.Fatal("a readable fresh tree must derive")
	}
	if len(declaration.FieldSurface) != 2 {
		t.Fatalf("expected the two serialized fields, got %+v",
			declaration.FieldSurface)
	}
	for _, entry := range declaration.FieldSurface {
		if entry.PreviousNumber != 0 || entry.CurrentNumber == 0 {
			t.Fatalf("a fresh file's fields are purely additive: %+v", entry)
		}
	}
	if _, err := pipeline.ValidateCompatibility(declaration); err != nil {
		t.Fatalf("an all-additive surface must validate: %v", err)
	}
}

func TestDeleteUnreachableMarkersRemovesOnlyVerifiedMarkerLines(t *testing.T) {
	worktree := writeWorktree(t, map[string]string{
		"cmd/generated/main.go": "package main\n\nfunc run() {\n\t//codeflux:unreachable this claim was false\n\t_ = 1\n}\n\nfunc main() { run() }\n",
	})
	if !deleteUnreachableMarkers(worktree, []string{"cmd/generated/main.go:4"}) {
		t.Fatal("a verified marker line must delete")
	}
	if deleteUnreachableMarkers(worktree, []string{"cmd/generated/main.go:4"}) {
		t.Fatal("a non-marker line must refuse")
	}
}

func TestWireNameFromTagReadsIdentityAndExclusion(t *testing.T) {
	if name, _, ok := wireNameFromTag("`json:\"amount,omitempty\"`", "Amount"); !ok || name != "amount" {
		t.Fatalf("json name: %q %v", name, ok)
	}
	if _, _, ok := wireNameFromTag("`json:\"-\"`", "Skip"); ok {
		t.Fatal("json:\"-\" is not serialized")
	}
	if name, number, ok := wireNameFromTag("`protobuf:\"varint,3,opt,name=count\"`", "Count"); !ok || number != 3 || name != "Count" {
		t.Fatalf("protobuf number: %q %d %v", name, number, ok)
	}
	if _, _, ok := wireNameFromTag("`db:\"amount\"`", "Amount"); ok {
		t.Fatal("a non-wire tag is not a wire field")
	}
}
