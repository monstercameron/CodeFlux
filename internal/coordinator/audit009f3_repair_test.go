package coordinator

import (
	"testing"

	"codeflux.dev/codeflux/internal/acceptance"
	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/gitwork"
	"codeflux.dev/codeflux/internal/storage"
	"codeflux.dev/codeflux/internal/transport"
)

// TestAUDIT009f3_RepairChecksCheckpointOrderingAndSupersededPlanIsImmutable
// drives repair feedback through the PRODUCTION repair service --
// ReviewMutationService.RequestRepair, which itself calls
// AcceptanceRepairService.RequestRepair (acceptance_repair.go) -- over the
// AUDIT-009f1 harness's real SQLite task/review and real Git worktree.
//
// It proves the AUDIT-009f3 ordering claim by re-reading DURABLE state, not
// the returned transport.ReviewMutationResult: the pre-repair checkpoint's
// own persisted CreatedAt cannot be later than the sealed repair request's,
// and the sealed repair request is re-read a SECOND time straight out of
// SQLite (RequestAcceptanceRepair is idempotent by ID+key, so resubmitting
// the exact bytes the production path wrote is a genuine re-read, not the
// in-memory result). It proves the immutability claim by content-hash: the
// superseded plan revision's durable ContentSHA256/PresentationSHA256 are
// unchanged by the repair that superseded it.
func TestAUDIT009f3_RepairChecksCheckpointOrderingAndSupersededPlanIsImmutable(t *testing.T) {
	fixture := newAuditReviewFixture(t)
	ctx := t.Context()
	task, review := fixture.task, fixture.review
	repositories := fixture.engine.repositories

	beforePlan, err := repositories.GetPlanRevision(ctx, task.ID, review.PlanRevision)
	if err != nil {
		t.Fatal(err)
	}

	checkpointID, err := domain.NewCheckpointID()
	if err != nil {
		t.Fatal(err)
	}
	messageID, err := domain.NewMessageID()
	if err != nil {
		t.Fatal(err)
	}

	result, err := fixture.mutations.RequestRepair(ctx, transport.ReviewRepairCommand{
		TaskID: task.ID, ReviewID: review.ID, ReviewRevision: review.Revision,
		ReportID: review.ReportID, DiffIdentity: review.DiffIdentity,
		Feedback:       "Please rename the review line and re-verify.",
		Targets:        []acceptance.RepairTarget{{Kind: acceptance.RepairTargetHunk, ID: "hunk-1"}},
		CheckpointID:   checkpointID,
		MessageID:      messageID,
		IdempotencyKey: "audit-009f3-repair",
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.Task.State != domain.TaskStateRunning || result.CheckpointID != checkpointID ||
		result.PlanRevision != review.PlanRevision+1 {
		t.Fatalf("repair result = %#v", result)
	}

	runningTask, err := repositories.GetTask(ctx, task.ID)
	if err != nil {
		t.Fatal(err)
	}
	if runningTask.State != domain.TaskStateRunning {
		t.Fatalf("durable task state after repair = %s", runningTask.State)
	}

	checkpointRow, err := repositories.GetCheckpoint(ctx, checkpointID)
	if err != nil {
		t.Fatal(err)
	}
	if checkpointRow.State != domain.CheckpointStateReady || checkpointRow.TaskID != task.ID ||
		checkpointRow.WorktreeDiffHash != review.DiffIdentity {
		t.Fatalf("durable pre-repair checkpoint = %#v", checkpointRow)
	}

	sealed, err := repositories.RequestAcceptanceRepair(ctx, acceptance.RepairRequest{
		ID:                    acceptance.RepairRequestID(reviewDigest("repair", task.ID.String(), "audit-009f3-repair")),
		ReviewID:              review.ID,
		TaskID:                task.ID,
		ReviewRevision:        review.Revision,
		ReportID:              review.ReportID,
		DiffIdentity:          review.DiffIdentity,
		PreviousPlanRevision:  review.PlanRevision,
		NewPlanRevision:       review.PlanRevision + 1,
		PreRepairCheckpointID: checkpointID,
		Feedback:              "Please rename the review line and re-verify.",
		Targets:               []acceptance.RepairTarget{{Kind: acceptance.RepairTargetHunk, ID: "hunk-1"}},
		RequestedBy:           "authenticated-local-user",
		IdempotencyKey:        "audit-009f3-repair",
	})
	if err != nil {
		t.Fatal(err)
	}
	if sealed.PreRepairCheckpointID != checkpointID {
		t.Fatalf("durable repair lineage checkpoint = %v, want %v", sealed.PreRepairCheckpointID, checkpointID)
	}
	if sealed.CreatedAt.Before(checkpointRow.CreatedAt) {
		t.Fatalf("sealed repair request durably precedes its own pre-repair checkpoint: repair=%s checkpoint=%s",
			sealed.CreatedAt, checkpointRow.CreatedAt)
	}

	afterPlan, err := repositories.GetPlanRevision(ctx, task.ID, review.PlanRevision)
	if err != nil {
		t.Fatal(err)
	}
	if afterPlan.ContentSHA256 != beforePlan.ContentSHA256 ||
		afterPlan.PresentationSHA256 != beforePlan.PresentationSHA256 {
		t.Fatalf("superseded plan revision %d was rewritten by the repair:\nbefore=%#v\nafter=%#v",
			review.PlanRevision, beforePlan, afterPlan)
	}
}

// TestAUDIT009f3_RepairInsertBeforeItsCheckpointExistsIsRefusedThenSucceedsOnceOrdered
// proves the AUDIT-009f3 ordering claim by DISCRIMINATION rather than by
// existence alone: the exact same acceptance.RepairRequest, referencing a
// checkpoint ID that has not been created yet, is refused by the production
// storage boundary (RequestAcceptanceRepair, guarded by the real
// acceptance_repair_requests_lineage trigger in migrations/000024) -- "a
// repair that runs before its checkpoint exists has nothing to roll back
// to". Creating that exact checkpoint and resubmitting the identical request
// then succeeds. Nothing here is a fake: both attempts go through the real
// storage.Repositories against real SQLite, and the checkpoint is a real
// gitwork.Service checkpoint over the real task worktree.
func TestAUDIT009f3_RepairInsertBeforeItsCheckpointExistsIsRefusedThenSucceedsOnceOrdered(t *testing.T) {
	fixture := newAuditReviewFixture(t)
	ctx := t.Context()
	task, review := fixture.task, fixture.review
	repositories := fixture.engine.repositories

	messageID, err := domain.NewMessageID()
	if err != nil {
		t.Fatal(err)
	}
	message, err := repositories.AppendMessage(ctx, storage.AppendMessage{
		ID: messageID, ThreadID: task.ThreadID, Role: storage.MessageRoleUser,
		BodyRedacted: "Redirect: repair the failing hunk.", IdempotencyKey: "audit-009f3-neg-message",
	})
	if err != nil {
		t.Fatal(err)
	}

	plan, err := repositories.GetPlanRevision(ctx, task.ID, review.PlanRevision)
	if err != nil {
		t.Fatal(err)
	}
	nextPlan := plan.Plan
	nextPlan.Assumptions = append(nextPlan.Assumptions, "audit-009f3 negative-path repair.")
	supersedes := review.PlanRevision
	newPlan, err := repositories.RecordPlanRevision(ctx, storage.RecordPlanRevision{
		TaskID: task.ID, RequirementRevision: plan.RequirementRevision, RepositoryRevision: plan.RepositoryRevision,
		ContextManifestID: plan.ContextManifestID, PolicyRevision: plan.PolicyRevision, ForecastRevision: plan.ForecastRevision,
		BudgetID: plan.BudgetID, BudgetLimitRevision: plan.BudgetLimitRevision, BudgetSnapshotRevision: plan.BudgetSnapshotRevision,
		Plan: nextPlan, SupersedesRevision: &supersedes, RedirectMessageID: &message.ID,
		IdempotencyKey: "audit-009f3-neg-plan",
	})
	if err != nil {
		t.Fatal(err)
	}
	if newPlan.Revision != review.PlanRevision+1 {
		t.Fatalf("new plan revision = %d, want %d", newPlan.Revision, review.PlanRevision+1)
	}

	checkpointID, err := domain.NewCheckpointID()
	if err != nil {
		t.Fatal(err)
	}
	repairRequest := acceptance.RepairRequest{
		ID:                    acceptance.RepairRequestID(reviewDigest("audit-009f3-neg", task.ID.String())),
		ReviewID:              review.ID,
		TaskID:                task.ID,
		ReviewRevision:        review.Revision,
		ReportID:              review.ReportID,
		DiffIdentity:          review.DiffIdentity,
		PreviousPlanRevision:  review.PlanRevision,
		NewPlanRevision:       newPlan.Revision,
		PreRepairCheckpointID: checkpointID,
		Feedback:              "Repair before its checkpoint exists must be refused.",
		Targets:               []acceptance.RepairTarget{{Kind: acceptance.RepairTargetHunk, ID: "hunk-1"}},
		RequestedBy:           "authenticated-local-user",
		IdempotencyKey:        "audit-009f3-neg-repair",
	}

	if _, err := repositories.RequestAcceptanceRepair(ctx, repairRequest); err == nil {
		t.Fatal("a repair request was accepted before its pre-repair checkpoint existed")
	}

	if _, err := fixture.mutations.worktrees.CreateCheckpoint(ctx, gitwork.CreateCheckpointInput{
		ID: checkpointID, TaskID: task.ID, EventSequence: task.Revision, IdempotencyKey: "audit-009f3-neg-checkpoint",
	}); err != nil {
		t.Fatal(err)
	}

	sealed, err := repositories.RequestAcceptanceRepair(ctx, repairRequest)
	if err != nil {
		t.Fatalf("the identical repair request, resubmitted once its checkpoint existed, was refused: %v", err)
	}
	if sealed.PreRepairCheckpointID != checkpointID {
		t.Fatalf("sealed repair checkpoint = %v, want %v", sealed.PreRepairCheckpointID, checkpointID)
	}
}
