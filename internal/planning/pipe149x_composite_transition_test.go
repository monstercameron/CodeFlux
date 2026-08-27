package planning

// PIPE-149x. An interface repair mints a fresh node per correction, so a
// sequential repair chain's accumulated tip carries the first correction's
// node INVALIDATED -- a node the chain's root never had. Each staged link is
// a legal transition; the same tip read as ONE step from the root is refused
// as "adds unauthorized node" (rung 151, 2026-08-22 pass 20, node
// if-inventory-r4 against a revision-3 base). These pin both halves: the
// link is legal, the composite reading is refused, which is exactly why
// PrepareFinalCandidate validates a chain tip against its own staged parent
// rather than the batch base.

import (
	"strings"
	"testing"
)

// repairedInterfaceTransition is the second staged link: the accepted
// interface artifact is superseded under a fresh identity, exactly the shape
// supersedeInterfaceArtifact produces -- predecessor invalidated, its
// obligation superseded, the correction consuming both the intent and the
// superseded obligation.
func repairedInterfaceTransition() Graph {
	graph := validInterfaceTransition()
	graph.Revision = 3
	graph.Nodes[1].State = NodeInvalidated
	graph.Obligations[1].State = ObligationSuperseded
	graph.Obligations[1].SupersededByID = "o-interface-r3"
	graph.Nodes = append(graph.Nodes, Node{ID: "interface-r3", Kind: NodeArtifact,
		Phase: PhaseInterface, State: NodeAccepted, Authority: AuthorityModel,
		Claim: ClaimInterface, Subject: "stdout", RepositoryRevision: "repo",
		InputObligationIDs:    []string{"o-intent", "o-interface"},
		ProducedObligationIDs: []string{"o-interface-r3"},
		Interface:             testInterfaceSpecification()})
	graph.Edges = append(graph.Edges,
		Edge{From: "intent", To: "interface-r3", Kind: EdgeRefines},
		Edge{From: "intent", To: "interface-r3", Kind: EdgeGroundedIn})
	graph.Obligations = append(graph.Obligations, Obligation{ID: "o-interface-r3",
		Claim: ClaimInterface, Statement: "write ok to stdout",
		Authority: AuthorityModel, SourceNodeID: "interface-r3", State: ObligationActive})
	graph.Dispositions = append(graph.Dispositions,
		Disposition{PhaseNodeID: "interface-r3", InputObligationID: "o-intent",
			Kind: DispositionSpecialized, OutputObligationIDs: []string{"o-interface-r3"},
			Evidence: "explicit output"},
		Disposition{PhaseNodeID: "interface-r3", InputObligationID: "o-interface",
			Kind: DispositionSuperseded, OutputObligationIDs: []string{"o-interface-r3"},
			Evidence: "supersedes the refused proposal"})
	return graph
}

func TestPIPE149x_EachStagedRepairLinkIsLegal(t *testing.T) {
	if err := ValidateTransition(transitionSeed(), validInterfaceTransition(), PhaseInterface); err != nil {
		t.Fatalf("first staged link refused: %v", err)
	}
	if err := ValidateTransition(validInterfaceTransition(), repairedInterfaceTransition(), PhaseInterface); err != nil {
		t.Fatalf("repair link refused against its own staged parent: %v", err)
	}
}

func TestPIPE149x_TheCompositeReadingRefusesRecordedSupersession(t *testing.T) {
	// The renumbered accumulated tip, read as one step from the chain root:
	// the first correction's node arrives already invalidated, which the
	// single-step vocabulary can only call an unauthorized addition. This
	// refusal is CORRECT for a genuinely merged document; it is the reason a
	// sequential chain must never be validated this way.
	composite := repairedInterfaceTransition()
	composite.Revision = transitionSeed().Revision + 1
	err := ValidateTransition(transitionSeed(), composite, PhaseInterface)
	if err == nil {
		t.Fatal("the composite reading passed; if the vocabulary now admits " +
			"recorded supersession, PrepareFinalCandidate's chain path and " +
			"this pin should be revisited together")
	}
	if !strings.Contains(err.Error(), "adds unauthorized node") {
		t.Fatalf("the composite refusal changed shape: %v", err)
	}
}
