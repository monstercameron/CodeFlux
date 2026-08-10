package coordinator

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

func fuzzReplayFixture(t *testing.T) string {
	t.Helper()
	return writeWorktree(t, map[string]string{
		"parser/parser.go": `package parser

func Parse(input string) error { return nil }
`,
		"parser/parser_test.go": `package parser

import "testing"

func FuzzParse(f *testing.F) {
	f.Add("seed")
	f.Fuzz(func(t *testing.T, input string) { _ = Parse(input) })
}
`,
	})
}

func TestLAD076_NonReproducibleFuzzExitGetsOneIsolatedReplay(t *testing.T) {
	worktree := fuzzReplayFixture(t)
	var calls [][]string
	runner := func(_ context.Context, _, _ string, arguments []string, _ time.Duration) (string, bool, bool, error) {
		calls = append(calls, append([]string(nil), arguments...))
		if len(calls) == 1 {
			return "fuzz: elapsed: 0s, gathering baseline coverage: 0/1 completed\nFAIL\n", false, false, nil
		}
		return "PASS\n", true, false, nil
	}
	outcome := checkFuzzingWithRunner(t.Context(), worktree, runner)
	if !outcome.Held {
		t.Fatalf("isolated replay passed but gate failed: %s", outcome.Detail)
	}
	if len(calls) != 2 || !strings.Contains(strings.Join(calls[0], " "), "-parallel=4") ||
		!strings.Contains(strings.Join(calls[1], " "), "-parallel=1") {
		t.Fatalf("want bounded first run and one isolated replay, got %v", calls)
	}
	if outcome.Evidence["fuzz_retries"] != 1 ||
		outcome.Evidence["fuzz_transient_failures"] != 1 {
		t.Fatalf("replay evidence = %#v", outcome.Evidence)
	}
}

func TestLAD076_ReproducibleFuzzFindingStillFails(t *testing.T) {
	worktree := fuzzReplayFixture(t)
	var calls int
	runner := func(_ context.Context, _, _ string, _ []string, _ time.Duration) (string, bool, bool, error) {
		calls++
		return "fuzz: elapsed: 0s, gathering baseline coverage: 0/1 completed\n--- FAIL: FuzzParse (0.01s)\nparser_test.go:9: property failed\nFAIL\n", false, false, nil
	}
	outcome := checkFuzzingWithRunner(t.Context(), worktree, runner)
	if outcome.Held || calls != 2 {
		t.Fatalf("stable finding held=%t calls=%d detail=%s", outcome.Held, calls, outcome.Detail)
	}
	if !strings.Contains(outcome.Detail, "property failed") ||
		strings.HasSuffix(outcome.Detail, "gathering baseline coverage: 0/1 completed") {
		t.Fatalf("useful replay diagnostic was discarded: %s", outcome.Detail)
	}
}

func TestLAD076_RefusalIsNotRetriedAsAProgramFinding(t *testing.T) {
	worktree := fuzzReplayFixture(t)
	var calls int
	runner := func(_ context.Context, _, _ string, _ []string, _ time.Duration) (string, bool, bool, error) {
		calls++
		return "build failed\n", false, false, nil
	}
	outcome := checkFuzzingWithRunner(t.Context(), worktree, runner)
	if outcome.Held || calls != 1 || !strings.Contains(outcome.Detail, "could not be run") {
		t.Fatalf("refusal held=%t calls=%d detail=%s", outcome.Held, calls, outcome.Detail)
	}
}

func TestLAD076_ReplayRunnerErrorRemainsAFailure(t *testing.T) {
	worktree := fuzzReplayFixture(t)
	var calls int
	runner := func(_ context.Context, _, _ string, _ []string, _ time.Duration) (string, bool, bool, error) {
		calls++
		if calls == 1 {
			return "FAIL\n", false, false, nil
		}
		return "", false, false, errors.New("runner unavailable")
	}
	outcome := checkFuzzingWithRunner(t.Context(), worktree, runner)
	if outcome.Held || !strings.Contains(outcome.Detail, "runner unavailable") {
		t.Fatalf("replay error was hidden: %#v", outcome)
	}
}

func TestLAD076_OnlyAReproducibleFindingIsSentBackToTheModel(t *testing.T) {
	finding := stageOutcome{Evidence: map[string]any{
		"fuzz_result": "reproducible-finding",
	}}
	if !fuzzOutcomeNeedsModelRepair(finding) {
		t.Fatal("a stable fuzz finding would reach only the final gate again")
	}
	for _, result := range []string{"execution-refusal", "runner-error", "timeout"} {
		outcome := stageOutcome{Evidence: map[string]any{"fuzz_result": result}}
		if fuzzOutcomeNeedsModelRepair(outcome) {
			t.Errorf("%s was blamed on generated code", result)
		}
	}
	instruction := reproducibleFuzzFailureInstruction("panic: makeslice", "")
	for _, required := range []string{
		"ordinary suite", "production root cause", "testdata/fuzz",
		"do not make the gate pass by deleting", "panic: makeslice",
	} {
		if !strings.Contains(instruction, required) {
			t.Errorf("repair instruction omits %q:\n%s", required, instruction)
		}
	}
}

func TestLAD076_CanonicalNumericFuzzOracleIsNotBlamedOnProduction(t *testing.T) {
	worktree := writeWorktree(t, map[string]string{
		"main.go": `package main
import "strconv"
func parseN(input string) (uint64, error) { return strconv.ParseUint(input, 10, 64) }
`,
		"main_test.go": `package main
import (
    "strconv"
    "testing"
)
func FuzzParseN(f *testing.F) {
    f.Fuzz(func(t *testing.T, input string) {
        got, err := parseN(input)
        if err != nil { return }
        if strconv.FormatUint(got, 10) != input { t.Fatal("not canonical") }
    })
}
`,
	})
	detail := `fuzzing found a failing input in FuzzParseN: parseN("00") = 0 without an error`
	reason := unsupportedFuzzOracleReason(worktree,
		"compute the nth Fibonacci number where n is the first integer argument", detail)
	if reason == "" {
		t.Fatal("unsupported canonical numeric spelling was treated as task intent")
	}
	if proactive := unsupportedFuzzOracleReason(worktree,
		"compute the nth Fibonacci number where n is the first integer argument", ""); proactive == "" {
		t.Fatal("unsupported oracle was not found before fuzz execution")
	}
	instruction := reproducibleFuzzFailureInstruction(detail, reason)
	for _, wanted := range []string{
		"test-oracle debt", "not an established production root cause",
		"Keep the fuzz target", "Do not change production",
	} {
		if !strings.Contains(instruction, wanted) {
			t.Fatalf("oracle repair omitted %q: %s", wanted, instruction)
		}
	}
	if authorized := unsupportedFuzzOracleReason(worktree,
		"accept only canonical decimal with no leading zeros", detail); authorized != "" {
		t.Fatalf("explicit canonical requirement was overridden: %s", authorized)
	}
}

func TestLAD076_FailureSummaryKeepsPanicAndGeneratedSource(t *testing.T) {
	transcript := "fuzz: elapsed: 0s, gathering baseline coverage\n" +
		"--- FAIL: FuzzParse (0.01s)\n" +
		"panic: runtime error: makeslice: cap out of range\n" +
		"C:/Program Files/Go/src/testing/fuzz.go:341 +0x25c\n" +
		"C:/work/internal/parser/parser.go:27 +0x2a4\n" +
		"FAIL\n"
	summary := fuzzFailureSummary(transcript)
	if !strings.Contains(summary, "makeslice") ||
		!strings.Contains(summary, "internal/parser/parser.go:27") ||
		strings.Contains(summary, "gathering baseline") {
		t.Fatalf("summary discarded the root cause: %s", summary)
	}
}

func TestLAD076_TargetCreationDoesNotConsumeFindingRepair(t *testing.T) {
	if got := decideFuzzRefinement([]string{"Parse"}, 0, 0); got != fuzzRefinementCreateTarget {
		t.Fatalf("missing target decision = %v", got)
	}
	// Both target-creation asks are spent, but a target now exists. The old
	// shared counter returned none here and deferred the first real finding to
	// the post-loop hard gate.
	if got := decideFuzzRefinement(nil, fuzzRoundBackstop, 0); got != fuzzRefinementRunTarget {
		t.Fatalf("created target could not be executed: decision = %v", got)
	}
	if got := decideFuzzRefinement(nil, fuzzRoundBackstop, fuzzRoundBackstop); got != fuzzRefinementNone {
		t.Fatalf("repair backstop was not bounded: decision = %v", got)
	}
}
