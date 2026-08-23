package coordinator

import (
	"fmt"
	"os"
	"regexp"
	"strings"

	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/pipeline"
)

// Size-conditioned planning profile selection (PIPE-147f).
//
// The six-phase cascade -- interface, semantics, architecture, behaviour,
// verification, execution, each with hostile review and a repair loop -- is the
// right shape for a multi-surface service. It is not obviously the right shape
// for a single-command program with one acceptance example, and the retained
// runs suggest it is not: the rung-151 requirement is 2,213 bytes describing
// one CLI surface, and it never reached coding.
//
// So the profile is chosen from the requirement rather than assumed. A
// requirement small enough on all three axes takes a fast path whose planning
// is instructions, clarification, and the acceptance oracle, and goes to coding
// from there.
//
// THE THREE AXES, AND WHY EACH IS NECESSARY.
//
//   - Surfaces, because that is what the cascade decomposes. One CLI is one
//     surface however much it prints; eleven stdout records do not make eleven
//     surfaces, and counting outputs instead would send rung 151 down the full
//     cascade for no structural reason.
//   - Acceptance examples, because each one is an independent contract the plan
//     has to satisfy simultaneously. Two examples can disagree in ways one
//     cannot, and reconciling them is exactly the work semantics does.
//   - Requirement bytes, as a blunt backstop. A requirement can describe one
//     surface with one example and still be four pages of interacting rules;
//     the byte count is a poor proxy for that but it is a real one, and its
//     absence is what would let a genuinely complex task slip onto the fast
//     path through the other two axes.
//
// ALL THREE MUST HOLD. They are conjunctive because each catches a different
// way of being complex, and any one of them alone is easy to satisfy by
// accident.
const (
	// fastPathMaximumSurfaces is one. Two surfaces mean an interaction, and an
	// interaction is what the architecture phase exists for.
	fastPathMaximumSurfaces = 1

	// fastPathMaximumAcceptanceExamples is one. This is the axis rung 151 sits
	// exactly on, which is deliberate: the threshold was chosen so that the
	// retained requirement the epoch is trying to deliver takes the fast path,
	// and a requirement with a second independent contract does not.
	fastPathMaximumAcceptanceExamples = 1

	// fastPathMaximumRequirementBytes is 4096.
	//
	// Rung 151 is 2,213 bytes, so the bound is set with roughly enough room
	// above it that an ordinary rewording does not flip the profile, and far
	// enough below a genuinely long specification that four pages of
	// interacting rules cannot pass. It is a proxy and is documented as one:
	// when it is wrong it will be wrong by admitting something dense rather
	// than by excluding something simple, and the fast path's declines are
	// deliberately minimal for that reason.
	fastPathMaximumRequirementBytes = 4096
)

// planningProfileSelection is the decision and everything it was made from.
//
// The inputs are carried alongside the outcome because a threshold decision
// that records only its result cannot be argued with: a reader who thinks the
// profile is wrong needs the three numbers, not just the verdict.
type planningProfileSelection struct {
	// FastPath is the decision.
	FastPath bool
	// Profile is the pipeline profile that follows from it.
	Profile pipeline.RunProfile
	// Surfaces, AcceptanceExamples, and RequirementBytes are the measured
	// inputs.
	Surfaces           int
	AcceptanceExamples int
	RequirementBytes   int
	// Basis states, in one line, which axis decided it. For a full cascade
	// that is the first axis that exceeded its bound, because naming all of
	// them makes the actual reason harder to find.
	Basis string
}

// selectPlanningProfileForRisk is selectPlanningProfile with the one input
// size thresholds cannot see: the task's risk class (PIPE-151ar). Rung 154
// was risk=protected — RBAC, persistence, privilege mutation, HTTP
// boundaries — and its one-surface requirement fit the trivial bounds, so
// it planned as `trivial-surface` with difficulty 0 and was under-planned
// by construction. A protected task never takes the fast path at ANY size:
// what makes it protected is what the size counters do not measure.
func selectPlanningProfileForRisk(
	requirement string,
	surfaces, acceptanceExamples int,
	risk domain.RiskLevel,
) planningProfileSelection {
	if risk == domain.RiskLevelProtected {
		return planningProfileSelection{
			Surfaces:           surfaces,
			AcceptanceExamples: acceptanceExamples,
			RequirementBytes:   len(requirement),
			Profile:            pipeline.ProfileDefault,
			Basis: "full cascade: the task is risk=protected, and protection " +
				"is a property the trivial size bounds cannot measure — no " +
				"protected task plans as trivial at any size",
		}
	}
	return selectPlanningProfile(requirement, surfaces, acceptanceExamples)
}

// selectPlanningProfile decides which planning shape a requirement gets.
//
// It is deterministic and depends on nothing but its inputs: the same
// requirement must select the same profile on every attempt, or a run that
// retries changes shape mid-flight and its ledger describes two different runs.
func selectPlanningProfile(requirement string, surfaces, acceptanceExamples int) planningProfileSelection {
	selection := planningProfileSelection{
		Surfaces:           surfaces,
		AcceptanceExamples: acceptanceExamples,
		RequirementBytes:   len(requirement),
		Profile:            pipeline.ProfileDefault,
	}
	switch {
	case surfaces > fastPathMaximumSurfaces:
		selection.Basis = fmt.Sprintf(
			"full cascade: %d surfaces exceed the trivial bound of %d, and an interaction "+
				"between surfaces is what the architecture phase exists to plan",
			surfaces, fastPathMaximumSurfaces)
		return selection
	case acceptanceExamples > fastPathMaximumAcceptanceExamples:
		selection.Basis = fmt.Sprintf(
			"full cascade: %d acceptance examples exceed the trivial bound of %d, and "+
				"reconciling independent contracts is what the semantics phase exists to do",
			acceptanceExamples, fastPathMaximumAcceptanceExamples)
		return selection
	case selection.RequirementBytes > fastPathMaximumRequirementBytes:
		selection.Basis = fmt.Sprintf(
			"full cascade: %d requirement bytes exceed the trivial bound of %d",
			selection.RequirementBytes, fastPathMaximumRequirementBytes)
		return selection
	case surfaces <= 0:
		// Zero surfaces is not "trivially simple", it is "not measured yet".
		// Treating an unmeasured requirement as trivial would put every
		// requirement the counter cannot parse onto the fast path, which is
		// the failure mode a size threshold most easily hides.
		selection.Basis = "full cascade: no interface surface was counted, so the requirement is unmeasured rather than trivial"
		return selection
	}
	selection.FastPath = true
	selection.Profile = pipeline.ProfileTrivialSurface
	selection.Basis = fmt.Sprintf(
		"fast path: %d surface, %d acceptance example(s), %d requirement byte(s), all within "+
			"the trivial bounds (%d/%d/%d)",
		surfaces, acceptanceExamples, selection.RequirementBytes,
		fastPathMaximumSurfaces, fastPathMaximumAcceptanceExamples, fastPathMaximumRequirementBytes)
	return selection
}

// countAcceptanceExamples counts the acceptance blocks a requirement carries.
//
// It reuses parseAcceptanceExamples rather than counting delimiters, so the
// threshold counts exactly what the run will later be judged against. Counting
// markers instead would let a malformed block that no example is parsed from
// push a requirement onto the full cascade for a reason nothing downstream
// agrees with.
func countAcceptanceExamples(requirement string) int {
	return len(parseAcceptanceExamples(requirement))
}

// httpRouteMention matches an HTTP method and path pair written the way a
// requirement writes one: "POST /signup", "GET /me".
var httpRouteMention = regexp.MustCompile(`\b(GET|POST|PUT|PATCH|DELETE|HEAD|OPTIONS)\s+(/[A-Za-z0-9._~/-]*)`)

// countRequirementSurfaces counts the externally observable surfaces a
// requirement describes, before any planning has run.
//
// This is deliberately a pre-planning estimate, because the profile has to be
// chosen before the cascade that would count them properly. It is therefore
// built to be WRONG IN ONE DIRECTION: it over-counts rather than under-counts,
// because over-counting sends a simple task down the full cascade -- slow, but
// correct -- while under-counting sends a complex one down the fast path, which
// is the failure the whole profile has to avoid.
//
// Distinct HTTP routes are the clearest multi-surface signal a requirement
// carries, and they are counted by method-and-path pair so "POST /login" and
// "GET /login" count as two. A requirement naming none but carrying an
// acceptance example or a stream is one surface: a single runnable program,
// however much it prints. Eleven stdout records are eleven records, not eleven
// surfaces, and that distinction is exactly what puts rung 151 on the fast
// path.
//
// Zero means "nothing recognisable was found", which selectPlanningProfile
// treats as unmeasured rather than trivial.
func countRequirementSurfaces(requirement string) int {
	routes := map[string]bool{}
	for _, match := range httpRouteMention.FindAllStringSubmatch(requirement, -1) {
		routes[strings.ToUpper(match[1])+" "+match[2]] = true
	}
	if len(routes) > 0 {
		return len(routes)
	}
	lower := strings.ToLower(requirement)
	if len(parseAcceptanceExamples(requirement)) > 0 {
		return 1
	}
	for _, signal := range []string{"stdin", "stdout", "standard input", "standard output",
		"command-line argument", "command line argument"} {
		if strings.Contains(lower, signal) {
			return 1
		}
	}
	return 0
}

// provenance renders the selection for the graph and the run report.
//
// Every field is present on both branches. A provenance record that only
// appears when the fast path is taken cannot answer "why did this run take the
// full cascade", which is the question asked whenever a run is slow.
func (selection planningProfileSelection) provenance() map[string]any {
	return map[string]any{
		"planning_profile":               selection.Profile.Name,
		"planning_fast_path":             selection.FastPath,
		"planning_profile_basis":         selection.Basis,
		"requirement_surfaces":           selection.Surfaces,
		"requirement_acceptance_cases":   selection.AcceptanceExamples,
		"requirement_bytes":              selection.RequirementBytes,
		"fast_path_bound_surfaces":       fastPathMaximumSurfaces,
		"fast_path_bound_acceptance":     fastPathMaximumAcceptanceExamples,
		"fast_path_bound_requirement":    fastPathMaximumRequirementBytes,
		"fast_path_declined_stage_count": len(selection.Profile.Declines),
	}
}

// planningFastPathRoutingEnvironment opts a run into ACTING on the fast-path
// selection, as opposed to merely recording it.
const planningFastPathRoutingEnvironment = "CODEFLUX_PLANNING_FAST_PATH"

// planningFastPathRoutingEnabled reports whether the selection routes.
//
// WHY THIS DEFAULTS OFF, WHICH IS THE PART WORTH ARGUING WITH.
//
// The selection itself is unconditional: every run measures its requirement,
// records the decision and the three numbers behind it, and the run report can
// always say which shape it would take. That is what PIPE-147f's output and
// verification are about, and it costs nothing to be always on.
//
// ACTING on it is a different size of change. The trivial bounds catch almost
// every fixture in this repository -- measured, not guessed: the cascade's own
// "Create a CLI that reads one integer command-line argument and prints it on
// stdout" is one surface, no acceptance block, 82 bytes, and takes the fast
// path. Routing by default would therefore not just speed up trivial rungs; it
// would silently stop the cascade running in the tests that exist to exercise
// the cascade, and the coverage would be gone without a single failing
// assertion to say so.
//
// Flipping the product's default planning route is also not something to do in
// the same change that introduces the threshold, with no end-to-end run to
// validate it. The run that would validate it is PIPE-147k, which is blocked on
// provider capacity, so the honest sequence is: land the selection, land the
// switch, and let the ticket that can actually observe a delivery turn it on.
//
// It is an environment variable rather than a request field for the same reason
// delivery ownership is not one: a planning shape a request could choose is a
// planning shape a request could choose badly.
func planningFastPathRoutingEnabled() bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv(planningFastPathRoutingEnvironment))) {
	case "1", "true", "yes", "on":
		return true
	default:
		return false
	}
}
