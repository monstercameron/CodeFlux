// Package coordinator: PIPE-062's remaining two concrete fan-outs, both
// through boundedFanOut (pipe062_bounded_fanout.go):
//
//   - checkPlatformMatrix's per-target loop (agent_stage_checks.go): each
//     declared platform is independent of every other -- the host runs the
//     suite, every cross target only compiles -- and none of them mutate the
//     worktree, so unlike mutation (PIPE-061) they need no isolated copy at
//     all, only a bounded concurrency gate and a collision-free output path.
//   - verifyEachUnit's per-unit loop (agent_stage_unit_verification.go):
//     atom-verification and molecule-verification each run every unit's own
//     named tests independently and read-only (no source is written), so
//     they fan out the same way.
package coordinator

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"codeflux.dev/codeflux/internal/providers"
)

// platformMatrixParallelism bounds how many platform targets
// checkPlatformMatrix builds or runs concurrently. Shares
// defaultMutationParallelism's reasoning and default (PIPE-061): a small,
// deliberate cap rather than scaling with the host's CPU count, because this
// coordinator process already shares the host with many concurrent sibling
// sessions.
var platformMatrixParallelism = defaultMutationParallelism()

// unitVerificationParallelism bounds how many atoms or molecules
// verifyEachUnit evaluates concurrently, for the identical reason.
var unitVerificationParallelism = defaultMutationParallelism()

// platformTargetOutcome is one target's evaluated result from
// evaluatePlatformTarget: exactly the three pieces of evidence the original
// serial loop in checkPlatformMatrix collected into ran/compiled/failures.
type platformTargetOutcome struct {
	target   platformTarget
	ran      bool
	compiled bool
	failure  string
}

// evaluatePlatformTarget is checkPlatformMatrix's original per-target loop
// body, unchanged in what it decides, restructured to return its result
// instead of appending to a shared slice -- which is what makes it safe to
// call from multiple goroutines at once.
//
// scratchDir is a directory unique to this target, used only as a
// cross-compile build's `-o` destination. The original serial loop built
// with no -o at all, which is safe run one target at a time because Go
// writes a main package's binary into the module directory using a name
// that depends only on the module, never the target -- two DIFFERENT
// non-Windows targets (say linux/amd64 and darwin/amd64, neither carrying a
// `.exe` suffix) would write to the exact same path. Running targets
// concurrently makes that a real race rather than a moot one; a private
// scratch directory per target removes it rather than accepting it. The
// binary itself is never read afterward -- only whether the build
// succeeded -- so where it lands does not otherwise matter.
func evaluatePlatformTarget(
	ctx context.Context, moduleDir string, tagsArguments []string,
	target platformTarget, scratchDir string, runner verificationStageRunner,
) platformTargetOutcome {
	outcome := platformTargetOutcome{target: target}
	if isHostPlatform(target) {
		// The host branch RUNS the produced module's own suite, which is
		// model-authored code, so it goes through the caller's mediated
		// runner (security finding 2, 2026-08-21 wave). The cross branch
		// below only compiles and stays a direct toolchain call.
		testArgs := append([]string{"test", suiteTimeout, "-count=1"}, tagsArguments...)
		testArgs = append(testArgs, "./...")
		output, succeeded, _, err := runner(
			ctx, moduleDir, "platform-matrix", testArgs, 30*time.Minute)
		if err != nil || !succeeded {
			detail := firstLineOf(strings.TrimSpace(output))
			if err != nil {
				detail = err.Error()
			}
			outcome.failure = target.String() + " (running): " + detail
			return outcome
		}
		outcome.ran = true
		return outcome
	}
	buildArgs := append([]string{"build"}, tagsArguments...)
	buildArgs = append(buildArgs, "-o", scratchDir, "./...")
	command := exec.CommandContext(ctx, "go", buildArgs...)
	command.Dir = moduleDir
	command.Env = append(os.Environ(),
		"GOOS="+target.System, "GOARCH="+target.Architecture)
	output, err := command.CombinedOutput()
	if err != nil {
		outcome.failure = target.String() + " (compiling): " +
			firstLineOf(strings.TrimSpace(string(output)))
		return outcome
	}
	outcome.compiled = true
	return outcome
}

// platformTargetScratchDir creates and returns target's own private output
// directory beneath root, so evaluatePlatformTarget's -o destination can
// never collide with another target's build running concurrently.
func platformTargetScratchDir(root string, target platformTarget) (string, error) {
	directory := filepath.Join(root, sanitizePlatformTargetName(target))
	if err := os.MkdirAll(directory, 0o700); err != nil {
		return "", err
	}
	return directory, nil
}

// sanitizePlatformTargetName turns "linux/amd64" into "linux-amd64" -- a
// platform target's String() contains a slash, which is a path separator on
// every OS this coordinator might run on and cannot be used as a single path
// component.
func sanitizePlatformTargetName(target platformTarget) string {
	return strings.ReplaceAll(target.String(), "/", "-")
}

// platformFanOutAdmission gates checkPlatformMatrix's concurrent targets,
// created fresh per call so one run's ceiling can never be starved or
// inflated by another concurrent run's targets sharing the same gate.
func newPlatformFanOutAdmission() (boundedFanOutAdmission, error) {
	return providers.NewAdmissionController(platformMatrixParallelism)
}

// fanOutPlatformTargets runs evaluatePlatformTarget for every target
// concurrently, bounded by platformMatrixParallelism, and folds the results
// into the same ran/compiled/failures shape the original serial loop built
// incrementally.
func fanOutPlatformTargets(
	ctx context.Context, moduleDir, scratchRoot string,
	tagsArguments []string, targets []platformTarget,
	runner verificationStageRunner,
) (ran, compiled, failures []string) {
	admission, admissionErr := newPlatformFanOutAdmission()
	if admissionErr != nil {
		// A ceiling of at least 1 is the only way NewAdmissionController can
		// fail (see providers.NewAdmissionController), which
		// defaultMutationParallelism already guarantees; this is therefore
		// unreachable in practice and, if it were ever reached, falls back
		// to the original one-target-at-a-time evaluation rather than
		// dropping every target's result.
		for _, target := range targets {
			scratch, _ := platformTargetScratchDir(scratchRoot, target)
			appendPlatformOutcome(&ran, &compiled, &failures,
				evaluatePlatformTarget(ctx, moduleDir, tagsArguments, target, scratch, runner))
		}
		return ran, compiled, failures
	}

	outcomes := boundedFanOut(ctx, targets, admission,
		func(evalCtx context.Context, target platformTarget) platformTargetOutcome {
			scratch, scratchErr := platformTargetScratchDir(scratchRoot, target)
			if scratchErr != nil {
				return platformTargetOutcome{
					target: target,
					failure: target.String() + ": could not prepare an isolated " +
						"build output directory: " + scratchErr.Error(),
				}
			}
			return evaluatePlatformTarget(evalCtx, moduleDir, tagsArguments, target, scratch, runner)
		},
		func(target platformTarget, acquireErr error) platformTargetOutcome {
			return platformTargetOutcome{
				target:  target,
				failure: target.String() + ": " + acquireErr.Error(),
			}
		})
	for _, outcome := range outcomes {
		appendPlatformOutcome(&ran, &compiled, &failures, outcome)
	}
	return ran, compiled, failures
}

// appendPlatformOutcome folds one platformTargetOutcome into the three
// accumulator slices, preserving each target's own ordering position within
// its own category (ran, compiled, or failures) rather than an arbitrary
// goroutine-finish order -- callers pass targets and read outcomes in the
// same order, so this only ever appends in target-declaration order.
func appendPlatformOutcome(ran, compiled, failures *[]string, outcome platformTargetOutcome) {
	switch {
	case outcome.failure != "":
		*failures = append(*failures, outcome.failure)
	case outcome.ran:
		*ran = append(*ran, outcome.target.String())
	case outcome.compiled:
		*compiled = append(*compiled, outcome.target.String())
	}
}
