package coordinator

// PIPE-151ci: rung 159's architecture cleared hostile review with its HTTP
// interaction component fully disconnected from the acceptance path — the
// defect surfaced one phase later as a blocked behavior review, where it is
// unrepairable because behavior is a deterministic projection of the
// architecture. Connectivity is now a deterministic host rejection at the
// phase where the grouping lever exists.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"codeflux.dev/codeflux/internal/planning"
)

func TestPIPE151ci_StrandedComponentIsNamed(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("testdata", "pipe151ch_rung159_rev6_frontier.json"))
	if err != nil {
		t.Fatalf("fixture: %v", err)
	}
	var frontier planning.Graph
	if err := json.Unmarshal(raw, &frontier); err != nil {
		t.Fatalf("decode fixture: %v", err)
	}
	var spec *planning.ArchitectureSpecification
	for _, node := range frontier.Nodes {
		if node.Architecture != nil && node.State == planning.NodeAccepted {
			spec = node.Architecture
		}
	}
	if spec == nil {
		t.Fatal("fixture holds no accepted architecture")
	}
	stranded := architectureStrandedComponents(*spec, map[string]planning.SemanticRelation{}, map[string]planning.SemanticSource{})
	if len(stranded) != 1 || stranded[0] != `"component-http-output-interaction"` {
		t.Fatalf("the disconnected HTTP component must be named, got %v", stranded)
	}
}

func TestPIPE151ci_ConnectedArchitecturePasses(t *testing.T) {
	spec := planning.ArchitectureSpecification{
		Components: []planning.ArchitectureComponent{
			{ID: "component-a"}, {ID: "component-b"}, {ID: "component-demo"},
		},
		Dependencies: []planning.ArchitectureDependency{
			{FromComponentID: "component-a", ToComponentID: "component-b"},
			{FromComponentID: "component-b", ToComponentID: "component-demo"},
		},
		VerificationAttachments: []planning.ArchitectureVerificationAttachment{
			{RelationID: "relation-acceptance-oracle", ComponentID: "component-demo"},
		},
	}
	if stranded := architectureStrandedComponents(spec, map[string]planning.SemanticRelation{}, map[string]planning.SemanticSource{}); len(stranded) != 0 {
		t.Fatalf("a transitively connected architecture must pass, got %v", stranded)
	}
	// No attachments at all: the rule abstains rather than stranding everything.
	spec.VerificationAttachments = nil
	if stranded := architectureStrandedComponents(spec, map[string]planning.SemanticRelation{}, map[string]planning.SemanticSource{}); len(stranded) != 0 {
		t.Fatalf("without attachments the rule must abstain, got %v", stranded)
	}
}
