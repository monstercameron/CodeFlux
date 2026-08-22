package planning

import (
	"encoding/json"
	"errors"
	"testing"
)

// pipe139crFixtureGraph builds a minimal graph carrying one business-rule
// obligation ("o-rule-1") grounded by one accepted BehaviorSpecification
// node ("n-behavior") whose units name three semantic relations chosen so a
// single trace exercises all seven leaf kinds:
//
//   - "rel-boundary" (Kind "boundary-comparison") licenses LeafEdgeCase (the
//     "boundary" keyword) and, via DeriveMutationOperators, the comparison
//     mutation operator.
//   - "rel-arith" (Kind "arithmetic-count") licenses, via
//     DeriveMutationOperators, the arithmetic mutation operator.
//   - "rel-state" (Kind "state-flow-transition") licenses LeafProperty (the
//     "state-flow" keyword).
//
// Every relation always licenses LeafExample and LeafFailurePath.
// declarations supplies one resource limit and one complexity expectation
// for "n-behavior", licensing LeafResourceExpectation and
// LeafComplexityExpectation respectively.
//
// When includeExecution is true, an accepted execution node is appended so
// tests can exercise the before-construction refusal.
func pipe139crFixtureGraph(includeExecution bool) Graph {
	graph := Graph{
		SchemaVersion: GraphSchemaVersion, ID: "vg-1", Revision: 1, RepositoryRevision: "repo-abc",
		Nodes: []Node{
			{ID: "n-intent", Kind: NodeArtifact, Phase: PhaseIntent, State: NodeAccepted,
				Authority: AuthorityUser, Claim: ClaimIntent, Subject: "rule under test",
				ProducedObligationIDs: []string{"o-rule-1"}},
			{ID: "n-semantics", Kind: NodeArtifact, Phase: PhaseSemantics, State: NodeAccepted,
				Authority: AuthorityCoordinator, Claim: ClaimState, Subject: "semantics",
				Semantics: &ProgramSemanticsSpecification{SchemaVersion: 1, Relations: []SemanticRelation{
					{ID: "rel-boundary", Kind: "boundary-comparison", SubjectSourceID: "s1"},
					{ID: "rel-arith", Kind: "arithmetic-count", SubjectSourceID: "s2"},
					{ID: "rel-state", Kind: "state-flow-transition", SubjectSourceID: "s3"},
				}}},
			{ID: "n-behavior", Kind: NodeArtifact, Phase: PhaseBehavior, State: NodeAccepted,
				Authority: AuthorityCoordinator, Claim: ClaimBehavior, Subject: "behavior",
				Behavior: &BehaviorSpecification{SchemaVersion: 2, ActionKind: ActionCompute,
					ContractObligationIDs: []string{"o-rule-1"},
					Units: []BehaviorUnit{
						{ID: "unit-1", ComponentID: "component-1", Class: "atom",
							SemanticRelationIDs: []string{"rel-boundary", "rel-arith", "rel-state"}},
					}}},
		},
		Obligations: []Obligation{
			{ID: "o-rule-1", Claim: ClaimIntent, Statement: "must X", Authority: AuthorityUser,
				SourceNodeID: "n-intent", State: ObligationActive},
		},
	}
	if includeExecution {
		graph.Nodes = append(graph.Nodes, Node{
			ID: "n-exec", Kind: NodeExecution, Phase: PhaseExecution, State: NodeAccepted,
			Authority: AuthorityCoordinator, Claim: ClaimExecution, Subject: "write file",
			Execution: &ExecutionSpecification{ID: "unit-x", Order: 1, Path: "x.go", Role: FileProductionSource},
		})
	}
	return graph
}

func pipe139crFixtureDeclarations() LeafDeclarations {
	return LeafDeclarations{
		ResourceLimits: map[string][]ResourceLimitDeclaration{
			"n-behavior": {{Kind: ResourceLimitObject, Authority: AuthorityCoordinator,
				Bound: BoundedLimit(100), Failure: LimitFailureRefuse, Detail: "rows materialized"}},
		},
		ComplexityExpectations: map[string][]ComplexityExpectationDeclaration{
			"n-behavior": {{Dimension: "time", Bound: "O(n log n)", Authority: AuthorityCoordinator}},
		},
	}
}

func TestPIPE139cr_AllSevenLeafKindsReachableAndRoundTrip(t *testing.T) {
	result, err := DeriveVerificationGraph(pipe139crFixtureGraph(false), pipe139crFixtureDeclarations())
	if err != nil {
		t.Fatalf("derive: %v", err)
	}
	if len(result.Untested) != 0 {
		t.Fatalf("expected the sole business rule to be tested, got untested: %+v", result.Untested)
	}

	seen := map[VerificationLeafKind]bool{}
	for _, leaf := range result.Leaves {
		if !leaf.Kind.Valid() {
			t.Fatalf("leaf %+v carries an invalid kind", leaf)
		}
		seen[leaf.Kind] = true
		if leaf.BusinessRuleID != "o-rule-1" {
			t.Fatalf("leaf %+v did not round-trip to the originating business rule", leaf)
		}
		if leaf.BehaviorNodeID != "n-behavior" {
			t.Fatalf("leaf %+v did not round-trip to the originating program behavior", leaf)
		}
		if leaf.ControlNodeID == "" {
			t.Fatalf("leaf %+v carries no control-node round-trip", leaf)
		}
	}
	for _, kind := range verificationLeafKindOrder {
		if !seen[kind] {
			t.Fatalf("leaf kind %q was not reached by the fixture trace", kind)
		}
	}
	if len(verificationLeafKindOrder) != 7 {
		t.Fatalf("PIPE-139cr's ticket text names seven leaf kinds, got %d", len(verificationLeafKindOrder))
	}
}

func TestPIPE139cr_UntestedBusinessRuleIsDetectedAndNamed(t *testing.T) {
	graph := pipe139crFixtureGraph(false)
	// A second business rule that no behavior grounds.
	graph.Obligations = append(graph.Obligations, Obligation{
		ID: "o-rule-orphan", Claim: ClaimIntent, Statement: "an ungrounded rule",
		Authority: AuthorityUser, SourceNodeID: "n-intent", State: ObligationActive,
	})

	result, err := DeriveVerificationGraph(graph, pipe139crFixtureDeclarations())
	if err != nil {
		t.Fatalf("derive: %v", err)
	}
	if len(result.Untested) != 1 || result.Untested[0].BusinessRuleID != "o-rule-orphan" {
		t.Fatalf("expected exactly the orphan rule to be named untested, got %+v", result.Untested)
	}
	if result.Untested[0].Reason == "" {
		t.Fatal("untested business rule was not given a reason")
	}
	for _, leaf := range result.Leaves {
		if leaf.BusinessRuleID == "o-rule-orphan" {
			t.Fatalf("orphan rule unexpectedly reached a leaf: %+v", leaf)
		}
	}
}

func TestPIPE139cr_DerivingAfterConstructionIsRefused(t *testing.T) {
	_, err := DeriveVerificationGraph(pipe139crFixtureGraph(true), pipe139crFixtureDeclarations())
	if !errors.Is(err, ErrVerificationGraphAfterConstruction) {
		t.Fatalf("got %v, want ErrVerificationGraphAfterConstruction", err)
	}
}

func TestPIPE139cr_DerivingBeforeConstructionSucceeds(t *testing.T) {
	if ConstructionStarted(pipe139crFixtureGraph(false)) {
		t.Fatal("fixture without an execution node reports construction started")
	}
	if !ConstructionStarted(pipe139crFixtureGraph(true)) {
		t.Fatal("fixture with an accepted execution node does not report construction started")
	}
	if _, err := DeriveVerificationGraph(pipe139crFixtureGraph(false), pipe139crFixtureDeclarations()); err != nil {
		t.Fatalf("derivation before construction was refused: %v", err)
	}
}

func TestPIPE139cr_DeterministicAcrossRepeatedRuns(t *testing.T) {
	graph := pipe139crFixtureGraph(false)
	declarations := pipe139crFixtureDeclarations()

	first, err := DeriveVerificationGraph(graph, declarations)
	if err != nil {
		t.Fatalf("first derive: %v", err)
	}
	firstJSON, err := json.Marshal(first)
	if err != nil {
		t.Fatalf("marshal first: %v", err)
	}
	for attempt := 0; attempt < 4; attempt++ {
		next, err := DeriveVerificationGraph(pipe139crFixtureGraph(false), pipe139crFixtureDeclarations())
		if err != nil {
			t.Fatalf("derive attempt %d: %v", attempt, err)
		}
		nextJSON, err := json.Marshal(next)
		if err != nil {
			t.Fatalf("marshal attempt %d: %v", attempt, err)
		}
		if string(firstJSON) != string(nextJSON) {
			t.Fatalf("derivation attempt %d diverged from the first byte-for-byte", attempt)
		}
	}
}

func TestPIPE139cr_MalformedResourceDeclarationRefused(t *testing.T) {
	graph := pipe139crFixtureGraph(false)
	declarations := LeafDeclarations{
		ResourceLimits: map[string][]ResourceLimitDeclaration{
			"n-behavior": {{Kind: "not-a-real-kind", Authority: AuthorityCoordinator,
				Bound: BoundedLimit(1), Failure: LimitFailureRefuse}},
		},
	}
	if _, err := DeriveVerificationGraph(graph, declarations); err == nil {
		t.Fatal("an invalid resource-limit kind was accepted")
	}
}

func TestPIPE139cr_MalformedComplexityDeclarationRefused(t *testing.T) {
	graph := pipe139crFixtureGraph(false)
	declarations := LeafDeclarations{
		ComplexityExpectations: map[string][]ComplexityExpectationDeclaration{
			"n-behavior": {{Dimension: "", Bound: "O(n)", Authority: AuthorityCoordinator}},
		},
	}
	if _, err := DeriveVerificationGraph(graph, declarations); err == nil {
		t.Fatal("a complexity declaration with no dimension was accepted")
	}
}

func TestPIPE139cr_GraphWithNoIdentityRefused(t *testing.T) {
	if _, err := DeriveVerificationGraph(Graph{}, LeafDeclarations{}); err == nil {
		t.Fatal("a graph with no identity or schema version was accepted")
	}
}

func TestPIPE139cr_GraphWithNoBusinessRuleRefused(t *testing.T) {
	graph := pipe139crFixtureGraph(false)
	graph.Obligations = nil
	if _, err := DeriveVerificationGraph(graph, pipe139crFixtureDeclarations()); err == nil {
		t.Fatal("a graph naming no active business-rule obligation was accepted")
	}
}

func TestVerificationLeafKind_Valid(t *testing.T) {
	for _, kind := range verificationLeafKindOrder {
		if !kind.Valid() {
			t.Fatalf("canonical leaf kind %q reported invalid", kind)
		}
	}
	if VerificationLeafKind("not-a-real-leaf-kind").Valid() {
		t.Fatal("an invented leaf kind reported valid")
	}
}
