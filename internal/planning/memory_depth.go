package planning

// Entry depth and project-maturity gating (MEM-064, MEM-065;
// docs/memory-subsystem.md §4.7 and §X.1).
//
// Both live here, beside BuildPlanningProfile, as PURE FUNCTIONS over a profile
// plus a statistics struct. Two consequences are the reason for the placement:
// they are testable without storage, and they are unreachable by a model --
// the same coordinator-only boundary PromoteVerification already draws. Entry
// depth decides how much evidence a run is shown, so a model that could argue
// for a shallower entry could argue itself out of being checked.

// ProjectMemoryMaturity is how much of its own evidence a project has
// accumulated (MEM-064).
//
// Capability is gated on this, so a two-day-old project cannot seed a rung from
// three runs and nobody has to remember not to let it.
type ProjectMemoryMaturity string

const (
	// ProjectMemoryCold: deterministic capture into L1 facts, read back through
	// the existing gate. No projections, no priors, no model gates -- there is
	// nothing to compare a shadow against.
	//
	// This is exactly today's system, which is the right floor to degrade to.
	ProjectMemoryCold ProjectMemoryMaturity = "cold"
	// ProjectMemoryWarm: projections materialise on read pressure,
	// drill-through accumulates, model gates enter shadow, tombstones begin.
	ProjectMemoryWarm ProjectMemoryMaturity = "warm"
	// ProjectMemoryHot: routing priors may seed rungs and the advisory tier is
	// admissible via send-back, because the intervals are finally narrow enough
	// to act on.
	ProjectMemoryHot ProjectMemoryMaturity = "hot"
)

// IsValid reports whether the maturity is declared.
func (maturity ProjectMemoryMaturity) IsValid() bool {
	switch maturity {
	case ProjectMemoryCold, ProjectMemoryWarm, ProjectMemoryHot:
		return true
	default:
		return false
	}
}

// MemoryMaturityThresholdsVersion stamps the threshold set below.
//
// Versioned because the numbers are settings and the RULE is not: a project's
// recorded maturity was computed under one threshold set, and a reader
// comparing two projects across a change has to be able to see that.
const MemoryMaturityThresholdsVersion = 1

// The thresholds. Each transition requires BOTH of its counters, because either
// one alone describes a project that has not actually demonstrated the
// capability the next state unlocks: episodes without a recall means nothing
// has been reused, and a routing key without volume means the prior is noise.
const (
	warmAcceptedEpisodes = 20
	warmRecalls          = 1
	hotAcceptedEpisodes  = 100
	hotRoutingKeyRuns    = 30
)

// ProjectMemoryStatistics is what the maturity decision reads.
//
// Every field is a COUNT the store already keeps. There is deliberately no
// rate, no ratio and no interval here: a ratio over a handful of runs is the
// absent-read-as-zero failure this gate exists to prevent.
type ProjectMemoryStatistics struct {
	// AcceptedEpisodes is how many episodes closed accepted. Accepted rather
	// than closed: a project with two hundred rejected episodes has learned
	// what does not work and has established nothing to reuse.
	AcceptedEpisodes int
	// Recalls is how many times a run actually reused memory another run wrote
	// -- the MEM-G13 event. Required for WARM because a project that captures
	// and never recalls has not shown that the loop closes, and every later
	// capability assumes it does.
	Recalls int
	// LargestRoutingKeyRuns is the run count of the BUSIEST routing key, not
	// the total. HOT unlocks seeding, which is per-key: a project with a
	// thousand runs spread over a thousand keys knows nothing about any of
	// them.
	LargestRoutingKeyRuns int
}

// ProjectMemoryMaturityFor reports which capabilities this project's own
// evidence supports.
//
// Negative counters read as zero rather than as an error. This function is
// consulted on the run path, and a malformed statistic must cost the project
// capability rather than cost the run.
func ProjectMemoryMaturityFor(statistics ProjectMemoryStatistics) ProjectMemoryMaturity {
	accepted := max(0, statistics.AcceptedEpisodes)
	recalls := max(0, statistics.Recalls)
	keyRuns := max(0, statistics.LargestRoutingKeyRuns)

	if accepted >= hotAcceptedEpisodes && keyRuns >= hotRoutingKeyRuns &&
		accepted >= warmAcceptedEpisodes && recalls >= warmRecalls {
		return ProjectMemoryHot
	}
	if accepted >= warmAcceptedEpisodes && recalls >= warmRecalls {
		return ProjectMemoryWarm
	}
	return ProjectMemoryCold
}

// MaySeedRung reports whether routing priors may seed a starting rung.
func (maturity ProjectMemoryMaturity) MaySeedRung() bool {
	return maturity == ProjectMemoryHot
}

// MayMaterialiseProjection reports whether derived layers may be built.
func (maturity ProjectMemoryMaturity) MayMaterialiseProjection() bool {
	return maturity == ProjectMemoryWarm || maturity == ProjectMemoryHot
}

// MayRunModelGate reports whether a model-backed gate may run, even in shadow.
//
// COLD refuses: a shadow gate is only worth its cost when there is a
// deterministic answer to compare it against, and a project with no accepted
// episodes has none.
func (maturity ProjectMemoryMaturity) MayRunModelGate() bool {
	return maturity == ProjectMemoryWarm || maturity == ProjectMemoryHot
}

// MemoryFamilyStatistics is the per-routing-key history entry depth reads.
//
// DrillThroughKnown is separate from the rate because absent is not zero
// (MEM-064). A drill-through rate of 0/0 read as 0% would push entry depth
// toward the compressed end on exactly the projects that have learned nothing,
// which is backwards.
type MemoryFamilyStatistics struct {
	// TopLevel is the highest materialised level for this family. It is 1 on
	// day one, because L2+ is lazily materialised -- which is why cold start
	// needs almost no special-casing.
	TopLevel int
	// DrillThroughKnown says whether enough descents have been recorded for
	// the rate below to mean anything.
	DrillThroughKnown bool
	// DrillThroughPercent is how often a run descended out of an injected
	// artifact, read only when DrillThroughKnown.
	DrillThroughPercent int
	// FingerprintRecurred says whether this exact task shape has been seen
	// before. A shape nobody has seen gets more explicit material.
	FingerprintRecurred bool
	// RungsAboveBottom is how far above the cheapest rung the run is ACTUALLY
	// EXECUTING after seeding and any climbs -- not the rung that was
	// predicted for it. A run that needed a stronger model is a run that
	// should see more.
	RungsAboveBottom int
	// ProbeRun marks the declared fraction of runs that enter two levels lower
	// regardless of history, so the compressed state is periodically checked
	// against the explicit one.
	ProbeRun bool
}

// MemoryEntryDepth is the decision, with the terms that produced it.
//
// The terms are carried rather than recomputed by a reader: entry depth is the
// single number that decides how much evidence a run is shown, and "why is this
// run seeing a compressed artifact" must be answerable from the record.
type MemoryEntryDepth struct {
	Level int
	// Applied names each term that moved the level, in the order applied.
	Applied []string
}

// MemoryEntryLevelFor computes the level a run enters the memory hierarchy at.
//
// Harder, less certain, higher blast radius -- start MORE explicit. Routine and
// recurring -- start at the top and pay nothing.
//
// D12: RouteRiskFloor = 3 and Uncertainty >= 40 are MUTUALLY EXCLUSIVE. They
// are not independent signals: RouteRiskFloor reaches 3 when unknown >= 9, and
// Uncertainty is unknown*100/18, so unknown >= 9 makes Uncertainty >= 50 and
// the two always fire together in the common case. Applying both would silently
// over-suppress by one level -- the same evidence counted twice.
func MemoryEntryLevelFor(
	profile PlanningProfile,
	family MemoryFamilyStatistics,
) MemoryEntryDepth {
	topLevel := max(1, family.TopLevel)
	decision := MemoryEntryDepth{Level: topLevel}
	adjustment := 0

	switch {
	case profile.RouteRiskFloor >= 3:
		adjustment--
		decision.Applied = append(decision.Applied, "route-risk-floor")
	case profile.Uncertainty >= 40:
		adjustment--
		decision.Applied = append(decision.Applied, "uncertainty")
	}
	if profile.Complexity >= 6 {
		adjustment--
		decision.Applied = append(decision.Applied, "complexity")
	}
	if !family.FingerprintRecurred {
		adjustment--
		decision.Applied = append(decision.Applied, "novel-fingerprint")
	}
	if rungs := max(0, family.RungsAboveBottom); rungs > 0 {
		adjustment -= rungs
		decision.Applied = append(decision.Applied, "rung-above-bottom")
	}

	// THE RATCHET, AND THE BRAKE. A higher entry level means a more compressed
	// artifact, which gives the run less visibility into what it is missing,
	// which suppresses descents, which pushes the level higher again. The term
	// therefore contributes AT MOST +1 in total, ever: it can offset one risk
	// signal and never compound into a climb.
	if family.DrillThroughKnown && family.DrillThroughPercent < 10 {
		adjustment++
		decision.Applied = append(decision.Applied, "low-drill-through")
	}

	decision.Level = clampMemoryEntryLevel(topLevel+adjustment, topLevel)

	// The second brake, applied AFTER the clamp so it cannot be absorbed by it:
	// a declared fraction of runs enters two levels lower regardless of
	// history, so the compressed state is periodically checked against the
	// explicit one. A family whose probes keep descending is a family whose
	// compression is lossy, and that is only observable if the probes happen.
	if family.ProbeRun {
		decision.Level = clampMemoryEntryLevel(decision.Level-2, topLevel)
		decision.Applied = append(decision.Applied, "probe")
	}
	return decision
}

// clampMemoryEntryLevel holds the level inside [1, topLevel].
//
// The floor is 1 rather than 0: L1 is the deterministic-extraction layer and
// there is nothing below it to enter. The ceiling is the family's own top
// level, because entering above what has been materialised would name a layer
// that does not exist.
func clampMemoryEntryLevel(level, topLevel int) int {
	return min(max(level, 1), max(1, topLevel))
}
