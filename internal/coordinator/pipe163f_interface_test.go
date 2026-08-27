package coordinator

import (
	"testing"
)

// PIPE-163l, Round 7's stages. The molecule family is four stages reading one
// partition and two more mutating it, so the agreements are about who counts
// what, and about which claims a satisfied row is allowed to imply.

// TestPIPE163f_TheMoleculeStagesCountOnePartition completes the pair that
// stages 10 and 11 already hold.
//
// Stage 20 requires every boundary composition to be discharged; stage 21
// runs each composition's own tests and discharges the obligations stage 18
// raised. Stage 21's population is deliberately the wider one -- it keeps a
// private molecule that happens to carry a direct test, because that test is
// real per-composition evidence -- so the direction that must hold is
// containment: a composition stage 20 holds to account is always one stage 21
// examined. The reverse would mean stage 20 demanding discharge of work stage
// 21 never looked at.
func TestPIPE163f_TheMoleculeStagesCountOnePartition(t *testing.T) {
	worktree, _ := wiredMoleculeFixture(t)
	functions, err := readProducedFunctions(worktree)
	if err != nil {
		t.Fatalf("parsing: %v", err)
	}
	_, molecules := atomsAndMolecules(functions)

	boundary := map[string]bool{}
	for _, molecule := range molecules {
		if needsOwnTest(molecule) {
			boundary[molecule.Name] = true
		}
	}
	examined := map[string]bool{}
	for _, molecule := range molecules {
		if molecule.Name != "main" {
			examined[molecule.Name] = true
		}
	}
	if len(boundary) == 0 {
		t.Fatal("the fixture is meant to hold a boundary composition")
	}
	for name := range boundary {
		if !examined[name] {
			t.Errorf("stage 20 holds %s to account while stage 21 never "+
				"examines it: one of them is wrong about the partition", name)
		}
	}

	// Both stages read the identical atomsAndMolecules classification, which
	// is what makes the containment checkable rather than coincidental.
	structural := checkMolecules(worktree, newProducedFunctionCache(worktree))
	counted, present := structural.Evidence["boundary_molecules"].(int)
	if !present {
		t.Fatalf("stage 20 records no boundary-composition count: %+v",
			structural.Evidence)
	}
	if counted != len(boundary) {
		t.Errorf("stage 20 counted %d boundary composition(s) where the "+
			"shared predicate finds %d", counted, len(boundary))
	}
}

// TestPIPE163f_TheCompositionStagesNeverImplyCompletenessTheyDidNotMeasure is
// the composition-evidence row, pinned at both ends.
//
// Stage 18 generates one obligation per composition and stage 21 discharges
// them. Neither can establish that the GENERATOR named every relationship
// worth stating: an omitted obligation is indistinguishable from a discharged
// one in the ledger. Both stages say so in their own evidence, and a
// satisfied molecule-verification row must never be readable as "the
// composition does the whole job".
func TestPIPE163f_TheCompositionStagesNeverImplyCompletenessTheyDidNotMeasure(t *testing.T) {
	worktree, _ := wiredMoleculeFixture(t)
	var scope obligationScope

	obligations := composeCompositionObligations(t.Context(), worktree, scope)
	if obligations.Evidence["obligation_generation_completeness"] != "unknown-not-measured" {
		t.Errorf("stage 18 does not record its generator completeness as "+
			"unmeasured: %+v", obligations.Evidence)
	}

	// Stage 21 carries the same disclaimer, on the path where it can mean
	// something. A verification that did not hold is passed through
	// unchanged -- keeping the reason it failed rather than replacing it with
	// an obligation count, which is the rule dischargeControlFlow documents
	// for the same shape -- so the disclaimer belongs to the discharge
	// verdict, not to every row this function can return.
	discharge := dischargeMoleculeVerificationFromRun(
		t.Context(), worktree, scope, instrumentedSuiteRun{})
	if discharge.Held || discharge.Skipped {
		if discharge.Evidence["semantic_completeness"] != "unmeasured" {
			t.Errorf("stage 21 reached its discharge verdict without the "+
				"unmeasured-completeness disclaimer: %+v", discharge.Evidence)
		}
		return
	}
	unproven, listed := discharge.Evidence["unproven"].([]string)
	if !listed || len(unproven) == 0 {
		t.Errorf("a verification that did not hold was passed through "+
			"without the reason it failed: %+v", discharge.Evidence)
	}
	if _, counted := discharge.Evidence["discharged"]; counted {
		t.Errorf("a failed verification was rewritten as an obligation "+
			"count, losing why it failed: %+v", discharge.Evidence)
	}
}
