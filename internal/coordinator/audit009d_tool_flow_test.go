package coordinator

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	agentloop "codeflux.dev/codeflux/internal/agent"
	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/executor"
	"codeflux.dev/codeflux/internal/fingerprint"
	"codeflux.dev/codeflux/internal/providers"
	"codeflux.dev/codeflux/internal/redact"
	"codeflux.dev/codeflux/internal/storage"
	"codeflux.dev/codeflux/internal/transport"
)

func TestAUDIT009d1_ToolIntentIsDurableBeforeTheProductionEffectPort(t *testing.T) {
	fixture := newAUDIT009dFixture(t)
	request := executor.ToolRequest{
		SchemaVersion: executor.ToolSchemaVersion, ID: "audit-009d-list",
		TaskID: fixture.taskID, RunID: fixture.runID, Name: executor.ToolListDirectory,
		Arguments:        []executor.ToolArgument{{Name: "path", Value: "."}},
		WorkingDirectory: fixture.worktree, Timeout: time.Second,
		ClaimedAuthority:    executor.AuthorityPrivileged,
		ExpectedSideEffects: []executor.SideEffect{executor.EffectRepositoryRead},
		IdempotencyKey:      "audit-009d-list", Requester: "audit-009d",
	}
	authorization, err := fixture.router.RouteTool(t.Context(), request)
	if err != nil {
		t.Fatal(err)
	}
	if authorization.Classification.Outcome != executor.OutcomeAutomatic {
		t.Fatalf("read authority = %#v", authorization.Classification)
	}
	arguments, _ := json.Marshal(map[string]string{"path": "."})
	digest := sha256.Sum256(arguments)
	modelRequestID, _ := domain.NewModelRequestID()
	if err := fixture.journal.PersistToolStart(t.Context(), agentloop.ToolStartRecord{
		TaskID: fixture.taskID, RunID: fixture.runID,
		PlanRevision: fixture.plan.Revision, PlanStepID: fixture.plan.Plan.Steps[0].ID,
		Round: 1, RequestID: request.ID, ModelRequestID: modelRequestID,
		ToolName: request.Name, ToolSchemaVersion: request.SchemaVersion,
		ArgumentsRedactedJSON: string(arguments), ArgumentsSHA256: hex.EncodeToString(digest[:]),
		Authorization: authorization,
	}); err != nil {
		t.Fatal(err)
	}
	result, err := fixture.effects.ExecuteTool(t.Context(), executor.AuthorizedToolRequest{
		Request: request, Classification: authorization.Classification,
		WorktreePath: fixture.worktree,
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.State != "succeeded" || !strings.Contains(result.StdoutRedacted, "go.mod") {
		t.Fatalf("tool result = %#v", result)
	}
	if err := fixture.journal.PersistToolResult(t.Context(), agentloop.ToolResultRecord{
		TaskID: fixture.taskID, RunID: fixture.runID,
		PlanRevision: fixture.plan.Revision, PlanStepID: fixture.plan.Plan.Steps[0].ID,
		Round: 1, RequestID: request.ID, Result: result,
	}); err != nil {
		t.Fatal(err)
	}
	if requests, _ := fixture.repositories.CountRowsForTest("agent_tool_requests"); requests != 1 {
		t.Fatalf("durable tool requests = %d, want 1", requests)
	}
	if results, _ := fixture.repositories.CountRowsForTest("agent_tool_results"); results != 1 {
		t.Fatalf("durable tool results = %d, want 1", results)
	}
}

func TestAUDIT009d2_DurableGrantAndDenialControlExactToolAuthority(t *testing.T) {
	fixture := newAUDIT009dFixture(t)
	request := executor.ToolRequest{
		SchemaVersion: executor.ToolSchemaVersion, ID: "audit-009d-command",
		TaskID: fixture.taskID, RunID: fixture.runID, Name: executor.ToolRunCommand,
		Arguments:        []executor.ToolArgument{{Name: "executable", Value: "codeflux-audit-command"}},
		WorkingDirectory: fixture.worktree, Timeout: time.Second,
		ClaimedAuthority:    executor.AuthorityAutomaticRead,
		ExpectedSideEffects: []executor.SideEffect{executor.EffectSubprocess},
		IdempotencyKey:      "audit-009d-command", Requester: "audit-009d",
	}
	pending, err := fixture.router.RouteTool(t.Context(), request)
	if err != nil {
		t.Fatal(err)
	}
	if pending.Classification.Outcome != executor.OutcomeApprovalRequired {
		t.Fatalf("unapproved command authority = %#v", pending.Classification)
	}
	grant := recordAUDIT009dPermission(t, fixture, request, pending.Classification,
		domain.ApprovalRequestStateGranted, "granted", executor.GrantAllowForTask)
	grantedRouter, err := NewPolicyAuthorityRouter(executor.PermissionPolicy{
		TaskID: fixture.taskID, WorktreePath: fixture.worktree, TaskActive: true,
	}, 1, strings.Repeat("b", 64))
	if err != nil {
		t.Fatal(err)
	}
	if err := grantedRouter.ConfigureDurableDecisions([]storage.PermissionDecision{grant}); err != nil {
		t.Fatal(err)
	}
	granted, err := grantedRouter.RouteTool(t.Context(), request)
	if err != nil {
		t.Fatal(err)
	}
	if granted.Classification.Outcome != executor.OutcomeTaskScoped ||
		granted.Classification.MatchedGrantID != grant.ID {
		t.Fatalf("granted command authority = %#v", granted.Classification)
	}

	deniedRequest := request
	deniedRequest.ID = "audit-009d-denied-command"
	deniedRequest.Arguments = []executor.ToolArgument{{Name: "executable", Value: "codeflux-denied-command"}}
	deniedRequest.IdempotencyKey = deniedRequest.ID
	deniedPending, err := fixture.router.RouteTool(t.Context(), deniedRequest)
	if err != nil {
		t.Fatal(err)
	}
	denial := recordAUDIT009dPermission(t, fixture, deniedRequest, deniedPending.Classification,
		domain.ApprovalRequestStateDenied, "denied", "")
	deniedRouter, err := NewPolicyAuthorityRouter(executor.PermissionPolicy{
		TaskID: fixture.taskID, WorktreePath: fixture.worktree, TaskActive: true,
	}, 1, strings.Repeat("c", 64))
	if err != nil {
		t.Fatal(err)
	}
	if err := deniedRouter.ConfigureDurableDecisions([]storage.PermissionDecision{denial}); err != nil {
		t.Fatal(err)
	}
	denied, err := deniedRouter.RouteTool(t.Context(), deniedRequest)
	if err != nil {
		t.Fatal(err)
	}
	if denied.Classification.Outcome != executor.OutcomeDenied ||
		denied.Classification.MatchedGrantID != "" {
		t.Fatalf("denied command authority = %#v", denied.Classification)
	}
	listed, err := fixture.repositories.ListPermissionDecisions(t.Context(), fixture.taskID)
	if err != nil || len(listed) != 2 {
		t.Fatalf("durable permission decisions = %#v, %v", listed, err)
	}
}

func TestAUDIT009d3_ToolFailuresCancellationUnknownEffectsAndRetryAreDurable(t *testing.T) {
	t.Run("failed", func(t *testing.T) {
		fixture := newAUDIT009dFixture(t)
		request := audit009dReadRequest(fixture, "audit-009d-failed", "missing.go")
		authorization := audit009dPersistStart(t, fixture, request)
		result, err := fixture.effects.ExecuteTool(t.Context(), executor.AuthorizedToolRequest{
			Request: request, Classification: authorization.Classification,
			WorktreePath: fixture.worktree,
		})
		if err != nil || result.State != "failed" {
			t.Fatalf("failed effect = %#v, %v", result, err)
		}
		audit009dPersistResult(t, fixture, request, result, storage.AgentToolResultFailed)
	})
	t.Run("cancelled", func(t *testing.T) {
		fixture := newAUDIT009dFixture(t)
		request := audit009dReadRequest(fixture, "audit-009d-cancelled", "go.mod")
		audit009dPersistStart(t, fixture, request)
		result := agentloop.ClassifyToolExecutionResult(executor.ToolResult{}, context.Canceled, context.Canceled, request.ID)
		if result.State != "cancelled" || !result.Cancelled {
			t.Fatalf("cancelled classification = %#v", result)
		}
		audit009dPersistResult(t, fixture, request, result, storage.AgentToolResultCancelled)
	})
	t.Run("ambiguous effect", func(t *testing.T) {
		fixture := newAUDIT009dFixture(t)
		request := audit009dReadRequest(fixture, "audit-009d-unknown", "go.mod")
		audit009dPersistStart(t, fixture, request)
		result := agentloop.ClassifyToolExecutionResult(executor.ToolResult{}, errors.New("effect boundary disconnected"), nil, request.ID)
		if result.State != "outcome-unknown" {
			t.Fatalf("unknown classification = %#v", result)
		}
		audit009dPersistResult(t, fixture, request, result, storage.AgentToolResultOutcomeUnknown)
	})
	t.Run("retry is two outcomes, not an invented result state", func(t *testing.T) {
		fixture := newAUDIT009dFixture(t)
		failed := audit009dReadRequest(fixture, "audit-009d-retry-1", "missing.go")
		authorization := audit009dPersistStart(t, fixture, failed)
		first, err := fixture.effects.ExecuteTool(t.Context(), executor.AuthorizedToolRequest{
			Request: failed, Classification: authorization.Classification,
			WorktreePath: fixture.worktree,
		})
		if err != nil || first.State != "failed" {
			t.Fatalf("first retry attempt = %#v, %v", first, err)
		}
		audit009dPersistResult(t, fixture, failed, first, storage.AgentToolResultFailed)
		retry := audit009dReadRequest(fixture, "audit-009d-retry-2", "go.mod")
		authorization = audit009dPersistStart(t, fixture, retry)
		second, err := fixture.effects.ExecuteTool(t.Context(), executor.AuthorizedToolRequest{
			Request: retry, Classification: authorization.Classification,
			WorktreePath: fixture.worktree,
		})
		if err != nil || second.State != "succeeded" {
			t.Fatalf("second retry attempt = %#v, %v", second, err)
		}
		audit009dPersistResult(t, fixture, retry, second, storage.AgentToolResultSucceeded)
	})
}

func audit009dReadRequest(fixture audit009dFixture, id, path string) executor.ToolRequest {
	return executor.ToolRequest{
		SchemaVersion: executor.ToolSchemaVersion, ID: id,
		TaskID: fixture.taskID, RunID: fixture.runID, Name: executor.ToolReadFile,
		Arguments:        []executor.ToolArgument{{Name: "path", Value: path}},
		WorkingDirectory: fixture.worktree, Timeout: time.Second,
		ClaimedAuthority:    executor.AuthorityPrivileged,
		ExpectedSideEffects: []executor.SideEffect{executor.EffectRepositoryRead},
		IdempotencyKey:      id, Requester: "audit-009d",
	}
}

func audit009dPersistStart(
	t *testing.T,
	fixture audit009dFixture,
	request executor.ToolRequest,
) agentloop.ToolAuthorization {
	t.Helper()
	authorization, err := fixture.router.RouteTool(t.Context(), request)
	if err != nil {
		t.Fatal(err)
	}
	arguments, _ := json.Marshal(map[string]string{"path": request.Arguments[0].Value})
	digest := sha256.Sum256(arguments)
	modelRequestID, _ := domain.NewModelRequestID()
	if err := fixture.journal.PersistToolStart(t.Context(), agentloop.ToolStartRecord{
		TaskID: fixture.taskID, RunID: fixture.runID,
		PlanRevision: fixture.plan.Revision, PlanStepID: fixture.plan.Plan.Steps[0].ID,
		Round: 1, RequestID: request.ID, ModelRequestID: modelRequestID,
		ToolName: request.Name, ToolSchemaVersion: request.SchemaVersion,
		ArgumentsRedactedJSON: string(arguments), ArgumentsSHA256: hex.EncodeToString(digest[:]),
		Authorization: authorization,
	}); err != nil {
		t.Fatal(err)
	}
	return authorization
}

func audit009dPersistResult(
	t *testing.T,
	fixture audit009dFixture,
	request executor.ToolRequest,
	result executor.ToolResult,
	want storage.AgentToolResultState,
) {
	t.Helper()
	if err := fixture.journal.PersistToolResult(t.Context(), agentloop.ToolResultRecord{
		TaskID: fixture.taskID, RunID: fixture.runID,
		PlanRevision: fixture.plan.Revision, PlanStepID: fixture.plan.Plan.Steps[0].ID,
		Round: 1, RequestID: request.ID, Result: result,
	}); err != nil {
		t.Fatal(err)
	}
	stored, err := fixture.repositories.GetAgentToolResult(t.Context(), request.ID)
	if err != nil || stored.State != want || stored.ResultRedactedJSON == "" {
		t.Fatalf("durable tool result = %#v, %v; want %s", stored, err, want)
	}
}

func recordAUDIT009dPermission(
	t *testing.T,
	fixture audit009dFixture,
	request executor.ToolRequest,
	classification executor.AuthorityClassification,
	state domain.ApprovalRequestState,
	decision string,
	mode executor.GrantMode,
) storage.PermissionDecision {
	t.Helper()
	approvalID, _ := domain.NewApprovalID()
	approval, err := fixture.repositories.CreateApproval(t.Context(), storage.CreateApproval{
		ID: approvalID, TaskID: fixture.taskID, Scope: executor.ActionSHA256(request),
		RequestReason:  "Decide exact AUDIT-009d tool authority.",
		IdempotencyKey: "audit-009d-approval:" + request.ID,
	})
	if err != nil {
		t.Fatal(err)
	}
	approval, err = fixture.repositories.ResolveApproval(t.Context(), storage.ResolveApproval{
		ID: approval.ID, ExpectedRevision: approval.Revision, To: state,
		ResolutionReason: "AUDIT-009d fixture decision.",
	})
	if err != nil {
		t.Fatal(err)
	}
	arguments, _ := json.Marshal([]string{request.Arguments[0].Value})
	effects, _ := json.Marshal(request.ExpectedSideEffects)
	var grantMode *string
	if mode != "" {
		value := string(mode)
		grantMode = &value
	}
	recorded, err := fixture.repositories.RecordPermissionDecision(t.Context(), storage.RecordPermissionDecision{
		ID: "permission-" + request.ID, ApprovalID: &approval.ID, TaskID: fixture.taskID,
		Decision: decision, Capability: string(classification.Capability),
		ResourceScope: classification.ScopeHash, Reason: "exact user decision",
		Requester: request.Requester, ToolName: string(request.Name),
		ActionSHA256: executor.ActionSHA256(request), ArgumentsRedactedJSON: string(arguments),
		SideEffectsJSON: string(effects), GrantMode: grantMode,
	})
	if err != nil {
		t.Fatal(err)
	}
	return recorded
}

type audit009dFixture struct {
	repositories *storage.Repositories
	taskID       domain.TaskID
	runID        domain.RunID
	plan         storage.PlanRevision
	worktree     string
	preflight    uint64
	router       *PolicyAuthorityRouter
	journal      *agentToolJournal
	effects      *audit009dEffectPort
}

type audit009dEffectPort struct {
	repositories *storage.Repositories
	inner        *WorktreeToolExecutor
}

func (port *audit009dEffectPort) ExecuteTool(
	ctx context.Context,
	request executor.AuthorizedToolRequest,
) (executor.ToolResult, error) {
	rows, err := port.repositories.CountRowsForTest("agent_tool_requests")
	if err != nil || rows == 0 {
		return executor.ToolResult{}, context.Canceled
	}
	return port.inner.ExecuteTool(ctx, request)
}

func newAUDIT009dFixture(t *testing.T) audit009dFixture {
	return newAUDIT009dFixtureWithSettings(t, false)
}

func newAUDIT009dFixtureWithSettings(
	t *testing.T,
	configured bool,
) audit009dFixture {
	t.Helper()
	repositories, retrievalService := mustOpenRetrievalRepositories(t)
	root := t.TempDir()
	repositoryPath := filepath.Join(root, "repo")
	initializeCoordinatorGitRepository(t, repositoryPath)
	projectID, _ := domain.NewProjectID()
	repositoryID, _ := domain.NewRepositoryID()
	threadID, _ := domain.NewThreadID()
	messageID, _ := domain.NewMessageID()
	if _, err := repositories.CreateProject(t.Context(), storage.CreateProject{ID: projectID, Name: "AUDIT-009d"}); err != nil {
		t.Fatal(err)
	}
	if _, err := repositories.CreateRepository(t.Context(), storage.CreateRepository{
		ID: repositoryID, ProjectID: projectID, CanonicalPath: repositoryPath,
		GitIdentity: strings.Repeat("f", 40),
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := repositories.CreateThread(t.Context(), storage.CreateThread{
		ID: threadID, ProjectID: projectID, RepositoryID: repositoryID, Title: "Tool flow",
	}); err != nil {
		t.Fatal(err)
	}
	message, err := repositories.AppendMessage(t.Context(), storage.AppendMessage{
		ID: messageID, ThreadID: threadID, Role: storage.MessageRoleUser,
		BodyRedacted: "Add internal/toolflow/toolflow.go.", IdempotencyKey: "audit-009d-message",
	})
	if err != nil {
		t.Fatal(err)
	}
	var settingsRevision uint64
	if configured {
		settings, settingsErr := repositories.CreateSettingsRevision(
			t.Context(), storage.CreateSettingsRevision{
				Scope:             storage.SettingsScopeUser,
				ConfigurationJSON: `{"provider_profile":"audit"}`,
				IdempotencyKey:    "audit-configured-settings",
			},
		)
		if settingsErr != nil {
			t.Fatal(settingsErr)
		}
		settingsRevision = settings.Revision
		taskID, taskErr := domain.NewTaskID()
		if taskErr != nil {
			t.Fatal(taskErr)
		}
		if _, taskErr = repositories.CreateTask(t.Context(), storage.CreateTask{
			ID: taskID, ThreadID: threadID, RepositoryID: repositoryID,
			RequestMessageID: &message.ID, PolicyPreset: domain.PolicyPresetBalanced,
			ReasoningEffort:   domain.ReasoningEffortStandard,
			RiskLevel:         domain.RiskLevelRoutine,
			RequiredAssurance: domain.AssuranceLevelRuntimeOnly,
			SettingsRevision:  settingsRevision,
			IdempotencyKey:    "audit-configured-draft",
		}); taskErr != nil {
			t.Fatal(taskErr)
		}
	}
	preflight, err := NewTaskPreflightService(repositories, retrievalService)
	if err != nil {
		t.Fatal(err)
	}
	launcher := &recordingRunLauncher{}
	lifecycle, err := NewTaskLifecycleAdapter(preflight, repositories, launcher)
	if err != nil {
		t.Fatal(err)
	}
	created, err := lifecycle.CreateTaskFromRequirement(t.Context(), transport.CreateTaskCommand{
		ThreadID: threadID, RequestMessageID: &message.ID,
		Requirement: message.BodyRedacted, TaskClass: string(fingerprint.TaskClassFeature),
		RepositoryRevision: strings.Repeat("f", 40), BaselineModelRevision: "audit-model",
		ToolConfigurationVersion: "tools-v1", ValidationProfileVersion: "profile-v1",
		AffectedPaths:  []string{"internal/toolflow/toolflow.go"},
		IdempotencyKey: "audit-009d-task",
	})
	if err != nil {
		t.Fatal(err)
	}
	built, err := lifecycle.BuildTaskPlan(t.Context(), transport.BuildPlanCommand{
		TaskID: created.TaskID, ExpectedRevision: created.Revision, IdempotencyKey: "audit-009d-plan",
	})
	if err != nil {
		t.Fatal(err)
	}
	approved, err := lifecycle.ApproveTaskPlan(t.Context(), transport.ApprovePlanCommand{
		TaskID: created.TaskID, ExpectedRevision: built.Revision, IdempotencyKey: "audit-009d-approve",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := lifecycle.StartPreparedTask(t.Context(), transport.StartTaskCommand{
		TaskID: created.TaskID, ExpectedRevision: approved.Revision,
		ApprovedPlanRevision: built.PlanRevision, PreflightRevision: approved.PreflightRevision,
		IdempotencyKey: "audit-009d-start",
	}); err != nil {
		t.Fatal(err)
	}
	launches := launcher.recorded()
	if len(launches) != 1 {
		t.Fatalf("worker launches = %d", len(launches))
	}
	runID := launches[0].RunID
	plan, err := repositories.GetCurrentPlanRevision(t.Context(), created.TaskID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := repositories.BindRunPlan(t.Context(), storage.BindRunPlan{
		RunID: runID, TaskID: created.TaskID, PlanRevision: plan.Revision,
		IdempotencyKey: "audit-009d-bind-run-plan",
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := repositories.RecordRunToolSchema(t.Context(), runID, executor.ToolSchemaVersion); err != nil {
		t.Fatal(err)
	}
	model := providers.ModelIdentity{Provider: providers.ProviderIdentity{
		Adapter: "audit", AdapterVersion: "1", Provider: "audit", ProviderVersion: "1",
	}, Model: "audit-model", Revision: "1"}
	registered, err := repositories.EnsureProviderRegistration(t.Context(), storage.EnsureProviderRegistration{
		DisplayName: "AUDIT-009d", ProviderType: "fixture", AdapterName: model.Provider.Adapter,
		AdapterVersion: model.Provider.AdapterVersion, ProviderVersion: model.Provider.ProviderVersion,
		EndpointRedacted: "https://example.invalid", CapabilitiesJSON: `{"tools":true}`,
		ModelIdentifier: model.Model, ModelVersion: model.Revision,
	})
	if err != nil {
		t.Fatal(err)
	}
	router, err := NewPolicyAuthorityRouter(executor.PermissionPolicy{
		TaskID: created.TaskID, WorktreePath: repositoryPath, TaskActive: true,
	}, 1, strings.Repeat("a", 64))
	if err != nil {
		t.Fatal(err)
	}
	pipeline, err := redact.NewPipeline(nil, redact.Limits{MaximumInputBytes: 1 << 20, MaximumOutputBytes: 1 << 20})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pipeline.Close)
	toolExecutor, err := NewWorktreeToolExecutor(repositoryPath, pipeline, nil)
	if err != nil {
		t.Fatal(err)
	}
	return audit009dFixture{
		repositories: repositories, taskID: created.TaskID, runID: runID, plan: plan,
		worktree: repositoryPath, preflight: approved.PreflightRevision, router: router,
		journal: newAgentToolJournal(repositories, nil, created.TaskID, runID, registered, model),
		effects: &audit009dEffectPort{repositories: repositories, inner: toolExecutor},
	}
}
