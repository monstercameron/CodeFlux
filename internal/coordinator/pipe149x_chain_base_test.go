package coordinator

// PIPE-149x, coordinator half: the chain-tip shortcut in
// PrepareFinalCandidate is sound only for a chain actually rooted at the
// batch base, so reachability is what decides between tip-vs-parent
// validation and the whole-composite merge path.

import (
	"testing"

	"codeflux.dev/codeflux/internal/domain"
)

func TestPIPE149x_ChainReachesItsBase(t *testing.T) {
	mint := &pipe151cmMint{t: t, ids: map[string]domain.StagedRevisionID{}}
	revisions := []domain.CanonicalRepairRevision{
		mint.revision("root", "", domain.StagedRevisionRoot),
		mint.revision("p1", "root", domain.StagedRevisionPatch),
		mint.revision("i1", "p1", domain.StagedRevisionIntegration),
		mint.revision("p2", "i1", domain.StagedRevisionPatch),
	}
	if !stagedChainReachesBase(revisions, revisions[3], mint.id("root")) {
		t.Fatal("the rung-151 incident shape (patch on an intra-epoch integration) must reach the root base")
	}
	if !stagedChainReachesBase(revisions, revisions[1], mint.id("root")) {
		t.Fatal("a single patch parented directly on the base must reach it")
	}
}

func TestPIPE149x_ForeignChainDoesNotReachTheBase(t *testing.T) {
	mint := &pipe151cmMint{t: t, ids: map[string]domain.StagedRevisionID{}}
	revisions := []domain.CanonicalRepairRevision{
		mint.revision("root", "", domain.StagedRevisionRoot),
		mint.revision("other-root", "", domain.StagedRevisionRoot),
		mint.revision("p1", "other-root", domain.StagedRevisionPatch),
	}
	if stagedChainReachesBase(revisions, revisions[2], mint.id("root")) {
		t.Fatal("a chain rooted elsewhere must fall back to the merge path")
	}
	// A tip that IS the base is no chain at all.
	if stagedChainReachesBase(revisions, revisions[0], mint.id("root")) {
		t.Fatal("the base itself is not a chain tip")
	}
	// A parent missing from the revision set ends the walk, bounded.
	orphan := mint.revision("orphan", "never-recorded", domain.StagedRevisionPatch)
	if stagedChainReachesBase(revisions, orphan, mint.id("root")) {
		t.Fatal("a walk through an unrecorded parent must not claim the base")
	}
}
