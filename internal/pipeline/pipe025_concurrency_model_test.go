package pipeline

import (
	"errors"
	"testing"
)

// TestPIPE025_StageSitsAtFortySevenInTheSpecificationPhase pins the two
// facts a sibling reads this artifact by: its position in the real,
// as-shipped table (PIPE-045's renumbering is blocked, so 47 is the real
// number, not merely the conceptually-correct 11), and the phase it files
// under.
func TestPIPE025_StageSitsAtFortySevenInTheSpecificationPhase(t *testing.T) {
	if StageConcurrencyModel != 47 {
		t.Fatalf("StageConcurrencyModel = %d, want 47", StageConcurrencyModel)
	}
	stage, found := StageByNumber(StageConcurrencyModel)
	if !found {
		t.Fatal("stage 47 is not in Flow")
	}
	if stage.Name != "concurrency-model" {
		t.Fatalf("stage 47 is named %q, want concurrency-model", stage.Name)
	}
	phase, found := PhaseOf(StageConcurrencyModel)
	if !found {
		t.Fatal("stage 47 has no phase")
	}
	if phase != PhaseSpecification {
		t.Fatalf("stage 47 files under phase %q, want %q", phase, PhaseSpecification)
	}
}

// TestPIPE025_UnitsSharedOrderingAndAtomicityRoundTripWithoutConflation
// builds a model carrying one of each of the four kinds of fact and reads
// it back through the model's own fields, proving the four are kept
// distinct rather than folded into one combined list a caller could
// confuse.
func TestPIPE025_UnitsSharedOrderingAndAtomicityRoundTripWithoutConflation(t *testing.T) {
	model := ConcurrencyModel{
		Units: []ConcurrentUnit{
			{Name: "recordMeasured-caller", Description: "the goroutine that calls pipelineLedger.recordMeasured"},
		},
		Shared: []SharedItem{
			{Name: "pipelineLedger.recorded", Description: "the in-memory map recordMeasured checks before writing"},
		},
		Ordering: []OrderingClaim{
			{Shared: "pipelineLedger.recorded", Requirement: "the mutex-guarded read must happen before the SQLite round trip completes"},
		},
		Atomicity: []AtomicityClaim{
			{Shared: "pipelineLedger.recorded", Requirement: "the already-recorded check and the claim must be indivisible from every other caller's point of view"},
		},
	}

	if len(model.Units) != 1 || model.Units[0].Name != "recordMeasured-caller" {
		t.Fatalf("ConcurrentUnit did not round-trip: %+v", model.Units)
	}
	if len(model.Shared) != 1 || model.Shared[0].Name != "pipelineLedger.recorded" {
		t.Fatalf("SharedItem did not round-trip: %+v", model.Shared)
	}
	if len(model.Ordering) != 1 || model.Ordering[0].Shared != "pipelineLedger.recorded" {
		t.Fatalf("OrderingClaim did not round-trip: %+v", model.Ordering)
	}
	if len(model.Atomicity) != 1 || model.Atomicity[0].Shared != "pipelineLedger.recorded" {
		t.Fatalf("AtomicityClaim did not round-trip: %+v", model.Atomicity)
	}

	// The four are distinct types, not variants of one string-keyed record:
	// a ConcurrentUnit's Name and a SharedItem's Name occupy different
	// fields of different structs, so nothing here could accidentally read
	// an ordering claim's Requirement out of the atomicity slice, or a
	// unit's description out of a shared item's. That is enforced by the
	// compiler, and this assertion is the behavioural proof that the two
	// claims about the SAME shared item stayed in their own slices instead
	// of colliding into one.
	if model.Ordering[0].Requirement == model.Atomicity[0].Requirement {
		t.Fatal("ordering and atomicity claims about the same shared item conflated into one requirement")
	}

	if err := ValidateConcurrencyModel(model); err != nil {
		t.Fatalf("a fully-claimed shared item was refused: %v", err)
	}
}

// TestPIPE025_SharedItemWithNoClaimIsRefused is the discrimination this
// stage exists for: a shared item named with neither an ordering claim nor
// an atomicity claim is exactly the gap a race detector cannot fill in, so
// ValidateConcurrencyModel must refuse it, by name, with a typed error.
func TestPIPE025_SharedItemWithNoClaimIsRefused(t *testing.T) {
	model := ConcurrencyModel{
		Units: []ConcurrentUnit{
			{Name: "worker-a", Description: "processes queued items"},
			{Name: "worker-b", Description: "processes queued items"},
		},
		Shared: []SharedItem{
			{Name: "queue.pending", Description: "the shared work queue both workers pull from"},
		},
		// Deliberately no Ordering or Atomicity claim naming queue.pending.
	}

	err := ValidateConcurrencyModel(model)
	if err == nil {
		t.Fatal("a shared item with no ordering or atomicity claim was accepted")
	}
	var unclaimed *UnclaimedSharedItemError
	if !errors.As(err, &unclaimed) {
		t.Fatalf("refusal was not *UnclaimedSharedItemError: %T (%v)", err, err)
	}
	if unclaimed.Name != "queue.pending" {
		t.Fatalf("refusal named %q, want queue.pending", unclaimed.Name)
	}

	// Discrimination, the other direction: naming an ordering claim for the
	// same item clears the refusal, and naming only an atomicity claim
	// clears it too — either one is sufficient, which is what "ordering OR
	// atomicity" in the stage's own gate text means.
	withOrdering := model
	withOrdering.Ordering = []OrderingClaim{
		{Shared: "queue.pending", Requirement: "worker-a's dequeue must happen before worker-b's for the same item"},
	}
	if err := ValidateConcurrencyModel(withOrdering); err != nil {
		t.Fatalf("an ordering claim did not clear the refusal: %v", err)
	}

	withAtomicity := model
	withAtomicity.Atomicity = []AtomicityClaim{
		{Shared: "queue.pending", Requirement: "dequeue must be indivisible: no two workers may observe the same head element"},
	}
	if err := ValidateConcurrencyModel(withAtomicity); err != nil {
		t.Fatalf("an atomicity claim did not clear the refusal: %v", err)
	}
}

// TestPIPE025_FullySequentialProgramIsAcceptedNotTreatedAsMissing proves the
// zero-value case this stage's own doc comment promises: a unit of work
// with no concurrent units and nothing shared is an honest declaration that
// the work is sequential, and ValidateConcurrencyModel must accept it
// rather than reporting an error that would force a sequential program to
// invent concurrency it does not have.
func TestPIPE025_FullySequentialProgramIsAcceptedNotTreatedAsMissing(t *testing.T) {
	var sequential ConcurrencyModel // zero value: no units, nothing shared.

	if len(sequential.Units) != 0 {
		t.Fatalf("test fixture is not actually sequential: %d units", len(sequential.Units))
	}
	if err := ValidateConcurrencyModel(sequential); err != nil {
		t.Fatalf("a fully sequential program was refused rather than accepted: %v", err)
	}

	// A model that declares concurrent units but shares nothing between
	// them is equally honest and equally acceptable — concurrency without
	// contention has nothing left for an ordering or atomicity claim to
	// say.
	independent := ConcurrencyModel{
		Units: []ConcurrentUnit{
			{Name: "fetch-a", Description: "fetches resource A"},
			{Name: "fetch-b", Description: "fetches resource B, independent of A"},
		},
	}
	if err := ValidateConcurrencyModel(independent); err != nil {
		t.Fatalf("independent concurrent units with nothing shared were refused: %v", err)
	}
}
