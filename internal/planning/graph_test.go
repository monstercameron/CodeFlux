package planning

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestInputlessSurfaceStateFlowUsesAuthenticatedDeferredSources(t *testing.T) {
	subject := SemanticSource{ID: "source-result", Role: "internal-value", InterfaceNodeID: "if-command", SurfaceID: "command"}
	catalog := map[string]SemanticSource{
		subject.ID:           subject,
		"source-requirement": {ID: "source-requirement", Role: "deferred", InterfaceNodeID: "if-command", SurfaceID: "command"},
	}
	if !stateFlowDirectSourcesSatisfied(subject, []string{"source-requirement"}, catalog) {
		t.Fatal("inputless command surface rejected its authenticated deferred source")
	}
	catalog["source-argv"] = SemanticSource{ID: "source-argv", Role: "input", InterfaceNodeID: "if-command", SurfaceID: "command"}
	if stateFlowDirectSourcesSatisfied(subject, []string{"source-requirement"}, catalog) {
		t.Fatal("deferred source bypassed an available typed input")
	}
	if !stateFlowDirectSourcesSatisfied(subject, []string{"source-argv"}, catalog) {
		t.Fatal("ordinary typed input state-flow was rejected")
	}
}

// The rung 150 r9 trap: an exercising surface -- the required httptest
// boundary -- owns an internal-value but has no input source AND no deferred
// source of its own, so the completeness rule's mandatory state-flow had no
// legal composition and the run burned all eight semantics attempts between
// the two validators. Only in exactly that starved state may the relation
// cite authenticated deferred sources from another surface of the same
// interface node.
func TestExercisingSurfaceStateFlowEscalatesToSameNodeDeferredSources(t *testing.T) {
	subject := SemanticSource{ID: "source-test-result", Role: "internal-value", InterfaceNodeID: "if-inventory", SurfaceID: "if-httpapi-test"}
	commandDeferred := SemanticSource{ID: "source-command-drive", Role: "deferred", InterfaceNodeID: "if-inventory", SurfaceID: "if-command"}
	commandInput := SemanticSource{ID: "source-command-token", Role: "input", InterfaceNodeID: "if-inventory", SurfaceID: "if-command"}
	foreignDeferred := SemanticSource{ID: "source-other-node", Role: "deferred", InterfaceNodeID: "if-other", SurfaceID: "if-command"}
	catalog := map[string]SemanticSource{
		subject.ID: subject, commandDeferred.ID: commandDeferred,
		commandInput.ID: commandInput, foreignDeferred.ID: foreignDeferred,
	}
	if !stateFlowDirectSourcesSatisfied(subject, []string{commandDeferred.ID}, catalog) {
		t.Fatal("a starved exercising surface rejected same-node deferred sources")
	}
	if stateFlowDirectSourcesSatisfied(subject, []string{commandInput.ID}, catalog) {
		t.Fatal("the escalation admitted a cross-surface INPUT source; only deferred is honest")
	}
	if stateFlowDirectSourcesSatisfied(subject, []string{foreignDeferred.ID}, catalog) {
		t.Fatal("the escalation crossed interface nodes")
	}
	catalog["source-test-clause"] = SemanticSource{ID: "source-test-clause", Role: "deferred", InterfaceNodeID: "if-inventory", SurfaceID: "if-httpapi-test"}
	if stateFlowDirectSourcesSatisfied(subject, []string{commandDeferred.ID}, catalog) {
		t.Fatal("same-node escalation stayed open although a same-surface deferred source exists")
	}
	if !stateFlowDirectSourcesSatisfied(subject, []string{"source-test-clause"}, catalog) {
		t.Fatal("the same-surface deferred source was rejected")
	}
}

func validPlanningGraph() Graph {
	profile, _ := ConservativePlanningProfile("fixture", "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa")
	return Graph{
		SchemaVersion: GraphSchemaVersion,
		ID:            "plan-1", Revision: 1, RepositoryRevision: "repo-abc",
		RequirementRevision: 1,
		MaxPhaseNodes:       profile.PhaseNodeBudget, Profile: &profile,
		Nodes: []Node{
			{ID: "n-intent", Kind: NodeArtifact, Phase: PhaseIntent, State: NodeAccepted,
				Authority: AuthorityUser, Claim: ClaimIntent, Subject: "requested greeting",
				RepositoryRevision: "repo-abc", ProducedObligationIDs: []string{"o-intent"}},
			{ID: "n-interface", Kind: NodeArtifact, Phase: PhaseInterface, State: NodeAccepted,
				Authority: AuthorityModel, Claim: ClaimInterface, Subject: "stdout boundary",
				RepositoryRevision: "repo-abc", InputObligationIDs: []string{"o-intent"},
				ProducedObligationIDs: []string{"o-interface"}, Interface: testInterfaceSpecification()},
		},
		Edges: []Edge{
			{From: "n-intent", To: "n-interface", Kind: EdgeGroundedIn},
			{From: "n-intent", To: "n-interface", Kind: EdgeRefines},
		},
		Obligations: []Obligation{
			{ID: "o-intent", Claim: ClaimIntent, Statement: "print exactly ok",
				Authority: AuthorityUser, SourceNodeID: "n-intent", State: ObligationActive},
			{ID: "o-interface", Claim: ClaimInterface, Statement: "write exactly ok to stdout",
				Authority: AuthorityModel, SourceNodeID: "n-interface", State: ObligationActive},
		},
		Dispositions: []Disposition{{
			PhaseNodeID: "n-interface", InputObligationID: "o-intent",
			Kind: DispositionSpecialized, OutputObligationIDs: []string{"o-interface"},
			Evidence: "stdout is the explicitly requested interaction boundary",
		}},
	}
}

func TestBehaviorSpecificationRederivesClassAndRejectsCycles(t *testing.T) {
	valid := BehaviorSpecification{SchemaVersion: 2, Units: []BehaviorUnit{
		{ID: "behavior-unit-a", ComponentID: "component-a", Class: "atom", SemanticRelationIDs: []string{"relation-a"}},
		{ID: "behavior-unit-b", ComponentID: "component-b", Class: "molecule", SemanticRelationIDs: []string{"relation-b", "relation-c"}},
	}, Dependencies: []BehaviorDependency{{FromUnitID: "behavior-unit-a", ToUnitID: "behavior-unit-b"}}}
	if !validBehaviorSpecification(valid) {
		t.Fatal("valid deterministic behavior specification rejected")
	}
	wrongClass := valid
	wrongClass.Units = append([]BehaviorUnit(nil), valid.Units...)
	wrongClass.Units[1].Class = "atom"
	if validBehaviorSpecification(wrongClass) {
		t.Fatal("false atom classification accepted")
	}
	cyclic := valid
	cyclic.Dependencies = append(append([]BehaviorDependency(nil), valid.Dependencies...), BehaviorDependency{FromUnitID: "behavior-unit-b", ToUnitID: "behavior-unit-a"})
	if validBehaviorSpecification(cyclic) {
		t.Fatal("cyclic behavior quotient accepted")
	}
}

func testInterfaceSpecification() *InterfaceSpecification {
	return &InterfaceSpecification{Transport: TransportArgv, Cardinality: CardinalityRequiredOne,
		Domain: DomainOpaqueString, MissingPolicy: PolicyRejected,
		MalformedPolicy: PolicyNotApplicable, SuccessChannel: "stdout",
		FailureChannel: "stderr", StatusPolicy: "nonzero-on-failure",
		EvidenceIDs: []string{"o-intent"}}
}

func TestPlanningGraphAcceptsGroundedConservativeRefinement(t *testing.T) {
	if err := validPlanningGraph().Validate(); err != nil {
		t.Fatalf("valid graph rejected: %v", err)
	}
}

func validZeroInputCLIInventory() InterfaceSpecification {
	return InterfaceSpecification{ID: "inventory", Kind: "inventory",
		EvidenceRecords: []InterfaceEvidence{{ID: "e-output", Fragment: "print delivered 3", Start: 0, End: 17}},
		Surfaces: []InterfaceSurface{{ID: "if-cli", Kind: "cli", Outputs: []InterfaceOutput{{
			ID: "out-delivered", Channel: "stdout", Domain: DomainInteger, Cardinality: CardinalityRequiredOne,
			Framing: "first output line", Condition: "success", AdditionalOutputPolicy: PolicyRejected,
			TerminatorPolicy: "unspecified", EvidenceIDs: []string{"e-output"},
		}}}},
		AcceptanceVectors: []InterfaceAcceptanceVector{{
			ID: "acceptance-1", SurfaceID: "if-cli",
			OutputBindings: []InterfaceAcceptanceOutput{{OutputID: "out-delivered", Value: "3"}},
			RawOutput:      &InterfaceAcceptanceRawOutput{Channel: "stdout", Value: "delivered 3", Bytes: "delivered 3", Terminator: "none", ExactOracle: true},
		}},
	}
}

func TestZeroInputAcceptanceRequiresAnExactZeroInputCLI(t *testing.T) {
	specification := validZeroInputCLIInventory()
	if !validInterfaceSpecification(specification) {
		t.Fatal("exact zero-input CLI acceptance was rejected")
	}
	graph := validPlanningGraph()
	graph.Nodes[1].Interface = &specification
	if err := graph.Validate(); err != nil {
		t.Fatalf("graph rejected exact zero-input CLI acceptance: %v", err)
	}

	for _, test := range []struct {
		name   string
		mutate func(*InterfaceSpecification)
	}{
		{"non-CLI surface", func(value *InterfaceSpecification) { value.Surfaces[0].Kind = "api" }},
		{"CLI with an omitted declared input", func(value *InterfaceSpecification) {
			value.Surfaces[0].Inputs = []InterfaceInput{{
				ID: "in-value", Name: "value", Transport: TransportArgv, Position: 0,
				Cardinality: CardinalityRequiredOne, Domain: DomainOpaqueString,
				MissingPolicy: PolicyUnspecified, MalformedPolicy: PolicyUnspecified,
				EvidenceIDs: []string{"e-output"},
			}}
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			candidate := validZeroInputCLIInventory()
			test.mutate(&candidate)
			if validInterfaceSpecification(candidate) {
				t.Fatal("empty input evidence was accepted for an ineligible surface")
			}
		})
	}
}

func TestEmptyInventorySurfaceDiagnosticRejectsInternalPlaceholder(t *testing.T) {
	specification := validZeroInputCLIInventory()
	specification.Surfaces[0].Outputs = nil
	specification.AcceptanceVectors = nil
	if validInterfaceSpecification(specification) {
		t.Fatal("empty internal placeholder surface was accepted")
	}
	defect := interfaceSpecificationDefect(specification)
	if !strings.Contains(defect, `surface "if-cli" declares no externally observable`) || !strings.Contains(defect, "remove") {
		t.Fatalf("empty surface received non-actionable diagnostic: %s", defect)
	}
}

func TestInterfaceUnresolvedDiagnosticNamesInvalidFieldAndDuplicatePolicy(t *testing.T) {
	specification := validZeroInputCLIInventory()
	// Two "other" leaves with DISTINCT fields are distinct questions (a
	// validation stage's enumerated rejection classes, rung 100 r20) and
	// coexist; the same field asked twice still collides.
	specification.Surfaces[0].Unresolved = []InterfaceUnresolved{
		{ID: "unresolved-first", ScopeID: "if-cli", PolicyKind: "other", Field: "encoding", Class: ResolutionImplementationChoice, Constraint: "preserve acceptance"},
		{ID: "unresolved-second", ScopeID: "if-cli", PolicyKind: "other", Field: "framing", Class: ResolutionImplementationChoice, Constraint: "preserve acceptance"},
	}
	if !validInterfaceSpecification(specification) {
		t.Fatalf("distinct-field other leaves must coexist: %s", interfaceUnresolvedDefect(specification.Surfaces[0].Unresolved))
	}
	specification.Surfaces[0].Unresolved[1].Field = "encoding"
	defect := interfaceSpecificationDefect(specification)
	for _, want := range []string{`unresolved entry "unresolved-second"`, `policy_kind "other"`, `scope_id "if-cli"`, "must be unique"} {
		if !strings.Contains(defect, want) {
			t.Fatalf("duplicate unresolved diagnostic %q omitted %q", defect, want)
		}
	}
	specification.Surfaces[0].Unresolved[1].Field = "framing"

	specification.Surfaces[0].Unresolved[1].ScopeID = "out-result"
	specification.Surfaces[0].Unresolved[1].PolicyKind = "missing_policy"
	defect = interfaceSpecificationDefect(specification)
	if !strings.Contains(defect, `unresolved entry "unresolved-second" has unsupported policy_kind "missing_policy"`) {
		t.Fatalf("invalid policy diagnostic was not actionable: %s", defect)
	}
}

func TestArithmeticPoliciesAreDistinctCanonicalLeavesOnOneOutput(t *testing.T) {
	values := []InterfaceUnresolved{
		{ID: "unresolved-overflow", ScopeID: "out-delivered", PolicyKind: "arithmetic-overflow", Field: "result overflow", Class: ResolutionImplementationChoice, Constraint: "preserve acceptance"},
		{ID: "unresolved-rounding", ScopeID: "out-delivered", PolicyKind: "division-rounding", Field: "quotient convention", Class: ResolutionImplementationChoice, Constraint: "preserve acceptance"},
		{ID: "unresolved-zero", ScopeID: "out-delivered", PolicyKind: "division-by-zero", Field: "zero divisor", Class: ResolutionImplementationChoice, Constraint: "preserve acceptance"},
	}
	if defect := interfaceUnresolvedDefect(values); defect != "" {
		t.Fatalf("distinct arithmetic policies collided on one output: %s", defect)
	}
}

func TestInterfaceOutputDiagnosticNamesInvalidTypedEnum(t *testing.T) {
	specification := validZeroInputCLIInventory()
	specification.Surfaces[0].Outputs[0].Domain = "session cookie"
	defect := interfaceSpecificationDefect(specification)
	for _, want := range []string{`output "` + specification.Surfaces[0].Outputs[0].ID + `"`, `unsupported domain "session cookie"`, "opaque-string", "other"} {
		if !strings.Contains(defect, want) {
			t.Fatalf("invalid output-domain diagnostic %q omitted %q", defect, want)
		}
	}

	specification.Surfaces[0].Outputs[0].Domain = DomainOpaqueString
	specification.Surfaces[0].Outputs[0].Cardinality = "exactly one"
	defect = interfaceSpecificationDefect(specification)
	if !strings.Contains(defect, `unsupported cardinality "exactly one"`) || !strings.Contains(defect, "required-one") {
		t.Fatalf("invalid output-cardinality diagnostic was not actionable: %s", defect)
	}
}

func TestInterfaceOutputDiagnosticNamesPolicyTerminatorAndEvidenceDefects(t *testing.T) {
	tests := []struct {
		name   string
		mutate func(*InterfaceOutput)
		want   string
	}{
		{"additional output policy", func(output *InterfaceOutput) { output.AdditionalOutputPolicy = "maybe" }, `unsupported additional_output_policy "maybe"`},
		{"terminator policy", func(output *InterfaceOutput) { output.TerminatorPolicy = "line-ish" }, `unsupported terminator_policy "line-ish"`},
		{"missing evidence", func(output *InterfaceOutput) { output.EvidenceIDs = nil }, "has no evidence"},
		{"duplicate evidence", func(output *InterfaceOutput) { output.EvidenceIDs = append(output.EvidenceIDs, output.EvidenceIDs[0]) }, "repeats an evidence id"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			specification := validZeroInputCLIInventory()
			test.mutate(&specification.Surfaces[0].Outputs[0])
			defect := interfaceSpecificationDefect(specification)
			if !strings.Contains(defect, test.want) {
				t.Fatalf("output diagnostic %q omitted %q", defect, test.want)
			}
		})
	}
}

func TestVerificationRequirementAssertionDiagnosticNamesMissingObligations(t *testing.T) {
	assertions := []VerificationContractAssertion{{
		ID: "verify-storage", Kind: "persistence", Statement: "state persists", TestMethod: "restart the process",
		ObligationIDs: []string{"architecture-obligation-program", "interface-obligation-inventory"},
		ArtifactIDs:   []string{"component-storage"},
	}}
	defect := verificationRequirementAssertionsDefect(
		assertions,
		[]string{"architecture-obligation-program", "behavior-obligation-program", "interface-obligation-inventory", "semantics-obligation-program"},
		map[string]bool{"architecture-obligation-program": true, "behavior-obligation-program": true, "interface-obligation-inventory": true, "semantics-obligation-program": true},
		map[string]bool{"component-storage": true},
		true,
	)
	for _, want := range []string{"missing=[behavior-obligation-program semantics-obligation-program]", "extra=[]"} {
		if !strings.Contains(defect, want) {
			t.Fatalf("verification assertion diagnostic %q omitted %q", defect, want)
		}
	}
}

func validStdinInventory() InterfaceSpecification {
	return InterfaceSpecification{ID: "inventory", Kind: "inventory",
		EvidenceRecords: []InterfaceEvidence{{ID: "e-1", Fragment: "first line then records separated by a space", Start: 0, End: 44}},
		Surfaces: []InterfaceSurface{{ID: "if-cli", Kind: "cli",
			Inputs: []InterfaceInput{
				{ID: "in-header", Name: "header", Transport: TransportStdin, Position: -1, Cardinality: CardinalityRequiredOne, Domain: DomainInteger, MissingPolicy: PolicyUnspecified, MalformedPolicy: PolicyUnspecified, EvidenceIDs: []string{"e-1"}},
				{ID: "in-left", Name: "left", Transport: TransportStdin, Position: -1, Cardinality: CardinalityRepeated, Domain: DomainInteger, MissingPolicy: PolicyUnspecified, MalformedPolicy: PolicyUnspecified, EvidenceIDs: []string{"e-1"}},
				{ID: "in-right", Name: "right", Transport: TransportStdin, Position: -1, Cardinality: CardinalityRepeated, Domain: DomainInteger, MissingPolicy: PolicyUnspecified, MalformedPolicy: PolicyUnspecified, EvidenceIDs: []string{"e-1"}},
			},
			Outputs: []InterfaceOutput{{ID: "out-result", Channel: "stdout", Domain: DomainInteger, Cardinality: CardinalityRequiredOne, Framing: "one line", Condition: "success", AdditionalOutputPolicy: PolicyRejected, TerminatorPolicy: "unspecified", EvidenceIDs: []string{"e-1"}}},
			Grammars: []InterfaceGrammar{{ID: "grammar-stdin", Transport: TransportStdin, Framing: "ordered-records", FinalTerminatorPolicy: "unspecified", EvidenceIDs: []string{"e-1"}, Segments: []InterfaceGrammarSegment{
				{ID: "segment-header", Order: 0, Cardinality: CardinalityRequiredOne, OccurrencePolicy: "exactly-one", InputIDs: []string{"in-header"}, FieldDelimiter: "none", RecordDelimiter: "newline", EvidenceIDs: []string{"e-1"}},
				{ID: "segment-records", Order: 1, Cardinality: CardinalityRepeated, OccurrencePolicy: "unspecified", InputIDs: []string{"in-left", "in-right"}, FieldDelimiter: "space", RecordDelimiter: "newline", EvidenceIDs: []string{"e-1"}},
			}},
			}}},
		AcceptanceVectors: []InterfaceAcceptanceVector{{ID: "acceptance-1", SurfaceID: "if-cli", RawInput: &InterfaceAcceptanceRawInput{Transport: TransportStdin, GrammarID: "grammar-stdin", Value: "2\n1 3\n", FullyConsumed: true, Records: []InterfaceAcceptanceRecord{{SegmentID: "segment-header", RecordIndex: 0, Fields: []InterfaceAcceptanceField{{InputID: "in-header", Value: "2"}}}, {SegmentID: "segment-records", RecordIndex: 0, Fields: []InterfaceAcceptanceField{{InputID: "in-left", Value: "1"}, {InputID: "in-right", Value: "3"}}}}}, OutputBindings: []InterfaceAcceptanceOutput{{OutputID: "out-result", Value: "3"}}}},
	}
}

func TestStdinGrammarRejectsStructuralBypasses(t *testing.T) {
	for _, test := range []struct {
		name   string
		mutate func(*InterfaceSpecification)
	}{
		{"missing grammar", func(s *InterfaceSpecification) { s.Surfaces[0].Grammars = nil }},
		{"unbound grammar", func(s *InterfaceSpecification) { s.AcceptanceVectors[0].RawInput.GrammarID = "other" }},
		{"noncontiguous order", func(s *InterfaceSpecification) { s.Surfaces[0].Grammars[0].Segments[1].Order = 2 }},
		{"duplicate membership", func(s *InterfaceSpecification) { s.Surfaces[0].Grammars[0].Segments[1].InputIDs[1] = "in-left" }},
		{"omitted stdin input", func(s *InterfaceSpecification) { s.Surfaces[0].Grammars[0].Segments[1].InputIDs = []string{"in-left"} }},
		{"wrong delimiter type", func(s *InterfaceSpecification) { s.Surfaces[0].Grammars[0].Segments[1].FieldDelimiter = "invented" }},
		{"missing grammar evidence", func(s *InterfaceSpecification) { s.Surfaces[0].Grammars[0].EvidenceIDs = nil }},
	} {
		t.Run(test.name, func(t *testing.T) {
			spec := validStdinInventory()
			test.mutate(&spec)
			if validInterfaceSpecification(spec) {
				t.Fatal("invalid stdin grammar accepted")
			}
			if defect := interfaceSpecificationDefect(spec); strings.Contains(defect, "structurally invalid") {
				t.Fatalf("invalid stdin atom received fallback diagnostic: %s", defect)
			}
		})
	}
}

func TestRepeatedFieldPackingSeparatesRecordAndFieldCardinality(t *testing.T) {
	spec := validStdinInventory()
	surface := &spec.Surfaces[0]
	surface.Inputs = []InterfaceInput{{ID: "in-roots", Name: "root", Transport: TransportStdin, Position: -1, Cardinality: CardinalityVariadic, Domain: DomainInteger, MissingPolicy: PolicyUnspecified, MalformedPolicy: PolicyUnspecified, EvidenceIDs: []string{"e-1"}}}
	surface.Grammars[0].Segments = []InterfaceGrammarSegment{{ID: "segment-roots", Order: 0, Cardinality: CardinalityRequiredOne, OccurrencePolicy: "exactly-one", Packing: "single-record-repeated-field", InputIDs: []string{"in-roots"}, FieldDelimiter: "space", RecordDelimiter: "newline", Termination: "fixed", EvidenceIDs: []string{"e-1"}}}
	spec.AcceptanceVectors[0].RawInput.Value = "1 4 6\n"
	spec.AcceptanceVectors[0].RawInput.Records = []InterfaceAcceptanceRecord{{SegmentID: "segment-roots", RecordIndex: 0, Fields: []InterfaceAcceptanceField{{InputID: "in-roots", Value: "1"}, {InputID: "in-roots", Value: "4"}, {InputID: "in-roots", Value: "6"}}}}
	if !validInterfaceSpecification(spec) {
		t.Fatal("one required record containing a variadic logical field was rejected")
	}
}

func TestPersistedSemanticsRejectsMutatedAuthorityAndReferences(t *testing.T) {
	graph := validPlanningGraph()
	interfaceSpec := graph.Nodes[1].Interface
	interfaceSpec.DeferredSemantics = []InterfaceDeferredSemantic{{ID: "semantic-rule", Statement: "exact rule", EvidenceIDs: []string{"evidence-interface"}}}
	sources := InterfaceSemanticCatalog("n-interface", *interfaceSpec)
	var invariants []SemanticInvariant
	for id, source := range sources {
		invariants = append(invariants, SemanticInvariant{ID: "invariant-" + strings.ReplaceAll(id, "_", "-"), Statement: source.Text, SourceID: id})
	}
	semantic := Node{ID: "semantics-test", Kind: NodeReconcile, Phase: PhaseSemantics, State: NodeAccepted, Authority: AuthorityModel, Claim: ClaimBehavior, Subject: "semantics", RepositoryRevision: graph.RepositoryRevision, InputObligationIDs: []string{"o-intent", "o-interface"}, ProducedObligationIDs: []string{"o-semantics"}, Semantics: &ProgramSemanticsSpecification{Invariants: invariants}}
	graph.Nodes = append(graph.Nodes, semantic)
	graph.Obligations = append(graph.Obligations, Obligation{ID: "o-semantics", Claim: ClaimBehavior, Statement: "semantics", Authority: AuthorityModel, SourceNodeID: semantic.ID, State: ObligationActive})
	graph.Edges = append(graph.Edges, Edge{From: "n-intent", To: semantic.ID, Kind: EdgeGroundedIn}, Edge{From: "n-interface", To: semantic.ID, Kind: EdgeReconciles})
	graph.Dispositions = append(graph.Dispositions, Disposition{PhaseNodeID: semantic.ID, InputObligationID: "o-intent", Kind: DispositionReconciled, OutputObligationIDs: []string{"o-semantics"}, Evidence: "exact"}, Disposition{PhaseNodeID: semantic.ID, InputObligationID: "o-interface", Kind: DispositionReconciled, OutputObligationIDs: []string{"o-semantics"}, Evidence: "exact"})
	if err := graph.Validate(); err != nil {
		t.Fatalf("valid persisted semantics rejected: %v", err)
	}
	graph.Nodes[len(graph.Nodes)-1].Semantics.Invariants[0].Statement = "opposite"
	if err := graph.Validate(); err == nil {
		t.Fatal("mutated semantic authority accepted")
	}
}

func TestSemanticCatalogKeepsStatusesGrammarAndCollidingLocalIDs(t *testing.T) {
	spec := InterfaceSpecification{Surfaces: []InterfaceSurface{
		{ID: "if-a", Kind: "api", Inputs: []InterfaceInput{{ID: "in-id", Name: "first"}}, Statuses: []InterfaceStatus{{ID: "status-missing", Policy: "404"}}, Grammars: []InterfaceGrammar{{ID: "grammar-a", FinalTerminatorPolicy: "required"}}},
		{ID: "if-b", Kind: "api", Inputs: []InterfaceInput{{ID: "in-id", Name: "second"}}, Statuses: []InterfaceStatus{{ID: "status-missing", Policy: "200"}}},
	}}
	catalog := InterfaceSemanticCatalog("interface", spec)
	for _, id := range []string{"source-interface-if-a-input-in-id", "source-interface-if-b-input-in-id", "source-interface-if-a-status-status-missing", "source-interface-if-b-status-status-missing", "source-interface-if-a-grammar-grammar-a"} {
		if _, ok := catalog[id]; !ok {
			t.Fatalf("catalog omitted %q: %#v", id, catalog)
		}
	}
	if len(catalog) != 7 {
		t.Fatalf("catalog size=%d, want 7: %#v", len(catalog), catalog)
	}
}

func TestPlanningGraphRejectsSilentObligationLoss(t *testing.T) {
	graph := validPlanningGraph()
	graph.Dispositions = nil
	if err := graph.Validate(); err == nil || !strings.Contains(err.Error(), "silently drops") {
		t.Fatalf("silent loss error = %v", err)
	}
}

func TestPlanningGraphRejectsUngroundedAcceptedModelAuthority(t *testing.T) {
	graph := validPlanningGraph()
	graph.Edges = graph.Edges[1:]
	if err := graph.Validate(); err == nil || !strings.Contains(err.Error(), "no stronger grounding") {
		t.Fatalf("ungrounded model error = %v", err)
	}
}

func TestPlanningGraphRejectsAuthorityAmplificationAndForeignDispositionOutputs(t *testing.T) {
	graph := validPlanningGraph()
	graph.Obligations[1].Authority = AuthorityUser
	if err := graph.Validate(); err == nil || !strings.Contains(err.Error(), "amplifies") {
		t.Fatalf("authority amplification error = %v", err)
	}
	graph = validPlanningGraph()
	graph.Dispositions[0].OutputObligationIDs = []string{"o-intent"}
	if err := graph.Validate(); err == nil || !strings.Contains(err.Error(), "does not own") {
		t.Fatalf("foreign disposition output error = %v", err)
	}
}

func TestPlanningGraphRejectsModelRejectionOfRepositoryAuthority(t *testing.T) {
	graph := validPlanningGraph()
	graph.Nodes[0].Authority = AuthorityRepository
	graph.Obligations[0].Authority = AuthorityRepository
	graph.Nodes[1].Phase = PhaseSemantics
	graph.Nodes[1].Claim = ClaimEffect
	graph.Nodes[1].Interface = nil
	graph.Obligations[1].Claim = ClaimEffect
	graph.Nodes[1].State = NodeConflicting
	graph.Obligations[0].State = ObligationConflict
	graph.Dispositions[0].Kind = DispositionConflicting
	graph.Dispositions[0].OutputObligationIDs = nil
	if err := graph.Validate(); err == nil || !strings.Contains(err.Error(), "stronger repository") {
		t.Fatalf("repository authority rejection error = %v", err)
	}
}

func TestPlanningGraphRejectsGroundingFromUnacceptedAuthority(t *testing.T) {
	for _, state := range []NodeState{NodeProposed, NodeConflicting, NodeInvalidated} {
		graph := validPlanningGraph()
		graph.Nodes[0].State = state
		if state == NodeInvalidated {
			graph.Obligations[0].State = ObligationSuperseded
			graph.Obligations[0].SupersededByID = "o-interface"
		}
		if err := graph.Validate(); err == nil {
			t.Fatalf("grounding from %s node passed", state)
		}
	}
}

func TestPlanningGraphRetainsMultiRevisionCorrectionHistory(t *testing.T) {
	graph := Graph{SchemaVersion: GraphSchemaVersion, ID: "corrections", Revision: 3,
		RepositoryRevision: "repo", RequirementRevision: 1}
	profile, _ := ConservativePlanningProfile("fixture", "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa")
	graph.MaxPhaseNodes, graph.Profile = profile.PhaseNodeBudget, &profile
	for index, id := range []string{"a", "b", "c"} {
		state := NodeInvalidated
		obligationState := ObligationSuperseded
		successor := "o-" + string(rune('b'+index))
		if id == "c" {
			state, obligationState, successor = NodeAccepted, ObligationActive, ""
		}
		graph.Nodes = append(graph.Nodes, Node{ID: "n-" + id, Kind: NodeArtifact,
			Phase: PhaseSemantics, State: state, Authority: AuthorityCoordinator,
			Claim: ClaimBehavior, Subject: id, RepositoryRevision: "repo",
			ProducedObligationIDs: []string{"o-" + id}})
		graph.Obligations = append(graph.Obligations, Obligation{ID: "o-" + id,
			Claim: ClaimBehavior, Statement: id, Authority: AuthorityCoordinator,
			SourceNodeID: "n-" + id, State: obligationState, SupersededByID: successor})
	}
	graph.Edges = []Edge{{From: "n-a", To: "n-b", Kind: EdgeRefines},
		{From: "n-b", To: "n-c", Kind: EdgeRefines}}
	if err := graph.Validate(); err != nil {
		t.Fatalf("correction chain rejected: %v", err)
	}
}

func TestPlanningGraphRejectsCyclesAndIllegalAdjacency(t *testing.T) {
	graph := validPlanningGraph()
	graph.Edges = append(graph.Edges,
		Edge{From: "n-interface", To: "n-intent", Kind: EdgeRefines})
	if err := graph.Validate(); err == nil || !strings.Contains(err.Error(), "backward") {
		t.Fatalf("backward edge error = %v", err)
	}
	graph = validPlanningGraph()
	graph.Nodes[1].Phase = PhaseIntent
	graph.Nodes[1].Claim = ClaimIntent
	graph.Nodes[1].Interface = nil
	graph.Edges = append(graph.Edges,
		Edge{From: "n-interface", To: "n-intent", Kind: EdgeRefines})
	if err := graph.Validate(); err == nil || !strings.Contains(err.Error(), "cycle") {
		t.Fatalf("cycle error = %v", err)
	}
}

func TestPlanningCorrectionInvalidatesDescendantsOfSupersededObligation(t *testing.T) {
	graph := validPlanningGraph()
	graph.Obligations[0].State = ObligationSuperseded
	graph.Obligations[0].SupersededByID = "o-interface"
	if err := graph.Validate(); err == nil || !strings.Contains(err.Error(), "consumes inactive") {
		t.Fatalf("stale descendant error = %v", err)
	}
}

func TestPlanningExpansionIsContentAddressedAndBounded(t *testing.T) {
	graph := validPlanningGraph()
	graph.Expansions = []ExpansionRequest{
		{ID: "x1", Phase: PhaseKind("security"), Subject: "command input", FrontierRevision: 1,
			ProgressMeasure: 1, TriggerNodeID: "n-interface", State: ExpansionRequested},
	}
	if err := graph.Validate(); err == nil {
		t.Fatal("unknown expansion phase passed")
	}
	graph = validPlanningGraph()
	graph.Expansions = []ExpansionRequest{
		{ID: "x1", Phase: PhaseSemantics, Subject: "command input", FrontierRevision: 1,
			ProgressMeasure: 1, TriggerNodeID: "n-interface", State: ExpansionRequested},
		{ID: "x2", Phase: PhaseSemantics, Subject: "command input", FrontierRevision: 1,
			ProgressMeasure: 2, TriggerNodeID: "n-interface", State: ExpansionRequested},
	}
	if err := graph.Validate(); err == nil || !strings.Contains(err.Error(), "duplicated") {
		t.Fatalf("duplicate expansion error = %v", err)
	}
	graph = validPlanningGraph()
	graph.MaxPhaseNodes = 1
	graph.Profile.PhaseNodeBudget = 1
	if err := graph.Validate(); err == nil || !strings.Contains(err.Error(), "budget") {
		t.Fatalf("phase budget error = %v", err)
	}
}

func TestLivePlanningNodeCountExcludesTerminalRepairHistory(t *testing.T) {
	nodes := []Node{{State: NodeAccepted}, {State: NodeProposed}, {State: NodeInvalidated}, {State: NodeConflicting}}
	if got := livePlanningNodeCount(nodes); got != 2 {
		t.Fatalf("live node count=%d, want 2", got)
	}
}

func TestCanonicalGraphExpansionRoundTripRemainsValid(t *testing.T) {
	graph := validPlanningGraph()
	graph.Expansions = []ExpansionRequest{
		{ID: "z", Phase: PhaseSemantics, Subject: "state-z", FrontierRevision: 1,
			ProgressMeasure: 1, TriggerNodeID: "n-interface", State: ExpansionRequested},
		{ID: "a", Phase: PhaseArchitecture, Subject: "boundary-a", FrontierRevision: 1,
			ProgressMeasure: 2, TriggerNodeID: "n-interface", State: ExpansionRequested},
	}
	encoded, err := graph.CanonicalJSON()
	if err != nil {
		t.Fatal(err)
	}
	var replay Graph
	if err := json.Unmarshal(encoded, &replay); err != nil {
		t.Fatal(err)
	}
	if err := replay.Validate(); err != nil {
		t.Fatalf("canonical replay invalid: %v", err)
	}
}

func TestNextRequiredWorkBlocksOnScreeningAndReturnsExpansionSubject(t *testing.T) {
	body := "build it"
	graph, err := NewSeed(SeedInput{GraphID: "schedule", RepositoryRevision: "repo", RequirementRevision: 1,
		RequirementBody: body, RequirementSHA256: evidenceSHA(body)})
	if err != nil {
		t.Fatal(err)
	}
	phase, subject, ok := graph.NextRequiredWork()
	if !ok || phase != PhaseDepth || subject != "mandatory-risk-screening" {
		t.Fatalf("seed work = %q %q", phase, subject)
	}
	for index := range graph.Profile.Features {
		graph.Profile.Features[index].State = EvidenceAbsent
	}
	profile, err := BuildPlanningProfile(graph.Profile.Features)
	if err != nil {
		t.Fatal(err)
	}
	graph.Profile, graph.MaxPhaseNodes = &profile, profile.PhaseNodeBudget
	graph.Expansions = []ExpansionRequest{{ID: "x", Phase: PhaseInterface, Subject: "secondary protocol",
		FrontierRevision: 1, ProgressMeasure: 1, TriggerNodeID: "intent-1", State: ExpansionRequested}}
	phase, subject, ok = graph.NextRequiredWork()
	if !ok || phase != PhaseInterface || subject != "secondary protocol" {
		t.Fatalf("expansion work = %q %q", phase, subject)
	}
}

// TestALiteralIntroducedInProseIsGroundable pins the delimited-token grounding
// route. The closed-clause grammar requires evidence shaped "the literal is X"
// while the coordinator requires evidence to be a verbatim requirement quote;
// a requirement that introduces a literal in ordinary prose satisfies both
// only through this route. Rung 145 spent its whole interface retry budget on
// eight identical rejections of "/healthz" before it existed.
func TestALiteralIntroducedInProseIsGroundable(t *testing.T) {
	if !InterfaceLiteralGrounded("/healthz",
		"serving /healthz, which answers 200 and ok") {
		t.Error("a prose fragment containing the literal as a whole token did not ground it")
	}
	if !InterfaceLiteralGrounded("/readyz",
		"then /readyz while the dependency is still down") {
		t.Error("a second prose literal did not ground")
	}
	if InterfaceLiteralGrounded("/healthz", "/healthz") {
		t.Error("the bare literal with no context grounded itself")
	}
	if InterfaceLiteralGrounded("/healthz", "must not serve /healthz today") {
		t.Error("a negated occurrence granted authority")
	}
	if InterfaceLiteralGrounded("/healthz", "serving /healthz2 instead") {
		t.Error("a longer token grounded its prefix")
	}
	if InterfaceLiteralGrounded("/healthz", "pre/healthz suffixed") {
		t.Error("an embedded occurrence grounded")
	}
	if InterfaceLiteralGrounded("/healthz",
		"serving /healthz then /healthz again") {
		t.Error("an ambiguous double occurrence grounded")
	}
	if InterfaceLiteralGrounded("-", "a line holding a - character") {
		t.Error("a one-character literal bypassed the counted-punctuation grammar")
	}
	if !InterfaceLiteralGrounded("/healthz", `the literal is "/healthz"`) {
		t.Error("the closed-clause route regressed")
	}
}

// The audit is the structural answer to rung 150's one-trap-per-run ascent:
// every completeness obligation must be provably dischargeable host-side
// before a provider turn is spent discovering emptiness experimentally.
func TestSemanticObligationInfeasibilitiesNamesTheStarvedObligation(t *testing.T) {
	catalog := map[string]SemanticSource{
		"source-test-result": {ID: "source-test-result", Role: "internal-value", InterfaceNodeID: "if-inventory", SurfaceID: "if-httpapi-test"},
		"source-output":      {ID: "source-output", Role: "output", InterfaceNodeID: "if-inventory", SurfaceID: "if-httpapi-test"},
	}
	starved := SemanticObligationInfeasibilities(catalog)
	if len(starved) != 1 || !strings.Contains(starved[0], "source-test-result") || !strings.Contains(starved[0], "no legal composition") {
		t.Fatalf("the starved state-flow obligation was not named: %#v", starved)
	}
	// The exact r9 shape: same catalog plus one deferred fact on ANOTHER
	// surface of the same node. Under the same-node escalation this is
	// feasible and the audit must agree.
	catalog["source-command-drive"] = SemanticSource{ID: "source-command-drive", Role: "deferred", InterfaceNodeID: "if-inventory", SurfaceID: "if-command"}
	if starved := SemanticObligationInfeasibilities(catalog); len(starved) != 0 {
		t.Fatalf("the same-node escalation is legal but the audit refuses it: %#v", starved)
	}
}

func TestSemanticObligationInfeasibilitiesCoverAcceptanceAndDeferred(t *testing.T) {
	catalog := map[string]SemanticSource{
		"source-acceptance": {ID: "source-acceptance", Role: "acceptance", InterfaceNodeID: "if-cli", SurfaceID: "cli"},
	}
	starved := SemanticObligationInfeasibilities(catalog)
	if len(starved) != 1 || !strings.Contains(starved[0], "source-acceptance") {
		t.Fatalf("the empty acceptance related list was not named: %#v", starved)
	}
	deferredOnly := map[string]SemanticSource{
		"source-rule": {ID: "source-rule", Role: "deferred", InterfaceNodeID: "if-cli", SurfaceID: "cli"},
	}
	starved = SemanticObligationInfeasibilities(deferredOnly)
	if len(starved) != 1 || !strings.Contains(starved[0], "source-rule") {
		t.Fatalf("the uncitable deferred subject was not named: %#v", starved)
	}
	deferredOnly["source-argv"] = SemanticSource{ID: "source-argv", Role: "input", InterfaceNodeID: "if-cli", SurfaceID: "cli"}
	if starved := SemanticObligationInfeasibilities(deferredOnly); len(starved) != 0 {
		t.Fatalf("an input admits supported-operators and state-flow citations: %#v", starved)
	}
}

// The audit must be exactly as permissive as the composition rules it
// mirrors: for every surface archetype it calls feasible, a witness citation
// must exist that stateFlowDirectSourcesSatisfied accepts, and for every one
// it calls infeasible, every candidate citation must be refused. An audit
// stricter than the validator refuses satisfiable catalogs, which is the
// original defect one layer up.
func TestSemanticObligationAuditAgreesWithTheStateFlowRule(t *testing.T) {
	for archetype := 0; archetype < 8; archetype++ {
		hasInput, hasOwnDeferred, hasNodeDeferred := archetype&1 != 0, archetype&2 != 0, archetype&4 != 0
		subject := SemanticSource{ID: "source-value", Role: "internal-value", InterfaceNodeID: "if-node", SurfaceID: "surface-a"}
		catalog := map[string]SemanticSource{subject.ID: subject}
		var candidates []string
		if hasInput {
			catalog["source-input"] = SemanticSource{ID: "source-input", Role: "input", InterfaceNodeID: "if-node", SurfaceID: "surface-a"}
			candidates = append(candidates, "source-input")
		}
		if hasOwnDeferred {
			catalog["source-own"] = SemanticSource{ID: "source-own", Role: "deferred", InterfaceNodeID: "if-node", SurfaceID: "surface-a"}
			candidates = append(candidates, "source-own")
		}
		if hasNodeDeferred {
			catalog["source-far"] = SemanticSource{ID: "source-far", Role: "deferred", InterfaceNodeID: "if-node", SurfaceID: "surface-b"}
			candidates = append(candidates, "source-far")
		}
		starved := SemanticObligationInfeasibilities(catalog)
		stateFlowStarved := false
		for _, message := range starved {
			stateFlowStarved = stateFlowStarved || strings.Contains(message, "source-value")
		}
		witness := false
		for _, candidate := range candidates {
			witness = witness || stateFlowDirectSourcesSatisfied(subject, []string{candidate}, catalog)
		}
		if stateFlowStarved == witness {
			t.Fatalf("archetype input=%t own=%t node=%t: audit starved=%t but witness exists=%t; the audit and the rule disagree",
				hasInput, hasOwnDeferred, hasNodeDeferred, stateFlowStarved, witness)
		}
	}
}

// Rung 100 r16 resumes (2026-08-29): the hostile reviewer demanded the
// pipeline stage identities be connected, the model cited the upstream
// surface's internal-value from the downstream stage's state-flow, and the
// same-surface rule refused the only encoding the schema offers — six
// attempts died between the contract and the validator. The fourth rung
// admits additional cross-surface internal-value/output citations on the
// same interface node while the local anchors stay mandatory.
func TestStateFlowAcceptsTypedPipelineDataflowCitations(t *testing.T) {
	catalog := map[string]SemanticSource{
		"source-checker-value": {Role: "internal-value", InterfaceNodeID: "if-inventory", SurfaceID: "if-checker"},
		"source-checker-input": {Role: "input", InterfaceNodeID: "if-inventory", SurfaceID: "if-checker"},
		"source-checker-rule":  {Role: "deferred", InterfaceNodeID: "if-inventory", SurfaceID: "if-checker"},
		"source-parser-value":  {Role: "internal-value", InterfaceNodeID: "if-inventory", SurfaceID: "if-parser"},
		"source-parser-output": {Role: "output", InterfaceNodeID: "if-inventory", SurfaceID: "if-parser"},
		"source-parser-input":  {Role: "input", InterfaceNodeID: "if-inventory", SurfaceID: "if-parser"},
		"source-parser-rule":   {Role: "deferred", InterfaceNodeID: "if-inventory", SurfaceID: "if-parser"},
		"source-foreign-value": {Role: "internal-value", InterfaceNodeID: "if-other", SurfaceID: "if-parser"},
	}
	subject := catalog["source-checker-value"]
	if !stateFlowDirectSourcesSatisfied(subject, []string{"source-checker-input", "source-parser-value"}, catalog) {
		t.Fatal("upstream internal-value citation alongside the local input anchor was refused")
	}
	if !stateFlowDirectSourcesSatisfied(subject, []string{"source-checker-input", "source-parser-output"}, catalog) {
		t.Fatal("upstream output citation alongside the local input anchor was refused")
	}
	if stateFlowDirectSourcesSatisfied(subject, []string{"source-parser-value"}, catalog) {
		t.Fatal("the local input anchor must stay mandatory")
	}
	if stateFlowDirectSourcesSatisfied(subject, []string{"source-checker-input", "source-parser-input"}, catalog) {
		t.Fatal("a foreign input crossed the surface boundary")
	}
	if stateFlowDirectSourcesSatisfied(subject, []string{"source-checker-input", "source-parser-rule"}, catalog) {
		t.Fatal("a foreign deferred fact crossed the surface boundary while local sources exist")
	}
	if stateFlowDirectSourcesSatisfied(subject, []string{"source-checker-input", "source-foreign-value"}, catalog) {
		t.Fatal("an internal-value from another interface node crossed the boundary")
	}
}

// ArchitectureQuotientEdges is the single authority the derivation, the
// architecture validator, and the behavior validator all read; it had zero
// direct coverage in this package (2026-08-29 coverage audit) despite being
// the campaign's most load-bearing shared function. These cases pin its three
// rules independently of any caller.
func TestArchitectureQuotientEdgesAuthority(t *testing.T) {
	catalog := map[string]SemanticSource{
		"source-lexer-value":   {Role: "internal-value", InterfaceNodeID: "if-node", SurfaceID: "if-lexer"},
		"source-lexer-output":  {Role: "output", InterfaceNodeID: "if-node", SurfaceID: "if-lexer"},
		"source-parser-value":  {Role: "internal-value", InterfaceNodeID: "if-node", SurfaceID: "if-parser"},
		"source-parser-input":  {Role: "input", InterfaceNodeID: "if-node", SurfaceID: "if-parser"},
		"source-parser-rule":   {Role: "deferred", InterfaceNodeID: "if-node", SurfaceID: "if-parser"},
		"source-command-value": {Role: "internal-value", InterfaceNodeID: "if-node", SurfaceID: "if-command"},
	}
	relations := map[string]SemanticRelation{
		"relation-lexer-result":  {ID: "relation-lexer-result", Kind: "state-flow", SubjectSourceID: "source-lexer-value"},
		"relation-lexer-output":  {ID: "relation-lexer-output", Kind: "output-binding", SubjectSourceID: "source-lexer-output", RelationIDs: []string{"relation-lexer-result"}},
		"relation-parser-rule":   {ID: "relation-parser-rule", Kind: "constraint", SubjectSourceID: "source-parser-rule"},
		"relation-parser-result": {ID: "relation-parser-result", Kind: "state-flow", SubjectSourceID: "source-parser-value", SourceIDs: []string{"source-parser-input", "source-lexer-value"}, RelationIDs: []string{"relation-parser-rule"}},
	}
	component := map[string]string{
		"relation-lexer-result":  "component-lexer",
		"relation-lexer-output":  "component-lexer-out",
		"relation-parser-rule":   "component-parser",
		"relation-parser-result": "component-parser",
	}
	edges, err := ArchitectureQuotientEdges(catalog, relations, component)
	if err != nil {
		t.Fatalf("honest per-surface partition refused: %v", err)
	}
	for _, want := range []string{
		"component-lexer\x00component-lexer-out",  // same-surface cross-class RelationIDs edge
		"component-lexer\x00component-parser",     // citation dataflow: owner state-flow -> citer
		"component-lexer-out\x00component-parser", // output-binding hop joins the executed path
	} {
		if !edges[want] {
			t.Fatalf("expected edge %q missing: %v", want, edges)
		}
	}
	if len(edges) != 3 {
		t.Fatalf("edges = %v, want exactly the three derived", edges)
	}

	// Same-surface same-class split is a cut violation, not an edge.
	component["relation-parser-rule"] = "component-parser-rules"
	if _, err := ArchitectureQuotientEdges(catalog, relations, component); err == nil {
		t.Fatal("a same-surface same-class split must be refused")
	}
	component["relation-parser-rule"] = "component-parser"

	// A cross-surface same-class dependency is a permitted cut: no edge, no
	// violation.
	relations["relation-parser-result"] = SemanticRelation{ID: "relation-parser-result", Kind: "state-flow", SubjectSourceID: "source-parser-value", SourceIDs: []string{"source-parser-input"}, RelationIDs: []string{"relation-lexer-result"}}
	edges, err = ArchitectureQuotientEdges(catalog, relations, component)
	if err != nil {
		t.Fatalf("cross-surface same-class dependency must be a silent cut: %v", err)
	}
	if edges["component-lexer\x00component-parser"] {
		t.Fatalf("a cut must not become a runtime edge: %v", edges)
	}
}

// UnresolvedPolicyIdentity is shared by the typed validator and the
// coordinator's normalizer; its contract is field-scoped identity for "other"
// and the strict pair for every closed kind.
func TestUnresolvedPolicyIdentityContract(t *testing.T) {
	if UnresolvedPolicyIdentity("if-x", "other", "Arity") == UnresolvedPolicyIdentity("if-x", "other", "recursion") {
		t.Fatal("distinct other fields must have distinct identities")
	}
	if UnresolvedPolicyIdentity("if-x", "other", " arity ") != UnresolvedPolicyIdentity("if-x", "other", "ARITY") {
		t.Fatal("field comparison must be case- and space-insensitive")
	}
	if UnresolvedPolicyIdentity("if-x", "missing", "a") != UnresolvedPolicyIdentity("if-x", "missing", "b") {
		t.Fatal("closed kinds must keep the strict scope/kind pair")
	}
}
