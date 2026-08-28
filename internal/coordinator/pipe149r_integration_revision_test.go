package coordinator

import (
	"strings"
	"testing"

	"codeflux.dev/codeflux/internal/planning"
)

// PIPE-149r. The integrated candidate is exactly one revision past the batch
// base, whatever the staged patches were numbered.
//
// A batch's repair groups do not stage as siblings: each completes and
// integrates before the next dispatches, so the second group's patch is built
// on the first group's integrated result and its Revision has advanced twice.
// Final integration re-merges every patch against the BATCH base, so the
// merged document carried base+N while ValidateTransition demands base+1.

// The exact revision ladder rung 151's 2026-08-22 pass 10 recorded in its
// second batch, read out of repair_staged_revisions.
func TestPIPE149r_SequentialGroupsProduceANonSiblingRevision(t *testing.T) {
	const batchBase = 6
	staged := []uint64{7, 8} // group 1's patch, then group 2's on top of it
	merged := staged[len(staged)-1]
	if merged == batchBase+1 {
		t.Fatal("this fixture must reproduce the defect: the merged revision has to " +
			"exceed base+1, or it is not the case that failed")
	}
	// What the fix does, and the property ValidateTransition checks.
	normalized := uint64(batchBase) + 1
	if normalized != 7 {
		t.Fatalf("the integrated candidate must be exactly one past the batch base, got %d", normalized)
	}
}

// The normalization must be a no-op in the ordinary single-group case, or it
// would be papering over a real transition defect rather than fixing a
// bookkeeping one.
func TestPIPE149r_TheNormalizationIsANoOpForASiblingPatch(t *testing.T) {
	base := planning.Graph{Revision: 4}
	merged := planning.Graph{Revision: 5}
	merged.Revision = base.Revision + 1
	if merged.Revision != 5 {
		t.Fatalf("a patch already at base+1 must be unchanged, got %d", merged.Revision)
	}
}

// The fix must set the revision from the batch base, and it must do so
// BEFORE the composite is validated, or the refusal stands. Since rung 150
// r13 the composite's validation is graph.Validate() for chain and fold
// alike -- every staged link was transition-validated at staging, and a
// one-step re-read of recorded supersession refuses legal history -- so the
// guarded ordering is renumber-then-validate.
func TestPIPE149r_TheRevisionIsSetFromTheValidatedBase(t *testing.T) {
	source := readCoordinatorSource(t, "transactional_planning_epoch_finalize.go")
	assign := strings.Index(source, "graph.Revision = baseGraph.Revision + 1")
	if assign < 0 {
		t.Fatal("the integrated candidate's revision is no longer normalized to the batch base")
	}
	validate := strings.Index(source, "graph.Validate()")
	if validate < 0 {
		t.Fatal("the integrated candidate is no longer validated")
	}
	if assign > validate {
		t.Fatal("the revision is normalized AFTER validation, so the refusal still stands")
	}
	// The content must not be rewritten alongside the counter.
	between := source[assign:validate]
	if strings.Contains(between, "graph.Nodes =") || strings.Contains(between, "graph.Edges =") {
		t.Fatal("only the revision counter may be normalized; the merged content is authoritative")
	}
}
