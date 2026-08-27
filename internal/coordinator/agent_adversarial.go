package coordinator

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// producedCommandsListTimeout bounds the mediated `go list` this package
// uses to find the run's own runnable packages.
const producedCommandsListTimeout = 2 * time.Minute

// adversarialBuildTimeout bounds a mediated build of one produced command
// before it is probed.
const adversarialBuildTimeout = 5 * time.Minute

// adversarialProbeTimeout bounds one mediated hostile run of a built
// program, matching the fixed 10s budget every hostile input got before
// PIPE-131.
const adversarialProbeTimeout = 10 * time.Second

// hostileRun is one way of using a program that nobody intended.
type hostileRun struct {
	name                  string
	arguments             []string
	stdin                 string
	forbiddenLinePrefixes []string
	maximumLinePrefixes   map[string]int
}

// hostileRuns are the inputs every produced command is tried against.
//
// They are deliberately dull: nothing here is an exotic attack, only the four
// things a person does by accident within a minute of being handed a program —
// run it with nothing, feed it the wrong thing, feed it emptiness, and feed it
// far more than it expected. A program that mishandles these has not been
// tested against anything harder for good reason.
var hostileRuns = []hostileRun{
	{name: "nothing at all"},
	{name: "unparseable text", arguments: []string{"!!!"},
		stdin: "this is not the input you wanted\n"},
	{name: "empty but present", stdin: "\n"},
	{name: "far more than expected",
		arguments: []string{strings.Repeat("9", 4096)},
		stdin:     strings.Repeat("x ", 20000) + "\n"},
	{name: "structured-text line break",
		stdin:                 `[{"name":"safe\nCODEFLUX_INJECTED_LINE","amount":1}]` + "\n",
		forbiddenLinePrefixes: []string{"CODEFLUX_INJECTED_LINE"}},
	{name: "structured-text reserved record collision",
		stdin:               `[{"name":"TOTAL","amount":2}]` + "\n",
		maximumLinePrefixes: map[string]int{"TOTAL ": 1}},
	{name: "structured-text empty record name",
		stdin:                 `[{"name":"","amount":3}]` + "\n",
		forbiddenLinePrefixes: []string{" "}},
}

func hostileInputClasses() []string {
	classes := make([]string, 0, len(hostileRuns))
	for _, hostile := range hostileRuns {
		classes = append(classes, hostile.name)
	}
	return classes
}

// probeProducedCommands builds and exercises every command the run produced.
//
// It returns the findings, how many commands were probed, and any error that
// stopped the probing itself. A run that produced no command is not a failure:
// there is simply nothing to execute, and reporting that as a finding would
// punish work that was never meant to be a program.
// Interface (PIPE-163l).
//
// Population: every produced command, run against hostileRuns -- a FIXED
// taxonomy, not one derived from the program declared interface, which is
// this stage largest limitation and is recorded rather than hidden: three of
// its classes feed structured-text records to programs whose grammar may have
// no records at all. Upstream facts: producedCommands, and whether the source
// reads arguments or standard input. Outputs: held when every command
// survived legibly, broke listing findings, or a skip when nothing was
// produced to probe.
//
// Shared invariant: an output-grammar finding is a causal claim, so it may
// only be raised about a channel the program actually consumed -- stage 60
// already applies that rule to its echo requirement. Deriving the hostile
// classes themselves from a declared interface grammar needs an authoritative
// interface IR (151ax) and is not attempted here. Pinned in
// pipe163c_interface_test.go.
func (execution *AgentExecution) probeProducedCommands(
	ctx context.Context,
	worktree string,
) (findings []string, probed int, err error) {
	// The adversarial probe has no example set to read a tags: value from, so
	// it probes only what builds under the default constraints.
	commands, err := execution.producedCommands(ctx, worktree, "")
	if err != nil {
		return nil, 0, err
	}
	// producedCommands reports commands relative to the module they actually
	// build from, which is not always the worktree root (PIPE-123); the build
	// below has to run from the same place.
	moduleRoot, err := moduleRootIn(worktree)
	if err != nil {
		return nil, 0, err
	}
	binaries := filepath.Join(worktree, ".codeflux-probe")
	if err := os.MkdirAll(binaries, 0o755); err != nil {
		return nil, 0, err
	}
	defer func() { _ = os.RemoveAll(binaries) }()

	for _, command := range commands {
		binary := filepath.Join(binaries, builtBinaryName(filepath.Base(command)))
		// PIPE-131: mediated rather than a direct exec.CommandContext call.
		// The build itself names only this package's own fixed arguments and
		// the run's own module; it is what runs next, probeOneCommand, that
		// matters most, but every subprocess this stage starts now goes
		// through the one audited path.
		buildResult, buildErr := execution.runMediatedVerificationCommand(
			ctx, worktree, moduleRoot, "adversarial-build",
			[]string{"go", "build", "-o", binary, command}, "",
			adversarialBuildTimeout, goToolchainEnvironmentNames)
		if buildErr != nil || !buildResult.Succeeded {
			text := buildResult.Combined
			if buildErr != nil {
				text = buildErr.Error()
			}
			findings = append(findings, fmt.Sprintf(
				"%s: does not build on its own: %s", command,
				strings.TrimSpace(text)))
			continue
		}
		probed++
		findings = append(findings,
			execution.probeOneCommand(ctx, worktree, command, binary)...)
	}
	return findings, probed, nil
}

// probeOneCommand runs one built program against every hostile input.
//
// PIPE-131: the program being probed here is, on a real repository, code
// this run never wrote -- the adversarial stage builds and probes every
// produced command, and hostileRuns' arguments and standard input are fixed
// strings this package chose, but the program consuming them is whatever
// the repository's own main does with them. Routing the run through the
// mediated boundary gives it the minimal, credential-scrubbed environment
// and the worktree-confined launch directory every mediated command gets,
// in place of the coordinator's full, unfiltered environment and whatever
// directory the coordinator process itself happened to be running from.
func (execution *AgentExecution) probeOneCommand(
	ctx context.Context,
	worktree string,
	name string,
	binary string,
) []string {
	var findings []string
	// Read once per command rather than per probe: whether the program reads
	// the channel a hostile run supplies is a fact about the source, and it
	// decides whether an output-grammar finding may blame that channel.
	readsStdin := producedSourceReadsStdin(worktree)
	readsArguments := producedSourceReadsArguments(worktree)
	for _, hostile := range hostileRuns {
		arguments := append([]string{binary}, hostile.arguments...)
		result, err := execution.runMediatedVerificationCommand(
			ctx, worktree, worktree, "adversarial-probe", arguments,
			hostile.stdin, adversarialProbeTimeout, nil)
		consumed := (strings.TrimSpace(hostile.stdin) != "" && readsStdin) ||
			(len(hostile.arguments) > 0 && readsArguments)
		findings = append(findings,
			classifyProbeResult(name, hostile, result, err, consumed)...)
	}
	return findings
}

// classifyProbeResult turns one hostile run's outcome into findings, or into
// nothing when the outcome is what a correctly-behaving program should do.
//
// PIPE-109/PIPE-110: before this, the only signals read were timeout, the
// literal string "panic:", and whether anything printed at all -- the exit
// code itself was never read, so a program that refused a hostile input and
// exited nonzero was classified identically to one that accepted it and ran
// to completion (neither matched "Succeeded", so neither fell into any case,
// and a refusal reported nothing at all either way). Reading the exit code
// splits that single blind spot into the three outcomes §12's effect
// discipline actually distinguishes:
//
//   - nonzero exit, something said: a legible refusal. The program looked at
//     input it was never meant to accept, declined it, and said why. That is
//     the correct response to a hostile input, not a defect.
//   - nonzero exit, nothing said: a silent refusal. The caller has no way to
//     tell "declined, no reason given" apart from a crash that ate its own
//     diagnostic. §12 requires failure to be visible; this is a finding.
//   - zero exit, nothing said: correct behaviour for input whose right answer
//     is to do nothing (PIPE-110). Before this, this outcome was flagged
//     unconditionally as "accepted it, printed nothing, and exited 0" — which
//     punished a program for doing exactly what it was asked, since several
//     of hostileRuns' own cases (blank stdin, in particular) have "produce
//     nothing" as their correct answer. A zero exit paired with silence is
//     indistinguishable from "there was nothing to say", which is a
//     legitimate answer, not evidence of a defect.
//
// Timeout and a literal panic marker are read first and win regardless of
// exit code: a killed process's exit code says nothing about why it was
// killed, and a recovered panic can still leave a process to exit 0.
func classifyProbeResult(
	name string, hostile hostileRun, result verificationCommandResult, err error,
	consumedTheChannel bool,
) []string {
	switch {
	case err != nil && couldNotStart(err):
		// A binary that will not start has not survived anything. This was
		// falling through to the silent-success arm, so a probe that never
		// executed one instruction of the program reported that it
		// "survived every hostile input" — the worst answer available,
		// because it is a pass that no amount of reading the ledger can
		// tell apart from a real one.
		return []string{fmt.Sprintf(
			"%s could not be started at all, so nothing was probed: %v",
			name, err)}
	case err != nil:
		return []string{fmt.Sprintf(
			"%s given %s: could not be run: %v", name, hostile.name, err)}
	case result.TimedOut:
		return []string{fmt.Sprintf(
			"%s given %s: did not terminate within %s",
			name, hostile.name, adversarialProbeTimeout)}
	case strings.Contains(result.Combined, "panic:"):
		return []string{fmt.Sprintf(
			"%s given %s: panicked", name, hostile.name)}
	case !result.Succeeded && strings.TrimSpace(result.Combined) == "":
		// PIPE-109: a nonzero exit that said nothing at all. Silent refusal
		// is exactly as opaque to a caller as a silent crash; the exit code
		// is the only thing that tells the two apart from a zero-exit
		// silence, and this is the case that was previously unreachable.
		return []string{fmt.Sprintf(
			"%s given %s: exited %d with no diagnostic output",
			name, hostile.name, result.ExitCode)}
	case !result.Succeeded:
		// PIPE-109: a nonzero exit with a diagnostic. The program declined
		// the input and said why -- a legible refusal, which is the correct
		// response to input it was never meant to accept, not a finding.
		return nil
	case strings.TrimSpace(result.Combined) == "":
		// PIPE-110: zero exit, nothing printed. Correct behaviour for input
		// whose right answer is to produce nothing, so this is no longer
		// reported as a finding on its own.
		return nil
	default:
		return outputGrammarFindings(
			name, hostile, result.Combined, consumedTheChannel)
	}
}

// outputGrammarFindings reports where a hostile input reached the produced
// program's own output grammar.
//
// consumedTheChannel is what makes the claim a claim. Both findings below are
// causal -- "an input value injected an output record", "input collided with
// reserved output prefix" -- and nothing here traces an output line back to
// the input that supposedly produced it. A program that never reads standard
// input cannot have had a record injected through it, so its own output,
// printed from its own logic, was being reported as a hostile input's doing:
// a report generator that legitimately prints two TOTAL lines was told an
// input it never read collided with them.
//
// The same channel-blind waiver stage 60 already applies to its echo
// requirement (DL-20260824-024 item 6), applied to the one place in this
// stage that makes a causal claim about a channel. It narrows the finding to
// the programs the probe can actually speak about; it does not weaken what is
// asserted about those.
func outputGrammarFindings(
	command string, hostile hostileRun, output string, consumedTheChannel bool,
) []string {
	if !consumedTheChannel {
		return nil
	}
	counts := map[string]int{}
	var findings []string
	for _, line := range strings.Split(strings.ReplaceAll(output, "\r\n", "\n"), "\n") {
		for _, prefix := range hostile.forbiddenLinePrefixes {
			if strings.HasPrefix(line, prefix) {
				findings = append(findings, fmt.Sprintf(
					"%s given %s: an input value injected an output record beginning %q",
					command, hostile.name, prefix))
			}
		}
		for prefix := range hostile.maximumLinePrefixes {
			if strings.HasPrefix(line, prefix) {
				counts[prefix]++
			}
		}
	}
	for prefix, maximum := range hostile.maximumLinePrefixes {
		if counts[prefix] > maximum {
			findings = append(findings, fmt.Sprintf(
				"%s given %s: input collided with reserved output prefix %q (%d records, maximum %d)",
				command, hostile.name, prefix, counts[prefix], maximum))
		}
	}
	return findings
}

// producedCommands lists the runnable packages in a worktree.
//
// The toolchain is asked rather than the directory layout. Reading cmd/ and
// treating each subdirectory as a command encoded one convention: it found
// nothing in a module whose command sits at the root or under tools/ or
// internal/, so every check built on this list quietly probed nothing and
// reported that there was nothing to probe. It also counted a cmd/
// subdirectory holding a library as a command, which then failed to build.
func (execution *AgentExecution) producedCommands(
	ctx context.Context, worktree string, tags string,
) ([]string, error) {
	// Which directories this run actually wrote in. Asking the toolchain for
	// every main package in the module finds the ones that were already there,
	// and a repository that ships a placeholder main is the ordinary case
	// rather than an odd one: this fixture does, and the probe ran it, found
	// that it accepts anything and prints nothing, and recorded four findings
	// against a file the run never opened.
	//
	// The produced-file scoping that makes every other gate fair has to apply
	// here too, or the adversarial stage reports the state of the repository
	// instead of the state of the work.
	written, err := producedGoFiles(worktree)
	if err != nil {
		return nil, err
	}
	touched := map[string]bool{}
	for _, file := range written {
		touched[path.Dir(file)] = true
	}

	// The module a run's commands belong to is not always the worktree root
	// (PIPE-123): a repository can carry its module at a subdirectory go.mod.
	// `go list ./...` has to run from that module, not from the worktree, or
	// it refuses outright with "go.mod file not found" for a repository that
	// builds correctly.
	moduleRoot, err := moduleRootIn(worktree)
	if err != nil {
		return nil, err
	}
	listArguments := []string{"go", "list", "-f", "{{if eq .Name \"main\"}}{{.Dir}}{{end}}"}
	if tags != "" {
		// A command guarded by a build tag (PIPE-123) is not a main package
		// under the default constraints at all, so it would otherwise never
		// appear in this listing -- not "found but broken", simply absent,
		// which is a worse failure than "does not build on its own" because
		// it names no reason.
		listArguments = append(listArguments, "-tags", tags)
	}
	listArguments = append(listArguments, "./...")
	// PIPE-131: mediated rather than a direct exec.CommandContext call. `go
	// list` does not execute the packages it inspects, so this is the
	// lowest-risk of the three calls this file makes, but it is still a
	// subprocess this stage starts, and there is no reason to leave it as
	// the one exception to an otherwise-mediated file.
	result, err := execution.runMediatedVerificationCommand(
		ctx, worktree, moduleRoot, "produced-commands-list", listArguments, "",
		producedCommandsListTimeout, goToolchainEnvironmentNames)
	if err != nil {
		return nil, fmt.Errorf("the runnable packages could not be listed: %v", err)
	}
	if !result.Succeeded {
		return nil, fmt.Errorf("the runnable packages could not be listed: %s",
			strings.TrimSpace(result.Combined))
	}
	var commands []string
	for _, line := range strings.Split(result.Combined, "\n") {
		directory := strings.TrimSpace(line)
		if directory == "" {
			continue
		}
		// The touched check is keyed against the worktree, because that is
		// what producedGoFiles reports paths relative to regardless of where
		// the module sits within it.
		worktreeRelative, relErr := filepath.Rel(worktree, directory)
		if relErr != nil {
			continue
		}
		worktreeRelative = filepath.ToSlash(worktreeRelative)
		if !touched[worktreeRelative] {
			// A command in a directory this run wrote nothing in. It may be
			// perfectly good or perfectly broken; either way it is not this
			// run's work and not this run's verdict to carry.
			continue
		}
		// The command itself is reported relative to the module root, because
		// that is where every caller must set Dir to build or run it -- which
		// is the worktree root in the ordinary case and only differs from it
		// for the repository layout this ticket exists to support.
		moduleRelative, relErr := filepath.Rel(moduleRoot, directory)
		if relErr != nil {
			continue
		}
		moduleRelative = filepath.ToSlash(moduleRelative)
		if moduleRelative == "." {
			moduleRelative = "./"
		} else {
			moduleRelative = "./" + moduleRelative
		}
		commands = append(commands, moduleRelative)
	}
	sort.Strings(commands)
	return commands, nil
}

// adversarialDetail says what the probing found, or why it found nothing.
func adversarialDetail(findings []string, probed int, err error) string {
	switch {
	case err != nil:
		return "the produced commands could not be probed: " + err.Error()
	case probed == 0:
		return "the run produced no runnable command, so there was nothing to probe"
	case len(findings) == 0:
		return fmt.Sprintf(
			"%d command(s) survived %d hostile probe execution(s) across %d "+
				"classes: %s", probed, probed*len(hostileRuns), len(hostileRuns),
			strings.Join(hostileInputClasses(), ", "))
	default:
		return fmt.Sprintf("%d command(s) probed; %d finding(s): %s",
			probed, len(findings), strings.Join(findings, "; "))
	}
}

// couldNotStart reports that a program was never executed, as opposed to
// having been executed and failed.
//
// The two are opposite findings and they arrive as the same error value from
// exec. A program that ran and exited non-zero has told you something; one
// that could not be started has told you nothing, and counting the second as
// the first is how a probe reports survival for a binary it never launched.
func couldNotStart(err error) bool {
	if err == nil {
		return false
	}
	var startFailure *exec.Error
	if errors.As(err, &startFailure) {
		return true
	}
	return errors.Is(err, exec.ErrNotFound) || errors.Is(err, fs.ErrNotExist)
}
