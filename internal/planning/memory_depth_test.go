package planning

import (
	"slices"
	"testing"
)

// MEM-064 and MEM-065. Entry depth decides how much evidence a run is shown,
// and project maturity decides which capabilities may fire at all. Both are
// pure functions here so they are testable without storage and unreachable by
// a model.

// TestProjectMemoryMaturityFor_RequiresBothCountersAtEveryTransition is
// MEM-064's rule: either counter alone describes a project that has not
// demonstrated the capability the next state unlocks.
func TestProjectMemoryMaturityFor_RequiresBothCountersAtEveryTransition(t *testing.T) {
	for name, testCase := range map[string]struct {
		statistics ProjectMemoryStatistics
		want       ProjectMemoryMaturity
	}{
		"a new project": {
			ProjectMemoryStatistics{}, ProjectMemoryCold,
		},
		"episodes without a recall": {
			ProjectMemoryStatistics{AcceptedEpisodes: 200}, ProjectMemoryCold,
		},
		"a recall without episodes": {
			ProjectMemoryStatistics{Recalls: 5}, ProjectMemoryCold,
		},
		"one short of warm": {
			ProjectMemoryStatistics{AcceptedEpisodes: 19, Recalls: 1}, ProjectMemoryCold,
		},
		"warm exactly": {
			ProjectMemoryStatistics{AcceptedEpisodes: 20, Recalls: 1}, ProjectMemoryWarm,
		},
		"hot episodes but no busy routing key": {
			ProjectMemoryStatistics{AcceptedEpisodes: 500, Recalls: 40}, ProjectMemoryWarm,
		},
		"a busy routing key but too few episodes": {
			ProjectMemoryStatistics{AcceptedEpisodes: 30, Recalls: 5, LargestRoutingKeyRuns: 90},
			ProjectMemoryWarm,
		},
		"hot exactly": {
			ProjectMemoryStatistics{AcceptedEpisodes: 100, Recalls: 1, LargestRoutingKeyRuns: 30},
			ProjectMemoryHot,
		},
	} {
		if got := ProjectMemoryMaturityFor(testCase.statistics); got != testCase.want {
			t.Errorf("%s: maturity = %q, want %q", name, got, testCase.want)
		}
	}
}

// TestProjectMemoryMaturityFor_CountsTheBusiestKeyNotTheTotal: HOT unlocks
// seeding, which is per-key. A project with a thousand runs spread over a
// thousand keys knows nothing about any of them.
func TestProjectMemoryMaturityFor_CountsTheBusiestKeyNotTheTotal(t *testing.T) {
	spread := ProjectMemoryStatistics{AcceptedEpisodes: 1000, Recalls: 100, LargestRoutingKeyRuns: 3}
	if got := ProjectMemoryMaturityFor(spread); got == ProjectMemoryHot {
		t.Fatal("a project whose runs are spread thin across keys reached hot: seeding is per-key")
	}
}

// TestProjectMemoryMaturityFor_MalformedStatisticsCostCapabilityNotTheRun.
func TestProjectMemoryMaturityFor_MalformedStatisticsCostCapabilityNotTheRun(t *testing.T) {
	got := ProjectMemoryMaturityFor(ProjectMemoryStatistics{
		AcceptedEpisodes: -5, Recalls: -1, LargestRoutingKeyRuns: -100,
	})
	if got != ProjectMemoryCold {
		t.Fatalf("maturity = %q, want cold: a malformed statistic must cost capability", got)
	}
}

// TestProjectMemoryMaturity_GatesEachCapabilityAtItsOwnState.
func TestProjectMemoryMaturity_GatesEachCapabilityAtItsOwnState(t *testing.T) {
	for maturity, want := range map[ProjectMemoryMaturity][3]bool{
		// seed, project, model gate
		ProjectMemoryCold: {false, false, false},
		ProjectMemoryWarm: {false, true, true},
		ProjectMemoryHot:  {true, true, true},
	} {
		got := [3]bool{maturity.MaySeedRung(), maturity.MayMaterialiseProjection(), maturity.MayRunModelGate()}
		if got != want {
			t.Errorf("%s: capabilities = %v, want %v", maturity, got, want)
		}
	}
	if ProjectMemoryMaturity("lukewarm").IsValid() {
		t.Fatal("an undeclared maturity was accepted")
	}
}

func depthProfile(complexity, uncertainty, riskFloor uint8) PlanningProfile {
	return PlanningProfile{Complexity: complexity, Uncertainty: uncertainty, RouteRiskFloor: riskFloor}
}

// TestMemoryEntryLevelFor_TheTwoRiskTermsAreMutuallyExclusive is D12, and the
// bug it prevents.
//
// RouteRiskFloor reaches 3 when unknown >= 9, and Uncertainty is unknown*100/18,
// so unknown >= 9 makes Uncertainty >= 50: in the common case they fire
// together and applying both counts the same evidence twice, silently
// over-suppressing by a level.
func TestMemoryEntryLevelFor_TheTwoRiskTermsAreMutuallyExclusive(t *testing.T) {
	both := MemoryEntryLevelFor(
		depthProfile(1, 50, 3),
		MemoryFamilyStatistics{TopLevel: 4, FingerprintRecurred: true})
	if both.Level != 3 {
		t.Fatalf("level = %d, want 4-1: the two risk terms were both applied", both.Level)
	}
	if slices.Contains(both.Applied, "uncertainty") {
		t.Fatalf("applied = %v, want the route-risk floor to absorb the uncertainty term", both.Applied)
	}

	// Uncertainty alone still fires when the floor is not at its top.
	alone := MemoryEntryLevelFor(
		depthProfile(1, 40, 2),
		MemoryFamilyStatistics{TopLevel: 4, FingerprintRecurred: true})
	if alone.Level != 3 || !slices.Contains(alone.Applied, "uncertainty") {
		t.Fatalf("level = %d applied = %v, want the uncertainty term alone", alone.Level, alone.Applied)
	}
}

// TestMemoryEntryLevelFor_HarderWorkStartsMoreExplicit walks each term.
func TestMemoryEntryLevelFor_HarderWorkStartsMoreExplicit(t *testing.T) {
	recurring := MemoryFamilyStatistics{TopLevel: 4, FingerprintRecurred: true}

	routine := MemoryEntryLevelFor(depthProfile(1, 0, 1), recurring)
	if routine.Level != 4 || len(routine.Applied) != 0 {
		t.Fatalf("routine recurring work = %#v, want the top level and no adjustments", routine)
	}

	complex := MemoryEntryLevelFor(depthProfile(6, 0, 1), recurring)
	if complex.Level != 3 || !slices.Contains(complex.Applied, "complexity") {
		t.Fatalf("complex work = %#v, want one level more explicit", complex)
	}

	novel := MemoryEntryLevelFor(depthProfile(1, 0, 1),
		MemoryFamilyStatistics{TopLevel: 4})
	if novel.Level != 3 || !slices.Contains(novel.Applied, "novel-fingerprint") {
		t.Fatalf("a shape nobody has seen = %#v, want one level more explicit", novel)
	}

	climbed := MemoryEntryLevelFor(depthProfile(1, 0, 1),
		MemoryFamilyStatistics{TopLevel: 4, FingerprintRecurred: true, RungsAboveBottom: 2})
	if climbed.Level != 2 {
		t.Fatalf("two rungs above the bottom = %d, want one level per rung", climbed.Level)
	}
}

// TestMemoryEntryLevelFor_TheDrillThroughTermIsCappedAtPlusOne is the brake on
// the ratchet.
//
// A higher entry level means a more compressed artifact, which gives the run
// less visibility into what it is missing, which suppresses descents, which
// pushes the level higher again. The term can offset one risk signal and must
// never compound into a climb.
func TestMemoryEntryLevelFor_TheDrillThroughTermIsCappedAtPlusOne(t *testing.T) {
	quiet := MemoryFamilyStatistics{
		TopLevel: 4, FingerprintRecurred: true,
		DrillThroughKnown: true, DrillThroughPercent: 0,
	}
	// It offsets exactly one risk signal.
	offset := MemoryEntryLevelFor(depthProfile(6, 0, 1), quiet)
	if offset.Level != 4 {
		t.Fatalf("level = %d, want the complexity term offset back to the top", offset.Level)
	}
	// And it never climbs past the family's own top level.
	noRisk := MemoryEntryLevelFor(depthProfile(1, 0, 1), quiet)
	if noRisk.Level != 4 {
		t.Fatalf("level = %d, want the top level: the term must not climb past what exists", noRisk.Level)
	}
	// Two risk signals still win: the term is +1 in total, not +1 per signal.
	twoSignals := MemoryEntryLevelFor(depthProfile(6, 0, 3), quiet)
	if twoSignals.Level != 3 {
		t.Fatalf("level = %d, want 4-2+1: the drill-through term compounded", twoSignals.Level)
	}
}

// TestMemoryEntryLevelFor_AbsentDrillThroughIsNotZero is MEM-064 applied to
// this function: 0/0 read as 0% would push exactly the projects that have
// learned nothing toward the compressed end, which is backwards.
func TestMemoryEntryLevelFor_AbsentDrillThroughIsNotZero(t *testing.T) {
	unknown := MemoryEntryLevelFor(depthProfile(6, 0, 1),
		MemoryFamilyStatistics{TopLevel: 4, FingerprintRecurred: true, DrillThroughPercent: 0})
	if unknown.Level != 3 {
		t.Fatalf("level = %d, want the complexity term to stand: an unmeasured rate is not a low one",
			unknown.Level)
	}
	if slices.Contains(unknown.Applied, "low-drill-through") {
		t.Fatalf("applied = %v, want no drill-through term when nothing was measured", unknown.Applied)
	}
}

// TestMemoryEntryLevelFor_TheProbeFractionAlwaysDescends is the second brake.
//
// A family whose probes keep descending is a family whose compression is
// lossy, and that is only observable if the probes happen -- so the probe is
// applied after the clamp, where nothing can absorb it.
func TestMemoryEntryLevelFor_TheProbeFractionAlwaysDescends(t *testing.T) {
	probe := MemoryEntryLevelFor(depthProfile(1, 0, 1),
		MemoryFamilyStatistics{
			TopLevel: 4, FingerprintRecurred: true,
			DrillThroughKnown: true, DrillThroughPercent: 0, ProbeRun: true,
		})
	if probe.Level != 2 {
		t.Fatalf("level = %d, want two levels below the top regardless of history", probe.Level)
	}
	if !slices.Contains(probe.Applied, "probe") {
		t.Fatalf("applied = %v, want the probe recorded", probe.Applied)
	}
}

// TestMemoryEntryLevelFor_NeverLeavesTheMaterialisedRange: L1 is the
// deterministic-extraction floor and there is nothing below it; entering above
// what has been materialised would name a layer that does not exist.
func TestMemoryEntryLevelFor_NeverLeavesTheMaterialisedRange(t *testing.T) {
	// A cold family: top level 1 on day one, because L2+ is lazily
	// materialised. Every risk signal at once still lands on L1 rather than 0.
	cold := MemoryEntryLevelFor(depthProfile(9, 90, 3),
		MemoryFamilyStatistics{TopLevel: 1, RungsAboveBottom: 3, ProbeRun: true})
	if cold.Level != 1 {
		t.Fatalf("cold-start level = %d, want 1: that is exactly today's system", cold.Level)
	}
	// A zero or negative top level is a malformed statistic, not a licence to
	// return an impossible level.
	malformed := MemoryEntryLevelFor(depthProfile(1, 0, 1), MemoryFamilyStatistics{TopLevel: -3})
	if malformed.Level != 1 {
		t.Fatalf("level = %d for a malformed top level, want 1", malformed.Level)
	}
}
