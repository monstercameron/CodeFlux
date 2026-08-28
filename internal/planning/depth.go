package planning

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"slices"
	"strings"
)

type EvidenceState string

const (
	EvidencePresent EvidenceState = "present"
	EvidenceAbsent  EvidenceState = "absent-with-evidence"
	EvidenceUnknown EvidenceState = "unknown"
)

type RiskDimension string

const (
	RiskAmbiguity       RiskDimension = "ambiguity"
	RiskBehaviors       RiskDimension = "behavior-count"
	RiskBoundaries      RiskDimension = "boundary-count"
	RiskState           RiskDimension = "state"
	RiskPersistence     RiskDimension = "persistence"
	RiskEffects         RiskDimension = "effects"
	RiskInteraction     RiskDimension = "interaction"
	RiskSecurity        RiskDimension = "security"
	RiskConcurrency     RiskDimension = "concurrency"
	RiskDependencies    RiskDimension = "dependencies"
	RiskMigration       RiskDimension = "migration"
	RiskPerformance     RiskDimension = "performance"
	RiskNovelAlgorithm  RiskDimension = "novel-algorithm"
	RiskCrossPackage    RiskDimension = "cross-package"
	RiskBlastRadius     RiskDimension = "blast-radius"
	RiskReuse           RiskDimension = "reuse"
	RiskRequirementSize RiskDimension = "requirement-size"
	RiskAcceptance      RiskDimension = "acceptance-density"
)

var allRiskDimensions = []RiskDimension{
	RiskAmbiguity, RiskBehaviors, RiskBoundaries, RiskState, RiskPersistence,
	RiskEffects, RiskInteraction, RiskSecurity, RiskConcurrency, RiskDependencies,
	RiskMigration, RiskPerformance, RiskNovelAlgorithm, RiskCrossPackage,
	RiskBlastRadius, RiskReuse, RiskRequirementSize, RiskAcceptance,
}

// architectureTriggerDimensions are the risk dimensions whose presence, or
// whose unresolved uncertainty, makes PhaseArchitecture mandatory. This is
// the PIPE-139co Plan Depth Controller's minimality boundary: these
// dimensions are exactly the ones a task can carry without ever needing an
// architecture phase to resolve them (RiskAmbiguity, novel-algorithm risk,
// and similar dimensions stay inside the always-mandatory core phases), so
// this list is deliberately narrower than allRiskDimensions.
var architectureTriggerDimensions = []RiskDimension{
	RiskState, RiskPersistence, RiskEffects, RiskSecurity, RiskConcurrency,
	RiskDependencies, RiskMigration, RiskCrossPackage, RiskBlastRadius,
}

// ErrPlanningProfileOmitsResolvingPhase is returned by PlanningProfile.Validate
// when a material risk dimension is Present or still Unknown but the profile's
// RequiredPhases does not include the phase that would establish or resolve
// it. This is the minimality safety property PIPE-139co names explicitly: a
// controller may select fewer phases than the maximum, but it may never
// select so few that a known or unresolved material risk has no phase left
// to discover it in -- whether BuildPlanningProfile produced the profile or
// something else assembled or mutated one afterward.
var ErrPlanningProfileOmitsResolvingPhase = errors.New("planning: profile omits the phase that resolves a material risk")

type FeatureEvidence struct {
	Dimension      RiskDimension
	Concept        string `json:",omitempty"`
	State          EvidenceState
	Evidence       string
	Origin         AuthorityClass
	SourceRevision string
	RuleVersion    string
	ContentSHA256  string
	Confidence     uint8
	Screened       bool
}

type PlanningProfile struct {
	SchemaVersion   uint32
	Complexity      uint8
	Uncertainty     uint8
	RequiredPhases  []PhaseKind
	Screenings      []RiskDimension
	Features        []FeatureEvidence
	PhaseNodeBudget uint32
	RouteRiskFloor  uint8
}

func BuildPlanningProfile(features []FeatureEvidence) (PlanningProfile, error) {
	profile := PlanningProfile{
		SchemaVersion: GraphSchemaVersion,
		RequiredPhases: []PhaseKind{PhaseDepth, PhaseIntent, PhaseInterface,
			PhaseSemantics, PhaseBehavior, PhaseVerification, PhaseExecution},
		PhaseNodeBudget: 24,
	}
	canonical, err := canonicalFeatureVector(features)
	if err != nil {
		return PlanningProfile{}, err
	}
	profile.Features = canonical
	present, unknown := 0, 0
	for _, feature := range profile.Features {
		switch feature.State {
		case EvidencePresent:
			present++
		case EvidenceUnknown:
			unknown++
			if !feature.Screened {
				profile.Screenings = append(profile.Screenings, feature.Dimension)
			}
		}
		if feature.State == EvidencePresent && slices.Contains(architectureTriggerDimensions, feature.Dimension) &&
			!slices.Contains(profile.RequiredPhases, PhaseArchitecture) {
			profile.RequiredPhases = insertPhase(profile.RequiredPhases, PhaseArchitecture)
		}
	}
	// Unknown material boundaries are conservatively planned, not merely
	// listed for later screening. Trusted screening may later reduce uncertainty
	// but cannot make the initial graph skip architecture for unknown risk.
	for _, feature := range profile.Features {
		if feature.State == EvidenceUnknown && slices.Contains(architectureTriggerDimensions, feature.Dimension) &&
			!slices.Contains(profile.RequiredPhases, PhaseArchitecture) {
			profile.RequiredPhases = insertPhase(profile.RequiredPhases, PhaseArchitecture)
		}
	}
	profile.Complexity = uint8(min(9, 1+(present+unknown)/2))
	profile.Uncertainty = uint8((unknown * 100) / len(allRiskDimensions))
	profile.RouteRiskFloor = 1
	if unknown > 0 || present >= 4 {
		profile.RouteRiskFloor = 2
	}
	if unknown >= len(allRiskDimensions)/2 || present >= 10 {
		profile.RouteRiskFloor = 3
	}
	minimumBudget := len(profile.RequiredPhases) + len(profile.Screenings) + 4
	if minimumBudget > int(profile.PhaseNodeBudget) {
		profile.PhaseNodeBudget = uint32(minimumBudget)
	}
	return profile, profile.Validate()
}

func (profile PlanningProfile) Validate() error {
	if profile.SchemaVersion != GraphSchemaVersion || profile.Complexity == 0 ||
		profile.Complexity > 9 || profile.Uncertainty > 100 || profile.PhaseNodeBudget == 0 ||
		profile.RouteRiskFloor == 0 || profile.RouteRiskFloor > 3 {
		return errors.New("planning profile identity or bounds are invalid")
	}
	if err := validateFeatureVector(profile.Features); err != nil {
		return err
	}
	for _, required := range []PhaseKind{PhaseDepth, PhaseIntent, PhaseInterface,
		PhaseSemantics, PhaseBehavior, PhaseVerification, PhaseExecution} {
		if !slices.Contains(profile.RequiredPhases, required) {
			return fmt.Errorf("planning profile omits mandatory phase %q", required)
		}
	}
	if !slices.IsSortedFunc(profile.RequiredPhases, func(left, right PhaseKind) int {
		return phaseRank(left) - phaseRank(right)
	}) {
		return errors.New("planning profile phases are not canonically ordered")
	}
	seenPhase := map[PhaseKind]bool{}
	for _, phase := range profile.RequiredPhases {
		if phaseRank(phase) < 0 || seenPhase[phase] {
			return fmt.Errorf("planning profile has invalid or duplicate phase %q", phase)
		}
		seenPhase[phase] = true
	}
	seenScreening := map[RiskDimension]bool{}
	for _, screening := range profile.Screenings {
		if seenScreening[screening] {
			return fmt.Errorf("duplicate planning screening %q", screening)
		}
		seenScreening[screening] = true
	}
	for _, feature := range profile.Features {
		if feature.State == EvidenceUnknown && !feature.Screened && !seenScreening[feature.Dimension] {
			return fmt.Errorf("unknown risk %q has no screening", feature.Dimension)
		}
		if (feature.State != EvidenceUnknown || feature.Screened) && seenScreening[feature.Dimension] {
			return fmt.Errorf("known risk %q has a spurious screening", feature.Dimension)
		}
		// Minimality safety property (PIPE-139co): a material risk that is
		// established (Present) or still unresolved (Unknown) always has a
		// phase left in RequiredPhases capable of discovering or resolving
		// it. This holds regardless of how the profile was assembled, so a
		// hand-built or hand-mutated profile is held to the same rule as one
		// BuildPlanningProfile produced.
		if feature.State != EvidenceAbsent && slices.Contains(architectureTriggerDimensions, feature.Dimension) &&
			!slices.Contains(profile.RequiredPhases, PhaseArchitecture) {
			return fmt.Errorf("%w: %q", ErrPlanningProfileOmitsResolvingPhase, feature.Dimension)
		}
	}
	if int(profile.PhaseNodeBudget) < len(profile.RequiredPhases)+len(profile.Screenings) {
		return errors.New("planning profile budget cannot hold its minimum graph")
	}
	return nil
}

func validateFeatureVector(features []FeatureEvidence) error {
	if len(features) != len(allRiskDimensions) {
		return fmt.Errorf("planning feature vector has %d dimensions, want %d", len(features), len(allRiskDimensions))
	}
	seen := map[RiskDimension]bool{}
	for index, feature := range features {
		if !slices.Contains(allRiskDimensions, feature.Dimension) || seen[feature.Dimension] ||
			!slices.Contains([]EvidenceState{EvidencePresent, EvidenceAbsent, EvidenceUnknown}, feature.State) ||
			strings.TrimSpace(feature.Evidence) == "" || !validAuthority(feature.Origin) || feature.Origin == AuthorityModel ||
			cleanID(feature.SourceRevision) == "" || cleanID(feature.RuleVersion) == "" ||
			len(feature.ContentSHA256) != 64 || strings.Trim(feature.ContentSHA256, "0123456789abcdef") != "" ||
			feature.Confidence > 100 || evidenceSHA(feature.Evidence) != feature.ContentSHA256 {
			return fmt.Errorf("planning feature %q is invalid", feature.Dimension)
		}
		if feature.Dimension != allRiskDimensions[index] {
			return errors.New("planning feature vector is not canonically ordered")
		}
		seen[feature.Dimension] = true
	}
	return nil
}

func evidenceSHA(value string) string {
	sum := sha256.Sum256([]byte(value))
	return hex.EncodeToString(sum[:])
}

func canonicalFeatureVector(features []FeatureEvidence) ([]FeatureEvidence, error) {
	if len(features) != len(allRiskDimensions) {
		return nil, fmt.Errorf("planning feature vector has %d dimensions, want %d", len(features), len(allRiskDimensions))
	}
	indexed := map[RiskDimension]FeatureEvidence{}
	for _, feature := range features {
		if _, duplicate := indexed[feature.Dimension]; duplicate {
			return nil, fmt.Errorf("planning feature %q is duplicated", feature.Dimension)
		}
		indexed[feature.Dimension] = feature
	}
	canonical := make([]FeatureEvidence, 0, len(allRiskDimensions))
	for _, dimension := range allRiskDimensions {
		feature, ok := indexed[dimension]
		if !ok {
			return nil, fmt.Errorf("planning feature %q is missing", dimension)
		}
		if feature.Concept == "" {
			feature.Concept = riskConcept(dimension)
		}
		canonical = append(canonical, feature)
	}
	if err := validateFeatureVector(canonical); err != nil {
		return nil, err
	}
	return canonical, nil
}

func riskConcept(dimension RiskDimension) string {
	if concept := map[RiskDimension]string{
		RiskBoundaries:     "independent-component-boundary-count",
		RiskState:          "ephemeral-algorithmic-state",
		RiskPersistence:    "durable-persistent-state",
		RiskEffects:        "external-side-effect-risk",
		RiskInteraction:    "interaction-grammar-complexity",
		RiskPerformance:    "explicit-complexity-or-resource-contract",
		RiskNovelAlgorithm: "specialized-algorithm-contract",
	}[dimension]; concept != "" {
		return concept
	}
	return string(dimension)
}

func insertPhase(phases []PhaseKind, added PhaseKind) []PhaseKind {
	result := append(append([]PhaseKind(nil), phases...), added)
	slices.SortFunc(result, func(left, right PhaseKind) int { return phaseRank(left) - phaseRank(right) })
	return result
}

// RequireFullCascadeAudit strengthens an already-screened profile for an
// explicit audit run. Routine production profiles may omit architecture, but
// CODEFLUX_ADAPTIVE_PLANNER_STAGE_AUDIT=full promises that every phase is
// exercised; silently skipping architecture makes that label false and leaves
// the deterministic behavior projection without its declared predecessor.
func RequireFullCascadeAudit(graph Graph) (Graph, error) {
	if err := graph.Validate(); err != nil {
		return Graph{}, err
	}
	if slices.Contains(graph.Profile.RequiredPhases, PhaseArchitecture) {
		return graph, nil
	}
	result := graph
	result.Revision++
	profile := *graph.Profile
	profile.RequiredPhases = insertPhase(append([]PhaseKind(nil), graph.Profile.RequiredPhases...), PhaseArchitecture)
	profile.Features = append([]FeatureEvidence(nil), graph.Profile.Features...)
	profile.Screenings = append([]RiskDimension(nil), graph.Profile.Screenings...)
	minimumBudget := len(profile.RequiredPhases) + len(profile.Screenings) + 4
	if minimumBudget > int(profile.PhaseNodeBudget) {
		profile.PhaseNodeBudget = uint32(minimumBudget)
		result.MaxPhaseNodes = profile.PhaseNodeBudget
	}
	result.Profile = &profile
	return result, result.Validate()
}
