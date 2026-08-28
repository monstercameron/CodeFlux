package coordinator

import (
	"strings"
	"testing"

	"codeflux.dev/codeflux/internal/planning"
)

// PIPE-149h. On an atomic repair the host normalizes only the unresolved
// entries that repair ADDED, and leaves inherited ones strictly alone.

// repairBaseGraph carries FULL entry content, the way a real accepted base
// does: inherited-ness is decided by identity AND content since the live
// rung-6 mutation incident (2026-08-27), so a base of bare IDs would make
// every answer copy read as repair-mutated and void these pins.
func repairBaseGraph(entries ...planning.InterfaceUnresolved) planning.Graph {
	return planning.Graph{Nodes: []planning.Node{{
		ID: "if-inventory-r4", Phase: planning.PhaseInterface, State: planning.NodeAccepted,
		Interface: &planning.InterfaceSpecification{
			ID: "if-inventory", Surfaces: []planning.InterfaceSurface{{
				ID: "if-stderr", Unresolved: entries,
			}},
		},
	}}}
}

func repairAnswer(entries ...interfaceUnresolvedAnswer) interfacePhaseAnswer {
	return interfacePhaseAnswer{Interfaces: []interfaceAnswer{{
		ID:         "if-stderr",
		Kind:       "cli",
		Inputs:     []interfaceInputAnswer{{ID: "in-one"}},
		Unresolved: entries,
	}}}
}

// The rung-151 pass-4 case: the REPAIR introduced a duplicate, and three
// attempts plus an escalation to high effort went to it.
func TestPIPE149h_ADuplicateTheRepairAddedIsCorrected(t *testing.T) {
	base := repairBaseGraph(planning.InterfaceUnresolved{
		ID: "unresolved-stderr-existing", ScopeID: "if-stderr",
		PolicyKind: "error-channel", Field: "stderr", Class: "implementation-choice",
		Constraint: "nothing may contradict the requested behavior"})
	answer := repairAnswer(
		interfaceUnresolvedAnswer{ID: "unresolved-stderr-existing", ScopeID: "if-stderr",
			PolicyKind: "error-channel", Field: "stderr", Class: "implementation-choice",
			Constraint: "nothing may contradict the requested behavior"},
		interfaceUnresolvedAnswer{ID: "unresolved-stderr-error-channel", ScopeID: "if-stderr",
			PolicyKind: "error-channel", Field: "stderr", Class: "implementation-choice",
			Constraint: "nothing may contradict the requested behavior"},
	)
	normalized, annotations := normalizeRepairAddedUnresolved(base, answer)
	kept := normalized.Interfaces[0].Unresolved
	if len(kept) != 1 || kept[0].ID != "unresolved-stderr-existing" {
		t.Fatalf("the INHERITED entry must survive and the added duplicate must give way, got %+v", kept)
	}
	if len(annotations) != 1 || annotations[0].Gate != "unresolved-duplicate-policy" {
		t.Fatalf("the correction must be recorded, got %+v", annotations)
	}
}

// The normalization result alone is deliberately useful to initial proposal
// callers, but an atomic repair must not silently lose the leaf it was paid to
// add. Rung 6's planner-only rerun did exactly that: an output-range leaf used
// policy_kind=other, collided with division rounding, disappeared, and the
// next hostile review paid to rediscover the missing result-overflow policy.
func TestPIPE149h_ADroppedRepairLeafIsAnActionableRejection(t *testing.T) {
	annotations := []interfaceGateAnnotation{{
		Gate: "unresolved-duplicate-policy", TargetID: "unresolved-integer-result-range",
		Note: `policy_kind "other" was already recorded for scope "out-integer-result"`,
	}}
	err := refusedDroppedInterfaceRepairLeaf(annotations)
	if err == nil {
		t.Fatal("lossy atomic repair normalization was accepted")
	}
	for _, required := range []string{"unresolved-integer-result-range", "unresolved-duplicate-policy", "unique canonical scope_id/policy_kind"} {
		if !strings.Contains(err.Error(), required) {
			t.Fatalf("actionable rejection omitted %q: %v", required, err)
		}
	}
	if err := refusedDroppedInterfaceRepairLeaf([]interfaceGateAnnotation{{Gate: "unresolved-class"}}); err != nil {
		t.Fatalf("non-lossy scalar correction was refused: %v", err)
	}
}

// The lease. An inherited entry that is itself defective is NOT the host's to
// clean up: nobody scheduled it, and touching it is the collateral mutation
// PIPE-146e removed.
func TestPIPE149h_InheritedEntriesAreNeverTouched(t *testing.T) {
	base := repairBaseGraph(
		planning.InterfaceUnresolved{ID: "unresolved-a", ScopeID: "nowhere",
			PolicyKind: "other", Field: "f", Class: "implementation-choice", Constraint: "c"},
		planning.InterfaceUnresolved{ID: "unresolved-b", ScopeID: "nowhere",
			PolicyKind: "other", Field: "f", Class: "implementation-choice", Constraint: "c"})
	answer := repairAnswer(
		// Both inherited, both defective: a dangling scope and a duplicate pair.
		interfaceUnresolvedAnswer{ID: "unresolved-a", ScopeID: "nowhere",
			PolicyKind: "other", Field: "f", Class: "implementation-choice", Constraint: "c"},
		interfaceUnresolvedAnswer{ID: "unresolved-b", ScopeID: "nowhere",
			PolicyKind: "other", Field: "f", Class: "implementation-choice", Constraint: "c"},
	)
	normalized, annotations := normalizeRepairAddedUnresolved(base, answer)
	if len(normalized.Interfaces[0].Unresolved) != 2 {
		t.Fatalf("no inherited entry may be removed by a repair-scoped normalization, got %+v",
			normalized.Interfaces[0].Unresolved)
	}
	if len(annotations) != 0 {
		t.Fatalf("the host must not annotate what it did not change, got %+v", annotations)
	}
}

// An added entry naming a scope that does not exist is the repair's own
// output, so it is the host's to drop.
func TestPIPE149h_AnAddedDanglingScopeIsDropped(t *testing.T) {
	base := repairBaseGraph()
	answer := repairAnswer(interfaceUnresolvedAnswer{
		ID: "unresolved-new", ScopeID: "if-stderr-nonexistent", PolicyKind: "other",
		Field: "f", Class: "implementation-choice", Constraint: "c"})
	normalized, annotations := normalizeRepairAddedUnresolved(base, answer)
	if len(normalized.Interfaces[0].Unresolved) != 0 {
		t.Fatalf("an added entry scoped to nothing must be dropped, got %+v",
			normalized.Interfaces[0].Unresolved)
	}
	if len(annotations) != 1 || annotations[0].Gate != "unresolved-unknown-scope" {
		t.Fatalf("expected one unknown-scope annotation, got %+v", annotations)
	}
}

// An added entry that collides with an inherited one must be the one dropped,
// in either emission order, because the inherited entry is the one the host
// has no authority over.
func TestPIPE149h_TheInheritedEntryWinsRegardlessOfOrder(t *testing.T) {
	base := repairBaseGraph(planning.InterfaceUnresolved{
		ID: "unresolved-inherited", ScopeID: "if-stderr",
		PolicyKind: "other", Field: "f", Class: "implementation-choice", Constraint: "c"})
	added := interfaceUnresolvedAnswer{ID: "unresolved-added", ScopeID: "if-stderr",
		PolicyKind: "other", Field: "f", Class: "implementation-choice", Constraint: "c"}
	inherited := interfaceUnresolvedAnswer{ID: "unresolved-inherited", ScopeID: "if-stderr",
		PolicyKind: "other", Field: "f", Class: "implementation-choice", Constraint: "c"}
	for name, answer := range map[string]interfacePhaseAnswer{
		"added first":     repairAnswer(added, inherited),
		"inherited first": repairAnswer(inherited, added),
	} {
		normalized, _ := normalizeRepairAddedUnresolved(base, answer)
		kept := normalized.Interfaces[0].Unresolved
		if len(kept) != 1 || kept[0].ID != "unresolved-inherited" {
			t.Fatalf("%s: the inherited entry must be the survivor, got %+v", name, kept)
		}
	}
}

// A sound repair must be left completely alone.
func TestPIPE149h_ASoundRepairIsUnchanged(t *testing.T) {
	base := repairBaseGraph(planning.InterfaceUnresolved{
		ID: "unresolved-inherited", ScopeID: "if-stderr",
		PolicyKind: "other", Field: "f", Class: "implementation-choice", Constraint: "c"})
	answer := repairAnswer(
		interfaceUnresolvedAnswer{ID: "unresolved-inherited", ScopeID: "if-stderr",
			PolicyKind: "other", Field: "f", Class: "implementation-choice", Constraint: "c"},
		interfaceUnresolvedAnswer{ID: "unresolved-added", ScopeID: "in-one",
			PolicyKind: "missing", Field: "f", Class: "implementation-choice", Constraint: "c"},
	)
	normalized, annotations := normalizeRepairAddedUnresolved(base, answer)
	if len(normalized.Interfaces[0].Unresolved) != 2 || len(annotations) != 0 {
		t.Fatalf("a sound repair must pass through untouched, got %+v / %+v",
			normalized.Interfaces[0].Unresolved, annotations)
	}
}

// The live rung-6 incident (2026-08-27): the repair MUTATED an inherited
// entry's scope to an invented concept ("semantic-rpn-evaluation:+"), and
// identity-only inheritance filed the mutation under "not this repair's to
// touch", handing the invented scope to the validator three paid turns
// running. A mutated inherited entry is repair-authored in substance and is
// normalized exactly like an added one.
func TestPIPE149h_AMutatedInheritedEntryIsTheRepairsOwnOutput(t *testing.T) {
	base := repairBaseGraph(planning.InterfaceUnresolved{
		ID: "unresolved-arithmetic-overflow", ScopeID: "if-stderr",
		PolicyKind: "range", Field: "operand", Class: "implementation-choice",
		Constraint: "bounded signed arithmetic"})
	answer := repairAnswer(interfaceUnresolvedAnswer{
		ID: "unresolved-arithmetic-overflow", ScopeID: "semantic-rpn-evaluation:+",
		PolicyKind: "range", Field: "operand", Class: "implementation-choice",
		Constraint: "bounded signed arithmetic"})
	normalized, annotations := normalizeRepairAddedUnresolved(base, answer)
	if len(normalized.Interfaces[0].Unresolved) != 0 {
		t.Fatalf("a mutation onto an invented scope survived: %+v",
			normalized.Interfaces[0].Unresolved)
	}
	if len(annotations) != 1 || annotations[0].Gate != "unresolved-unknown-scope" {
		t.Fatalf("the drop must be recorded as the repair's own output, got %+v", annotations)
	}
}
