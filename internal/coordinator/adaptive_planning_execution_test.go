package coordinator

import (
	"encoding/json"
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
	segmentID, acceptanceID, outputID, inputID := "", "", "", ""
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
			if inputID == "" {
				inputID = id
			}
		}
	}
	segment := catalog[segmentID]
	relations := []semanticRelationAnswer{
		{ID: "relation-record-fields", Kind: "coupled-record", SubjectSourceID: segmentID, SourceIDs: append([]string(nil), segment.RelatedIDs...)},
		{ID: "relation-output", Kind: "state-flow", SubjectSourceID: outputID, SourceIDs: []string{inputID}},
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
	answer := executionPhaseAnswer{Units: []executionUnitAnswer{
		{ID: "unit-schema", Path: "internal/store/schema.sql", Role: planning.FileMigration},
		{ID: "unit-domain", Path: "internal/domain/model.go", Role: planning.FileProductionSource, ObligationIDs: []string{obligations[0]}},
		{ID: "unit-store", Path: "internal/store/sqlite.go", Role: planning.FileProductionSource, ObligationIDs: append([]string(nil), obligations[1:]...), DependencyUnitIDs: []string{"unit-schema", "unit-domain"}},
		{ID: "unit-integration-test", Path: "internal/store/sqlite_test.go", Role: planning.FileTestSource, DependencyUnitIDs: []string{"unit-schema", "unit-domain", "unit-store"}, RequiredTests: []string{"exercise exact acceptance and rejected malformed input against the composed units"}},
	}}
	for _, node := range frontier.Nodes {
		if node.State != planning.NodeAccepted || node.Interface == nil {
			continue
		}
		for _, surface := range node.Interface.Surfaces {
			for _, choice := range surface.Unresolved {
				if choice.Class == planning.ResolutionImplementationChoice {
					answer.ImplementationChoices = append(answer.ImplementationChoices, executionChoiceAnswer{UnresolvedID: choice.ID, Decision: "implement the bounded policy without contradicting the accepted interface", ProductionUnitID: "unit-domain", TestUnitID: "unit-integration-test"})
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
	}
	preserved := preserveExecutionChoiceDecisions(accepted, changed)
	for _, choice := range preserved.ImplementationChoices {
		if choice.Decision == "collateral rewrite" {
			t.Fatalf("deferred choice %q was not preserved", choice.UnresolvedID)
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

// TestModelExecutionAllowsUnansweredImplementationChoices pins PIPE-149n's
// deliberate relaxation. An unresolved implementation choice is by definition
// a decision an implementation may make freely without changing accepted
// behavior, so leaving one unanswered leaves it where it already was: the
// execution phase accepts a decomposition that answers none of them, emits no
// implementation-choice assertion node, and does not refuse. Demanding every
// enumerated choice be resolved made a thorough interface phase make the
// execution phase unsatisfiable -- rung 151 lost its repair to exactly that.
func TestModelExecutionAllowsUnansweredImplementationChoices(t *testing.T) {
	frontier := modelExecutionFrontier(t)
	ladder := []string{"r1", "r2", "r3", "r4", "r5", "r6"}
	answer := validModelExecutionAnswer(t, frontier)
	answer.ImplementationChoices = nil
	result, err := applyModelExecutionPhase(frontier, answer, ladder, false)
	if err != nil {
		t.Fatalf("an unanswered choice set was refused: %v", err)
	}
	for _, node := range result.Nodes {
		if node.Verification != nil &&
			strings.Contains(node.Verification.Strategy, "implementation-choice") {
			t.Fatal("a decomposition answering no choices still emitted an " +
				"implementation-choice assertion node")
		}
	}
}
