package pipeline

import "fmt"

// PIPE-025. The concurrency-model stage (conceptually stage 11, "Phase A:
// Specification"; appended as 47 — see StageConcurrencyModel's own comment
// in stages.go) records, for one unit of work, what runs concurrently, what
// those concurrent units share, and the ordering and atomicity properties
// required of that sharing.
//
// This is the artifact PIPE-029 (stage 51, concurrency-verification) tests
// against under interleaving with the race detector. A race detector finds
// a data race; it cannot tell a reader whether two goroutines were SUPPOSED
// to be ordered, or whether a sequence of operations on shared state was
// SUPPOSED to be atomic — those are claims a person has to write down
// before a check that "tests" them can mean anything at all. This
// repository already has a live example of the failure mode this stage
// exists to catch on paper before it reaches code:
// pipelineLedger.recordMeasured's check-then-claim, where the "already
// recorded" read happens under a mutex and the claim is set only after a
// SQLite round trip completes, with an adjacent comment that flatly
// asserted the two operations were atomic when they were not. A
// concurrency model that had named recordMeasured's required atomicity
// would have made that false comment falsifiable instead of merely wrong.
//
// The four kinds of fact below are kept as four distinct, separately named
// types — never one combined list of strings — precisely so a concurrent
// unit cannot be conflated with the state it shares, and so an ordering
// requirement cannot be conflated with an atomicity requirement: "A runs
// before B" and "A and B must not be interleaved at all" are different
// claims, refuted by different counterexamples, and PIPE-029's interleaving
// test needs to know which one it is testing.

// ConcurrentUnit is one thing this run's produced program runs at the same
// time as something else — a goroutine, a worker, a request handler —
// named and described independently of what it touches.
type ConcurrentUnit struct {
	// Name identifies the unit, stable across a run so the claims below can
	// refer to it and so a reader (or PIPE-029's interleaving test) can
	// recognise it in the produced source.
	Name string
	// Description says what the unit does and where it starts.
	Description string
}

// SharedItem is one piece of state more than one ConcurrentUnit reads or
// writes — a variable, a map, a file, a connection, a row. It is named
// separately from the requirement placed on it: the sharing is a fact about
// the design, and what is required of it is a separate claim carried by an
// OrderingClaim or an AtomicityClaim that names this item by Name.
type SharedItem struct {
	// Name identifies the shared item, stable across a run so ordering and
	// atomicity claims can refer to it and ValidateConcurrencyModel can
	// find them.
	Name string
	// Description says what the item is and which units reach it.
	Description string
}

// OrderingClaim states that operations on a shared item must happen in a
// required relative order — a fact a race detector cannot infer, because
// "unordered" and "ordered, but not yet exercised in that order by this
// run's own tests" look identical to it.
type OrderingClaim struct {
	// Shared names the SharedItem this claim is about.
	Shared string
	// Requirement states the required ordering in prose specific enough to
	// test: which operation, relative to which other, and why.
	Requirement string
}

// AtomicityClaim states that a sequence of operations on a shared item must
// be indivisible from the point of view of every other ConcurrentUnit —
// specifically the class of defect a check-then-act race is, where each
// half of the sequence is individually race-free and the composition of
// the two is not, which is exactly what recordMeasured's adjacent comment
// got wrong.
type AtomicityClaim struct {
	// Shared names the SharedItem this claim is about.
	Shared string
	// Requirement states what must be atomic and why splitting it is
	// unsafe — the shape of statement PIPE-029's interleaving test needs in
	// order to know what "held" means for this item.
	Requirement string
}

// ConcurrencyModel is PIPE-025's full record for one unit of work. The four
// fields are kept as four distinct, independently typed slices rather than
// one combined list so a caller cannot conflate a concurrent unit with a
// shared item, or an ordering claim with an atomicity claim, by
// construction rather than by convention.
//
// A ConcurrencyModel with no Units and no Shared is not a missing record:
// it is the honest declaration that the work is fully sequential, and
// ValidateConcurrencyModel accepts it (see the zero-value case in
// ValidateConcurrencyModel's own doc comment). Treating an empty model as
// an error would force every sequential unit of work to invent concurrency
// it does not have merely to clear this stage.
type ConcurrencyModel struct {
	Units     []ConcurrentUnit
	Shared    []SharedItem
	Ordering  []OrderingClaim
	Atomicity []AtomicityClaim
}

// UnclaimedSharedItemError is returned when a SharedItem is declared with
// neither an OrderingClaim nor an AtomicityClaim naming it (PIPE-025).
//
// Its own type, distinguishable with errors.As, because "you named
// something shared and required nothing of it" is a distinct, always-wrong
// shape from any other refusal this stage could report: a shared item with
// no requirement is exactly the gap a race detector cannot fill in for
// you, so this stage refuses to let one pass silently.
type UnclaimedSharedItemError struct {
	// Name is the SharedItem.Name that carries no claim, unmodified, so the
	// message can show the caller exactly what was refused.
	Name string
}

func (err *UnclaimedSharedItemError) Error() string {
	return fmt.Sprintf(
		"shared item %q is declared with no ordering or atomicity claim: "+
			"a race detector cannot infer what ordering or atomicity was "+
			"required of it, so this model must state one before it can "+
			"be accepted", err.Name)
}

// ValidateConcurrencyModel is the clean named accessor this stage exposes
// (PIPE-025), and the one PIPE-029's concurrency-verification checks its
// interleaving evidence against. It is checkable with no race detector
// present, on any host, because it reasons only about the declared model —
// never about the produced program's actual runtime behaviour, which is
// PIPE-029's job and requires the race detector's declared Ubuntu AMD64 CI
// job to perform.
//
// It refuses with *UnclaimedSharedItemError, naming the item, the first
// time it finds a SharedItem with neither an OrderingClaim nor an
// AtomicityClaim referring to it by name. A model with zero Units and zero
// Shared items — a fully sequential unit of work — passes with a nil
// error: the absence of concurrency is a fact this stage can state
// honestly, not a fact this stage has no way to represent.
func ValidateConcurrencyModel(model ConcurrencyModel) error {
	claimed := make(map[string]bool, len(model.Ordering)+len(model.Atomicity))
	for _, claim := range model.Ordering {
		claimed[claim.Shared] = true
	}
	for _, claim := range model.Atomicity {
		claimed[claim.Shared] = true
	}
	for _, item := range model.Shared {
		if !claimed[item.Name] {
			return &UnclaimedSharedItemError{Name: item.Name}
		}
	}
	return nil
}
