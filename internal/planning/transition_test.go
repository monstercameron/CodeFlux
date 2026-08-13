package planning

import (
	"testing"
)

func transitionSeed() Graph {
	profile, _ := ConservativePlanningProfile("fixture", "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa")
	return Graph{SchemaVersion: GraphSchemaVersion, ID: "transition", Revision: 1,
		RepositoryRevision: "repo", RequirementRevision: 1, MaxPhaseNodes: profile.PhaseNodeBudget, Profile: &profile,
		Nodes: []Node{{ID: "intent", Kind: NodeArtifact, Phase: PhaseIntent,
			State: NodeAccepted, Authority: AuthorityUser, Claim: ClaimIntent,
			Subject: "print ok", RepositoryRevision: "repo",
			ProducedObligationIDs: []string{"o-intent"}}},
		Obligations: []Obligation{{ID: "o-intent", Claim: ClaimIntent,
			Statement: "print ok", Authority: AuthorityUser, SourceNodeID: "intent",
			State: ObligationActive}},
	}
}

func validInterfaceTransition() Graph {
	graph := transitionSeed()
	graph.Revision = 2
	graph.Nodes = append(graph.Nodes, Node{ID: "interface", Kind: NodeArtifact,
		Phase: PhaseInterface, State: NodeAccepted, Authority: AuthorityModel,
		Claim: ClaimInterface, Subject: "stdout", RepositoryRevision: "repo",
		InputObligationIDs: []string{"o-intent"}, ProducedObligationIDs: []string{"o-interface"},
		Interface: testInterfaceSpecification()})
	graph.Edges = []Edge{{From: "intent", To: "interface", Kind: EdgeRefines},
		{From: "intent", To: "interface", Kind: EdgeGroundedIn}}
	graph.Obligations = append(graph.Obligations, Obligation{ID: "o-interface",
		Claim: ClaimInterface, Statement: "write ok to stdout",
		Authority: AuthorityModel, SourceNodeID: "interface", State: ObligationActive})
	graph.Dispositions = []Disposition{{PhaseNodeID: "interface",
		InputObligationID: "o-intent", Kind: DispositionSpecialized,
		OutputObligationIDs: []string{"o-interface"}, Evidence: "explicit output"}}
	return graph
}

func TestPlanningTransitionPreservesThePriorFrontier(t *testing.T) {
	if err := ValidateTransition(transitionSeed(), validInterfaceTransition(), PhaseInterface); err != nil {
		t.Fatal(err)
	}
	unrelated := validInterfaceTransition()
	unrelated.Nodes = unrelated.Nodes[1:]
	unrelated.Obligations = unrelated.Obligations[1:]
	unrelated.Edges = nil
	unrelated.Nodes[0].InputObligationIDs = nil
	unrelated.Dispositions = nil
	if err := ValidateTransition(transitionSeed(), unrelated, PhaseInterface); err == nil {
		t.Fatalf("replacement transition error = %v", err)
	}
}

func TestPlanningTransitionCannotMutateRepositoryOrBudgetIdentity(t *testing.T) {
	for _, mutate := range []func(*Graph){
		func(graph *Graph) {
			graph.RepositoryRevision = "other"
			for index := range graph.Nodes {
				graph.Nodes[index].RepositoryRevision = "other"
			}
		},
		func(graph *Graph) { graph.MaxPhaseNodes++ },
	} {
		proposed := validInterfaceTransition()
		mutate(&proposed)
		if err := ValidateTransition(transitionSeed(), proposed, PhaseInterface); err == nil {
			t.Fatal("planning identity mutation passed")
		}
	}
}

func TestPlanningTransitionCannotAddUserAuthority(t *testing.T) {
	proposed := validInterfaceTransition()
	proposed.Nodes[1].Authority = AuthorityUser
	proposed.Obligations[1].Authority = AuthorityUser
	if err := ValidateTransition(transitionSeed(), proposed, PhaseInterface); err == nil {
		t.Fatal("phase transition forged new user authority")
	}
}

func TestPlanningTransitionRejectsParasiticAndPreResolvedExpansionAuthority(t *testing.T) {
	proposed := validInterfaceTransition()
	proposed.Nodes = append(proposed.Nodes, Node{ID: "telemetry", Kind: NodeArtifact,
		Phase: PhaseInterface, State: NodeAccepted, Authority: AuthorityModel,
		Claim: ClaimEffect, Subject: "invent telemetry", RepositoryRevision: "repo",
		ProducedObligationIDs: []string{"o-telemetry"}, Interface: testInterfaceSpecification()})
	proposed.Obligations = append(proposed.Obligations, Obligation{ID: "o-telemetry",
		Claim: ClaimEffect, Statement: "emit telemetry", Authority: AuthorityModel,
		SourceNodeID: "telemetry", State: ObligationActive})
	proposed.Edges = append(proposed.Edges, Edge{From: "intent", To: "telemetry", Kind: EdgeGroundedIn})
	if err := ValidateTransition(transitionSeed(), proposed, PhaseInterface); err == nil {
		t.Fatal("zero-input parasitic obligation passed")
	}

	proposed = validInterfaceTransition()
	proposed.Expansions = []ExpansionRequest{{ID: "x-fake", Phase: PhaseInterface,
		Subject: "stdout", FrontierRevision: 2, ProgressMeasure: 1,
		TriggerNodeID: "interface", State: ExpansionResolved}}
	if err := ValidateTransition(transitionSeed(), proposed, PhaseInterface); err == nil {
		t.Fatal("newly inserted resolved expansion passed")
	}
}

func TestPlanningCorrectionRequiresSupersessionAndDescendantInvalidation(t *testing.T) {
	previous := validInterfaceTransition()
	proposed := previous
	proposed.Revision = 3
	proposed.Nodes = append([]Node(nil), previous.Nodes...)
	proposed.Nodes[1].State = NodeInvalidated
	proposed.Obligations = append([]Obligation(nil), previous.Obligations...)
	proposed.Obligations[1].State = ObligationSuperseded
	proposed.Obligations[1].SupersededByID = "o-corrected"
	sourceID := "source-interface-legacy-o-intent"
	sourceText := InterfaceSemanticCatalog("interface", *previous.Nodes[1].Interface)[sourceID].Text
	proposed.Nodes = append(proposed.Nodes, Node{ID: "corrected", Kind: NodeArtifact,
		Phase: PhaseSemantics, State: NodeAccepted, Authority: AuthorityModel,
		Claim: ClaimBehavior, Subject: "corrected output", RepositoryRevision: "repo",
		Semantics:             &ProgramSemanticsSpecification{Invariants: []SemanticInvariant{{ID: "invariant-output", Statement: sourceText, SourceID: sourceID}}},
		InputObligationIDs:    []string{"o-intent", "o-interface"},
		ProducedObligationIDs: []string{"o-corrected"}})
	proposed.Obligations = append(proposed.Obligations, Obligation{ID: "o-corrected",
		Claim: ClaimBehavior, Statement: "write exactly ok", Authority: AuthorityModel,
		SourceNodeID: "corrected", State: ObligationActive})
	proposed.Edges = append(append([]Edge(nil), previous.Edges...),
		Edge{From: "interface", To: "corrected", Kind: EdgeRefines},
		Edge{From: "intent", To: "corrected", Kind: EdgeGroundedIn})
	proposed.Dispositions = append(append([]Disposition(nil), previous.Dispositions...),
		Disposition{PhaseNodeID: "corrected", InputObligationID: "o-intent",
			Kind: DispositionPreserved, OutputObligationIDs: []string{"o-intent"},
			Evidence: "preserve the exact user request"},
		Disposition{PhaseNodeID: "corrected", InputObligationID: "o-interface",
			Kind: DispositionSuperseded, OutputObligationIDs: []string{"o-corrected"},
			Evidence: "correct the prior model interpretation"})
	if err := ValidateTransition(previous, proposed, PhaseSemantics); err != nil {
		t.Fatalf("audited correction rejected: %v", err)
	}
	stale := proposed
	stale.Nodes = append([]Node(nil), proposed.Nodes...)
	stale.Nodes[1].State = NodeAccepted
	if err := ValidateTransition(previous, stale, PhaseSemantics); err == nil {
		t.Fatal("correction left its superseded source accepted")
	}
}
