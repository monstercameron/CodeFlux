package coordinator

import "codeflux.dev/codeflux/internal/pipeline"

// declaredRunProfileFor resolves the pipeline.RunProfile examineStructure's
// production call site should consult for this run (PIPE-046a).
//
// THE GAP. PIPE-046 shipped the profile vocabulary -- RunProfile, ProfileFor,
// ApplicableStages, ClassifyDeclineForProfile -- and this package's own
// examineStructureWithProfile/checkSkipAuditWithProfile already thread a
// profile all the way through the real scheduler once one reaches them
// (proved directly by TestPIPE046_AProfileSelectsADifferentStageSetFromTheSchedulerItself
// and agent_stage_runner_pipe046a_test.go). What nothing did was decide,
// from a real run, what that profile actually IS: examineStructure (this
// package, this file's caller) hardcoded pipeline.ProfileDefault, and so did
// checkSkipAudit in skip_audit.go. PIPE-147f separately taught a run to
// compute a real, non-default pipeline.RunProfile from its own requirement
// -- selectPlanningProfile, in planning_profile_selection.go -- but that
// computed value never reached either wrapper: agent_execution.go's Run
// keeps it local to planning's own provenance() reporting.
//
// THE FIX, GIVEN THE CONSTRAINT. The natural fix is threading
// agent_execution.go's own planningProfile.Profile into examineStructure's
// call. agent_execution.go is excluded from this change (another lane is
// live in it), so this instead RECOMPUTES the identical, deterministic
// selection from the same scope.requirement selectPlanningProfile's existing
// caller already derives it from. selectPlanningProfile's own doc comment
// states the property that makes this sound rather than a second, drifting
// copy: "the same requirement must select the same profile on every
// attempt." Recomputing it here from the one input that determines it is
// therefore not a new decision, only a second read of the same one.
//
// WHY THIS IS GATED, WHEN THE PROFILE COMPUTATION ITSELF IS NOT.
// planningFastPathRoutingEnabled's own doc comment already drew this exact
// line for PIPE-147f: "the selection itself is unconditional... every run
// measures its requirement... [but] ACTING on it is a different size of
// change" -- because the trivial bounds catch almost every small fixture
// requirement this repository's own tests use, and routing by default would
// silently change what the tests already exercising examineStructure
// observe, with no failing assertion to say so. Consulting the SAME
// selection for stage declination carries the identical risk one call site
// over: pipeline.ProfileTrivialSurface declines platform-matrix, so an
// unconditional wiring would silently turn every trivial-surface fixture's
// recorded platform-matrix outcome from whatever checkPlatformMatrix decides
// into declined-by-profile. Reusing the same toggle means this is inert
// (returns exactly pipeline.ProfileDefault, provably unchanged from before
// PIPE-046a) until the same switch that lets planning act on the selection
// is flipped, rather than introducing a second flag for one decision that
// already has a governing one.
func declaredRunProfileFor(scope agentScope) pipeline.RunProfile {
	if !planningFastPathRoutingEnabled() {
		return pipeline.ProfileDefault
	}
	selection := selectPlanningProfileForRisk(
		scope.requirement,
		countRequirementSurfaces(scope.requirement),
		countAcceptanceExamples(scope.requirement),
		scope.riskLevel,
	)
	return selection.Profile
}
