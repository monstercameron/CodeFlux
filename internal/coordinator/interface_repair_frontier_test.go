package coordinator

import (
	"testing"

	"codeflux.dev/codeflux/internal/planning"
)

// intentFrontier is the shape the interface phase is built for: one intent
// node, one active obligation.
func intentFrontier() planning.Graph {
	return planning.Graph{
		Revision: 2,
		Nodes: []planning.Node{{
			ID: "depth-intent", Kind: planning.NodeArtifact,
			Phase: planning.PhaseInterface, Subject: "print one line",
		}},
		Obligations: []planning.Obligation{{
			ID: "intent-obligation", State: planning.ObligationActive,
		}},
	}
}

// interfaceApplied is what a completed interface attempt leaves behind, and
// therefore what a blocked hostile review hands back to the repair.
func interfaceApplied(frontier planning.Graph) planning.Graph {
	frontier.Revision++
	frontier.Nodes = append(frontier.Nodes, planning.Node{
		ID: "if-inventory", Kind: planning.NodeArtifact,
		Phase: planning.PhaseInterface, State: planning.NodeAccepted,
		InputObligationIDs:    []string{"intent-obligation"},
		ProducedObligationIDs: []string{"interface-obligation-inventory"},
		Interface:             &planning.InterfaceSpecification{ID: "if-inventory", Kind: "inventory"},
	})
	frontier.Obligations = append(frontier.Obligations, planning.Obligation{
		ID: "interface-obligation-inventory", SourceNodeID: "if-inventory",
		State: planning.ObligationActive,
	})
	return frontier
}

// TestTheIntentObligationIsFoundOnBothShapes.
//
// On a first attempt it is the only obligation. On a repair it is the one no
// interface node produced — picking the wrong one would build the corrected
// artifact on top of the refused one's output.
func TestTheIntentObligationIsFoundOnBothShapes(t *testing.T) {
	intent, repairing := interfaceIntentObligation(intentFrontier())
	if intent != "intent-obligation" || repairing {
		t.Fatalf("first attempt = (%q, %t), want the intent obligation and no repair",
			intent, repairing)
	}
	intent, repairing = interfaceIntentObligation(interfaceApplied(intentFrontier()))
	if intent != "intent-obligation" || !repairing {
		t.Fatalf("repair = (%q, %t), want the intent obligation and a repair",
			intent, repairing)
	}
}

// TestACorrectionInvalidatesRatherThanRemoving is the rung-151 defect.
//
// The graph is monotone: validatePlanningTransition requires every node in the
// previous revision to still be present. Stripping the refused artifact and
// rebuilding it under the same IDs was refused with "planning transition
// rewrites or removes node".
func TestACorrectionInvalidatesRatherThanRemoving(t *testing.T) {
	previous := interfaceApplied(intentFrontier())
	corrected, replaced := supersedeInterfaceArtifact(previous, "interface-obligation-inventory-r4")
	if len(replaced) != 1 || replaced[0] != "interface-obligation-inventory" {
		// validatePhaseConservation requires every previously active obligation
		// to be consumed exactly once by a new node, so the caller needs these
		// ids to list them as inputs. Superseding is not consuming.
		t.Fatalf("replaced = %v, want the refused obligation returned for consumption", replaced)
	}

	byID := map[string]planning.Node{}
	for _, node := range corrected.Nodes {
		byID[node.ID] = node
	}
	if _, present := byID["if-inventory"]; !present {
		t.Fatal("the refused node was removed; the transition rules forbid it")
	}
	if byID["if-inventory"].State != planning.NodeInvalidated {
		t.Fatalf("state = %q, want invalidated", byID["if-inventory"].State)
	}
	if byID["depth-intent"].State == planning.NodeInvalidated {
		t.Fatal("an unrelated node was invalidated")
	}

	var produced planning.Obligation
	for _, obligation := range corrected.Obligations {
		if obligation.ID == "interface-obligation-inventory" {
			produced = obligation
		}
	}
	// IT IS SUPERSEDED, AND THE CORRECTED NODE STILL CONSUMES IT. This pin
	// used to demand the obligation stay active, on the theory that graph.go
	// forbids consuming an inactive one -- and holding that theory live left
	// the whole proposed graph invalid the moment the source node was
	// invalidated ("has no active source"). supersedeInterfaceArtifact's own
	// comment records the resolution: the refused obligation is superseded,
	// pointing at its replacement, and validateNodeObligationBindings
	// deliberately admits exactly one disposition shape against an inactive
	// obligation -- DispositionSuperseded -- which is how the correction
	// consumes what it replaces (pinned end to end in
	// internal/planning/pipe149x_composite_transition_test.go).
	if produced.State != planning.ObligationSuperseded {
		t.Fatalf("obligation state = %q, want superseded by the correction",
			produced.State)
	}
	if produced.SupersededByID != "interface-obligation-inventory-r4" {
		t.Fatalf("superseded by %q, want the correcting obligation", produced.SupersededByID)
	}
	for _, obligation := range corrected.Obligations {
		if obligation.ID == "intent-obligation" && obligation.State != planning.ObligationActive {
			t.Fatal("the intent obligation was superseded; it is what the repair builds from")
		}
	}
}

// TestAFirstAttemptIsUntouched. The correction runs only when an interface
// artifact already exists, so a first attempt must pass through unchanged.
func TestAFirstAttemptIsUntouched(t *testing.T) {
	frontier := intentFrontier()
	if _, repairing := interfaceIntentObligation(frontier); repairing {
		t.Fatal("a first attempt was treated as a repair")
	}
	corrected, replaced := supersedeInterfaceArtifact(frontier, "replacement")
	if len(replaced) != 0 {
		t.Fatalf("replaced = %v, want nothing superseded on a first attempt", replaced)
	}
	if len(corrected.Nodes) != 1 || corrected.Nodes[0].State == planning.NodeInvalidated {
		t.Fatalf("a frontier with no interface artifact was altered: %+v", corrected.Nodes)
	}
}

// TestTheCorrectionDoesNotWriteIntoTheFrontierItWasGiven.
//
// The caller copies the graph by value and then appends. A shared backing
// array would let the correction write into the graph it is correcting, which
// would surface much later as a confusing validation failure.
func TestTheCorrectionDoesNotWriteIntoTheFrontierItWasGiven(t *testing.T) {
	original := interfaceApplied(intentFrontier())
	corrected, _ := supersedeInterfaceArtifact(original, "replacement")
	corrected.Nodes = append(corrected.Nodes, planning.Node{ID: "if-inventory-r4"})

	for _, node := range original.Nodes {
		if node.ID == "if-inventory" && node.State != planning.NodeAccepted {
			t.Fatal("the correction mutated the frontier it was given")
		}
		if node.ID == "if-inventory-r4" {
			t.Fatal("an appended node appeared in the original frontier")
		}
	}
}

// TestASecondRepairTouchesOnlyWhatIsStillAccepted.
//
// A frontier corrected twice must not re-invalidate an artifact that is
// already invalidated, and must not offer its obligation for consumption a
// second time: validatePhaseConservation counts consumption exactly once, so a
// duplicate would fail the transition it is meant to satisfy.
func TestASecondRepairTouchesOnlyWhatIsStillAccepted(t *testing.T) {
	once, first := supersedeInterfaceArtifact(interfaceApplied(intentFrontier()), "first-replacement")
	if len(first) != 1 {
		t.Fatalf("first repair returned %v, want the one refused obligation", first)
	}
	twice, again := supersedeInterfaceArtifact(once, "second-replacement")
	if len(again) != 0 {
		t.Fatalf("second repair returned %v, want an already-invalidated artifact left alone", again)
	}
	invalidated := 0
	for _, node := range twice.Nodes {
		if node.State == planning.NodeInvalidated {
			invalidated++
		}
	}
	if invalidated != 1 {
		t.Fatalf("invalidated %d node(s), want only the one refused artifact", invalidated)
	}
}

// TestTheRequirementNodeIsFoundWhereverItSits.
//
// The interface phase grounds evidence against the requirement text, and used
// to read it from frontier.Nodes[0] — correct only while the graph had one
// node. A repair frontier carries the interface artifact too, and at rung 151
// the persisted graph put "if-inventory" first with a 41-character subject, so
// every evidence fragment failed to locate and was recorded with a negative
// span.
func TestTheRequirementNodeIsFoundWhereverItSits(t *testing.T) {
	const requirement = "print one line per step and exit"

	// Node zero is the intent node: the shape that always worked.
	first := planning.Graph{Nodes: []planning.Node{
		{ID: "intent-1", Subject: requirement},
	}}
	if got := requirementBearingNode(first).ID; got != "intent-1" {
		t.Fatalf("first attempt resolved %q, want intent-1", got)
	}

	// Node zero is the interface artifact: the shape that broke.
	repair := planning.Graph{Nodes: []planning.Node{
		{ID: "if-inventory", Subject: "external interaction inventory",
			Interface: &planning.InterfaceSpecification{ID: "if-inventory", Kind: "inventory"}},
		{ID: "intent-1", Subject: requirement},
	}}
	resolved := requirementBearingNode(repair)
	if resolved.ID != "intent-1" {
		t.Fatalf("repair resolved %q, want the intent node wherever it sits", resolved.ID)
	}
	if resolved.Subject != requirement {
		t.Fatalf("resolved subject = %q, want the requirement text", resolved.Subject)
	}
}

// TestASubjectlessNodeIsNotTheRequirement. A node with no subject grounds
// nothing, so it must never be chosen over one that carries the text.
func TestASubjectlessNodeIsNotTheRequirement(t *testing.T) {
	graph := planning.Graph{Nodes: []planning.Node{
		{ID: "placeholder"},
		{ID: "intent-1", Subject: "the requirement"},
	}}
	if got := requirementBearingNode(graph).ID; got != "intent-1" {
		t.Fatalf("resolved %q, want the node carrying the requirement", got)
	}
}

// TestAGraphWithNothingUsableDoesNotPanic. The fallbacks matter because this
// runs on every interface attempt, and a panic inside planning would lose the
// run rather than reject one proposal.
func TestAGraphWithNothingUsableDoesNotPanic(t *testing.T) {
	if got := requirementBearingNode(planning.Graph{}).ID; got != "" {
		t.Fatalf("resolved %q from an empty graph, want the zero node", got)
	}
	only := planning.Graph{Nodes: []planning.Node{{ID: "if-inventory",
		Interface: &planning.InterfaceSpecification{ID: "if-inventory", Kind: "inventory"}}}}
	if got := requirementBearingNode(only).ID; got != "if-inventory" {
		t.Fatalf("resolved %q, want the only node as a last resort", got)
	}
}
