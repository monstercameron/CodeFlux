package coordinator

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"codeflux.dev/codeflux/internal/acceptance"
	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/gitwork"
	"codeflux.dev/codeflux/internal/storage"
	"codeflux.dev/codeflux/internal/transport"
)

// TestAUDIT009f4_RejectionPreservesThePatchBytes drives rejection through the
// real ReviewMutationService.RejectChange (which calls
// AcceptanceRepairService.RejectAndPreserve, acceptance_repair.go) over the
// AUDIT-009f1 harness's real SQLite task/review and real Git worktree.
//
// It proves the AUDIT-009f4 preservation claim by reading the preserved
// patch's actual bytes off disk -- not merely checking that a path string
// came back -- and confirming they contain the rejected change. A rejection
// that discarded the work would leave PatchPath empty or the file missing;
// RejectAndPreserve refuses to resolve the review at all unless the patch
// export actually produced a file (acceptance_repair.go: "review patch could
// not be preserved").
func TestAUDIT009f4_RejectionPreservesThePatchBytes(t *testing.T) {
	fixture := newAuditReviewFixture(t)
	ctx := t.Context()
	task, review := fixture.task, fixture.review
	repositories := fixture.engine.repositories

	checkpointID, err := domain.NewCheckpointID()
	if err != nil {
		t.Fatal(err)
	}
	checkpointRow, err := fixture.mutations.worktrees.CreateCheckpoint(ctx, gitwork.CreateCheckpointInput{
		ID: checkpointID, TaskID: task.ID, EventSequence: task.Revision, IdempotencyKey: "audit-009f4-reject-checkpoint",
	})
	if err != nil {
		t.Fatal(err)
	}
	if checkpointRow.WorktreeDiffHash != review.DiffIdentity {
		t.Fatalf("preservation checkpoint diff = %s, want the reviewed diff %s", checkpointRow.WorktreeDiffHash, review.DiffIdentity)
	}

	result, err := fixture.mutations.RejectChange(ctx, transport.ReviewRejectCommand{
		TaskID: task.ID, ReviewID: review.ID, ReviewRevision: review.Revision,
		ReportID: review.ReportID, DiffIdentity: review.DiffIdentity,
		Reason: "The approach needs a redesign.", IdempotencyKey: "audit-009f4-reject",
		CheckpointID: checkpointID,
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.PatchPath == "" {
		t.Fatalf("rejection result carries no preserved patch path: %#v", result)
	}

	rejectedTask, err := repositories.GetTask(ctx, task.ID)
	if err != nil {
		t.Fatal(err)
	}
	if rejectedTask.State != domain.TaskStateCancelled {
		t.Fatalf("durable task state after rejection = %s", rejectedTask.State)
	}

	patchBytes, err := os.ReadFile(result.PatchPath)
	if err != nil {
		t.Fatalf("preserved patch %s did not survive on disk: %v", result.PatchPath, err)
	}
	if len(patchBytes) == 0 {
		t.Fatal("preserved patch file is empty")
	}
	if !bytes.Contains(patchBytes, []byte("auditreview2/main.go")) {
		t.Fatalf("preserved patch does not contain the rejected change:\n%s", patchBytes)
	}

	episode, err := repositories.GetEpisodeByTask(ctx, task.ID)
	if err != nil {
		t.Fatal(err)
	}
	if episode.Status != domain.EpisodeStatusClosed || episode.Outcome == nil || *episode.Outcome != domain.EpisodeOutcomeRejected {
		t.Fatalf("durable episode after rejection = %#v", episode)
	}
}

// TestAUDIT009f4_RollbackJournalsRestoreIntentBeforeSuccessAndRecoversFromASimulatedCrash
// drives a repair and its rollback through the PRODUCTION repair service
// (AcceptanceRepairService.RollbackRepair) over real SQLite and a real Git
// worktree, and proves the AUDIT-009f4 restore-before-success claim in two
// parts:
//
//  1. Ordering: the repository's own persist-intent-then-outcome discipline
//     (AGENTS.md; DONE-011) is exercised directly -- PrepareAcceptanceRepairRollback
//     journals the restore intent, and the test proves the worktree has NOT
//     yet moved at that point (still observably dirty), before the real
//     restore ever runs.
//  2. Crash recovery: a process that journaled the intent and then died
//     before calling git leaves exactly that same durable, unresolved intent
//     row. Resuming with the identical intent (PrepareAcceptanceRepairRollback
//     is idempotent by ID+key) performs the restore and only then journals
//     the outcome, converging to a consistent, git-verified restored state
//     rather than a duplicate or ambiguous one.
func TestAUDIT009f4_RollbackJournalsRestoreIntentBeforeSuccessAndRecoversFromASimulatedCrash(t *testing.T) {
	fixture := newAuditReviewFixture(t)
	ctx := t.Context()
	task, review := fixture.task, fixture.review
	repositories := fixture.engine.repositories

	checkpointID, err := domain.NewCheckpointID()
	if err != nil {
		t.Fatal(err)
	}
	messageID, err := domain.NewMessageID()
	if err != nil {
		t.Fatal(err)
	}

	repairResult, err := fixture.mutations.RequestRepair(ctx, transport.ReviewRepairCommand{
		TaskID: task.ID, ReviewID: review.ID, ReviewRevision: review.Revision,
		ReportID: review.ReportID, DiffIdentity: review.DiffIdentity,
		Feedback:       "Repair now, roll it back in a moment.",
		Targets:        []acceptance.RepairTarget{{Kind: acceptance.RepairTargetHunk, ID: "hunk-1"}},
		CheckpointID:   checkpointID,
		MessageID:      messageID,
		IdempotencyKey: "audit-009f4-repair",
	})
	if err != nil {
		t.Fatal(err)
	}
	if repairResult.Task.State != domain.TaskStateRunning {
		t.Fatalf("repair result = %#v", repairResult)
	}
	preRepairCheckpoint, err := repositories.GetCheckpoint(ctx, checkpointID)
	if err != nil {
		t.Fatal(err)
	}

	binding, err := repositories.GetWorktreeBinding(ctx, task.ID)
	if err != nil {
		t.Fatal(err)
	}
	trackedFile := filepath.Join(binding.WorktreePath, "cmd", "auditreview2", "main.go")
	original, err := os.ReadFile(trackedFile)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(
		trackedFile, append(append([]byte{}, original...), []byte("\n// post-repair drift\n")...), 0o644,
	); err != nil {
		t.Fatal(err)
	}
	dirtyDiff, err := fixture.mutations.worktrees.ComputeDiffIdentity(ctx, task.ID)
	if err != nil {
		t.Fatal(err)
	}
	if dirtyDiff == preRepairCheckpoint.WorktreeDiffHash {
		t.Fatal("test setup did not actually dirty the worktree away from the pre-repair checkpoint")
	}

	repairRequestID := acceptance.RepairRequestID(reviewDigest("repair", task.ID.String(), "audit-009f4-repair"))
	intentInput := storage.PrepareRepairRollback{
		ID:                         acceptance.RollbackIntentID(reviewDigest("rollback", task.ID.String(), "audit-009f4-rollback")),
		RepairRequestID:            repairRequestID,
		TaskID:                     task.ID,
		TargetCheckpointID:         checkpointID,
		ExpectedRepairDiffIdentity: review.DiffIdentity,
		Reason:                     domain.RollbackReasonUserRequested,
		RequestedBy:                "authenticated-local-user",
		IdempotencyKey:             "audit-009f4-rollback",
	}

	// Phase 1 simulates the crash boundary: journal the restore intent and
	// stop, exactly like a process that dies before it ever calls git.
	intent, err := repositories.PrepareAcceptanceRepairRollback(ctx, intentInput)
	if err != nil {
		t.Fatal(err)
	}
	if intent.ID != intentInput.ID {
		t.Fatalf("journaled rollback intent = %#v", intent)
	}
	stillDirty, err := fixture.mutations.worktrees.ComputeDiffIdentity(ctx, task.ID)
	if err != nil {
		t.Fatal(err)
	}
	if stillDirty != dirtyDiff {
		t.Fatalf("worktree moved before the restore ran: got %s, want the still-dirty %s", stillDirty, dirtyDiff)
	}

	// Phase 2 is the recovery: driving the SAME intent through the real
	// repair service after the simulated crash. PrepareAcceptanceRepairRollback
	// is idempotent by ID+key, so this resumes the one durable intent rather
	// than journaling a second one, then performs the restore and only then
	// journals the outcome.
	outcome, err := fixture.mutations.repairs.RollbackRepair(ctx, RollbackReviewRepairInput{Intent: intentInput})
	if err != nil {
		t.Fatal(err)
	}
	if outcome.Outcome != storage.RepairRollbackRestored || outcome.ObservedDiffIdentity != preRepairCheckpoint.WorktreeDiffHash {
		t.Fatalf("rollback outcome = %#v, want restored to %s", outcome, preRepairCheckpoint.WorktreeDiffHash)
	}

	restoredDiff, err := fixture.mutations.worktrees.ComputeDiffIdentity(ctx, task.ID)
	if err != nil {
		t.Fatal(err)
	}
	if restoredDiff != preRepairCheckpoint.WorktreeDiffHash {
		t.Fatalf("worktree diff after rollback = %s, want the pre-repair checkpoint diff %s", restoredDiff, preRepairCheckpoint.WorktreeDiffHash)
	}
	restoredContent, err := os.ReadFile(trackedFile)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(restoredContent, []byte("post-repair drift")) {
		t.Fatal("post-repair drift survived the rollback restore")
	}
}
