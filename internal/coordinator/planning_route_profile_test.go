package coordinator

import (
	"strings"
	"testing"

	"codeflux.dev/codeflux/internal/pipeline"
)

// TestR38ROUTE001_SevenDimensionsAreIndependent proves the seven dimensions
// vary independently of one another: setting one true never flips another,
// and Weight counts exactly the dimensions actually set regardless of which
// ones they are.
func TestR38ROUTE001_SevenDimensionsAreIndependent(t *testing.T) {
	for _, dimension := range allPlanningRouteDimensions {
		profile := PlanningRouteProfile{}
		profile.set(dimension, true)
		if profile.Weight() != 1 {
			t.Fatalf("setting only %q produced weight %d, want 1", dimension, profile.Weight())
		}
		present := profile.Present()
		if len(present) != 1 || present[0] != dimension {
			t.Fatalf("setting only %q produced Present() = %v", dimension, present)
		}
		for _, other := range allPlanningRouteDimensions {
			if other == dimension {
				continue
			}
			if profile.Dimensions()[other] {
				t.Fatalf("setting %q also set unrelated dimension %q", dimension, other)
			}
		}
	}
	if len(allPlanningRouteDimensions) != 7 {
		t.Fatalf("expected exactly seven route dimensions, got %d", len(allPlanningRouteDimensions))
	}
}

// TestR38ROUTE001_EqualWeightProfilesDisagreeOnElevation is the structural
// proof that a scalar cannot round-trip through the profile: two profiles
// carrying the same Weight can require different routes, because
// RequiresElevatedRoute answers a question Weight alone cannot -- which
// dimensions, not how many.
func TestR38ROUTE001_EqualWeightProfilesDisagreeOnElevation(t *testing.T) {
	harmless := PlanningRouteProfile{Ambiguity: true, Control: true}
	elevated := PlanningRouteProfile{Security: true, IO: true}
	if harmless.Weight() != elevated.Weight() {
		t.Fatalf("fixture profiles must share a weight to prove the point: %d vs %d",
			harmless.Weight(), elevated.Weight())
	}
	if harmless.RequiresElevatedRoute() {
		t.Fatalf("ambiguity+control profile wrongly required an elevated route: %+v", harmless)
	}
	if !elevated.RequiresElevatedRoute() {
		t.Fatalf("security+io profile failed to require an elevated route: %+v", elevated)
	}
	// A scalar reconstruction attempt: if Weight alone determined the route,
	// these two would be indistinguishable. They are not.
	if harmless.RequiresElevatedRoute() == elevated.RequiresElevatedRoute() {
		t.Fatalf("equal-weight profiles collapsed to the same routing answer; the scalar round-tripped")
	}
}

// TestR38ROUTE001_ArchitectureAloneAlsoRequiresElevation confirms the second
// elevation-triggering dimension, independent of security, so a
// single-dimension profile is enough on either axis.
func TestR38ROUTE001_ArchitectureAloneAlsoRequiresElevation(t *testing.T) {
	profile := PlanningRouteProfile{Architecture: true}
	if !profile.RequiresElevatedRoute() {
		t.Fatalf("architecture-only profile did not require an elevated route: %+v", profile)
	}
	if profile.Weight() != 1 {
		t.Fatalf("architecture-only profile weight = %d, want 1", profile.Weight())
	}
}

// TestR38ROUTE001_DerivedProfileMatchesRequirementText exercises
// DerivePlanningRouteProfile against requirement text naming each
// dimension's keywords, confirming derivation reaches every dimension.
func TestR38ROUTE001_DerivedProfileMatchesRequirementText(t *testing.T) {
	profile := DerivePlanningRouteProfile(
		"This is unclear and TBD. Persist sessions to a database. Retry with " +
			"a state machine. Read from stdin and write to stdout over http. " +
			"Respect a rate limit and memory limit. Store a credential and " +
			"encrypt it. Define a service boundary between two microservices.")
	want := PlanningRouteProfile{
		Ambiguity: true, State: true, Control: true, IO: true,
		Resource: true, Security: true, Architecture: true,
	}
	if profile != want {
		t.Fatalf("derived profile = %+v, want %+v", profile, want)
	}
}

// TestR38ROUTE001_DerivedProfileIsEmptyForPlainText confirms a requirement
// naming none of the seven dimensions' keywords derives an all-false
// profile rather than guessing a dimension into presence.
func TestR38ROUTE001_DerivedProfileIsEmptyForPlainText(t *testing.T) {
	profile := DerivePlanningRouteProfile("Print exactly one fixed line.")
	if profile != (PlanningRouteProfile{}) {
		t.Fatalf("plain requirement derived a non-empty profile: %+v", profile)
	}
	if profile.RequiresElevatedRoute() {
		t.Fatalf("empty profile wrongly required an elevated route")
	}
}

// TestR38ROUTE001_RoutineLowRiskAnalysisUnavailableNoLongerFloorsAtSol and
// TestR38ROUTE001_ElevatedSignalAnalysisUnavailableStillFloorsAtSol are the
// sharp pair R38-ROUTE-001 requires: same failure mode (an over-length
// requirement body that storage.AnalyzeTaskRequirement refuses to parse,
// per its 131,072-byte bound), differing only in whether the raw text
// carries an elevated signal. Only the second may still reach the
// configured ceiling.
func TestR38ROUTE001_RoutineLowRiskAnalysisUnavailableNoLongerFloorsAtSol(t *testing.T) {
	settings := pipeline.DefaultSettings()
	overLong := strings.Repeat("a", 140_000)
	route := choosePlanningRoute(settings, overLong)
	if route.Rung != settings.FirstRung() {
		t.Fatalf("routine low-risk unparseable requirement floored at %q, want the ladder's first rung %q",
			route.Rung, settings.FirstRung())
	}
	if route.Rung == settings.PlanningRung {
		t.Fatalf("routine low-risk unparseable requirement still hit the unconditional Sol floor: %+v", route)
	}
	if route.Basis != "analysis-unavailable+routine-low-risk-profile" {
		t.Fatalf("unexpected basis for routine unparseable requirement: %q", route.Basis)
	}
}

func TestR38ROUTE001_ElevatedSignalAnalysisUnavailableStillFloorsAtSol(t *testing.T) {
	settings := pipeline.DefaultSettings()
	overLong := strings.Repeat("a", 140_000) + " store a credential and encrypt it"
	route := choosePlanningRoute(settings, overLong)
	if route.Rung != settings.PlanningRung {
		t.Fatalf("elevated-signal unparseable requirement did not keep the configured ceiling: got %q, want %q",
			route.Rung, settings.PlanningRung)
	}
	if route.Basis != "analysis-unavailable" {
		t.Fatalf("unexpected basis for elevated unparseable requirement: %q", route.Basis)
	}
	if !route.RouteProfile.RequiresElevatedRoute() {
		t.Fatalf("derived profile for a credential-bearing requirement did not require elevation: %+v", route.RouteProfile)
	}
}

// TestR38ROUTE001_EmptyLadderKeepsCeilingRegardlessOfProfile confirms the
// one exception: an empty configured ladder has no first rung to start a
// routine requirement on, so it keeps the prior unconditional behavior
// rather than floor logic it cannot execute.
func TestR38ROUTE001_EmptyLadderKeepsCeilingRegardlessOfProfile(t *testing.T) {
	settings := pipeline.DefaultSettings()
	settings.ModelLadder = nil
	route := choosePlanningRoute(settings, "Print exactly one fixed line.")
	if route.Rung != settings.PlanningRung || route.Basis != "analysis-unavailable" {
		t.Fatalf("empty-ladder route = %+v", route)
	}
}

// TestR38ROUTE001_ScoredRoutineShapeStillReportsAProfile confirms every
// route -- not only the analysis-unavailable fallback -- carries a
// RouteProfile, so the profile is not a special case bolted onto one branch.
func TestR38ROUTE001_ScoredRoutineShapeStillReportsAProfile(t *testing.T) {
	settings := pipeline.DefaultSettings()
	route := choosePlanningRoute(settings,
		"Print exactly one fixed line.\n\n<<<ACCEPTANCE\nexpected:\nhello\n>>>")
	if route.Rung != settings.ModelLadder[0] || route.Basis != "small-routine-shape" {
		t.Fatalf("scored routine route regressed: %+v", route)
	}
	if route.RouteProfile.RequiresElevatedRoute() {
		t.Fatalf("plain scored requirement wrongly derived an elevated profile: %+v", route.RouteProfile)
	}
}
