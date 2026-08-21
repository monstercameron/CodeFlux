package coordinator

import (
	"testing"

	"codeflux.dev/codeflux/internal/repair"
)

func TestDisjointStagedPatchesReconcileWithoutAModel(t *testing.T) {
	fileA, _ := repair.NewSurfaceSet(repair.Surface{Kind: repair.SurfaceFile, Name: "a.go"})
	fileB, _ := repair.NewSurfaceSet(repair.Surface{Kind: repair.SurfaceFile, Name: "b.go"})
	decision, err := reconcileStagedPatches([]stagedPatchEffects{{ID: "A", Writes: fileA}, {ID: "B", Writes: fileB}}, true)
	if err != nil || decision.Kind != repairReconcileMechanical {
		t.Fatalf("decision=%+v err=%v", decision, err)
	}
}

func TestStagedPatchConflictNeverAutoMerges(t *testing.T) {
	shared, _ := repair.NewSurfaceSet(repair.Surface{Kind: repair.SurfaceAPI, Name: "Login"})
	decision, err := reconcileStagedPatches([]stagedPatchEffects{{ID: "A", Writes: shared}, {ID: "B", Reads: shared}}, true)
	if err != nil || decision.Kind != repairReconcileRefused {
		t.Fatalf("decision=%+v err=%v", decision, err)
	}
	decision, err = reconcileStagedPatches([]stagedPatchEffects{{ID: "A", Writes: shared}, {ID: "B", SemanticConflictLikely: true}}, true)
	if err != nil || decision.Kind != repairReconcileModel {
		t.Fatalf("semantic decision=%+v err=%v", decision, err)
	}
}
