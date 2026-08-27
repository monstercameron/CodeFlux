package gitwork

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/storage"
)

const checkpointReferencePrefix = "refs/codeflux/checkpoints/"

// CheckpointRepository is the durable recovery-checkpoint boundary.
type CheckpointRepository interface {
	CreateCheckpoint(context.Context, storage.CreateCheckpoint) (storage.Checkpoint, error)
	GetCheckpoint(context.Context, domain.CheckpointID) (storage.Checkpoint, error)
}

// CreateCheckpointInput binds a checkpoint to the current task event boundary.
type CreateCheckpointInput struct {
	ID             domain.CheckpointID
	TaskID         domain.TaskID
	RunID          *domain.RunID
	EventSequence  uint64
	IdempotencyKey string
}

// RestoreCheckpointInput is explicit authority to discard post-checkpoint
// worktree changes when requested.
type RestoreCheckpointInput struct {
	TaskID                 domain.TaskID
	CheckpointID           domain.CheckpointID
	DiscardCurrentApproved bool
}

// SetCheckpointRepository binds durable checkpoint persistence.
func (service *Service) SetCheckpointRepository(repository CheckpointRepository) {
	service.checkpoints = repository
}

// CreateCheckpoint preserves current task changes through an isolated Git
// index, pins a private recovery ref without moving HEAD or cleaning/staging
// the worktree, and persists the exact diff identity.
func (service *Service) CreateCheckpoint(
	ctx context.Context,
	input CreateCheckpointInput,
) (storage.Checkpoint, error) {
	if service.checkpoints == nil {
		return storage.Checkpoint{}, errors.New("checkpoint repository is required")
	}
	if input.ID.IsZero() || input.TaskID.IsZero() {
		return storage.Checkpoint{}, errors.New("checkpoint and task IDs are required")
	}
	if strings.TrimSpace(input.IdempotencyKey) == "" || len(input.IdempotencyKey) > 255 {
		return storage.Checkpoint{}, errors.New("checkpoint idempotency key is invalid")
	}
	if existing, err := service.checkpoints.GetCheckpoint(ctx, input.ID); err == nil {
		if existing.TaskID != input.TaskID ||
			existing.IdempotencyKey != input.IdempotencyKey {
			return storage.Checkpoint{}, storage.ErrConflict
		}
		return existing, nil
	} else if !errors.Is(err, storage.ErrNotFound) {
		return storage.Checkpoint{}, err
	}

	snapshot, err := service.CaptureCheckpointWorktreeState(
		ctx,
		input.TaskID,
		input.ID,
	)
	if err != nil {
		return storage.Checkpoint{}, err
	}
	checkpoint, err := service.checkpoints.CreateCheckpoint(
		ctx,
		storage.CreateCheckpoint{
			ID: input.ID, TaskID: input.TaskID, RunID: input.RunID,
			State:              domain.CheckpointStateReady,
			RepositoryRevision: snapshot.PreservedRevision,
			WorktreeDiffHash:   snapshot.DiffSHA256,
			EventSequence:      input.EventSequence, IdempotencyKey: input.IdempotencyKey,
			// The preserved pin travels to the row, so patch preservation
			// can export from a plain checkpoint too -- the acceptance flow
			// creates exactly these, and PreserveCheckpointPatch demanding a
			// loop-versioned row refused every one of them (AUDIT-009f4).
			PreservedRevision: snapshot.PreservedRevision,
			PreservedRef:      snapshot.PreservedRef,
		},
	)
	if err != nil {
		cleanupContext, cancel := context.WithTimeout(
			context.Background(),
			10*time.Second,
		)
		defer cancel()
		_ = service.RemoveCheckpointWorktreePreservation(
			cleanupContext,
			input.TaskID,
			input.ID,
			snapshot.PreservedRef,
			snapshot.PreservedRevision,
		)
		return storage.Checkpoint{}, err
	}
	return checkpoint, nil
}

// RestoreCheckpoint verifies the private ref and explicit discard authority
// before moving only the task branch back to a recorded checkpoint.
func (service *Service) RestoreCheckpoint(
	ctx context.Context,
	input RestoreCheckpointInput,
) (storage.WorktreeBinding, error) {
	if service.checkpoints == nil {
		return storage.WorktreeBinding{}, errors.New("checkpoint repository is required")
	}
	checkpoint, err := service.checkpoints.GetCheckpoint(ctx, input.CheckpointID)
	if err != nil {
		return storage.WorktreeBinding{}, err
	}
	if checkpoint.TaskID != input.TaskID ||
		checkpoint.State != domain.CheckpointStateReady {
		return storage.WorktreeBinding{}, errors.New("checkpoint is not a ready checkpoint for this task")
	}
	verification, err := service.VerifyTaskWorktree(ctx, input.TaskID)
	if err != nil {
		return storage.WorktreeBinding{}, err
	}
	if verification.Dirty && !input.DiscardCurrentApproved {
		return storage.WorktreeBinding{}, ErrApprovalRequired
	}
	binding := verification.Binding
	reference := checkpointReferencePrefix + input.CheckpointID.String()
	pinned, err := service.gitText(ctx, binding.WorktreePath, "rev-parse", "--verify", reference)
	if err != nil || pinned != checkpoint.RepositoryRevision {
		return storage.WorktreeBinding{}, errors.New("checkpoint revision is not pinned to its durable record")
	}
	if _, err := service.runner.Run(
		ctx,
		binding.WorktreePath,
		"git",
		"reset",
		"--hard",
		checkpoint.RepositoryRevision,
	); err != nil {
		return storage.WorktreeBinding{}, fmt.Errorf("restore checkpoint revision: %w", err)
	}
	// THE STATE THAT EXISTED WAS DIRTY CONTENT ON THE CAPTURE-TIME HEAD, and
	// the restore must reproduce that state, not a committed cousin of it.
	// The preserved commit is a fresh object capture minted from an isolated
	// index; leaving HEAD on it changes the binding's head revision, and the
	// diff identity deliberately binds the head -- so a "restored" worktree
	// could never reproduce the checkpoint's own recorded diff hash, and the
	// acceptance-rollback outcome trigger refused every successful restore
	// (AUDIT-009f4: observed != pre-repair checkpoint, byte-different head).
	// A soft reset to the preserved commit's parent -- exactly the head the
	// capture ran under -- keeps the restored bytes and returns the branch,
	// so the restored worktree IS the captured state: same head, same
	// content, same identity.
	if _, err := service.runner.Run(
		ctx,
		binding.WorktreePath,
		"git",
		"reset",
		"--soft",
		checkpoint.RepositoryRevision+"^",
	); err != nil {
		return storage.WorktreeBinding{}, fmt.Errorf("return the restored branch to the capture-time head: %w", err)
	}
	// PIPE-148m. THE SET IS CAPTURED AFTER THE RESET, NOT BEFORE IT.
	//
	// It used to be listed before `git reset --hard` and consumed afterwards,
	// which left a window: a file created between the two survived the restore
	// and leaked across the rollback, because it was not in the set the loop
	// was working from. The binding gates concurrent writers so the window is
	// narrow, but narrow is not closed, and the failure is silent -- a restored
	// worktree that quietly is not the checkpoint.
	//
	// Capturing afterwards is strictly more correct rather than merely
	// differently timed: `git reset --hard` does not create untracked files and
	// does not remove them, so the after-set is the before-set plus exactly
	// whatever arrived in the window. Nothing legitimate is lost by moving it.
	untracked, err := service.untrackedPaths(ctx, binding.WorktreePath)
	if err != nil {
		return storage.WorktreeBinding{}, err
	}
	for _, untrackedPath := range untracked {
		resolved, resolveErr := ResolveTaskPath(binding, untrackedPath)
		if resolveErr != nil {
			return storage.WorktreeBinding{}, resolveErr
		}
		if removeErr := removeRestoredPath(resolved.Absolute); removeErr != nil {
			return storage.WorktreeBinding{}, removeErr
		}
		removeEmptyParents(binding.WorktreePath, filepath.Dir(resolved.Absolute))
	}
	restoredHead, err := service.gitText(
		ctx, binding.WorktreePath, "rev-parse", "HEAD")
	if err != nil {
		return storage.WorktreeBinding{}, fmt.Errorf("read the restored head: %w", err)
	}
	if restoredHead == binding.HeadRevision {
		return binding, nil
	}
	return service.bindings.AdvanceWorktreeBinding(
		ctx,
		storage.AdvanceWorktreeBinding{
			TaskID: input.TaskID, ExpectedRevision: binding.Revision,
			ExpectedHead: binding.HeadRevision,
			HeadRevision: restoredHead,
		},
	)
}

func (service *Service) untrackedPaths(
	ctx context.Context,
	worktreePath string,
) ([]string, error) {
	result, err := service.runner.Run(
		ctx,
		worktreePath,
		"git",
		"ls-files",
		"--others",
		"--exclude-standard",
		"-z",
	)
	if err != nil {
		return nil, fmt.Errorf("list post-checkpoint files: %w", err)
	}
	return splitNULPaths(result.Stdout), nil
}

func removeEmptyParents(root, directory string) {
	for pathWithin(root, directory) && directory != root {
		if err := os.Remove(directory); err != nil {
			return
		}
		directory = filepath.Dir(directory)
	}
}

// removeRestoredPath deletes one post-checkpoint file, naming the path when it
// cannot (PIPE-148m).
//
// THE CASE THIS EXISTS FOR is a path git listed as an untracked FILE that is a
// DIRECTORY by the time the restore reaches it. os.Remove refuses a non-empty
// directory, the error is neither nil nor ErrNotExist, and the whole restore
// aborted on it with a message that named the syscall and not the path -- so
// the operator learned that a restore failed and not which file to look at.
//
// A directory is removed with its contents. That is the same authority the
// caller already exercises over the file it believed was there: git reported
// the path as post-checkpoint state, so it is post-checkpoint state whatever
// shape it has taken, and leaving it behind would silently produce a worktree
// that is not the checkpoint. What must NOT happen is the wrong thing
// silently, which is why the failure below names the path.
func removeRestoredPath(absolute string) error {
	removeErr := os.Remove(absolute)
	if removeErr == nil || errors.Is(removeErr, os.ErrNotExist) {
		return nil
	}
	information, statErr := os.Stat(absolute)
	if statErr == nil && information.IsDir() {
		if directoryErr := os.RemoveAll(absolute); directoryErr != nil {
			return fmt.Errorf(
				"remove post-checkpoint path %q: it was recorded as a file and is now a "+
					"directory, and its contents could not be removed: %w",
				absolute, directoryErr)
		}
		return nil
	}
	return fmt.Errorf("remove post-checkpoint file %q: %w", absolute, removeErr)
}
