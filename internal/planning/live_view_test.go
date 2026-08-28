package planning

import "testing"

func TestLiveViewExcludesInvalidatedHistoryAndSeparatesAuthority(t *testing.T) {
	graph := compilablePlanningGraph()
	history := graph.Nodes[1]
	history.ID = "interface-history"
	history.State = NodeInvalidated
	graph.Nodes = append(graph.Nodes, history)
	graph.Edges = append(graph.Edges, Edge{From: graph.Nodes[0].ID, To: history.ID, Kind: EdgeGroundedIn})
	view := graph.LiveView()
	for _, node := range view.Nodes {
		if node.ID == history.ID {
			t.Fatal("live view exposed invalidated history")
		}
	}
	for _, edge := range view.Edges {
		if edge.To == history.ID || edge.From == history.ID {
			t.Fatal("live view retained wiring into invalidated history")
		}
	}
	if len(view.AuthorityBindings) == 0 || view.AuthorityBindings[0].ActorAuthority == "" || view.AuthorityBindings[0].ClaimProvenance == "" {
		t.Fatalf("live view omitted typed authority: %#v", view.AuthorityBindings)
	}
}
