package executor

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"codeflux.dev/codeflux/internal/redact"
	"codeflux.dev/codeflux/internal/testfixtures"
)

// PIPE-035, the command half. FaultPointBeforeCommandStart (AUDIT-027,
// command.go) is the real production boundary this scenario arms -- the
// same point internal/executor's own AUDIT-027 test proves is reached --
// rather than a fake seam.
//
// A "failing dependency" here is a subprocess this run's own work depends
// on (a build tool, a linter, a formatter) that never gets to run at all.
// The point is positioned, in production code, after authorization and
// before the process exists (command.go's own comment: "A fault here must
// leave no process behind"), which is exactly what makes this scenario's
// not-corrupted post-condition provable rather than merely asserted: since
// nothing was ever spawned, the file a real dependency would have written
// cannot exist in any form, torn or otherwise. That is a stronger claim
// than "no error left a torn file" -- it is "nothing ever touched the
// file" -- and TestPIPE035_UnfaultedDependencyReallyWritesTheControlFile
// proves the helper genuinely would have written it, so the absence in the
// faulted case is not an artifact of a broken fixture.
//
// The AFTER-start point (FaultPointAfterCommandStart) is where a real
// torn write becomes possible -- a dependency that direct-writes to the
// worktree, killed mid-write, can legitimately leave a partial file behind,
// which is the exact corruption class this ticket's design notes warn
// against papering over. Reproducing that deterministically requires
// winning a real scheduling race between a spawned OS process reaching its
// first write and this call terminating it immediately after Start()
// returns -- inherently non-deterministic on this host, not something a
// fake seam or extra synchronization inside the test can honestly resolve
// without changing what is being proven. That corruption class is instead
// proven, deterministically, with controlled data against
// EvaluateFaultInjection in internal/pipeline/pipe035_fault_injection_
// test.go (TestPIPE035_AReportedFaultThatLeavesStateTornFailsAndIsNamed):
// a scenario with Reported true and StateIntact false must fail and must
// name what was corrupted. Recorded here, plainly, rather than left
// implicit: this file covers the before-start scenario against the real
// boundary; the after-start corruption case is covered against controlled
// data, not a live race.

const (
	pipe035HelperModeEnv = "CODEFLUX_PIPE035_HELPER_MODE"
	pipe035OutputPathEnv = "CODEFLUX_PIPE035_OUTPUT_FILE"
)

// TestPIPE035Helper is re-executed as a subprocess by the scenarios below.
// Left at its default (no PIPE-035 mode env var), it does nothing and
// passes immediately, the same convention TestCommandProcessTreeHelper
// uses elsewhere in this package.
func TestPIPE035Helper(t *testing.T) {
	if os.Getenv(pipe035HelperModeEnv) != "write-file" {
		return
	}
	path := os.Getenv(pipe035OutputPathEnv)
	if path == "" {
		os.Exit(1)
	}
	if err := os.WriteFile(path, []byte("dependency-output"), 0o600); err != nil {
		os.Exit(1)
	}
}

// TestPIPE035_UnfaultedDependencyReallyWritesTheControlFile is not a fault
// scenario; it is the control that makes the faulted scenario's absence
// assertion meaningful. Without it, "the file does not exist" could mean
// either "the boundary correctly prevented the dependency from running" or
// "the helper never worked in the first place", and only one of those is
// evidence for anything.
func TestPIPE035_UnfaultedDependencyReallyWritesTheControlFile(t *testing.T) {
	worktree := t.TempDir()
	outputPath := filepath.Join(worktree, "pipe035-control-output.txt")
	request := pipe035ToolRequest(t, worktree, 20*time.Second)
	classification := pipe035GrantedClassification(t, request)

	result, err := ExecuteAuthorizedTool(context.Background(), AuthorizedToolRequest{
		Request: request, Classification: classification, WorktreePath: worktree,
		Redactor: pipe035Redactor(t),
		Environment: map[string]string{
			pipe035HelperModeEnv: "write-file", pipe035OutputPathEnv: outputPath,
		},
		AllowedEnvironment: []string{pipe035HelperModeEnv, pipe035OutputPathEnv},
	})
	if err != nil {
		t.Fatalf("the unfaulted control run failed: %v", err)
	}
	if result.State != "succeeded" {
		t.Fatalf("control run state = %q, want succeeded", result.State)
	}
	if _, statErr := os.Stat(outputPath); statErr != nil {
		t.Fatalf("the control run's own dependency never wrote its file: %v", statErr)
	}
}

// TestPIPE035_FailingDependencyFaultReportsWithoutCorruption arms the real
// FaultPointBeforeCommandStart boundary and proves both halves of PIPE-035's
// gate: the fault is REPORTED on the real call path, and the file the
// dependency would have written NEVER EXISTS -- not torn, not partial,
// absent -- because the boundary fires before the process that would have
// written it exists at all.
func TestPIPE035_FailingDependencyFaultReportsWithoutCorruption(t *testing.T) {
	worktree := t.TempDir()
	outputPath := filepath.Join(worktree, "pipe035-faulted-output.txt")
	request := pipe035ToolRequest(t, worktree, 20*time.Second)
	classification := pipe035GrantedClassification(t, request)

	injector := testfixtures.NewFaultInjector()
	if err := injector.Arm(testfixtures.FaultWorkerDuringCommand, 1,
		"pipe035 failing-dependency probe"); err != nil {
		t.Fatal(err)
	}

	result, err := ExecuteAuthorizedTool(context.Background(), AuthorizedToolRequest{
		Request: request, Classification: classification, WorktreePath: worktree,
		Redactor: pipe035Redactor(t),
		Environment: map[string]string{
			pipe035HelperModeEnv: "write-file", pipe035OutputPathEnv: outputPath,
		},
		AllowedEnvironment: []string{pipe035HelperModeEnv, pipe035OutputPathEnv},
		Faults:             testfixtures.StringPointInjector{Injector: injector},
	})

	// REPORTED: the real production call path returned the injected fault,
	// with a zero-value result rather than a false success.
	if !errors.Is(err, testfixtures.ErrInjectedFault) {
		t.Fatalf("ExecuteAuthorizedTool returned %v, want the injected fault", err)
	}
	if result.State != "" {
		t.Fatalf("faulted result = %#v, want a zero-value result alongside the error", result)
	}
	if injector.Fired(testfixtures.FaultWorkerDuringCommand) != 1 {
		t.Fatalf("the fault point fired %d times; the real boundary was not reached",
			injector.Fired(testfixtures.FaultWorkerDuringCommand))
	}
	if injector.Remaining(testfixtures.FaultWorkerDuringCommand) != 0 {
		t.Error("the arm was not consumed, so the boundary did not check it")
	}

	// NOT CORRUPTED: no torn file, because no file at all. The control test
	// above proves this helper genuinely writes the file when it runs, so
	// its absence here is evidence the dependency process never started,
	// not evidence the fixture is broken.
	if _, statErr := os.Stat(outputPath); !os.IsNotExist(statErr) {
		t.Fatalf("CORRUPTION: the dependency's output file exists (stat err = %v) "+
			"even though ExecuteAuthorizedTool reported the dependency never "+
			"started", statErr)
	}
}

// TestPIPE035_TheWiredExecutorPointsThisStageUsesMatchTheDeclaredVocabulary
// mirrors AUDIT-027's own guard: the point this stage's evidence arms must
// still be one the declared vocabulary and the real boundary agree on.
func TestPIPE035_TheWiredExecutorPointsThisStageUsesMatchTheDeclaredVocabulary(t *testing.T) {
	declared := make(map[string]struct{})
	for _, point := range testfixtures.AllFaultPoints() {
		declared[string(point)] = struct{}{}
	}
	if _, ok := declared[FaultPointBeforeCommandStart]; !ok {
		t.Errorf("%q is consulted by this stage's evidence but is not a "+
			"declared fault point", FaultPointBeforeCommandStart)
	}
}

// pipe035ToolRequest builds a real command-execution request self-exec'd
// against this test binary, self-contained to this file rather than
// sharing command_test.go's commandToolRequest so this stage's evidence
// cannot collide with a concurrent lane editing that shared fixture file.
func pipe035ToolRequest(t *testing.T, worktree string, timeout time.Duration) ToolRequest {
	t.Helper()
	request := fixtureToolRequest(t, ToolRunCommand)
	request.WorkingDirectory = worktree
	request.Timeout = timeout
	request.ClaimedAuthority = AuthorityPrivileged
	request.ExpectedSideEffects = []SideEffect{EffectSubprocess}
	request.PurposeUntrusted = "pipe035 fault-injection fixture"
	request.Arguments = []ToolArgument{
		{Name: "executable", Value: os.Args[0]},
		{Name: "argument", Value: "-test.run=^TestPIPE035Helper$"},
	}
	request.IdempotencyKey += "-pipe035"
	return request
}

func pipe035GrantedClassification(t *testing.T, request ToolRequest) AuthorityClassification {
	t.Helper()
	pattern := actionPattern(request)
	policy := PermissionPolicy{
		TaskID: request.TaskID, WorktreePath: request.WorkingDirectory, TaskActive: true,
		Grants: []PermissionGrant{{
			ID: "pipe035-grant-fixture", Pattern: pattern, Mode: GrantAllowOnce,
			GrantedBy: "user", Reason: "pipe035 fault-injection fixture",
		}},
	}
	classification, err := ClassifyAuthority(request, policy)
	if err != nil {
		t.Fatal(err)
	}
	if classification.Outcome != OutcomeTaskScoped {
		t.Fatalf("classification = %#v", classification)
	}
	return classification
}

func pipe035Redactor(t *testing.T) *redact.Pipeline {
	t.Helper()
	pipeline, err := redact.NewPipeline(nil, redact.Limits{
		MaximumInputBytes: 4096, MaximumOutputBytes: 1024,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pipeline.Close)
	return pipeline
}
