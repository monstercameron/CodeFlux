package coordinator

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// crashRecoveryFixtureSource is the produced-program fixture PIPE-036's own
// tests drive: a Go program that follows runCrashRecoveryTrial's declared
// durable-effect-log protocol (agent_stage_crash_recovery.go).
//
// In --mode idempotent, a step's effect is written to effects.log at most
// once ever, checked by reading the log rather than assumed from
// outcome.log alone -- the effect and its outcome are recorded by two
// separate durable writes, so a kill landing between them must not cause a
// restart to redo the effect, only to finish recording its outcome. This
// is the intent-before/outcome-after shape DONE-004 and DONE-011 already
// establish for the coordinator's own recovery.
//
// In --mode duplicating, that check is skipped entirely: every launch
// performs every step from 1 to --steps regardless of what an earlier
// launch already recorded, which is the deliberately-broken restart
// PIPE-036's own testing bar asks be built as a fixture, not merely
// asserted in prose.
const crashRecoveryFixtureSource = `package main

import (
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

func main() {
	stateDir := flag.String("state-dir", "", "durable state directory")
	steps := flag.Int("steps", 5, "number of effectful steps")
	stepDelay := flag.Duration("step-delay", 60*time.Millisecond, "delay around each step")
	mode := flag.String("mode", "idempotent", "idempotent|duplicating")
	spawnChild := flag.Bool("spawn-child", false, "spawn a long-lived detached child first")
	child := flag.Bool("child", false, "internal: run as the long-lived spawned child")
	flag.Parse()

	if *child {
		time.Sleep(time.Hour)
		return
	}
	if *stateDir == "" {
		fmt.Fprintln(os.Stderr, "--state-dir is required")
		os.Exit(2)
	}
	if err := os.MkdirAll(*stateDir, 0o755); err != nil {
		fmt.Fprintln(os.Stderr, "mkdir state dir:", err)
		os.Exit(1)
	}

	if *spawnChild {
		if exe, err := os.Executable(); err == nil {
			childCmd := exec.Command(exe, "--child")
			if startErr := childCmd.Start(); startErr == nil {
				_ = os.WriteFile(filepath.Join(*stateDir, "child.pid"),
					[]byte(strconv.Itoa(childCmd.Process.Pid)), 0o600)
			}
		}
	}

	intentPath := filepath.Join(*stateDir, "intent.log")
	effectsPath := filepath.Join(*stateDir, "effects.log")
	outcomePath := filepath.Join(*stateDir, "outcome.log")

	hasIntent := recordedSteps(intentPath)
	hasEffect := recordedSteps(effectsPath)
	hasOutcome := recordedSteps(outcomePath)

	for step := 1; step <= *steps; step++ {
		if *mode != "duplicating" && hasOutcome[step] {
			continue
		}
		if *mode == "duplicating" || !hasIntent[step] {
			appendLine(intentPath, fmt.Sprintf("intent-%d", step))
		}
		if *mode == "duplicating" || !hasEffect[step] {
			time.Sleep(*stepDelay)
			appendLine(effectsPath, fmt.Sprintf("effect-%d", step))
		}
		time.Sleep(*stepDelay)
		appendLine(outcomePath, fmt.Sprintf("outcome-%d", step))
	}

	_ = os.WriteFile(filepath.Join(*stateDir, "complete"), []byte("done"), 0o600)
}

func appendLine(path, line string) {
	file, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return
	}
	defer file.Close()
	_, _ = file.WriteString(line + "\n")
	_ = file.Sync()
}

func recordedSteps(path string) map[int]bool {
	recorded := map[int]bool{}
	content, err := os.ReadFile(path)
	if err != nil {
		return recorded
	}
	for _, line := range strings.Split(string(content), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		_, suffix, ok := strings.Cut(line, "-")
		if !ok {
			continue
		}
		if n, convErr := strconv.Atoi(suffix); convErr == nil {
			recorded[n] = true
		}
	}
	return recorded
}
`

// buildCrashRecoveryFixture compiles crashRecoveryFixtureSource into a
// standalone binary the lower-level trial tests drive directly, without
// going through checkCrashRecovery's own worktree/module discovery.
func buildCrashRecoveryFixture(t *testing.T) string {
	t.Helper()
	moduleDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(moduleDir, "go.mod"),
		[]byte("module codeflux.test/crashrecoveryfixture\n\ngo 1.26.0\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(moduleDir, "main.go"),
		[]byte(crashRecoveryFixtureSource), 0o600); err != nil {
		t.Fatal(err)
	}
	binary := filepath.Join(t.TempDir(), builtBinaryName("fixture"))
	build := exec.CommandContext(t.Context(), "go", "build", "-o", binary, ".")
	build.Dir = moduleDir
	if output, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build crash-recovery fixture: %v\n%s", err, output)
	}
	return binary
}

// TestPIPE036_KilledMidWriteRestartsCleanlyWithNoTornState kills the
// idempotent fixture at every one of the bounded, sampled kill points and
// requires every restart to complete with no duplicated effect and no
// dangling intent -- a program killed mid-write restarts cleanly.
func TestPIPE036_KilledMidWriteRestartsCleanlyWithNoTornState(t *testing.T) {
	binary := buildCrashRecoveryFixture(t)
	for _, killDelay := range crashRecoveryKillPoints {
		t.Run(killDelay.String(), func(t *testing.T) {
			stateDir := filepath.Join(t.TempDir(), "state")
			result, err := runCrashRecoveryTrial(t.Context(), binary, stateDir,
				killDelay, crashRecoveryStepCount, crashRecoveryStepDelay,
				crashRecoveryModeIdempotent, false)
			if err != nil {
				t.Fatalf("trial errored: %v", err)
			}
			if !result.Completed {
				t.Fatalf("trial killed at %s never completed after %d restart(s)",
					killDelay, result.Restarts)
			}
			if len(result.DuplicatedEffects) != 0 {
				t.Fatalf("trial killed at %s duplicated effects: %v",
					killDelay, result.DuplicatedEffects)
			}
			if len(result.DanglingIntents) != 0 {
				t.Fatalf("trial killed at %s left dangling intents: %v",
					killDelay, result.DanglingIntents)
			}
		})
	}
}

// TestPIPE036_NonIdempotentRestartDuplicatesAnEffectAndIsNamed is the
// discrimination proof the wave's testing bar asks for: a fixture built
// deliberately to redo its effects on every restart must FAIL this check,
// and the failure must name which effect was duplicated rather than only
// report a boolean.
func TestPIPE036_NonIdempotentRestartDuplicatesAnEffectAndIsNamed(t *testing.T) {
	binary := buildCrashRecoveryFixture(t)
	stateDir := filepath.Join(t.TempDir(), "state")
	// Long enough that at least the first two steps' effects are durably
	// recorded (2 steps * 2*60ms = 240ms) before the kill lands, so the
	// restart has something already-done to illegitimately redo.
	const killDelay = 320 * time.Millisecond

	result, err := runCrashRecoveryTrial(t.Context(), binary, stateDir,
		killDelay, crashRecoveryStepCount, crashRecoveryStepDelay,
		crashRecoveryModeDuplicating, false)
	if err != nil {
		t.Fatalf("trial errored: %v", err)
	}
	if !result.Completed {
		t.Fatalf("trial never completed after %d restart(s); nothing to check "+
			"for duplication", result.Restarts)
	}
	if len(result.DuplicatedEffects) == 0 {
		t.Fatalf("the non-idempotent fixture completed with no duplicated " +
			"effect recorded; the fixture or the check no longer discriminates")
	}
	found := false
	for _, duplicate := range result.DuplicatedEffects {
		if strings.HasPrefix(duplicate, "effect-1 appears") {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected effect-1 to be named among the duplicates, got %v",
			result.DuplicatedEffects)
	}
}

// TestPIPE036_NoOrphanedChildProcessSurvivesAKill spawns a detached child
// before the fixture does any step work, kills the parent, and requires the
// child to no longer be running shortly afterward -- a killed parent must
// not leave orphans, which is what this stage's own process confinement
// (agent_stage_crash_recovery_windows.go / _other.go) exists to guarantee.
func TestPIPE036_NoOrphanedChildProcessSurvivesAKill(t *testing.T) {
	binary := buildCrashRecoveryFixture(t)
	stateDir := filepath.Join(t.TempDir(), "state")
	// Short enough to land well before the first step's own effect delay
	// (60ms), long enough to give the parent time to start the child and
	// write its pid before it is killed.
	const killDelay = 40 * time.Millisecond

	if _, err := runCrashRecoveryTrial(t.Context(), binary, stateDir,
		killDelay, crashRecoveryStepCount, crashRecoveryStepDelay,
		crashRecoveryModeIdempotent, true); err != nil {
		t.Fatalf("trial errored: %v", err)
	}

	pidBytes, err := os.ReadFile(filepath.Join(stateDir, "child.pid"))
	if err != nil {
		t.Fatalf("fixture never recorded a spawned child pid: %v", err)
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(pidBytes)))
	if err != nil {
		t.Fatalf("child.pid did not contain a pid: %v", err)
	}

	// Bounded poll: job-object teardown is not instantaneous, but it must
	// complete well inside this window.
	const attempts = 20
	for attempt := 0; attempt < attempts; attempt++ {
		running, checkErr := crashRecoveryProcessRunning(pid)
		if checkErr != nil {
			t.Fatalf("check child pid %d: %v", pid, checkErr)
		}
		if !running {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("child pid %d was still running %d checks after the parent was killed",
		pid, attempts)
}

// TestPIPE036_KillPointsSampledIsRecordedNotImplied runs the full stage
// performer against a produced tree that follows the fixture protocol and
// requires the sampled count to be an explicit, checkable number in the
// evidence -- not merely implied by the pass/fail verdict.
func TestPIPE036_KillPointsSampledIsRecordedNotImplied(t *testing.T) {
	worktree := writeWorktree(t, map[string]string{
		"cmd/produced/main.go": crashRecoveryFixtureSource,
	})

	outcome := checkCrashRecovery(t.Context(), worktree)

	if !outcome.Held {
		t.Fatalf("expected the idempotent fixture to hold, got: %s", outcome.Detail)
	}
	sampled, ok := outcome.Evidence["kill_points_examined"]
	if !ok {
		t.Fatalf("evidence does not record kill_points_examined at all: %#v",
			outcome.Evidence)
	}
	count, ok := sampled.(int)
	if !ok {
		t.Fatalf("kill_points_examined is %T, want int", sampled)
	}
	if count != len(crashRecoveryKillPoints) {
		t.Fatalf("kill_points_examined = %d, want %d (bounded and declared, "+
			"not merely however many happened to run)", count, len(crashRecoveryKillPoints))
	}
	if count == 0 {
		t.Fatalf("kill_points_examined is 0: a stage that samples nothing proves nothing")
	}
}

// TestPIPE036_NoEntryPointRecordsSkippedNotFailed proves the stage does not
// claim satisfied -- or fail -- a run with nothing this fixed protocol can
// drive.
func TestPIPE036_NoEntryPointRecordsSkippedNotFailed(t *testing.T) {
	worktree := writeWorktree(t, map[string]string{
		"lib.go": "package lib\n\nfunc Add(a, b int) int { return a + b }\n",
	})

	outcome := checkCrashRecovery(t.Context(), worktree)

	if outcome.Held {
		t.Fatalf("a worktree with no cmd/produced entry point cannot be held satisfied")
	}
	if !outcome.Skipped {
		t.Fatalf("expected Skipped, got a failed outcome: %s", outcome.Detail)
	}
}
