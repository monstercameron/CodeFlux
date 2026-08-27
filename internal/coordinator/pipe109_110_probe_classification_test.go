package coordinator

import (
	"errors"
	"os/exec"
	"strings"
	"testing"
)

// --- PIPE-109 / PIPE-110: classifyProbeResult reads the exit code ---
//
// Before this pair, probeOneCommand's switch branched only on whether the
// mediated call itself errored, whether it timed out, whether "panic:"
// appeared in the output, and whether the output was empty on a zero exit.
// A real nonzero exit with no timeout and no panic text matched none of
// those cases and produced NO finding at all -- a program that refused a
// hostile input silently was reported exactly like one that ran it cleanly.
// Separately, a zero exit with no output was ALWAYS flagged, even for a
// hostile case (blank stdin, in particular) whose correct answer is to
// produce nothing.
//
// classifyProbeResult is the pure classification the fix extracted from
// probeOneCommand's switch. It takes an already-computed
// verificationCommandResult and error -- the same seam
// runMediatedVerificationCommand already returns -- so every cell below is
// a genuine unit test: nothing here builds, starts, or shells out to a real
// program. The full cross-product this file covers is {exit 0, exit
// nonzero, timeout} x {empty output, output, "panic:" output, diagnostic
// output}; every cell asserts exactly one classification, and grouping by
// exit-status proves each of the three exit-code outcomes is reachable and
// none of them collide.
func classifyResult(err error, succeeded, timedOut bool, exitCode int, combined string) []string {
	return classifyResultAgainst(hostileRun{name: "a hostile case"},
		err, succeeded, timedOut, exitCode, combined)
}

func classifyResultAgainst(
	hostile hostileRun, err error, succeeded, timedOut bool, exitCode int, combined string,
) []string {
	// true: these cases exercise the classification rules themselves against a
	// program that did read the channel its hostile run supplied, which is the
	// case the grammar findings are written about (PIPE-163c).
	return classifyProbeResult("./cmd/probed", hostile, verificationCommandResult{
		Combined: combined, Succeeded: succeeded, TimedOut: timedOut, ExitCode: exitCode,
	}, err, true)
}

// TestPIPE109110_ClassifyProbeResult is the full cross-product table.
func TestPIPE109110_ClassifyProbeResult(t *testing.T) {
	type expectation struct {
		wantFinding  bool
		wantContains []string // every one of these must appear in the (single) finding
	}
	cases := []struct {
		name      string
		hostile   hostileRun
		succeeded bool
		timedOut  bool
		exitCode  int
		combined  string
		expectation
	}{
		// --- exit 0 ---
		{
			name:      "exit 0, empty output: correct silence, no finding (PIPE-110)",
			succeeded: true, timedOut: false, exitCode: 0, combined: "",
			expectation: expectation{wantFinding: false},
		},
		{
			name:      "exit 0, benign non-empty output: no finding",
			succeeded: true, timedOut: false, exitCode: 0,
			combined:    "processed 3 records\n",
			expectation: expectation{wantFinding: false},
		},
		{
			name: "exit 0, output that collides with the reserved grammar: still a finding",
			hostile: hostileRun{name: "a hostile case",
				forbiddenLinePrefixes: []string{"LEAKED"}},
			succeeded: true, timedOut: false, exitCode: 0,
			combined: "LEAKED line\n",
			expectation: expectation{wantFinding: true,
				wantContains: []string{"injected an output record beginning"}},
		},
		{
			name:      "exit 0, output containing panic text: panicked, not silence",
			succeeded: true, timedOut: false, exitCode: 0,
			combined:    "panic: recovered late\n",
			expectation: expectation{wantFinding: true, wantContains: []string{"panicked"}},
		},

		// --- exit nonzero ---
		{
			name:      "exit nonzero, empty output: silent refusal, names the silence (PIPE-109)",
			succeeded: false, timedOut: false, exitCode: 1, combined: "",
			expectation: expectation{wantFinding: true,
				wantContains: []string{"exited 1", "no diagnostic output"}},
		},
		{
			name:      "exit nonzero (different code), empty output: exit code is reported",
			succeeded: false, timedOut: false, exitCode: 7, combined: "   \n",
			expectation: expectation{wantFinding: true,
				wantContains: []string{"exited 7", "no diagnostic output"}},
		},
		{
			name:      "exit nonzero with a diagnostic: legible refusal, not a defect (PIPE-109)",
			succeeded: false, timedOut: false, exitCode: 2,
			combined:    "error: input value exceeded the configured limit\n",
			expectation: expectation{wantFinding: false},
		},
		{
			name:      "exit nonzero with panic text: panicked wins over the exit-code branch",
			succeeded: false, timedOut: false, exitCode: 2,
			combined:    "panic: index out of range\n",
			expectation: expectation{wantFinding: true, wantContains: []string{"panicked"}},
		},

		// --- timeout ---
		{
			name:      "timeout with a would-be-failing exit code: still a timeout",
			succeeded: false, timedOut: true, exitCode: -1, combined: "",
			expectation: expectation{wantFinding: true, wantContains: []string{"did not terminate"}},
		},
		{
			name:      "timeout with a would-be-succeeding exit code: still a timeout, not silence",
			succeeded: true, timedOut: true, exitCode: 0, combined: "",
			expectation: expectation{wantFinding: true, wantContains: []string{"did not terminate"}},
		},
		{
			name:      "timeout with output present: still a timeout, not the grammar or panic path",
			succeeded: false, timedOut: true, exitCode: -1, combined: "partial line...",
			expectation: expectation{wantFinding: true, wantContains: []string{"did not terminate"}},
		},
		{
			name:      "timeout with panic text present: timeout still wins",
			succeeded: false, timedOut: true, exitCode: -1, combined: "panic: mid write\n",
			expectation: expectation{wantFinding: true, wantContains: []string{"did not terminate"}},
		},
	}

	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			hostile := testCase.hostile
			if hostile.name == "" {
				hostile = hostileRun{name: "a hostile case"}
			}
			findings := classifyResultAgainst(hostile, nil, testCase.succeeded,
				testCase.timedOut, testCase.exitCode, testCase.combined)
			if !testCase.wantFinding {
				if len(findings) != 0 {
					t.Fatalf("wanted no finding, got %v", findings)
				}
				return
			}
			if len(findings) != 1 {
				t.Fatalf("wanted exactly one finding, got %d: %v",
					len(findings), findings)
			}
			for _, want := range testCase.wantContains {
				if !strings.Contains(findings[0], want) {
					t.Errorf("finding %q does not contain %q", findings[0], want)
				}
			}
		})
	}
}

// TestPIPE110_ExitZeroSilenceIsNotAFinding is the named case PIPE-110 states
// directly: a program that correctly emits nothing and exits 0 produces no
// finding, so the probe does not fail work for doing what was asked.
func TestPIPE110_ExitZeroSilenceIsNotAFinding(t *testing.T) {
	findings := classifyResult(nil, true, false, 0, "")
	if len(findings) != 0 {
		t.Fatalf("a correct, silent, zero-exit program was reported as a "+
			"finding: %v", findings)
	}
}

// TestPIPE109_SilentNonzeroExitIsNamedAsAFinding is the named case PIPE-109
// states directly: a program that exits nonzero silently does produce a
// finding, and the finding names the silence (not just "failed").
func TestPIPE109_SilentNonzeroExitIsNamedAsAFinding(t *testing.T) {
	findings := classifyResult(nil, false, false, 3, "")
	if len(findings) != 1 {
		t.Fatalf("wanted exactly one finding for a silent nonzero exit, got %v",
			findings)
	}
	if !strings.Contains(findings[0], "no diagnostic output") {
		t.Errorf("the finding does not name the silence: %q", findings[0])
	}
	if !strings.Contains(findings[0], "exited 3") {
		t.Errorf("the finding does not name the exit code: %q", findings[0])
	}
}

// TestPIPE109_NonzeroExitWithDiagnosticIsALegibleRefusalNotADefect is the
// named case PIPE-109 states directly: a nonzero exit with a diagnostic
// message is a legible refusal and must not be reported as a finding.
func TestPIPE109_NonzeroExitWithDiagnosticIsALegibleRefusalNotADefect(t *testing.T) {
	findings := classifyResult(nil, false, false, 1,
		"refusing: the requested record does not exist\n")
	if len(findings) != 0 {
		t.Fatalf("a nonzero exit with a diagnostic was reported as a "+
			"defect, not treated as a legible refusal: %v", findings)
	}
}

// TestPIPE109_TimeoutStaysATimeoutRegardlessOfExitCode is the named case
// PIPE-109 states directly: a timeout is classified as a timeout no matter
// what the (would-be) exit code says.
func TestPIPE109_TimeoutStaysATimeoutRegardlessOfExitCode(t *testing.T) {
	for _, succeeded := range []bool{true, false} {
		findings := classifyResult(nil, succeeded, true, 0, "")
		if len(findings) != 1 || !strings.Contains(findings[0], "did not terminate") {
			t.Fatalf("succeeded=%v: timeout was not classified as a timeout: %v",
				succeeded, findings)
		}
	}
}

// TestPIPE109110_CouldNotStartAndCouldNotRunAreUnaffected pins the two
// error-carrying cases classifyProbeResult already handled before this
// ticket pair, so the exit-code read added above did not shadow or reorder
// them.
func TestPIPE109110_CouldNotStartAndCouldNotRunAreUnaffected(t *testing.T) {
	startErr := &exec.Error{Name: "was-never-built", Err: exec.ErrNotFound}
	findings := classifyResult(startErr, false, false, 0, "")
	if len(findings) != 1 || !strings.Contains(findings[0], "could not be started") {
		t.Fatalf("a start failure was not classified as could-not-start: %v", findings)
	}

	genericErr := errors.New("mediated command was not authorized")
	findings = classifyResult(genericErr, false, false, 0, "")
	if len(findings) != 1 || !strings.Contains(findings[0], "could not be run") {
		t.Fatalf("a generic mediation error was not classified as could-not-run: %v", findings)
	}
}
