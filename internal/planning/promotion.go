package planning

import (
	"errors"
	"fmt"
	"slices"
)

type TrustedEvidence struct {
	ID           string
	SHA256       string
	OracleClass  OracleClass
	RuleID       string
	RuleVersion  string
	SourceNodeID string
}

var trustedPromotionRules = map[string]map[string]OracleClass{
	"promote-exact-acceptance":   {"v1": OracleAcceptance},
	"promote-repository-test":    {"v1": OracleRepositoryTest},
	"promote-coordinator-rule":   {"v1": OracleCoordinatorRule},
	"promote-independent-review": {"v1": OracleIndependentReview},
}

// PromoteVerification is a coordinator-only boundary: it derives the target
// specification from trusted evidence and the retained model proposal. No
// target node fields are accepted from a provider.
func PromoteVerification(graph Graph, evidence TrustedEvidence) (Graph, error) {
	if err := graph.Validate(); err != nil {
		return Graph{}, err
	}
	sourceIndex := slices.IndexFunc(graph.Nodes, func(node Node) bool { return node.ID == evidence.SourceNodeID })
	if sourceIndex < 0 {
		return Graph{}, errors.New("verification promotion source is missing")
	}
	source := graph.Nodes[sourceIndex]
	if trustedPromotionRules[evidence.RuleID][evidence.RuleVersion] != evidence.OracleClass {
		return Graph{}, errors.New("verification promotion rule or version is not trusted")
	}
	if source.Kind != NodeVerification || !slices.Contains([]AuthorityClass{AuthorityModel, AuthorityCoordinator}, source.Authority) || source.State != NodeAccepted ||
		source.Verification == nil || source.Verification.OracleClass != OracleImplementationCandidate || !slices.Contains([]uint32{3, 6}, source.Verification.SchemaVersion) {
		return Graph{}, errors.New("verification promotion evidence does not match its proposal")
	}
	promoted := graph
	promoted.Revision++
	promoted.Nodes = append([]Node(nil), graph.Nodes...)
	id := fmt.Sprintf("%s-promoted-%s", source.ID, evidence.SHA256[:12])
	promoted.Nodes = append(promoted.Nodes, Node{ID: id, Kind: NodeVerification, Phase: PhaseVerification,
		State: NodeAccepted, Authority: AuthorityCoordinator, Claim: ClaimVerification,
		Subject: source.Subject, RepositoryRevision: graph.RepositoryRevision,
		InputObligationIDs: append([]string(nil), source.InputObligationIDs...),
		Verification: &VerificationSpecification{OracleClass: evidence.OracleClass, EvidenceID: evidence.ID,
			SchemaVersion: 4, Positive: source.Verification.Positive, Negative: source.Verification.Negative,
			Strategy: source.Verification.Strategy, BehaviorUnitIDs: append([]string(nil), source.Verification.BehaviorUnitIDs...), SemanticRelationIDs: append([]string(nil), source.Verification.SemanticRelationIDs...), SourceIDs: append([]string(nil), source.Verification.SourceIDs...), UnresolvedExclusionIDs: append([]string(nil), source.Verification.UnresolvedExclusionIDs...), OracleBindings: append([]VerificationOracleBinding(nil), source.Verification.OracleBindings...), Assertions: append([]VerificationAssertion(nil), source.Verification.Assertions...), RequirementAssertions: append([]VerificationRequirementAssertion(nil), source.Verification.RequirementAssertions...)},
		Derivation: &CoordinatorDerivation{RuleID: evidence.RuleID, RuleVersion: evidence.RuleVersion,
			SourceNodeID: source.ID, EvidenceID: evidence.ID, EvidenceSHA: evidence.SHA256}})
	promoted.Edges = append(append([]Edge(nil), graph.Edges...), Edge{From: source.ID, To: id, Kind: EdgeDerives})
	for _, obligationID := range source.InputObligationIDs {
		promoted.Dispositions = append(promoted.Dispositions, Disposition{PhaseNodeID: id,
			InputObligationID: obligationID, Kind: DispositionPreserved,
			OutputObligationIDs: []string{obligationID}, Evidence: "trusted coordinator verification promotion"})
		for index := range promoted.Obligations {
			if promoted.Obligations[index].ID == obligationID {
				promoted.Obligations[index].OracleProvenanceID = id
			}
		}
		for _, obligation := range promoted.Obligations {
			if obligation.ID == obligationID {
				promoted.Edges = append(promoted.Edges, Edge{From: obligation.SourceNodeID, To: id, Kind: EdgeVerifiedBy})
			}
		}
	}
	return promoted, promoted.Validate()
}
