package planning

import "testing"

func TestVerificationPromotionRejectsOracleClassLaundering(t *testing.T) {
	graph := validPlanningGraph()
	graph.Nodes = append(graph.Nodes, Node{ID: "candidate", Kind: NodeVerification,
		Phase: PhaseVerification, State: NodeAccepted, Authority: AuthorityModel,
		Claim: ClaimVerification, Subject: "candidate", RepositoryRevision: graph.RepositoryRevision,
		InputObligationIDs: []string{"o-intent", "o-interface"}, Verification: &VerificationSpecification{
			OracleClass: OracleImplementationCandidate, EvidenceID: "candidate", Positive: true}})
	graph.Edges = append(graph.Edges, Edge{From: "n-intent", To: "candidate", Kind: EdgeGroundedIn})
	graph.Dispositions = append(graph.Dispositions,
		Disposition{PhaseNodeID: "candidate", InputObligationID: "o-intent", Kind: DispositionPreserved, OutputObligationIDs: []string{"o-intent"}, Evidence: "candidate"},
		Disposition{PhaseNodeID: "candidate", InputObligationID: "o-interface", Kind: DispositionPreserved, OutputObligationIDs: []string{"o-interface"}, Evidence: "candidate"})
	_, err := PromoteVerification(graph, TrustedEvidence{ID: "acceptance", SHA256: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
		OracleClass: OracleAcceptance, RuleID: "promote-exact-acceptance", RuleVersion: "v1", SourceNodeID: "candidate"})
	if err == nil {
		t.Fatal("implementation candidate was laundered into acceptance authority")
	}
}

func TestVerificationSpecificationRejectsEmptyCoverage(t *testing.T) {
	graph := validPlanningGraph()
	graph.Nodes = append(graph.Nodes, Node{ID: "empty", Kind: NodeVerification, Phase: PhaseVerification,
		State: NodeAccepted, Authority: AuthorityModel, Claim: ClaimVerification, Subject: "empty",
		RepositoryRevision: graph.RepositoryRevision, InputObligationIDs: []string{"o-intent"},
		Verification: &VerificationSpecification{OracleClass: OracleAcceptance, EvidenceID: "acceptance"}})
	graph.Edges = append(graph.Edges, Edge{From: "n-intent", To: "empty", Kind: EdgeGroundedIn})
	graph.Dispositions = append(graph.Dispositions, Disposition{PhaseNodeID: "empty", InputObligationID: "o-intent",
		Kind: DispositionPreserved, OutputObligationIDs: []string{"o-intent"}, Evidence: "empty"})
	if err := graph.Validate(); err == nil {
		t.Fatal("verification with no positive or negative coverage passed")
	}
}
