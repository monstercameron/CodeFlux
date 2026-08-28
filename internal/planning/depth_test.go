package planning

import (
	"slices"
	"testing"
)

func featureVector(defaultState EvidenceState) []FeatureEvidence {
	features := make([]FeatureEvidence, 0, len(allRiskDimensions))
	for _, dimension := range allRiskDimensions {
		evidence := "fixture evidence"
		features = append(features, FeatureEvidence{
			Dimension: dimension, State: defaultState, Evidence: evidence,
			Origin: AuthorityCoordinator, SourceRevision: "repo-test", RuleVersion: "depth-v1",
			ContentSHA256: evidenceSHA(evidence), Confidence: 100, Screened: true,
		})
	}
	return features
}

func TestDepthProfileAlwaysInventoriesInterfaceAndScreensUnknownRisk(t *testing.T) {
	features := featureVector(EvidenceAbsent)
	features[3].State = EvidenceUnknown
	features[3].Screened = false
	features[3].Evidence = "state semantics are not established by intake"
	features[3].ContentSHA256 = evidenceSHA(features[3].Evidence)
	profile, err := BuildPlanningProfile(features)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(profile.RequiredPhases, PhaseInterface) {
		t.Fatal("mandatory interface inventory disappeared")
	}
	if !slices.Contains(profile.Screenings, RiskState) || profile.Uncertainty == 0 {
		t.Fatalf("unknown state was not screened: %#v", profile)
	}
}

func TestDepthProfileAddsArchitectureForMaterialBoundaries(t *testing.T) {
	features := featureVector(EvidenceAbsent)
	for index := range features {
		if features[index].Dimension == RiskPersistence {
			features[index].State = EvidencePresent
			features[index].Evidence = "request explicitly says persist to SQLite"
			features[index].ContentSHA256 = evidenceSHA(features[index].Evidence)
		}
	}
	profile, err := BuildPlanningProfile(features)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(profile.RequiredPhases, PhaseArchitecture) {
		t.Fatal("explicit persistence did not require architecture")
	}
}

func TestTrustedScreeningAdaptivelyAddsArchitectureAndRaisesRouteFloor(t *testing.T) {
	body := "build a service"
	graph, err := NewSeed(SeedInput{GraphID: "adaptive", RepositoryRevision: "repo", RequirementRevision: 1,
		RequirementBody: body, RequirementSHA256: evidenceSHA(body)})
	if err != nil {
		t.Fatal(err)
	}
	evidence := "repository scan found shared persistence and concurrency"
	updates := []FeatureEvidence{}
	for _, dimension := range []RiskDimension{RiskPersistence, RiskConcurrency} {
		updates = append(updates, FeatureEvidence{Dimension: dimension, State: EvidencePresent,
			Evidence: evidence, Origin: AuthorityRepository, SourceRevision: "repo", RuleVersion: "repo-risk-scan-v1",
			ContentSHA256: evidenceSHA(evidence), Confidence: 100, Screened: true})
	}
	refined, err := ApplyTrustedScreenings(graph, updates)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(refined.Profile.RequiredPhases, PhaseArchitecture) || refined.Profile.RouteRiskFloor < 2 || refined.Revision != 2 {
		t.Fatalf("adaptive profile = %#v", refined.Profile)
	}
}

func TestDepthProfileCannotSilentlyOmitADimension(t *testing.T) {
	features := featureVector(EvidenceAbsent)
	if _, err := BuildPlanningProfile(features[:len(features)-1]); err == nil {
		t.Fatal("incomplete feature vector passed")
	}
	features[0].Evidence = ""
	if _, err := BuildPlanningProfile(features); err == nil {
		t.Fatal("absence without evidence passed")
	}
}

func TestMaximumUncertaintyRaisesRouteAndFitsItsScreenings(t *testing.T) {
	profile, err := BuildPlanningProfile(featureVector(EvidenceUnknown))
	if err != nil {
		t.Fatal(err)
	}
	if profile.Complexity < 8 || profile.RouteRiskFloor != 3 {
		t.Fatalf("maximum uncertainty under-routed: %#v", profile)
	}
	if int(profile.PhaseNodeBudget) < len(profile.RequiredPhases)+len(profile.Screenings) {
		t.Fatalf("budget %d cannot fit %d phases/screens", profile.PhaseNodeBudget,
			len(profile.RequiredPhases)+len(profile.Screenings))
	}
}

func TestDepthProfileCanonicalizesInputAndRejectsMalformedSchedules(t *testing.T) {
	features := featureVector(EvidenceAbsent)
	slices.Reverse(features)
	profile, err := BuildPlanningProfile(features)
	if err != nil {
		t.Fatal(err)
	}
	for index, feature := range profile.Features {
		if feature.Dimension != allRiskDimensions[index] {
			t.Fatal("feature order was not canonicalized")
		}
	}
	profile.RequiredPhases = append(profile.RequiredPhases, PhaseExecution)
	if err := profile.Validate(); err == nil {
		t.Fatal("duplicate required phase passed")
	}
	profile, err = BuildPlanningProfile(featureVector(EvidenceAbsent))
	if err != nil {
		t.Fatal(err)
	}
	profile.Screenings = []RiskDimension{RiskSecurity}
	if err := profile.Validate(); err == nil {
		t.Fatal("known risk received a spurious screening")
	}
}

func TestFullCascadeAuditAddsArchitectureWithoutInventingRisk(t *testing.T) {
	body := "print one fixed line"
	graph, err := NewSeed(SeedInput{GraphID: "full-audit", RepositoryRevision: "repo", RequirementRevision: 1,
		RequirementBody: body, RequirementSHA256: evidenceSHA(body)})
	if err != nil {
		t.Fatal(err)
	}
	profile, err := BuildPlanningProfile(featureVector(EvidenceAbsent))
	if err != nil {
		t.Fatal(err)
	}
	graph.Profile, graph.MaxPhaseNodes = &profile, profile.PhaseNodeBudget
	if slices.Contains(graph.Profile.RequiredPhases, PhaseArchitecture) {
		t.Fatal("routine profile unexpectedly required architecture before audit strengthening")
	}
	audited, err := RequireFullCascadeAudit(graph)
	if err != nil || !slices.Contains(audited.Profile.RequiredPhases, PhaseArchitecture) || audited.Revision != graph.Revision+1 {
		t.Fatalf("full audit profile=%#v err=%v", audited.Profile, err)
	}
	for _, feature := range audited.Profile.Features {
		if feature.State != EvidenceAbsent {
			t.Fatalf("audit strengthening invented risk evidence: %#v", feature)
		}
	}
}
