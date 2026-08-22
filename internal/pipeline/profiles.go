package pipeline

import "fmt"

// ProfileDecline is one stage a RunProfile marks inapplicable before the run
// starts, and the reason (PIPE-046).
//
// docs/plan.md §33, "Declared profiles": "A pure library does not need
// crash-recovery; a filter does not need compatibility. The run declares its
// profile up front and marks stages inapplicable before it starts. A skip
// declared in advance is a decision; a skip discovered at runtime is an
// excuse." Reason is what turns a decline into the former: a stage recorded
// skipped with no reason attached is indistinguishable from one a check
// simply never got to.
type ProfileDecline struct {
	// Stage is the position in the flow this decline names. It must be a
	// stage Flow declares — ValidateProfiles reports one that is not.
	Stage Number
	// Reason states, in one sentence, what about the task class makes this
	// stage not apply, so a reader of a declined-in-advance row sees why
	// without having to trust the profile's name alone.
	Reason string
}

// RunProfile declares, before a run starts, which stages of the flow do not
// apply to the task class this run is (PIPE-046).
//
// A profile only ever narrows the flow — it removes stages a task class
// genuinely has no use for, such as a pure library's lack of a runnable
// command for hostile-input probing, and it cannot add one Flow does not
// already declare. It never marks a stage satisfied: a declined stage is
// still recorded, still visible in the ledger, and still counted by the skip
// audit — declining it in advance only changes why it established nothing,
// from an unexplained gap into a decision made before any check ran.
type RunProfile struct {
	// Name identifies the profile. It is the value a run and the ledger it
	// writes carry to say which profile applied.
	Name string
	// Description states, in a sentence, what a task has to be for this
	// profile to fit it.
	Description string
	// Declines lists every stage this profile marks inapplicable in advance.
	// A profile with no entries — ProfileDefault — declines nothing: every
	// stage the flow declares still applies.
	Declines []ProfileDecline
}

// ProfileDefault is every run's profile unless one is declared otherwise. It
// declines nothing, so it changes no behavior on its own: it exists so
// "no profile was declared" and "the default profile was declared" read the
// same way, rather than leaving the zero value of RunProfile — an empty
// Name — to stand in for both.
var ProfileDefault = RunProfile{
	Name:        "default",
	Description: "Every stage the flow declares applies; nothing is declined in advance.",
}

// ProfileLibrary fits a task whose deliverable is an importable package with
// no runnable command of its own and no declared cross-compilation target —
// exactly the docs/plan.md §33 example: "A pure library does not need
// crash-recovery."
//
// It declines:
//
//   - adversarial: the gate is "hostile input produces no violation and no
//     sensitive value reaches the output," which presumes a program a run
//     can feed input to. A library with no `main` and no produced command has
//     no such surface, so the check has nothing to probe — today that shows
//     up as a runtime skip inside AgentExecution.probeProducedCommands; this
//     profile makes the same fact a decision recorded before the attempt
//     starts.
//   - platform-matrix: the gate is "every platform the program claims is
//     answered." A library that declares no cross-compilation target claims
//     no platform beyond the host it was built on, so there is nothing this
//     stage exists to answer for.
//   - crash-recovery (PIPE-046, once StageCrashRecovery/PIPE-036 existed for
//     it to name): the gate kills the produced program at arbitrary points
//     and requires a safe, idempotent restart. Killing and restarting
//     presumes the same runnable command adversarial's decline already
//     established a library does not produce, so the same fact declines a
//     second stage rather than being rediscovered as a runtime skip once
//     PIPE-036's performer ships. This is the docs/plan.md §33 example this
//     profile is named for, made concrete the moment the flow had a number
//     for the stage it names.
var ProfileLibrary = RunProfile{
	Name: "library",
	Description: "An importable package with no runnable command of its own " +
		"and no declared cross-compilation target.",
	Declines: []ProfileDecline{
		{StageAdversarial, "no runnable command exists for hostile input to reach"},
		{StagePlatformMatrix, "no cross-compilation target is declared to answer for"},
		{StageCrashRecovery, "no runnable command exists for a crash to interrupt and restart"},
	},
}

// ProfileTrivialSurface fits a task whose deliverable is one runnable surface
// satisfying one acceptance example -- the shape of every rung the ladder has
// actually been run against (PIPE-147f, PIPE-147g).
//
// WHAT IT DECLINES, AND WHY THE LIST IS SHORT ON PURPOSE.
//
// The temptation with a fast path is to decline everything that looks like
// overhead for a small program, which converts a profile into a way of not
// running gates. A declined stage is a stage that never establishes anything,
// and on a run that then delivers, the difference between "declined because it
// could not apply" and "declined because we were in a hurry" is the difference
// between a fast path and a hole.
//
// So this profile declines only what is STRUCTURALLY impossible for the task
// class, on the same standard ProfileLibrary is held to:
//
//   - platform-matrix: the gate is "every platform the program claims is
//     answered". A single-surface task with no declared cross-compilation
//     target claims no platform beyond its build host, so there is nothing for
//     the stage to answer for. This is the identical argument ProfileLibrary
//     makes, applied to a different task class.
//
// Everything else the flow declares still applies, including every atom and
// molecule stage. A trivial surface may still decompose into atoms, and the
// registration stages in particular must keep running -- PIPE-147m depends on
// a fast-path delivery reaching them, and a profile that declined them would
// make the reuse bet unmeasurable on exactly the runs that reach delivery.
//
// Widening this list is ordinary work and requires the same thing PIPE-147u
// required of a validator demotion: a measurement showing the stage cannot
// apply, not an argument that it probably does not matter.
var ProfileTrivialSurface = RunProfile{
	Name: "trivial-surface",
	Description: "One runnable surface satisfying one acceptance example, with no " +
		"declared cross-compilation target.",
	Declines: []ProfileDecline{
		{StagePlatformMatrix, "no cross-compilation target is declared to answer for"},
	},
}

// ProfileNonGoRepository is PIPE-125's recorded SPIKE decision, given a
// profile rather than left as prose, so PIPE-046's mechanism can carry it the
// same way it carries every other declared scope choice.
//
// THE QUESTION. Point a run at a repository outside this product's declared
// scope and, before this profile existed, every stage still attempted its
// work: `go build ./...` against a repository with no buildable Go package,
// `go/parser` walks that find zero Go source, coverage and mutation over a
// suite that does not exist. Each of those attempts reports StateFailed or
// StateNotImplemented for a reason that has nothing to do with the run's own
// correctness — the repository was never a fit for this flow — and a reader
// of the ledger sees forty-one rows of failure that look exactly like forty-
// one defects. docs/plan.md's frozen prototype contract already answers the
// scope question directly: "Repository intelligence is Go-first. ... Non-Go
// repositories may be opened only as explicitly labeled experimental inputs
// until a language-specific mapping and validation contract exists."
// (`M00-006`, `M00-007`). What was missing was a place for that answer to
// reach the ledger.
//
// THE DECISION. Record it as a profile, and decline every stage the flow
// currently declares, not a chosen subset. This is deliberately unlike
// ProfileTrivialSurface, whose own doc comment warns against declining
// "everything that looks like overhead" — that warning is about a profile
// narrowing checks on work that is otherwise in scope, which turns
// convenience into a hole. Here there is no in-scope work to narrow: every
// check in the current forty-one-stage flow either shells out to the Go
// toolchain directly (build, vet, test, coverage, mutation) or parses
// produced source with go/parser (atoms, molecules, contracts, completeness,
// anti-patterns) — there is no stage this repository class could satisfy,
// because PIPE-122, the ticket that would let the flow discover a
// repository's own build and test commands instead of assuming Go's, has
// not shipped. Declining everything here is therefore the same
// "structurally impossible for the task class" standard ProfileLibrary and
// ProfileTrivialSurface are held to, applied to the one case where it
// happens to cover the whole flow rather than one or two stages of it.
//
// Declines is built from Flow itself, at package initialization, rather than
// written out stage by stage: a hand-maintained list silently stops
// declining "every stage" the moment a new stage is appended to Flow and
// nobody remembers to add it here, which is exactly the kind of gap this
// profile exists to close. ValidateProfiles still checks the result the same
// way it checks a hand-written list — every stage named, no duplicate, every
// reason non-empty — so a defect in the generator is still caught, not
// merely assumed away by construction.
//
// WHAT CLOSES THIS DECISION. Once PIPE-122 (repository-command discovery)
// and PIPE-123 (a module not at the worktree root, and build tags) land, at
// least some stages become answerable for a non-Go repository — though
// likely not the Go-source-shaped ones (atoms, molecules, contracts), which
// may need a language-specific mapping M00-007 also names as still missing.
// Narrowing this profile's Declines at that point, the same way widening
// ProfileTrivialSurface's requires a measurement rather than an argument, is
// the follow-up; it is not this SPIKE's decision to make in advance of that
// work existing.
//
// INTEGRATION STATUS, same caveat PIPE-046/PIPE-047 recorded for
// ProfileLibrary and ProfileTrivialSurface (docs/plan.md §33, "Declared Run
// Profiles, As Shipped"): this profile is declared and provably correct
// against ApplicableStages and ClassifyDeclineForProfile in isolation, but
// nothing yet selects it for a run based on the repository's detected
// language — that selection, and the three production call sites
// (agent_stage_runner.go, skip_audit.go, pipelineledger/model.go) that would
// make any declared profile live for a real run, are PIPE-046a's scope, not
// this ticket's.
var ProfileNonGoRepository = RunProfile{
	Name: "non-go-repository",
	Description: "A repository outside this product's Go-first prototype " +
		"boundary (docs/plan.md M00-006/M00-007), for which no stage in the " +
		"current flow has a language-specific mapping and validation contract.",
	Declines: declineEveryFlowStage(nonGoRepositoryDeclineReason),
}

// nonGoRepositoryDeclineReason is the one sentence every stage's decline
// carries under ProfileNonGoRepository. It is a single scope decision, not
// forty-one independent ones, so it reads the same on every declined row: a
// reader comparing two rows sees the same reason rather than wondering
// whether they differ.
const nonGoRepositoryDeclineReason = "this repository is outside the Go-" +
	"first prototype boundary (docs/plan.md M00-006/M00-007); PIPE-122's " +
	"repository-command discovery has not shipped, so no stage in the " +
	"current flow can execute against it"

// declineEveryFlowStage builds a ProfileDecline for every stage Flow
// currently declares, all carrying the same reason — the shape
// ProfileNonGoRepository needs and no other shipped profile does, since
// every other profile declines a small, explicitly named subset.
func declineEveryFlowStage(reason string) []ProfileDecline {
	declines := make([]ProfileDecline, 0, len(Flow))
	for _, stage := range Flow {
		declines = append(declines, ProfileDecline{Stage: stage.Number, Reason: reason})
	}
	return declines
}

// Profiles is every profile the product ships (PIPE-046). ProfileDefault is
// always first, so a caller that wants "the profile" for a task carrying no
// explicit choice can take Profiles[0] rather than special-casing an empty
// name.
var Profiles = []RunProfile{
	ProfileDefault, ProfileLibrary, ProfileTrivialSurface, ProfileNonGoRepository,
}

// ProfileFor returns the shipped profile of the given name.
func ProfileFor(name string) (RunProfile, bool) {
	for _, profile := range Profiles {
		if profile.Name == name {
			return profile, true
		}
	}
	return RunProfile{}, false
}

// DeclinedReason reports whether this profile marks a stage inapplicable in
// advance, and why.
func (profile RunProfile) DeclinedReason(stage Number) (string, bool) {
	for _, decline := range profile.Declines {
		if decline.Stage == stage {
			return decline.Reason, true
		}
	}
	return "", false
}

// ApplicableStages returns every stage of Flow this profile does not decline,
// in flow order (PIPE-046).
//
// This is the set a scheduler actually wants: fed to RestrictToStages in
// place of the whole flow, it produces a dependency table with the declined
// stages already removed, so RunConcurrently never invokes a Runner for one
// of them at all — the stage is a decision recorded before the run starts,
// not a check that ran and found nothing to do.
func (profile RunProfile) ApplicableStages() []Number {
	applicable := make([]Number, 0, len(Flow))
	for _, stage := range Flow {
		if _, declined := profile.DeclinedReason(stage.Number); declined {
			continue
		}
		applicable = append(applicable, stage.Number)
	}
	return applicable
}

// ValidateProfiles reports every disagreement it can find between Profiles
// and the rest of the package's declared vocabulary, following the shape
// ValidateChecks, ValidateRequirements, and ValidateResourceClasses already
// established.
//
// It checks, independently:
//
//  1. every profile has a non-empty, unique Name;
//  2. every decline names a stage Flow actually declares;
//  3. no profile declines the same stage twice;
//  4. every decline carries a non-empty Reason;
//  5. ProfileDefault itself declines nothing, which is what lets a caller
//     treat "no profile declared" and "the default profile declared" as the
//     same fact.
func ValidateProfiles() []string {
	var findings []string

	declaredStages := make(map[Number]struct{}, len(Flow))
	for _, stage := range Flow {
		declaredStages[stage.Number] = struct{}{}
	}

	names := make(map[string]int, len(Profiles))
	for _, profile := range Profiles {
		if profile.Name == "" {
			findings = append(findings, "a profile has no name")
		} else {
			names[profile.Name]++
		}

		seen := make(map[Number]struct{}, len(profile.Declines))
		for _, decline := range profile.Declines {
			if _, exists := declaredStages[decline.Stage]; !exists {
				findings = append(findings, fmt.Sprintf(
					"profile %q declines stage %d, which is not in the flow",
					profile.Name, decline.Stage))
				continue
			}
			if _, duplicate := seen[decline.Stage]; duplicate {
				findings = append(findings, fmt.Sprintf(
					"profile %q declines stage %d more than once",
					profile.Name, decline.Stage))
			}
			seen[decline.Stage] = struct{}{}
			if decline.Reason == "" {
				stage, _ := StageByNumber(decline.Stage)
				findings = append(findings, fmt.Sprintf(
					"profile %q declines stage %d (%s) with no reason recorded",
					profile.Name, decline.Stage, stage.Name))
			}
		}
	}
	for name, count := range names {
		if count > 1 {
			findings = append(findings, fmt.Sprintf(
				"profile name %q is declared %d times", name, count))
		}
	}

	if len(ProfileDefault.Declines) != 0 {
		findings = append(findings, fmt.Sprintf(
			"ProfileDefault declines %d stage(s); the default profile must "+
				"decline nothing, or a run declaring no profile and a run "+
				"declaring \"default\" would behave differently",
			len(ProfileDefault.Declines)))
	}

	return findings
}
