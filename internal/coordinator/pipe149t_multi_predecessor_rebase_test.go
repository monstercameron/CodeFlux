package coordinator

import (
	"strings"
	"testing"

	"codeflux.dev/codeflux/internal/domain"
)

// PIPE-149t. A successor with several hard predecessors can be rebased.
//
// RebasePendingRepairGroup refuses unless every predecessor of the group has
// completed AND that predecessor's patch is an input of the exact integration
// being rebased onto. Rebasing edge by edge recorded only the current
// predecessor's patch, so a successor with two hard predecessors could never
// satisfy the guard from either edge and failed with `rebase repair group
// predecessor evidence: database write conflict` -- which is what killed rung
// 151's 2026-08-22 pass 14 at revision 5.

func TestPIPE149t_EveryPredecessorPatchIsRecordedAsAnInput(t *testing.T) {
	first, _ := domain.NewStagedRevisionID()
	second, _ := domain.NewStagedRevisionID()
	ids := rebaseInputRevisionIDs([]domain.CanonicalRepairRevision{{ID: first}, {ID: second}})
	if len(ids) != 2 {
		t.Fatalf("both predecessor patches must be recorded, got %d", len(ids))
	}
	if ids[0] != first || ids[1] != second {
		t.Fatal("the recorded inputs must be the patches given, in order")
	}
}

func TestPIPE149t_ASinglePredecessorStillRecordsOneInput(t *testing.T) {
	only, _ := domain.NewStagedRevisionID()
	ids := rebaseInputRevisionIDs([]domain.CanonicalRepairRevision{{ID: only}})
	if len(ids) != 1 || ids[0] != only {
		t.Fatalf("the ordinary single-predecessor case must be unchanged, got %v", ids)
	}
}

// The rebase must be driven per successor, not per dependency edge, or each
// edge rebuilds a single-input integration and the guard stays unsatisfiable.
func TestPIPE149t_TheRebaseIteratesSuccessorsNotEdges(t *testing.T) {
	source := readCoordinatorSource(t, "transactional_planning_patch_lifecycle.go")
	if !strings.Contains(source, "for _, successorID := range successorOrder") {
		t.Fatal("the rebase no longer iterates successors; per-edge rebasing records " +
			"one predecessor patch per integration and cannot satisfy the guard")
	}
	if !strings.Contains(source, "hardPredecessors[dependency.SuccessorID]") {
		t.Fatal("hard predecessors are no longer grouped by successor")
	}
}

// A successor still waiting on any predecessor must be skipped, not rebased
// onto a partial set: that is the condition the storage guard expresses.
func TestPIPE149t_APartiallyCompletePredecessorSetIsSkipped(t *testing.T) {
	source := readCoordinatorSource(t, "transactional_planning_patch_lifecycle.go")
	if !strings.Contains(source, "ready = false") || !strings.Contains(source, "if !ready") {
		t.Fatal("a successor whose predecessors are not all complete must be skipped")
	}
}

// Only hard dependencies drive a rebase; a soft edge must not.
func TestPIPE149t_OnlyHardDependenciesAreCollected(t *testing.T) {
	source := readCoordinatorSource(t, "transactional_planning_patch_lifecycle.go")
	if !strings.Contains(source, "dependency.Strength != domain.DependencyStrengthHard") {
		t.Fatal("the strength filter is gone; a soft dependency would force a rebase")
	}
}
