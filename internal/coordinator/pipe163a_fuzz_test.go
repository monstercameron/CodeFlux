package coordinator

import (
	"context"
	"strings"
	"testing"
	"time"
)

// PIPE-163a, stage 12 (atom-fuzz). These pin checkFuzzingWithRunner's
// applicability rule and the strength of the claim it makes when it holds.
// The fuzzer itself is never started here: every fixture either has no target
// to run or is handed a runner that records the call, so the stage's decision
// is what is under test rather than Go's fuzzing engine.

// refusingFuzzRunner fails the test if the stage tries to fuzz anything.
func refusingFuzzRunner(t *testing.T) verificationStageRunner {
	t.Helper()
	return func(
		_ context.Context, _, _ string, arguments []string, _ time.Duration,
	) (string, bool, bool, error) {
		t.Errorf("the stage started the fuzzer for a program with nothing to "+
			"fuzz: %v", arguments)
		return "", true, false, nil
	}
}

// TestPIPE163a_AFunctionThatOnlyReportsFailureIsNotADecodingBoundary is the
// classifier defect the rung 6/7 ascent churned on (PIPE-151x).
//
// The second signal is documented as "it takes a string or []byte and returns
// an error alongside its value, which is the shape of turn this input into a
// value, or say why not". The implementation asked only whether a parameter
// was raw and whether an error came back, so every func(string) error in the
// program counted: writing a file, sending a line, validating a flag. Rung
// 159 was handed seven of those and told to write a fuzz target for each,
// with nothing in any of them to decode — the demand cannot be met by any
// target anybody could write, which is what makes it a loop rather than a
// nuisance.
func TestPIPE163a_AFunctionThatOnlyReportsFailureIsNotADecodingBoundary(t *testing.T) {
	worktree := testedNamesFixture(t, map[string]string{
		"go.mod": "module codeflux.test/fuzz163a\n\ngo 1.26.0\n",
		"main.go": `package main

import (
	"fmt"
	"os"
)

// SaveReport writes total to the named file. It decodes nothing.
func SaveReport(path string, total int) error {
	return os.WriteFile(path, []byte(fmt.Sprint(total)), 0o600)
}

// Announce prints label. It decodes nothing.
func Announce(label string) error {
	_, err := fmt.Println(label)
	return err
}

func main() {}
`,
	})

	boundaries, err := decodingBoundaries(worktree)
	if err != nil {
		t.Fatalf("enumerating boundaries: %v", err)
	}
	if len(boundaries) != 0 {
		t.Errorf("a function that reports failure but produces no value from "+
			"its input is not a decoding boundary, got %v", boundaries)
	}

	outcome := checkFuzzingWithRunner(t.Context(), worktree, refusingFuzzRunner(t))
	if !outcome.Skipped {
		t.Fatalf("with nothing decoded there is nothing for fuzzing to "+
			"examine, so this must skip rather than demand a target: %+v",
			outcome)
	}
	if outcome.Evidence["skip_authority"] != "mechanically-established-empty-population" {
		t.Errorf("the skip must carry the typed empty-population authority the "+
			"evidence bundle accepts, got %+v", outcome.Evidence)
	}
}

// TestPIPE163a_AValueProducingDecoderIsStillADecodingBoundary is the control
// that keeps the narrowing from becoming a hole.
//
// The three signals that remain are the ones with something behind them: a
// decoding verb in the name, a value produced from raw input alongside the
// error, and a call into a real decoder. A boundary of any of those shapes
// with nothing fuzzing it is still the gap this gate exists to name.
func TestPIPE163a_AValueProducingDecoderIsStillADecodingBoundary(t *testing.T) {
	worktree := testedNamesFixture(t, map[string]string{
		"go.mod": "module codeflux.test/fuzz163a\n\ngo 1.26.0\n",
		"main.go": `package main

import (
	"errors"
	"strconv"
)

// Interpret turns raw into a count, or says why it could not.
func Interpret(raw string) (int, error) {
	if raw == "" {
		return 0, errors.New("empty")
	}
	return strconv.Atoi(raw)
}

func main() {}
`,
	})

	boundaries, err := decodingBoundaries(worktree)
	if err != nil {
		t.Fatalf("enumerating boundaries: %v", err)
	}
	if len(boundaries) != 1 || boundaries[0] != "Interpret" {
		t.Fatalf("a value-producing decoder was dropped: %v", boundaries)
	}

	outcome := checkFuzzingWithRunner(t.Context(), worktree, refusingFuzzRunner(t))
	if outcome.Held || outcome.Skipped {
		t.Fatalf("a decoding boundary with no fuzz target is the gap this "+
			"gate exists to name: %+v", outcome)
	}
	if !strings.Contains(outcome.Detail, "Interpret") {
		t.Errorf("the failure does not name the unfuzzed boundary: %q",
			outcome.Detail)
	}
}

// TestPIPE163a_AWrittenFuzzTargetIsRunEvenWithNoClassifiedBoundary keeps the
// narrowed classifier from throwing away evidence the run already produced.
//
// The empty-boundary skip returned before the targets were considered, so a
// program whose fuzz target exercises something the signature heuristic does
// not recognise had its fuzzer skipped rather than run. Narrowing the
// classifier makes that case more common, and the answer is to run what the
// run wrote: the classifier decides whether a MISSING target is a gap, not
// whether an existing one is worth executing.
func TestPIPE163a_AWrittenFuzzTargetIsRunEvenWithNoClassifiedBoundary(t *testing.T) {
	worktree := testedNamesFixture(t, map[string]string{
		"go.mod": "module codeflux.test/fuzz163a\n\ngo 1.26.0\n",
		"main.go": `package main

import "errors"

// reviewLine turns the argument vector into a review line.
func reviewLine(args []string) (string, error) {
	if len(args) < 1 {
		return "", errors.New("missing required name argument")
	}
	return "review: " + args[0], nil
}

func main() {}
`,
		"main_test.go": `package main

import "testing"

func FuzzReviewLine(f *testing.F) {
	f.Add("world")
	f.Fuzz(func(t *testing.T, arg string) { _, _ = reviewLine([]string{arg}) })
}
`,
	})

	boundaries, err := decodingBoundaries(worktree)
	if err != nil {
		t.Fatalf("enumerating boundaries: %v", err)
	}
	if len(boundaries) != 0 {
		t.Fatalf("the fixture is meant to have no classified boundary: %v",
			boundaries)
	}

	ran := 0
	runner := func(
		_ context.Context, _, _ string, _ []string, _ time.Duration,
	) (string, bool, bool, error) {
		ran++
		return "ok\n", true, false, nil
	}
	outcome := checkFuzzingWithRunner(t.Context(), worktree, runner)
	if ran != 1 {
		t.Fatalf("a target the run wrote was not run: %d invocation(s)", ran)
	}
	if !outcome.Held {
		t.Fatalf("a target that ran clean holds the gate: %+v", outcome)
	}
}

// TestPIPE163a_HoldingDoesNotClaimEveryBoundaryIsCovered is the strength of
// the passing claim.
//
// One target satisfies the gate, deliberately, and nothing in the stage maps
// a target onto the boundaries it exercises. The held detail nonetheless read
// "N fuzz target(s) covering M decoding boundary(ies)", so a run with one
// target and seven boundaries recorded that all seven were fuzzed. That is
// the retained evidence for §10 assurance, and a coverage claim nothing
// measured is worth less than an honest count.
func TestPIPE163a_HoldingDoesNotClaimEveryBoundaryIsCovered(t *testing.T) {
	worktree := testedNamesFixture(t, map[string]string{
		"go.mod": "module codeflux.test/fuzz163a\n\ngo 1.26.0\n",
		"main.go": `package main

import "strconv"

// ParseCount turns raw into a count.
func ParseCount(raw string) (int, error) { return strconv.Atoi(raw) }

// ParseLabel turns raw into a label.
func ParseLabel(raw string) (string, error) { return raw, nil }

func main() {}
`,
		"main_test.go": `package main

import "testing"

func FuzzParseCount(f *testing.F) {
	f.Add("1")
	f.Fuzz(func(t *testing.T, raw string) { _, _ = ParseCount(raw) })
}
`,
	})

	ran := 0
	runner := func(
		_ context.Context, _, _ string, _ []string, _ time.Duration,
	) (string, bool, bool, error) {
		ran++
		return "ok\n", true, false, nil
	}
	outcome := checkFuzzingWithRunner(t.Context(), worktree, runner)
	if !outcome.Held {
		t.Fatalf("one target that ran without a finding holds this gate: %+v",
			outcome)
	}
	if ran != 1 {
		t.Fatalf("the stage ran the fuzzer %d time(s) for one target", ran)
	}
	if strings.Contains(outcome.Detail, "covering") {
		t.Errorf("the stage never maps a target onto a boundary, so it must "+
			"not report the boundaries as covered: %q", outcome.Detail)
	}
	if outcome.Evidence["boundary_fuzz_coverage"] == nil {
		t.Errorf("holding with more boundaries than targets must record that "+
			"the mapping was not measured: %+v", outcome.Evidence)
	}
}
