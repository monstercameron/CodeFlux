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
	// PIPE-148d. The digest is sliced to twelve characters below to build the
	// promoted node's identity. Nothing here checked its length, so a short
	// stored value panicked with an out-of-range slice -- and this runs inside
	// a storage transaction, which turns a bad row into a crashed run rather
	// than into a typed refusal somebody can act on.
	//
	// Today's callers pass values already checked by validPlanningSHA, so this
	// is latent rather than live. That is the reason to fix it now and not the
	// reason to leave it: a boundary that is safe only because of what its
	// current callers happen to do is one new caller away from a panic, and the
	// check costs nothing.
	if !validPromotionDigest(evidence.SHA256) {
		return Graph{}, fmt.Errorf(
			"verification promotion evidence digest %q is not a 64-character hex sha256",
			evidence.SHA256)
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
			Strategy: source.Verification.Strategy, BehaviorUnitIDs: append([]string(nil), source.Verification.BehaviorUnitIDs...), SemanticRelationIDs: append([]string(nil), source.Verification.SemanticRelationIDs...), SourceIDs: append([]string(nil), source.Verification.SourceIDs...), UnresolvedExclusionIDs: append([]string(nil), source.Verification.UnresolvedExclusionIDs...), OracleBindings: append([]VerificationOracleBinding(nil), source.Verification.OracleBindings...), Assertions: append([]VerificationAssertion(nil), source.Verification.Assertions...), ContractAssertions: append([]VerificationContractAssertion(nil), source.Verification.ContractAssertions...)},
		Derivation: &CoordinatorDerivation{RuleID: evidence.RuleID, RuleVersion: evidence.RuleVersion,
			SourceNodeID: source.ID, EvidenceID: evidence.ID, EvidenceSHA: evidence.SHA256}})
	promoted.Edges = append(append([]Edge(nil), graph.Edges...), Edge{From: source.ID, To: id, Kind: EdgeDerives})
	for _, obligationID := range source.InputObligationIDs {
		promoted.Dispositions = append(promoted.Dispositions, DerivedDisposition(id, obligationID,
			DispositionPreserved, []string{obligationID}, "trusted coordinator verification promotion",
			[]string{source.ID, evidence.ID, obligationID}, evidence.RuleID+"-"+evidence.RuleVersion))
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

// validPromotionDigest reports whether a digest is a full lowercase hex
// sha256, which is what the identity derivation assumes (PIPE-148d).
//
// It checks the whole string rather than only the length it slices. A
// 64-character value that is not hex would survive a length check and produce
// a node identity containing whatever the caller supplied, which is a worse
// outcome than the panic this replaces: the panic stops; a malformed identity
// propagates.
func validPromotionDigest(digest string) bool {
	if len(digest) != 64 {
		return false
	}
	for index := 0; index < len(digest); index++ {
		character := digest[index]
		if (character < '0' || character > '9') && (character < 'a' || character > 'f') {
			return false
		}
	}
	return true
}
