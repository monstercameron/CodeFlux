package coordinator

import (
	"context"
	"errors"
	"fmt"
	mrand "math/rand"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// PIPE-032: fuzzing over the produced program's own external boundary --
// arguments, standard input, and files -- rather than over an atom's
// parsing boundary the way StageAtomFuzz's `go test -fuzz` already does.
//
// StageAtomFuzz asks Go's own fuzzing engine to find an input that crashes a
// function called directly. That proves nothing about the built program: a
// produced main can wrap every one of its atoms in a recover, or reject
// input before any atom sees it, and StageAtomFuzz would still be satisfied
// while a hostile argument crashes the binary a person actually runs. This
// file is the second boundary: it builds the run's own produced commands,
// the same way probeProducedCommands (agent_adversarial.go) does, and
// drives each one with a budgeted, randomized search over its arguments,
// its standard input, and a file it is handed a path to -- rather than
// hostileRuns' fixed, dull set of four inputs.
//
// Fuzzing is unbounded by nature and AGENTS.md forbids unbounded
// retries/queues, so the search is bounded twice, explicitly, and both
// bounds are recorded in this stage's own evidence rather than left
// implicit: an iteration count (programFuzzIterationBudget) and a
// wall-clock budget (programFuzzTimeBudget), whichever is reached first. A
// clean run is reported as "no failure found within budget N", never as "no
// failures exist" -- this stage cannot prove the second claim and must not
// read as though it did.
//
// The oracle reuses classifyProbeResult (agent_adversarial.go,
// PIPE-109/PIPE-110) rather than inventing a second one: a nonzero exit
// paired with a diagnostic is a legible refusal, not a finding, and only a
// timeout, a panic, or a silent failure is reported. Treating every nonzero
// exit as a crash would report every well-behaved validation error this
// fuzzer's own garbage input is supposed to provoke.
//
// Every execution -- the build, and every fuzzed run -- goes through
// runMediatedVerificationCommand (PIPE-131), the same mediated boundary
// probeOneCommand uses: a minimal, credential-scrubbed environment, a
// worktree-confined launch directory validated by
// internal/executor's validateCommandDirectory Clean+EvalSymlinks+Rel
// discipline (PIPE-132), and a Windows Job Object confining what the probed
// process leaves running (process_windows.go). What this driver
// additionally writes -- a fuzzed input file for the file boundary -- goes
// through writeFuzzInputFile below, which applies that exact same
// discipline to the one thing the mediated boundary does not already
// confine: a path this package itself computes and writes to, before any
// produced program ever runs. A fuzzer that can escape the worktree it is
// fuzzing inside is a worse defect than any it could find there.

// programFuzzIterationBudget bounds how many fuzzed inputs this stage tries
// against each produced command. It is not tuned to the corpus size by
// accident: it is at least programFuzzCorpus's own length, which guarantees
// every hand-picked extreme case in it is tried unmutated at least once
// before the budget can run out, with the remainder spent on randomized
// mutations of it.
const programFuzzIterationBudget = 24

// programFuzzTimeBudget bounds the wall-clock time this stage spends
// fuzzing each produced command -- the second half of the explicit budget,
// so a slow probed program cannot make this stage run arbitrarily long even
// while under the iteration budget.
const programFuzzTimeBudget = 15 * time.Second

// programFuzzProbeTimeout bounds one mediated fuzzed execution, matching
// the per-run budget probeOneCommand already gives a hostile run.
const programFuzzProbeTimeout = 5 * time.Second

// programFuzzSeed is the fixed base every fuzzed case is generated from. A
// crashing input is only worth reporting if a rerun of this exact stage
// finds the same one again -- true unseeded randomness would make "here is
// the input that crashed it" a claim nobody could act on twice.
const programFuzzSeed int64 = 0x5049504530333200

// programFuzzScratchDir is where the file-boundary cases write their fuzzed
// input file, confined to the worktree by writeFuzzInputFile.
const programFuzzScratchDir = ".codeflux-fuzz"

// programFuzzCorpus are hand-picked extreme byte sequences the mutator
// starts from -- not attack techniques, only the shapes of input a
// hand-rolled argument parser, decoder, or file reader most commonly
// mishandles: empty, oversized, control characters, an embedded NUL,
// non-UTF-8 bytes, a printf-style directive, an extreme integer, a
// path-traversal-shaped string (tried only at the argument/stdin/file
// *content* boundary here -- the file *name* boundary is guarded
// separately, by writeFuzzInputFile, never by anything in this corpus), a
// SQL-shaped string, and mixed line endings.
var programFuzzCorpus = [][]byte{
	{},
	[]byte(strings.Repeat("A", 8192)),
	[]byte("\x00\x01\x02\x03\x04\x05"),
	[]byte("%n%n%s%s%s%s"),
	[]byte("-9223372036854775808"),
	[]byte("\xff\xfe\xfd\x80\x81"),
	[]byte("../../../../etc/passwd"),
	[]byte("' OR '1'='1"),
	[]byte("\xf0\x9f\x98\x80\xf0\x9f\x94\xa5\x00\xe2\x80\xa8"),
	[]byte("\r\n\r\n"),
}

// checkProgramFuzz is the stage's performer, bound in checks.go as
// "AgentExecution.checkProgramFuzz".
func (execution *AgentExecution) checkProgramFuzz(
	ctx context.Context, worktree string,
) stageOutcome {
	return execution.checkProgramFuzzWithBudget(
		ctx, worktree, programFuzzIterationBudget, programFuzzTimeBudget)
}

// checkProgramFuzzWithBudget is checkProgramFuzz with an injectable budget,
// so a test can prove the budget is actually enforced without waiting out
// the real one.
func (execution *AgentExecution) checkProgramFuzzWithBudget(
	ctx context.Context, worktree string, iterationBudget int, timeBudget time.Duration,
) stageOutcome {
	commands, err := execution.producedCommands(ctx, worktree, "")
	if err != nil {
		return broke("the produced commands could not be listed: "+err.Error(), nil)
	}
	evidence := map[string]any{
		"iteration_budget": iterationBudget,
		"time_budget_ms":   timeBudget.Milliseconds(),
		"seed":             programFuzzSeed,
	}
	if len(commands) == 0 {
		evidence["commands_probed"] = 0
		return skippedWith(
			"the run produced no runnable command, so there is no program "+
				"boundary to fuzz", evidence)
	}
	moduleRoot, err := moduleRootIn(worktree)
	if err != nil {
		return broke("the module root could not be resolved: "+err.Error(), nil)
	}
	binaries := filepath.Join(worktree, ".codeflux-fuzz-bin")
	if err := os.MkdirAll(binaries, 0o755); err != nil {
		return broke("the fuzz build directory could not be created: "+err.Error(), nil)
	}
	defer func() { _ = os.RemoveAll(binaries) }()
	defer func() { _ = os.RemoveAll(filepath.Join(worktree, programFuzzScratchDir)) }()

	var findings []string
	probed := 0
	totalIterations := 0
	budgetExhaustedBy := "iteration-budget"
	for _, command := range commands {
		binary := filepath.Join(binaries, builtBinaryName(filepath.Base(command)))
		buildResult, buildErr := execution.runMediatedVerificationCommand(
			ctx, worktree, moduleRoot, "program-fuzz-build",
			[]string{"go", "build", "-o", binary, command}, "",
			adversarialBuildTimeout, goToolchainEnvironmentNames)
		if buildErr != nil || !buildResult.Succeeded {
			text := buildResult.Combined
			if buildErr != nil {
				text = buildErr.Error()
			}
			findings = append(findings, fmt.Sprintf(
				"%s: does not build on its own: %s", command, strings.TrimSpace(text)))
			continue
		}
		probed++
		commandFindings, attempted, reason := execution.fuzzOneCommand(
			ctx, worktree, command, binary, iterationBudget, timeBudget)
		findings = append(findings, commandFindings...)
		totalIterations += attempted
		budgetExhaustedBy = reason
	}

	evidence["commands_probed"] = probed
	evidence["iterations_run"] = totalIterations
	evidence["budget_exhausted_by"] = budgetExhaustedBy

	// PIPE-032 mirrors an existing quirk of adversarialDetail
	// (agent_adversarial.go) on purpose, for the identical reason it exists
	// there: a command that never built is not a program this stage fuzzed,
	// and every one of its build failures is StageAssembly/StageProgram's
	// finding to make, not this stage's to repeat under a different name.
	// The build findings are kept in the evidence rather than discarded, so
	// a reader of this stage's own record still sees why nothing was
	// fuzzed.
	if probed == 0 {
		if len(findings) > 0 {
			evidence["build_findings"] = findings
		}
		return skippedWith(
			"none of the run's produced commands could be built, so there "+
				"is no program boundary this stage could fuzz", evidence)
	}
	if len(findings) > 0 {
		return broke(fmt.Sprintf(
			"%d command(s) fuzzed across %d iteration(s) within the "+
				"%d-iteration budget; %d finding(s): %s",
			probed, totalIterations, iterationBudget, len(findings),
			strings.Join(findings, "; ")), evidence)
	}
	return held(fmt.Sprintf(
		"%d command(s) survived %d fuzzed execution(s) within the "+
			"%d-iteration budget: no failure found within budget %d",
		probed, totalIterations, iterationBudget, iterationBudget), evidence)
}

// fuzzOneCommand runs one built program against a budgeted, randomized
// series of fuzzed inputs, stopping at whichever of iterationBudget or
// timeBudget is reached first.
func (execution *AgentExecution) fuzzOneCommand(
	ctx context.Context, worktree, name, binary string,
	iterationBudget int, timeBudget time.Duration,
) (findings []string, attempted int, budgetExhaustedBy string) {
	deadline := time.Now().Add(timeBudget)
	budgetExhaustedBy = "iteration-budget"
	for iteration := 0; iteration < iterationBudget; iteration++ {
		if time.Now().After(deadline) {
			budgetExhaustedBy = "time-budget"
			break
		}
		select {
		case <-ctx.Done():
			budgetExhaustedBy = "context-cancelled"
			return findings, attempted, budgetExhaustedBy
		default:
		}
		fuzzCase := generateProgramFuzzCase(worktree, iteration)
		attempted++
		arguments := append([]string{binary}, fuzzCase.arguments...)
		result, err := execution.runMediatedVerificationCommand(
			ctx, worktree, worktree, "program-fuzz-probe", arguments,
			fuzzCase.stdin, programFuzzProbeTimeout, nil)
		findings = append(findings,
			classifyProbeResult(name, fuzzCase.hostileRun(), result, err)...)
	}
	return findings, attempted, budgetExhaustedBy
}

// programFuzzCase is one generated fuzzed input, described precisely enough
// that a finding naming it is a reproducing input, not only a symptom.
type programFuzzCase struct {
	description string
	arguments   []string
	stdin       string
}

// hostileRun adapts a generated case to classifyProbeResult's existing
// oracle (PIPE-109/PIPE-110), so this stage's crash-vs-legible-refusal
// distinction is the same one probeOneCommand already makes, not a second,
// possibly-disagreeing one.
func (fuzzCase programFuzzCase) hostileRun() hostileRun {
	return hostileRun{name: fuzzCase.description}
}

// programFuzzPreviewLimit bounds how much of a fuzzed value's raw bytes a
// finding quotes directly, so an 8192-byte corpus entry does not itself
// dominate the finding text it is named in.
const programFuzzPreviewLimit = 120

// sanitizeArgumentBytes returns content as a string safe to pass as one argv
// element, replacing an embedded NUL byte -- the one byte value no
// process-creation call on any platform can carry inside a single argument
// -- with a visible placeholder. Every other byte, printable or not, passes
// through unchanged: this is a minimal fix for what the OS boundary itself
// refuses, not a general "safe" transform.
func sanitizeArgumentBytes(content []byte) string {
	sanitized := make([]byte, len(content))
	copy(sanitized, content)
	for index, value := range sanitized {
		if value == 0 {
			sanitized[index] = '_'
		}
	}
	return string(sanitized)
}

func previewFuzzValue(value string) string {
	if len(value) <= programFuzzPreviewLimit {
		return value
	}
	return fmt.Sprintf("%s...(%d more bytes)",
		value[:programFuzzPreviewLimit], len(value)-programFuzzPreviewLimit)
}

// generateProgramFuzzCase builds iteration's case deterministically from
// programFuzzSeed, so a finding naming its iteration and seed can be
// reproduced exactly by generating that same iteration again.
//
// The first len(programFuzzCorpus) iterations try each corpus entry
// unmutated, guaranteeing every hand-picked extreme case is exercised
// regardless of what the random mutation phase after it goes on to find.
// Iterations from there on mutate a randomly chosen corpus entry with a
// per-iteration seeded generator.
//
// Every third iteration additionally writes its content to a file under the
// worktree, through writeFuzzInputFile's confinement, and passes that
// file's path as an extra argument -- the file half of "arguments, standard
// input, and files". A file that could not be written (its containment
// refused, or the worktree was unwritable) simply is not offered as an
// argument that iteration; the argument and stdin fuzzing still runs.
func generateProgramFuzzCase(worktree string, iteration int) programFuzzCase {
	seed := programFuzzSeed + int64(iteration)
	rng := mrand.New(mrand.NewSource(seed))

	var content []byte
	if iteration < len(programFuzzCorpus) {
		content = programFuzzCorpus[iteration]
	} else {
		content = programFuzzMutate(rng, programFuzzCorpus[rng.Intn(len(programFuzzCorpus))])
	}
	stdin := string(content)
	// PIPE-032: unlike stdin (a byte stream) and a file's content, an argv
	// element is a NUL-terminated C string at the OS process-creation
	// boundary on every platform this runs on -- a NUL byte cannot be
	// carried inside one at all, mediated or not. A raw NUL there fails
	// before the probed program is ever reached (Windows: CreateProcess
	// itself refuses with "invalid argument"), which is a fact about the
	// OS's exec plumbing, not a finding about the produced program, so the
	// argument boundary gets the NUL-sanitized copy while stdin and the
	// file-content boundary keep the raw bytes.
	arguments := []string{sanitizeArgumentBytes(content)}

	fileNote := ""
	if iteration%3 == 2 {
		name := fmt.Sprintf("input-%d.bin", iteration)
		if path, writeErr := writeFuzzInputFile(worktree, name, content); writeErr == nil {
			arguments = append(arguments, path)
			fileNote = " +file"
		}
	}

	previewArguments := make([]string, len(arguments))
	for index, argument := range arguments {
		previewArguments[index] = previewFuzzValue(argument)
	}
	description := fmt.Sprintf(
		"fuzz iteration %d (seed %d): arguments=%q stdin=%q%s",
		iteration, seed, previewArguments, previewFuzzValue(stdin), fileNote)

	return programFuzzCase{description: description, arguments: arguments, stdin: stdin}
}

// programFuzzMutate applies one randomly chosen mutation to a copy of base,
// never the argument slice itself.
func programFuzzMutate(rng *mrand.Rand, base []byte) []byte {
	mutated := append([]byte(nil), base...)
	switch rng.Intn(4) {
	case 0: // flip one bit
		if len(mutated) > 0 {
			index := rng.Intn(len(mutated))
			mutated[index] ^= byte(1 << uint(rng.Intn(8)))
		}
	case 1: // append random bytes
		extra := make([]byte, rng.Intn(64))
		for index := range extra {
			extra[index] = byte(rng.Intn(256))
		}
		mutated = append(mutated, extra...)
	case 2: // truncate
		if len(mutated) > 1 {
			mutated = mutated[:rng.Intn(len(mutated))]
		}
	case 3: // duplicate a leading slice
		if len(mutated) > 0 {
			count := rng.Intn(len(mutated)) + 1
			mutated = append(mutated, mutated[:count]...)
		}
	}
	return mutated
}

// writeFuzzInputFile writes content to a fuzzed input file for the file
// boundary, refusing any candidate name that would resolve outside the
// worktree.
//
// This mirrors, at the file-write boundary a produced program's own file
// argument exercises, the same Clean+EvalSymlinks+Rel discipline PIPE-132's
// validateCommandDirectory (internal/executor/command.go) already applies
// at the process launch-directory boundary. It exists because that
// boundary's own docstring (agent_verification_exec.go) is explicit about
// what it does NOT cover: "it does not sandbox what a running process does
// afterward". The fuzzer itself, writing its own generated input BEFORE any
// produced program runs, is not "a running process" that boundary excuses
// -- it is this package's own code, and it must not be the one thing in
// this stage that is allowed to escape the worktree it is fuzzing inside.
func writeFuzzInputFile(worktree, name string, content []byte) (string, error) {
	if !filepath.IsAbs(worktree) {
		return "", errors.New("fuzz worktree must be absolute")
	}
	if filepath.IsAbs(name) {
		return "", fmt.Errorf(
			"fuzz input file name %q is an absolute path, which is not a name at all",
			name)
	}
	resolvedWorktree, err := filepath.EvalSymlinks(filepath.Clean(worktree))
	if err != nil {
		return "", fmt.Errorf("resolve fuzz worktree: %w", err)
	}
	scratch := filepath.Join(resolvedWorktree, programFuzzScratchDir)
	candidate := filepath.Clean(filepath.Join(scratch, name))
	relative, err := filepath.Rel(resolvedWorktree, candidate)
	if err != nil || relative == ".." ||
		strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf(
			"fuzz input file name %q escaped the worktree (resolved to %s)",
			name, candidate)
	}
	if err := os.MkdirAll(filepath.Dir(candidate), 0o755); err != nil {
		return "", fmt.Errorf("create fuzz scratch directory: %w", err)
	}
	if err := os.WriteFile(candidate, content, 0o644); err != nil {
		return "", fmt.Errorf("write fuzz input file: %w", err)
	}
	return candidate, nil
}
