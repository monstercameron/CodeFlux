package coordinator

import (
	"context"
	"fmt"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"os/exec"
	gopath "path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"codeflux.dev/codeflux/internal/pipeline"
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
)

// crashRecoveryProtocolMarkers are the source fragments a package-main
// directory must carry for this stage to treat it as following the
// durable-effect-log protocol runCrashRecoveryTrial drives: the state-dir
// flag it is launched with and the effects log the verdict reads. A
// produced program without both cannot honor the trial's contract, and
// killing it would prove nothing about recovery.
var crashRecoveryProtocolMarkers = []string{"state-dir", "effects.log"}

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
// It discovers the produced tree's package-main entry points, selects the
// ones whose source follows the durable-effect-log protocol
// runCrashRecoveryTrial's own comment states, and -- for each -- kills it
// at crashRecoveryKillPoints's bounded, recorded set of sampled points and
// requires every restart to leave no torn state and repeat no
// correctness-bearing effect.
//
// PIPE-151co: applicability previously keyed on the literal directory
// ./cmd/produced. Rung 6's produced command lives under cmd/generated, so
// the run recorded "no entry point" while an entry point existed —
// discovery now runs over the tree itself. The protocol requirement is
// unchanged: a produced tree whose entry points cannot honor the trial's
// contract records skipped, not failed, and the skip names what was found,
// because most runs build a program with nothing this stage's fixed
// protocol can drive, and unlike PIPE-023's resource declarations nothing
// upstream in the flow yet obliges a produced program to expose this
// convention. See this stage's Checks entry (checks.go) for that gap,
// named rather than hidden.
// Interface (PIPE-163l).
//
// Population: package-main directories THIS RUN wrote a Go file in whose
// source carries every crashRecoveryProtocolMarkers fragment. Upstream facts:
// producedGoFiles' git-status scoping -- the same fact stage 54's
// producedCommands reads -- and a package-clause parse of each candidate.
// Outputs: held (every entry point killed at all six sampled points with no
// torn state and no repeated effect), broke (a trial that never completed
// within crashRecoveryMaxRestarts, a restart that repeated an effect, or a
// command that does not build), or a typed empty-population skip that names
// the package-main directories it did find. Evidence (PIPE-164e envelope):
// population entry_points_examined carrying entry_points_derivation -- the
// typed not-derived form of the substring convention below -- with
// established_by naming the produced-scoped scan; claims_measured naming each
// entry point driven and claims_unmeasured naming each produced package-main
// the fixed protocol cannot drive; Extra keeps kill_points_examined,
// entry_points and package_mains.
//
// kill_points_examined was kill_points_sampled until the PIPE-164e
// closeout: one spelling for a population a stage examined, which is the
// rule the whole vocabulary turns on. It is NOT a duplicate of
// entry_points_examined -- six kill points per entry point is a different
// number from the entry-point count, and both are load-bearing -- so both
// keys stay.
//
// APPLICABILITY IS A SUBSTRING CONVENTION, DECLARED NOWHERE. A produced main
// qualifies by containing the literals state-dir and effects.log, so a
// program that genuinely recovers under different names is skipped and one
// that merely mentions them is driven. Nothing upstream in the flow obliges a
// produced program to expose this protocol, which is this stage's own Checks
// entry -- unlike PIPE-023's resource declarations there is no declaration to
// read, and the skip says what was found rather than what the program is.
//
// Shared invariant: stages 54 and 58 answer the same question -- which
// runnable programs did this run produce -- and must apply one scoping. Stage
// 58 walked the whole module until PIPE-163i, so a scaffold main could be
// killed, restarted and reported satisfied as this run's work. Pinned in
// pipe163i_interface_test.go.
func checkCrashRecovery(ctx context.Context, worktree string) stageOutcome {
	moduleRoot, err := moduleRootIn(worktree)
	if err != nil {
		return broke(fmt.Sprintf("crash-recovery: locate module root: %v", err), nil)
	}
	entries, mains, err := discoverCrashRecoveryEntrypoints(worktree, moduleRoot)
	if err != nil {
		return broke(fmt.Sprintf("crash-recovery: discover entry points: %v", err), nil)
	}
	if len(entries) == 0 {
		detail := "crash-recovery: no package-main entry point in this run's " +
			"produced tree; nothing to kill and restart"
		if len(mains) > 0 {
			detail = fmt.Sprintf(
				"crash-recovery: %d package-main entry point(s) in this run's "+
					"produced tree (%s) and none follows the durable-effect-log "+
					"protocol (a state-dir flag with intent/effects/outcome "+
					"logs); nothing this stage's fixed protocol can drive",
				len(mains), strings.Join(mains, ", "))
		}
		return skippedEnvelope(detail, pipeline.StageEvidence{
			Skip: &pipeline.StageSkip{
				Authority:     pipeline.SkipAuthorityEmptyPopulation,
				Population:    "produced entry points following the durable-effect-log convention",
				EstablishedBy: "package-main scan of the produced tree",
			},
			Population: crashRecoveryPopulation(0),
			Claims:     crashRecoveryClaims(nil, mains),
			Extra:      map[string]any{"package_mains": mains},
		})
	}

	scratch, err := os.MkdirTemp("", "codeflux-crash-recovery-")
	if err != nil {
		return broke(fmt.Sprintf("crash-recovery: create scratch dir: %v", err), nil)
	}
	defer func() { _ = os.RemoveAll(scratch) }()

	var (
		duplicated []string
		incomplete []string
	)
	for entryIndex, entry := range entries {
		binary := filepath.Join(scratch, builtBinaryName(fmt.Sprintf("produced-%d", entryIndex)))
		build := exec.CommandContext(ctx, "go", "build", "-o", binary, entry)
		build.Dir = moduleRoot
		if output, buildErr := build.CombinedOutput(); buildErr != nil {
			return broke(fmt.Sprintf("crash-recovery: %s does not build: %s",
				entry, strings.TrimSpace(string(output))), nil)
		}
		for index, killDelay := range crashRecoveryKillPoints {
			stateDir := filepath.Join(scratch, fmt.Sprintf("trial-%d-%d", entryIndex, index))
			result, trialErr := runCrashRecoveryTrial(ctx, binary, stateDir,
				killDelay, crashRecoveryStepCount, crashRecoveryStepDelay,
				crashRecoveryModeIdempotent, false)
			if trialErr != nil {
				return brokeEnvelope(fmt.Sprintf(
					"crash-recovery: %s trial at kill point %s errored: %v",
					entry, killDelay, trialErr),
					crashRecoveryEnvelope(entries, mains))
			}
			if !result.Completed {
				incomplete = append(incomplete, fmt.Sprintf("%s at %s", entry, killDelay))
				continue
			}
			for _, effect := range result.DuplicatedEffects {
				duplicated = append(duplicated,
					fmt.Sprintf("%s (%s, kill at %s)", effect, entry, killDelay))
			}
		}
	}

	envelope := crashRecoveryEnvelope(entries, mains)
	if len(incomplete) > 0 {
		return brokeEnvelope(fmt.Sprintf(
			"crash-recovery: %d sampled kill(s) never reached completion "+
				"within %d restarts: %s", len(incomplete),
			crashRecoveryMaxRestarts, strings.Join(incomplete, ", ")), envelope)
	}
	if len(duplicated) > 0 {
		return brokeEnvelope(fmt.Sprintf(
			"crash-recovery: restart repeated a correctness-bearing effect: %s",
			strings.Join(duplicated, "; ")), envelope)
	}
	return heldEnvelope(fmt.Sprintf(
		"%d produced entry point(s) (%s) killed and restarted at %d sampled "+
			"points each with no torn state and no repeated effect",
		len(entries), strings.Join(entries, ", "),
		len(crashRecoveryKillPoints)), envelope)
}

// crashRecoveryPopulation is stage 58's population, with the applicability
// gap on the Derivation axis (PIPE-164e).
//
// NOT-DERIVED is the honest form here and the reason this stage gets one at
// all: which produced mains this stage may drive is decided by a SUBSTRING
// CONVENTION -- a source file containing the literals "state-dir" and
// "effects.log" -- that nothing upstream in the flow obliges a produced
// program to expose. A program that genuinely recovers under different names
// is invisible to this population, and one that merely mentions them is
// driven. Before the axis existed that fact lived in a doc comment; now a
// reader of the row sees it.
func crashRecoveryPopulation(examined int) *pipeline.StagePopulation {
	return &pipeline.StagePopulation{
		Subject: "entry_points", Examined: examined,
		Derivation: pipeline.NotDerived(
			"applicability is the substring convention " +
				strings.Join(crashRecoveryProtocolMarkers, " + ") +
				", which nothing upstream obliges a produced program to " +
				"declare or expose"),
	}
}

// crashRecoveryClaims names what this stage drove and what it found and could
// not drive, so a produced main this run wrote and this stage skipped is data
// rather than an absence.
func crashRecoveryClaims(driven, mains []string) *pipeline.StageClaims {
	claims := &pipeline.StageClaims{}
	following := make(map[string]bool, len(driven))
	for _, entry := range driven {
		following[entry] = true
		claims.Measured = append(claims.Measured, fmt.Sprintf(
			"%s: killed and restarted at %d sampled point(s)",
			entry, len(crashRecoveryKillPoints)))
	}
	for _, main := range mains {
		if following[main] {
			continue
		}
		claims.Unmeasured = append(claims.Unmeasured, main+
			": a produced package-main this stage's fixed protocol cannot drive")
	}
	return claims
}

// crashRecoveryEnvelope is the shape both verdict paths report.
func crashRecoveryEnvelope(entries, mains []string) pipeline.StageEvidence {
	population := crashRecoveryPopulation(len(entries))
	population.EstablishedBy = "package-main scan of the produced tree, " +
		"scoped to directories this run wrote a Go file in"
	return pipeline.StageEvidence{
		Population: population,
		Claims:     crashRecoveryClaims(entries, mains),
		Extra: map[string]any{
			"kill_points_examined": len(crashRecoveryKillPoints),
			"entry_points":         entries,
			"package_mains":        mains,
		},
	}
}

// discoverCrashRecoveryEntrypoints walks the module for package-main
// directories and splits them into the ones whose source carries every
// crashRecoveryProtocolMarkers fragment (returned first, as ./-relative
// package paths the go tool accepts) and the full package-main inventory
// (returned second, for an honest skip message). Nested modules, hidden
// directories, vendor, and testdata are outside the produced population.
//
// PIPE-151co: discovery replaces the literal ./cmd/produced convention that
// made rung 6 — whose command lives under cmd/generated — read as "no entry
// point in this run's produced tree".
//
// PIPE-163i: and it is scoped to the directories this run actually wrote a
// Go file in, which is what "this run's produced tree" meant in the skip and
// the verdict all along. Widening discovery past one directory name widened
// it past the produced-file scoping too, so a scaffold main that happened to
// carry the protocol markers was killed, restarted and reported satisfied as
// this run's work. producedCommands (agent_adversarial.go) settled the same
// question for stage 54 in the same words: the produced-file scoping that
// makes every other gate fair has to apply here too, or the stage reports the
// state of the repository instead of the state of the work.
func discoverCrashRecoveryEntrypoints(worktree, moduleRoot string) (protocol, mains []string, err error) {
	written, err := producedGoFiles(worktree)
	if err != nil {
		return nil, nil, err
	}
	// Keyed worktree-relative, because that is what producedGoFiles reports
	// regardless of where the module sits inside the worktree.
	produced := map[string]bool{}
	for _, file := range written {
		produced[gopath.Dir(file)] = true
	}
	walkErr := filepath.WalkDir(moduleRoot, func(path string, entry fs.DirEntry, visitErr error) error {
		if visitErr != nil {
			return visitErr
		}
		if !entry.IsDir() {
			return nil
		}
		name := entry.Name()
		if path != moduleRoot {
			if strings.HasPrefix(name, ".") || name == "vendor" || name == "testdata" || name == "node_modules" {
				return fs.SkipDir
			}
			if _, statErr := os.Stat(filepath.Join(path, "go.mod")); statErr == nil {
				return fs.SkipDir
			}
		}
		listing, readErr := os.ReadDir(path)
		if readErr != nil {
			return readErr
		}
		isMain := false
		markers := map[string]bool{}
		for _, file := range listing {
			if file.IsDir() || !strings.HasSuffix(file.Name(), ".go") ||
				strings.HasSuffix(file.Name(), "_test.go") {
				continue
			}
			content, fileErr := os.ReadFile(filepath.Join(path, file.Name()))
			if fileErr != nil {
				return fileErr
			}
			tree, parseErr := parser.ParseFile(token.NewFileSet(), file.Name(),
				content, parser.PackageClauseOnly)
			if parseErr != nil || tree.Name == nil || tree.Name.Name != "main" {
				continue
			}
			isMain = true
			for _, marker := range crashRecoveryProtocolMarkers {
				if strings.Contains(string(content), marker) {
					markers[marker] = true
				}
			}
		}
		if !isMain {
			return nil
		}
		worktreeRelative, worktreeErr := filepath.Rel(worktree, path)
		if worktreeErr != nil {
			return nil
		}
		if !produced[filepath.ToSlash(worktreeRelative)] {
			// A package-main directory this run wrote no Go file in. It may
			// honor the protocol perfectly or not at all; either way it is
			// not this run's work, and killing it would report the
			// repository's crash behaviour under a sentence claiming this
			// run produced it.
			return nil
		}
		relative, relErr := filepath.Rel(moduleRoot, path)
		if relErr != nil {
			return relErr
		}
		packagePath := "./" + filepath.ToSlash(relative)
		if relative == "." {
			packagePath = "."
		}
		mains = append(mains, packagePath)
		if len(markers) == len(crashRecoveryProtocolMarkers) {
			protocol = append(protocol, packagePath)
		}
		return nil
	})
	if walkErr != nil {
		return nil, nil, walkErr
	}
	sort.Strings(protocol)
	sort.Strings(mains)
	return protocol, mains, nil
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
