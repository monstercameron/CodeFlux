package coordinator

import (
	"context"
	"errors"
	"fmt"

	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/storage"
	"codeflux.dev/codeflux/internal/transport"
)

// BuildTaskPlan records the first immutable plan after forecasting.
func (adapter *TaskLifecycleAdapter) BuildTaskPlan(
	ctx context.Context,
	command transport.BuildPlanCommand,
) (transport.PlanRevisionView, error) {
	return adapter.recordTaskPlan(ctx, command.TaskID, command.ExpectedRevision,
		0, domain.MessageID{}, command.IdempotencyKey)
}

// ReviseTaskPlan records a superseding immutable plan bound to one user message.
func (adapter *TaskLifecycleAdapter) ReviseTaskPlan(
	ctx context.Context,
	command transport.RevisePlanCommand,
) (transport.PlanRevisionView, error) {
	return adapter.recordTaskPlan(ctx, command.TaskID, command.ExpectedTaskRevision,
		command.ExpectedPlanRevision, command.SourceMessageID, command.IdempotencyKey)
}

func (adapter *TaskLifecycleAdapter) recordTaskPlan(
	ctx context.Context,
	taskID domain.TaskID,
	expectedTaskRevision uint64,
	expectedPlanRevision uint64,
	redirectMessageID domain.MessageID,
	idempotencyKey string,
) (transport.PlanRevisionView, error) {
	task, err := adapter.store.GetTask(ctx, taskID)
	if err != nil {
		return transport.PlanRevisionView{}, err
	}
	current, currentErr := adapter.store.GetCurrentPlanRevision(ctx, taskID)
	if currentErr == nil && current.IdempotencyKey == idempotencyKey {
		return taskPlanRevisionView(task, current), nil
	}
	if currentErr != nil && !errors.Is(currentErr, storage.ErrNotFound) {
		return transport.PlanRevisionView{}, currentErr
	}
	if task.Revision != expectedTaskRevision {
		return transport.PlanRevisionView{}, fmt.Errorf(
			"%w: task revision is %d, not %d",
			storage.ErrConflict, task.Revision, expectedTaskRevision)
	}
	if task.RequestMessageID == nil {
		return transport.PlanRevisionView{}, fmt.Errorf(
			"%w: task has no durable requirement message", storage.ErrConstraint)
	}
	original, err := adapter.store.GetMessage(ctx, *task.RequestMessageID)
	if err != nil {
		return transport.PlanRevisionView{}, err
	}

	var requirement storage.TaskRequirementRevision
	var supersedes *uint64
	var redirect *domain.MessageID
	planningRequirement := original.BodyRedacted
	planGoal := original.BodyRedacted
	switch {
	case expectedPlanRevision == 0:
		if currentErr == nil {
			return transport.PlanRevisionView{}, fmt.Errorf(
				"%w: task already has plan revision %d", storage.ErrConflict, current.Revision)
		}
		analysis, analyzeErr := storage.AnalyzeTaskRequirement(original.BodyRedacted)
		if analyzeErr != nil {
			return transport.PlanRevisionView{}, analyzeErr
		}
		requirement, err = adapter.store.RecordTaskRequirement(ctx, storage.RecordTaskRequirement{
			TaskID: taskID, MessageID: original.ID, Analysis: analysis,
			IdempotencyKey: "plan-requirement:" + idempotencyKey,
		})
	case currentErr != nil:
		return transport.PlanRevisionView{}, fmt.Errorf(
			"%w: task has no plan to revise", storage.ErrNotFound)
	case current.Revision != expectedPlanRevision:
		return transport.PlanRevisionView{}, fmt.Errorf(
			"%w: current plan revision is %d, not %d",
			storage.ErrConflict, current.Revision, expectedPlanRevision)
	case redirectMessageID.IsZero():
		return transport.PlanRevisionView{}, errors.New("plan revision source message is required")
	default:
		message, messageErr := adapter.store.GetMessage(ctx, redirectMessageID)
		if messageErr != nil {
			return transport.PlanRevisionView{}, messageErr
		}
		if message.ThreadID != task.ThreadID || message.Role != storage.MessageRoleUser || message.ID == original.ID {
			return transport.PlanRevisionView{}, fmt.Errorf(
				"%w: plan revision message is not later user authority in the task thread",
				storage.ErrConstraint)
		}
		requirement, err = adapter.store.GetTaskRequirement(ctx, taskID, current.RequirementRevision)
		planningRequirement += "\n" + message.BodyRedacted
		planGoal += " — revision request: " + message.BodyRedacted
		revision := current.Revision
		supersedes = &revision
		redirect = &message.ID
	}
	if err != nil {
		return transport.PlanRevisionView{}, err
	}

	repository, err := adapter.store.GetRepository(ctx, task.RepositoryID)
	if err != nil {
		return transport.PlanRevisionView{}, err
	}
	steps := agentPlanSteps(repository.CanonicalPath, planningRequirement)
	files := agentPlanFiles(steps)
	draft := storage.AgentPlanDraft{
		Goal:  shortGraphLabel(planGoal, "the task requirement"),
		Scope: files, ExpectedFiles: files,
		ValidationCommands: canonicalTestCommand(),
		CompletionCriteria: []string{"The declared files exist and the tests pass."},
	}
	for _, step := range steps {
		draft.Steps = append(draft.Steps, storage.AgentPlanStepDraft{
			Kind: durablePlanStepKind(step), Title: shortGraphLabel(step.SummaryRedacted, step.ID),
			DetailRedacted: step.SummaryRedacted, ExpectedFiles: step.ExpectedFiles,
		})
	}
	plan, err := storage.BuildAgentPlan(requirement.Analysis, draft)
	if err != nil {
		return transport.PlanRevisionView{}, err
	}
	forecast, err := adapter.store.GetCurrentTaskForecast(ctx, taskID)
	if err != nil {
		return transport.PlanRevisionView{}, err
	}
	budget, err := adapter.store.GetBudgetSnapshot(ctx, taskID)
	if err != nil {
		return transport.PlanRevisionView{}, err
	}
	scope := agentScope{
		repositoryID: task.RepositoryID, projectID: repository.ProjectID,
		threadID: task.ThreadID, taskID: taskID, worktree: repository.CanonicalPath,
		revision: repository.GitIdentity, requirement: original.BodyRedacted,
	}
	manifestID, err := recordPlanContextManifest(
		ctx, adapter.store, scope, plan, current.Revision+1)
	if err != nil {
		return transport.PlanRevisionView{}, err
	}
	recorded, err := adapter.store.RecordPlanRevision(ctx, storage.RecordPlanRevision{
		TaskID: taskID, RequirementRevision: requirement.Revision,
		RepositoryRevision: repository.GitIdentity, ContextManifestID: manifestID,
		PolicyRevision: forecast.PolicyRevision, ForecastRevision: forecast.ForecastRevision,
		BudgetID: budget.BudgetID, BudgetLimitRevision: budget.LimitRevision,
		BudgetSnapshotRevision: budget.Revision, Plan: plan,
		SupersedesRevision: supersedes, RedirectMessageID: redirect,
		IdempotencyKey: idempotencyKey,
	})
	if err != nil {
		return transport.PlanRevisionView{}, err
	}
	if expectedPlanRevision == 0 {
		task, err = advanceTaskToAwaitingPlan(ctx, adapter.store, task, idempotencyKey)
		if err != nil {
			return transport.PlanRevisionView{}, err
		}
	}
	return taskPlanRevisionView(task, recorded), nil
}

func advanceTaskToAwaitingPlan(
	ctx context.Context,
	store taskLifecycleStore,
	task storage.Task,
	key string,
) (storage.Task, error) {
	for _, step := range planApprovalSteps[:2] {
		if task.State != step.from {
			continue
		}
		eventID, err := domain.NewEventID()
		if err != nil {
			return storage.Task{}, err
		}
		transitioned, err := store.TransitionTask(ctx, storage.TransitionTask{
			EventID: eventID, TaskID: task.ID, ExpectedRevision: task.Revision,
			From: step.from, To: step.to,
			IdempotencyKey: fmt.Sprintf("plan:%s:%s", key, step.to),
		})
		if err != nil {
			return storage.Task{}, err
		}
		task = transitioned.Task
	}
	if task.State != domain.TaskStateAwaitingPlanApproval {
		return storage.Task{}, fmt.Errorf(
			"%w: a plan cannot be presented while task is %s", storage.ErrConflict, task.State)
	}
	return task, nil
}

func taskPlanRevisionView(task storage.Task, plan storage.PlanRevision) transport.PlanRevisionView {
	return transport.PlanRevisionView{
		TaskControlView: transport.TaskControlView{
			TaskID: task.ID, State: task.State, Revision: task.Revision, UpdatedAt: task.UpdatedAt,
		},
		PlanRevision: plan.Revision, RequirementRevision: plan.RequirementRevision,
		SummaryRedacted: plan.UserSummary, ApprovalRequired: plan.ApprovalRequired,
		SupersedesRevision: plan.SupersedesRevision,
	}
}
