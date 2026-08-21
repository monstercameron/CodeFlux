package coordinator

import (
	"fmt"

	"codeflux.dev/codeflux/internal/repair"
)

type repairReconciliationKind string

const (
	repairReconcileMechanical repairReconciliationKind = "mechanical"
	repairReconcileModel      repairReconciliationKind = "model-exception"
	repairReconcileRefused    repairReconciliationKind = "refused"
)

type stagedPatchEffects struct {
	ID                     string
	Reads, Writes          repair.SurfaceSet
	TextualConflict        bool
	SemanticConflictLikely bool
	AssumptionInvalidated  bool
}

type repairReconciliationDecision struct {
	Kind   repairReconciliationKind
	Reason string
}

func reconcileStagedPatches(patches []stagedPatchEffects, integrationPassed bool) (repairReconciliationDecision, error) {
	if len(patches) < 2 {
		return repairReconciliationDecision{}, fmt.Errorf("reconciliation requires at least two staged patches")
	}
	seen := map[string]bool{}
	for _, patch := range patches {
		if patch.ID == "" || seen[patch.ID] {
			return repairReconciliationDecision{}, fmt.Errorf("invalid or duplicate staged patch identity")
		}
		seen[patch.ID] = true
		if patch.TextualConflict || patch.SemanticConflictLikely || patch.AssumptionInvalidated {
			return repairReconciliationDecision{Kind: repairReconcileModel, Reason: "retained conflict or invalidated assumption requires exceptional reconciliation"}, nil
		}
	}
	for left := 0; left < len(patches); left++ {
		for right := left + 1; right < len(patches); right++ {
			writesOverlap, err := patches[left].Writes.Intersects(patches[right].Writes)
			if err != nil {
				return repairReconciliationDecision{Kind: repairReconcileModel, Reason: "write-set relationship is uncertain"}, nil
			}
			leftInvalidatesRight, leftErr := patches[left].Writes.Intersects(patches[right].Reads)
			rightInvalidatesLeft, rightErr := patches[right].Writes.Intersects(patches[left].Reads)
			if leftErr != nil || rightErr != nil {
				return repairReconciliationDecision{Kind: repairReconcileModel, Reason: "read/write relationship is uncertain"}, nil
			}
			if writesOverlap || leftInvalidatesRight || rightInvalidatesLeft {
				return repairReconciliationDecision{Kind: repairReconcileRefused, Reason: "overlapping writes or read invalidation require sequencing"}, nil
			}
		}
	}
	if !integrationPassed {
		return repairReconciliationDecision{Kind: repairReconcileRefused, Reason: "integration gate failed"}, nil
	}
	return repairReconciliationDecision{Kind: repairReconcileMechanical, Reason: "derived effects are disjoint and integration passed"}, nil
}
