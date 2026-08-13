package planning

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
)

const DepthRuleVersion = "adaptive-depth-v1"

type SeedInput struct {
	GraphID             string
	RepositoryRevision  string
	RequirementRevision uint64
	RequirementBody     string
	RequirementSHA256   string
}

// NewSeed is the only constructor for initial user/coordinator authority.
// Storage supplies it from the immutable requirement row; providers never do.
func NewSeed(input SeedInput) (Graph, error) {
	if cleanID(input.GraphID) == "" || cleanID(input.RepositoryRevision) == "" ||
		input.RequirementRevision == 0 || strings.TrimSpace(input.RequirementBody) == "" {
		return Graph{}, errors.New("planning seed identity is invalid")
	}
	sum := sha256.Sum256([]byte(input.RequirementBody))
	digest := hex.EncodeToString(sum[:])
	if digest != input.RequirementSHA256 {
		return Graph{}, errors.New("planning seed requirement hash is stale")
	}
	profile, err := ConservativePlanningProfile(fmt.Sprintf("requirement-%d", input.RequirementRevision), digest)
	if err != nil {
		return Graph{}, err
	}
	graph := Graph{SchemaVersion: GraphSchemaVersion, ID: input.GraphID, Revision: 1,
		RepositoryRevision: input.RepositoryRevision, RequirementRevision: input.RequirementRevision,
		MaxPhaseNodes: profile.PhaseNodeBudget, Profile: &profile,
		Nodes: []Node{{ID: "intent-1", Kind: NodeArtifact, Phase: PhaseIntent, State: NodeAccepted,
			Authority: AuthorityUser, Claim: ClaimIntent, Subject: input.RequirementBody,
			RepositoryRevision: input.RepositoryRevision, ProducedObligationIDs: []string{"intent-obligation-1"}}},
		Obligations: []Obligation{{ID: "intent-obligation-1", Claim: ClaimIntent,
			Statement: input.RequirementBody, Authority: AuthorityUser, SourceNodeID: "intent-1", State: ObligationActive}}}
	return graph, graph.Validate()
}

func ConservativePlanningProfile(sourceRevision, contentSHA string) (PlanningProfile, error) {
	features := make([]FeatureEvidence, 0, len(allRiskDimensions))
	for _, dimension := range allRiskDimensions {
		evidence := "not yet established by deterministic intake; mandatory screening"
		features = append(features, FeatureEvidence{Dimension: dimension, State: EvidenceUnknown,
			Evidence: evidence,
			Origin:   AuthorityCoordinator, SourceRevision: sourceRevision,
			RuleVersion: DepthRuleVersion, ContentSHA256: evidenceSHA(evidence), Confidence: 0, Screened: false})
	}
	return BuildPlanningProfile(features)
}

func (graph Graph) NextRequiredPhase() (PhaseKind, bool) {
	phase, _, ok := graph.NextRequiredWork()
	return phase, ok
}

func (graph Graph) NextRequiredWork() (PhaseKind, string, bool) {
	if graph.Profile == nil {
		return "", "", false
	}
	if len(graph.Profile.Screenings) > 0 {
		return PhaseDepth, "mandatory-risk-screening", true
	}
	for _, expansion := range graph.Expansions {
		if expansion.State == ExpansionRequested {
			return expansion.Phase, expansion.Subject, true
		}
	}
	completed := map[PhaseKind]bool{PhaseDepth: true}
	for _, node := range graph.Nodes {
		if node.State == NodeAccepted {
			completed[node.Phase] = true
		}
	}
	for _, phase := range graph.Profile.RequiredPhases {
		if !completed[phase] {
			return phase, "", true
		}
	}
	return "", "", false
}
