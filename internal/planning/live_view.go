package planning

import (
	"slices"
	"strings"
)

// LiveGraphView is the canonical query surface for planning consumers. The
// graph retains invalidated and superseded history for audit, but execution
// and reporting must not accidentally treat two revisions of one semantic
// artifact as simultaneously authoritative.
type LiveGraphView struct {
	GraphID              string
	Revision             uint64
	Nodes                []Node
	Edges                []Edge
	ActiveObligations    []Obligation
	Dispositions         []Disposition
	InterfaceResolutions []InterfaceChoiceResolution
	AuthorityBindings    []NodeAuthorityBinding
}

// NodeAuthorityBinding keeps actor authority separate from claim provenance.
// Provenance uses the report vocabulary requested by the authority firewall;
// it never rewrites the stored actor label.
type NodeAuthorityBinding struct {
	NodeID          string
	ActorAuthority  AuthorityClass
	Claim           ClaimKind
	ClaimProvenance string
}

func (graph Graph) LiveView() LiveGraphView {
	view := LiveGraphView{GraphID: graph.ID, Revision: graph.Revision}
	liveNodes := map[string]bool{}
	for _, node := range graph.Nodes {
		if node.State == NodeInvalidated || node.State == NodeConflicting {
			continue
		}
		view.Nodes = append(view.Nodes, node)
		liveNodes[node.ID] = true
		view.AuthorityBindings = append(view.AuthorityBindings, NodeAuthorityBinding{
			NodeID: node.ID, ActorAuthority: node.Authority, Claim: node.Claim,
			ClaimProvenance: reportClaimProvenance(node),
		})
	}
	activeObligations := map[string]bool{}
	for _, obligation := range graph.Obligations {
		if obligation.State == ObligationActive && liveNodes[obligation.SourceNodeID] {
			view.ActiveObligations = append(view.ActiveObligations, obligation)
			activeObligations[obligation.ID] = true
		}
	}
	for _, edge := range graph.Edges {
		if liveNodes[edge.From] && liveNodes[edge.To] {
			view.Edges = append(view.Edges, edge)
		}
	}
	for _, disposition := range graph.Dispositions {
		if !liveNodes[disposition.PhaseNodeID] || !activeObligations[disposition.InputObligationID] {
			continue
		}
		if slices.ContainsFunc(disposition.OutputObligationIDs, func(id string) bool { return !activeObligations[id] }) {
			continue
		}
		view.Dispositions = append(view.Dispositions, disposition)
	}
	for _, resolution := range graph.InterfaceResolutions {
		if liveNodes[resolution.ExecutionNodeID] && liveNodes[resolution.VerificationNodeID] {
			view.InterfaceResolutions = append(view.InterfaceResolutions, resolution)
		}
	}
	slices.SortFunc(view.Nodes, func(a, b Node) int { return strings.Compare(a.ID, b.ID) })
	slices.SortFunc(view.Edges, func(a, b Edge) int {
		return strings.Compare(a.From+"\x00"+a.To+"\x00"+string(a.Kind), b.From+"\x00"+b.To+"\x00"+string(b.Kind))
	})
	slices.SortFunc(view.ActiveObligations, func(a, b Obligation) int { return strings.Compare(a.ID, b.ID) })
	slices.SortFunc(view.Dispositions, func(a, b Disposition) int {
		return strings.Compare(a.PhaseNodeID+"\x00"+a.InputObligationID, b.PhaseNodeID+"\x00"+b.InputObligationID)
	})
	slices.SortFunc(view.InterfaceResolutions, func(a, b InterfaceChoiceResolution) int { return strings.Compare(a.UnresolvedID, b.UnresolvedID) })
	slices.SortFunc(view.AuthorityBindings, func(a, b NodeAuthorityBinding) int { return strings.Compare(a.NodeID, b.NodeID) })
	return view
}

func reportClaimProvenance(node Node) string {
	if node.Authority == AuthorityUser {
		return "USER"
	}
	if node.Authority == AuthorityRepository {
		return "ACCEPTANCE"
	}
	if node.Derivation != nil || node.Authority == AuthorityCoordinator {
		return "DERIVED"
	}
	if node.State == NodeProposed {
		return "PROPOSED"
	}
	return "REVIEWED"
}
