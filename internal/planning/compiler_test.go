package planning

import (
	"bytes"
	"slices"
	"strings"
	"testing"
)

func compilablePlanningGraph() Graph {
	graph := validPlanningGraph()
	graph.Nodes = append(graph.Nodes,
		Node{ID: "n-verify", Kind: NodeVerification, Phase: PhaseVerification,
			State: NodeAccepted, Authority: AuthorityCoordinator, Claim: ClaimVerification,
			Subject: "exact output oracle", RepositoryRevision: "repo-abc",
			InputObligationIDs: []string{"o-intent", "o-interface"},
			Verification: &VerificationSpecification{OracleClass: OracleAcceptance,
				EvidenceID: "acceptance-1", Positive: true, Negative: true},
			Derivation: &CoordinatorDerivation{RuleID: "promote-exact-acceptance", RuleVersion: "v1",
				SourceNodeID: "n-verify-proposal", EvidenceID: "acceptance-1",
				EvidenceSHA: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"}},
		Node{ID: "n-exec", Kind: NodeExecution, Phase: PhaseExecution,
			State: NodeAccepted, Authority: AuthorityCoordinator, Claim: ClaimExecution,
			Subject: "write command", RepositoryRevision: "repo-abc",
			InputObligationIDs: []string{"o-intent", "o-interface"},
			Execution: &ExecutionSpecification{ID: "unit-1", Order: 1,
				Path: "cmd/ok/main.go", Role: FileProductionSource,
				VerificationNodeIDs: []string{"n-verify"}, Tools: []string{"write-file", "test"},
				RouteFloor: "sol-low"}},
	)
	graph.Nodes = append(graph.Nodes, Node{ID: "n-verify-proposal", Kind: NodeVerification,
		Phase: PhaseVerification, State: NodeAccepted, Authority: AuthorityModel,
		Claim: ClaimVerification, Subject: "proposed exact output oracle", RepositoryRevision: "repo-abc",
		InputObligationIDs: []string{"o-intent", "o-interface"},
		Verification: &VerificationSpecification{OracleClass: OracleImplementationCandidate,
			EvidenceID: "acceptance-1", Positive: true, Negative: true}})
	graph.Edges = append(graph.Edges,
		Edge{From: "n-intent", To: "n-verify-proposal", Kind: EdgeGroundedIn},
		Edge{From: "n-verify-proposal", To: "n-verify", Kind: EdgeDerives},
		Edge{From: "n-intent", To: "n-verify", Kind: EdgeVerifiedBy},
		Edge{From: "n-interface", To: "n-verify", Kind: EdgeVerifiedBy},
		Edge{From: "n-verify", To: "n-exec", Kind: EdgeCompiledTo},
	)
	graph.Obligations[0].OracleProvenanceID = "n-verify"
	graph.Obligations[1].OracleProvenanceID = "n-verify"
	graph.Dispositions = append(graph.Dispositions,
		Disposition{PhaseNodeID: "n-verify-proposal", InputObligationID: "o-intent",
			Kind: DispositionPreserved, OutputObligationIDs: []string{"o-intent"}, Evidence: "proposal preserves acceptance"},
		Disposition{PhaseNodeID: "n-verify-proposal", InputObligationID: "o-interface",
			Kind: DispositionPreserved, OutputObligationIDs: []string{"o-interface"}, Evidence: "proposal preserves interface"},
		Disposition{PhaseNodeID: "n-verify", InputObligationID: "o-intent",
			Kind: DispositionPreserved, OutputObligationIDs: []string{"o-intent"}, Evidence: "exact acceptance"},
		Disposition{PhaseNodeID: "n-verify", InputObligationID: "o-interface",
			Kind: DispositionPreserved, OutputObligationIDs: []string{"o-interface"}, Evidence: "stdout assertion"},
		Disposition{PhaseNodeID: "n-exec", InputObligationID: "o-intent",
			Kind: DispositionPreserved, OutputObligationIDs: []string{"o-intent"}, Evidence: "execution ownership"},
		Disposition{PhaseNodeID: "n-exec", InputObligationID: "o-interface",
			Kind: DispositionPreserved, OutputObligationIDs: []string{"o-interface"}, Evidence: "execution ownership"},
	)
	return graph
}

func compileOptions() CompileOptions {
	return CompileOptions{RepositoryRevision: "repo-abc", MinimumRouteFloor: "sol-low",
		AvailableTools: []string{"write-file", "test"},
		RoutePolicyID:  "test-route-policy-v1",
		RouteRanks:     map[string]uint8{"luna-low": 1, "terra-low": 2, "sol-low": 3}}
}

func TestCompiledPlanIsByteDeterministic(t *testing.T) {
	first, err := Compile(compilablePlanningGraph(), compileOptions())
	if err != nil {
		t.Fatal(err)
	}
	second, err := Compile(compilablePlanningGraph(), compileOptions())
	if err != nil {
		t.Fatal(err)
	}
	if first.PlanSHA256 != second.PlanSHA256 || !bytes.Equal(first.CanonicalJSON, second.CanonicalJSON) {
		t.Fatal("identical planning graphs did not compile byte-identically")
	}
}

func TestCompiledPlanRetainsCompilePolicyIdentity(t *testing.T) {
	first, err := Compile(compilablePlanningGraph(), compileOptions())
	if err != nil {
		t.Fatal(err)
	}
	options := compileOptions()
	options.RoutePolicyID = "test-route-policy-v2"
	second, err := Compile(compilablePlanningGraph(), options)
	if err != nil {
		t.Fatal(err)
	}
	if first.CompilePolicySHA256 == second.CompilePolicySHA256 || first.PlanSHA256 == second.PlanSHA256 {
		t.Fatal("different compile policies produced indistinguishable plans")
	}
}

func TestCompiledPlanCarriesAuthoritativeImplementationContext(t *testing.T) {
	plan, err := Compile(compilablePlanningGraph(), compileOptions())
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Implementation.Interfaces) == 0 || len(plan.Implementation.SemanticSources) == 0 || len(plan.Implementation.Verification) == 0 {
		t.Fatalf("compiled implementation handoff is incomplete: %+v", plan.Implementation)
	}
	if !bytes.Contains(plan.CanonicalJSON, []byte(`"implementation"`)) || !bytes.Contains(plan.CanonicalJSON, []byte(`"semantic_sources"`)) {
		t.Fatal("canonical plan omitted authoritative implementation context")
	}
	if len(plan.Implementation.ObligationProofs) == 0 || plan.Implementation.ObligationProofs[0].Lifecycle != "active-verified" {
		t.Fatalf("compiled handoff left reviewed obligations looking pending: %#v", plan.Implementation.ObligationProofs)
	}
	if len(plan.Implementation.AuthorityBindings) == 0 {
		t.Fatal("compiled handoff omitted actor/claim authority bindings")
	}
}

func TestChoiceAssertionBindingsAccountForEverySelectedPolicy(t *testing.T) {
	context := ImplementationContext{
		InterfaceResolutions: []InterfaceChoiceResolution{
			{UnresolvedID: "choice-errors", VerificationNodeID: "verify-choices", Decision: "one diagnostic line", Provenance: ClaimImplementationChoice},
			{UnresolvedID: "choice-int64", VerificationNodeID: "verify-choices", Decision: "signed int64", Provenance: ClaimImplementationChoice},
		},
		Verification: []CompiledVerification{{NodeID: "verify-choices", Specification: VerificationSpecification{ChoiceAssertions: []VerificationChoiceAssertion{
			{ID: "assert-errors", UnresolvedID: "choice-errors", Decision: "one diagnostic line", Provenance: ClaimImplementationChoice},
			{ID: "assert-int64", UnresolvedID: "choice-int64", Decision: "signed int64", Provenance: ClaimImplementationChoice},
		}}}},
	}
	for index := range context.Verification[0].Specification.ChoiceAssertions {
		assertion := &context.Verification[0].Specification.ChoiceAssertions[index]
		assertion.BehaviorUnitIDs = []string{"unit-domain"}
		assertion.SemanticRelationIDs = []string{"relation-domain"}
		assertion.SourceIDs = []string{"source-domain"}
		assertion.TestObligationID = "test-" + assertion.ID
		assertion.TestMethod = "verify " + assertion.ID
	}
	units := []ExecutionUnit{{ID: "unit-test", Role: FileTestSource, VerificationIDs: []string{"verify-choices"}, RequiredTests: []string{"verify assert-errors", "verify assert-int64"}}}
	if err := compileChoiceAssertionBindings(&context, units); err != nil {
		t.Fatal(err)
	}
	if len(context.ChoiceAssertionBindings) != len(context.InterfaceResolutions) ||
		context.ChoiceAssertionBindings[0].ChoiceID != "choice-errors" ||
		!slices.Equal(context.ChoiceAssertionBindings[1].AssertionIDs, []string{"assert-int64"}) {
		t.Fatalf("choice assertion accounting is incomplete: %#v", context.ChoiceAssertionBindings)
	}
	context.Verification[0].Specification.ChoiceAssertions = context.Verification[0].Specification.ChoiceAssertions[:1]
	if err := compileChoiceAssertionBindings(&context, units); err == nil || !strings.Contains(err.Error(), "choice-int64") {
		t.Fatalf("unverified selected policy was accepted: %v", err)
	}
}

func TestNumericBoundaryCoverageCompilesAsGeneratedData(t *testing.T) {
	contract := NumericContract{ID: "numeric-domain-signed-int64", Domain: NumericSignedInteger, Bits: 64,
		Overflow: NumericOverflowReject, DivisionRounding: NumericDivisionTowardZero, Operators: []string{"parse", "+", "-", "*", "/"}}
	context := ImplementationContext{
		InterfaceResolutions: []InterfaceChoiceResolution{
			{UnresolvedID: "choice-domain", VerificationNodeID: "verify-choices", Decision: "signed 64-bit", Provenance: ClaimImplementationChoice, NumericContract: &contract, NumericContractID: contract.ID},
			{UnresolvedID: "choice-overflow", VerificationNodeID: "verify-choices", Decision: "reject overflow", Provenance: ClaimImplementationChoice, NumericContractID: contract.ID},
		},
		Verification: []CompiledVerification{{NodeID: "verify-choices", Specification: VerificationSpecification{ChoiceAssertions: []VerificationChoiceAssertion{
			{ID: "assert-domain", UnresolvedID: "choice-domain", Decision: "signed 64-bit", Provenance: ClaimImplementationChoice, NumericContract: &contract, NumericContractID: contract.ID},
			{ID: "assert-overflow", UnresolvedID: "choice-overflow", Decision: "reject overflow", Provenance: ClaimImplementationChoice, NumericContractID: contract.ID},
		}}}},
	}
	for index := range context.Verification[0].Specification.ChoiceAssertions {
		assertion := &context.Verification[0].Specification.ChoiceAssertions[index]
		assertion.BehaviorUnitIDs = []string{"unit-domain"}
		assertion.SemanticRelationIDs = []string{"relation-domain"}
		assertion.SourceIDs = []string{"source-domain"}
		assertion.TestObligationID = "test-" + assertion.ID
		assertion.TestMethod = "verify " + assertion.ID
	}
	units := []ExecutionUnit{{ID: "unit-test", Role: FileTestSource, VerificationIDs: []string{"verify-choices"}, RequiredTests: []string{"verify assert-domain", "verify assert-overflow"}}}
	if err := compileChoiceAssertionBindings(&context, units); err != nil {
		t.Fatal(err)
	}
	if len(context.NumericContracts) != 1 || len(context.NumericTestGenerators) != 1 {
		t.Fatalf("numeric contract/generator was not canonical: contracts=%#v generators=%#v", context.NumericContracts, context.NumericTestGenerators)
	}
	generator := context.NumericTestGenerators[0]
	if generator.CaseCount != 63 || generator.Generator != "numeric-cartesian-table-v1" || generator.CasesSHA256 == "" || !slices.Equal(generator.ExecutionTestUnits, []string{"unit-test"}) {
		t.Fatalf("generated numeric suite is incomplete: %#v", generator)
	}
	if len(units[0].RequiredTests) != 2 {
		t.Fatalf("numeric cases were expanded back into prompt prose: %#v", units[0].RequiredTests)
	}
}

func TestBehaviorUnitsBindExactlyToSourceDeclarations(t *testing.T) {
	context := ImplementationContext{
		BehaviorUnits: []BehaviorUnit{{ID: "unit-domain"}, {ID: "unit-output"}},
		UnitContracts: []UnitContract{{UnitID: "unit-domain", ContractSHA256: strings.Repeat("a", 64)}, {UnitID: "unit-output", ContractSHA256: strings.Repeat("b", 64)}},
	}
	units := []ExecutionUnit{{ID: "unit-main", Path: "main.go", Role: FileProductionSource, BehaviorUnitIDs: []string{"unit-domain", "unit-output"}}}
	if err := compileBehaviorSourceBindings(&context, units); err != nil {
		t.Fatal(err)
	}
	if len(context.PlannedSourceBindings) != 2 || context.PlannedSourceBindings[0].DeclarationMarker != "codeflux:behavior-unit unit-domain" || context.PlannedSourceBindings[1].Path != "main.go" || context.PlannedSourceBindings[0].DeclarationKind != "function" || context.PlannedSourceBindings[0].DeclarationID == "" || len(context.PlannedSourceBindings[0].RequiredProofChain) != 6 || context.PlannedSourceBindings[0].VerifierSubjectID == "" || context.PlannedSourceBindings[0].RegistrySubjectID == "" || len(context.RealizedSourceBindings) != 0 {
		t.Fatalf("planned behavior-to-declaration bindings are incomplete: %#v", context.PlannedSourceBindings)
	}
	units[0].BehaviorUnitIDs = []string{"unit-domain"}
	if err := compileBehaviorSourceBindings(&context, units); err == nil {
		t.Fatal("compiler accepted an unbound behavior atom")
	}
}

func TestBehaviorAtomsReceiveIndependentLogicalVerificationBundles(t *testing.T) {
	context := ImplementationContext{
		BehaviorUnits: []BehaviorUnit{
			{ID: "behavior-domain", SemanticRelationIDs: []string{"relation-domain"}},
			{ID: "behavior-output", SemanticRelationIDs: []string{"relation-output"}},
		},
		Verification: []CompiledVerification{{NodeID: "verify-program", Specification: VerificationSpecification{
			BehaviorUnitIDs: []string{"behavior-domain", "behavior-output"},
			Assertions: []VerificationAssertion{
				{ID: "assert-domain", SubjectRelationID: "relation-domain"},
				{ID: "assert-output", SubjectRelationID: "relation-output"},
			},
		}}},
	}
	units := []ExecutionUnit{{ID: "unit-shared-test", Role: FileTestSource, VerificationIDs: []string{"verify-program"}}}
	if err := compileBehaviorVerificationBindings(&context, units); err != nil {
		t.Fatal(err)
	}
	if len(context.BehaviorVerificationBindings) != 2 ||
		context.BehaviorVerificationBindings[0].EvidenceBundleSHA256 == context.BehaviorVerificationBindings[1].EvidenceBundleSHA256 ||
		!slices.Equal(context.BehaviorVerificationBindings[0].ExecutionTestUnits, []string{"unit-shared-test"}) {
		t.Fatalf("logical atom bundles were collapsed into physical-file identity: %#v", context.BehaviorVerificationBindings)
	}
}

func TestCompiledPlanCanonicalizesSetValuedExecutionAuthority(t *testing.T) {
	left := compilablePlanningGraph()
	right := compilablePlanningGraph()
	slices.Reverse(right.Nodes[3].InputObligationIDs)
	slices.Reverse(right.Nodes[3].Execution.Tools)
	first, err := Compile(left, compileOptions())
	if err != nil {
		t.Fatal(err)
	}
	second, err := Compile(right, compileOptions())
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(first.CanonicalJSON, second.CanonicalJSON) {
		t.Fatal("set ordering changed deterministic compiled output")
	}
}

func TestCompilerFailsClosedOnStaleUnknownOrUnverifiedFrontier(t *testing.T) {
	options := compileOptions()
	options.RepositoryRevision = "repo-new"
	if _, err := Compile(compilablePlanningGraph(), options); err == nil || !strings.Contains(err.Error(), "stale") {
		t.Fatalf("stale revision error = %v", err)
	}
	graph := compilablePlanningGraph()
	graph.Nodes[1].State = NodeProposed
	if _, err := Compile(graph, compileOptions()); err == nil {
		t.Fatal("proposed node compiled")
	}
	graph = compilablePlanningGraph()
	graph.Obligations[0].OracleProvenanceID = ""
	if _, err := Compile(graph, compileOptions()); err == nil || !strings.Contains(err.Error(), "verification provenance") {
		t.Fatalf("missing oracle error = %v", err)
	}
}

func TestCompilerIgnoresInvalidatedInterfaceAmbiguityButRejectsAcceptedAmbiguity(t *testing.T) {
	graph := compilablePlanningGraph()
	history := graph.Nodes[1]
	history.ID = "n-interface-history"
	history.State = NodeInvalidated
	history.Authority = AuthorityCoordinator
	history.InputObligationIDs = nil
	history.ProducedObligationIDs = nil
	copyInterface := validZeroInputCLIInventory()
	copyInterface.ID = "interface-history"
	copyInterface.Surfaces[0].Unresolved = []InterfaceUnresolved{{
		ID: "unresolved-history-encoding", ScopeID: copyInterface.Surfaces[0].ID,
		PolicyKind: "other", Field: "historical encoding", Class: ResolutionBlockingAmbiguity,
		Constraint: "the repaired successor selects an implementation choice",
	}}
	history.Interface = &copyInterface
	graph.Nodes = append(graph.Nodes, history)
	if _, err := Compile(graph, compileOptions()); err != nil {
		t.Fatalf("invalidated interface history blocked the current plan: %v", err)
	}
	graph.Nodes[len(graph.Nodes)-1].State = NodeAccepted
	if _, err := Compile(graph, compileOptions()); err == nil || !strings.Contains(err.Error(), "blocking unresolved field") {
		t.Fatalf("accepted blocking ambiguity compiled: %v", err)
	}
}

func TestCompilerRejectsUnresolvedExpansionAndUnavailableCapability(t *testing.T) {
	graph := compilablePlanningGraph()
	graph.Expansions = []ExpansionRequest{{ID: "x1", Phase: PhaseArchitecture,
		Subject: "persistence", FrontierRevision: 1, TriggerNodeID: "n-interface",
		ProgressMeasure: 1, State: ExpansionRequested}}
	if _, err := Compile(graph, compileOptions()); err == nil || !strings.Contains(err.Error(), "unresolved") {
		t.Fatalf("unresolved expansion error = %v", err)
	}
	graph = compilablePlanningGraph()
	graph.Nodes[3].Execution.Tools = []string{"shell-anything"}
	if _, err := Compile(graph, compileOptions()); err == nil || !strings.Contains(err.Error(), "unavailable") {
		t.Fatalf("unavailable tool error = %v", err)
	}
	graph = compilablePlanningGraph()
	graph.Nodes[3].Execution.RouteFloor = "tiny-self-selected-model"
	if _, err := Compile(graph, compileOptions()); err == nil || !strings.Contains(err.Error(), "route floor") {
		t.Fatalf("unavailable route error = %v", err)
	}
	graph = compilablePlanningGraph()
	graph.Nodes[3].Execution.RouteFloor = "luna-low"
	if _, err := Compile(graph, compileOptions()); err == nil || !strings.Contains(err.Error(), "below") {
		t.Fatalf("route below floor error = %v", err)
	}
}

func TestCompilerEnforcesProfileRouteRiskFloor(t *testing.T) {
	options := compileOptions()
	options.MinimumRouteFloor = "luna-low"
	if _, err := Compile(compilablePlanningGraph(), options); err == nil || !strings.Contains(err.Error(), "profile risk floor") {
		t.Fatalf("profile floor error = %v", err)
	}
}

func TestCompilerRequiresExactIndependentOracleRelationship(t *testing.T) {
	graph := compilablePlanningGraph()
	graph.Nodes[2].InputObligationIDs = []string{"o-interface"}
	graph.Dispositions = slices.DeleteFunc(graph.Dispositions, func(disposition Disposition) bool {
		return disposition.PhaseNodeID == "n-verify" && disposition.InputObligationID == "o-intent"
	})
	if _, err := Compile(graph, compileOptions()); err == nil {
		t.Fatalf("unrelated oracle error = %v", err)
	}
	graph = compilablePlanningGraph()
	graph.Edges = slices.DeleteFunc(graph.Edges, func(edge Edge) bool {
		return edge.From == "n-intent" && edge.To == "n-verify" && edge.Kind == EdgeVerifiedBy
	})
	if _, err := Compile(graph, compileOptions()); err == nil || !strings.Contains(err.Error(), "invalid verification oracle") {
		t.Fatalf("missing oracle edge error = %v", err)
	}
	graph = compilablePlanningGraph()
	graph.Nodes[1].Authority = AuthorityCoordinator
	graph.Nodes[2].Authority = AuthorityModel
	graph.Edges = slices.DeleteFunc(graph.Edges, func(edge Edge) bool {
		return edge.From == "n-intent" && edge.To == "n-interface" && edge.Kind == EdgeGroundedIn
	})
	graph.Edges = append(graph.Edges,
		Edge{From: "n-intent", To: "n-verify", Kind: EdgeGroundedIn},
		Edge{From: "n-interface", To: "n-verify", Kind: EdgeGroundedIn})
	if _, err := Compile(graph, compileOptions()); err == nil {
		t.Fatalf("self-lineage model oracle error = %v", err)
	}
}

func TestCompiledPlanEncodingRejectsForgedHashOrBody(t *testing.T) {
	plan, err := Compile(compilablePlanningGraph(), compileOptions())
	if err != nil {
		t.Fatal(err)
	}
	forged := plan
	forged.PlanSHA256 = strings.Repeat("0", 64)
	if err := ValidateCompiledPlanEncoding(forged); err == nil {
		t.Fatal("forged compiled plan hash passed")
	}
	forged = plan
	forged.CanonicalJSON = []byte(`{}`)
	if err := ValidateCompiledPlanEncoding(forged); err == nil {
		t.Fatal("forged compiled plan body passed")
	}
	forged = plan
	forged.CanonicalJSON = append([]byte(" \n"), plan.CanonicalJSON...)
	if err := ValidateCompiledPlanEncoding(forged); err == nil {
		t.Fatal("noncanonical whitespace passed")
	}
}

func TestCompilerRejectsFileAndOwnershipConflicts(t *testing.T) {
	graph := compilablePlanningGraph()
	second := graph.Nodes[3]
	second.ID = "n-exec-2"
	second.Execution = &ExecutionSpecification{ID: "unit-2", Order: 2,
		Path: "cmd/ok/main.go", Role: FileProductionSource,
		VerificationNodeIDs: []string{"n-verify"}, Tools: []string{"write-file"}, RouteFloor: "sol-low"}
	graph.Nodes = append(graph.Nodes, second)
	graph.Dispositions = append(graph.Dispositions,
		Disposition{PhaseNodeID: second.ID, InputObligationID: "o-intent", Kind: DispositionPreserved, OutputObligationIDs: []string{"o-intent"}, Evidence: "second owner"},
		Disposition{PhaseNodeID: second.ID, InputObligationID: "o-interface", Kind: DispositionPreserved, OutputObligationIDs: []string{"o-interface"}, Evidence: "second owner"})
	if _, err := Compile(graph, compileOptions()); err == nil {
		t.Fatal("parallel writers to one path compiled")
	}
	graph = compilablePlanningGraph()
	graph.Nodes[3].Execution.Path = "../escape.go"
	if _, err := Compile(graph, compileOptions()); err == nil {
		t.Fatal("escaping path compiled")
	}
}

func TestCompilerAllowsOnlyDependencyRequiredSupportUnitsWithoutDirectObligations(t *testing.T) {
	graph := compilablePlanningGraph()
	owner := &graph.Nodes[3]
	owner.Execution.Order = 2
	owner.Execution.DependencyNodeIDs = []string{"n-schema"}
	support := Node{ID: "n-schema", Kind: NodeExecution, Phase: PhaseExecution,
		State: NodeAccepted, Authority: AuthorityCoordinator, Claim: ClaimExecution,
		Subject: "startup schema migration", RepositoryRevision: graph.RepositoryRevision,
		Execution: &ExecutionSpecification{ID: "unit-schema", Order: 1,
			Path: "internal/store/schema.sql", Role: FileMigration,
			VerificationNodeIDs: []string{"n-verify"}, Tools: []string{"write-file"}, RouteFloor: "sol-low"}}
	graph.Nodes = append(graph.Nodes, support)
	graph.Edges = append(graph.Edges, Edge{From: "n-verify", To: support.ID, Kind: EdgeCompiledTo})
	if _, err := Compile(graph, compileOptions()); err != nil {
		t.Fatalf("required zero-obligation support unit was rejected: %v", err)
	}
	graph.Nodes[3].Execution.DependencyNodeIDs = nil
	if _, err := Compile(graph, compileOptions()); err == nil || !strings.Contains(err.Error(), "not required by an obligation owner") {
		t.Fatalf("orphan zero-obligation support unit passed: %v", err)
	}
}
