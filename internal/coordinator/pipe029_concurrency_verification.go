package coordinator

import (
	"context"
	"fmt"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"

	"codeflux.dev/codeflux/internal/pipeline"
)

// PIPE-029. concurrency-verification (stage 51) tests the ordering and
// atomicity claims pipeline.ConcurrencyModel (PIPE-025, stage 47) declares,
// and separately records the Go race detector's own status against the
// produced program.
//
// PLATFORM CONSTRAINT, and why the two halves are kept apart: this
// repository's own development host is windows/arm64, a platform `go test
// -race` refuses outright -- cmd/codeflux-dev's runRace (main.go) and
// AGENTS.md both say so, and the detector only actually runs in the
// declared Ubuntu amd64 CI job. A stage that shelled out to `go test -race`
// unconditionally and reported whatever it got back would, on this host,
// either fail every run for a reason that has nothing to do with the
// produced program, or -- worse -- read a refusal as "no race found" and
// report satisfied. Both are the fabricated/silent-pass evidence shape this
// repository's assurance rules forbid. So the race detector's own fact is
// recorded through the same three-valued vocabulary R36-SPINE-012
// established for a resource fact nobody looked at:
// ResourceMeasured/ResourceUnmeasured/ResourceNotRequired
// (r36spine012_resource_measurement.go), never collapsed into the overall
// pass/fail.
//
// TESTING ORDERING/ATOMICITY UNDER INTERLEAVING WITHOUT THE DETECTOR is the
// separate, genuinely checkable-anywhere half. PIPE-025's ConcurrencyModel
// is prose -- "Requirement states the required ordering... specific enough
// to test" -- and turning that prose into something an interleaving harness
// can execute requires a probe that knows how to drive the real shared
// item, which only the code implementing the claim can supply (PIPE-025's
// ConcurrencyModel deliberately carries no runnable code; it is checkable
// with no race detector, on any host, precisely because it never touches
// runtime behaviour). ClaimProbe is that minimal executable shape. The
// technique this file picks, from the three the ticket names as legitimate,
// is repeated randomized runs from a pinned base seed, launched
// concurrently against each other for interleaving diversity rather than
// run one after another -- and its limit is stated in every claim's own
// recorded Detail rather than left implicit: a clean run across N
// concurrently launched interleavings from a pinned seed shows no violation
// was hit AT THIS CONCURRENCY LEVEL AND SEED RANGE, not that none can
// occur. Only the race detector, reported separately, could show absence,
// and its own status says plainly whether it ran.

// ClaimProbe is the executable half of one PIPE-025 ordering or atomicity
// claim: given a seed, it drives the real shared item under concurrent
// access and reports a non-nil error naming the violation the first time
// the declared requirement does not hold for that run.
//
// A declared claim with no registered ClaimProbe is reported
// ResourceUnmeasured, never assumed to hold and never silently dropped from
// the evidence -- "no probe" and "probe ran clean" are different facts.
type ClaimProbe func(seed int64) error

// concurrencyClaimKey is how checkConcurrencyVerification looks a claim's
// probe up in the caller-supplied map: by claim kind ("ordering" or
// "atomicity") and the SharedItem.Name the claim is about, matching
// pipeline.OrderingClaim.Shared / pipeline.AtomicityClaim.Shared.
func concurrencyClaimKey(kind, shared string) string {
	return kind + ":" + shared
}

// ClaimOutcome is what one declared claim's own interleaving evidence
// found. Held is meaningful only when Evidence.Status is ResourceMeasured;
// a caller must check Evidence.Status first, the same discipline
// ResourceDimensionReport already documents for its own Value field.
type ClaimOutcome struct {
	// Kind is "ordering" or "atomicity".
	Kind string
	// Shared is the SharedItem.Name the claim is about.
	Shared string
	// Requirement is the claim's own prose, carried through so a reader of
	// a violated claim sees what was supposed to hold, not only that it did
	// not.
	Requirement string
	Evidence    ResourceDimensionReport
	Held        bool
	Iterations  int
}

// concurrencyClaimIterations is the default number of concurrently launched
// probe invocations per declared claim when the caller does not override it.
const concurrencyClaimIterations = 64

// runClaimProbe launches iterations concurrent invocations of the claim's
// registered probe, each from a distinct seed in [baseSeed, baseSeed+
// iterations), and reports the first violation any of them finds. Launching
// them concurrently against each other, rather than one after another, is
// what gives a check-then-act style defect (the shape PIPE-025's own doc
// comment names in pipelineLedger.recordMeasured) room to actually
// interleave; a probe that internally forces its own scheduling window
// (an explicit barrier, not sleep-based timing) turns that room into a
// deterministic reproduction rather than a timing-dependent one.
func runClaimProbe(
	kind, shared, requirement string, probes map[string]ClaimProbe,
	iterations int, baseSeed int64,
) ClaimOutcome {
	probe, registered := probes[concurrencyClaimKey(kind, shared)]
	if !registered {
		return ClaimOutcome{
			Kind: kind, Shared: shared, Requirement: requirement,
			Evidence: ResourceDimensionReport{
				Status: ResourceUnmeasured,
				Detail: fmt.Sprintf(
					"no interleaving probe is registered for the %s claim on "+
						"%q; nothing exercised it this run, so it is honestly "+
						"unmeasured rather than assumed to hold", kind, shared),
			},
		}
	}
	if iterations <= 0 {
		iterations = concurrencyClaimIterations
	}

	var wait sync.WaitGroup
	errs := make([]error, iterations)
	for index := 0; index < iterations; index++ {
		wait.Add(1)
		go func(slot int) {
			defer wait.Done()
			errs[slot] = probe(baseSeed + int64(slot))
		}(index)
	}
	wait.Wait()

	for index, err := range errs {
		if err == nil {
			continue
		}
		return ClaimOutcome{
			Kind: kind, Shared: shared, Requirement: requirement,
			Evidence: ResourceDimensionReport{
				Status: ResourceMeasured,
				Detail: fmt.Sprintf(
					"violated on interleaving %d/%d (seed %d): %v -- repeated "+
						"randomized concurrent runs from a pinned base seed can "+
						"show a violation, but %d clean runs at this concurrency "+
						"level cannot prove one is absent, only that none was hit "+
						"at this seed range", index+1, iterations,
					baseSeed+int64(index), err, iterations),
			},
			Held: false, Iterations: iterations,
		}
	}
	return ClaimOutcome{
		Kind: kind, Shared: shared, Requirement: requirement,
		Evidence: ResourceDimensionReport{
			Status: ResourceMeasured,
			Detail: fmt.Sprintf(
				"held across %d concurrently launched interleavings from base "+
					"seed %d -- this shows no violation was hit at this "+
					"concurrency level and seed range, not that none can occur; "+
					"the race detector, reported separately, is what could show "+
					"that, and its own status is recorded independently",
				iterations, baseSeed),
		},
		Held: true, Iterations: iterations,
	}
}

// raceDetectorCapability mirrors cmd/codeflux-dev's runRace platform gate
// (cmd/codeflux-dev/main.go) rather than reimplementing a broader Go
// race-support matrix that could silently drift from it: the one host this
// repository's own test-race command refuses outright is windows/arm64,
// this development machine, in favor of the declared Ubuntu amd64 CI job.
// AGENTS.md states the same fact in prose. Recording the reason here, not
// only a boolean, is what lets checkConcurrencyVerification's evidence name
// why the detector did not run rather than merely that it did not.
func raceDetectorCapability() (supported bool, reason string) {
	if runtime.GOOS == "windows" && runtime.GOARCH == "arm64" {
		return false, fmt.Sprintf(
			"go test -race is unavailable on %s/%s (this host); it runs only "+
				"in the declared Ubuntu amd64 CI job, per cmd/codeflux-dev's "+
				"test-race command and AGENTS.md", runtime.GOOS, runtime.GOARCH)
	}
	return true, ""
}

// concurrencyRaceTimeout bounds the mediated `go test -race` this stage
// runs, matching cmd/codeflux-dev's own runRace timeout for the same reason
// it gives: race instrumentation can push a large suite past Go's default
// ten-minute package timeout.
const concurrencyRaceTimeout = 20 * time.Minute

// runRaceDetector records the race detector's own three-valued status. On
// a platform it cannot run on (supported false), it reports
// ResourceUnmeasured with the caller-supplied reason and never invokes
// runner at all -- never a fabricated clean result for a detector that
// never ran. Where the platform is capable, it shells out to `go test
// -race ./...` through runner, which in production is
// execution.mediatedVerificationStageRunner (agent_stage_checks.go): the
// same PIPE-131 mediated-command boundary checkComplexityWithRunner
// already routes its own `go test` invocations through, never a raw
// exec.Command call.
//
// supported and reason are taken as parameters, produced by
// raceDetectorCapability, rather than this function calling
// raceDetectorCapability itself: raceDetectorCapability answers a fact
// about the host this process is actually running on, which is fixed and
// not something a test can vary, while this function's own branching --
// whether the mediated runner is invoked at all, and how its three possible
// results are classified -- is exactly what needs to be exercised on every
// host, including this repository's own windows/arm64 development machine,
// where raceDetectorCapability itself can only ever report unsupported.
func runRaceDetector(
	ctx context.Context, worktree string, supported bool, reason string,
	runner verificationStageRunner,
) ResourceDimensionReport {
	if !supported {
		return ResourceDimensionReport{Status: ResourceUnmeasured, Detail: reason}
	}
	if runner == nil {
		return ResourceDimensionReport{
			Status: ResourceUnmeasured,
			Detail: "this platform supports go test -race but this check was " +
				"given no command runner to invoke it with",
		}
	}
	output, succeeded, timedOut, err := runner(
		ctx, worktree, "concurrency-verification",
		[]string{"test", "-race", "-timeout=20m", "./..."}, concurrencyRaceTimeout)
	if err != nil {
		return ResourceDimensionReport{
			Status: ResourceUnmeasured,
			Detail: "the race detector could not be started: " + err.Error(),
		}
	}
	if timedOut {
		return ResourceDimensionReport{
			Status: ResourceUnmeasured,
			Detail: "go test -race did not complete inside its process-tree timeout",
		}
	}
	trimmed := strings.TrimSpace(output)
	if !succeeded {
		if strings.Contains(output, "DATA RACE") {
			return ResourceDimensionReport{
				Status: ResourceMeasured,
				Detail: "go test -race reported a data race: " + firstLineOf(trimmed),
			}
		}
		return ResourceDimensionReport{
			Status: ResourceMeasured,
			Detail: "go test -race failed for a reason other than a reported " +
				"data race: " + firstLineOf(trimmed),
		}
	}
	return ResourceDimensionReport{
		Status: ResourceMeasured,
		Detail: "go test -race completed with no reported data race",
	}
}

// concurrencyVerificationPolicyVersion is bumped whenever this stage's
// evidence shape changes, the same convention performancePolicyVersion
// (agent_performance.go) already establishes.
const concurrencyVerificationPolicyVersion = "concurrency-verification-v1"

// checkConcurrencyVerification is PIPE-029's performer
// (AgentExecution.checkConcurrencyVerification in pipeline.Checks).
//
// model is PIPE-025's own accessor (pipeline.ConcurrencyModel,
// pipe025_concurrency_model.go). A model with no ConcurrentUnit and no
// SharedItem is PIPE-025's own honest declaration of a fully sequential
// program, and this stage answers it the same way: not-required, reported
// through skipped rather than treated as an untested claim.
//
// probes supplies the executable half PIPE-025 deliberately does not carry;
// see ClaimProbe's own doc comment. iterations and baseSeed override
// runClaimProbe's defaults; either left at zero uses the package default.
// runner is verificationStageRunner (agent_stage_checks.go); see
// runRaceDetector's own doc comment for what production and test callers
// pass.
func (execution *AgentExecution) checkConcurrencyVerification(
	ctx context.Context, worktree string, model pipeline.ConcurrencyModel,
	probes map[string]ClaimProbe, iterations int, baseSeed int64,
	runner verificationStageRunner,
) stageOutcome {
	if len(model.Units) == 0 && len(model.Shared) == 0 {
		return skippedEmptyPopulation(
			"not-required: the concurrency model declares no concurrent "+
				"units and no shared state, so there is nothing for an "+
				"interleaving harness or the race detector to exercise",
			"concurrent units and shared state in the concurrency model",
			"the concurrency model derived from a go/ast scan of the produced source")
	}

	claims := make([]ClaimOutcome, 0, len(model.Ordering)+len(model.Atomicity))
	for _, claim := range model.Ordering {
		claims = append(claims, runClaimProbe(
			"ordering", claim.Shared, claim.Requirement, probes, iterations, baseSeed))
	}
	for _, claim := range model.Atomicity {
		claims = append(claims, runClaimProbe(
			"atomicity", claim.Shared, claim.Requirement, probes, iterations, baseSeed))
	}

	supported, unsupportedReason := raceDetectorCapability()
	race := runRaceDetector(ctx, worktree, supported, unsupportedReason, runner)

	evidence := map[string]any{
		"policy":               concurrencyVerificationPolicyVersion,
		"race_detector_status": string(race.Status),
		"race_detector_detail": race.Detail,
		"claims":               claims,
	}

	var violated, unmeasured []string
	for _, claim := range claims {
		name := fmt.Sprintf("%s claim on %q", claim.Kind, claim.Shared)
		switch claim.Evidence.Status {
		case ResourceMeasured:
			if !claim.Held {
				violated = append(violated, name)
			}
		case ResourceUnmeasured:
			unmeasured = append(unmeasured, name)
		}
	}
	sort.Strings(violated)
	sort.Strings(unmeasured)

	if len(violated) > 0 {
		return broke(fmt.Sprintf(
			"violated under interleaving: %s (race detector: %s)",
			strings.Join(violated, "; "), race.Status), evidence)
	}
	if len(unmeasured) > 0 {
		return skippedWith(fmt.Sprintf(
			"no interleaving probe is registered for: %s; this run cannot say "+
				"whether they hold (race detector: %s)",
			strings.Join(unmeasured, "; "), race.Status), evidence)
	}
	return held(fmt.Sprintf(
		"%d ordering/atomicity claim(s) held across every interleaving run "+
			"(race detector: %s)", len(claims), race.Status), evidence)
}
