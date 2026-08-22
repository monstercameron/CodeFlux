package coordinator

import (
	"testing"

	"codeflux.dev/codeflux/internal/planning"
)

// PIPE-149h. On an atomic repair the host normalizes only the unresolved
// entries that repair ADDED, and leaves inherited ones strictly alone.

func repairBaseGraph(entryIDs ...string) planning.Graph {
	unresolved := make([]planning.InterfaceUnresolved, 0, len(entryIDs))
	for _, id := range entryIDs {
		unresolved = append(unresolved, planning.InterfaceUnresolved{ID: id})
	}
	return planning.Graph{Nodes: []planning.Node{{
		ID: "if-inventory-r4", Phase: planning.PhaseInterface, State: planning.NodeAccepted,
		Interface: &planning.InterfaceSpecification{
			ID: "if-inventory", Surfaces: []planning.InterfaceSurface{{
				ID: "if-stderr", Unresolved: unresolved,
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
	base := repairBaseGraph("unresolved-stderr-existing")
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

// The lease. An inherited entry that is itself defective is NOT the host's to
// clean up: nobody scheduled it, and touching it is the collateral mutation
// PIPE-146e removed.
func TestPIPE149h_InheritedEntriesAreNeverTouched(t *testing.T) {
	base := repairBaseGraph("unresolved-a", "unresolved-b")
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
	base := repairBaseGraph("unresolved-inherited")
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
	base := repairBaseGraph("unresolved-inherited")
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
