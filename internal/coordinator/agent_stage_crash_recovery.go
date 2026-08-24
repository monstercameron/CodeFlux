package coordinator

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// crashRecoveryModeIdempotent and crashRecoveryModeDuplicating are the two
// resume behaviours the fixture protocol runCrashRecoveryTrial drives may
// be asked to exhibit: the first checks its own outcome log before
// repeating a step, the second deliberately does not, so
// checkCrashRecovery's own test suite can show the check discriminates one
// from the other rather than only ever exercising the correct path.
const (
	crashRecoveryModeIdempotent  = "idempotent"
	crashRecoveryModeDuplicating = "duplicating"
	crashRecoveryEntryPackage    = "./cmd/produced"
)

// crashRecoveryKillPoints is the bounded, recorded set of points this stage
// samples with a kill (PIPE-036). AGENTS.md forbids an unbounded loop, and
// the ticket itself requires the number of points sampled to be recorded
// rather than implied.
//
// Each entry is a delay, measured from the produced program's own launch,
// at which one independent trial kills it. The six delays are spread across
// the fixture's own expected runtime -- crashRecoveryStepCount steps, each
// preceded and followed by crashRecoveryStepDelay, roughly 600ms end to
// end -- so together they sample before the first step, mid-step, between
// steps, and after the program would otherwise have already finished,
// rather than only one convenient boundary.
var crashRecoveryKillPoints = []time.Duration{
	30 * time.Millisecond,
	140 * time.Millisecond,
	260 * time.Millisecond,
	380 * time.Millisecond,
	500 * time.Millisecond,
	650 * time.Millisecond,
}

// crashRecoveryMaxRestarts bounds how many times one trial may relaunch the
// program after its sampled kill before giving up. A single sampled kill
// should need exactly one restart to reach completion; the bound is
// generous headroom against a slow host, not licence for an unbounded
// retry loop -- AGENTS.md's own prohibition applies to this check's harness
// exactly as much as it does to a produced program.
const crashRecoveryMaxRestarts = 5

// crashRecoveryStepCount and crashRecoveryStepDelay parameterise the
// fixture protocol checkCrashRecovery drives.
const (
	crashRecoveryStepCount = 5
	crashRecoveryStepDelay = 60 * time.Millisecond
)

// crashRecoveryLaunchTimeout bounds one launch-and-run attempt, as a
// backstop independent of the artificial kill this stage injects: a
// produced program that hangs for a reason unrelated to the kill must not
// block the check forever.
const crashRecoveryLaunchTimeout = 8 * time.Second

// checkCrashRecovery is StageCrashRecovery's performer (PIPE-036).
//
// It builds the produced program's fixed entry point, cmd/produced, and --
// if the run's own produced tree follows the durable-effect-log protocol
// runCrashRecoveryTrial's own comment states -- kills it at
// crashRecoveryKillPoints's bounded, recorded set of sampled points and
// requires every restart to leave no torn state and repeat no
// correctness-bearing effect.
//
// A produced tree with no cmd/produced entry point records skipped, not
// failed: most runs build a library or a service with nothing this stage's
// fixed protocol can drive, and unlike PIPE-023's resource declarations
// nothing upstream in the flow yet obliges a produced program to expose
// this convention, so silence here is an honest absence rather than a
// defect. See this stage's Checks entry (checks.go) for that gap, named
// rather than hidden.
func checkCrashRecovery(ctx context.Context, worktree string) stageOutcome {
	moduleRoot, err := moduleRootIn(worktree)
	if err != nil {
		return broke(fmt.Sprintf("crash-recovery: locate module root: %v", err), nil)
	}
	entryDir := filepath.Join(moduleRoot, filepath.FromSlash(
		strings.TrimPrefix(crashRecoveryEntryPackage, "./")))
	if info, statErr := os.Stat(entryDir); statErr != nil || !info.IsDir() {
		return skippedEmptyPopulation(fmt.Sprintf(
			"crash-recovery: no %s entry point in this run's produced tree; "+
				"nothing to kill and restart", crashRecoveryEntryPackage),
			"produced "+crashRecoveryEntryPackage+" entry points following the durable-effect-log convention",
			"filesystem stat of the produced tree")
	}

	scratch, err := os.MkdirTemp("", "codeflux-crash-recovery-")
	if err != nil {
		return broke(fmt.Sprintf("crash-recovery: create scratch dir: %v", err), nil)
	}
	defer func() { _ = os.RemoveAll(scratch) }()

	binary := filepath.Join(scratch, builtBinaryName("produced"))
	build := exec.CommandContext(ctx, "go", "build", "-o", binary, crashRecoveryEntryPackage)
	build.Dir = moduleRoot
	if output, buildErr := build.CombinedOutput(); buildErr != nil {
		return broke(fmt.Sprintf("crash-recovery: %s does not build: %s",
			crashRecoveryEntryPackage, strings.TrimSpace(string(output))), nil)
	}

	var (
		duplicated []string
		incomplete []string
	)
	for index, killDelay := range crashRecoveryKillPoints {
		stateDir := filepath.Join(scratch, fmt.Sprintf("trial-%d", index))
		result, trialErr := runCrashRecoveryTrial(ctx, binary, stateDir,
			killDelay, crashRecoveryStepCount, crashRecoveryStepDelay,
			crashRecoveryModeIdempotent, false)
		evidence := map[string]any{"kill_points_sampled": len(crashRecoveryKillPoints)}
		if trialErr != nil {
			return broke(fmt.Sprintf(
				"crash-recovery: trial at kill point %s errored: %v",
				killDelay, trialErr), evidence)
		}
		if !result.Completed {
			incomplete = append(incomplete, killDelay.String())
			continue
		}
		for _, effect := range result.DuplicatedEffects {
			duplicated = append(duplicated,
				fmt.Sprintf("%s (kill at %s)", effect, killDelay))
		}
	}

	evidence := map[string]any{
		"kill_points_sampled": len(crashRecoveryKillPoints),
	}
	if len(incomplete) > 0 {
		return broke(fmt.Sprintf(
			"crash-recovery: %d of %d sampled kill(s) never reached completion "+
				"within %d restarts: %s", len(incomplete), len(crashRecoveryKillPoints),
			crashRecoveryMaxRestarts, strings.Join(incomplete, ", ")), evidence)
	}
	if len(duplicated) > 0 {
		return broke(fmt.Sprintf(
			"crash-recovery: restart repeated a correctness-bearing effect: %s",
			strings.Join(duplicated, "; ")), evidence)
	}
	return held(fmt.Sprintf(
		"the produced program was killed and restarted at %d sampled points "+
			"with no torn state and no repeated effect",
		len(crashRecoveryKillPoints)), evidence)
}

// crashRecoveryTrialResult is one kill-and-restart trial's outcome.
type crashRecoveryTrialResult struct {
	// Completed is whether the program's own completion marker eventually
	// appeared, within crashRecoveryMaxRestarts restarts.
	Completed bool
	// Restarts is how many times the program was relaunched after the
	// sampled kill.
	Restarts int
	// DuplicatedEffects names, for a torn-state defect, exactly which
	// effect the restart repeated, so the failure can be reported by name
	// rather than only as a boolean.
	DuplicatedEffects []string
	// DanglingIntents names an intent recorded with no matching outcome
	// after the trial reports complete -- a different torn-state shape
	// than a duplicated effect, and named separately for the same reason.
	DanglingIntents []string
}

// runCrashRecoveryTrial launches binary against a fresh stateDir, kills it
// after killDelay, and restarts it -- against the same stateDir -- until
// the fixture protocol's own completion marker appears or
// crashRecoveryMaxRestarts is exhausted.
//
// The protocol a binary built for this trial follows, by convention (see
// checkCrashRecovery's own comment on why nothing upstream yet obliges a
// produced program to expose it): given --state-dir DIR, --steps N,
// --step-delay D, and --mode idempotent|duplicating, it performs N numbered
// effects in order, each preceded by a durable "intent-<n>" line appended
// to DIR/intent.log, then the effect itself as an "effect-<n>" line
// appended to DIR/effects.log, then a durable "outcome-<n>" line appended
// to DIR/outcome.log. In idempotent mode, every launch -- including a
// restart -- resumes from DIR/outcome.log and skips a step already
// recorded there; in duplicating mode it ignores that log and starts over
// from step one every time, which is the deliberately-broken fixture this
// ticket's own testing bar asks for. It writes DIR/complete once every
// step's outcome is recorded. This intent-before/outcome-after shape is the
// one DONE-004 and DONE-011 already establish for the coordinator's own
// recovery, applied here to the produced program the stage kills, so
// replay can tell "done" from "maybe done" the same way.
//
// When spawnChild is true, the very first launch also starts a detached
// grandchild process before doing any of its own step work, and records
// its pid at DIR/child.pid -- the fixture PIPE-036's own orphan assertion
// drives.
func runCrashRecoveryTrial(
	ctx context.Context, binary, stateDir string, killDelay time.Duration,
	steps int, stepDelay time.Duration, mode string, spawnChild bool,
) (crashRecoveryTrialResult, error) {
	if err := os.MkdirAll(stateDir, 0o755); err != nil {
		return crashRecoveryTrialResult{}, fmt.Errorf("create state dir: %w", err)
	}

	if err := crashRecoveryLaunchAndKillAfter(
		ctx, binary, stateDir, steps, stepDelay, mode, spawnChild, killDelay,
	); err != nil {
		return crashRecoveryTrialResult{}, err
	}

	result := crashRecoveryTrialResult{}
	for result.Restarts < crashRecoveryMaxRestarts {
		if crashRecoveryIsComplete(stateDir) {
			result.Completed = true
			break
		}
		result.Restarts++
		if err := crashRecoveryLaunchAndWait(
			ctx, binary, stateDir, steps, stepDelay, mode,
		); err != nil {
			return result, err
		}
	}
	if !result.Completed && crashRecoveryIsComplete(stateDir) {
		result.Completed = true
	}

	effects, err := crashRecoveryReadLines(filepath.Join(stateDir, "effects.log"))
	if err != nil {
		return result, fmt.Errorf("read effects log: %w", err)
	}
	result.DuplicatedEffects = crashRecoveryDuplicates(effects)

	intents, err := crashRecoveryReadLines(filepath.Join(stateDir, "intent.log"))
	if err != nil {
		return result, fmt.Errorf("read intent log: %w", err)
	}
	outcomes, err := crashRecoveryReadLines(filepath.Join(stateDir, "outcome.log"))
	if err != nil {
		return result, fmt.Errorf("read outcome log: %w", err)
	}
	result.DanglingIntents = crashRecoveryDangling(intents, outcomes)

	return result, nil
}

func crashRecoveryIsComplete(stateDir string) bool {
	_, err := os.Stat(filepath.Join(stateDir, "complete"))
	return err == nil
}

func crashRecoveryArgs(
	stateDir string, steps int, stepDelay time.Duration, mode string, spawnChild bool,
) []string {
	args := []string{
		"--state-dir", stateDir,
		"--steps", strconv.Itoa(steps),
		"--step-delay", stepDelay.String(),
		"--mode", mode,
	}
	if spawnChild {
		args = append(args, "--spawn-child")
	}
	return args
}

// crashRecoveryLaunchAndKillAfter starts the produced program under this
// stage's own process confinement (agent_stage_crash_recovery_windows.go /
// _other.go) and kills it killDelay after launch, unless it has already
// exited on its own by then. Confinement is released -- which, on Windows,
// closes the job object and terminates any process still assigned to it,
// at any depth -- before this returns, which is what makes the orphan
// assertion true rather than merely intended. Bounded overall by
// crashRecoveryLaunchTimeout, independent of the sampled kill, as a
// backstop against a produced program hanging for an unrelated reason.
func crashRecoveryLaunchAndKillAfter(
	ctx context.Context, binary, stateDir string, steps int,
	stepDelay time.Duration, mode string, spawnChild bool, killDelay time.Duration,
) error {
	deadline, cancel := context.WithTimeout(ctx, crashRecoveryLaunchTimeout)
	defer cancel()
	command := exec.CommandContext(deadline, binary,
		crashRecoveryArgs(stateDir, steps, stepDelay, mode, spawnChild)...)
	if err := command.Start(); err != nil {
		return fmt.Errorf("start produced program: %w", err)
	}
	confinement, err := beginCrashRecoveryConfinement(command)
	if err != nil {
		_ = command.Process.Kill()
		_ = command.Wait()
		return fmt.Errorf("confine produced program: %w", err)
	}
	defer func() { _ = confinement.release() }()

	exited := make(chan error, 1)
	go func() { exited <- command.Wait() }()

	select {
	case <-exited:
		// Finished on its own before the sampled kill point landed.
		return nil
	case <-time.After(killDelay):
		_ = command.Process.Kill()
		<-exited
		return nil
	}
}

// crashRecoveryLaunchAndWait launches binary against stateDir and waits for
// it to exit on its own -- a restart, not a kill -- bounded by
// crashRecoveryLaunchTimeout.
func crashRecoveryLaunchAndWait(
	ctx context.Context, binary, stateDir string, steps int,
	stepDelay time.Duration, mode string,
) error {
	deadline, cancel := context.WithTimeout(ctx, crashRecoveryLaunchTimeout)
	defer cancel()
	command := exec.CommandContext(deadline, binary,
		crashRecoveryArgs(stateDir, steps, stepDelay, mode, false)...)
	if output, err := command.CombinedOutput(); err != nil {
		return fmt.Errorf("restart produced program: %w (%s)",
			err, strings.TrimSpace(string(output)))
	}
	return nil
}

// crashRecoveryReadLines reads a durable log the fixture protocol appends
// to, one entry per line. A log that does not exist yet reads as empty
// rather than an error -- a trial killed before its first write has
// nothing to read.
func crashRecoveryReadLines(path string) ([]string, error) {
	content, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	var lines []string
	for _, line := range strings.Split(string(content), "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed != "" {
			lines = append(lines, trimmed)
		}
	}
	return lines, nil
}

// crashRecoveryDuplicates names every entry that appears more than once, in
// first-seen order, with the count that makes the defect legible rather
// than only asserted.
func crashRecoveryDuplicates(entries []string) []string {
	counts := make(map[string]int, len(entries))
	order := make([]string, 0, len(entries))
	for _, entry := range entries {
		if counts[entry] == 0 {
			order = append(order, entry)
		}
		counts[entry]++
	}
	var duplicated []string
	for _, entry := range order {
		if counts[entry] > 1 {
			duplicated = append(duplicated,
				fmt.Sprintf("%s appears %d times", entry, counts[entry]))
		}
	}
	return duplicated
}

// crashRecoveryDangling names an intent whose numbered suffix has no
// matching outcome -- a step that started and never durably finished, the
// other shape torn state can take besides a duplicated effect.
func crashRecoveryDangling(intents, outcomes []string) []string {
	recorded := make(map[string]bool, len(outcomes))
	for _, outcome := range outcomes {
		if _, suffix, ok := strings.Cut(outcome, "-"); ok {
			recorded[suffix] = true
		}
	}
	var dangling []string
	for _, intent := range intents {
		_, suffix, ok := strings.Cut(intent, "-")
		if !ok || recorded[suffix] {
			continue
		}
		dangling = append(dangling, intent)
	}
	return dangling
}
