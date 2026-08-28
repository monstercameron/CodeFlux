package coordinator

import (
	"encoding/json"
	"strings"
	"testing"

	"codeflux.dev/codeflux/internal/planning"
)

// This matrix names the five transactional behaviors hostile repair must keep
// distinct. The graph-level stale-CAS case is covered beside execution repair;
// these document integration cases exercise coalescing and deterministic merge
// without permitting overlapping semantic writers.
func TestTransactionalPlanningRepairAdversarialIntegrationMatrix(t *testing.T) {
	base := `{"Nodes":[{"ID":"node","A":"old-a","B":"old-b"}]}`
	tests := []struct {
		name       string
		candidates []string
		wantA      string
		wantB      string
		wantError  string
	}{
		{name: "identical writes coalesce", candidates: []string{
			`{"Nodes":[{"ID":"node","A":"new-a","B":"old-b"}]}`,
			`{"Nodes":[{"ID":"node","A":"new-a","B":"old-b"}]}`,
		}, wantA: "new-a", wantB: "old-b"},
		{name: "compatible writes merge", candidates: []string{
			`{"Nodes":[{"ID":"node","A":"new-a","B":"old-b"}]}`,
			`{"Nodes":[{"ID":"node","A":"old-a","B":"new-b"}]}`,
		}, wantA: "new-a", wantB: "new-b"},
		{name: "contradictory writes conflict", candidates: []string{
			`{"Nodes":[{"ID":"node","A":"left","B":"old-b"}]}`,
			`{"Nodes":[{"ID":"node","A":"right","B":"old-b"}]}`,
		}, wantError: "overlapping"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			merged, err := mergePlanningDocuments(base, test.candidates)
			if test.wantError != "" {
				if err == nil || !strings.Contains(err.Error(), test.wantError) {
					t.Fatalf("conflict result = %q, %v", merged, err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			var document struct {
				Nodes []struct{ A, B string }
			}
			if err := json.Unmarshal([]byte(merged), &document); err != nil {
				t.Fatal(err)
			}
			if len(document.Nodes) != 1 || document.Nodes[0].A != test.wantA || document.Nodes[0].B != test.wantB {
				t.Fatalf("merged document = %s", merged)
			}
		})
	}
}

func TestMergePlanningDocumentsCombinesDisjointIdentifiedWrites(t *testing.T) {
	base := `{"Revision":4,"Nodes":[{"ID":"node","Items":[{"ID":"a","Value":"old-a"},{"ID":"b","Value":"old-b"}]}]}`
	left := `{"Revision":5,"Nodes":[{"ID":"node","Items":[{"ID":"a","Value":"new-a"},{"ID":"b","Value":"old-b"}]}]}`
	right := `{"Revision":5,"Nodes":[{"ID":"node","Items":[{"ID":"a","Value":"old-a"},{"ID":"b","Value":"new-b"}]}]}`
	merged, err := mergePlanningDocuments(base, []string{left, right})
	if err != nil {
		t.Fatal(err)
	}
	var document map[string]any
	if err := json.Unmarshal([]byte(merged), &document); err != nil {
		t.Fatal(err)
	}
	items := document["Nodes"].([]any)[0].(map[string]any)["Items"].([]any)
	if items[0].(map[string]any)["Value"] != "new-a" || items[1].(map[string]any)["Value"] != "new-b" {
		t.Fatalf("disjoint writes were not both retained: %s", merged)
	}
}

func TestMergePlanningDocumentsRejectsOverlappingWrite(t *testing.T) {
	base := `{"Nodes":[{"ID":"node","Value":"old"}]}`
	left := `{"Nodes":[{"ID":"node","Value":"left"}]}`
	right := `{"Nodes":[{"ID":"node","Value":"right"}]}`
	if _, err := mergePlanningDocuments(base, []string{left, right}); err == nil {
		t.Fatal("expected overlapping writes to conflict")
	}
}

func TestPlanningRepairIntegrationBaseMergesDisjointSiblingSuccessorWrites(t *testing.T) {
	seed, err := planning.NewSeed(planning.SeedInput{GraphID: "integration-graph", RepositoryRevision: "repo",
		RequirementRevision: 1, RequirementBody: "read one integer argument and print its square",
		RequirementSHA256: textSHA("read one integer argument and print its square")})
	if err != nil {
		t.Fatal(err)
	}
	updates := append([]planning.FeatureEvidence(nil), seed.Profile.Features...)
	for index := range updates {
		updates[index].State = planning.EvidenceAbsent
		updates[index].Screened = true
		updates[index].Confidence = 100
		updates[index].Evidence = "test screening establishes absence"
		updates[index].ContentSHA256 = textSHA(updates[index].Evidence)
		updates[index].RuleVersion = "integration-test-v1"
	}
	frontier, err := planning.ApplyTrustedScreenings(seed, updates)
	if err != nil {
		t.Fatal(err)
	}
	accepted, err := applyInterfacePhaseAnswer(frontier, interfacePhaseAnswer{Interfaces: []interfaceAnswer{{ID: "if-cli", Kind: "cli",
		Inputs:  []interfaceInputAnswer{{ID: "in-value", Name: "value", Transport: "argv", Position: 0, Cardinality: "required-one", Domain: "integer", MissingPolicy: "rejected", MalformedPolicy: "rejected", Evidence: []string{"one integer argument"}}},
		Outputs: []interfaceOutputAnswer{{ID: "out-result", Channel: "stdout", Domain: "integer", Cardinality: "required-one", Framing: "one line", Condition: "success", AdditionalOutputPolicy: "unspecified", TerminatorPolicy: "unspecified", Evidence: []string{"print its square"}}}}}, Evidence: "exact interface"})
	if err != nil {
		t.Fatal(err)
	}
	baseAnswer := interfaceAnswerFromSpecification(*accepted.Nodes[len(accepted.Nodes)-1].Interface)
	leftAnswer, rightAnswer := baseAnswer, baseAnswer
	leftAnswer.Interfaces = append([]interfaceAnswer(nil), baseAnswer.Interfaces...)
	rightAnswer.Interfaces = append([]interfaceAnswer(nil), baseAnswer.Interfaces...)
	leftAnswer.Interfaces[0].Inputs = append([]interfaceInputAnswer(nil), baseAnswer.Interfaces[0].Inputs...)
	rightAnswer.Interfaces[0].Outputs = append([]interfaceOutputAnswer(nil), baseAnswer.Interfaces[0].Outputs...)
	leftAnswer.Interfaces[0].Inputs[0].Name = "number"
	rightAnswer.Interfaces[0].Outputs[0].Condition = "successful square"
	left, err := applyInterfacePhaseAnswer(accepted, leftAnswer)
	if err != nil {
		t.Fatal(err)
	}
	right, err := applyInterfacePhaseAnswer(accepted, rightAnswer)
	if err != nil {
		t.Fatal(err)
	}
	mergeBase, err := planningRepairIntegrationBase(accepted, planning.PhaseInterface)
	if err != nil {
		t.Fatal(err)
	}
	baseJSON, _ := mergeBase.CanonicalJSON()
	leftJSON, _ := left.CanonicalJSON()
	rightJSON, _ := right.CanonicalJSON()
	mergedJSON, err := mergePlanningDocuments(string(baseJSON), []string{string(leftJSON), string(rightJSON)})
	if err != nil {
		t.Fatal(err)
	}
	var merged planning.Graph
	if err := json.Unmarshal([]byte(mergedJSON), &merged); err != nil {
		t.Fatal(err)
	}
	// Since rung 150 r13 the fold's contract matches the chain path's: every
	// patch was transition-validated at staging against its own dispatch
	// base, the merge's presence rules refuse uncertain overlap, and the
	// composite -- which legitimately carries recorded supersession no single
	// step could express -- must be a valid graph on its own after
	// renumbering to exactly one revision past the batch base.
	merged.Revision = accepted.Revision + 1
	if err := merged.Validate(); err != nil {
		t.Fatalf("integrated sibling composite: %v", err)
	}
	var successor planning.InterfaceSurface
	for _, node := range merged.Nodes {
		if node.State == planning.NodeAccepted && node.Interface != nil {
			successor = node.Interface.Surfaces[0]
		}
	}
	if successor.Inputs[0].Name != "number" || successor.Outputs[0].Condition != "successful square" {
		t.Fatalf("disjoint sibling writes were not both retained: %#v", successor)
	}
}

func TestSemanticsRepairPreservesUnmentionedDependencyMembers(t *testing.T) {
	frontier := planning.Graph{Nodes: []planning.Node{
		{ID: "semantics", State: planning.NodeAccepted, Semantics: &planning.ProgramSemanticsSpecification{
			Relations: []planning.SemanticRelation{
				{ID: "relation-login", Kind: "constraint", SubjectSourceID: "deferred-login", SourceIDs: []string{"address", "password"}, RelationIDs: []string{"login-status"}},
			},
		}},
	}}
	projection := `{"active_group":{"finding_ids":["finding-session"]},"review":{"findings":[{"id":"finding-session","artifact_span":"no coupled-record relation exists","invariant":"a session must belong to an account","counterexample":"an orphan session remains","regression":"delete the account"}]}}`
	removed := semanticsPhaseAnswer{Relations: []semanticRelationAnswer{{
		ID: "relation-login", Kind: "constraint", SubjectSourceID: "deferred-login",
		SourceIDs: []string{"address"}, RelationIDs: []string{"login-status", "verify-status"},
	}}}
	if err := validateSemanticsRepairPreservation(frontier, removed, projection); err == nil {
		t.Fatal("unmentioned password dependency removal was accepted")
	}
	leasedRelation := `{"active_group":{"finding_ids":["finding-session"],"scheduled_surfaces":[{"kind":"api","name":"relation-login"}]},"review":{"findings":[{"id":"finding-session","artifact_span":"relation-login has the wrong dependency member","invariant":"repair the exact relation","counterexample":"the current member admits a bad execution","regression":"correct the leased relation"}]}}`
	if err := validateSemanticsRepairPreservation(frontier, removed, leasedRelation); err != nil {
		t.Fatalf("exact leased relation did not authorize LLM-selected member removal: %v", err)
	}
	additive := removed
	additive.Relations = append([]semanticRelationAnswer(nil), removed.Relations...)
	additive.Relations[0].SourceIDs = []string{"address", "password", "verify-address"}
	if err := validateSemanticsRepairPreservation(frontier, additive, projection); err != nil {
		t.Fatalf("additive repair was rejected: %v", err)
	}
	authorized := `{"active_group":{"finding_ids":["finding-password"]},"review":{"findings":[{"id":"finding-password","artifact_span":"relation-login wrongly includes password","invariant":"remove password","counterexample":"password is irrelevant","regression":"assert password is absent"}]}}`
	if err := validateSemanticsRepairPreservation(frontier, removed, authorized); err != nil {
		t.Fatalf("explicitly named dependency removal was rejected: %v", err)
	}
	durableMapped := `{"active_group":{"finding_ids":["fnd_01a00000-0000-7000-8000-000000000001"],"source_finding_ids":["finding-password"]},"review":{"findings":[{"id":"finding-password","artifact_span":"relation-login wrongly includes password","invariant":"remove password","counterexample":"password is irrelevant","regression":"assert password is absent"}]}}`
	if err := validateSemanticsRepairPreservation(frontier, removed, durableMapped); err != nil {
		t.Fatalf("source finding mapped from durable identity did not authorize removal: %v", err)
	}
}
