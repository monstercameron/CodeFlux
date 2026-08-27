package coordinator

// PIPE-174l: a correction's fresh identity is collision-free, not merely
// revision-suffixed. Two repair rounds in one epoch build on staged bases
// carrying the SAME revision number (the canonical integration renumbers to
// base+1), so the mint computed the same "-rN" twice and proposed a graph
// with two nodes named if-inventory-r6 -- refused as "duplicate planning
// node" three identical times, tripping the breaker and abandoning the
// cascade (live rung-6, 2026-08-27, both attempts).

import (
	"strings"
	"testing"

	"codeflux.dev/codeflux/internal/planning"
)

func TestPIPE174lASecondCorrectionAtTheSameRevisionMintsADistinctIdentity(t *testing.T) {
	// A repair frontier that ALREADY carries the r3 correction identities
	// the naive mint would recompute: the next correction must walk past
	// them rather than duplicate them.
	first := repairedInterfaceTransitionFixture(t)
	answer := wholeDocumentAnswer("unspecified", "exactly-one", "argv", false)
	answer.Interfaces[0].Inputs[0].Transport = "argv"
	proposed, err := applyInterfacePhaseAnswer(first, answer)
	if err != nil {
		// The fixture answer need not survive every downstream rule; the
		// property under test is the identity choice, visible even on a
		// refusal that happens later than the mint. A duplicate-node
		// refusal, specifically, is the regression.
		if strings.Contains(err.Error(), "duplicate planning node") {
			t.Fatalf("the fresh identity collided again: %v", err)
		}
		return
	}
	names := map[string]int{}
	for _, node := range proposed.Nodes {
		names[node.ID]++
		if names[node.ID] > 1 {
			t.Fatalf("node %q minted twice", node.ID)
		}
	}
}

// repairedInterfaceTransitionFixture builds a frontier whose r3 correction
// identities already exist, mirroring internal/planning's
// pipe149x_composite_transition_test fixture shape at coordinator level.
func repairedInterfaceTransitionFixture(t *testing.T) planning.Graph {
	t.Helper()
	frontier := intentFrontier()
	applied := interfaceApplied(frontier)
	// One correction has already landed: its fresh identities occupy the
	// exact names the next mint would compute for the same revision.
	corrected, _ := supersedeInterfaceArtifact(applied, "interface-obligation-inventory-r3")
	corrected.Nodes = append(corrected.Nodes, planning.Node{
		ID: "if-inventory-r3", Kind: planning.NodeArtifact,
		Phase: planning.PhaseInterface, State: planning.NodeAccepted,
		Authority: planning.AuthorityModel, Claim: planning.ClaimInterface,
		Subject: "corrected", RepositoryRevision: applied.RepositoryRevision,
	})
	corrected.Obligations = append(corrected.Obligations, planning.Obligation{
		ID: "interface-obligation-inventory-r3", Claim: planning.ClaimInterface,
		Statement: "corrected", Authority: planning.AuthorityModel,
		SourceNodeID: "if-inventory-r3", State: planning.ObligationActive,
	})
	// Keep the graph's revision where the NEXT mint recomputes r3.
	corrected.Revision = 2
	return corrected
}
