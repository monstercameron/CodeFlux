// R38-ROUTE-001. Two changes to how a requirement's planning route is chosen,
// both scoped to choosePlanningRoute's fallback path in agent_planning.go
// rather than to the scored routine-shape branch it already carries (that
// branch's Basis strings and DifficultyScore thresholds are pinned by
// dozens of existing tests in lad078_adaptive_agent_test.go and
// pipe018a_unit_rung_test.go, so this ticket does not disturb them):
//
//  1. A SEVEN-DIMENSION PROFILE, not a single scalar. choosePlanningRoute's
//     `score int` collapses every signal a requirement carries into one
//     number, and a single number cannot distinguish "two small, harmless
//     signals" from "one signal that must never be undercounted": a
//     requirement mentioning a credential and one mentioning a retry loop
//     can produce the same score while carrying very different risk.
//     PlanningRouteProfile below replaces that scalar with seven independent
//     booleans -- ambiguity, state, control, I/O, resource, security,
//     architecture -- so the two requirements above are still
//     distinguishable after derivation instead of colliding into one count.
//     RequiresElevatedRoute is the concrete proof that the profile does not
//     reduce to its own Weight: two profiles of equal Weight can disagree on
//     RequiresElevatedRoute when the dimensions carrying that weight differ
//     (see TestR38ROUTE001_EqualWeightProfilesDisagreeOnElevation).
//
//  2. NO UNCONDITIONAL SOL FLOOR FOR A ROUTINE LOW-RISK REQUIREMENT WHOSE
//     ANALYSIS IS UNAVAILABLE. Before this change, any time
//     storage.AnalyzeTaskRequirement failed (an empty or over-length
//     requirement body) choosePlanningRoute fell back to
//     settings.PlanningRung unconditionally -- the top of the ladder by
//     default (DefaultSettings sets PlanningRung to Sol-high). That is the
//     right answer for a requirement whose text itself carries an elevated
//     signal (security or architecture keywords) even though the structured
//     analyzer could not parse it, but it is not the right answer for a
//     short, routine requirement that merely failed the analyzer's length or
//     emptiness check -- forcing the most expensive rung on a request that
//     shows no elevated signal at all is exactly the "paying Sol-high merely
//     because planning happens before generation" cost this file's sibling
//     comment on choosePlanningRoute already rejects for the scored branch.
//     The seven-dimension profile is what makes the distinction possible: it
//     is derived from the raw requirement text alone (see
//     DerivePlanningRouteProfile's doc comment), so it is available even
//     when the structured analyzer cannot run.
package coordinator

import "strings"

// PlanningRouteDimension names one of the seven independent signals
// PlanningRouteProfile tracks.
type PlanningRouteDimension string

const (
	RouteDimensionAmbiguity    PlanningRouteDimension = "ambiguity"
	RouteDimensionState        PlanningRouteDimension = "state"
	RouteDimensionControl      PlanningRouteDimension = "control"
	RouteDimensionIO           PlanningRouteDimension = "io"
	RouteDimensionResource     PlanningRouteDimension = "resource"
	RouteDimensionSecurity     PlanningRouteDimension = "security"
	RouteDimensionArchitecture PlanningRouteDimension = "architecture"
)

// allPlanningRouteDimensions is the canonical, ordered list of the seven
// dimensions. Order matters only for deterministic reporting (Present
// below); it carries no ranking.
var allPlanningRouteDimensions = []PlanningRouteDimension{
	RouteDimensionAmbiguity, RouteDimensionState, RouteDimensionControl,
	RouteDimensionIO, RouteDimensionResource, RouteDimensionSecurity,
	RouteDimensionArchitecture,
}

// PlanningRouteProfile is the ambiguity/state/control/I-O/resource/
// security/architecture profile R38-ROUTE-001 requires in place of a single
// scalar planning-difficulty score. Each dimension is independent: setting
// or clearing one never implies anything about another, and a caller that
// wants a single number for display still has one available (Weight), but
// routing decisions must consult the dimensions themselves rather than
// only that number -- see RequiresElevatedRoute.
type PlanningRouteProfile struct {
	Ambiguity    bool
	State        bool
	Control      bool
	IO           bool
	Resource     bool
	Security     bool
	Architecture bool
}

// Dimensions returns every dimension's current value, keyed by name, so a
// caller can inspect or render the profile without seven separate field
// accesses.
func (profile PlanningRouteProfile) Dimensions() map[PlanningRouteDimension]bool {
	return map[PlanningRouteDimension]bool{
		RouteDimensionAmbiguity:    profile.Ambiguity,
		RouteDimensionState:        profile.State,
		RouteDimensionControl:      profile.Control,
		RouteDimensionIO:           profile.IO,
		RouteDimensionResource:     profile.Resource,
		RouteDimensionSecurity:     profile.Security,
		RouteDimensionArchitecture: profile.Architecture,
	}
}

// Present returns the dimensions currently true, in the canonical order of
// allPlanningRouteDimensions, so two profiles with the same present set
// render identically regardless of how they were constructed.
func (profile PlanningRouteProfile) Present() []PlanningRouteDimension {
	dimensions := profile.Dimensions()
	var present []PlanningRouteDimension
	for _, dimension := range allPlanningRouteDimensions {
		if dimensions[dimension] {
			present = append(present, dimension)
		}
	}
	return present
}

// Weight is the profile collapsed to a single count of present dimensions.
// It exists for display and coarse comparison only. RequiresElevatedRoute
// is the routing-relevant question, and deliberately does not derive from
// Weight, because Weight alone cannot answer it: see this file's package
// doc comment and TestR38ROUTE001_EqualWeightProfilesDisagreeOnElevation.
func (profile PlanningRouteProfile) Weight() int {
	return len(profile.Present())
}

// RequiresElevatedRoute reports whether this profile carries a dimension
// that must never be silently undercounted regardless of how many other
// dimensions are absent: security or architecture. A requirement naming a
// credential is not made safe to route cheaply by also being short on every
// other axis, and a requirement describing a service boundary is not made
// simple by mentioning nothing else -- each of those two dimensions is
// individually sufficient, which is exactly the property a single scalar
// (where seven small signals and one large one can sum to the same number)
// cannot express.
func (profile PlanningRouteProfile) RequiresElevatedRoute() bool {
	return profile.Security || profile.Architecture
}

// routeDimensionKeywords maps each dimension to the substrings whose
// presence in a lowercased requirement licenses it, mirroring the
// keyword-category style semanticConstructionDifficulty already uses
// elsewhere in this package: a narrow, documented list rather than a
// classifier, so a requirement that mentions none of a dimension's keywords
// contributes nothing for that dimension instead of being guessed into one.
var routeDimensionKeywords = map[PlanningRouteDimension][]string{
	RouteDimensionAmbiguity: {
		"tbd", "unclear", "ambiguous", "unspecified", "not specified",
		"open question", "clarify", "to be determined", "undecided",
	},
	RouteDimensionState: {
		"persist", "database", "store", "session", "stateful", "durable",
		"cache", "history", "snapshot", "checkpoint",
	},
	RouteDimensionControl: {
		"retry", "concurren", "goroutine", "state machine", "workflow",
		"orchestrat", "loop until", "recursion", "recursive", "scheduler",
	},
	RouteDimensionIO: {
		"stdin", "stdout", "http", "network", "upload", "download",
		"socket", "api request", "file system", "read from", "write to",
	},
	RouteDimensionResource: {
		"rate limit", "quota", "budget", "capacity", "memory limit",
		"timeout", "throttle", "cardinality", "allocation limit",
	},
	RouteDimensionSecurity: {
		"auth", "credential", "secret", "permission", "token", "password",
		"encrypt", "privilege", "access control", "authoriz", "authentic",
	},
	RouteDimensionArchitecture: {
		"microservice", "module boundary", "architecture", "subsystem",
		"integration between", "multiple components", "service boundary",
		"cross-service",
	},
}

// DerivePlanningRouteProfile derives the seven-dimension profile from a
// requirement's raw text alone.
//
// It deliberately takes no storage.RequirementAnalysis: the profile must
// stay available on the fallback path where the structured analyzer itself
// failed (an empty or over-length requirement body, per
// storage.AnalyzeTaskRequirement), which is precisely the path
// choosePlanningRoute's analysis-unavailable branch uses it on -- a
// derivation that depended on the analyzer succeeding could not inform the
// decision for exactly the case that needs it.
func DerivePlanningRouteProfile(requirement string) PlanningRouteProfile {
	lower := strings.ToLower(requirement)
	profile := PlanningRouteProfile{}
	for dimension, keywords := range routeDimensionKeywords {
		for _, keyword := range keywords {
			if strings.Contains(lower, keyword) {
				profile.set(dimension, true)
				break
			}
		}
	}
	return profile
}

// set assigns dimension's value by name. Unexported: callers outside this
// file construct a PlanningRouteProfile with named struct fields, which
// keeps every reader of a profile literal able to see all seven dimensions
// at the call site instead of chasing a string key.
func (profile *PlanningRouteProfile) set(dimension PlanningRouteDimension, value bool) {
	switch dimension {
	case RouteDimensionAmbiguity:
		profile.Ambiguity = value
	case RouteDimensionState:
		profile.State = value
	case RouteDimensionControl:
		profile.Control = value
	case RouteDimensionIO:
		profile.IO = value
	case RouteDimensionResource:
		profile.Resource = value
	case RouteDimensionSecurity:
		profile.Security = value
	case RouteDimensionArchitecture:
		profile.Architecture = value
	}
}
