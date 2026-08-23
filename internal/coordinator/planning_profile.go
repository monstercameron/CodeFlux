// Package coordinator: planning deterministically is a decision, not an
// accident that happens to keep working.
//
// SIX PATHS, ONE INDISTINGUISHABLE RECORD. planFromRequirement falls back to
// the bounded request parser when no planning model is configured, when the
// model cannot be built, when it does not answer, when it answers
// unstructured, when it names no behaviours, and when its answer fails
// grounding. All six called acceptDeterministicPlanningFallback, which set
//
//	Accepted            = true
//	StructuralGrounding = "deterministic-request-parser"
//
// and returned. The ledger then recorded planning_accepted:true with a
// structural grounding that reads like a policy, and nothing anywhere
// distinguished "this project plans cheaply on purpose" from "the planner
// broke and nobody noticed".
//
// Those are not the same event and they do not want the same response. The
// first is a cost decision working as intended. The second is a capability the
// run believes it has and does not, and it stays invisible for exactly as long
// as the fallback keeps producing a plan good enough to proceed on -- which,
// for a small routine request, is indefinitely.
//
// WHAT CHANGES. The profile is chosen up front and stated. A run planning
// deterministically because it was asked to says so, and its plan is accepted
// on that authority. A run that wanted a provider plan and did not get one
// still proceeds -- fail-soft is deliberate here and stays -- but records the
// degradation as a degradation, names which of the six causes it hit, and
// carries an advisory so a reader of the run sees that the planner it
// configured never contributed anything.
//
// WHAT DOES NOT CHANGE. The deterministic parser is still a valid executable
// decomposition and still produces a runnable plan. Treating provider failure
// as total rejection stranded tasks before any code could be written, and that
// remains the wrong answer. The fix is honesty about which path ran, not
// refusing to run.
package coordinator

import (
	"os"
	"strings"
)

// planningProfileEnvironment selects the profile. Unset means provider
// planning, which is what every existing project already expects.
const planningProfileEnvironment = "CODEFLUX_PLANNING_PROFILE"

// planningProfile is how this run intends to plan.
type planningProfile string

const (
	// planningProfileProvider asks a model to decompose the request. A
	// deterministic plan under this profile is a degradation.
	planningProfileProvider planningProfile = "provider"
	// planningProfileDeterministic uses the bounded request parser by choice,
	// spending nothing on planning. A deterministic plan under this profile is
	// the plan that was asked for.
	planningProfileDeterministic planningProfile = "deterministic"
)

// planningFallbackKind says why a provider-profile run ended up with a
// deterministic plan. Empty means it did not.
type planningFallbackKind string

const (
	// planningFallbackChosen is not a fallback at all: the profile asked for
	// this. Named so the field is never empty when a deterministic plan is in
	// use, which keeps "chosen" and "degraded" from being told apart by the
	// absence of a value.
	planningFallbackChosen planningFallbackKind = "chosen"
	// planningFallbackUnconfigured: no planning model is configured for this
	// project, so the provider path was never available. Distinct from a
	// failure -- nothing broke -- but still not what the profile asked for.
	planningFallbackUnconfigured planningFallbackKind = "provider-unconfigured"
	// planningFallbackUnavailable: the model could not be built or did not
	// answer. This is the one that means something is wrong right now.
	planningFallbackUnavailable planningFallbackKind = "provider-unavailable"
	// planningFallbackUnusable: the model answered and the answer could not
	// become planning authority -- unstructured, no behaviours, or an answer
	// that did not preserve the task's own contracts.
	planningFallbackUnusable planningFallbackKind = "provider-answer-unusable"
)

// Degraded reports whether this fallback represents a capability the run
// expected and did not get.
func (kind planningFallbackKind) Degraded() bool {
	return kind != "" && kind != planningFallbackChosen
}

// selectedPlanningProfile reads the configured profile.
//
// An unrecognised value is treated as provider rather than refused. This is
// read on the planning path of every run, and a typo that stopped all planning
// would be a worse failure than a typo that plans the expensive way; the value
// is echoed into evidence either way, so the mistake is visible.
func selectedPlanningProfile() planningProfile {
	switch strings.ToLower(strings.TrimSpace(os.Getenv(planningProfileEnvironment))) {
	case "deterministic", "cheap", "parser":
		return planningProfileDeterministic
	default:
		return planningProfileProvider
	}
}

// deterministicPlanningOutcome records a deterministic plan with the reason it
// is the one in use.
//
// This replaces acceptDeterministicPlanningFallback. The plan is still
// accepted -- the parser's decomposition is executable and refusing it strands
// the task -- but the route now carries which of the profile's two meanings
// applies, so the ledger stops reporting a broken planner and a deliberate
// cheap one with the same three fields.
func deterministicPlanningOutcome(
	route planningRoute,
	kind planningFallbackKind,
	cause string,
) planningRoute {
	route.Accepted = true
	route.StructuralGrounding = "deterministic-request-parser"
	route.SemanticCompleteness = "unknown-not-measured"
	route.TaskIntentConsistency = "unknown-not-measured"
	route.FallbackKind = kind
	route.FallbackCause = strings.TrimSpace(cause)
	if kind.Degraded() {
		// The rung is overwritten because the configured one was not spent.
		// Leaving it naming a model that never ran is how the run report came
		// to say planning_rung gpt-5.6-luna:low for a plan no model produced.
		route.Rung = "deterministic-request-parser"
	}
	return route
}

// planningDegradationAdvisory renders the note a reader of the run needs when
// the configured planner contributed nothing.
//
// Empty for a chosen deterministic plan: there is nothing to warn about when
// the run did what it was configured to do.
func planningDegradationAdvisory(route planningRoute) string {
	if !route.FallbackKind.Degraded() {
		return ""
	}
	advisory := "This run planned with the deterministic request parser, not " +
		"with a model. The configured planning rung " + route.ConfiguredRung +
		" contributed nothing to the decomposition"
	if route.FallbackCause != "" {
		advisory += ", because " + route.FallbackCause
	}
	return advisory + ". The plan is still executable — the parser produces a " +
		"valid decomposition — but nothing in it reflects model judgement about " +
		"the request, and a run that keeps succeeding this way is a planner " +
		"outage nobody is being told about."
}

// planningProfileEvidence renders the profile decision for a ledger row, so
// the choice and its outcome are both readable without inferring either from
// the rung string.
func planningProfileEvidence(route planningRoute) map[string]any {
	evidence := map[string]any{
		"planning_profile":        string(route.Profile),
		"planning_profile_source": planningProfileEnvironment,
		"planning_degraded":       route.FallbackKind.Degraded(),
		// PIPE-151at. planning_accepted alone conflated three different
		// events: a reviewed adaptive plan, a deterministic plan chosen on
		// purpose, and a degraded fallback all recorded accepted=true. The
		// rung-155 audit read a parser fallback as planner success for
		// exactly that reason. Three independent facts, recorded separately:
		// which kind of plan is in use, and whether anything semantic ever
		// reviewed it. An adaptive plan is one no fallback produced
		// (FallbackKind empty); semantic review is complete only when the
		// route carries a measured completeness rather than the
		// "unknown-not-measured" every parser path stamps.
		"adaptive_plan_accepted": route.Accepted && route.FallbackKind == "",
		"fallback_plan_accepted": route.Accepted && route.FallbackKind.Degraded(),
		"semantic_review_complete": route.Accepted && route.FallbackKind == "" &&
			route.SemanticCompleteness != "" &&
			route.SemanticCompleteness != "unknown-not-measured",
	}
	if route.FallbackKind != "" {
		evidence["planning_fallback_kind"] = string(route.FallbackKind)
	}
	if route.FallbackCause != "" {
		evidence["planning_fallback_cause"] = route.FallbackCause
	}
	return evidence
}
