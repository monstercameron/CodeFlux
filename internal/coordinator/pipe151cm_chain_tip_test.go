package coordinator

// PIPE-151cm: a batch whose groups staged strictly sequentially accumulates
// every change into the last patch; re-merging all patches against the batch
// base cannot resolve the deliberate supersession each patch performs on its
// predecessor's corrected node (rung 160 pass 3 died at "planning integration
// add/remove conflict at $/Nodes[semantics-program-r6]/State"). The chain tip
// is detected through parent revision ids, integrations included.

import (
	"testing"

	"codeflux.dev/codeflux/internal/domain"
)

type pipe151cmMint struct {
	t   *testing.T
	ids map[string]domain.StagedRevisionID
}

func (mint *pipe151cmMint) id(name string) domain.StagedRevisionID {
	if existing, ok := mint.ids[name]; ok {
		return existing
	}
	minted, err := domain.NewStagedRevisionID()
	if err != nil {
		mint.t.Fatalf("mint staged revision id: %v", err)
	}
	mint.ids[name] = minted
	return minted
}

func (mint *pipe151cmMint) revision(name, parent string, kind domain.StagedRevisionKind) domain.CanonicalRepairRevision {
	revision := domain.CanonicalRepairRevision{ID: mint.id(name), Kind: kind}
	if parent != "" {
		parentID := mint.id(parent)
		revision.ParentRevisionID = &parentID
	}
	return revision
}

func TestPIPE151cm_SequentialChainTipFound(t *testing.T) {
	mint := &pipe151cmMint{t: t, ids: map[string]domain.StagedRevisionID{}}
	// root <- p1 <- i1 <- p2 <- i2 <- p3 : the rung-160 shape.
	revisions := []domain.CanonicalRepairRevision{
		mint.revision("root", "", domain.StagedRevisionRoot),
		mint.revision("p1", "root", domain.StagedRevisionPatch),
		mint.revision("i1", "p1", domain.StagedRevisionIntegration),
		mint.revision("p2", "i1", domain.StagedRevisionPatch),
		mint.revision("i2", "p2", domain.StagedRevisionIntegration),
		mint.revision("p3", "i2", domain.StagedRevisionPatch),
	}
	patches := []domain.CanonicalRepairRevision{revisions[1], revisions[3], revisions[5]}
	if tip := sequentialPatchChainTip(revisions, patches); tip != 2 {
		t.Fatalf("tip must be p3 at index 2, got %d", tip)
	}
	// Order independence: the sort the caller applies must not matter.
	shuffled := []domain.CanonicalRepairRevision{revisions[5], revisions[1], revisions[3]}
	if tip := sequentialPatchChainTip(revisions, shuffled); tip != 0 {
		t.Fatalf("tip must be p3 at index 0 after shuffle, got %d", tip)
	}
}

func TestPIPE151cm_ParallelSiblingsHaveNoTip(t *testing.T) {
	mint := &pipe151cmMint{t: t, ids: map[string]domain.StagedRevisionID{}}
	// root <- p1 and root <- p2 : genuinely parallel groups keep the merge.
	revisions := []domain.CanonicalRepairRevision{
		mint.revision("root", "", domain.StagedRevisionRoot),
		mint.revision("p1", "root", domain.StagedRevisionPatch),
		mint.revision("p2", "root", domain.StagedRevisionPatch),
	}
	patches := []domain.CanonicalRepairRevision{revisions[1], revisions[2]}
	if tip := sequentialPatchChainTip(revisions, patches); tip != -1 {
		t.Fatalf("parallel siblings must have no tip, got %d", tip)
	}
}

func TestPIPE151cm_SinglePatchIsItsOwnTip(t *testing.T) {
	mint := &pipe151cmMint{t: t, ids: map[string]domain.StagedRevisionID{}}
	revisions := []domain.CanonicalRepairRevision{
		mint.revision("root", "", domain.StagedRevisionRoot),
		mint.revision("p1", "root", domain.StagedRevisionPatch),
	}
	if tip := sequentialPatchChainTip(revisions, revisions[1:]); tip != 0 {
		t.Fatalf("single patch must be its own tip, got %d", tip)
	}
}
