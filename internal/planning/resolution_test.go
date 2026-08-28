package planning

import "testing"

func TestInterfaceChoiceResolutionRejectsDanglingAndAcceptsBoundIndependentEvidence(t *testing.T) {
	graph := validPlanningGraph()
	graph.Nodes[1].Interface.UnresolvedFields = nil
	graph.Nodes[1].Interface.Surfaces = []InterfaceSurface{{ID: "if-cli", Kind: "cli", Unresolved: []InterfaceUnresolved{{ID: "unresolved-missing", Field: "missing behavior", ScopeID: "if-cli", PolicyKind: "missing", Class: ResolutionImplementationChoice, Constraint: "must preserve success"}}}}
	graph.InterfaceResolutions = []InterfaceChoiceResolution{{ID: "resolution-1", UnresolvedID: "unresolved-missing", ExecutionNodeID: "x", VerificationNodeID: "y", Decision: "return an error", Provenance: ClaimImplementationChoice, ExpectedPriorSHA256: InterfaceChoiceResolutionStateSHA256(nil)}}
	if err := graph.Validate(); err == nil {
		t.Fatal("dangling resolution accepted")
	}
	graph.InterfaceResolutions = nil
	verification := Node{ID: "verify-choice", Kind: NodeVerification, Phase: PhaseExecution, State: NodeAccepted, Authority: AuthorityCoordinator, Claim: ClaimVerification, Subject: "choice review candidate", RepositoryRevision: graph.RepositoryRevision, Verification: &VerificationSpecification{SchemaVersion: 5, OracleClass: OracleImplementationCandidate, EvidenceID: "choice-candidate", Positive: true, Strategy: "implementation-choice-review-candidate", ChoiceAssertions: []VerificationChoiceAssertion{{ID: "assertion-1", UnresolvedID: "unresolved-missing", PolicyKind: "missing", ScopeID: "if-cli", Decision: "return an error", Constraint: "must preserve success", Provenance: ClaimImplementationChoice}}}}
	execution := Node{ID: "execute-choice", Kind: NodeExecution, Phase: PhaseExecution, State: NodeAccepted, Authority: AuthorityModel, Claim: ClaimExecution, Subject: "implement choice", RepositoryRevision: graph.RepositoryRevision, InputObligationIDs: []string{"o-interface"}, Execution: &ExecutionSpecification{ID: "unit", Order: 1, Path: "main.go", Role: FileProductionSource, VerificationNodeIDs: []string{"verify-choice"}, Tools: []string{"apply-patch"}, RouteFloor: "sol"}}
	tests := Node{ID: "test-choice", Kind: NodeExecution, Phase: PhaseExecution, State: NodeAccepted, Authority: AuthorityCoordinator, Claim: ClaimExecution, Subject: "test choice", RepositoryRevision: graph.RepositoryRevision, Execution: &ExecutionSpecification{ID: "test-unit", Order: 2, Path: "main_test.go", Role: FileTestSource, VerificationNodeIDs: []string{"verify-choice"}, DependencyNodeIDs: []string{"execute-choice"}, Tools: []string{"apply-patch"}, RouteFloor: "sol"}}
	graph.Nodes = append(graph.Nodes, verification, execution, tests)
	graph.Edges = append(graph.Edges, Edge{From: "verify-choice", To: "execute-choice", Kind: EdgeCompiledTo}, Edge{From: "verify-choice", To: "test-choice", Kind: EdgeCompiledTo})
	graph.InterfaceResolutions = []InterfaceChoiceResolution{{ID: "resolution-1", UnresolvedID: "unresolved-missing", ExecutionNodeID: "execute-choice", VerificationNodeID: "verify-choice", Decision: "return an error", Provenance: ClaimImplementationChoice, ExpectedPriorSHA256: InterfaceChoiceResolutionStateSHA256(nil)}}
	// Other graph typing may reject this compact fixture before resolution; the
	// relational validator is the discriminating unit under test.
	nodes := indexNodes(graph.Nodes)
	if err := validateInterfaceChoiceResolutions(graph, nodes); err != nil {
		t.Fatal(err)
	}
	graph.InterfaceResolutions[0].Provenance = ""
	graph.InterfaceResolutions[0].ExpectedPriorSHA256 = ""
	graph.Nodes[len(graph.Nodes)-3].Verification.ChoiceAssertions[0].Provenance = ""
	if err := validateInterfaceChoiceResolutions(graph, indexNodes(graph.Nodes)); err != nil {
		t.Fatalf("retained pre-lattice graph became unreadable: %v", err)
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
	verification := Node{ID: "verify-choice", Kind: NodeVerification, Phase: PhaseExecution, State: NodeAccepted, Authority: AuthorityCoordinator, Claim: ClaimVerification, Subject: "choice review candidate", RepositoryRevision: graph.RepositoryRevision, Verification: &VerificationSpecification{SchemaVersion: 5, OracleClass: OracleImplementationCandidate, EvidenceID: "choice-candidate", Positive: true, Strategy: "implementation-choice-review-candidate", ChoiceAssertions: []VerificationChoiceAssertion{{ID: "assertion-1", UnresolvedID: choice.ID, PolicyKind: choice.PolicyKind, ScopeID: choice.ScopeID, Decision: "return an error", Constraint: choice.Constraint, Provenance: ClaimImplementationChoice}}}}
	execution := Node{ID: "execute-choice", Kind: NodeExecution, Phase: PhaseExecution, State: NodeAccepted, Authority: AuthorityCoordinator, Claim: ClaimExecution, Subject: "implement choice", RepositoryRevision: graph.RepositoryRevision, InputObligationIDs: []string{"o-interface"}, Execution: &ExecutionSpecification{ID: "unit", Order: 1, Path: "main.go", Role: FileProductionSource, VerificationNodeIDs: []string{"verify-choice"}, Tools: []string{"apply-patch"}, RouteFloor: "sol"}}
	tests := Node{ID: "test-choice", Kind: NodeExecution, Phase: PhaseExecution, State: NodeAccepted, Authority: AuthorityCoordinator, Claim: ClaimExecution, Subject: "test choice", RepositoryRevision: graph.RepositoryRevision, Execution: &ExecutionSpecification{ID: "test-unit", Order: 2, Path: "main_test.go", Role: FileTestSource, VerificationNodeIDs: []string{"verify-choice"}, DependencyNodeIDs: []string{"execute-choice"}, Tools: []string{"apply-patch"}, RouteFloor: "sol"}}
	graph.Nodes = append(graph.Nodes, verification, execution, tests)
	graph.Edges = append(graph.Edges, Edge{From: verification.ID, To: execution.ID, Kind: EdgeCompiledTo}, Edge{From: verification.ID, To: tests.ID, Kind: EdgeCompiledTo})
	graph.InterfaceResolutions = []InterfaceChoiceResolution{{ID: "resolution-1", UnresolvedID: choice.ID, ExecutionNodeID: execution.ID, VerificationNodeID: verification.ID, Decision: "return an error", Provenance: ClaimImplementationChoice, ExpectedPriorSHA256: InterfaceChoiceResolutionStateSHA256(nil)}}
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

func TestInterfaceChoiceResolutionAcceptsTransitiveTestOwnership(t *testing.T) {
	graph := validPlanningGraph()
	graph.Nodes[1].Interface.UnresolvedFields = nil
	choice := InterfaceUnresolved{ID: "unresolved-overflow", Field: "arithmetic overflow", ScopeID: "if-cli", PolicyKind: "arithmetic-overflow", Class: ResolutionImplementationChoice, Constraint: "reject overflow"}
	graph.Nodes[1].Interface.Surfaces = []InterfaceSurface{{ID: "if-cli", Kind: "cli", Unresolved: []InterfaceUnresolved{choice}}}
	verification := Node{ID: "verify-choice", Kind: NodeVerification, Phase: PhaseExecution, State: NodeAccepted, Authority: AuthorityCoordinator, Claim: ClaimVerification, Subject: "choice review candidate", RepositoryRevision: graph.RepositoryRevision, Verification: &VerificationSpecification{SchemaVersion: 5, OracleClass: OracleImplementationCandidate, EvidenceID: "choice-candidate", Positive: true, Strategy: "implementation-choice-review-candidate", ChoiceAssertions: []VerificationChoiceAssertion{{ID: "assertion-overflow", UnresolvedID: choice.ID, PolicyKind: choice.PolicyKind, ScopeID: choice.ScopeID, Decision: "reject arithmetic overflow", Constraint: choice.Constraint, Provenance: ClaimImplementationChoice}}}}
	evaluator := Node{ID: "execution-evaluator", Kind: NodeExecution, Phase: PhaseExecution, State: NodeAccepted, Authority: AuthorityModel, Claim: ClaimExecution, Subject: "evaluate", RepositoryRevision: graph.RepositoryRevision, Execution: &ExecutionSpecification{ID: "unit-evaluator", Order: 1, Path: "evaluator.go", Role: FileProductionSource, VerificationNodeIDs: []string{verification.ID}, Tools: []string{"apply-patch"}, RouteFloor: "sol"}}
	cli := Node{ID: "execution-cli", Kind: NodeExecution, Phase: PhaseExecution, State: NodeAccepted, Authority: AuthorityModel, Claim: ClaimExecution, Subject: "run cli", RepositoryRevision: graph.RepositoryRevision, Execution: &ExecutionSpecification{ID: "unit-cli", Order: 2, Path: "main.go", Role: FileProductionSource, DependencyNodeIDs: []string{evaluator.ID}, Tools: []string{"apply-patch"}, RouteFloor: "sol"}}
	tests := Node{ID: "execution-tests", Kind: NodeExecution, Phase: PhaseExecution, State: NodeAccepted, Authority: AuthorityModel, Claim: ClaimExecution, Subject: "black-box tests", RepositoryRevision: graph.RepositoryRevision, Execution: &ExecutionSpecification{ID: "unit-tests", Order: 3, Path: "main_test.go", Role: FileTestSource, VerificationNodeIDs: []string{verification.ID}, DependencyNodeIDs: []string{cli.ID}, Tools: []string{"apply-patch"}, RouteFloor: "sol"}}
	graph.Nodes = append(graph.Nodes, verification, evaluator, cli, tests)
	graph.Edges = append(graph.Edges, Edge{From: verification.ID, To: evaluator.ID, Kind: EdgeCompiledTo}, Edge{From: verification.ID, To: tests.ID, Kind: EdgeCompiledTo})
	graph.InterfaceResolutions = []InterfaceChoiceResolution{{ID: "resolution-overflow", UnresolvedID: choice.ID, ExecutionNodeID: evaluator.ID, VerificationNodeID: verification.ID, Decision: "reject arithmetic overflow", Provenance: ClaimImplementationChoice, ExpectedPriorSHA256: InterfaceChoiceResolutionStateSHA256(nil)}}
	if err := validateInterfaceChoiceResolutions(graph, indexNodes(graph.Nodes)); err != nil {
		t.Fatalf("transitively owned black-box choice test was rejected: %v", err)
	}
	tests.Execution.DependencyNodeIDs = nil
	graph.Nodes[len(graph.Nodes)-1] = tests
	if err := validateInterfaceChoiceResolutions(graph, indexNodes(graph.Nodes)); err == nil {
		t.Fatal("choice test with no dependency path to its implementation was accepted")
	}
}

func TestInterfaceChoiceResolutionRefusesAuthorityAmplification(t *testing.T) {
	graph := validPlanningGraph()
	graph.Nodes[1].Interface.UnresolvedFields = nil
	choice := InterfaceUnresolved{ID: "unresolved-terminator", Field: "general output terminator", ScopeID: "if-cli", PolicyKind: "terminator", Class: ResolutionImplementationChoice, Constraint: "one acceptance example observes an LF"}
	graph.Nodes[1].Interface.Surfaces = []InterfaceSurface{{ID: "if-cli", Kind: "cli", Unresolved: []InterfaceUnresolved{choice}}}
	verification := Node{ID: "verify-choice", Kind: NodeVerification, Phase: PhaseExecution, State: NodeAccepted, Authority: AuthorityCoordinator, Claim: ClaimVerification, Subject: "choice review candidate", RepositoryRevision: graph.RepositoryRevision, Verification: &VerificationSpecification{SchemaVersion: 5, OracleClass: OracleImplementationCandidate, EvidenceID: "choice-candidate", Positive: true, Strategy: "implementation-choice-review-candidate", ChoiceAssertions: []VerificationChoiceAssertion{{ID: "assertion-terminator", UnresolvedID: choice.ID, PolicyKind: choice.PolicyKind, ScopeID: choice.ScopeID, Decision: "always emit exactly one LF", Constraint: choice.Constraint, Provenance: ClaimAcceptanceObserved}}}}
	execution := Node{ID: "execute-choice", Kind: NodeExecution, Phase: PhaseExecution, State: NodeAccepted, Authority: AuthorityCoordinator, Claim: ClaimExecution, Subject: "implement choice", RepositoryRevision: graph.RepositoryRevision, InputObligationIDs: []string{"o-interface"}, Execution: &ExecutionSpecification{ID: "unit", Order: 1, Path: "main.go", Role: FileProductionSource, VerificationNodeIDs: []string{"verify-choice"}, Tools: []string{"apply-patch"}, RouteFloor: "sol"}}
	tests := Node{ID: "test-choice", Kind: NodeExecution, Phase: PhaseExecution, State: NodeAccepted, Authority: AuthorityCoordinator, Claim: ClaimExecution, Subject: "test choice", RepositoryRevision: graph.RepositoryRevision, Execution: &ExecutionSpecification{ID: "test-unit", Order: 2, Path: "main_test.go", Role: FileTestSource, VerificationNodeIDs: []string{"verify-choice"}, DependencyNodeIDs: []string{"execute-choice"}, Tools: []string{"apply-patch"}, RouteFloor: "sol"}}
	graph.Nodes = append(graph.Nodes, verification, execution, tests)
	graph.Edges = append(graph.Edges, Edge{From: verification.ID, To: execution.ID, Kind: EdgeCompiledTo}, Edge{From: verification.ID, To: tests.ID, Kind: EdgeCompiledTo})
	graph.InterfaceResolutions = []InterfaceChoiceResolution{{ID: "resolution-terminator", UnresolvedID: choice.ID, ExecutionNodeID: execution.ID, VerificationNodeID: verification.ID, Decision: "always emit exactly one LF", Provenance: ClaimAcceptanceObserved, ExpectedPriorSHA256: InterfaceChoiceResolutionStateSHA256(nil)}}
	if err := validateInterfaceChoiceResolutions(graph, indexNodes(graph.Nodes)); err == nil {
		t.Fatal("acceptance observation was amplified into a general implementation policy")
	}
}

func TestInterfaceChoiceResolutionStateHashChangesWithSemanticField(t *testing.T) {
	base := InterfaceChoiceResolution{UnresolvedID: "unresolved-division", Decision: "reject division by zero", Provenance: ClaimImplementationChoice}
	sameOwnerReplacement := base
	sameOwnerReplacement.ExecutionNodeID = "execution-r10"
	if InterfaceChoiceResolutionStateSHA256(&base) != InterfaceChoiceResolutionStateSHA256(&sameOwnerReplacement) {
		t.Fatal("revision-scoped owner changed semantic field hash")
	}
	changed := base
	changed.Decision = "return zero"
	if InterfaceChoiceResolutionStateSHA256(&base) == InterfaceChoiceResolutionStateSHA256(&changed) {
		t.Fatal("competing semantic writes have the same CAS hash")
	}
}
