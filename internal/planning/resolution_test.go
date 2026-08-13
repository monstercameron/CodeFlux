package planning

import "testing"

func TestInterfaceChoiceResolutionRejectsDanglingAndAcceptsBoundIndependentEvidence(t *testing.T) {
	graph := validPlanningGraph()
	graph.Nodes[1].Interface.UnresolvedFields = nil
	graph.Nodes[1].Interface.Surfaces = []InterfaceSurface{{ID: "if-cli", Kind: "cli", Unresolved: []InterfaceUnresolved{{ID: "unresolved-missing", Field: "missing behavior", ScopeID: "if-cli", PolicyKind: "missing", Class: ResolutionImplementationChoice, Constraint: "must preserve success"}}}}
	graph.InterfaceResolutions = []InterfaceChoiceResolution{{ID: "resolution-1", UnresolvedID: "unresolved-missing", ExecutionNodeID: "x", VerificationNodeID: "y", Decision: "return an error"}}
	if err := graph.Validate(); err == nil {
		t.Fatal("dangling resolution accepted")
	}
	graph.InterfaceResolutions = nil
	verification := Node{ID: "verify-choice", Kind: NodeVerification, Phase: PhaseExecution, State: NodeAccepted, Authority: AuthorityCoordinator, Claim: ClaimVerification, Subject: "choice review candidate", RepositoryRevision: graph.RepositoryRevision, Verification: &VerificationSpecification{SchemaVersion: 5, OracleClass: OracleImplementationCandidate, EvidenceID: "choice-candidate", Positive: true, Strategy: "implementation-choice-review-candidate", ChoiceAssertions: []VerificationChoiceAssertion{{ID: "assertion-1", UnresolvedID: "unresolved-missing", PolicyKind: "missing", ScopeID: "if-cli", Decision: "return an error", Constraint: "must preserve success"}}}}
	execution := Node{ID: "execute-choice", Kind: NodeExecution, Phase: PhaseExecution, State: NodeAccepted, Authority: AuthorityModel, Claim: ClaimExecution, Subject: "implement choice", RepositoryRevision: graph.RepositoryRevision, InputObligationIDs: []string{"o-interface"}, Execution: &ExecutionSpecification{ID: "unit", Order: 1, Path: "main.go", Role: FileProductionSource, VerificationNodeIDs: []string{"verify-choice"}, Tools: []string{"apply-patch"}, RouteFloor: "sol"}}
	tests := Node{ID: "test-choice", Kind: NodeExecution, Phase: PhaseExecution, State: NodeAccepted, Authority: AuthorityCoordinator, Claim: ClaimExecution, Subject: "test choice", RepositoryRevision: graph.RepositoryRevision, Execution: &ExecutionSpecification{ID: "test-unit", Order: 2, Path: "main_test.go", Role: FileTestSource, VerificationNodeIDs: []string{"verify-choice"}, DependencyNodeIDs: []string{"execute-choice"}, Tools: []string{"apply-patch"}, RouteFloor: "sol"}}
	graph.Nodes = append(graph.Nodes, verification, execution, tests)
	graph.Edges = append(graph.Edges, Edge{From: "verify-choice", To: "execute-choice", Kind: EdgeCompiledTo}, Edge{From: "verify-choice", To: "test-choice", Kind: EdgeCompiledTo})
	graph.InterfaceResolutions = []InterfaceChoiceResolution{{ID: "resolution-1", UnresolvedID: "unresolved-missing", ExecutionNodeID: "execute-choice", VerificationNodeID: "verify-choice", Decision: "return an error"}}
	// Other graph typing may reject this compact fixture before resolution; the
	// relational validator is the discriminating unit under test.
	nodes := indexNodes(graph.Nodes)
	if err := validateInterfaceChoiceResolutions(graph, nodes); err != nil {
		t.Fatal(err)
	}
	graph.InterfaceResolutions = append(graph.InterfaceResolutions, graph.InterfaceResolutions[0])
	if err := validateInterfaceChoiceResolutions(graph, nodes); err == nil {
		t.Fatal("duplicate resolution accepted")
	}
}

func TestInterfaceChoiceResolutionRejectsExcludedOrMismatchedChoiceEvidence(t *testing.T) {
	graph := validPlanningGraph()
	graph.Nodes[1].Interface.UnresolvedFields = nil
	choice := InterfaceUnresolved{ID: "unresolved-missing", Field: "missing behavior", ScopeID: "if-cli", PolicyKind: "missing", Class: ResolutionImplementationChoice, Constraint: "must preserve success"}
	graph.Nodes[1].Interface.Surfaces = []InterfaceSurface{{ID: "if-cli", Kind: "cli", Unresolved: []InterfaceUnresolved{choice}}}
	verification := Node{ID: "verify-choice", Kind: NodeVerification, Phase: PhaseExecution, State: NodeAccepted, Authority: AuthorityCoordinator, Claim: ClaimVerification, Subject: "choice review candidate", RepositoryRevision: graph.RepositoryRevision, Verification: &VerificationSpecification{SchemaVersion: 5, OracleClass: OracleImplementationCandidate, EvidenceID: "choice-candidate", Positive: true, Strategy: "implementation-choice-review-candidate", ChoiceAssertions: []VerificationChoiceAssertion{{ID: "assertion-1", UnresolvedID: choice.ID, PolicyKind: choice.PolicyKind, ScopeID: choice.ScopeID, Decision: "return an error", Constraint: choice.Constraint}}}}
	execution := Node{ID: "execute-choice", Kind: NodeExecution, Phase: PhaseExecution, State: NodeAccepted, Authority: AuthorityCoordinator, Claim: ClaimExecution, Subject: "implement choice", RepositoryRevision: graph.RepositoryRevision, InputObligationIDs: []string{"o-interface"}, Execution: &ExecutionSpecification{ID: "unit", Order: 1, Path: "main.go", Role: FileProductionSource, VerificationNodeIDs: []string{"verify-choice"}, Tools: []string{"apply-patch"}, RouteFloor: "sol"}}
	tests := Node{ID: "test-choice", Kind: NodeExecution, Phase: PhaseExecution, State: NodeAccepted, Authority: AuthorityCoordinator, Claim: ClaimExecution, Subject: "test choice", RepositoryRevision: graph.RepositoryRevision, Execution: &ExecutionSpecification{ID: "test-unit", Order: 2, Path: "main_test.go", Role: FileTestSource, VerificationNodeIDs: []string{"verify-choice"}, DependencyNodeIDs: []string{"execute-choice"}, Tools: []string{"apply-patch"}, RouteFloor: "sol"}}
	graph.Nodes = append(graph.Nodes, verification, execution, tests)
	graph.Edges = append(graph.Edges, Edge{From: verification.ID, To: execution.ID, Kind: EdgeCompiledTo}, Edge{From: verification.ID, To: tests.ID, Kind: EdgeCompiledTo})
	graph.InterfaceResolutions = []InterfaceChoiceResolution{{ID: "resolution-1", UnresolvedID: choice.ID, ExecutionNodeID: execution.ID, VerificationNodeID: verification.ID, Decision: "return an error"}}
	nodes := indexNodes(graph.Nodes)
	if err := validateInterfaceChoiceResolutions(graph, nodes); err != nil {
		t.Fatal(err)
	}
	graph.Nodes[len(graph.Nodes)-3].Verification.UnresolvedExclusionIDs = []string{"source-n-interface-if-cli-unresolved-unresolved-missing"}
	if err := validateInterfaceChoiceResolutions(graph, indexNodes(graph.Nodes)); err == nil {
		t.Fatal("choice verifier that excludes the same choice was accepted")
	}
	graph.Nodes[len(graph.Nodes)-3].Verification.UnresolvedExclusionIDs = nil
	graph.Nodes[len(graph.Nodes)-3].Verification.ChoiceAssertions[0].Decision = "accept silently"
	if err := validateInterfaceChoiceResolutions(graph, indexNodes(graph.Nodes)); err == nil {
		t.Fatal("choice verifier with a mismatched decision was accepted")
	}
}
