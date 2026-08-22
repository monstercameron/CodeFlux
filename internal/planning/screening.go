package planning

import (
	"errors"
	"fmt"
	"slices"
)

// ErrScreeningRewritesEstablishedRisk is returned by ApplyTrustedScreenings
// when a caller tries to resolve a dimension the graph already established
// as Present or Absent. Screening may only turn EvidenceUnknown into a
// decided state; it can never overwrite what an earlier phase already
// accepted, which is exactly the obligation-preservation rule PIPE-139cq
// names for phases a later turn adds. The error names the offending
// dimension via %q so a caller can report precisely what it tried to drop.
var ErrScreeningRewritesEstablishedRisk = errors.New("planning: screening rewrites an established risk")

// ApplyTrustedScreenings is a coordinator boundary separate from provider
// transitions. It only resolves unknown dimensions and deterministically
// rebuilds the profile, so discoveries can expand phases and route floors.
func ApplyTrustedScreenings(graph Graph, screened []FeatureEvidence) (Graph, error) {
	if err := graph.Validate(); err != nil {
		return Graph{}, err
	}
	if len(screened) == 0 {
		return Graph{}, errors.New("no depth screenings supplied")
	}
	features := append([]FeatureEvidence(nil), graph.Profile.Features...)
	seen := map[RiskDimension]bool{}
	for _, update := range screened {
		if seen[update.Dimension] || !update.Screened || update.Origin == AuthorityModel ||
			update.RuleVersion == DepthRuleVersion || evidenceSHA(update.Evidence) != update.ContentSHA256 {
			return Graph{}, fmt.Errorf("untrusted screening for %q", update.Dimension)
		}
		index := slices.IndexFunc(features, func(feature FeatureEvidence) bool { return feature.Dimension == update.Dimension })
		if index < 0 || features[index].State != EvidenceUnknown {
			return Graph{}, fmt.Errorf("%w: %q", ErrScreeningRewritesEstablishedRisk, update.Dimension)
		}
		features[index] = update
		seen[update.Dimension] = true
	}
	profile, err := BuildPlanningProfile(features)
	if err != nil {
		return Graph{}, err
	}
	refined := graph
	refined.Revision++
	refined.Profile, refined.MaxPhaseNodes = &profile, profile.PhaseNodeBudget
	return refined, refined.Validate()
}
