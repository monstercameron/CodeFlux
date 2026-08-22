package gitwork

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"codeflux.dev/codeflux/internal/testfixtures"
)

// TestAUDIT027_AnInjectedFaultReachesTheRealWorktreeVerificationBoundary
// covers the worktree half of AUDIT-027, reconciling part of M22-036 through
// M22-050 and M22-G03.
//
// FaultPointWorktreeMissingOrCorrupt is consulted at the top of
// VerifyTaskWorktree -- the single choke-point acceptance.go, checkpoint.go,
// checkpoint_snapshot.go, diff.go, and edit.go all pass through before
// touching a worktree at all. This arms the real vocabulary against the real
// method rather than a parallel test-only stand-in.
func TestAUDIT027_AnInjectedFaultReachesTheRealWorktreeVerificationBoundary(t *testing.T) {
	service, _, _, taskID, originalBinding := createWorktreeFixture(t, 27_400)

	injector := testfixtures.NewFaultInjector()
	if err := injector.Arm(
		testfixtures.FaultWorktreeMissingOrCorrupt, 1, "audit-027 worktree boundary check",
	); err != nil {
		t.Fatal(err)
	}
	service.SetFaultInjector(testfixtures.StringPointInjector{Injector: injector})

	verification, err := service.VerifyTaskWorktree(t.Context(), taskID)
	if !errors.Is(err, testfixtures.ErrInjectedFault) {
		t.Fatalf("VerifyTaskWorktree returned %v, want the injected fault", err)
	}
	if !verification.RecoveryNeeded {
		t.Error("a faulted verification did not report recovery-needed")
	}
	if injector.Fired(testfixtures.FaultWorktreeMissingOrCorrupt) != 1 {
		t.Fatalf("the point fired %d times; the worktree boundary was not reached",
			injector.Fired(testfixtures.FaultWorktreeMissingOrCorrupt))
	}
	if injector.Remaining(testfixtures.FaultWorktreeMissingOrCorrupt) != 0 {
		t.Error("the arm was not consumed, so the boundary did not check it")
	}

	// STATE INTACT: the fault fires before any disk access, so the real
	// worktree and its durable binding must be exactly as they were. This is
	// proven by disarming and re-verifying, rather than asserted by
	// construction, so a regression that started touching disk before the
	// check would be caught here.
	service.SetFaultInjector(nil)
	clean, err := service.VerifyTaskWorktree(t.Context(), taskID)
	if err != nil {
		t.Fatalf("a clean re-verification after the fault failed: %v", err)
	}
	if !clean.PathPresent || !clean.RootMatches || !clean.BranchMatches || !clean.HeadMatches {
		t.Fatalf("re-verification after the fault reports a damaged worktree: %#v", clean)
	}
	if clean.Binding != originalBinding {
		t.Fatalf("the durable binding changed across the faulted call: got %#v, want %#v",
			clean.Binding, originalBinding)
	}
}

// TestAUDIT027_AnUnarmedWorktreeInjectorChangesNothing proves wiring the
// check into VerifyTaskWorktree costs nothing when no fault is armed.
func TestAUDIT027_AnUnarmedWorktreeInjectorChangesNothing(t *testing.T) {
	service, _, _, taskID, _ := createWorktreeFixture(t, 27_500)
	injector := testfixtures.NewFaultInjector()
	service.SetFaultInjector(testfixtures.StringPointInjector{Injector: injector})

	verification, err := service.VerifyTaskWorktree(t.Context(), taskID)
	if err != nil {
		t.Fatalf("an unarmed injector broke a real verification: %v", err)
	}
	if !verification.PathPresent || !verification.RootMatches ||
		!verification.BranchMatches || !verification.HeadMatches {
		t.Fatalf("verification = %#v", verification)
	}
}

// TestAUDIT027_ANilWorktreeInjectorIsTheProductionPath proves the default: a
// service that never calls SetFaultInjector -- every production service --
// consults nothing and behaves exactly as it did before this ticket.
func TestAUDIT027_ANilWorktreeInjectorIsTheProductionPath(t *testing.T) {
	service, _, _, taskID, _ := createWorktreeFixture(t, 27_600)
	if _, err := service.VerifyTaskWorktree(t.Context(), taskID); err != nil {
		t.Fatalf("the production path (no injector) failed: %v", err)
	}
}

// TestAUDIT027_TheWiredWorktreePointMatchesTheDeclaredVocabulary keeps the
// boundary and the fault catalogue from drifting apart, mirroring
// internal/executor's and internal/storage's equivalent checks.
func TestAUDIT027_TheWiredWorktreePointMatchesTheDeclaredVocabulary(t *testing.T) {
	declared := make(map[string]struct{})
	for _, point := range testfixtures.AllFaultPoints() {
		declared[string(point)] = struct{}{}
	}
	if _, ok := declared[FaultPointWorktreeMissingOrCorrupt]; !ok {
		t.Errorf("%q is consulted by gitwork but is not a declared fault point",
			FaultPointWorktreeMissingOrCorrupt)
	}
}

// injectingFailureRunner wraps a CommandRunner so one command matching a
// predicate fails instead of running, reusing PIPE-148m's own technique
// (checkpoint_restore_window_test.go's injectingRunner) of intercepting the
// exact command a worktree operation depends on -- the only way to land a
// fault deterministically inside a real `git reset --hard` window on this
// host, per AUDIT-027's instruction to reuse it rather than invent a second
// fake seam.
type injectingFailureRunner struct {
	inner  CommandRunner
	failOn func(arguments []string) bool
	err    error
}

func (runner *injectingFailureRunner) Run(
	ctx context.Context,
	directory string,
	executable string,
	arguments ...string,
) (CommandResult, error) {
	if runner.failOn(arguments) {
		return CommandResult{}, runner.err
	}
	return runner.inner.Run(ctx, directory, executable, arguments...)
}

// TestAUDIT027_AFailedRestoreCommandLeavesTheWorktreeUnchanged covers the
// worktree half of AUDIT-027 at the real Git command boundary RestoreCheckpoint
// depends on, reusing PIPE-148m's injecting-runner technique rather than a
// second fake seam.
//
// The fault fires on `git reset --hard` itself -- modelling a full disk or a
// killed process mid-command -- and PIPE-035's rule applies here exactly as
// it does for the SQLite and command boundaries: a reported failure alone is
// not enough. This proves post-checkpoint state neither the fault nor the
// surrounding code should have touched survives untouched, and that a
// subsequent clean restore still works.
func TestAUDIT027_AFailedRestoreCommandLeavesTheWorktreeUnchanged(t *testing.T) {
	service, taskID, binding, checkpointID := restorableCheckpointFixture(t, 27_700)

	marker := filepath.Join(binding.WorktreePath, "post-checkpoint-marker.txt")
	if err := os.WriteFile(marker, []byte("state that must survive a failed restore\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	preFaultBinding, err := service.bindings.GetWorktreeBinding(t.Context(), taskID)
	if err != nil {
		t.Fatal(err)
	}

	originalRunner := service.runner
	injectedErr := errors.New("simulated disk exhaustion during git reset --hard")
	service.runner = &injectingFailureRunner{
		inner: originalRunner,
		failOn: func(arguments []string) bool {
			return len(arguments) >= 2 && arguments[0] == "reset" && arguments[1] == "--hard"
		},
		err: injectedErr,
	}

	_, err = service.RestoreCheckpoint(t.Context(), RestoreCheckpointInput{
		TaskID: taskID, CheckpointID: checkpointID, DiscardCurrentApproved: true,
	})
	if err == nil || !strings.Contains(err.Error(), injectedErr.Error()) {
		t.Fatalf("restore returned %v, want it to report the injected command failure", err)
	}

	// STATE INTACT: nothing on disk or in the durable binding moved. The
	// marker written above is exactly the "lost prior state" PIPE-035's
	// design notes warn a merely-reported fault can still produce.
	if _, statErr := os.Stat(marker); statErr != nil {
		t.Fatalf("a failed restore command altered the worktree: marker missing: %v", statErr)
	}
	afterFaultBinding, err := service.bindings.GetWorktreeBinding(t.Context(), taskID)
	if err != nil {
		t.Fatal(err)
	}
	if afterFaultBinding != preFaultBinding {
		t.Fatalf("the durable binding changed despite the restore command failing: got %#v, want %#v",
			afterFaultBinding, preFaultBinding)
	}

	// A subsequent clean restore -- the fault removed -- still succeeds and
	// actually removes the post-checkpoint marker, proving the failed attempt
	// left the runner and the worktree in no other torn state.
	service.runner = originalRunner
	if _, err := service.RestoreCheckpoint(t.Context(), RestoreCheckpointInput{
		TaskID: taskID, CheckpointID: checkpointID, DiscardCurrentApproved: true,
	}); err != nil {
		t.Fatalf("a subsequent clean restore failed: %v", err)
	}
	if _, statErr := os.Stat(marker); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatal("the marker survived a real, unfaulted restore")
	}
}
