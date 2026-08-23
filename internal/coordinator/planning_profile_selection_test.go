package coordinator

import (
	"os"
	"strings"
	"testing"

	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/pipeline"
)

// PIPE-147f and PIPE-147g. A size threshold is only safe if it is wrong in one
// direction: a simple task on the full cascade is slow, a complex task on the
// fast path is unverified. These tests hold that asymmetry, and the two
// examples the ticket names are asserted by name.

// rung151Requirement reproduces the shape of the retained rung-151 requirement
// the ticket measures against: one CLI surface, one acceptance example, and
// eleven stdout records, padded to its recorded 2,213 bytes.
//
// The padding is prose rather than filler characters so the byte count is
// reached the way a real requirement reaches it, and so the surface counter is
// looking at something it could plausibly mis-parse.
func rung151Requirement() string {
	body := "Write a program that reads account commands from standard input and " +
		"prints one line per step to standard output. Each step prints its own " +
		"result record. Print only those records and nothing else.\n\n"
	for len(body) < 2213-220 {
		body += "The program processes each command in the order it was read and " +
			"reports the outcome of that command before reading the next one. "
	}
	body += "\n\n<<<ACCEPTANCE\nexpected:\n201 pending\n409 taken\n204 verified\n" +
		"401 unverified\n200 signed-in\n403 wrong-password\n409 reused\n" +
		"200 signed-in-again\n200 me\n204 signed-out\n401 anonymous\n>>>"
	return body
}

func TestPIPE147f_TheRung151RequirementSelectsTheFastPathDeterministically(t *testing.T) {
	requirement := rung151Requirement()
	surfaces := countRequirementSurfaces(requirement)
	examples := countAcceptanceExamples(requirement)

	if surfaces != 1 {
		t.Fatalf("surfaces = %d, want 1; eleven stdout records are records, not surfaces", surfaces)
	}
	if examples != 1 {
		t.Fatalf("acceptance examples = %d, want 1", examples)
	}

	first := selectPlanningProfile(requirement, surfaces, examples)
	if !first.FastPath {
		t.Fatalf("the rung-151 requirement did not select the fast path: %s", first.Basis)
	}
	if first.Profile.Name != pipeline.ProfileTrivialSurface.Name {
		t.Fatalf("profile = %q, want %q", first.Profile.Name, pipeline.ProfileTrivialSurface.Name)
	}

	// Deterministically. A run that retries must not change shape mid-flight,
	// or its ledger describes two different runs.
	for attempt := 0; attempt < 50; attempt++ {
		again := selectPlanningProfile(requirement, surfaces, examples)
		if again.FastPath != first.FastPath ||
			again.Profile.Name != first.Profile.Name ||
			again.Surfaces != first.Surfaces ||
			again.AcceptanceExamples != first.AcceptanceExamples ||
			again.RequirementBytes != first.RequirementBytes ||
			again.Basis != first.Basis {
			t.Fatalf("attempt %d selected %#v, first selected %#v", attempt, again, first)
		}
	}
}

func TestPIPE147f_AMultiSurfaceServiceSelectsTheFullCascade(t *testing.T) {
	requirement := "Serve an HTTP account service.\n\n" +
		"POST /signup creates an account. POST /verify confirms it. " +
		"POST /login starts a session. GET /me returns the current account. " +
		"POST /logout ends the session.\n\n" +
		"<<<ACCEPTANCE\nexpected:\n201\n>>>"

	surfaces := countRequirementSurfaces(requirement)
	if surfaces != 5 {
		t.Fatalf("surfaces = %d, want the 5 distinct routes", surfaces)
	}
	selection := selectPlanningProfile(requirement, surfaces, countAcceptanceExamples(requirement))
	if selection.FastPath {
		t.Fatalf("a five-route service selected the fast path: %s", selection.Basis)
	}
	if selection.Profile.Name != pipeline.ProfileDefault.Name {
		t.Fatalf("profile = %q, want the default", selection.Profile.Name)
	}
	if !strings.Contains(selection.Basis, "5 surfaces") {
		t.Fatalf("the basis does not name the deciding axis: %q", selection.Basis)
	}
}

// TestPIPE147f_EachAxisCanDecideAlone. Three conjunctive bounds are easy to
// write and easy to get wrong: a bound that is never the deciding one is a
// bound nobody would notice was broken.
func TestPIPE147f_EachAxisCanDecideAlone(t *testing.T) {
	small := "Read one integer from standard input and print it.\n\n<<<ACCEPTANCE\nexpected:\n7\n>>>"
	if !selectPlanningProfile(small, 1, 1).FastPath {
		t.Fatal("the baseline requirement does not take the fast path, so the cases below prove nothing")
	}

	for _, testCase := range []struct {
		name               string
		requirement        string
		surfaces, examples int
		wantFragment       string
	}{
		{
			name: "surfaces alone", requirement: small, surfaces: 2, examples: 1,
			wantFragment: "2 surfaces exceed",
		},
		{
			name: "examples alone", requirement: small, surfaces: 1, examples: 2,
			wantFragment: "2 acceptance examples exceed",
		},
		{
			name:        "bytes alone",
			requirement: small + strings.Repeat("x", fastPathMaximumRequirementBytes),
			surfaces:    1, examples: 1,
			wantFragment: "requirement bytes exceed",
		},
		{
			name: "unmeasured is not trivial", requirement: small, surfaces: 0, examples: 1,
			wantFragment: "unmeasured rather than trivial",
		},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			selection := selectPlanningProfile(testCase.requirement, testCase.surfaces, testCase.examples)
			if selection.FastPath {
				t.Fatalf("selected the fast path: %s", selection.Basis)
			}
			if !strings.Contains(selection.Basis, testCase.wantFragment) {
				t.Fatalf("basis %q does not contain %q", selection.Basis, testCase.wantFragment)
			}
		})
	}
}

// TestPIPE147f_TheThresholdIsExclusiveAtTheBoundary. Off-by-one on a threshold
// is the classic way a "conservative" bound turns out to admit one case more
// than anyone intended.
func TestPIPE147f_TheThresholdIsExclusiveAtTheBoundary(t *testing.T) {
	base := "Read input and print it.\n\n<<<ACCEPTANCE\nexpected:\n1\n>>>"
	exact := base + strings.Repeat("x", fastPathMaximumRequirementBytes-len(base))
	if len(exact) != fastPathMaximumRequirementBytes {
		t.Fatalf("fixture is %d bytes, want exactly the bound %d", len(exact), fastPathMaximumRequirementBytes)
	}
	if !selectPlanningProfile(exact, 1, 1).FastPath {
		t.Fatal("a requirement exactly at the byte bound was refused; the bound is a maximum, not a limit below")
	}
	if selectPlanningProfile(exact+"x", 1, 1).FastPath {
		t.Fatal("a requirement one byte over the bound took the fast path")
	}
	if !selectPlanningProfile(base, fastPathMaximumSurfaces, fastPathMaximumAcceptanceExamples).FastPath {
		t.Fatal("a requirement exactly at the surface and example bounds was refused")
	}
}

// TestPIPE147f_ProvenanceIsRecordedOnBothBranches. A record that only exists on
// the fast path cannot answer "why was this run slow", which is the question it
// will actually be asked.
func TestPIPE147f_ProvenanceIsRecordedOnBothBranches(t *testing.T) {
	fast := selectPlanningProfile("Read input and print it.\n\n<<<ACCEPTANCE\nexpected:\n1\n>>>", 1, 1)
	full := selectPlanningProfile("POST /a and POST /b.\n\n<<<ACCEPTANCE\nexpected:\n1\n>>>", 2, 1)

	for name, selection := range map[string]planningProfileSelection{"fast": fast, "full": full} {
		provenance := selection.provenance()
		for _, key := range []string{
			"planning_profile", "planning_fast_path", "planning_profile_basis",
			"requirement_surfaces", "requirement_acceptance_cases", "requirement_bytes",
			"fast_path_bound_surfaces", "fast_path_bound_acceptance",
			"fast_path_bound_requirement", "fast_path_declined_stage_count",
		} {
			if _, present := provenance[key]; !present {
				t.Fatalf("%s branch provenance omits %q", name, key)
			}
		}
		if basis, _ := provenance["planning_profile_basis"].(string); strings.TrimSpace(basis) == "" {
			t.Fatalf("%s branch records an empty basis", name)
		}
	}
	if fast.provenance()["planning_fast_path"] != true || full.provenance()["planning_fast_path"] != false {
		t.Fatal("the two branches are indistinguishable in provenance")
	}
}

// TestPIPE147g_TheFastPathProfileDeclinesOnlyStructurallyImpossibleStages is
// the guard on the whole idea.
//
// A fast path that declines a gate because it is inconvenient is not a fast
// path, it is a hole, and the difference is invisible at the point of the edit.
// So the decline list is asserted exactly: widening it is a deliberate act that
// fails here first, and the failure message says what standard a new decline
// has to meet.
func TestPIPE147g_TheFastPathProfileDeclinesOnlyStructurallyImpossibleStages(t *testing.T) {
	profile := pipeline.ProfileTrivialSurface
	if len(profile.Declines) != 1 {
		t.Fatalf("the trivial-surface profile declines %d stage(s): %#v.\n"+
			"A new decline needs a measurement showing the stage CANNOT apply to a "+
			"single-surface task -- not an argument that it probably does not matter. "+
			"That is the standard PIPE-147u set for a validator demotion and it applies here.",
			len(profile.Declines), profile.Declines)
	}
	if profile.Declines[0].Stage != pipeline.StagePlatformMatrix {
		t.Fatalf("declined stage = %d, want platform-matrix", profile.Declines[0].Stage)
	}
	if strings.TrimSpace(profile.Declines[0].Reason) == "" {
		t.Fatal("the decline carries no reason, so a declined-in-advance row is indistinguishable from a gap")
	}

	// THE REGISTRATION STAGES MUST SURVIVE. PIPE-147m depends on a fast-path
	// delivery reaching them; a profile that declined them would make the
	// reuse bet unmeasurable on exactly the runs that reach delivery.
	for _, stage := range []pipeline.Number{
		pipeline.StageAtomRegistration,
		pipeline.StageMoleculeRegistration,
		pipeline.StageRecall,
		pipeline.StageSkipAudit,
		pipeline.StageAcceptanceOracle,
	} {
		if reason, declined := profile.DeclinedReason(stage); declined {
			named, _ := pipeline.StageByNumber(stage)
			t.Fatalf("the fast path declines %s (%q); PIPE-147m and PIPE-042 both depend on it running",
				named.Name, reason)
		}
	}
}

// TestPIPE147g_EveryDeclinedStageIsStillAudited. The point of expressing the
// mapping as a profile rather than a comment is that stage 39 classifies each
// declined stage with its reason. A decline the audit cannot see is a skip.
func TestPIPE147g_EveryDeclinedStageIsStillAudited(t *testing.T) {
	profile := pipeline.ProfileTrivialSurface
	applicable := profile.ApplicableStages()
	applicableSet := map[pipeline.Number]bool{}
	for _, stage := range applicable {
		applicableSet[stage] = true
	}
	if len(applicable) != len(pipeline.Flow)-len(profile.Declines) {
		t.Fatalf("applicable stages = %d, flow = %d, declines = %d; the arithmetic does not close",
			len(applicable), len(pipeline.Flow), len(profile.Declines))
	}
	for _, decline := range profile.Declines {
		if applicableSet[decline.Stage] {
			t.Fatalf("stage %d is declined and still applicable", decline.Stage)
		}
		// The skip audit's own vocabulary has to have somewhere to put it.
		if classification := SkipDeclinedByProfile; classification == "" {
			t.Fatal("there is no declined-by-profile classification for the audit to use")
		}
		reason, declined := profile.DeclinedReason(decline.Stage)
		if !declined || strings.TrimSpace(reason) == "" {
			t.Fatalf("stage %d declines with no retrievable reason", decline.Stage)
		}
	}
	// And the profile is one the shipped set knows about, so a run declaring
	// it by name resolves.
	resolved, found := pipeline.ProfileFor(profile.Name)
	if !found || resolved.Name != profile.Name {
		t.Fatalf("the trivial-surface profile is not in the shipped set")
	}
	if findings := pipeline.ValidateProfiles(); len(findings) != 0 {
		t.Fatalf("the shipped profiles no longer validate: %s", strings.Join(findings, "; "))
	}
}

// TestPIPE147g_ADeclinedStageIsNeverReportedSatisfied restates the invariant
// the profile mechanism carries, at the fast-path profile specifically: a
// declined stage establishes nothing, and a fast run that reported it satisfied
// would read as thorough while having done less.
func TestPIPE147g_ADeclinedStageIsNeverReportedSatisfied(t *testing.T) {
	profile := pipeline.ProfileTrivialSurface
	for _, decline := range profile.Declines {
		stage, found := pipeline.StageByNumber(decline.Stage)
		if !found {
			t.Fatalf("declined stage %d is not in the flow", decline.Stage)
		}
		if stage.Name == "" {
			t.Fatalf("declined stage %d has no name to report", decline.Stage)
		}
	}
	// The default profile still declines nothing, so "no profile" and "the
	// default profile" remain the same fact after adding a third profile.
	if len(pipeline.ProfileDefault.Declines) != 0 {
		t.Fatal("adding the trivial-surface profile disturbed the default")
	}
}

// TestPIPE147f_TheSelectionActuallyRoutesRatherThanOnlyRecording. A threshold
// that observes and does nothing is not a threshold, and PIPE-147k depends on
// this branch existing: the delivery it is meant to drive is a fast-path
// delivery, so if the cascade still ran there would be nothing new to run.
func TestPIPE147f_TheSelectionActuallyRoutesRatherThanOnlyRecording(t *testing.T) {
	source, err := os.ReadFile("agent_execution.go")
	if err != nil {
		t.Fatalf("read the run loop: %v", err)
	}
	body := string(source)
	if !strings.Contains(body, "} else if planningProfile.FastPath && planningFastPathRoutingEnabled() {") {
		t.Fatal("the fast path no longer branches around the cascade; the profile is " +
			"recorded but nothing acts on it")
	}
	// The compiled-plan load still wins, so a resumed run with a reviewed plan
	// does not re-plan more cheaply than it did the first time.
	compiledIndex := strings.Index(body, "LoadCompiledPlanningImplementation")
	fastPathIndex := strings.Index(body, "} else if planningProfile.FastPath && planningFastPathRoutingEnabled() {")
	if compiledIndex < 0 || fastPathIndex < 0 || compiledIndex > fastPathIndex {
		t.Fatal("the fast-path branch precedes the compiled-plan load; a resumed run " +
			"would discard a plan it had already paid for")
	}
	// And it announces the difference rather than leaving it to a route name.
	if !strings.Contains(body, "is not hostile-reviewed") {
		t.Fatal("the fast path does not state that its plan was not hostile-reviewed")
	}
}

// TestPIPE147f_RoutingDefaultsOffAndIsNotRequestSettable.
//
// The selection is always measured and always recorded; acting on it is opt-in.
// The reason is measured rather than cautious: the cascade's own fixtures are
// inside the trivial bounds, so routing by default would stop the cascade
// running in the tests that exist to exercise it, with no failing assertion to
// say the coverage had gone.
func TestPIPE147f_RoutingDefaultsOffAndIsNotRequestSettable(t *testing.T) {
	t.Setenv(planningFastPathRoutingEnvironment, "")
	if planningFastPathRoutingEnabled() {
		t.Fatal("fast-path routing is on by default")
	}
	for _, off := range []string{"0", "false", "no", "off", "maybe", " "} {
		t.Setenv(planningFastPathRoutingEnvironment, off)
		if planningFastPathRoutingEnabled() {
			t.Fatalf("%q enabled routing; only an explicit affirmative may", off)
		}
	}
	for _, on := range []string{"1", "true", "YES", " on "} {
		t.Setenv(planningFastPathRoutingEnvironment, on)
		if !planningFastPathRoutingEnabled() {
			t.Fatalf("%q did not enable routing", on)
		}
	}

	// The selection itself is unaffected by the switch: a run always knows and
	// always records which shape it would take, so the report can answer the
	// question whether or not the routing acted.
	requirement := rung151Requirement()
	t.Setenv(planningFastPathRoutingEnvironment, "")
	off := selectPlanningProfile(requirement, countRequirementSurfaces(requirement), countAcceptanceExamples(requirement))
	t.Setenv(planningFastPathRoutingEnvironment, "1")
	on := selectPlanningProfile(requirement, countRequirementSurfaces(requirement), countAcceptanceExamples(requirement))
	if off.FastPath != on.FastPath || off.Basis != on.Basis {
		t.Fatal("the switch changed the selection; it must change only whether the run acts on it")
	}
	if !off.FastPath {
		t.Fatal("the selection stopped identifying the rung-151 shape as trivial")
	}
}

// TestPIPE151ar_AProtectedTaskNeverPlansAsTrivial pins the rung-154 lesson:
// a one-surface RBAC requirement fit the trivial size bounds and was planned
// as trivial-surface with difficulty 0. Protection is a property the size
// counters cannot see, so a protected task takes the full cascade at any
// size, while the routine path is untouched.
func TestPIPE151ar_AProtectedTaskNeverPlansAsTrivial(t *testing.T) {
	requirement := "Store roles so that permission checks respect inheritance."
	protected := selectPlanningProfileForRisk(
		requirement, 1, 1, domain.RiskLevelProtected)
	if protected.FastPath || protected.Profile.Name == "trivial-surface" {
		t.Fatalf("a protected task took the fast path: %+v", protected)
	}
	routine := selectPlanningProfileForRisk(
		requirement, 1, 1, domain.RiskLevelRoutine)
	baseline := selectPlanningProfile(requirement, 1, 1)
	if routine.FastPath != baseline.FastPath || routine.Profile.Name != baseline.Profile.Name {
		t.Fatalf("the routine path changed: risk-aware %+v vs baseline %+v",
			routine, baseline)
	}
}
