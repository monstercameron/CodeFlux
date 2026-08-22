package planning

import (
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"
)

// PIPE-139co. These tests cover the deterministic Plan Depth Controller --
// BuildPlanningProfile / SelectPlanningPhasesRuleID -- against the four
// properties the ticket names explicitly: determinism, minimum-phase
// selection, the minimality safety property (a high-uncertainty task cannot
// omit the phase that would resolve it), and that a later phase may add an
// interaction only when it preserves what an earlier phase already
// established. depth.go, screening.go, and rules.go already implement most
// of the underlying mechanism (BuildPlanningProfile, ApplyTrustedScreenings,
// the R38-PROV-002 rule registry); this file registers the controller as a
// rule and closes the specific test gaps PIPE-139co asks for by name.

// withFeatureStates starts from featureVector(EvidenceAbsent) -- a fully
// resolved, trusted feature vector -- and overrides exactly the named
// dimensions, keeping every FeatureEvidence field internally consistent
// (evidence text, its hash, and the Screened flag for Unknown states).
func withFeatureStates(states map[RiskDimension]EvidenceState) []FeatureEvidence {
	features := featureVector(EvidenceAbsent)
	for index := range features {
		state, overridden := states[features[index].Dimension]
		if !overridden {
			continue
		}
		features[index].State = state
		features[index].Evidence = "fixture evidence: " + string(features[index].Dimension) + " is " + string(state)
		features[index].ContentSHA256 = evidenceSHA(features[index].Evidence)
		features[index].Screened = state != EvidenceUnknown
	}
	return features
}

func TestPIPE139co_ControllerIsDeterministicAcrossRepeatedExecutions(t *testing.T) {
	frontier := SelectPlanningPhasesFrontier{Features: withFeatureStates(map[RiskDimension]EvidenceState{
		RiskPersistence: EvidencePresent,
		RiskSecurity:    EvidenceUnknown,
	})}
	firstProfile, firstHashes, err := ExecuteRegisteredRule[SelectPlanningPhasesFrontier, PlanningProfile](SelectPlanningPhasesRuleID, frontier)
	if err != nil {
		t.Fatalf("first execution: %v", err)
	}
	secondProfile, secondHashes, err := ExecuteRegisteredRule[SelectPlanningPhasesFrontier, PlanningProfile](SelectPlanningPhasesRuleID, frontier)
	if err != nil {
		t.Fatalf("second execution: %v", err)
	}
	if firstHashes != secondHashes {
		t.Fatalf("hashes diverged across identical frontiers: %+v vs %+v", firstHashes, secondHashes)
	}
	if firstHashes.InputHash == "" || firstHashes.OutputHash == "" || firstHashes.RuleHash == "" {
		t.Fatalf("a hash was left empty: %+v", firstHashes)
	}
	if !reflect.DeepEqual(firstProfile, secondProfile) {
		t.Fatalf("phase selection diverged across identical frontiers:\n%#v\nvs\n%#v", firstProfile, secondProfile)
	}

	ambient := 0
	pure, err := AssertRulePurity[SelectPlanningPhasesFrontier, PlanningProfile](SelectPlanningPhasesRuleID, frontier, func() { ambient++ })
	if err != nil {
		t.Fatalf("assert purity: %v", err)
	}
	if !pure {
		t.Fatal("select-planning-phases disagreed with itself across an unrelated ambient-state change")
	}
	if ambient != 1 {
		t.Fatalf("disturb was not invoked exactly once: ambient = %d", ambient)
	}
}

func TestPIPE139co_SimpleTaskSelectsFewerPhasesThanComplexTask(t *testing.T) {
	simpleProfile, err := BuildPlanningProfile(featureVector(EvidenceAbsent))
	if err != nil {
		t.Fatal(err)
	}
	if slices.Contains(simpleProfile.RequiredPhases, PhaseArchitecture) {
		t.Fatalf("a fully-absent task still selected architecture: %#v", simpleProfile.RequiredPhases)
	}

	complexProfile, err := BuildPlanningProfile(withFeatureStates(map[RiskDimension]EvidenceState{
		RiskState: EvidencePresent, RiskPersistence: EvidencePresent, RiskEffects: EvidencePresent,
		RiskSecurity: EvidencePresent, RiskConcurrency: EvidencePresent, RiskDependencies: EvidencePresent,
		RiskMigration: EvidencePresent, RiskCrossPackage: EvidencePresent, RiskBlastRadius: EvidencePresent,
	}))
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(complexProfile.RequiredPhases, PhaseArchitecture) {
		t.Fatalf("a materially risky task did not select architecture: %#v", complexProfile.RequiredPhases)
	}

	// The load-bearing claim: minimum selection is not "always select every
	// phase." A simple task must select strictly fewer phases than a
	// complex one, not merely a different or equal-sized set.
	if len(complexProfile.RequiredPhases) <= len(simpleProfile.RequiredPhases) {
		t.Fatalf("complex task did not select strictly more phases than simple: simple=%d complex=%d",
			len(simpleProfile.RequiredPhases), len(complexProfile.RequiredPhases))
	}
	if complexProfile.Complexity <= simpleProfile.Complexity {
		t.Fatalf("complex task classification did not exceed simple: simple=%d complex=%d",
			simpleProfile.Complexity, complexProfile.Complexity)
	}
}

// TestPIPE139co_HighUncertaintyCannotOmitPhaseThatResolvesIt is the
// minimality safety property fixture PIPE-139co asks be made explicit: a
// task whose uncertainty is high cannot have the phase that would discover
// the uncertain thing omitted from its required phases -- not merely as a
// side effect of how BuildPlanningProfile happens to construct one, but as
// an invariant Validate enforces on any profile, including a hostilely
// mutated one.
func TestPIPE139co_HighUncertaintyCannotOmitPhaseThatResolvesIt(t *testing.T) {
	features := withFeatureStates(map[RiskDimension]EvidenceState{RiskSecurity: EvidenceUnknown})
	profile, err := BuildPlanningProfile(features)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(profile.RequiredPhases, PhaseArchitecture) {
		t.Fatalf("unresolved security risk did not require the phase that resolves it: %#v", profile.RequiredPhases)
	}
	if !slices.Contains(profile.Screenings, RiskSecurity) {
		t.Fatalf("unresolved security risk was not scheduled for screening: %#v", profile.Screenings)
	}

	// Hostile mutation: simulate a bug, or a hand-built profile, that drops
	// the resolving phase while the risk it resolves is still unknown.
	// Validate must refuse this regardless of how the profile was produced.
	tampered := profile
	tampered.RequiredPhases = slices.DeleteFunc(append([]PhaseKind(nil), profile.RequiredPhases...),
		func(phase PhaseKind) bool { return phase == PhaseArchitecture })
	err = tampered.Validate()
	if !errors.Is(err, ErrPlanningProfileOmitsResolvingPhase) {
		t.Fatalf("got %v, want ErrPlanningProfileOmitsResolvingPhase", err)
	}
	if !strings.Contains(err.Error(), string(RiskSecurity)) {
		t.Fatalf("refusal did not name the omitted dimension: %v", err)
	}
}

// TestPIPE139co_ScreeningCannotSilentlyDropAnEstablishedRiskDetermination is
// the "permit later phases to add interactions" property from the other
// direction: expansion must be possible, but it must never let a later turn
// erase what an earlier phase already established (the PIPE-139cq
// monotonic-refinement rule this ticket composes with). ApplyTrustedScreenings
// already enforces this; this test proves it rejects the drop with a typed,
// dimension-naming error instead of silently accepting it.
func TestPIPE139co_ScreeningCannotSilentlyDropAnEstablishedRiskDetermination(t *testing.T) {
	body := "build a service that persists to SQLite"
	graph, err := NewSeed(SeedInput{GraphID: "screening-refusal", RepositoryRevision: "repo",
		RequirementRevision: 1, RequirementBody: body, RequirementSHA256: evidenceSHA(body)})
	if err != nil {
		t.Fatal(err)
	}

	// An earlier phase establishes RiskPersistence as Present.
	establishEvidence := "repository scan confirmed persistence: the requirement names SQLite explicitly"
	established, err := ApplyTrustedScreenings(graph, []FeatureEvidence{{
		Dimension: RiskPersistence, State: EvidencePresent, Evidence: establishEvidence,
		Origin: AuthorityRepository, SourceRevision: "repo", RuleVersion: "repo-risk-scan-v1",
		ContentSHA256: evidenceSHA(establishEvidence), Confidence: 100, Screened: true,
	}})
	if err != nil {
		t.Fatalf("establish persistence: %v", err)
	}
	if !slices.Contains(established.Profile.RequiredPhases, PhaseArchitecture) {
		t.Fatalf("established persistence did not require architecture: %#v", established.Profile.RequiredPhases)
	}

	// A later turn adds an interaction that tries to rewrite that
	// already-established determination back to Absent, i.e. it tries to
	// drop the obligation architecture exists to satisfy.
	dropEvidence := "a later turn wrongly claims no persistence is needed after all"
	_, err = ApplyTrustedScreenings(established, []FeatureEvidence{{
		Dimension: RiskPersistence, State: EvidenceAbsent, Evidence: dropEvidence,
		Origin: AuthorityRepository, SourceRevision: "repo", RuleVersion: "repo-risk-scan-v2",
		ContentSHA256: evidenceSHA(dropEvidence), Confidence: 100, Screened: true,
	}})
	if !errors.Is(err, ErrScreeningRewritesEstablishedRisk) {
		t.Fatalf("got %v, want ErrScreeningRewritesEstablishedRisk", err)
	}
	if !strings.Contains(err.Error(), string(RiskPersistence)) {
		t.Fatalf("refusal did not name the dimension it tried to drop: %v", err)
	}
}

func TestPIPE139co_UnknownControllerRuleVersionCannotExecute(t *testing.T) {
	unknown := RegisteredRuleID{ID: SelectPlanningPhasesRuleID.ID, Version: "v99-does-not-exist"}
	_, _, err := ExecuteRegisteredRule[SelectPlanningPhasesFrontier, PlanningProfile](unknown,
		SelectPlanningPhasesFrontier{Features: featureVector(EvidenceAbsent)})
	if !errors.Is(err, ErrRuleNotRegistered) {
		t.Fatalf("got %v, want ErrRuleNotRegistered", err)
	}
}

func TestPIPE139co_UnknownPhaseKindCannotBeSelected(t *testing.T) {
	profile, err := BuildPlanningProfile(featureVector(EvidenceAbsent))
	if err != nil {
		t.Fatal(err)
	}
	profile.RequiredPhases = append(append([]PhaseKind(nil), profile.RequiredPhases...), PhaseKind("not-a-registered-phase"))
	if err := profile.Validate(); err == nil {
		t.Fatal("an unregistered phase kind was accepted into the required-phase set")
	}
}
