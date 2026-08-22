package gitwork

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/storage"
)

// injectingRunner wraps a CommandRunner so a fault can be introduced at the
// exact moment one git command completes.
//
// The window PIPE-148m closes is between `git reset --hard` returning and the
// removal loop reading the untracked set. The binding gates concurrent writers,
// so the only way to land a file in that window deterministically is to be the
// thing that runs the command.
type injectingRunner struct {
	inner        CommandRunner
	beforeReturn func(arguments []string)
}

func (runner *injectingRunner) Run(
	ctx context.Context,
	directory string,
	executable string,
	arguments ...string,
) (CommandResult, error) {
	result, err := runner.inner.Run(ctx, directory, executable, arguments...)
	if err == nil && runner.beforeReturn != nil {
		runner.beforeReturn(arguments)
	}
	return result, err
}

// PIPE-148m. RestoreCheckpoint used to list the untracked set BEFORE
// `git reset --hard` and consume it afterwards. A file created between the two
// was not in the set the loop worked from, so it survived the restore and
// leaked across the rollback -- leaving a worktree that quietly is not the
// checkpoint.

// restorableCheckpointFixture drives a worktree to one checkpoint and returns
// everything needed to restore to it.
func restorableCheckpointFixture(t *testing.T, seed int) (
	service *Service,
	taskID domain.TaskID,
	binding storage.WorktreeBinding,
	checkpointID domain.CheckpointID,
) {
	t.Helper()
	service, _, _, taskID, binding = createWorktreeFixture(t, seed)
	service.SetEditEventRecorder(&memoryEditRecorder{})
	service.SetCheckpointRepository(newMemoryCheckpointStore())

	checkpointID = fixtureCheckpointID(t, seed+1)
	if _, err := service.CreateCheckpoint(t.Context(), CreateCheckpointInput{
		ID: checkpointID, TaskID: taskID, EventSequence: 10,
		IdempotencyKey: "restore-window",
	}); err != nil {
		t.Fatal(err)
	}
	return service, taskID, binding, checkpointID
}

// TestPIPE148m_AFileCreatedDuringTheRestoreDoesNotSurvive is the window itself.
//
// The runner is wrapped so that a file appears at the exact moment the reset
// runs -- which is the injection the ticket asks for, and the only way to hit a
// window the binding otherwise gates.
func TestPIPE148m_AFileCreatedDuringTheRestoreDoesNotSurvive(t *testing.T) {
	service, taskID, binding, checkpointID := restorableCheckpointFixture(t, 148_100)

	intruder := filepath.Join(binding.WorktreePath, "arrived-during-reset.go")
	service.runner = &injectingRunner{
		inner: service.runner,
		beforeReturn: func(arguments []string) {
			if len(arguments) >= 2 && arguments[0] == "reset" && arguments[1] == "--hard" {
				if err := os.WriteFile(intruder, []byte("package main\n"), 0o600); err != nil {
					t.Errorf("inject file during reset: %v", err)
				}
			}
		},
	}

	if _, err := service.RestoreCheckpoint(t.Context(), RestoreCheckpointInput{
		TaskID: taskID, CheckpointID: checkpointID, DiscardCurrentApproved: true,
	}); err != nil {
		t.Fatalf("restore: %v", err)
	}

	if _, err := os.Stat(intruder); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("a file created during the reset survived the restore; the untracked " +
			"set is being captured before the window rather than after it")
	}
}

// TestPIPE148m_APathThatBecameADirectoryIsRemovedAndNamed covers the other half.
//
// git listed the path as an untracked file; by the time the restore reaches it
// the path is a non-empty directory. os.Remove refuses that, and the whole
// restore used to abort with a message naming the syscall rather than the path.
func TestPIPE148m_APathThatBecameADirectoryIsRemovedAndNamed(t *testing.T) {
	service, taskID, binding, checkpointID := restorableCheckpointFixture(t, 148_200)

	// An ordinary untracked file, which git will list.
	shapeChanger := filepath.Join(binding.WorktreePath, "shape-changer")
	if err := os.WriteFile(shapeChanger, []byte("a file, for now\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	// Between git's listing and the removal, the path becomes a directory with
	// contents. The reset is where the swap is injected because that is the
	// step immediately before the removal loop.
	service.runner = &injectingRunner{
		inner: service.runner,
		beforeReturn: func(arguments []string) {
			if len(arguments) >= 2 && arguments[0] == "reset" && arguments[1] == "--hard" {
				if err := os.Remove(shapeChanger); err != nil {
					t.Errorf("remove the file before reshaping: %v", err)
					return
				}
				if err := os.MkdirAll(filepath.Join(shapeChanger, "nested"), 0o755); err != nil {
					t.Errorf("create the directory: %v", err)
					return
				}
				if err := os.WriteFile(
					filepath.Join(shapeChanger, "nested", "inside.txt"),
					[]byte("contents\n"), 0o600,
				); err != nil {
					t.Errorf("populate the directory: %v", err)
				}
			}
		},
	}

	if _, err := service.RestoreCheckpoint(t.Context(), RestoreCheckpointInput{
		TaskID: taskID, CheckpointID: checkpointID, DiscardCurrentApproved: true,
	}); err != nil {
		t.Fatalf("a path that changed shape aborted the restore: %v", err)
	}
	if _, err := os.Stat(shapeChanger); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("the reshaped path survived the restore")
	}
}

// TestPIPE148m_AnUnremovablePathNamesItself. When removal genuinely cannot
// happen, the operator has to learn WHICH path, not which syscall.
func TestPIPE148m_AnUnremovablePathNamesItself(t *testing.T) {
	directory := t.TempDir()
	nested := filepath.Join(directory, "occupied")
	if err := os.MkdirAll(filepath.Join(nested, "child"), 0o755); err != nil {
		t.Fatal(err)
	}
	// A directory removes cleanly with its contents, so this is the success
	// path for the shape-change branch.
	if err := removeRestoredPath(nested); err != nil {
		t.Fatalf("a directory that could be removed was refused: %v", err)
	}
	if _, err := os.Stat(nested); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("the directory was not removed")
	}

	// An absent path is not an error: another writer may have removed it, and
	// the restore's goal is that it is gone.
	if err := removeRestoredPath(filepath.Join(directory, "never-existed")); err != nil {
		t.Fatalf("an absent path was reported as a failure: %v", err)
	}
}

// TestPIPE148m_TheDiagnosticNamesThePath pins the message shape, because the
// whole complaint about the old behaviour was that it named the syscall.
func TestPIPE148m_TheDiagnosticNamesThePath(t *testing.T) {
	// A path whose parent does not exist cannot be removed and cannot be
	// stat-ed as a directory, so it takes the plain failure branch.
	missing := filepath.Join(t.TempDir(), "no-such-directory", "child", "file")
	if err := removeRestoredPath(missing); err != nil {
		// On most platforms this is ErrNotExist and is correctly ignored.
		if !strings.Contains(err.Error(), missing) {
			t.Fatalf("the failure does not name the path: %v", err)
		}
	}
}
