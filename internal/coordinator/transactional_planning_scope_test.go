package coordinator

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/planning"
	"codeflux.dev/codeflux/internal/providers"
	"codeflux.dev/codeflux/internal/repair"
)

func TestCanonicalPlanningProviderFailureClassBlocksInvalidRequestsOnly(t *testing.T) {
	if got := canonicalPlanningProviderFailureClass(providers.ErrInvalidRequest); got != domain.RepairFailureBlocked {
		t.Fatalf("invalid provider request classified as %q", got)
	}
	if got := canonicalPlanningProviderFailureClass(providers.ErrTransport); got != domain.RepairFailureProvider {
		t.Fatalf("transient transport failure classified as %q", got)
	}
}

func TestObservePlanningRepairScopeAllowsChildEditOnlyOnAssignedChild(t *testing.T) {
	before := planningScopeGraph(t)
	after := before
	after.Nodes = append([]planning.Node(nil), before.Nodes...)
	copySpec := *before.Nodes[0].Interface
	after.Nodes[0].Interface = &copySpec
	after.Nodes[0].Interface.Surfaces = append([]planning.InterfaceSurface(nil), copySpec.Surfaces...)
	after.Nodes[0].Interface.Surfaces[0].Inputs = append([]planning.InterfaceInput(nil), copySpec.Surfaces[0].Inputs...)
	after.Nodes[0].Interface.Surfaces[0].Inputs[0].Constraints = []string{"repaired constraint"}

	observed, err := observePlanningRepairScope(before, after, []repair.Surface{{Kind: repair.SurfaceAPI, Name: "input-a"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(observed.ChangedIDs) != 1 || observed.ChangedIDs[0] != "input-a" || !isCanonicalSHA256(observed.Hash) {
		t.Fatalf("unexpected observed scope: %#v", observed)
	}
	if _, err := observePlanningRepairScope(before, after, []repair.Surface{{Kind: repair.SurfaceAPI, Name: "input-b"}}); err == nil {
		t.Fatal("expected an unrelated lease to reject the child edit")
	}
}

func TestPlanningRepairObservedSurfacesIncludesOnlyExactReviewerRouting(t *testing.T) {
	before := planningScopeGraph(t)
	after := before
	after.Nodes = append([]planning.Node(nil), before.Nodes...)
	copySpec := *before.Nodes[0].Interface
	after.Nodes[0].Interface = &copySpec
	after.Nodes[0].Interface.Surfaces = append([]planning.InterfaceSurface(nil), copySpec.Surfaces...)
	after.Nodes[0].Interface.Surfaces[0].Inputs = append([]planning.InterfaceInput(nil), copySpec.Surfaces[0].Inputs...)
	after.Nodes[0].Interface.Surfaces[0].Inputs[0].Constraints = []string{"reviewed repair"}

	binding := planningRepairDispatchBinding{
		ScheduledSurfaces:     []repair.Surface{{Kind: repair.SurfaceInvariant, Name: "coarse-review-finding"}},
		AuthorizedArtifactIDs: []string{"surface-a", "surface-a", ""},
	}
	if _, err := observePlanningRepairScope(before, after, planningRepairObservedSurfaces(binding)); err != nil {
		t.Fatalf("exact reviewer routing was not applied to patch admission: %v", err)
	}
	binding.AuthorizedArtifactIDs = []string{"surface-b"}
	if _, err := observePlanningRepairScope(before, after, planningRepairObservedSurfaces(binding)); err == nil {
		t.Fatal("unrelated reviewer routing authorized a sibling repair")
	}
}

func TestScheduledExecutionRepairArtifactsClosesDerivedChoiceBindings(t *testing.T) {
	before := planning.Graph{Nodes: []planning.Node{
		{ID: "execution-main-r12", Phase: planning.PhaseExecution, State: planning.NodeAccepted, Execution: &planning.ExecutionSpecification{ID: "unit-main"}},
		{ID: "verification-interface-choices-r12", Phase: planning.PhaseExecution, State: planning.NodeAccepted, Verification: &planning.VerificationSpecification{Strategy: "implementation-choice-review-candidate", ChoiceAssertions: []planning.VerificationChoiceAssertion{{ID: "assertion-old"}}}},
	}}
	after := planning.Graph{Nodes: []planning.Node{
		{ID: "execution-domain-r13", Phase: planning.PhaseExecution, State: planning.NodeAccepted, Execution: &planning.ExecutionSpecification{ID: "unit-domain"}},
		{ID: "verification-interface-choices-r13", Phase: planning.PhaseExecution, State: planning.NodeAccepted, Verification: &planning.VerificationSpecification{Strategy: "model-selected-implementation-choice-candidate", ChoiceAssertions: []planning.VerificationChoiceAssertion{{ID: "assertion-new"}}}},
	}}
	units := scheduledExecutionRepairArtifactIDs(before, after, map[string]bool{"execution-main-r12": true})
	if !units["unit-domain"] || !units["assertion-new"] {
		t.Fatalf("unit replacement did not carry its derived choice bindings: %+v", units)
	}
	// A choice-scoped repair necessarily rewrites the units that implement and
	// test the choice as well. Neither closure reaches upstream semantic state.
	choices := scheduledExecutionRepairArtifactIDs(before, after, map[string]bool{"verification-interface-choices-r12": true})
	if !choices["assertion-new"] || !choices["unit-domain"] {
		t.Fatalf("choice aggregate closure must reach the units that carry the choices: %+v", choices)
	}
}

func TestObservePlanningRepairScopeReturnsTypedNoObservableChange(t *testing.T) {
	graph := planningScopeGraph(t)
	_, err := observePlanningRepairScope(graph, graph, []repair.Surface{{Kind: repair.SurfaceAPI, Name: "input-a"}})
	if !errors.Is(err, errPlanningRepairNoObservableChange) {
		t.Fatalf("unchanged repair returned %v, want typed no-observable-change", err)
	}
}

func TestObservePlanningRepairScopeTreatsCompiledArchitectureBoundariesAsHostEnvelope(t *testing.T) {
	before := planning.Graph{ID: "graph", Nodes: []planning.Node{{ID: "architecture-r1", Phase: planning.PhaseArchitecture, State: planning.NodeAccepted,
		Architecture: &planning.ArchitectureSpecification{Components: []planning.ArchitectureComponent{
			{ID: "component-domain", SemanticRelationIDs: []string{"relation-domain"}},
			{ID: "component-output", SemanticRelationIDs: []string{"relation-output"}},
		}, Boundaries: []planning.ArchitectureBoundary{{ID: "boundary-semantic-1", Kind: "semantic-separation", ComponentIDs: []string{"component-domain", "component-output"}}}},
	}}}
	after := before
	after.Nodes = append([]planning.Node(nil), before.Nodes...)
	spec := *before.Nodes[0].Architecture
	after.Nodes[0].Architecture = &spec
	after.Nodes[0].Architecture.Boundaries = []planning.ArchitectureBoundary{{ID: "boundary-semantic-2", Kind: "semantic-separation", ComponentIDs: []string{"component-domain", "component-output"}}}
	observed, err := observePlanningRepairScope(before, after, []repair.Surface{{Kind: repair.SurfaceDependency, Name: "component-domain"}})
	if err != nil {
		t.Fatalf("host-compiled boundary regeneration was treated as a model lease breach: %v", err)
	}
	if !slices.Contains(observed.ChangedIDs, "boundary-semantic-1") || !slices.Contains(observed.ChangedIDs, "boundary-semantic-2") {
		t.Fatalf("boundary regeneration was not retained in the observed transaction: %#v", observed)
	}
}

func TestObservePlanningRepairScopeDetectsCurrentReversionPresentInHistory(t *testing.T) {
	relationA := planning.SemanticRelation{ID: "relation-server", Kind: "constraint", SubjectSourceID: "source-listener", SourceIDs: []string{"source-signup-address"}}
	relationB := relationA
	relationB.SourceIDs = []string{"source-signup-address", "source-listener"}
	before := planning.Graph{ID: "graph", Nodes: []planning.Node{
		{ID: "semantics-a", Phase: planning.PhaseSemantics, State: planning.NodeAccepted, Semantics: &planning.ProgramSemanticsSpecification{Relations: []planning.SemanticRelation{relationA}}},
		{ID: "semantics-b", Phase: planning.PhaseSemantics, State: planning.NodeAccepted, Semantics: &planning.ProgramSemanticsSpecification{Relations: []planning.SemanticRelation{relationB}}},
	}}
	after := before
	after.Nodes = append(append([]planning.Node(nil), before.Nodes...), planning.Node{
		ID: "semantics-a-again", Phase: planning.PhaseSemantics, State: planning.NodeAccepted,
		Semantics: &planning.ProgramSemanticsSpecification{Relations: []planning.SemanticRelation{relationA}},
	})
	observed, err := observePlanningRepairScope(before, after, []repair.Surface{{Kind: repair.SurfaceDependency, Name: relationA.ID}})
	if err != nil {
		t.Fatalf("current reversion was hidden by retained history: %v", err)
	}
	if !slices.Equal(observed.ChangedIDs, []string{relationA.ID}) {
		t.Fatalf("current reversion scope=%v", observed.ChangedIDs)
	}
}

func TestObservePlanningRepairScopeRequiresParentAuthorityForNewChild(t *testing.T) {
	before := planningScopeGraph(t)
	after := before
	after.Nodes = append([]planning.Node(nil), before.Nodes...)
	copySpec := *before.Nodes[0].Interface
	after.Nodes[0].Interface = &copySpec
	after.Nodes[0].Interface.Surfaces = append([]planning.InterfaceSurface(nil), copySpec.Surfaces...)
	after.Nodes[0].Interface.Surfaces[0].Inputs = append(append([]planning.InterfaceInput(nil), copySpec.Surfaces[0].Inputs...), planning.InterfaceInput{ID: "input-new", Name: "new", Constraints: []string{"required"}})
	if _, err := observePlanningRepairScope(before, after, []repair.Surface{{Kind: repair.SurfaceAPI, Name: "surface-a"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := observePlanningRepairScope(before, after, []repair.Surface{{Kind: repair.SurfaceAPI, Name: "input-a"}}); err == nil {
		t.Fatal("expected child-only authority to reject adding a sibling")
	}
}

func TestObservePlanningRepairScopeAllowsOnlyNewRelationBoundToScheduledSemanticSubject(t *testing.T) {
	before := planning.Graph{ID: "graph", Nodes: []planning.Node{
		{ID: "if-node", State: planning.NodeAccepted, Interface: &planning.InterfaceSpecification{ID: "if-spec", DeferredSemantics: []planning.InterfaceDeferredSemantic{{ID: "semantic-wrong-token", Statement: "wrong token preserves the real token"}, {ID: "semantic-login", Statement: "unverified login is refused"}}}},
		{ID: "semantics-r1", State: planning.NodeAccepted, Semantics: &planning.ProgramSemanticsSpecification{Relations: []planning.SemanticRelation{{ID: "relation-wrong-token-constraint", Kind: "constraint", SubjectSourceID: "source-if-node-deferred-semantic-wrong-token", SourceIDs: []string{"source-input"}}}}},
	}}
	after := before
	after.Nodes = append([]planning.Node(nil), before.Nodes...)
	copySpec := *before.Nodes[1].Semantics
	copySpec.Relations = append(append([]planning.SemanticRelation(nil), copySpec.Relations...), planning.SemanticRelation{ID: "relation-wrong-token-feasibility", Kind: "feasibility", SubjectSourceID: "source-if-node-deferred-semantic-wrong-token", SourceIDs: []string{"source-input"}, RelationIDs: []string{"relation-wrong-token-constraint"}})
	after.Nodes[1].Semantics = &copySpec
	if _, err := observePlanningRepairScope(before, after, []repair.Surface{{Kind: repair.SurfaceInvariant, Name: "semantic-wrong-token"}}); err != nil {
		t.Fatalf("scheduled semantic subject did not authorize its new relation path: %v", err)
	}
	if _, err := observePlanningRepairScope(before, after, []repair.Surface{{Kind: repair.SurfaceInvariant, Name: "semantic-login"}}); err == nil {
		t.Fatal("an unrelated semantic subject authorized a new relation path")
	}
}

func TestObservePlanningRepairScopeAllowsNewUnresolvedLeafScopedToAssignedChild(t *testing.T) {
	before := planningScopeGraph(t)
	after := before
	after.Nodes = append([]planning.Node(nil), before.Nodes...)
	copySpec := *before.Nodes[0].Interface
	after.Nodes[0].Interface = &copySpec
	after.Nodes[0].Interface.Surfaces = append([]planning.InterfaceSurface(nil), copySpec.Surfaces...)
	after.Nodes[0].Interface.Surfaces[0].Unresolved = []planning.InterfaceUnresolved{{
		ID: "unresolved-input-a-wire-key", ScopeID: "input-a", PolicyKind: "other",
		Field: "wire key", Class: "implementation-choice", Constraint: "must preserve the logical input",
	}}
	if _, err := observePlanningRepairScope(before, after, []repair.Surface{{Kind: repair.SurfaceAPI, Name: "input-a"}}); err != nil {
		t.Fatalf("assigned child did not authorize its scoped unresolved leaf: %v", err)
	}
	if _, err := observePlanningRepairScope(before, after, []repair.Surface{{Kind: repair.SurfaceAPI, Name: "input-b"}}); err == nil {
		t.Fatal("a sibling assignment authorized another child's unresolved leaf")
	}
}

func TestObservePlanningRepairScopeAllowsScheduledChildRemovalEnvelopeOnly(t *testing.T) {
	before := planningScopeGraph(t)
	before.Nodes[0].Interface.EvidenceRecords = []planning.InterfaceEvidence{{
		ID: "requirement-evidence-input-a", ScopeID: "surface-a", Fragment: "input a", Start: 0, End: 7,
	}}
	before.Nodes[0].Interface.Surfaces[0].Inputs[0].EvidenceIDs = []string{"requirement-evidence-input-a"}
	after := before
	after.Nodes = append([]planning.Node(nil), before.Nodes...)
	copySpec := *before.Nodes[0].Interface
	after.Nodes[0].Interface = &copySpec
	after.Nodes[0].Interface.EvidenceRecords = nil
	after.Nodes[0].Interface.Surfaces = append([]planning.InterfaceSurface(nil), copySpec.Surfaces...)
	after.Nodes[0].Interface.Surfaces[0].Inputs = []planning.InterfaceInput{copySpec.Surfaces[0].Inputs[1]}

	observed, err := observePlanningRepairScope(before, after, []repair.Surface{{Kind: repair.SurfaceAPI, Name: "input-a"}})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(observed.ChangedIDs, "input-a") || !slices.Contains(observed.ChangedIDs, "surface-a") ||
		!slices.Contains(observed.ChangedIDs, "requirement-evidence-input-a@surface-a") {
		t.Fatalf("scheduled removal did not retain its exact child and owner-envelope evidence: %#v", observed)
	}
	if _, err := observePlanningRepairScope(before, after, []repair.Surface{{Kind: repair.SurfaceAPI, Name: "input-b"}}); err == nil {
		t.Fatal("a sibling lease authorized removal of a different child")
	}
}

func TestObservePlanningRepairScopeAllowsScheduledRemovalWithRetainedHistoricalChild(t *testing.T) {
	before := planningScopeGraph(t)
	historical := before.Nodes[0]
	current := before.Nodes[0]
	current.ID = "node-interface-current"
	before.Nodes = []planning.Node{historical, current}

	after := before
	after.Nodes = append([]planning.Node(nil), before.Nodes...)
	currentSpec := *before.Nodes[1].Interface
	after.Nodes[1].Interface = &currentSpec
	after.Nodes[1].Interface.Surfaces = append([]planning.InterfaceSurface(nil), currentSpec.Surfaces...)
	after.Nodes[1].Interface.Surfaces[0].Inputs = []planning.InterfaceInput{currentSpec.Surfaces[0].Inputs[1]}

	observed, err := observePlanningRepairScope(before, after, []repair.Surface{{Kind: repair.SurfaceAPI, Name: "input-a"}})
	if err != nil {
		t.Fatalf("retained historical child hid the scheduled owner-envelope removal: %v", err)
	}
	if !slices.Contains(observed.ChangedIDs, "surface-a") {
		t.Fatalf("scheduled removal omitted its changed owner envelope: %#v", observed)
	}

	bad := after
	bad.Nodes = append([]planning.Node(nil), after.Nodes...)
	badSpec := *after.Nodes[1].Interface
	bad.Nodes[1].Interface = &badSpec
	bad.Nodes[1].Interface.Surfaces = append([]planning.InterfaceSurface(nil), badSpec.Surfaces...)
	bad.Nodes[1].Interface.Surfaces[0].Kind = "mutated-owner-kind"
	if _, err := observePlanningRepairScope(before, bad, []repair.Surface{{Kind: repair.SurfaceAPI, Name: "input-a"}}); err == nil {
		t.Fatal("scheduled child authority admitted an unrelated owner scalar mutation")
	}
}

func TestPlanningArtifactIndexAggregatesRepeatedProjectionIdentities(t *testing.T) {
	graph := planningScopeGraph(t)
	graph.Nodes = append(graph.Nodes, graph.Nodes[0])
	before, err := indexPlanningArtifacts(graph)
	if err != nil {
		t.Fatalf("identical embedded record: %v", err)
	}

	graph.Nodes[1].State = planning.NodeInvalidated
	after, err := indexPlanningArtifacts(graph)
	if err != nil {
		t.Fatalf("repeated projection identity: %v", err)
	}
	if before.hashes["node-interface"] == after.hashes["node-interface"] {
		t.Fatal("a changed projection layer did not alter the semantic ID aggregate")
	}
}

func TestObservePlanningRepairScopeIgnoresIdenticalRetainedHistoryDefinitions(t *testing.T) {
	before := planningScopeGraph(t)
	before.Nodes[0].Interface.Surfaces[0].Inputs[1].Constraints = []string{}
	before.Obligations = []planning.Obligation{{ID: "interface-obligation", Claim: planning.ClaimInterface, Statement: "old", State: planning.ObligationActive}}
	after := before
	after.Nodes = append([]planning.Node(nil), before.Nodes...)
	successor := before.Nodes[0]
	successor.ID = "node-interface-r2"
	successor.Interface = new(planning.InterfaceSpecification)
	*successor.Interface = *before.Nodes[0].Interface
	successor.Interface.ID = "interface-a-r2"
	successor.Interface.Surfaces = append([]planning.InterfaceSurface(nil), before.Nodes[0].Interface.Surfaces...)
	successor.Interface.Surfaces[0].Inputs = append([]planning.InterfaceInput(nil), before.Nodes[0].Interface.Surfaces[0].Inputs...)
	successor.Interface.Surfaces[0].Inputs[0].Constraints = []string{"repaired constraint"}
	successor.Interface.Surfaces[0].Inputs[1].Constraints = nil
	after.Nodes = append(after.Nodes, successor)
	after.Obligations = append([]planning.Obligation(nil), before.Obligations...)
	after.Obligations[0].State = planning.ObligationSuperseded
	after.Obligations[0].SupersededByID = "interface-obligation-r2"
	after.Obligations = append(after.Obligations, planning.Obligation{ID: "interface-obligation-r2", Claim: planning.ClaimInterface, Statement: "new", State: planning.ObligationActive})

	observed, err := observePlanningRepairScope(before, after, []repair.Surface{{Kind: repair.SurfaceAPI, Name: "input-a"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(observed.ChangedIDs) != 1 || observed.ChangedIDs[0] != "input-a" {
		t.Fatalf("retained identical history created collateral mutations: %#v", observed)
	}
}

func TestObservePlanningRepairScopeAttributesRepeatedDerivedIDsToTheirScope(t *testing.T) {
	raw := `{"id":"graph","repository_revision":"repo","requirement_revision":1,"revision":1,"profile":{"name":"test","depth_budget":1,"breadth_budget":1,"phase_budget":1,"route_risk_floor":1,"verification_breadth":1,"behavior_partition_limit":1},"nodes":[{"id":"node-interface","kind":"interface","state":"accepted","interface":{"id":"interface-a","surfaces":[{"id":"surface-a","kind":"http","inputs":[],"outputs":[],"statuses":[],"grammars":[],"unresolved":[{"ID":"unresolved-overflow","ScopeID":"surface-a","PolicyKind":"other","Field":"overflow","Class":"blocking-ambiguity","Constraint":"old a"}]},{"id":"surface-b","kind":"http","inputs":[],"outputs":[],"statuses":[],"grammars":[],"unresolved":[{"ID":"unresolved-overflow","ScopeID":"surface-b","PolicyKind":"other","Field":"overflow","Class":"blocking-ambiguity","Constraint":"old b"}]}],"deferred_semantics":[],"evidence":{"requirement_revision":1,"fragments":["x"]}}}]}`
	var before planning.Graph
	if err := json.Unmarshal([]byte(raw), &before); err != nil {
		t.Fatal(err)
	}
	encoded, _ := json.Marshal(before)
	var after planning.Graph
	_ = json.Unmarshal(encoded, &after)
	after.Nodes[0].Interface.Surfaces[0].Unresolved[0].Constraint = "new a"
	if _, err := observePlanningRepairScope(before, after, []repair.Surface{{Kind: repair.SurfaceAPI, Name: "surface-a"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := observePlanningRepairScope(before, after, []repair.Surface{{Kind: repair.SurfaceAPI, Name: "surface-b"}}); err == nil {
		t.Fatal("expected the other derived-record owner to lack write authority")
	}
}

func TestObservePlanningRepairScopeAllowsScopedDeferredSemanticThroughInterfaceLease(t *testing.T) {
	before := planningScopeGraph(t)
	before.Nodes[0].Interface.DeferredSemantics = []planning.InterfaceDeferredSemantic{{
		ID: "semantic-login-requires-verification", ScopeID: "surface-a", Statement: "login requires verification", EvidenceIDs: []string{"evidence-a"},
	}}
	after := before
	after.Nodes = append([]planning.Node(nil), before.Nodes...)
	copySpec := *before.Nodes[0].Interface
	after.Nodes[0].Interface = &copySpec
	after.Nodes[0].Interface.DeferredSemantics = append([]planning.InterfaceDeferredSemantic(nil), copySpec.DeferredSemantics...)
	after.Nodes[0].Interface.DeferredSemantics[0].Statement = "verified accounts may log in"

	observed, err := observePlanningRepairScope(before, after, []repair.Surface{{Kind: repair.SurfaceAPI, Name: "surface-a"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(observed.ChangedIDs) != 1 || observed.ChangedIDs[0] != "semantic-login-requires-verification@surface-a" {
		t.Fatalf("unexpected scoped deferred-semantic change: %#v", observed)
	}
	if _, err := observePlanningRepairScope(before, after, []repair.Surface{{Kind: repair.SurfaceAPI, Name: "surface-b"}}); err == nil {
		t.Fatal("unrelated interface lease authorized a deferred-semantic write")
	}
}

func TestObservePlanningRepairScopeAllowsContentAddressedEvidenceThroughOwningInterface(t *testing.T) {
	before := planningScopeGraph(t)
	before.Nodes[0].Interface.EvidenceRecords = []planning.InterfaceEvidence{{
		ID: "requirement-evidence-old", ScopeID: "surface-a", Fragment: "old evidence", Start: 0, End: 12,
	}}
	before.Nodes[0].Interface.Surfaces[0].Inputs[0].EvidenceIDs = []string{"requirement-evidence-old"}
	after := before
	after.Nodes = append([]planning.Node(nil), before.Nodes...)
	copySpec := *before.Nodes[0].Interface
	after.Nodes[0].Interface = &copySpec
	after.Nodes[0].Interface.EvidenceRecords = []planning.InterfaceEvidence{{
		ID: "requirement-evidence-new", ScopeID: "surface-a", Fragment: "new evidence", Start: 0, End: 12,
	}}
	after.Nodes[0].Interface.Surfaces = append([]planning.InterfaceSurface(nil), copySpec.Surfaces...)
	after.Nodes[0].Interface.Surfaces[0].Inputs = append([]planning.InterfaceInput(nil), copySpec.Surfaces[0].Inputs...)
	after.Nodes[0].Interface.Surfaces[0].Inputs[0].EvidenceIDs = []string{"requirement-evidence-new"}

	if _, err := observePlanningRepairScope(before, after, []repair.Surface{{Kind: repair.SurfaceAPI, Name: "surface-a"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := observePlanningRepairScope(before, after, []repair.Surface{{Kind: repair.SurfaceAPI, Name: "surface-b"}}); err == nil {
		t.Fatal("unrelated interface lease authorized evidence replacement")
	}
}

func TestObservePlanningRepairScopeAllowsOnlyScheduledChildEvidenceEnvelope(t *testing.T) {
	before := planningScopeGraph(t)
	before.Nodes[0].Interface.EvidenceRecords = []planning.InterfaceEvidence{
		{ID: "requirement-evidence-input-a-old", ScopeID: "surface-a", Fragment: "old input a", Start: 0, End: 11},
		{ID: "requirement-evidence-input-b", ScopeID: "surface-a", Fragment: "input b", Start: 12, End: 19},
	}
	before.Nodes[0].Interface.Surfaces[0].Inputs[0].EvidenceIDs = []string{"requirement-evidence-input-a-old"}
	before.Nodes[0].Interface.Surfaces[0].Inputs[1].EvidenceIDs = []string{"requirement-evidence-input-b"}

	after := before
	after.Nodes = append([]planning.Node(nil), before.Nodes...)
	copySpec := *before.Nodes[0].Interface
	after.Nodes[0].Interface = &copySpec
	after.Nodes[0].Interface.EvidenceRecords = []planning.InterfaceEvidence{
		{ID: "requirement-evidence-input-a-new", ScopeID: "surface-a", Fragment: "new input a", Start: 0, End: 11},
		{ID: "requirement-evidence-input-b", ScopeID: "surface-a", Fragment: "input b", Start: 12, End: 19},
	}
	after.Nodes[0].Interface.Surfaces = append([]planning.InterfaceSurface(nil), copySpec.Surfaces...)
	after.Nodes[0].Interface.Surfaces[0].Inputs = append([]planning.InterfaceInput(nil), copySpec.Surfaces[0].Inputs...)
	after.Nodes[0].Interface.Surfaces[0].Inputs[0].EvidenceIDs = []string{"requirement-evidence-input-a-new"}

	observed, err := observePlanningRepairScope(before, after, []repair.Surface{{Kind: repair.SurfaceAPI, Name: "input-a"}})
	if err != nil {
		t.Fatalf("scheduled input did not authenticate its derived evidence envelope: %v", err)
	}
	for _, id := range []string{"input-a", "requirement-evidence-input-a-old@surface-a", "requirement-evidence-input-a-new@surface-a"} {
		if !slices.Contains(observed.ChangedIDs, id) {
			t.Fatalf("observed scope omitted %q: %#v", id, observed)
		}
	}
	if _, err := observePlanningRepairScope(before, after, []repair.Surface{{Kind: repair.SurfaceAPI, Name: "input-b"}}); err == nil {
		t.Fatal("sibling input lease authorized another child's evidence replacement")
	}
}

func TestRestrictInterfaceRepairDeltaDropsUnscheduledWholePhaseCopies(t *testing.T) {
	frontier := planningScopeGraph(t)
	frontier.Nodes[0].Interface.Surfaces = append(frontier.Nodes[0].Interface.Surfaces,
		planning.InterfaceSurface{ID: "surface-b", Kind: "http", Inputs: []planning.InterfaceInput{{ID: "input-b-child"}}},
	)
	delta := interfacePhaseAnswer{Interfaces: []interfaceAnswer{
		{ID: "surface-a", Kind: "cli"},
		{ID: "surface-b", Kind: "http"},
	}}
	filtered, err := restrictInterfaceRepairDelta(frontier, delta, []repair.Surface{{Kind: repair.SurfaceAPI, Name: "input-a"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(filtered.Interfaces) != 1 || filtered.Interfaces[0].ID != "surface-a" {
		t.Fatalf("unscheduled interface survived repair delta restriction: %#v", filtered.Interfaces)
	}
}

func TestAtomicInterfaceRepairChangesOneArtifactOnFrozenBase(t *testing.T) {
	frontier := planningScopeGraph(t)
	frontier.Nodes[0].Interface.Surfaces[0].Inputs[1].Constraints = []string{"old"}
	answer, _, err := applyAtomicInterfaceRepair(frontier, `{"operations":[{"op":"replace-field","artifact_id":"input-a","field":"constraints","value_json":"[\"repaired constraint\"]"}]}`)
	if err != nil {
		t.Fatal(err)
	}
	if len(answer.Interfaces) != 1 || len(answer.Interfaces[0].Inputs) != 2 {
		t.Fatalf("atomic repair did not preserve the frozen interface: %#v", answer)
	}
	if got := answer.Interfaces[0].Inputs[0].Constraints; len(got) != 1 || got[0] != "repaired constraint" {
		t.Fatalf("atomic target was not changed: %#v", got)
	}
	if got := answer.Interfaces[0].Inputs[1].Constraints; len(got) != 1 || got[0] != "old" {
		t.Fatalf("atomic repair clobbered the sibling: %#v", got)
	}
	if _, _, err := applyAtomicInterfaceRepair(frontier, `{"interfaces":[]}`); err == nil {
		t.Fatal("whole-phase interface replacement was accepted by the atomic repair decoder")
	}
	removed, _, err := applyAtomicInterfaceRepair(frontier, `{"operations":[{"op":"remove-artifact","artifact_id":"input-b","field":"","value_json":""}]}`)
	if err != nil {
		t.Fatal(err)
	}
	if len(removed.Interfaces[0].Inputs) != 1 || removed.Interfaces[0].Inputs[0].ID != "input-a" {
		t.Fatalf("atomic removal changed the wrong artifacts: %#v", removed.Interfaces[0].Inputs)
	}
}

func TestInterfaceRepairLeaseIncludesOnlyDerivedAcceptanceRebinding(t *testing.T) {
	before := planningScopeGraph(t)
	spec := before.Nodes[0].Interface
	spec.AcceptanceVectors = []planning.InterfaceAcceptanceVector{{
		ID: "acceptance-1", SurfaceID: "surface-a",
		OutputBindings: []planning.InterfaceAcceptanceOutput{{OutputID: "output-a", Value: "ok"}},
		RawOutput:      &planning.InterfaceAcceptanceRawOutput{Channel: "stdout", Value: "ok", Bytes: "ok\n", Terminator: "lf", ExactOracle: true},
	}}
	after := before
	after.Revision++
	after.Nodes = append([]planning.Node(nil), before.Nodes...)
	afterSpec := *spec
	afterSpec.AcceptanceVectors = append([]planning.InterfaceAcceptanceVector(nil), spec.AcceptanceVectors...)
	after.Nodes[0].Interface = &afterSpec
	after.Nodes[0].Interface.AcceptanceVectors[0].OutputBindings = []planning.InterfaceAcceptanceOutput{{OutputID: "output-b", Value: "ok"}}
	if _, err := observePlanningRepairScope(before, after, []repair.Surface{{Kind: repair.SurfaceAPI, Name: "output-a"}}); err != nil {
		t.Fatalf("derived acceptance rebinding escaped the output lease: %v", err)
	}
	tampered := after
	tampered.Nodes = append([]planning.Node(nil), after.Nodes...)
	tamperedSpec := *after.Nodes[0].Interface
	tamperedSpec.AcceptanceVectors = append([]planning.InterfaceAcceptanceVector(nil), after.Nodes[0].Interface.AcceptanceVectors...)
	tamperedRaw := *tamperedSpec.AcceptanceVectors[0].RawOutput
	tamperedSpec.AcceptanceVectors[0].RawOutput = &tamperedRaw
	tampered.Nodes[0].Interface = &tamperedSpec
	tampered.Nodes[0].Interface.AcceptanceVectors[0].RawOutput.Bytes = "changed\n"
	if _, err := observePlanningRepairScope(before, tampered, []repair.Surface{{Kind: repair.SurfaceAPI, Name: "output-a"}}); err == nil {
		t.Fatal("raw acceptance-oracle mutation was laundered as derived rebinding")
	}
}

func TestAtomicInterfaceRemovalCascadesOnlyExactScopedUnresolvedLeaves(t *testing.T) {
	frontier := planningScopeGraph(t)
	frontier.Nodes[0].Interface.Surfaces[0].Unresolved = []planning.InterfaceUnresolved{
		{ID: "unresolved-input-a", ScopeID: "input-a", PolicyKind: "other", Field: "a", Class: "implementation-choice", Constraint: "a"},
		{ID: "unresolved-input-b", ScopeID: "input-b", PolicyKind: "other", Field: "b", Class: "implementation-choice", Constraint: "b"},
	}
	answer, _, err := applyAtomicInterfaceRepair(frontier, `{"operations":[{"op":"remove-artifact","artifact_id":"input-a","field":"","value_json":""}]}`)
	if err != nil {
		t.Fatal(err)
	}
	if len(answer.Interfaces[0].Inputs) != 1 || answer.Interfaces[0].Inputs[0].ID != "input-b" {
		t.Fatalf("target input was not removed exactly: %#v", answer.Interfaces[0].Inputs)
	}
	if len(answer.Interfaces[0].Unresolved) != 1 || answer.Interfaces[0].Unresolved[0].ID != "unresolved-input-b" {
		t.Fatalf("scoped dependent cascade removed a sibling or retained an orphan: %#v", answer.Interfaces[0].Unresolved)
	}
}

func TestAtomicInterfaceRepairAllowsExplicitRemovalAfterScopedCascade(t *testing.T) {
	frontier := planningScopeGraph(t)
	frontier.Nodes[0].Interface.Surfaces[0].Unresolved = []planning.InterfaceUnresolved{{
		ID: "unresolved-input-a", ScopeID: "input-a", PolicyKind: "missing", Field: "value", Class: "implementation-choice", Constraint: "choose admission",
	}}
	answer, _, err := applyAtomicInterfaceRepair(frontier, `{"operations":[{"op":"remove-artifact","artifact_id":"input-a","field":"","value_json":""},{"op":"remove-artifact","artifact_id":"unresolved-input-a","field":"","value_json":""}]}`)
	if err != nil {
		t.Fatalf("explicit dependent cleanup after host cascade was rejected: %v", err)
	}
	if len(answer.Interfaces[0].Inputs) != 1 || answer.Interfaces[0].Inputs[0].ID != "input-b" || len(answer.Interfaces[0].Unresolved) != 0 {
		t.Fatalf("atomic cascade result=%#v", answer.Interfaces[0])
	}
	if _, _, err := applyAtomicInterfaceRepair(frontier, `{"operations":[{"op":"remove-artifact","artifact_id":"never-existed","field":"","value_json":""}]}`); err == nil {
		t.Fatal("unknown removal became idempotent")
	}
}

func TestAtomicInterfaceStructuredSchemaRejectsInventedTargetsAndFields(t *testing.T) {
	frontier := planningScopeGraph(t)
	requirement, err := interfaceRepairPhaseSchemaForCandidate(frontier, []repair.Surface{{Kind: repair.SurfaceAPI, Name: "input-a"}})
	if err != nil {
		t.Fatal(err)
	}
	encoded := string(requirement.Schema)
	for _, required := range []string{`"enum":["input-a"]`, `"constraints"`, `"remove-artifact"`} {
		if !strings.Contains(encoded, required) {
			t.Fatalf("candidate-bound schema omitted %s: %s", required, encoded)
		}
	}
	for _, forbidden := range []string{`"body"`, `"semantics"`, `"grammar"`, `"input-b"`} {
		if strings.Contains(encoded, forbidden) {
			t.Fatalf("candidate-bound schema exposed invented or unscheduled value %s: %s", forbidden, encoded)
		}
	}
}

func TestAtomicInterfaceRepairPromptUsesPatchDocumentIDsNotCanonicalSurfaceIDs(t *testing.T) {
	frontier := planningScopeGraph(t)
	candidate, targets, err := interfaceRepairPromptCandidate(frontier, []repair.Surface{{Kind: repair.SurfaceAPI, Name: "input-a"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(targets) != 1 || targets[0] != "input-a" {
		t.Fatalf("operation targets did not preserve the scheduled artifact identity: %#v", targets)
	}
	var document map[string]any
	if err := json.Unmarshal(candidate, &document); err != nil {
		t.Fatal(err)
	}
	if _, ok := document["interfaces"]; !ok {
		t.Fatalf("prompt candidate is not the phase document patched by the host: %s", candidate)
	}
	if _, leaked := document["nodes"]; leaked {
		t.Fatalf("prompt candidate leaked the planning graph instead of the patch document: %s", candidate)
	}
	if _, _, err := interfaceRepairPromptCandidate(frontier, []repair.Surface{{Kind: repair.SurfaceAPI, Name: "srf-canonical-storage-id"}}); err == nil {
		t.Fatal("canonical storage identity was accepted as an interface operation target")
	}
	if _, _, err := applyAtomicInterfaceRepair(frontier, `{"operations":[{"op":"replace-field","artifact_id":"input-a","field":"constraints","value_json":"[\"fixed\"]"}]}`); err != nil {
		t.Fatalf("advertised operation target was not accepted by the host applier: %v", err)
	}
}

func TestAtomicInterfaceRepairAddChildSchemasExposeExactWireKeys(t *testing.T) {
	schemas := interfaceRepairAddChildObjectSchemas()
	unresolved := schemas["unresolved"]
	want := []string{"id", "scope_id", "policy_kind", "field", "class", "constraint"}
	if len(unresolved) != len(want) {
		t.Fatalf("unresolved schema keys = %v, want exactly %v", unresolved, want)
	}
	for _, key := range want {
		if unresolved[key] != "string" {
			t.Fatalf("unresolved[%q] = %q, want string", key, unresolved[key])
		}
	}
	for _, forbidden := range []string{"classification", "description", "question"} {
		if _, exists := unresolved[forbidden]; exists {
			t.Fatalf("unresolved schema must not advertise alias %q", forbidden)
		}
	}
	instruction := interfaceRepairInstruction()
	for _, required := range []string{"operation_add_child_object_schemas", "operation_add_child_value_constraints", "scope_id/policy_kind pair must be unique", `policy_kind="missing"`, `policy_kind="malformed"`} {
		if !strings.Contains(instruction, required) {
			t.Fatalf("atomic repair instruction omitted %q", required)
		}
	}
}

func TestAtomicInterfaceRepairAddChildConstraintsPublishGrammarNotOutcome(t *testing.T) {
	constraints := interfaceRepairAddChildValueConstraints()
	policyKinds := constraints["unresolved"]["policy_kind"]["enum"].([]string)
	for _, want := range []string{`"missing"`, `"malformed"`, `"arithmetic-overflow"`, `"division-rounding"`, `"division-by-zero"`, `"other"`} {
		if !slices.Contains(policyKinds, want) {
			t.Fatalf("unresolved policy vocabulary %v omitted %s", policyKinds, want)
		}
	}
	if _, choosesConstraint := constraints["unresolved"]["constraint"]["enum"]; choosesConstraint {
		t.Fatal("host vocabulary chose the model-authored unresolved constraint")
	}
	if got := constraints["inputs"]["position"]["pattern"]; got != `^-?(0|[1-9][0-9]*)$` {
		t.Fatalf("integer add-child constraint = %v", got)
	}
}

func TestAtomicInterfaceRepairExposesOnlyScopedUnresolvedAdditionOnChildAssignment(t *testing.T) {
	frontier := planningScopeGraph(t)
	requirement, err := interfaceRepairPhaseSchemaForCandidate(frontier, []repair.Surface{{Kind: repair.SurfaceAPI, Name: "input-a"}})
	if err != nil {
		t.Fatal(err)
	}
	var schema map[string]any
	if err := json.Unmarshal(requirement.Schema, &schema); err != nil {
		t.Fatal(err)
	}
	branches := schema["properties"].(map[string]any)["operations"].(map[string]any)["items"].(map[string]any)["anyOf"].([]any)
	var unresolvedOwner bool
	for _, raw := range branches {
		properties := raw.(map[string]any)["properties"].(map[string]any)
		op := properties["op"].(map[string]any)["enum"].([]any)[0]
		field := properties["field"].(map[string]any)["enum"].([]any)[0]
		if op == "add-child" && field == "unresolved" {
			artifacts := properties["artifact_id"].(map[string]any)["enum"].([]any)
			unresolvedOwner = slices.Contains(artifacts, any("surface-a"))
		}
		if op == "add-child" && field == "inputs" {
			t.Fatalf("child assignment unexpectedly authorized sibling input creation: %s", requirement.Schema)
		}
	}
	if !unresolvedOwner {
		t.Fatalf("child assignment did not expose its owner's unresolved container: %s", requirement.Schema)
	}
}

func TestAtomicInterfaceRepairReplaceFieldSchemasExposeExactArtifactKeys(t *testing.T) {
	frontier := planningScopeGraph(t)
	frontier.Nodes[0].Interface.Surfaces[0].Unresolved = []planning.InterfaceUnresolved{{
		ID: "unresolved-a", ScopeID: "surface-a", PolicyKind: "other", Field: "request encoding", Class: "blocking-ambiguity", Constraint: "must remain compatible",
	}}
	candidate, targets, err := interfaceRepairPromptCandidate(frontier, []repair.Surface{{Kind: repair.SurfaceAPI, Name: "unresolved-a"}})
	if err != nil {
		t.Fatal(err)
	}
	schemas, err := interfaceRepairReplaceFieldSchemas(candidate, targets)
	if err != nil {
		t.Fatal(err)
	}
	fields := schemas["unresolved-a"]
	if fields["class"] != "string" {
		t.Fatalf("class field schema = %q, want string", fields["class"])
	}
	for _, forbidden := range []string{"id", "status", "classification", "description", "question"} {
		if _, exists := fields[forbidden]; exists {
			t.Fatalf("replace-field schema must not advertise %q: %v", forbidden, fields)
		}
	}
}

func TestAtomicInterfaceRepairForbidsWholeObjectArrayReplacement(t *testing.T) {
	frontier := planningScopeGraph(t)
	_, _, err := applyAtomicInterfaceRepair(frontier, `{"operations":[{"op":"replace-field","artifact_id":"surface-a","field":"inputs","value_json":"[]"}]}`)
	if err == nil || !strings.Contains(err.Error(), "object-array container") {
		t.Fatalf("whole inputs replacement error = %v, want atomic object-array refusal", err)
	}
	if _, _, err := applyAtomicInterfaceRepair(frontier, `{"operations":[{"op":"replace-field","artifact_id":"input-a","field":"constraints","value_json":"[\"bounded\"]"}]}`); err != nil {
		t.Fatalf("bounded scalar-array field replacement was rejected: %v", err)
	}
}

func TestAtomicInterfaceStructuredSchemaBindsTargetsWithoutChoosingValues(t *testing.T) {
	frontier := planningScopeGraph(t)
	frontier.Nodes[0].Interface.Surfaces[0].Inputs[0].Constraints = []string{"retained"}
	frontier.Nodes[0].Interface.Surfaces[0].Inputs[1].Constraints = nil
	frontier.Nodes[0].Interface.Surfaces[0].Inputs[0].Transport = planning.TransportHTTP
	frontier.Nodes[0].Interface.Surfaces[0].Inputs[0].Cardinality = planning.CardinalityRequiredOne
	frontier.Nodes[0].Interface.Surfaces[0].Inputs[0].Domain = planning.DomainOpaqueString
	frontier.Nodes[0].Interface.Surfaces[0].Inputs[0].MissingPolicy = planning.PolicyUnspecified
	frontier.Nodes[0].Interface.Surfaces[0].Inputs[0].MalformedPolicy = planning.PolicyUnspecified
	frontier.Nodes[0].Interface.Surfaces[0].Inputs[0].EvidenceIDs = []string{"evidence-a"}
	requirement, err := interfaceRepairPhaseSchemaForCandidate(frontier, []repair.Surface{{Kind: repair.SurfaceAPI, Name: "surface-a"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(requirement.Schema) > 64*1024 {
		t.Fatalf("candidate-bound operation schema is too large: %d bytes", len(requirement.Schema))
	}
	var schema map[string]any
	if err := json.Unmarshal(requirement.Schema, &schema); err != nil {
		t.Fatal(err)
	}
	properties := schema["properties"].(map[string]any)
	operations := properties["operations"].(map[string]any)
	items := operations["items"].(map[string]any)
	branches := items["anyOf"].([]any)
	var replaceInputs, addInputs, transportBound, constraintsCanonical, schemaBindsTypedValues bool
	for _, rawBranch := range branches {
		branch := rawBranch.(map[string]any)
		branchProperties := branch["properties"].(map[string]any)
		op := branchProperties["op"].(map[string]any)["enum"].([]any)[0].(string)
		field := branchProperties["field"].(map[string]any)["enum"].([]any)[0].(string)
		if field == "inputs" && op == "replace-field" {
			replaceInputs = true
		}
		if field == "inputs" && op == "add-child" {
			addInputs = true
		}
		if field == "transport" && op == "replace-field" {
			artifacts := branchProperties["artifact_id"].(map[string]any)["enum"].([]any)
			transportBound = slices.ContainsFunc(artifacts, func(value any) bool { return value == "input-a" })
		}
		if op == "replace-field" || op == "add-child" {
			valueSchema := branchProperties["value_json"].(map[string]any)
			_, schemaBindsTypedValues = valueSchema["type"]
		}
		if field == "constraints" && op == "replace-field" {
			constraintsCanonical = true
		}
	}
	if replaceInputs || !addInputs || !transportBound || !constraintsCanonical || !schemaBindsTypedValues {
		t.Fatalf("candidate schema replaceInputs=%t addInputs=%t transportBound=%t constraintsCanonical=%t schemaBindsTypedValues=%t: %s", replaceInputs, addInputs, transportBound, constraintsCanonical, schemaBindsTypedValues, requirement.Schema)
	}
}

func TestAtomicInterfacePromptPublishesValueVocabularyWithoutSolvingTheRepair(t *testing.T) {
	frontier := planningScopeGraph(t)
	frontier.Nodes[0].Interface.Surfaces[0].Inputs[0].Transport = planning.TransportHTTP
	candidate, targets, err := interfaceRepairPromptCandidate(frontier, []repair.Surface{{Kind: repair.SurfaceAPI, Name: "input-a"}})
	if err != nil {
		t.Fatal(err)
	}
	constraints, err := interfaceRepairReplaceFieldValueConstraints(candidate, targets)
	if err != nil {
		t.Fatal(err)
	}
	values := constraints["input-a"]["transport"]["enum"].([]string)
	if !slices.Contains(values, `"http"`) || slices.Contains(values, `"logical-value"`) {
		t.Fatalf("transport vocabulary = %v", values)
	}
	if instruction := interfaceRepairInstruction(); !strings.Contains(instruction, "operation_replace_field_value_constraints") {
		t.Fatalf("repair instruction omitted advisory/validation vocabulary: %s", instruction)
	}
}

func TestAtomicInterfacePromptExplainsTypedUnchosenWireBindings(t *testing.T) {
	instruction := interfaceRepairInstruction()
	for _, required := range []string{
		`transport="other"`, `position=-1`, `key=""`,
		"preserve the input and its nonempty logical name",
		"implementation-choice unresolved child",
		"name is the logical value, not the HTTP key",
		`missing_policy and malformed_policy must remain "unspecified"`,
		"never cite only POST, only a path, or another bare literal",
	} {
		if !strings.Contains(instruction, required) {
			t.Fatalf("atomic repair instruction omitted %q: %s", required, instruction)
		}
	}
}

func TestAtomicInterfaceRejectedPatchIsNegativeContextNotPartialGood(t *testing.T) {
	instruction := interfaceRejectedAttemptInstruction(true)
	for _, required := range []string{"negative evidence only", "none of its operations is accepted or GOOD", "active_group_base_candidate", "copy no rejected value"} {
		if !strings.Contains(instruction, required) {
			t.Fatalf("atomic rejected-attempt instruction omitted %q: %s", required, instruction)
		}
	}
	if strings.Contains(instruction, "preserving every grounded part of the proposal") {
		t.Fatalf("atomic rejected patch was still treated as partially authoritative: %s", instruction)
	}
	if ordinary := interfaceRejectedAttemptInstruction(false); !strings.Contains(ordinary, "preserving every grounded part") {
		t.Fatalf("ordinary full-phase retry lost monotonic preservation: %s", ordinary)
	}
}

func TestAtomicSemanticsRepairAddsMembersWithoutReconstructingRelation(t *testing.T) {
	frontier := planning.Graph{Nodes: []planning.Node{{
		ID: "semantics", Phase: planning.PhaseSemantics, State: planning.NodeAccepted,
		Semantics: &planning.ProgramSemanticsSpecification{Relations: []planning.SemanticRelation{{
			ID: "relation-session", Kind: "state-flow", SubjectSourceID: "source-output",
			SourceIDs: []string{"source-input", "source-status"}, RelationIDs: []string{"relation-login"},
		}}},
	}}}
	allowed := map[string]bool{"source-output": true, "source-input": true, "source-status": true, "source-cookie": true}
	raw := `{"operations":[{"op":"add-source-id","relation_id":"relation-session","kind":"","subject_source_id":"","source_ids":[],"relation_ids":[],"member_id":"source-cookie"},{"op":"add-relation-id","relation_id":"relation-session","kind":"","subject_source_id":"","source_ids":[],"relation_ids":[],"member_id":"relation-logout"}]}`
	answer, _, err := applyAtomicSemanticsRepair(frontier, raw, allowed)
	if err != nil {
		t.Fatal(err)
	}
	if len(answer.Relations) != 1 {
		t.Fatalf("touched relations = %d, want 1", len(answer.Relations))
	}
	relation := answer.Relations[0]
	if !slices.Equal(relation.SourceIDs, []string{"source-input", "source-status", "source-cookie"}) {
		t.Fatalf("source IDs = %v; existing members were not preserved", relation.SourceIDs)
	}
	if !slices.Equal(relation.RelationIDs, []string{"relation-login", "relation-logout"}) {
		t.Fatalf("relation IDs = %v; existing members were not preserved", relation.RelationIDs)
	}
}

func TestAtomicSemanticsRepairRejectsWholeRelationReplacement(t *testing.T) {
	frontier := planning.Graph{Nodes: []planning.Node{{ID: "semantics", Phase: planning.PhaseSemantics, State: planning.NodeAccepted, Semantics: &planning.ProgramSemanticsSpecification{Relations: []planning.SemanticRelation{{ID: "relation-a", Kind: "constraint", SubjectSourceID: "source-a", SourceIDs: []string{"source-b"}}}}}}}
	if _, _, err := applyAtomicSemanticsRepair(frontier, `{"relations":[{"id":"relation-a","kind":"constraint","subject_source_id":"source-a","source_ids":["source-b"],"relation_ids":[]}]}`, map[string]bool{"source-a": true, "source-b": true}); err == nil {
		t.Fatal("whole relation replacement was accepted by atomic semantics repair")
	}
}

func TestAtomicSemanticsRepairExactAddsAreIdempotentButChangedRedefinitionConflicts(t *testing.T) {
	frontier := planning.Graph{Nodes: []planning.Node{{
		ID: "semantics", Phase: planning.PhaseSemantics, State: planning.NodeAccepted,
		Semantics: &planning.ProgramSemanticsSpecification{Relations: []planning.SemanticRelation{{
			ID: "relation-session", Kind: "state-flow", SubjectSourceID: "source-output",
			SourceIDs: []string{"source-input", "source-cookie"}, RelationIDs: []string{"relation-login"},
		}}},
	}}}
	allowed := map[string]bool{"source-output": true, "source-input": true, "source-cookie": true}
	exactReplay := `{"operations":[{"op":"add-source-id","relation_id":"relation-session","kind":"","subject_source_id":"","source_ids":[],"relation_ids":[],"member_id":"source-cookie"},{"op":"add-relation-id","relation_id":"relation-session","kind":"","subject_source_id":"","source_ids":[],"relation_ids":[],"member_id":"relation-login"},{"op":"add-relation","relation_id":"relation-session","kind":"state-flow","subject_source_id":"source-output","source_ids":["source-input","source-cookie"],"relation_ids":["relation-login"],"member_id":""}]}`
	answer, _, err := applyAtomicSemanticsRepair(frontier, exactReplay, allowed)
	if err != nil || len(answer.Relations) != 1 || !slices.Equal(answer.Relations[0].SourceIDs, []string{"source-input", "source-cookie"}) {
		t.Fatalf("exact atomic add replay=%#v err=%v", answer, err)
	}
	changed := `{"operations":[{"op":"add-relation","relation_id":"relation-session","kind":"constraint","subject_source_id":"source-output","source_ids":["source-input"],"relation_ids":[],"member_id":""}]}`
	if _, _, err := applyAtomicSemanticsRepair(frontier, changed, allowed); err == nil {
		t.Fatal("changed add-relation replay was accepted")
	}
}

func TestSemanticAndArchitectureRepairPromptsUsePhaseOnlyBases(t *testing.T) {
	graph := planningScopeGraph(t)
	graph.Nodes = append(graph.Nodes,
		planning.Node{ID: "semantics", Phase: planning.PhaseSemantics, State: planning.NodeAccepted, Semantics: &planning.ProgramSemanticsSpecification{Relations: []planning.SemanticRelation{
			{ID: "relation-a", Kind: "constraint", SubjectSourceID: "source-a", SourceIDs: []string{"source-b"}, RelationIDs: []string{"relation-dependency", "relation-supported-operators"}},
			{ID: "relation-supported-operators", Kind: "supported-operators", SubjectSourceID: "source-b", Operators: []string{"+", "-", "*", "/"}},
		}}},
		planning.Node{ID: "architecture", Phase: planning.PhaseArchitecture, State: planning.NodeAccepted, Architecture: &planning.ArchitectureSpecification{Components: []planning.ArchitectureComponent{{ID: "component-a", SemanticRelationIDs: []string{"relation-a"}}}}},
	)
	semantics, err := semanticsRepairPromptCandidate(graph)
	if err != nil {
		t.Fatal(err)
	}
	var semanticsDocument map[string]json.RawMessage
	if err := json.Unmarshal(semantics, &semanticsDocument); err != nil {
		t.Fatal(err)
	}
	if _, ok := semanticsDocument["relations"]; !ok || semanticsDocument["nodes"] != nil || len(semanticsDocument) != 1 {
		t.Fatalf("semantics repair leaked the full graph: %s", semantics)
	}
	if strings.Contains(string(semantics), "relation-supported-operators") {
		t.Fatalf("repair projection exposed a coordinator-owned relation or dangling dependency: %s", semantics)
	}
	reviewSemantics, err := semanticHostInvariantReviewCandidate(graph)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(reviewSemantics), "relation-supported-operators") || !strings.Contains(string(reviewSemantics), `"operators":["+","-","*","/"]`) {
		t.Fatalf("review projection hid the host invariant and fabricated a dangling dependency: %s", reviewSemantics)
	}
	architecture, err := architectureRepairPromptCandidate(graph)
	if err != nil {
		t.Fatal(err)
	}
	var architectureDocument map[string]json.RawMessage
	if err := json.Unmarshal(architecture, &architectureDocument); err != nil {
		t.Fatal(err)
	}
	if _, ok := architectureDocument["components"]; !ok || architectureDocument["nodes"] != nil || len(architectureDocument) != 1 {
		t.Fatalf("architecture repair leaked the full graph: %s", architecture)
	}
	graph.Nodes = append(graph.Nodes, graph.Nodes[len(graph.Nodes)-2])
	if _, err := semanticsRepairPromptCandidate(graph); err == nil {
		t.Fatal("ambiguous accepted semantics base was not rejected")
	}
}

func TestSemanticAndArchitectureReviewProjectionsMaterializeEmptyArrays(t *testing.T) {
	graph := planningScopeGraph(t)
	graph.Nodes = append(graph.Nodes,
		planning.Node{ID: "semantics", Phase: planning.PhaseSemantics, State: planning.NodeAccepted, Semantics: &planning.ProgramSemanticsSpecification{Relations: []planning.SemanticRelation{{ID: "relation-a", Kind: "state-flow", SubjectSourceID: "source-a"}}}},
		planning.Node{ID: "architecture", Phase: planning.PhaseArchitecture, State: planning.NodeAccepted, Architecture: &planning.ArchitectureSpecification{Components: []planning.ArchitectureComponent{{ID: "component-a"}}}},
	)
	for name, project := range map[string]func(planning.Graph) (json.RawMessage, error){
		"semantics":    semanticsRepairPromptCandidate,
		"architecture": architectureRepairPromptCandidate,
	} {
		body, err := project(graph)
		if err != nil {
			t.Fatalf("%s projection: %v", name, err)
		}
		if strings.Contains(string(body), ":null") {
			t.Fatalf("%s projection retained a null typed collection: %s", name, body)
		}
	}
}

func planningScopeGraph(t *testing.T) planning.Graph {
	t.Helper()
	raw := `{"id":"graph","repository_revision":"repo","requirement_revision":1,"revision":1,"profile":{"name":"test","depth_budget":1,"breadth_budget":1,"phase_budget":1,"route_risk_floor":1,"verification_breadth":1,"behavior_partition_limit":1},"nodes":[{"id":"node-interface","kind":"interface","state":"accepted","interface":{"id":"interface-a","surfaces":[{"id":"surface-a","kind":"cli","inputs":[{"id":"input-a","name":"a","description":"old"},{"id":"input-b","name":"b","description":"old"}],"outputs":[],"statuses":[],"grammars":[],"unresolved":[]}],"deferred_semantics":[],"evidence":{"requirement_revision":1,"fragments":["x"]}}}]}`
	var graph planning.Graph
	if err := json.Unmarshal([]byte(raw), &graph); err != nil {
		t.Fatal(err)
	}
	return graph
}

// PIPE-174p. A pure removal must be observable. The removed artifact
// survives byte-identical inside the retained invalidated predecessor, and
// when its parent is envelope-excluded (a deferred semantic's parent is the
// interface spec) nothing else changes either: taking the last retained copy
// as "current" made rung 6 attempt 8's correct remove-artifact repair hash
// as "no observable artifact change" three identical turns running
// (2026-08-27). Current now comes from the live view, where absence is the
// signal.
func TestPIPE174p_ARemovalOfAnEnvelopeParentedChildIsObservable(t *testing.T) {
	deferred := planning.InterfaceDeferredSemantic{
		ID: "semantic-acceptance-vector", ScopeID: "surface-a", Statement: "duplicate of the acceptance vector"}
	base := planningScopeGraph(t)
	base.Nodes[0].Interface.DeferredSemantics = []planning.InterfaceDeferredSemantic{deferred}

	invalidated := base.Nodes[0]
	invalidated.State = planning.NodeInvalidated
	repaired := base.Nodes[0]
	copySpec := *base.Nodes[0].Interface
	copySpec.DeferredSemantics = nil
	repaired.ID = "node-interface-r2"
	repaired.Interface = &copySpec
	after := base
	after.Nodes = []planning.Node{invalidated, repaired}

	observed, err := observePlanningRepairScope(base, after, []repair.Surface{
		{Kind: repair.SurfaceAPI, Name: "semantic-acceptance-vector"}})
	if err != nil {
		t.Fatalf("the removal was not admitted: %v", err)
	}
	if !slices.ContainsFunc(observed.ChangedIDs, func(id string) bool {
		return strings.HasPrefix(id, "semantic-acceptance-vector")
	}) {
		t.Fatalf("the removed artifact must appear in the observed scope, got %v", observed.ChangedIDs)
	}
}

// Rung 100 r16 (2026-08-29): the model repaired the exactly leased
// relation-command-pipeline with add-source-id operations, and
// compileSemanticHostInvariants then rewired every per-stage state-flow's
// dependency list to the widened constraint. The observer charged those
// host-compiled edges to the model and the cascade died on three identical
// lease refusals. A dependency-list delta whose members are all scheduled
// relations is host-derived; any content edit on the sibling still fails.
func TestObservePlanningRepairScopeAdmitsHostRecompiledWiringOnly(t *testing.T) {
	base := planning.Graph{ID: "graph", Nodes: []planning.Node{
		{ID: "semantics-program", State: planning.NodeAccepted, Phase: planning.PhaseSemantics, Semantics: &planning.ProgramSemanticsSpecification{Relations: []planning.SemanticRelation{
			{ID: "relation-command-pipeline", Kind: "constraint", SubjectSourceID: "source-deferred-pipeline", SourceIDs: []string{"source-in-command"}},
			{ID: "relation-parser-value", Kind: "state-flow", SubjectSourceID: "source-value-parser", SourceIDs: []string{"source-in-parser-tokens"}, RelationIDs: []string{"relation-parser-order"}},
		}}},
	}}
	repaired := func(mutate func(relations []planning.SemanticRelation)) planning.Graph {
		after := base
		after.Nodes = append([]planning.Node(nil), base.Nodes...)
		after.Nodes[0].State = planning.NodeInvalidated
		relations := []planning.SemanticRelation{
			{ID: "relation-command-pipeline", Kind: "constraint", SubjectSourceID: "source-deferred-pipeline", SourceIDs: []string{"source-in-command", "source-in-parser-tokens"}},
			{ID: "relation-parser-value", Kind: "state-flow", SubjectSourceID: "source-value-parser", SourceIDs: []string{"source-in-parser-tokens"}, RelationIDs: []string{"relation-parser-order", "relation-command-pipeline"}},
		}
		mutate(relations)
		after.Nodes = append(after.Nodes, planning.Node{ID: "semantics-program-r2", State: planning.NodeAccepted, Phase: planning.PhaseSemantics,
			Semantics: &planning.ProgramSemanticsSpecification{Relations: relations}})
		return after
	}
	lease := []repair.Surface{{Kind: repair.SurfaceDependency, Name: "relation-command-pipeline"}}
	if _, err := observePlanningRepairScope(base, repaired(func([]planning.SemanticRelation) {}), lease); err != nil {
		t.Fatalf("host-recompiled wiring toward the leased relation was charged to the model: %v", err)
	}
	_, err := observePlanningRepairScope(base, repaired(func(relations []planning.SemanticRelation) {
		relations[1].RelationIDs = append(relations[1].RelationIDs, "relation-parser-purity")
	}), lease)
	if !errors.Is(err, errPlanningRepairUnscheduledArtifact) {
		t.Fatalf("an unscheduled dependency member must fail closed, got %v", err)
	}
	_, err = observePlanningRepairScope(base, repaired(func(relations []planning.SemanticRelation) {
		relations[1].SourceIDs = []string{"source-in-parser-tokens", "source-in-command"}
	}), lease)
	if !errors.Is(err, errPlanningRepairUnscheduledArtifact) {
		t.Fatalf("a source edit on the unscheduled sibling must fail closed, got %v", err)
	}
}

// Rung 100 r16 (2026-08-29): missing-codegen-execution-preservation-contract
// scheduled exactly relation-codegen-order, and the model discharged it with a
// NEW constraint on that relation's own subject — refused three times until
// the group died, because creation authority knew only the subject's
// OriginalID and SurfaceID. Authority over a scheduled relation extends to a
// sibling relation on the same exact subject; other subjects stay refused.
func TestObservePlanningRepairScopeExtendsScheduledRelationAuthorityToItsSubject(t *testing.T) {
	before := planning.Graph{ID: "graph", Nodes: []planning.Node{
		{ID: "semantics-r1", State: planning.NodeAccepted, Semantics: &planning.ProgramSemanticsSpecification{Relations: []planning.SemanticRelation{
			{ID: "relation-codegen-order", Kind: "constraint", SubjectSourceID: "source-deferred-codegen-order", SourceIDs: []string{"source-in-codegen"}},
			{ID: "relation-vm-order", Kind: "constraint", SubjectSourceID: "source-deferred-vm-order", SourceIDs: []string{"source-in-vm"}},
		}}},
	}}
	repaired := func(subject string) planning.Graph {
		after := before
		after.Nodes = append([]planning.Node(nil), before.Nodes...)
		spec := *before.Nodes[0].Semantics
		spec.Relations = append(append([]planning.SemanticRelation(nil), spec.Relations...),
			planning.SemanticRelation{ID: "relation-codegen-execution-preservation", Kind: "constraint",
				SubjectSourceID: subject, SourceIDs: []string{"source-in-codegen"}})
		after.Nodes[0].Semantics = &spec
		return after
	}
	lease := []repair.Surface{{Kind: repair.SurfaceDependency, Name: "relation-codegen-order"}}
	if _, err := observePlanningRepairScope(before, repaired("source-deferred-codegen-order"), lease); err != nil {
		t.Fatalf("a new relation on the scheduled relation's own subject was refused: %v", err)
	}
	if _, err := observePlanningRepairScope(before, repaired("source-deferred-vm-order"), lease); err == nil {
		t.Fatal("a new relation on an unscheduled sibling subject was authorized")
	}
}

// Rung 100 r20: checker-rejection-classes-not-defined leased the enumerated
// unresolved leaves (unresolved-checker-call-arity and siblings), and the
// model discharged it with new constraints whose SOURCES cite those leaves
// while the subject is the unscheduled language deferred fact. Citing a
// scheduled source is discharging the finding; a new relation citing only
// unscheduled sources stays refused.
func TestObservePlanningRepairScopeAuthorizesNewRelationCitingScheduledSource(t *testing.T) {
	before := planning.Graph{ID: "graph", Nodes: []planning.Node{
		{ID: "if-node", State: planning.NodeAccepted, Interface: &planning.InterfaceSpecification{ID: "if-spec",
			DeferredSemantics: []planning.InterfaceDeferredSemantic{{ID: "semantic-language", Statement: "the language has named function definitions and calls"}},
			Surfaces: []planning.InterfaceSurface{{ID: "if-checker", Kind: "library",
				Inputs:     []planning.InterfaceInput{{ID: "in-checker-program", Name: "program", Transport: "parameter", Position: -1, Cardinality: planning.CardinalityRequiredOne, Domain: planning.DomainOther, MissingPolicy: "unspecified", MalformedPolicy: "unspecified"}},
				Unresolved: []planning.InterfaceUnresolved{{ID: "unresolved-checker-call-arity", ScopeID: "if-checker", PolicyKind: "other", Field: "call arity", Class: planning.ResolutionImplementationChoice, Constraint: "preserve acceptance"}}}}}},
		{ID: "semantics-r1", State: planning.NodeAccepted, Semantics: &planning.ProgramSemanticsSpecification{Relations: []planning.SemanticRelation{
			{ID: "relation-checker-result", Kind: "state-flow", SubjectSourceID: "source-if-node-if-checker-internal-value-out", SourceIDs: []string{"source-if-node-if-checker-input-in-checker-program"}},
		}}},
	}}
	catalog := planning.InterfaceSemanticCatalog("if-node", *before.Nodes[0].Interface)
	aritySource := ""
	for id, source := range catalog {
		if source.OriginalID == "unresolved-checker-call-arity" {
			aritySource = id
		}
	}
	if aritySource == "" {
		t.Fatal("fixture minted no unresolved-leaf source; adjust the fixture to the catalog's shape")
	}
	after := before
	after.Nodes = append([]planning.Node(nil), before.Nodes...)
	spec := *before.Nodes[1].Semantics
	spec.Relations = append(append([]planning.SemanticRelation(nil), spec.Relations...),
		planning.SemanticRelation{ID: "relation-checker-validation-arity-mismatch", Kind: "constraint",
			SubjectSourceID: "source-if-node-deferred-semantic-language", SourceIDs: []string{aritySource}})
	after.Nodes[1].Semantics = &spec
	lease := []repair.Surface{{Kind: repair.SurfaceInvariant, Name: "unresolved-checker-call-arity"}}
	if _, err := observePlanningRepairScope(before, after, lease); err != nil {
		t.Fatalf("a new relation citing the scheduled leaf was refused: %v", err)
	}
	if _, err := observePlanningRepairScope(before, after, []repair.Surface{{Kind: repair.SurfaceInvariant, Name: "unresolved-other-leaf"}}); err == nil {
		t.Fatal("an unrelated lease authorized the mint")
	}
}
