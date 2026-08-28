package coordinator

import (
	"encoding/json"
	"reflect"
	"slices"
	"strings"
	"testing"

	"codeflux.dev/codeflux/internal/planning"
	"codeflux.dev/codeflux/internal/repair"
)

func TestExecutionPhaseContractLeavesShapeToModelAndAuthorityToHost(t *testing.T) {
	schema := executionPhaseSchema()
	if !json.Valid(schema.Schema) {
		t.Fatalf("execution phase schema is invalid JSON: %s", schema.Schema)
	}
	if strings.Contains(string(schema.Schema), `"uniqueItems"`) {
		t.Fatal("Codex structured outputs reject uniqueItems; NumericContract validation owns operator uniqueness")
	}
	instruction := executionPhaseInstruction()
	for _, required := range []string{"LLM chooses the implementation shape", "host authenticates authority", "Do not collapse an explicitly multi-package program into main.go", "startup schema migrations", "Assign every supplied active obligation", "Return every supplied implementation choice exactly once", "Do not return verification IDs, tools, routes"} {
		if !strings.Contains(instruction, required) {
			t.Fatalf("execution contract omitted %q: %s", required, instruction)
		}
	}
	if _, err := decodeExecutionPhaseAnswer(`{"units":[],"implementation_choices":[],"extra":true}`); err == nil {
		t.Fatal("execution decoder accepted unknown or unbounded shape")
	}
}

func TestImplementationChoiceOwnershipFallsBackToExactCoupledRecord(t *testing.T) {
	interfaceNodeID := "if-node"
	spec := planning.InterfaceSpecification{ID: "if-spec", Surfaces: []planning.InterfaceSurface{{
		ID: "if-cli", Kind: "cli", Inputs: []planning.InterfaceInput{{ID: "in-marker", Name: "marker", Transport: planning.TransportStdin, Cardinality: planning.CardinalityRequiredOne, Domain: "opaque-string"}},
	}}}
	catalog := planning.InterfaceSemanticCatalog(interfaceNodeID, spec)
	inputSource := ""
	for id, source := range catalog {
		if source.OriginalID == "in-marker" {
			inputSource = id
		}
	}
	if inputSource == "" {
		t.Fatal("fixture did not compile its input source")
	}
	relationID := "relation-marker-record"
	semanticSpec := &planning.ProgramSemanticsSpecification{Relations: []planning.SemanticRelation{{
		ID: relationID, Kind: "coupled-record", SubjectSourceID: inputSource, SourceIDs: []string{inputSource},
	}}}
	behaviorSpec := &planning.BehaviorSpecification{Units: []planning.BehaviorUnit{{
		ID: "behavior-marker", SemanticRelationIDs: []string{relationID},
	}}}
	graph := planning.Graph{Nodes: []planning.Node{
		{ID: interfaceNodeID, State: planning.NodeAccepted, Interface: &spec},
		{ID: "semantics", State: planning.NodeAccepted, Semantics: semanticSpec},
		{ID: "behavior", State: planning.NodeAccepted, Behavior: behaviorSpec},
	}}
	units, relations, sources := implementationChoiceOwnership(graph, planning.InterfaceUnresolved{ID: "unresolved-marker-missing", ScopeID: "in-marker", PolicyKind: "missing"})
	if !slices.Equal(units, []string{"behavior-marker"}) || !slices.Equal(relations, []string{relationID}) || !slices.Equal(sources, []string{inputSource}) {
		t.Fatalf("leaf-local choice did not retain its exact source→relation→unit closure: units=%v relations=%v sources=%v", units, relations, sources)
	}
}

func TestDomainChoiceOwnershipDoesNotInvalidateOutputAtom(t *testing.T) {
	interfaceNodeID := "interface-rpn"
	spec := planning.InterfaceSpecification{Surfaces: []planning.InterfaceSurface{{ID: "if-rpn", Kind: "cli",
		Inputs:     []planning.InterfaceInput{{ID: "in-expression", Transport: planning.TransportArgv, Cardinality: planning.CardinalityVariadic}},
		Outputs:    []planning.InterfaceOutput{{ID: "out-result", Channel: "stdout", Domain: planning.DomainInteger}},
		Unresolved: []planning.InterfaceUnresolved{{ID: "unresolved-division-by-zero", ScopeID: "in-expression", PolicyKind: "division-by-zero", Class: planning.ResolutionImplementationChoice, Field: "zero divisor", Constraint: "preserve acceptance"}},
	}}}
	catalog := planning.InterfaceSemanticCatalog(interfaceNodeID, spec)
	inputID, outputID := "", ""
	for id, source := range catalog {
		if source.OriginalID == "in-expression" {
			inputID = id
		}
		if source.OriginalID == "out-result" {
			outputID = id
		}
	}
	graph := planning.Graph{Nodes: []planning.Node{
		{ID: interfaceNodeID, State: planning.NodeAccepted, Interface: &spec},
		{ID: "semantics", State: planning.NodeAccepted, Semantics: &planning.ProgramSemanticsSpecification{Relations: []planning.SemanticRelation{
			{ID: "relation-rpn", Kind: "constraint", SubjectSourceID: inputID, SourceIDs: []string{inputID}},
			{ID: "relation-state", Kind: "state-flow", SubjectSourceID: outputID, SourceIDs: []string{inputID}},
			{ID: "relation-output", Kind: "output-binding", SubjectSourceID: outputID, RelationIDs: []string{"relation-state"}},
			{ID: "relation-acceptance", Kind: "acceptance-oracle", SubjectSourceID: outputID, RelationIDs: []string{"relation-output"}},
		}}},
		{ID: "behavior", State: planning.NodeAccepted, Behavior: &planning.BehaviorSpecification{Units: []planning.BehaviorUnit{
			{ID: "unit-domain", SemanticRelationIDs: []string{"relation-rpn", "relation-state"}},
			{ID: "unit-output", SemanticRelationIDs: []string{"relation-output"}},
		}}},
	}}
	choice := spec.Surfaces[0].Unresolved[0]
	units, relations, _ := implementationChoiceOwnership(graph, choice)
	if !slices.Equal(units, []string{"unit-domain"}) || slices.Contains(relations, "relation-output") || slices.Contains(relations, "relation-acceptance") {
		t.Fatalf("domain choice closure is wider than its semantic owner: units=%v relations=%v", units, relations)
	}
}

func TestImplementationChoiceDecisionsAreFieldOrthogonal(t *testing.T) {
	tests := []struct {
		name     string
		kind     string
		decision string
		wantErr  bool
	}{
		{"overflow owns only overflow policy", "arithmetic-overflow", "reject arithmetic overflow", false},
		{"overflow cannot own stderr", "arithmetic-overflow", "reject overflow on stderr", true},
		{"division by zero cannot own status", "division-by-zero", "reject division by zero and exit nonzero", true},
		{"division by zero cannot hide channel and status in prose", "division-by-zero", "reject division by zero, report an error, and terminate unsuccessfully", true},
		{"missing cannot own channel", "missing", "reject missing input with a diagnostic on stderr", true},
		{"missing cannot hide channel and status in prose", "missing", "reject missing input, report an error, and terminate unsuccessfully", true},
		{"malformed cannot restate numeric domain", "malformed", "reject tokens outside signed 64-bit integer syntax", true},
		{"error channel owns channels", "error-channel", "write diagnostics to stderr and no result to stdout", false},
		{"error channel cannot own status", "error-channel", "write stderr and exit nonzero", true},
		{"exit status owns status", "exit-status", "exit nonzero on rejection and zero on success", false},
		{"exit status cannot own channel", "exit-status", "exit nonzero after writing stderr", true},
		{"terminator owns output formatting", "output-terminator", "terminate stdout with one newline", false},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			err := validateChoiceDecisionOrthogonality(planning.InterfaceUnresolved{
				ID: "unresolved-" + testCase.kind, PolicyKind: testCase.kind, Field: testCase.kind,
			}, testCase.decision)
			if (err != nil) != testCase.wantErr {
				t.Fatalf("validateChoiceDecisionOrthogonality() error=%v, wantErr=%v", err, testCase.wantErr)
			}
		})
	}
}

func modelBehaviorFrontier(t *testing.T) planning.Graph {
	t.Helper()
	requirement := "read a header on the first line and then one record per line as an integer and a name separated by a space; print only the result on one line\n\n<<<ACCEPTANCE\nstdin: 2\\n7 a\\n8 b\\n\nexpected:\n15\n>>>"
	seed, err := planning.NewSeed(planning.SeedInput{GraphID: "execution-model-test", RepositoryRevision: "repo", RequirementRevision: 1, RequirementBody: requirement, RequirementSHA256: textSHA(requirement)})
	if err != nil {
		t.Fatal(err)
	}
	updates := append([]planning.FeatureEvidence(nil), seed.Profile.Features...)
	for index := range updates {
		updates[index].State, updates[index].Screened, updates[index].Confidence = planning.EvidenceAbsent, true, 100
		updates[index].Evidence, updates[index].ContentSHA256, updates[index].RuleVersion = "test screening establishes absence", textSHA("test screening establishes absence"), "test-v1"
	}
	frontier, err := planning.ApplyTrustedScreenings(seed, updates)
	if err != nil {
		t.Fatal(err)
	}
	answer := interfacePhaseAnswer{
		Evidence: "read a header on the first line",
		Interfaces: []interfaceAnswer{{
			ID: "if-cli", Kind: "cli",
			Inputs: []interfaceInputAnswer{
				{ID: "in-header", Name: "header", Transport: "stdin", Position: -1, Key: "first line", Cardinality: "required-one", Domain: "integer", MissingPolicy: "unspecified", MalformedPolicy: "unspecified", Evidence: []string{"a header on the first line"}},
				{ID: "in-number", Name: "number", Transport: "stdin", Position: -1, Key: "record field 1", Cardinality: "repeated", Domain: "integer", MissingPolicy: "unspecified", MalformedPolicy: "unspecified", Evidence: []string{"integer and a name separated by a space"}},
				{ID: "in-name", Name: "name", Transport: "stdin", Position: -1, Key: "record field 2", Cardinality: "repeated", Domain: "opaque-string", MissingPolicy: "unspecified", MalformedPolicy: "unspecified", Evidence: []string{"integer and a name separated by a space"}},
			},
			Outputs: []interfaceOutputAnswer{{ID: "out-result", Channel: "stdout", Domain: "integer", Cardinality: "required-one", Framing: "one line", Condition: "success", AdditionalOutputPolicy: "rejected", TerminatorPolicy: "unspecified", Evidence: []string{"print only the result on one line"}}},
			Grammars: []interfaceGrammarAnswer{{
				ID: "grammar-stdin", Transport: "stdin", Framing: "ordered-records", FinalTerminatorPolicy: "unspecified", Evidence: []string{"first line and then one record per line"},
				Segments: []interfaceGrammarSegmentAnswer{
					{ID: "segment-header", Order: 0, Cardinality: "required-one", OccurrencePolicy: "exactly-one", InputIDs: []string{"in-header"}, FieldDelimiter: "none", RecordDelimiter: "line", Evidence: []string{"header on the first line"}},
					{ID: "segment-records", Order: 1, Cardinality: "repeated", OccurrencePolicy: "unspecified", InputIDs: []string{"in-number", "in-name"}, FieldDelimiter: "space", RecordDelimiter: "line", Evidence: []string{"one record per line as an integer and a name separated by a space"}},
				},
			}},
		}},
	}
	answer = normalizeInterfaceUncertainty(requirement, answer)
	frontier, err = applyInterfacePhaseAnswer(frontier, answer)
	if err != nil {
		t.Fatal(err)
	}
	catalog := planning.InterfaceSemanticCatalog("if-inventory", *frontier.Nodes[len(frontier.Nodes)-1].Interface)
	segmentID, acceptanceID, outputID := "", "", ""
	inputIDs := []string{}
	for id, source := range catalog {
		switch source.Role {
		case "segment":
			if len(source.RelatedIDs) > 1 {
				segmentID = id
			}
		case "acceptance":
			acceptanceID = id
		case "output":
			outputID = id
		case "input":
			inputIDs = append(inputIDs, id)
		}
	}
	slices.Sort(inputIDs)
	segment := catalog[segmentID]
	relations := []semanticRelationAnswer{
		{ID: "relation-record-fields", Kind: "coupled-record", SubjectSourceID: segmentID, SourceIDs: append([]string(nil), segment.RelatedIDs...)},
		{ID: "relation-output", Kind: "state-flow", SubjectSourceID: outputID, SourceIDs: inputIDs},
		{ID: "relation-output-binding", Kind: "output-binding", SubjectSourceID: outputID, RelationIDs: []string{"relation-output"}},
		{ID: "relation-acceptance-output", Kind: "acceptance-oracle", SubjectSourceID: acceptanceID, SourceIDs: []string{outputID}, RelationIDs: []string{"relation-output-binding"}},
	}
	frontier, err = applySemanticsPhaseAnswer(frontier, semanticsPhaseAnswer{Relations: relations})
	if err != nil {
		t.Fatal(err)
	}
	frontier, err = applyArchitecturePhaseAnswer(frontier, architecturePhaseAnswer{Components: []architectureComponentAnswer{{ID: "component-program", SemanticRelationIDs: []string{"relation-output", "relation-output-binding", "relation-record-fields"}}}})
	if err != nil {
		t.Fatal(err)
	}
	frontier, err = applyDeterministicBehaviorPhase(frontier)
	if err != nil {
		t.Fatal(err)
	}
	return frontier
}

func modelExecutionFrontier(t *testing.T) planning.Graph {
	t.Helper()
	frontier := modelBehaviorFrontier(t)
	var err error
	frontier, err = applyDeterministicVerificationPhase(frontier)
	if err != nil {
		t.Fatal(err)
	}
	acceptanceCandidate, propertyCandidate, err := planningVerificationCandidateIDs(frontier)
	if err != nil {
		t.Fatal(err)
	}
	frontier, err = planning.PromoteVerification(frontier, planning.TrustedEvidence{ID: "exact-acceptance", SHA256: strings.Repeat("a", 64), OracleClass: planning.OracleAcceptance, RuleID: "promote-exact-acceptance", RuleVersion: "v1", SourceNodeID: acceptanceCandidate})
	if err != nil {
		t.Fatal(err)
	}
	frontier, err = planning.PromoteVerification(frontier, planning.TrustedEvidence{ID: "hostile-review", SHA256: strings.Repeat("b", 64), OracleClass: planning.OracleIndependentReview, RuleID: "promote-independent-review", RuleVersion: "v1", SourceNodeID: propertyCandidate})
	if err != nil {
		t.Fatal(err)
	}
	return frontier
}

func validModelExecutionAnswer(t *testing.T, frontier planning.Graph) executionPhaseAnswer {
	t.Helper()
	obligations := []string{}
	for _, obligation := range frontier.Obligations {
		if obligation.State == planning.ObligationActive {
			obligations = append(obligations, obligation.ID)
		}
	}
	slices.Sort(obligations)
	if len(obligations) < 2 {
		t.Fatalf("fixture has %d active obligations, want at least two", len(obligations))
	}
	behaviorUnitIDs := []string{}
	for _, node := range frontier.Nodes {
		if node.State != planning.NodeAccepted || node.Behavior == nil {
			continue
		}
		for _, unit := range node.Behavior.Units {
			behaviorUnitIDs = append(behaviorUnitIDs, unit.ID)
		}
	}
	slices.Sort(behaviorUnitIDs)
	answer := executionPhaseAnswer{Units: []executionUnitAnswer{
		{ID: "unit-schema", Path: "internal/store/schema.sql", Role: planning.FileMigration},
		{ID: "unit-domain", Path: "internal/domain/model.go", Role: planning.FileProductionSource, ObligationIDs: []string{obligations[0]}},
		{ID: "unit-store", Path: "internal/store/sqlite.go", Role: planning.FileProductionSource, ObligationIDs: append([]string(nil), obligations[1:]...), BehaviorUnitIDs: behaviorUnitIDs, DependencyUnitIDs: []string{"unit-schema", "unit-domain"}},
		{ID: "unit-integration-test", Path: "internal/store/sqlite_test.go", Role: planning.FileTestSource, DependencyUnitIDs: []string{"unit-schema", "unit-domain", "unit-store"}, RequiredTests: []string{"exercise exact acceptance and rejected malformed input against the composed units"}},
	}}
	for _, node := range frontier.Nodes {
		if node.State != planning.NodeAccepted || node.Interface == nil {
			continue
		}
		for _, surface := range node.Interface.Surfaces {
			for _, choice := range surface.Unresolved {
				if choice.Class == planning.ResolutionImplementationChoice {
					selected := executionChoiceAnswer{UnresolvedID: choice.ID, Decision: "implement the bounded policy without contradicting the accepted interface", ProductionUnitID: "unit-domain", TestUnitID: "unit-integration-test", Provenance: planning.ClaimImplementationChoice}
					if choice.PolicyKind == "range" && slices.ContainsFunc(surface.Inputs, func(input planning.InterfaceInput) bool { return input.Domain == planning.DomainInteger }) {
						selected.NumericContract = &planning.NumericContract{ID: "numeric-" + choice.ID, Domain: planning.NumericSignedInteger, Bits: 64, Overflow: planning.NumericOverflowReject, DivisionRounding: planning.NumericDivisionTowardZero, Operators: []string{"parse"}}
					}
					answer.ImplementationChoices = append(answer.ImplementationChoices, selected)
				}
			}
		}
	}
	return answer
}

func TestModelExecutionDecomposesMultiplePackagesAndBindsHostAuthority(t *testing.T) {
	frontier := modelExecutionFrontier(t)
	projection, err := executionPlanningProjection(frontier)
	if err != nil {
		t.Fatal(err)
	}
	for _, required := range []string{"active_obligations", "implementation_choices", "accepted_architecture", "accepted_verification_nodes"} {
		if !strings.Contains(string(projection), required) {
			t.Fatalf("execution projection omitted %q: %s", required, projection)
		}
	}
	ladder := []string{"r1", "r2", "r3", "r4", "r5", "r6"}
	proposed, err := applyModelExecutionPhase(frontier, validModelExecutionAnswer(t, frontier), ladder, false)
	if err != nil {
		t.Fatal(err)
	}
	plan, err := planning.Compile(proposed, planning.CompileOptions{RepositoryRevision: frontier.RepositoryRevision, AvailableTools: []string{"apply-patch"}, RouteRanks: map[string]uint8{"r1": 1, "r2": 2, "r3": 3, "r4": 4, "r5": 5, "r6": 6}, RoutePolicyID: "test", MinimumRouteFloor: ladder[int(frontier.Profile.RouteRiskFloor)-1]})
	if err != nil {
		t.Fatal(err)
	}
	paths := []string{}
	for _, unit := range plan.Units {
		paths = append(paths, unit.Path)
	}
	for _, want := range []string{"internal/store/schema.sql", "internal/domain/model.go", "internal/store/sqlite.go", "internal/store/sqlite_test.go"} {
		if !slices.Contains(paths, want) {
			t.Fatalf("compiled execution paths %v omit %q", paths, want)
		}
	}
	if len(proposed.InterfaceResolutions) == 0 {
		t.Fatal("model-selected interface choices were not host-bound")
	}
	surfaces := canonicalPlanningRepairSurfaces(proposed)
	for _, unitID := range []string{"unit-schema", "unit-domain", "unit-store", "unit-integration-test"} {
		if !slices.ContainsFunc(surfaces, func(surface repair.Surface) bool {
			return surface.Kind == repair.SurfaceFile && surface.Name == unitID && strings.HasPrefix(surface.Parent, "invariant:execution-")
		}) {
			t.Fatalf("execution unit %q has no canonical file repair surface: %+v", unitID, surfaces)
		}
	}
}

func TestExecutionRepairPromptUsesCompactCompletePhaseAnswer(t *testing.T) {
	frontier := modelExecutionFrontier(t)
	proposed, err := applyModelExecutionPhase(frontier, validModelExecutionAnswer(t, frontier), []string{"r1", "r2", "r3", "r4", "r5", "r6"}, false)
	if err != nil {
		t.Fatal(err)
	}
	projection, err := executionRepairPromptCandidate(proposed)
	if err != nil {
		t.Fatal(err)
	}
	var retained executionPhaseAnswer
	if err := json.Unmarshal(projection, &retained); err != nil {
		t.Fatal(err)
	}
	if len(retained.Units) != 4 || len(retained.ImplementationChoices) != len(proposed.InterfaceResolutions) {
		t.Fatalf("compact execution candidate units/choices = %d/%d, want 4/%d: %s", len(retained.Units), len(retained.ImplementationChoices), len(proposed.InterfaceResolutions), projection)
	}
	if !slices.Contains(retained.Units[2].BehaviorUnitIDs, "behavior-unit-component-program") {
		t.Fatalf("compact execution candidate lost behavior ownership: %#v", retained.Units)
	}
	if strings.Contains(string(projection), `"Nodes"`) || strings.Contains(string(projection), `"Obligations"`) {
		t.Fatalf("execution repair candidate duplicated the planning graph: %s", projection)
	}
}

func TestModelExecutionKeepsGeneratedNumericCasesOutOfPromptProse(t *testing.T) {
	frontier := modelExecutionFrontier(t)
	answer := validModelExecutionAnswer(t, frontier)
	if len(answer.ImplementationChoices) == 0 {
		t.Fatal("fixture has no implementation choice for numeric contract")
	}
	answer.ImplementationChoices[0].NumericContract = &planning.NumericContract{
		ID: "numeric-rpn", Domain: planning.NumericSignedInteger, Bits: 64,
		Overflow: planning.NumericOverflowReject, DivisionRounding: planning.NumericDivisionTowardZero,
		Operators: []string{"parse", "+", "-", "*", "/"},
	}
	proposed, err := applyModelExecutionPhase(frontier, answer, []string{"r1", "r2", "r3", "r4", "r5", "r6"}, false)
	if err != nil {
		t.Fatal(err)
	}
	var required []string
	for _, node := range proposed.Nodes {
		if node.State == planning.NodeAccepted && node.Execution != nil && node.Execution.Role == planning.FileTestSource {
			required = append(required, node.Execution.RequiredTests...)
		}
	}
	for _, forbidden := range []string{
		"9223372036854775807 + 1 must be rejected",
		"9223372036854775807 * -2 must be rejected",
		"-9223372036854775808 * 2 must be rejected",
		"-9223372036854775808 / -1 must be rejected",
		"-7 / 2 must produce -3",
	} {
		if slices.Contains(required, forbidden) {
			t.Errorf("execution prompt expanded generated numeric case %q: %v", forbidden, required)
		}
	}
	if !slices.ContainsFunc(proposed.InterfaceResolutions, func(resolution planning.InterfaceChoiceResolution) bool {
		return resolution.Provenance == planning.ClaimImplementationChoice && resolution.NumericContract != nil && resolution.NumericContract.ID == "numeric-rpn"
	}) {
		t.Fatalf("structured decision authority was not retained: %+v", proposed.InterfaceResolutions)
	}
}

func TestModelExecutionDoesNotMakeANonDomainLeafRestateNumericContract(t *testing.T) {
	frontier := modelExecutionFrontier(t)
	answer := validModelExecutionAnswer(t, frontier)
	found := false
	for index := range answer.ImplementationChoices {
		if answer.ImplementationChoices[index].NumericContract != nil {
			answer.ImplementationChoices[index].NumericContract = nil
			found = true
			break
		}
	}
	if !found {
		t.Fatal("fixture has no selected numeric-domain choice")
	}
	if _, err := applyModelExecutionPhase(frontier, answer, []string{"r1", "r2", "r3", "r4", "r5", "r6"}, false); err != nil {
		t.Fatalf("non-domain choice was forced to duplicate the numeric contract: %v", err)
	}
}

func TestModelExecutionRepairUsesPerChoiceCompareAndSwap(t *testing.T) {
	frontier := modelExecutionFrontier(t)
	ladder := []string{"r1", "r2", "r3", "r4", "r5", "r6"}
	accepted, err := applyModelExecutionPhase(frontier, validModelExecutionAnswer(t, frontier), ladder, false)
	if err != nil {
		t.Fatal(err)
	}
	proposed, err := applyModelExecutionPhase(accepted, validModelExecutionAnswer(t, accepted), ladder, true)
	if err != nil {
		t.Fatal(err)
	}
	if err := planning.ValidateTransition(accepted, proposed, planning.PhaseExecution); err != nil {
		t.Fatalf("fresh semantic-field CAS was rejected: %v", err)
	}
	proposed.InterfaceResolutions[0].ExpectedPriorSHA256 = planning.InterfaceChoiceResolutionStateSHA256(nil)
	if err := planning.ValidateTransition(accepted, proposed, planning.PhaseExecution); err == nil || !strings.Contains(err.Error(), "stale interface choice write") {
		t.Fatalf("stale semantic-field CAS was accepted: %v", err)
	}
}

func TestDeterministicExecutionRepairRefreshesPerChoiceCompareAndSwap(t *testing.T) {
	frontier := modelExecutionFrontier(t)
	ladder := []string{"r1", "r2", "r3", "r4", "r5", "r6"}
	accepted, err := applyModelExecutionPhase(frontier, validModelExecutionAnswer(t, frontier), ladder, false)
	if err != nil {
		t.Fatal(err)
	}
	repaired, err := applyDeterministicExecutionRepair(accepted, ladder)
	if err != nil {
		t.Fatalf("deterministic compatibility repair replayed absent-value CAS tokens: %v", err)
	}
	for _, resolution := range repaired.InterfaceResolutions {
		want := interfaceChoiceExpectedPriorSHA256(accepted, resolution.UnresolvedID)
		if resolution.ExpectedPriorSHA256 != want {
			t.Fatalf("choice %q CAS=%q, want retained-state hash %q", resolution.UnresolvedID, resolution.ExpectedPriorSHA256, want)
		}
	}
}

func TestModelExecutionRepairChargesOnlyLiveReplacementAgainstPhaseBudget(t *testing.T) {
	frontier := modelExecutionFrontier(t)
	ladder := []string{"r1", "r2", "r3", "r4", "r5", "r6"}
	liveCount := func(nodes []planning.Node) int {
		count := 0
		for _, node := range nodes {
			if node.State != planning.NodeInvalidated && node.State != planning.NodeConflicting {
				count++
			}
		}
		return count
	}
	answer := validModelExecutionAnswer(t, frontier)
	accepted, err := applyModelExecutionPhase(frontier, answer, ladder, false)
	if err != nil {
		t.Fatal(err)
	}
	profile := *accepted.Profile
	profile.PhaseNodeBudget = uint32(liveCount(accepted.Nodes))
	accepted.Profile = &profile
	accepted.MaxPhaseNodes = profile.PhaseNodeBudget
	if err := accepted.Validate(); err != nil {
		t.Fatalf("tight accepted frontier is invalid: %v", err)
	}
	repaired, err := applyModelExecutionPhase(accepted, answer, ladder, true)
	if err != nil {
		t.Fatalf("invalidated execution history consumed replacement budget: %v", err)
	}
	if len(repaired.Nodes) <= int(repaired.MaxPhaseNodes) || liveCount(repaired.Nodes) > int(repaired.MaxPhaseNodes) {
		t.Fatalf("repair did not retain bounded history: total=%d live=%d budget=%d", len(repaired.Nodes), liveCount(repaired.Nodes), repaired.MaxPhaseNodes)
	}
}

func TestExecutionRepairPreservesDeferredChoiceDecisions(t *testing.T) {
	frontier := modelExecutionFrontier(t)
	answer := validModelExecutionAnswer(t, frontier)
	accepted, err := applyModelExecutionPhase(frontier, answer, []string{"r1", "r2", "r3", "r4", "r5", "r6"}, false)
	if err != nil {
		t.Fatal(err)
	}
	changed := validModelExecutionAnswer(t, accepted)
	for index := range changed.ImplementationChoices {
		changed.ImplementationChoices[index].Decision = "collateral rewrite"
		if changed.ImplementationChoices[index].NumericContract != nil {
			contract := *changed.ImplementationChoices[index].NumericContract
			contract.ID = "collateral-numeric-contract"
			changed.ImplementationChoices[index].NumericContract = &contract
		}
	}
	authorizedChoice, authorizedAssertion := "", ""
	for _, node := range accepted.Nodes {
		if node.Phase != planning.PhaseExecution || node.Verification == nil || !strings.Contains(node.Verification.Strategy, "implementation-choice") || len(node.Verification.ChoiceAssertions) == 0 {
			continue
		}
		authorizedChoice = node.Verification.ChoiceAssertions[0].UnresolvedID
		authorizedAssertion = node.Verification.ChoiceAssertions[0].ID
	}
	if authorizedAssertion == "" {
		t.Fatal("fixture has no choice assertion to authorize")
	}
	preserved := preserveUnauthorizedExecutionChoiceDecisions(accepted, changed, []string{authorizedAssertion})
	prior := map[string]planning.InterfaceChoiceResolution{}
	for _, resolution := range accepted.InterfaceResolutions {
		prior[resolution.UnresolvedID] = resolution
	}
	for _, choice := range preserved.ImplementationChoices {
		if choice.UnresolvedID == authorizedChoice {
			if choice.Decision != "collateral rewrite" {
				t.Fatalf("directly routed choice %q was spuriously preserved", choice.UnresolvedID)
			}
			continue
		}
		want := prior[choice.UnresolvedID]
		if choice.Decision != want.Decision || !reflect.DeepEqual(choice.NumericContract, want.NumericContract) {
			t.Fatalf("unrouted choice %q was not preserved field-by-field: got=%+v want=%+v", choice.UnresolvedID, choice, want)
		}
	}
	choiceNodeID := ""
	for _, node := range accepted.Nodes {
		if node.Phase == planning.PhaseExecution && node.Verification != nil && strings.Contains(node.Verification.Strategy, "implementation-choice") {
			choiceNodeID = node.ID
		}
	}
	if choiceNodeID == "" || !executionChoiceAggregateAuthorized(accepted, []string{choiceNodeID}) || executionChoiceAggregateAuthorized(accepted, []string{"execution-main"}) {
		t.Fatal("choice aggregate authorization was not exact")
	}
	retainedUnits := retainedExecutionUnits(accepted)
	if len(retainedUnits) != len(answer.Units) {
		t.Fatalf("retained execution unit count=%d want=%d", len(retainedUnits), len(answer.Units))
	}
	for index := range retainedUnits {
		got, want := retainedUnits[index], answer.Units[index]
		if got.ID != want.ID || got.Path != want.Path || got.Role != want.Role || !slices.Equal(got.ObligationIDs, want.ObligationIDs) ||
			!slices.Equal(got.DependencyUnitIDs, want.DependencyUnitIDs) || !slices.Equal(got.RequiredTests, want.RequiredTests) {
			t.Fatalf("retained execution unit changed: got=%+v want=%+v", got, want)
		}
	}
	unitNodeID := ""
	for _, node := range accepted.Nodes {
		if node.Phase == planning.PhaseExecution && node.State == planning.NodeAccepted && node.Execution != nil {
			unitNodeID = node.ID
			break
		}
	}
	if unitNodeID == "" || !executionUnitAggregateAuthorized(accepted, []string{unitNodeID}) || executionUnitAggregateAuthorized(accepted, []string{choiceNodeID}) {
		t.Fatal("unit aggregate authorization was not exact")
	}
}

func TestModelExecutionRejectsOwnershipPathDependencyAndChoiceDefects(t *testing.T) {
	frontier := modelExecutionFrontier(t)
	ladder := []string{"r1", "r2", "r3", "r4", "r5", "r6"}
	tests := []struct {
		name   string
		mutate func(*executionPhaseAnswer)
	}{
		{"missing-obligation", func(answer *executionPhaseAnswer) { answer.Units[2].ObligationIDs = nil }},
		{"duplicate-path", func(answer *executionPhaseAnswer) { answer.Units[1].Path = answer.Units[0].Path }},
		{"forward-dependency", func(answer *executionPhaseAnswer) { answer.Units[0].DependencyUnitIDs = []string{"unit-store"} }},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			answer := validModelExecutionAnswer(t, frontier)
			test.mutate(&answer)
			if _, err := applyModelExecutionPhase(frontier, answer, ladder, false); err == nil {
				t.Fatal("invalid execution decomposition passed")
			}
		})
	}
}

// TestModelExecutionHostCompletesUnansweredImplementationChoices pins the
// r13 host invariant: model omission does not buy another review/repair turn.
// The coordinator fills each independent leaf deterministically, then emits
// the same assertion and test-closure records used for model-authored choices.
func TestModelExecutionHostCompletesUnansweredImplementationChoices(t *testing.T) {
	frontier := modelExecutionFrontier(t)
	ladder := []string{"r1", "r2", "r3", "r4", "r5", "r6"}
	answer := validModelExecutionAnswer(t, frontier)
	answer.ImplementationChoices = nil
	result, err := applyModelExecutionPhase(frontier, answer, ladder, false)
	if err != nil {
		t.Fatalf("an unanswered choice set was refused: %v", err)
	}
	found := false
	for _, node := range result.Nodes {
		if node.Verification != nil &&
			strings.Contains(node.Verification.Strategy, "implementation-choice") {
			found = len(node.Verification.ChoiceAssertions) > 0
		}
	}
	if !found || len(result.InterfaceResolutions) == 0 {
		t.Fatal("host did not compile omitted choices into reviewed assertions and resolutions")
	}
}
