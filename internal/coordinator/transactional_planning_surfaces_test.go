package coordinator

import (
	"encoding/json"
	"slices"
	"testing"

	agentloop "codeflux.dev/codeflux/internal/agent"
	"codeflux.dev/codeflux/internal/planning"
	"codeflux.dev/codeflux/internal/repair"
	"codeflux.dev/codeflux/internal/storage"
)

func TestCanonicalScheduledRepairSurfacesDeduplicatesMergedFindingWrites(t *testing.T) {
	login := repair.Surface{Kind: repair.SurfaceAPI, Name: "if-login"}
	writes, err := repair.NewSurfaceSet(login)
	if err != nil {
		t.Fatal(err)
	}
	got, err := canonicalScheduledRepairSurfaces(map[string]repair.FindingWork{
		"finding-login-status":   {ID: "finding-login-status", Writes: writes},
		"finding-login-password": {ID: "finding-login-password", Writes: writes},
	}, []string{"finding-login-status", "finding-login-password"})
	if err != nil {
		t.Fatal(err)
	}
	if got.Len() != 1 || got.Items()[0].Key() != login.Key() {
		t.Fatalf("merged repair group changed canonical writes: %#v", got.Items())
	}
}

func TestCanonicalPlanningRepairSurfacesExposeFineGrainedHostIdentities(t *testing.T) {
	graph := planning.Graph{Nodes: []planning.Node{
		{ID: "interface-node", Interface: &planning.InterfaceSpecification{ID: "interface-spec", Surfaces: []planning.InterfaceSurface{{ID: "http-api", Inputs: []planning.InterfaceInput{{ID: "account-id"}}, Outputs: []planning.InterfaceOutput{{ID: "response-body"}}, Statuses: []planning.InterfaceStatus{{ID: "status-not-found"}}, Unresolved: []planning.InterfaceUnresolved{{ID: "overflow-policy"}}, Grammars: []planning.InterfaceGrammar{{ID: "request-grammar", Segments: []planning.InterfaceGrammarSegment{{ID: "account-segment"}}}}}}}},
		{ID: "semantics-node", Semantics: &planning.ProgramSemanticsSpecification{Entities: []planning.SemanticEntity{{ID: "account"}}, Transitions: []planning.SemanticTransition{{ID: "verify-account"}}, Effects: []planning.SemanticEffect{{ID: "emit-result"}}, Invariants: []planning.SemanticInvariant{{ID: "one-result"}}, Relations: []planning.SemanticRelation{{ID: "relation-account-result"}}}},
		{ID: "architecture-node", Architecture: &planning.ArchitectureSpecification{Components: []planning.ArchitectureComponent{{ID: "account-service", SemanticRelationIDs: []string{"relation-account-result"}}}, Boundaries: []planning.ArchitectureBoundary{{ID: "service-api"}}}},
	}}
	want := map[string]bool{
		"api:http-api": true, "api:account-id": true, "api:response-body": true,
		"state-key:status-not-found": true, "invariant:overflow-policy": true,
		"schema:request-grammar": true, "schema:account-segment": true,
		"type:account": true, "state-key:verify-account": true, "symbol:emit-result": true,
		"invariant:one-result": true, "dependency:relation-account-result": true,
		"package:account-service": true, "api:service-api": true,
	}
	for _, surface := range canonicalPlanningRepairSurfaces(graph) {
		delete(want, surface.Key())
	}
	if len(want) != 0 {
		t.Fatalf("host surface catalog omitted identities: %v", want)
	}
}

func TestTransactionalPlanningRepairProjectionTypesMemoryAsAdvisoryContext(t *testing.T) {
	manager := newTransactionalPlanningRepairManager()
	projection, err := manager.BuildProjection(t.Context(), planningRepairRequest{
		Memory:  []agentloop.RepositoryContextItem{{Path: "memory/verified-pattern", ContentSHA256: textSHA("known-good"), ContentRedacted: "preserve the verified integer parser"}},
		Blocked: storage.BlockedPlanningRepair{ReviewID: "review-memory", Phase: planning.PhaseInterface, Graph: planning.Graph{Revision: 3}, Findings: []storage.RecordPlanningHostileReview{{FindingID: "finding-memory", Disposition: "confirmed", BlocksSuccessors: true, ArtifactSpanRedacted: "planning-frontier", InvariantRedacted: "preserve exact parsing"}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	var decoded struct {
		Memory []planningRepairMemoryProjection `json:"typed_memory_context"`
	}
	if err := json.Unmarshal(projection, &decoded); err != nil {
		t.Fatal(err)
	}
	if len(decoded.Memory) != 1 || decoded.Memory[0].Path != "memory/verified-pattern" || decoded.Memory[0].Content != "preserve the verified integer parser" || decoded.Memory[0].Authority != "advisory-memory-must-not-override-MUST-GOOD-or-host-oracles" {
		t.Fatalf("repair memory lost its typed advisory boundary: %s", projection)
	}
}

func TestTransactionalPlanningRepairManagerKeepsProvenDisjointFindingsSeparate(t *testing.T) {
	manager := newTransactionalPlanningRepairManager()
	projection, err := manager.BuildProjection(t.Context(), planningRepairRequest{Blocked: storage.BlockedPlanningRepair{
		ReviewID: "review-disjoint", Graph: planning.Graph{Revision: 7, Nodes: []planning.Node{{ID: "semantics-node", Semantics: &planning.ProgramSemanticsSpecification{Relations: []planning.SemanticRelation{{ID: "relation-a"}, {ID: "relation-b"}}}}}},
		Findings: []storage.RecordPlanningHostileReview{
			{FindingID: "finding-a", Disposition: "confirmed", BlocksSuccessors: true, ArtifactSpanRedacted: "relation-a", InvariantRedacted: "a invariant"},
			{FindingID: "finding-b", Disposition: "confirmed", BlocksSuccessors: true, ArtifactSpanRedacted: "relation-b", InvariantRedacted: "b invariant"},
		},
	}})
	if err != nil {
		t.Fatal(err)
	}
	var decoded struct {
		Groups           []planningRepairGroupProjection `json:"groups"`
		ReadyGroupIDs    []string                        `json:"ready_group_ids"`
		ActiveGroup      *planningRepairGroupProjection  `json:"active_group"`
		DeferredGroupIDs []string                        `json:"deferred_group_ids"`
	}
	if err := json.Unmarshal(projection, &decoded); err != nil {
		t.Fatal(err)
	}
	if len(decoded.Groups) != 2 || len(decoded.ReadyGroupIDs) != 1 || decoded.ActiveGroup == nil || len(decoded.DeferredGroupIDs) != 1 {
		t.Fatalf("disjoint groups were not retained under sequential scheduling: %s", projection)
	}
	for _, group := range decoded.Groups {
		if len(group.FindingIDs) != 1 || len(group.ScheduledSurfaces) != 1 {
			t.Fatalf("group scope is not independent: %#v", group)
		}
	}
}

func TestTransactionalPlanningRepairManagerUsesCatalogAncestryForDisjointInterfaceLeaves(t *testing.T) {
	manager := newTransactionalPlanningRepairManager()
	graph := planning.Graph{Revision: 3, Nodes: []planning.Node{{
		ID: "interface-node", Interface: &planning.InterfaceSpecification{
			ID: "interface-spec", Surfaces: []planning.InterfaceSurface{
				{ID: "if-login", Outputs: []planning.InterfaceOutput{{ID: "out-login-cookie"}}},
				{ID: "if-logout", Outputs: []planning.InterfaceOutput{{ID: "out-logout-response"}}},
			},
		},
	}}}
	projection, err := manager.BuildProjection(t.Context(), planningRepairRequest{Blocked: storage.BlockedPlanningRepair{
		ReviewID: "review-disjoint-interface-leaves", Graph: graph,
		Findings: []storage.RecordPlanningHostileReview{
			{FindingID: "finding-login", Disposition: "confirmed", BlocksSuccessors: true, ArtifactSpanRedacted: planningReviewRoutedArtifactSpan("login cookie", []string{"out-login-cookie"}), InvariantRedacted: "cookie contract"},
			{FindingID: "finding-logout", Disposition: "confirmed", BlocksSuccessors: true, ArtifactSpanRedacted: planningReviewRoutedArtifactSpan("logout response", []string{"out-logout-response"}), InvariantRedacted: "logout contract"},
		},
	}})
	if err != nil {
		t.Fatal(err)
	}
	var decoded struct {
		Groups      []planningRepairGroupProjection `json:"groups"`
		ActiveGroup *planningRepairGroupProjection  `json:"active_group"`
	}
	if err := json.Unmarshal(projection, &decoded); err != nil {
		t.Fatal(err)
	}
	if len(decoded.Groups) != 2 {
		t.Fatalf("disjoint interface leaves were not independently grouped: %s", projection)
	}
}

func TestTransactionalPlanningRepairManagerUsesCompleteStructuredFindingWriteSet(t *testing.T) {
	manager := newTransactionalPlanningRepairManager()
	graph := planning.Graph{Revision: 7, Nodes: []planning.Node{{
		ID: "interface-node", Interface: &planning.InterfaceSpecification{ID: "interface-spec", Surfaces: []planning.InterfaceSurface{
			{ID: "if-signup", Outputs: []planning.InterfaceOutput{{ID: "out-signup-response"}}},
			{ID: "if-login", Outputs: []planning.InterfaceOutput{{ID: "out-login-response"}}},
		}},
	}}}
	span := planningReviewRoutedArtifactSpan("both response surfaces require independent outputs", []string{
		"if-signup", "out-signup-response", "if-login", "out-login-response",
	})
	projection, err := manager.BuildProjection(t.Context(), planningRepairRequest{Blocked: storage.BlockedPlanningRepair{
		ReviewID: "review-routed", Graph: graph, Findings: []storage.RecordPlanningHostileReview{{
			FindingID: "finding-routed", Disposition: "confirmed", BlocksSuccessors: true,
			ArtifactSpanRedacted: span, InvariantRedacted: "logical outputs remain independent",
		}},
	}})
	if err != nil {
		t.Fatal(err)
	}
	var decoded struct {
		Groups      []planningRepairGroupProjection `json:"groups"`
		ActiveGroup *planningRepairGroupProjection  `json:"active_group"`
	}
	if err := json.Unmarshal(projection, &decoded); err != nil {
		t.Fatal(err)
	}
	if len(decoded.Groups) != 1 || len(decoded.Groups[0].ScheduledSurfaces) != 4 {
		t.Fatalf("structured finding did not retain its complete exact write set: %s", projection)
	}
	got := []string{}
	for _, surface := range decoded.Groups[0].ScheduledSurfaces {
		got = append(got, surface.Name)
	}
	if !slices.Equal(got, []string{"if-login", "if-signup", "out-login-response", "out-signup-response"}) {
		t.Fatalf("scheduled routed surfaces = %v", got)
	}
}

func TestTransactionalPlanningRepairManagerCoalescesChoiceWriteClosure(t *testing.T) {
	manager := newTransactionalPlanningRepairManager()
	numeric := &planning.NumericContract{ID: "numeric-int64"}
	graph := planning.Graph{Revision: 9, Nodes: []planning.Node{
		{ID: "verification-interface-choices-r9", Verification: &planning.VerificationSpecification{Strategy: "implementation-choice-review-candidate", ChoiceAssertions: []planning.VerificationChoiceAssertion{{ID: "assertion-unresolved-division", UnresolvedID: "unresolved-division", NumericContract: numeric}}}},
		{ID: "execution-main-r9", Execution: &planning.ExecutionSpecification{ID: "unit-main", VerificationNodeIDs: []string{"verification-interface-choices-r9"}}},
		{ID: "execution-main-test-r9", Execution: &planning.ExecutionSpecification{ID: "unit-main-test", VerificationNodeIDs: []string{"verification-interface-choices-r9"}}},
	}, InterfaceResolutions: []planning.InterfaceChoiceResolution{{ID: "resolution-unresolved-division", UnresolvedID: "unresolved-division", ExecutionNodeID: "execution-main-r9", VerificationNodeID: "verification-interface-choices-r9", NumericContract: numeric}}}
	projection, err := manager.BuildProjection(t.Context(), planningRepairRequest{Blocked: storage.BlockedPlanningRepair{
		ReviewID: "review-choice-closure", Graph: graph,
		Findings: []storage.RecordPlanningHostileReview{
			{FindingID: "finding-authority", Disposition: "confirmed", BlocksSuccessors: true, ArtifactSpanRedacted: planningReviewRoutedArtifactSpan("choice authority", []string{"assertion-unresolved-division"}), InvariantRedacted: "choice remains implementation policy"},
			{FindingID: "finding-tests", Disposition: "confirmed", BlocksSuccessors: true, ArtifactSpanRedacted: planningReviewRoutedArtifactSpan("numeric tests", []string{"unit-main-test"}), InvariantRedacted: "numeric contract has complete tests"},
		},
	}})
	if err != nil {
		t.Fatal(err)
	}
	var decoded struct {
		Groups      []planningRepairGroupProjection `json:"groups"`
		ActiveGroup *planningRepairGroupProjection  `json:"active_group"`
	}
	if err := json.Unmarshal(projection, &decoded); err != nil {
		t.Fatal(err)
	}
	if len(decoded.Groups) != 1 || !slices.Equal(decoded.Groups[0].FindingIDs, []string{"finding-authority", "finding-tests"}) {
		t.Fatalf("choice closure produced competing repair writers: %s", projection)
	}
	scheduled := map[string]bool{}
	for _, surface := range decoded.Groups[0].ScheduledSurfaces {
		scheduled[surface.Name] = true
	}
	for _, want := range []string{"assertion-unresolved-division", "execution-main-r9", "execution-main-test-r9", "numeric-int64", "resolution-unresolved-division", "unit-main", "unit-main-test", "verification-interface-choices-r9"} {
		if !scheduled[want] {
			t.Fatalf("choice repair closure omitted %q: %s", want, projection)
		}
		if decoded.ActiveGroup == nil || !slices.Contains(decoded.ActiveGroup.AuthorizedArtifactIDs, want) {
			t.Fatalf("choice repair aggregate admission omitted scheduled artifact %q: %s", want, projection)
		}
	}
}

func TestTransactionalPlanningRepairManagerExpandsAggregateOverflowToExactScopes(t *testing.T) {
	manager := newTransactionalPlanningRepairManager()
	graph := planning.Graph{Revision: 3, Nodes: []planning.Node{{
		ID: "interface-node",
		Interface: &planning.InterfaceSpecification{
			ID: "interface-spec",
			Surfaces: []planning.InterfaceSurface{{
				ID:         "if-http",
				Inputs:     []planning.InterfaceInput{{ID: "in-address"}, {ID: "in-password"}},
				Outputs:    []planning.InterfaceOutput{{ID: "out-result"}},
				Unresolved: []planning.InterfaceUnresolved{{ID: "unresolved-overflow", ScopeID: "if-http"}},
			}},
		},
	}}}
	span := planningReviewRoutedArtifactSpan("replace overflow with exact canonical leaves", []string{"unresolved-overflow"})
	projection, err := manager.BuildProjection(t.Context(), planningRepairRequest{Blocked: storage.BlockedPlanningRepair{
		ReviewID: "review-overflow", Graph: graph, Findings: []storage.RecordPlanningHostileReview{{
			FindingID: "finding-overflow", Disposition: "confirmed", BlocksSuccessors: true,
			ArtifactSpanRedacted: span, InvariantRedacted: "each unresolved policy has an exact scope",
		}},
	}})
	if err != nil {
		t.Fatal(err)
	}
	var decoded struct {
		Groups []planningRepairGroupProjection `json:"groups"`
	}
	if err := json.Unmarshal(projection, &decoded); err != nil {
		t.Fatal(err)
	}
	if len(decoded.Groups) != 1 {
		t.Fatalf("overflow repair groups = %d, want 1", len(decoded.Groups))
	}
	got := []string{}
	for _, surface := range decoded.Groups[0].ScheduledSurfaces {
		got = append(got, surface.Name)
	}
	for _, want := range []string{"unresolved-overflow", "in-address", "in-password", "out-result"} {
		if !slices.Contains(got, want) {
			t.Fatalf("overflow group omitted exact coupled scope %q: %v", want, got)
		}
	}
	if slices.Contains(got, "if-http") {
		t.Fatalf("overflow expansion leased the parent contract instead of exact child scopes: %v", got)
	}
}

func TestTransactionalPlanningRepairManagerUsesHostSemanticDependencies(t *testing.T) {
	manager := newTransactionalPlanningRepairManager()
	graph := planning.Graph{Revision: 8, Nodes: []planning.Node{{
		ID: "semantics-node",
		Semantics: &planning.ProgramSemanticsSpecification{Relations: []planning.SemanticRelation{
			{ID: "relation-base"},
			{ID: "relation-dependent", RelationIDs: []string{"relation-base"}},
		}},
	}}}
	projection, err := manager.BuildProjection(t.Context(), planningRepairRequest{Blocked: storage.BlockedPlanningRepair{
		ReviewID: "review-dependent", Graph: graph,
		Findings: []storage.RecordPlanningHostileReview{
			{FindingID: "finding-base", Disposition: "confirmed", BlocksSuccessors: true, ArtifactSpanRedacted: "relation-base", InvariantRedacted: "base invariant"},
			{FindingID: "finding-dependent", Disposition: "confirmed", BlocksSuccessors: true, ArtifactSpanRedacted: "relation-dependent", InvariantRedacted: "dependent invariant"},
		},
	}})
	if err != nil {
		t.Fatal(err)
	}
	var decoded struct {
		Groups []planningRepairGroupProjection `json:"groups"`
	}
	if err := json.Unmarshal(projection, &decoded); err != nil {
		t.Fatal(err)
	}
	if len(decoded.Groups) != 2 {
		t.Fatalf("dependent findings unexpectedly merged: %s", projection)
	}
	dependencies := 0
	for _, group := range decoded.Groups {
		dependencies += len(group.DependsOn)
	}
	if dependencies != 1 {
		t.Fatalf("host semantic dependency was not compiled: %s", projection)
	}
}
