package coordinator

import (
	"context"
	"testing"

	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/fingerprint"
	"codeflux.dev/codeflux/internal/storage"
	"codeflux.dev/codeflux/internal/transport"
)

func TestAUDIT009c2_PlanBuildAndRevisionAreImmutableAndMessageBound(t *testing.T) {
	fixture := newApprovalFixture(t, false)
	repositories := fixture.application.repos
	messageID, _ := domain.NewMessageID()
	original, err := repositories.AppendMessage(t.Context(), storage.AppendMessage{
		ID: messageID, ThreadID: fixture.threadID, Role: storage.MessageRoleUser,
		BodyRedacted:   "Add internal/widget/widget.go with deterministic scheduling.",
		IdempotencyKey: "audit-009c2-requirement",
	})
	if err != nil {
		t.Fatal(err)
	}
	lifecycle := fixture.application.TaskLifecycleApplication()
	created, err := lifecycle.CreateTaskFromRequirement(t.Context(), transport.CreateTaskCommand{
		ThreadID: fixture.threadID, RequestMessageID: &original.ID,
		Requirement: original.BodyRedacted, TaskClass: string(fingerprint.TaskClassFeature),
		IdempotencyKey: "audit-009c2-task",
	})
	if err != nil {
		t.Fatal(err)
	}
	built, err := lifecycle.BuildTaskPlan(t.Context(), transport.BuildPlanCommand{
		TaskID: created.TaskID, ExpectedRevision: created.Revision,
		IdempotencyKey: "audit-009c2-plan-1",
	})
	if err != nil {
		t.Fatal(err)
	}
	if built.PlanRevision != 1 || built.State != domain.TaskStateAwaitingPlanApproval ||
		built.SummaryRedacted == "" {
		t.Fatalf("built plan = %#v", built)
	}
	retried, err := lifecycle.BuildTaskPlan(t.Context(), transport.BuildPlanCommand{
		TaskID: created.TaskID, ExpectedRevision: created.Revision,
		IdempotencyKey: "audit-009c2-plan-1",
	})
	if err != nil || retried.PlanRevision != built.PlanRevision || retried.Revision != built.Revision {
		t.Fatalf("idempotent build = %#v, %v", retried, err)
	}

	redirectID, _ := domain.NewMessageID()
	redirect, err := repositories.AppendMessage(t.Context(), storage.AppendMessage{
		ID: redirectID, ThreadID: fixture.threadID, Role: storage.MessageRoleUser,
		BodyRedacted:   "Revise the plan to validate cancellation at every boundary.",
		IdempotencyKey: "audit-009c2-redirect",
	})
	if err != nil {
		t.Fatal(err)
	}
	revised, err := lifecycle.ReviseTaskPlan(t.Context(), transport.RevisePlanCommand{
		TaskID: created.TaskID, ExpectedTaskRevision: built.Revision,
		ExpectedPlanRevision: built.PlanRevision, SourceMessageID: redirect.ID,
		IdempotencyKey: "audit-009c2-plan-2",
	})
	if err != nil {
		t.Fatal(err)
	}
	if revised.PlanRevision != 2 || revised.SupersedesRevision == nil ||
		*revised.SupersedesRevision != 1 || revised.State != domain.TaskStateAwaitingPlanApproval {
		t.Fatalf("revised plan = %#v", revised)
	}
	stored, err := repositories.GetCurrentPlanRevision(context.Background(), created.TaskID)
	if err != nil {
		t.Fatal(err)
	}
	if stored.RedirectMessageID == nil || *stored.RedirectMessageID != redirect.ID ||
		stored.SupersedesRevision == nil || *stored.SupersedesRevision != built.PlanRevision {
		t.Fatalf("stored revision lineage = %#v", stored)
	}
	if _, err := lifecycle.ReviseTaskPlan(t.Context(), transport.RevisePlanCommand{
		TaskID: created.TaskID, ExpectedTaskRevision: built.Revision,
		ExpectedPlanRevision: built.PlanRevision, SourceMessageID: redirect.ID,
		IdempotencyKey: "audit-009c2-stale",
	}); err == nil {
		t.Fatal("stale plan authority revised the current plan")
	}
	approved, err := lifecycle.ApproveTaskPlan(t.Context(), transport.ApprovePlanCommand{
		TaskID: created.TaskID, ExpectedRevision: revised.Revision,
		IdempotencyKey: "audit-009c2-approve",
	})
	if err != nil {
		t.Fatal(err)
	}
	stored, err = repositories.GetCurrentPlanRevision(context.Background(), created.TaskID)
	if err != nil {
		t.Fatal(err)
	}
	if approved.State != domain.TaskStateReady || approved.PreflightRevision == 0 || stored.ApprovalID == nil {
		t.Fatalf("approved task = %#v, exact plan = %#v", approved, stored)
	}
	if _, err := lifecycle.StartPreparedTask(t.Context(), transport.StartTaskCommand{
		TaskID: created.TaskID, ExpectedRevision: approved.Revision,
		ApprovedPlanRevision: 1, PreflightRevision: approved.PreflightRevision,
		IdempotencyKey: "audit-009c2-stale-start",
	}); err == nil {
		t.Fatal("start accepted an approval for the superseded plan")
	}
}
