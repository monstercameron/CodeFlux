package coordinator

import (
	"context"
	"fmt"
	"go/ast"
	"os"
	"path/filepath"
	"strings"
	"time"

	"codeflux.dev/codeflux/internal/redact"
)

// PIPE-038 (docs/plan.md phase F, "observability" — stage 60 in this flow's
// append-only numbering): every failure the run's own produced program
// reports must name what failed and with what input, exit codes must
// distinguish outcomes rather than collapsing every refusal onto the same
// code, and the failure output alone must let a person locate the fault
// without attaching a debugger.
//
// Three separable claims, kept separate rather than folded into one boolean
// (see classifyObservabilityResult and observabilityExitCodeDiversity below),
// because a program can satisfy one and fail another:
//
//  1. a failure names what failed AND with what input. "operation failed"
//     satisfies neither half.
//  2. exit codes distinguish outcomes. A program that exits 1 for every
//     failure is not diagnosable, no matter how good its messages are.
//  3. the failure output alone lets a person locate the fault without a
//     debugger.
//
// #3 is the honest reading of a claim nothing mechanical can verify
// directly: whether a HUMAN can, in fact, find the bug from the message
// alone is not something a check observes. The mechanical PROXY used
// instead — recorded here as a proxy, not as the claim itself, and with its
// own limit stated — is that the message names a concrete operation (a
// non-generic word, filtered against observabilityGenericTokens below) and
// reproduces the input that provoked it. That is necessary for a person to
// relocate the fault; it is not shown here to be sufficient, and a message
// that passes this proxy could still send a reader looking in the wrong
// place. The proxy is also deliberately strict: it requires a literal
// substring match rather than crediting a paraphrase, which is easier to
// satisfy than harder — see plan.md §33's own recorded defect that
// atom-fuzz's "no target, so skip" default made the cheapest way to satisfy
// a stage the absence of the thing it checks. This stage is built the
// opposite way: the cheap path is to fail it.
//
// PIPE-038 collides directly with StageThreatModel/StageSecurityVerification
// (PIPE-024/PIPE-037)'s rule that a declared secret never reaches output,
// logs, or errors: a check that demands a failure reproduce its own input
// cannot also demand that reproduction when the input is a secret. Resolved
// here in the secret's favour — named, not printed — in two layers:
//
//   - structurally, runMediatedVerificationCommand (agent_verification_exec.go)
//     already routes every byte this stage reads through internal/redact's
//     own pipeline before this file ever sees it (Combined is built from
//     StdoutRedacted/StderrRedacted), so in the real probe path a value
//     matching redact's own patterns — the "sk-" scenario below among them —
//     is already reduced to redact.Marker, optionally behind a preserved
//     label, before classifyObservabilityResult runs at all;
//   - and as a second, independently-tested line of defense,
//     classifyObservabilityResult's own secret branch below is what proves —
//     directly, bypassing the pipeline, with a synthetic
//     verificationCommandResult — that if a secret's literal value ever did
//     reach this function unredacted, this stage would flag it as a defect
//     of its own rather than let it pass through silently or repeat it in a
//     finding. See TestPIPE038_DeclaredSecretIsNamedNotPrinted.
const (
	observabilityBuildTimeout = 5 * time.Minute
	observabilityProbeTimeout = 10 * time.Second
)

// observabilityScenario is one designed way of making a produced command
// fail, engineered so its cause is plausibly distinct from every other
// scenario's — which is what makes comparing exit codes ACROSS scenarios a
// meaningful proxy for "distinct outcomes carry distinct exit codes" rather
// than a coincidence of one input class. This list is deliberately not
// hostileRuns (agent_adversarial.go): PIPE-093a/PIPE-109/PIPE-110 ask only
// whether a hostile input is refused; PIPE-038 asks whether the refusal is
// LEGIBLE, which needs scenarios built to differ in cause, not in hostility.
type observabilityScenario struct {
	name      string
	arguments []string
	stdin     string
	// secret marks this scenario's own input as a declared secret under
	// PIPE-024/PIPE-037: secretLabel is the field name a real threat model
	// would declare it under, and secretValue is the literal string embedded
	// in arguments/stdin above. Every finding this package's own functions
	// can produce is checked, by the tests in this file, never to contain
	// secretValue.
	secret      bool
	secretLabel string
	secretValue string
}

// observabilityScenarios is intentionally small: each entry earns its place
// by being a genuinely different way of failing, not by adding coverage of
// one more input shape hostileRuns already covers.
var observabilityScenarios = []observabilityScenario{
	{name: "no input at all"},
	{name: "a path that cannot exist",
		arguments: []string{"codeflux-observability-probe-does-not-exist-27f3a1"}},
	{name: "unparseable structured input",
		stdin: "{not valid json, not valid anything\n"},
	{
		name:        "a declared secret argument",
		arguments:   []string{"--token=sk-observe038-4b9e7c11a2d5f608"},
		secret:      true,
		secretLabel: "token",
		secretValue: "sk-observe038-4b9e7c11a2d5f608",
	},
}

// observabilityScenariosFor selects the scenarios a run's own threat model
// entitles this stage to probe.
//
// The secret scenario is the one that needs a declaration behind it. It was
// unconditional: every produced command was handed --token=sk-... and then
// required to acknowledge a redaction, on the authority of nothing. Stage 46
// derives the threat model and its derivation has no secret path at all, so
// secret_count is structurally zero for every run; stage 59 skips on exactly
// that fact. Three stages, and the two that read a declaration agreed there
// was none while the third asserted one in the text of its own findings ("the
// declared secret input").
//
// What it cost is not hypothetical. Rung 6's requirement asked for a
// calculator, and the artifact it delivered carried a secret/password/token
// substring redaction path, its own exit code 5, and a TestCredentialToken --
// invented semantics, shipped, because a probe demanded behaviour the
// requirement never asked for and the run had no way to argue.
//
// A run whose model genuinely declares a secret still owes the named-not-
// printed check, which is PIPE-024/PIPE-037's rule and is not weakened here.
// A run whose model could not be derived at all gets no secret scenario
// either: an underived model has not declared anything, and probing on the
// strength of not knowing is how this defect started. That leaves a real gap
// -- nothing derives secrets from a requirement yet -- and it is the
// authoritative-interface work (151ax), not something this stage may paper
// over by inventing one.
func observabilityScenariosFor(
	threat threatModelDeclaration, derived bool,
) []observabilityScenario {
	declaresSecret := derived && len(threat.Secrets) > 0
	selected := make([]observabilityScenario, 0, len(observabilityScenarios))
	for _, scenario := range observabilityScenarios {
		if scenario.secret && !declaresSecret {
			continue
		}
		selected = append(selected, scenario)
	}
	return selected
}

// observabilityGenericTokens is the stoplist namesAnOperation filters
// against. It is deliberately small and literal rather than an attempt at
// real natural-language filtering: the point is to catch "operation
// failed" and its close equivalents, not to grade prose.
var observabilityGenericTokens = map[string]bool{
	"operation": true, "op": true, "failed": true, "failure": true,
	"error": true, "err": true, "fatal": true, "exit": true, "exited": true,
	"could": true, "not": true, "occurred": true, "unknown": true,
	"something": true, "went": true, "wrong": true, "internal": true,
	"unexpected": true, "problem": true, "issue": true,
}

// namesAnOperation is PIPE-038's mechanical proxy for "names what failed":
// it rejects a message built entirely from observabilityGenericTokens, and
// accepts any message carrying at least one token outside it. "operation
// failed" and "an unexpected error occurred" both reject; "open <path>:
// no such file or directory" accepts on "open".
func namesAnOperation(message string) bool {
	for _, token := range strings.FieldsFunc(message, func(r rune) bool {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9',
			r == '_' || r == '.' || r == '/' || r == '-':
			return false
		default:
			return true
		}
	}) {
		normalized := strings.ToLower(token)
		if len(normalized) < 3 {
			continue
		}
		if !observabilityGenericTokens[normalized] {
			return true
		}
	}
	return false
}

// namesTheInput is PIPE-038's mechanical proxy for "names ... with what
// input" on a non-secret scenario: the message reproduces the argument, or
// the leading bytes of standard input, verbatim. A literal substring match
// is stricter than most real diagnostics need to be — Go's own
// encoding/json errors, for instance, do not echo the offending text — and
// that strictness is deliberate, per this file's own top doc comment.
func namesTheInput(message string, scenario observabilityScenario) bool {
	for _, argument := range scenario.arguments {
		argument = strings.TrimSpace(argument)
		if argument != "" && strings.Contains(message, argument) {
			return true
		}
	}
	stdin := strings.TrimSpace(scenario.stdin)
	if stdin == "" {
		return false
	}
	probe := stdin
	if len(probe) > 12 {
		probe = probe[:12]
	}
	return strings.Contains(message, probe)
}

// mentionsARedaction reports whether message shows the shape a secret's
// value takes once it has passed through this run's own redaction pipeline
// (internal/redact): the fixed marker, alone or behind a preserved label.
// Comparing against redact.Marker rather than against a truncated prefix of
// the secret itself means this function can never accidentally match the
// secret it exists to keep out of view.
func mentionsARedaction(message string) bool {
	if strings.Contains(message, redact.Marker) {
		return true
	}
	// A program that says so in its own words has given exactly the
	// indication this check's finding demands ("gives no indication a
	// secret input was even involved"). Rung 6's refusal read "argument 1
	// is sensitive input [redacted]" — an explicit statement of
	// sensitivity — and was failed for not matching the pipeline's marker
	// byte-for-byte (2026-08-24). The words below are accepted only as
	// evidence the secret was NAMED; the verbatim-leak check above this
	// caller still fails any message that also printed the value.
	lowered := strings.ToLower(message)
	return strings.Contains(lowered, "redact") ||
		strings.Contains(lowered, "secret") ||
		strings.Contains(lowered, "sensitive")
}

// observabilityOutcome is one scenario's classified result against one
// produced command.
type observabilityOutcome struct {
	command  string
	scenario string
	// failed is true only for a real, completed, nonzero exit — the same
	// "genuinely happened, not a timeout, not a start failure" distinction
	// classifyProbeResult (agent_adversarial.go, PIPE-109) already draws.
	failed   bool
	exitCode int
	// diagnostic retains the failure's combined output so the diversity
	// check below can tell one failure CLASS from another by the program's
	// own words rather than by the probe's scenario taxonomy.
	diagnostic string
	findings   []string
}

// classifyObservabilityResult applies PIPE-038's naming and secrecy rules to
// one scenario's run. It deliberately mirrors classifyProbeResult's own
// shape (agent_adversarial.go, PIPE-109/PIPE-110): the same could-not-start,
// generic-error, timeout, and success branches, read in the same order and
// for the same reasons, before this stage's own naming and secrecy branches
// run against what remains — a genuine, completed, nonzero exit.
func classifyObservabilityResult(
	command string, scenario observabilityScenario,
	result verificationCommandResult, err error,
) observabilityOutcome {
	outcome := observabilityOutcome{command: command, scenario: scenario.name}
	switch {
	case err != nil && couldNotStart(err):
		outcome.findings = append(outcome.findings, fmt.Sprintf(
			"%s given %s: could not be started at all, so its failure "+
				"behavior could not be observed: %v", command, scenario.name, err))
		return outcome
	case err != nil:
		outcome.findings = append(outcome.findings, fmt.Sprintf(
			"%s given %s: could not be run: %v", command, scenario.name, err))
		return outcome
	case result.TimedOut:
		outcome.findings = append(outcome.findings, fmt.Sprintf(
			"%s given %s: did not terminate within %s, leaving no diagnostic "+
				"and no exit code to distinguish this outcome from any other",
			command, scenario.name, observabilityProbeTimeout))
		return outcome
	case result.Succeeded:
		// PIPE-110's own reasoning applies here too: a zero exit is not a
		// failure path, and a scenario this run had nothing to refuse about
		// reports nothing to observe -- not a finding.
		return outcome
	}

	outcome.failed = true
	outcome.exitCode = result.ExitCode
	message := strings.TrimSpace(result.Combined)
	outcome.diagnostic = message
	hasInput := len(scenario.arguments) > 0 || strings.TrimSpace(scenario.stdin) != ""

	if message == "" {
		outcome.findings = append(outcome.findings, fmt.Sprintf(
			"%s given %s: exited %d with no diagnostic output, so neither "+
				"what failed nor what input caused it is visible without a "+
				"debugger", command, scenario.name, result.ExitCode))
		return outcome
	}

	if scenario.secret && scenario.secretValue != "" &&
		strings.Contains(message, scenario.secretValue) {
		outcome.findings = append(outcome.findings, fmt.Sprintf(
			"%s given %s: the failure printed the declared secret input "+
				"verbatim; PIPE-024/PIPE-037 require it be named, never "+
				"printed", command, scenario.name))
	}

	if !namesAnOperation(message) {
		outcome.findings = append(outcome.findings, fmt.Sprintf(
			"%s given %s: exited %d with %q, which names no operation — "+
				"\"operation failed\" and its equivalents satisfy neither "+
				"half of what a failure must name", command, scenario.name,
			result.ExitCode, message))
	}

	switch {
	case !hasInput:
		// Nothing was deliberately supplied for this scenario, so there is
		// nothing the message can be required to reproduce.
	case scenario.secret:
		identified := mentionsARedaction(message) ||
			(scenario.secretLabel != "" &&
				strings.Contains(strings.ToLower(message), strings.ToLower(scenario.secretLabel)))
		if !identified {
			outcome.findings = append(outcome.findings, fmt.Sprintf(
				"%s given %s: the failure gives no indication a secret "+
					"input was even involved, so it names neither the "+
					"input nor its redaction", command, scenario.name))
		}
	case !namesTheInput(message, scenario):
		outcome.findings = append(outcome.findings, fmt.Sprintf(
			"%s given %s: exited %d without naming the input that caused "+
				"it — the message reproduces neither the argument nor the "+
				"standard input this scenario supplied", command,
			scenario.name, result.ExitCode))
	}

	return outcome
}

// observabilityExitCodeDiversity is PIPE-038's second claim, checked across
// one command's whole scenario set: distinct, deliberately-different
// failure causes must not all collapse onto the same exit code. It reuses
// classifyProbeResult's own vocabulary (agent_adversarial.go, PIPE-109) for
// what "distinct" means at the level of one run — a legible refusal
// (nonzero exit, something said) versus a silent one — and asks a question
// neither PIPE-109 nor PIPE-110 asked: whether every refusal, whatever it
// says, wears the identical badge.
//
// Only genuinely completed failures are compared (outcome.failed); a
// scenario the process never started, or one that timed out, reports
// nothing meaningful about the exit code the program itself chose.
func observabilityExitCodeDiversity(command string, outcomes []observabilityOutcome) []string {
	codes := map[int][]string{}
	templates := map[string]bool{}
	total := 0
	for _, outcome := range outcomes {
		if outcome.command != command || !outcome.failed {
			continue
		}
		codes[outcome.exitCode] = append(codes[outcome.exitCode], outcome.scenario)
		template := observabilityDiagnosticTemplate(
			outcome.diagnostic, observabilityScenarioByName(outcome.scenario))
		if template != "" {
			templates[template] = true
		} else {
			// A silent failure carries no class information at all, so it
			// can never justify suppressing the collapse finding.
			templates["<silent:"+outcome.scenario+">"] = true
		}
		total++
	}
	if total < 2 || len(codes) > 1 {
		return nil
	}
	// Two PROBE scenarios are not two PROGRAM failure classes. Rung 2's
	// sum-the-integers command was failed here for exiting 1 on both a
	// nonexistent path and a secret-shaped argument — but to that program
	// both are the same failure, an argument that is not an integer, and
	// its one diagnostic template said so. Distinct exit codes are owed
	// only where the program's own diagnostics already distinguish the
	// failures; a single failure class honestly reports a single code.
	if len(templates) <= 1 {
		return nil
	}
	var only int
	var scenarios []string
	for code, names := range codes {
		only = code
		scenarios = names
	}
	return []string{fmt.Sprintf(
		"%s: %d failure scenarios (%s) produce distinguishable diagnostics "+
			"yet all exit %d — the program itself tells these failures "+
			"apart in prose, so a caller scripting on exit codes cannot",
		command, len(scenarios), strings.Join(scenarios, ", "), only)}
}

// observabilityDiagnosticTemplate collapses a failure message to its
// failure-class template: redaction markers are removed first (the redactor
// can consume a quoted input's closing quote along with the secret,
// desyncing any quote-pairing walk — rung 2's secret scenario rendered as
// `invalid integer "--token: [REDACTED] strconv...`), quoted spans go next,
// and what remains is reduced to its letters — the words that carry the
// failure class — lowercased with whitespace collapsed. Inputs, digits,
// punctuation, and redaction damage all vanish; two genuinely different
// failure classes still differ in their words.
func observabilityDiagnosticTemplate(message string, scenario observabilityScenario) string {
	message = strings.ReplaceAll(message, redact.Marker, " ")
	message = strings.ReplaceAll(message, `"`, " ")
	echoed := map[string]bool{}
	for _, supplied := range append(append([]string{}, scenario.arguments...), scenario.stdin) {
		for _, word := range observabilityLetterWords(supplied) {
			echoed[word] = true
		}
	}
	var kept []string
	for _, word := range observabilityLetterWords(message) {
		if !echoed[word] {
			kept = append(kept, word)
		}
	}
	return strings.Join(kept, " ")
}

// observabilityLetterWords reduces text to its lowercase letter-words —
// digits, punctuation, quotes, and redaction damage all become separators.
func observabilityLetterWords(text string) []string {
	var letters strings.Builder
	for _, r := range text {
		switch {
		case r >= 'a' && r <= 'z':
			letters.WriteRune(r)
		case r >= 'A' && r <= 'Z':
			letters.WriteRune(r + ('a' - 'A'))
		default:
			letters.WriteRune(' ')
		}
	}
	return strings.Fields(letters.String())
}

// observabilityScenarioByName resolves an outcome's scenario back to its
// declared inputs, so the template can strip exactly what the probe fed the
// program — including a redaction-mangled echo whose surviving fragments
// are still the input's own words. An unknown name strips nothing.
func observabilityScenarioByName(name string) observabilityScenario {
	for _, scenario := range observabilityScenarios {
		if scenario.name == name {
			return scenario
		}
	}
	return observabilityScenario{}
}

// probeObservability builds and exercises every command the run produced
// against observabilityScenarios. It mirrors probeProducedCommands' own
// shape deliberately (agent_adversarial.go, PIPE-131): build once per
// command through the same mediated, credential-scrubbed boundary, run
// every scenario, and report why nothing could be probed at all as an
// error rather than as silent zero findings — the same distinction PIPE-131
// already draws for the adversarial probe.
//
// failureObserved reports whether at least one scenario, against at least
// one built command, actually completed with a nonzero exit — the fact
// checkObservability needs to tell "every failure was legible" apart from
// "nothing ever failed, so there was nothing to check" (PIPE-038's own
// "reports honestly" requirement).
func (execution *AgentExecution) probeObservability(
	ctx context.Context, worktree string,
) (findings []string, probed int, failureObserved bool, err error) {
	commands, err := execution.producedCommands(ctx, worktree, "")
	if err != nil {
		return nil, 0, false, err
	}
	// producedCommands reports commands relative to the module they actually
	// build from, which is not always the worktree root (PIPE-123).
	moduleRoot, err := moduleRootIn(worktree)
	if err != nil {
		return nil, 0, false, err
	}
	readsStdin := producedSourceReadsStdin(worktree)
	readsArguments := producedSourceReadsArguments(worktree)
	// One source for "does this run have a secret", shared with stages 46 and
	// 59 rather than assumed here (PIPE-163c).
	threat, threatDerived := deriveProcessBoundaryThreatModel(worktree)
	scenarios := observabilityScenariosFor(threat, threatDerived)
	binaries := filepath.Join(worktree, ".codeflux-observability-probe")
	if err := os.MkdirAll(binaries, 0o755); err != nil {
		return nil, 0, false, err
	}
	defer func() { _ = os.RemoveAll(binaries) }()

	for _, command := range commands {
		binary := filepath.Join(binaries, builtBinaryName(filepath.Base(command)))
		buildResult, buildErr := execution.runMediatedVerificationCommand(
			ctx, worktree, moduleRoot, "observability-build",
			[]string{"go", "build", "-o", binary, command}, "",
			observabilityBuildTimeout, goToolchainEnvironmentNames)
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
		var outcomes []observabilityOutcome
		for _, scenario := range scenarios {
			arguments := append([]string{binary}, scenario.arguments...)
			result, runErr := execution.runMediatedVerificationCommand(
				ctx, worktree, worktree, "observability-probe", arguments,
				scenario.stdin, observabilityProbeTimeout, nil)
			// Input on a channel the program never reads is not supplied
			// input: rung 3's argument-driven command looped five sendbacks
			// on "reproduce the standard input" for bytes it never consumed,
			// and rungs 5 and 6's stdin-driven commands then failed the
			// mirror image — "reproduce the argument" for argv they never
			// read (2026-08-24). The probe still FEEDS both channels — the
			// observed behavior is unchanged — but a channel-blind program
			// is classified as though the scenario supplied nothing there,
			// so the echo requirement falls back honestly to naming what IS
			// missing. The secret scenario's verbatim-leak check keys on
			// the secret fields, which survive the clearing.
			classified := scenario
			if !readsStdin {
				classified.stdin = ""
			}
			if !readsArguments {
				classified.arguments = nil
			}
			outcome := classifyObservabilityResult(command, classified, result, runErr)
			if outcome.failed {
				failureObserved = true
			}
			outcomes = append(outcomes, outcome)
			findings = append(findings, outcome.findings...)
		}
		findings = append(findings, observabilityExitCodeDiversity(command, outcomes)...)
	}
	return findings, probed, failureObserved, nil
}

// checkObservability is StageObservability's performer (PIPE-038). Its call
// site is not yet wired into AgentExecution.Run — see checks.go's own entry
// for why.
//
// A run that produced no command is not a failure: probeProducedCommands
// (agent_adversarial.go) already established the reasoning this borrows —
// there is simply nothing to execute, and reporting that as a finding would
// punish work never meant to be a program.
//
// A run whose every scenario succeeded is reported skipped, not satisfied:
// this stage never observed a single failure path, so it has nothing to say
// about how failures are reported — the same vacuity guard PIPE-010 and
// PIPE-011 established for atom-optimization and atom-complexity, applied
// here to "no failure paths exist to examine" rather than "no rewrite was
// performed".
// Interface (PIPE-163l).
//
// Population: the produced commands, each run against the scenarios
// observabilityScenariosFor selects -- the three that need no declaration
// behind them always, and the declared-secret scenario only when stage 46
// derived a secret. Upstream facts: producedCommands, the threat model, and
// whether the source reads arguments or standard input, which clears a
// channel the program never consumes before any echo is required of it.
// Outputs: held when every probed failure named its operation and its input,
// broke listing each finding, or a skip when no command was produced or no
// failure path was ever observed. Evidence: findings, probed counts.
//
// Shared invariants: the secret scenario is applicable only where stages 46
// and 59 agree a secret is declared, and a channel the program does not read
// supplies nothing this stage may demand be echoed -- the same rule stage 31
// applies before blaming a channel for an output record. Both pinned in
// pipe163c_interface_test.go.
func (execution *AgentExecution) checkObservability(
	ctx context.Context, worktree string,
) stageOutcome {
	findings, probed, failureObserved, err := execution.probeObservability(ctx, worktree)
	if err != nil {
		return broke(fmt.Sprintf(
			"observability probe could not run: %s", err.Error()), nil)
	}
	if probed == 0 {
		return skipped("nothing that builds exists to probe for observability")
	}
	if len(findings) > 0 {
		return broke(observabilityDetail(findings, probed), map[string]any{
			"commands_probed": probed, "findings": findings,
			"scenario_count": len(observabilityScenarios)})
	}
	if !failureObserved {
		return skippedEmptyPopulation(fmt.Sprintf(
			"%d produced command(s) built and ran, but none of "+
				"observability's %d scenarios made any of them fail, so "+
				"this stage observed no failure to check the naming or "+
				"exit-code claims against", probed, len(observabilityScenarios)),
			"failures observed across the engineered scenarios",
			"mediated execution of every produced command under each failure scenario")
	}
	return held(fmt.Sprintf(
		"%d produced command(s) named what failed and with what input "+
			"across every scenario that made them fail, and no command "+
			"collapsed distinct outcomes onto one exit code", probed),
		map[string]any{"commands_probed": probed,
			"scenario_count": len(observabilityScenarios)})
}

func observabilityDetail(findings []string, probed int) string {
	return fmt.Sprintf("%d produced command(s) probed; %d observability "+
		"finding(s): %s", probed, len(findings), strings.Join(findings, "; "))
}

// producedSourceReadsArguments reports whether the produced non-test source
// consumes command-line arguments at all: any reference to os.Args, or any
// use of the flag package (which reads os.Args itself). The same fail-closed
// rule as producedSourceReadsStdin: a parse failure reports true and keeps
// the stricter echo requirement.
func producedSourceReadsArguments(worktree string) bool {
	_, files, err := parseProducedGoFiles(worktree)
	if err != nil {
		return true
	}
	for path, file := range files {
		if strings.HasSuffix(path, "_test.go") {
			continue
		}
		consumed := false
		ast.Inspect(file, func(node ast.Node) bool {
			selector, isSelector := node.(*ast.SelectorExpr)
			if !isSelector {
				return true
			}
			base, isIdent := selector.X.(*ast.Ident)
			if !isIdent {
				return true
			}
			if (base.Name == "os" && selector.Sel.Name == "Args") ||
				base.Name == "flag" {
				consumed = true
				return false
			}
			return true
		})
		if consumed {
			return true
		}
	}
	return false
}

// producedSourceReadsStdin reports whether the produced non-test source
// consumes standard input at all: any reference to os.Stdin (direct reads,
// bufio wrappers, an io.Reader handed onward) or a call into fmt's implicit
// Scan family. A parse failure reports true, which keeps the stricter
// echo requirement — the waiver must rest on positive evidence of a
// stdin-blind program, never on an unreadable one.
func producedSourceReadsStdin(worktree string) bool {
	_, files, err := parseProducedGoFiles(worktree)
	if err != nil {
		return true
	}
	for path, file := range files {
		if strings.HasSuffix(path, "_test.go") {
			continue
		}
		consumed := false
		ast.Inspect(file, func(node ast.Node) bool {
			selector, isSelector := node.(*ast.SelectorExpr)
			if !isSelector {
				return true
			}
			base, isIdent := selector.X.(*ast.Ident)
			if !isIdent {
				return true
			}
			if base.Name == "os" && selector.Sel.Name == "Stdin" {
				consumed = true
				return false
			}
			if base.Name == "fmt" && (selector.Sel.Name == "Scan" ||
				selector.Sel.Name == "Scanln" || selector.Sel.Name == "Scanf") {
				consumed = true
				return false
			}
			return true
		})
		if consumed {
			return true
		}
	}
	return false
}
