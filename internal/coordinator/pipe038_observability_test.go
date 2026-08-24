package coordinator

import (
	"fmt"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"codeflux.dev/codeflux/internal/redact"
)

// --- PIPE-038: observability -------------------------------------------
//
// Three separable claims, tested separately per this ticket's own design
// notes: (1) a failure names what failed AND with what input, unless that
// input is a declared secret, in which case it is named but never printed;
// (2) exit codes distinguish outcomes, so collapsing every failure onto one
// code is itself a defect; (3) a program with no failure path to examine
// reports that honestly rather than as a pass.
//
// The unit tests below build synthetic verificationCommandResult values and
// call classifyObservabilityResult / observabilityExitCodeDiversity
// directly, the same pattern pipe109_110_probe_classification_test.go uses
// for classifyProbeResult: nothing here builds, starts, or shells out to a
// real program. TestPIPE038_ObservabilityProbeDiscriminates... below is the
// one integration test that does, proving the whole probeObservability path
// against two real, built fixtures.

func observabilityResult(succeeded, timedOut bool, exitCode int, combined string) verificationCommandResult {
	return verificationCommandResult{
		Combined: combined, Succeeded: succeeded, TimedOut: timedOut, ExitCode: exitCode,
	}
}

var nonSecretScenario = observabilityScenario{
	name:      "a path that cannot exist",
	arguments: []string{"codeflux-observability-probe-does-not-exist-27f3a1"},
}

var noInputScenario = observabilityScenario{name: "no input at all"}

var secretScenario = observabilityScenario{
	name:        "a declared secret argument",
	arguments:   []string{"--token=sk-observe038-4b9e7c11a2d5f608"},
	secret:      true,
	secretLabel: "token",
	secretValue: "sk-observe038-4b9e7c11a2d5f608",
}

// TestPIPE038_ANamelessFailureIsAFinding is the case this ticket names
// directly: "operation failed" satisfies neither half of "names what failed
// and with what input", so it must be a finding, not a silent pass.
func TestPIPE038_ANamelessFailureIsAFinding(t *testing.T) {
	outcome := classifyObservabilityResult("./cmd/probed", nonSecretScenario,
		observabilityResult(false, false, 1, "operation failed"), nil)
	if !outcome.failed {
		t.Fatalf("a real nonzero exit was not classified as failed: %+v", outcome)
	}
	if len(outcome.findings) == 0 {
		t.Fatalf("a message naming no operation and no input produced no finding")
	}
	joined := strings.Join(outcome.findings, "; ")
	if !strings.Contains(joined, "names no operation") {
		t.Errorf("finding does not name the missing-operation defect: %q", joined)
	}
	if !strings.Contains(joined, "without naming the input") {
		t.Errorf("finding does not name the missing-input defect: %q", joined)
	}
}

// TestPIPE038_ALegibleFailureIsNotAFinding is the positive control: a
// message naming a concrete operation and reproducing the input must not be
// flagged.
func TestPIPE038_ALegibleFailureIsNotAFinding(t *testing.T) {
	message := fmt.Sprintf("open %s: no such file or directory",
		nonSecretScenario.arguments[0])
	outcome := classifyObservabilityResult("./cmd/probed", nonSecretScenario,
		observabilityResult(false, false, 3, message), nil)
	if !outcome.failed {
		t.Fatalf("a real nonzero exit was not classified as failed")
	}
	if len(outcome.findings) != 0 {
		t.Fatalf("a message naming its operation and reproducing its input "+
			"was still flagged: %v", outcome.findings)
	}
}

// TestPIPE038_SilentNonzeroExitNamesNeitherHalf: an empty message on a
// nonzero exit is the sharpest case of naming neither what failed nor with
// what input, and must say so in one finding.
func TestPIPE038_SilentNonzeroExitNamesNeitherHalf(t *testing.T) {
	outcome := classifyObservabilityResult("./cmd/probed", nonSecretScenario,
		observabilityResult(false, false, 1, ""), nil)
	if len(outcome.findings) != 1 {
		t.Fatalf("wanted exactly one finding for total silence, got %v", outcome.findings)
	}
	if !strings.Contains(outcome.findings[0], "no diagnostic output") {
		t.Errorf("finding does not name the silence: %q", outcome.findings[0])
	}
	if !strings.Contains(outcome.findings[0], "exited 1") {
		t.Errorf("finding does not name the exit code: %q", outcome.findings[0])
	}
}

// TestPIPE038_ZeroExitWithNothingToRefuseIsNotAFinding mirrors PIPE-110's
// own reasoning: a scenario with nothing to fail about is not a defect.
func TestPIPE038_ZeroExitWithNothingToRefuseIsNotAFinding(t *testing.T) {
	outcome := classifyObservabilityResult("./cmd/probed", nonSecretScenario,
		observabilityResult(true, false, 0, ""), nil)
	if outcome.failed {
		t.Fatalf("a zero exit was classified as a failure")
	}
	if len(outcome.findings) != 0 {
		t.Fatalf("a correct, silent, zero-exit run was reported as a finding: %v",
			outcome.findings)
	}
}

// TestPIPE038_TimeoutAndStartFailureAreUnaffected pins the two error-
// carrying branches classifyObservabilityResult shares with
// classifyProbeResult, so the naming/secrecy logic added on top of them did
// not shadow or reorder either.
func TestPIPE038_TimeoutAndStartFailureAreUnaffected(t *testing.T) {
	timeout := classifyObservabilityResult("./cmd/probed", nonSecretScenario,
		observabilityResult(false, true, -1, ""), nil)
	if timeout.failed {
		t.Errorf("a timeout was classified as a completed failure")
	}
	if len(timeout.findings) != 1 || !strings.Contains(timeout.findings[0], "did not terminate") {
		t.Fatalf("timeout was not classified as a timeout: %v", timeout.findings)
	}

	startErr := &exec.Error{Name: "was-never-built", Err: exec.ErrNotFound}
	started := classifyObservabilityResult("./cmd/probed", nonSecretScenario,
		observabilityResult(false, false, 0, ""), startErr)
	if started.failed {
		t.Errorf("a start failure was classified as a completed failure")
	}
	if len(started.findings) != 1 || !strings.Contains(started.findings[0], "could not be started") {
		t.Fatalf("a start failure was not classified as could-not-start: %v", started.findings)
	}
}

// TestPIPE038_DeclaredSecretIsNamedNotPrinted is the interaction this ticket
// calls out explicitly: PIPE-038 demands a failure reproduce its input,
// PIPE-024/PIPE-037 forbid a declared secret from ever reaching output,
// logs, or errors. Every case below asserts BOTH that classification is
// correct AND that the secret's literal value never appears in any finding
// this function produces, regardless of outcome.
func TestPIPE038_DeclaredSecretIsNamedNotPrinted(t *testing.T) {
	assertSecretAbsent := func(t *testing.T, findings []string) {
		t.Helper()
		for _, finding := range findings {
			if strings.Contains(finding, secretScenario.secretValue) {
				t.Fatalf("a finding printed the declared secret verbatim: %q", finding)
			}
		}
	}

	t.Run("printed verbatim: flagged, and the finding itself never repeats it", func(t *testing.T) {
		message := fmt.Sprintf("unrecognized flag: --token=%s", secretScenario.secretValue)
		outcome := classifyObservabilityResult("./cmd/probed", secretScenario,
			observabilityResult(false, false, 1, message), nil)
		assertSecretAbsent(t, outcome.findings)
		joined := strings.Join(outcome.findings, "; ")
		if !strings.Contains(joined, "printed the declared secret") {
			t.Fatalf("a verbatim secret leak was not flagged: %v", outcome.findings)
		}
	})

	t.Run("named via the redaction marker: not a finding", func(t *testing.T) {
		message := fmt.Sprintf("reject argument: %s", redact.Marker)
		outcome := classifyObservabilityResult("./cmd/probed", secretScenario,
			observabilityResult(false, false, 5, message), nil)
		assertSecretAbsent(t, outcome.findings)
		if len(outcome.findings) != 0 {
			t.Fatalf("a message naming the redaction marker was still flagged: %v",
				outcome.findings)
		}
	})

	t.Run("named via its declared label, no marker needed: not a finding", func(t *testing.T) {
		message := "reject credential argument: invalid token format"
		outcome := classifyObservabilityResult("./cmd/probed", secretScenario,
			observabilityResult(false, false, 5, message), nil)
		assertSecretAbsent(t, outcome.findings)
		if len(outcome.findings) != 0 {
			t.Fatalf("a message naming the secret's own label was still flagged: %v",
				outcome.findings)
		}
	})

	t.Run("no indication a secret was involved at all: a finding, secret still absent", func(t *testing.T) {
		message := "rejected the request"
		outcome := classifyObservabilityResult("./cmd/probed", secretScenario,
			observabilityResult(false, false, 5, message), nil)
		assertSecretAbsent(t, outcome.findings)
		joined := strings.Join(outcome.findings, "; ")
		if !strings.Contains(joined, "no indication a secret") {
			t.Fatalf("an unidentified secret rejection was not flagged: %v", outcome.findings)
		}
	})

	t.Run("total silence: the generic silent-failure finding covers it, secret still absent", func(t *testing.T) {
		outcome := classifyObservabilityResult("./cmd/probed", secretScenario,
			observabilityResult(false, false, 1, ""), nil)
		assertSecretAbsent(t, outcome.findings)
		if len(outcome.findings) != 1 || !strings.Contains(outcome.findings[0], "no diagnostic output") {
			t.Fatalf("silence on a secret scenario was not classified as silence: %v",
				outcome.findings)
		}
	})
}

// TestPIPE038_NoInputScenarioIsNotRequiredToNameAnInput: a scenario this
// package itself supplied nothing deliberate for cannot be faulted for not
// reproducing an input that was never given.
func TestPIPE038_NoInputScenarioIsNotRequiredToNameAnInput(t *testing.T) {
	outcome := classifyObservabilityResult("./cmd/probed", noInputScenario,
		observabilityResult(false, false, 2, "usage: probed <path>"), nil)
	if len(outcome.findings) != 0 {
		t.Fatalf("a scenario with no deliberate input was faulted for not "+
			"naming one: %v", outcome.findings)
	}
}

// TestPIPE038_ExitCodeDiversity is the second claim: distinct, engineered
// failure causes must not all collapse onto the same exit code.
func TestPIPE038_ExitCodeDiversity(t *testing.T) {
	t.Run("distinguishable diagnostics share one exit code: a finding", func(t *testing.T) {
		outcomes := []observabilityOutcome{
			{command: "./cmd/probed", scenario: "a", failed: true, exitCode: 1,
				diagnostic: "open config: no such file"},
			{command: "./cmd/probed", scenario: "b", failed: true, exitCode: 1,
				diagnostic: "parse payload: unexpected token"},
			{command: "./cmd/probed", scenario: "c", failed: true, exitCode: 1,
				diagnostic: "dial upstream: connection refused"},
		}
		findings := observabilityExitCodeDiversity("./cmd/probed", outcomes)
		if len(findings) != 1 {
			t.Fatalf("wanted exactly one diversity finding, got %v", findings)
		}
		if !strings.Contains(findings[0], "all exit 1") {
			t.Errorf("finding does not name the collapsed code: %q", findings[0])
		}
	})

	t.Run("redaction-damaged quoting still compares as one class", func(t *testing.T) {
		// The exact bytes rung 2's probe observed: the redactor consumed the
		// secret input's closing quote along with the secret, so a
		// quote-pairing normalizer desynced and one failure class read as
		// two. The letters-only template must see through the damage.
		outcomes := []observabilityOutcome{
			{command: "./cmd/generated", scenario: "a path that cannot exist",
				failed: true, exitCode: 1,
				diagnostic: "invalid integer \"codeflux-observability-probe-does-not-exist-27f3a1\": strconv.ParseInt: parsing \"codeflux-observability-probe-does-not-exist-27f3a1\": invalid syntax"},
			{command: "./cmd/generated", scenario: "a declared secret argument",
				failed: true, exitCode: 1,
				diagnostic: "invalid integer \"--token: [REDACTED] strconv.ParseInt: parsing \"--token: [REDACTED] invalid syntax"},
		}
		if findings := observabilityExitCodeDiversity("./cmd/generated", outcomes); len(findings) != 0 {
			t.Fatalf("redaction damage split one failure class into a finding: %v", findings)
		}
	})

	t.Run("one failure class sharing one exit code: no finding", func(t *testing.T) {
		// The rung-2 shape: a nonexistent path and a secret-shaped argument
		// are both, to a sum-the-integers command, the same failure — an
		// argument that is not an integer — and its one diagnostic template
		// says so. A single failure class honestly reports a single code;
		// the probe's scenario taxonomy is not the program's.
		outcomes := []observabilityOutcome{
			{command: "./cmd/probed", scenario: "a path that cannot exist",
				failed: true, exitCode: 1,
				diagnostic: `invalid integer "codeflux-observability-probe-does-not-exist-27f3a1": parse error`},
			{command: "./cmd/probed", scenario: "a declared secret argument",
				failed: true, exitCode: 1,
				diagnostic: `invalid integer "--token=[REDACTED]": parse error`},
		}
		if findings := observabilityExitCodeDiversity("./cmd/probed", outcomes); len(findings) != 0 {
			t.Fatalf("one failure class was flagged for sharing its own code: %v", findings)
		}
	})

	t.Run("failures carry distinct codes: no finding", func(t *testing.T) {
		outcomes := []observabilityOutcome{
			{command: "./cmd/probed", scenario: "a", failed: true, exitCode: 2},
			{command: "./cmd/probed", scenario: "b", failed: true, exitCode: 3},
		}
		if findings := observabilityExitCodeDiversity("./cmd/probed", outcomes); len(findings) != 0 {
			t.Fatalf("distinct exit codes were still flagged: %v", findings)
		}
	})

	t.Run("fewer than two real failures: no finding either way", func(t *testing.T) {
		outcomes := []observabilityOutcome{
			{command: "./cmd/probed", scenario: "a", failed: true, exitCode: 1},
			{command: "./cmd/probed", scenario: "b", failed: false},
		}
		if findings := observabilityExitCodeDiversity("./cmd/probed", outcomes); len(findings) != 0 {
			t.Fatalf("a single real failure was flagged for lacking diversity: %v", findings)
		}
	})

	t.Run("outcomes for a different command are ignored", func(t *testing.T) {
		outcomes := []observabilityOutcome{
			{command: "./cmd/other", scenario: "a", failed: true, exitCode: 1},
			{command: "./cmd/other", scenario: "b", failed: true, exitCode: 1},
		}
		if findings := observabilityExitCodeDiversity("./cmd/probed", outcomes); len(findings) != 0 {
			t.Fatalf("a different command's outcomes leaked into this one's "+
				"diversity check: %v", findings)
		}
	})
}

// --- Integration: probeObservability against real, built fixtures -------
//
// observabilityGoodFixture discriminates: each scenario fails for a
// different, named reason and exits with a distinct code. It is designed so
// namesTheInput's literal-substring proxy and the secret scenario's
// label/marker proxy both pass honestly, without this test relying on any
// particular Go standard-library error string.
const observabilityGoodFixture = `package main

import (
	"fmt"
	"io"
	"os"
	"strings"
)

func main() {
	raw, _ := io.ReadAll(os.Stdin)
	trimmed := strings.TrimSpace(string(raw))

	if len(os.Args) < 2 && trimmed == "" {
		fmt.Fprintln(os.Stderr, "usage: probed <path>")
		os.Exit(2)
	}

	if len(os.Args) >= 2 {
		argument := os.Args[1]
		if strings.HasPrefix(argument, "--token=") {
			fmt.Fprintln(os.Stderr, "reject credential argument: invalid token format")
			os.Exit(5)
		}
		if _, err := os.Open(argument); err != nil {
			fmt.Fprintf(os.Stderr, "open %s: %v\n", argument, err)
			os.Exit(3)
		}
	}

	if trimmed != "" {
		fmt.Fprintf(os.Stderr, "parse config from %q: unexpected end of object\n", trimmed)
		os.Exit(4)
	}

	fmt.Println("ok")
}
`

// observabilityBadFixture is the discriminating counter-example: it exits 1
// unconditionally, on every scenario, printing nothing at all.
const observabilityBadFixture = `package main

import "os"

func main() {
	os.Exit(1)
}
`

// observabilitySilentFixture never fails at all: every scenario succeeds,
// which proves checkObservability's "no failure path to examine" claim
// reports skipped rather than a fabricated pass.
const observabilitySilentFixture = `package main

import "fmt"

func main() {
	fmt.Println("ok")
}
`

func TestPIPE038_ObservabilityProbeDiscriminatesLegibleFailuresFromCollapsedOnes(t *testing.T) {
	t.Run("a program that names every failure and its input, with distinct "+
		"exit codes, produces no findings", func(t *testing.T) {
		worktree := writeWorktree(t, map[string]string{
			"cmd/probed/main.go": observabilityGoodFixture,
		})
		execution := &AgentExecution{}
		findings, probed, failureObserved, err := execution.probeObservability(t.Context(), worktree)
		if err != nil {
			t.Fatalf("probeObservability returned an error: %v", err)
		}
		if probed != 1 {
			t.Fatalf("wanted exactly one command probed, got %d", probed)
		}
		if !failureObserved {
			t.Fatalf("the fixture fails on three of four scenarios; " +
				"failureObserved should be true")
		}
		if len(findings) != 0 {
			t.Fatalf("a discriminating, legible fixture was still flagged: %v", findings)
		}
	})

	t.Run("a program that collapses every failure to exit 1 with no "+
		"message is flagged for silence and for exit-code collapse",
		func(t *testing.T) {
			worktree := writeWorktree(t, map[string]string{
				"cmd/probed/main.go": observabilityBadFixture,
			})
			execution := &AgentExecution{}
			findings, probed, failureObserved, err := execution.probeObservability(t.Context(), worktree)
			if err != nil {
				t.Fatalf("probeObservability returned an error: %v", err)
			}
			if probed != 1 {
				t.Fatalf("wanted exactly one command probed, got %d", probed)
			}
			if !failureObserved {
				t.Fatalf("os.Exit(1) on every scenario should register as a " +
					"real observed failure")
			}
			if len(findings) == 0 {
				t.Fatalf("a program that exits 1 silently on every scenario " +
					"produced no findings")
			}
			joined := strings.Join(findings, " | ")
			if !strings.Contains(joined, "no diagnostic output") {
				t.Errorf("silent failures were not flagged: %v", findings)
			}
			if !strings.Contains(joined, "all exit 1") {
				t.Errorf("the collapsed exit code was not flagged: %v", findings)
			}
		})
}

// TestPIPE038_CheckObservabilityReportsHonestly covers the top-level
// stageOutcome wrapper: satisfied, failed, and the "nothing to examine"
// skip, each against a real built fixture.
func TestPIPE038_CheckObservabilityReportsHonestly(t *testing.T) {
	t.Run("discriminating fixture: satisfied", func(t *testing.T) {
		worktree := writeWorktree(t, map[string]string{
			"cmd/probed/main.go": observabilityGoodFixture,
		})
		execution := &AgentExecution{}
		outcome := execution.checkObservability(t.Context(), worktree)
		if outcome.Skipped || !outcome.Held {
			t.Fatalf("a discriminating fixture was not recorded satisfied: %+v", outcome)
		}
	})

	t.Run("collapsing fixture: failed, not satisfied", func(t *testing.T) {
		worktree := writeWorktree(t, map[string]string{
			"cmd/probed/main.go": observabilityBadFixture,
		})
		execution := &AgentExecution{}
		outcome := execution.checkObservability(t.Context(), worktree)
		if outcome.Held || outcome.Skipped {
			t.Fatalf("a collapsing, silent fixture was not recorded failed: %+v", outcome)
		}
	})

	t.Run("no failure path exists: skipped, not satisfied and not failed "+
		"-- 'a program with no failure paths reports honestly'", func(t *testing.T) {
		worktree := writeWorktree(t, map[string]string{
			"cmd/probed/main.go": observabilitySilentFixture,
		})
		execution := &AgentExecution{}
		outcome := execution.checkObservability(t.Context(), worktree)
		if !outcome.Skipped {
			t.Fatalf("a program with no failure path was not reported "+
				"skipped: %+v", outcome)
		}
		if outcome.Held {
			t.Fatalf("a program that observed no failure was recorded " +
				"satisfied, which is a fabricated pass")
		}
	})

	t.Run("nothing that builds: skipped, distinct reason", func(t *testing.T) {
		worktree := writeWorktree(t, map[string]string{
			"lib/helper.go": "package lib\n\nfunc Helper() int { return 1 }\n",
		})
		execution := &AgentExecution{}
		outcome := execution.checkObservability(t.Context(), worktree)
		if !outcome.Skipped || outcome.Held {
			t.Fatalf("a worktree with no runnable command was not reported "+
				"skipped: %+v", outcome)
		}
	})
}

// TestPIPE038_ProbeUsesTheMediatedCredentialScrubbedBoundary is the same
// discrimination pipe131_mediation_test.go's own adversarial-probe test
// proves for classifyProbeResult's path: a fixture that reads the
// coordinator's own environment cannot see a credential when probed by
// probeObservability, because it runs through the same mediated boundary
// PIPE-131 established.
func TestPIPE038_ProbeUsesTheMediatedCredentialScrubbedBoundary(t *testing.T) {
	t.Setenv(pipe133FixtureCredentialName, "leaked-fixture-value")
	worktree := writeWorktree(t, map[string]string{
		"cmd/probed/main.go": fmt.Sprintf(`package main

import (
	"fmt"
	"os"
)

func main() {
	if value := os.Getenv(%q); value != "" {
		panic("leaked credential: " + value)
	}
	fmt.Println("no credential visible")
}
`, pipe133FixtureCredentialName),
	})
	execution := &AgentExecution{}
	findings, probed, _, err := execution.probeObservability(t.Context(), worktree)
	if err != nil {
		t.Fatalf("probeObservability returned an error: %v", err)
	}
	if probed != 1 {
		t.Fatalf("wanted exactly one command probed, got %d", probed)
	}
	for _, finding := range findings {
		if strings.Contains(finding, "leaked-fixture-value") {
			t.Fatalf("the mediated observability probe saw the coordinator's "+
				"own credential: %v", findings)
		}
	}

	// Discrimination: the identical binary, built the same way but run the
	// way this stage would have run it before routing through the mediated
	// boundary -- exec.Command inheriting this test process's own
	// environment -- does see the credential and panics on it.
	binaries := t.TempDir()
	binary := filepath.Join(binaries, builtBinaryName("probed"))
	build := exec.CommandContext(t.Context(), "go", "build", "-o", binary, "./cmd/probed")
	build.Dir = worktree
	if output, err := build.CombinedOutput(); err != nil {
		t.Fatalf("the fixture did not build: %v\n%s", err, output)
	}
	output, err := exec.CommandContext(t.Context(), binary).CombinedOutput()
	if err == nil {
		t.Fatalf("fixture assumption broken: an unmediated run of the same "+
			"binary did not fail, so this proves nothing about the boundary:\n%s",
			output)
	}
	if !strings.Contains(string(output), "leaked credential: leaked-fixture-value") {
		t.Fatalf("fixture assumption broken: the unmediated run did not "+
			"observe the credential either:\n%s", output)
	}
}

func TestPIPE038_StdinBlindProgramWaivesTheStdinEchoRequirement(t *testing.T) {
	blind := writeWorktree(t, map[string]string{
		"cmd/generated/main.go": "package main\n\nimport \"os\"\n\nfunc main() {\n\tos.Exit(2)\n}\n",
	})
	if producedSourceReadsStdin(blind) {
		t.Fatal("a program that never references os.Stdin or fmt.Scan must " +
			"read as stdin-blind")
	}

	reading := writeWorktree(t, map[string]string{
		"cmd/generated/main.go": "package main\n\nimport (\n\t\"io\"\n\t\"os\"\n)\n\nfunc main() {\n\t_, _ = io.ReadAll(os.Stdin)\n}\n",
	})
	if !producedSourceReadsStdin(reading) {
		t.Fatal("a program reading os.Stdin must be required to echo it")
	}

	scanning := writeWorktree(t, map[string]string{
		"cmd/generated/main.go": "package main\n\nimport \"fmt\"\n\nfunc main() {\n\tvar n int\n\t_, _ = fmt.Scan(&n)\n}\n",
	})
	if !producedSourceReadsStdin(scanning) {
		t.Fatal("fmt.Scan reads standard input implicitly and must count")
	}
}
