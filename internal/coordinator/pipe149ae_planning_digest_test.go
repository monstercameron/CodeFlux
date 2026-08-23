package coordinator

import (
	"strings"
	"testing"

	"codeflux.dev/codeflux/internal/planning"
)

// PIPE-149ae. The abandoned cascade's accepted knowledge reaches coding as
// unreviewed guidance -- useful, ungated, and labeled for what it is.

func digestFixtureGraph() planning.Graph {
	return planning.Graph{Nodes: []planning.Node{
		{
			ID: "if-inventory-r3", State: planning.NodeAccepted, Phase: planning.PhaseInterface,
			Interface: &planning.InterfaceSpecification{
				ID: "if-inventory",
				Surfaces: []planning.InterfaceSurface{{
					ID: "if-http", Kind: "api",
					Inputs: []planning.InterfaceInput{
						{ID: "in-signup", Key: "POST /signup", Transport: "api-field"},
						{ID: "in-anon", Key: "", Transport: "api-field"},
					},
					Statuses: []planning.InterfaceStatus{
						{ID: "status-409", Condition: "address already registered", Policy: "409 taken"},
					},
				}},
				DeferredSemantics: []planning.InterfaceDeferredSemantic{
					{ID: "semantic-token", Statement: "a verification token is single-use"},
				},
			},
		},
		executionNode("execution-domain-r7", 1, "domain/account.go", planning.NodeAccepted),
		// Unaccepted knowledge must not leak into guidance.
		{
			ID: "if-ghost-r9", State: planning.NodeInvalidated, Phase: planning.PhaseInterface,
			Interface: &planning.InterfaceSpecification{ID: "if-ghost",
				Surfaces: []planning.InterfaceSurface{{ID: "if-secret", Kind: "api"}}},
		},
	}}
}

func TestPIPE149ae_TheDigestCarriesTheAcceptedKnowledge(t *testing.T) {
	digest := unreviewedPlanningDigest(digestFixtureGraph())
	for _, want := range []string{
		"UNREVIEWED PLAN DIGEST",
		"acceptance example remains the sole authority",
		"POST /signup",
		"409 taken",
		"a verification token is single-use",
		"domain/account.go",
	} {
		if !strings.Contains(digest, want) {
			t.Fatalf("digest missing %q:\n%s", want, digest)
		}
	}
	if strings.Contains(digest, "if-secret") {
		t.Fatal("an invalidated node's knowledge leaked into the digest")
	}
	if strings.Contains(digest, "in-anon") {
		t.Fatal("a keyless input carries nothing and must be omitted")
	}
}

func TestPIPE149ae_AnEmptyGraphYieldsNoDigest(t *testing.T) {
	if got := unreviewedPlanningDigest(planning.Graph{}); got != "" {
		t.Fatalf("an empty graph must yield no digest, got %q", got)
	}
}

func TestPIPE149ae_TheDigestIsBounded(t *testing.T) {
	graph := planning.Graph{}
	for index := 0; index < 400; index++ {
		graph.Nodes = append(graph.Nodes,
			executionNode(planningDigestNodeID(index), uint32(index),
				planningDigestPath(index), planning.NodeAccepted))
	}
	digest := unreviewedPlanningDigest(graph)
	if len(digest) > planningDigestByteBound {
		t.Fatalf("digest is %d bytes, bound is %d", len(digest), planningDigestByteBound)
	}
}

func planningDigestNodeID(index int) string {
	return "execution-node-" + strings.Repeat("x", 3) + string(rune('a'+index%26)) + string(rune('a'+(index/26)%26)) + string(rune('a'+(index/676)%26))
}

func planningDigestPath(index int) string {
	return "pkg" + string(rune('a'+index%26)) + string(rune('a'+(index/26)%26)) + "/" + strings.Repeat("f", 30) + string(rune('a'+index%26)) + ".go"
}

// The digest must ride the scope into the coding context and only there.
func TestPIPE149ae_TheDigestReachesTheCodingContext(t *testing.T) {
	source := readCoordinatorSource(t, "agent_execution.go")
	if !strings.Contains(source, `agentContextItem(
				"adaptive-planning/unreviewed-plan-digest", scope.planningDigest)`) {
		t.Fatal("the digest is not appended to the coding loop's repository context")
	}
	if !strings.Contains(source, "scope.planningDigest = digest") {
		t.Fatal("the degradation branch no longer carries the digest onto the scope")
	}
}
