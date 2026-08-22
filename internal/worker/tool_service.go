package worker

import (
	"context"
	"errors"
	"fmt"
	"strings"

	agentloop "codeflux.dev/codeflux/internal/agent"
	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/executor"
	"codeflux.dev/codeflux/internal/redact"
	"codeflux.dev/codeflux/internal/storage"
)

// ToolExecutionAttributor is what a worker-resident ToolService needs from
// durable storage: attribute one authorized command to this worker's own
// lease and OS process, consuming the exact durable grant that authorizes it
// (when one is required) transactionally with that attribution, and record
// the subprocess outcome once it is known.
//
// It is the seam AUDIT-013 and AUDIT-015 ask this package to own. Nothing in
// this file constructs *storage.Repositories directly, so a test can exercise
// ToolService against a narrow fake as well as the real store.
type ToolExecutionAttributor interface {
	ConsumeGrantForAttributedExecution(
		context.Context, storage.ConsumeGrantForAttributedExecution,
	) (storage.WorkerToolExecutionAttribution, error)
	RecordWorkerToolExecutionOutcome(
		context.Context, storage.RecordWorkerToolExecutionOutcome,
	) (storage.WorkerToolExecutionAttribution, error)
}

// ToolService is the worker-resident sole command executor: every mediated
// command it runs is attributed, before the subprocess starts, to this
// worker's own OS process and durable lease, and its authority is the exact
// durable grant consumed transactionally with that attribution -- never
// before, never after, and never silently substituted for a different
// command than the one a grant actually named (AUDIT-013, AUDIT-015).
//
// It implements the same worktree-confined, argument-array, no-shell
// execution boundary agent_tooling.go's WorktreeToolExecutor already
// enforces (ExecuteAuthorizedTool / ExecuteFileTool, PIPE-132/PIPE-133) and
// is deliberately shaped as a drop-in for it: WorktreeToolExecutor runs the
// same mediated commands but in the coordinator's own process, with no
// worker PID or lease attribution and no durable grant consumption at all --
// this type is what AUDIT-013 asks to replace it with. Reconciling M10-027
// found agent_execution.go still constructs WorktreeToolExecutor directly
// (agent_execution.go:797) and is reserved for a separate wiring packet, so
// this type is not yet wired in as the production path; it is built and
// tested standalone so that wiring is the only step left.
type ToolService struct {
	store        ToolExecutionAttributor
	worktreePath string
	leaseID      string
	processID    int
	redactor     *redact.Pipeline
	progress     executor.ToolProgressSink
}

// NewToolService binds a ToolService to the worker process actually running
// it -- its own PID -- and the durable lease naming it. Both are required: a
// ToolService that could not name its own PID or lease would produce
// attributions nobody could later confirm ran where they claim to, which is
// exactly the "no attributable worker" case AUDIT-013's tests refuse.
func NewToolService(
	store ToolExecutionAttributor,
	worktreePath string,
	leaseID string,
	processID int,
	redactor *redact.Pipeline,
	progress executor.ToolProgressSink,
) (*ToolService, error) {
	if store == nil {
		return nil, errors.New("a tool service needs durable attribution storage")
	}
	if strings.TrimSpace(worktreePath) == "" {
		return nil, errors.New("a tool service needs the task's worktree path")
	}
	if strings.TrimSpace(leaseID) == "" {
		return nil, errors.New("a tool service needs its own durable lease id")
	}
	if processID < 1 {
		return nil, errors.New("a tool service needs its own attributable process id")
	}
	if redactor == nil {
		return nil, errors.New("a tool service needs a redaction pipeline")
	}
	return &ToolService{
		store: store, worktreePath: worktreePath, leaseID: leaseID,
		processID: processID, redactor: redactor, progress: progress,
	}, nil
}

// ExecuteTool runs one authorized request, attributing it to this worker's
// lease and process and consuming the exact matched durable grant (when the
// classification required one) before the subprocess starts.
//
// The action hash consumed against is computed here, from the exact request
// about to run -- never taken from the classification's own claim -- so a
// caller that classified one command and then substituted the arguments of
// another is caught by ConsumeGrantForAttributedExecution's own re-derived
// comparison, not merely trusted.
func (service *ToolService) ExecuteTool(
	ctx context.Context,
	request executor.AuthorizedToolRequest,
) (executor.ToolResult, error) {
	if service == nil {
		return executor.ToolResult{}, errors.New("tool service is unavailable")
	}
	if request.WorktreePath != "" && request.WorktreePath != service.worktreePath {
		return executor.ToolResult{}, fmt.Errorf(
			"a tool request named a worktree that is not this task's")
	}
	request.WorktreePath = service.worktreePath
	request.Redactor = service.redactor
	if request.Progress == nil {
		request.Progress = service.progress
	}

	taskID := request.Request.TaskID
	if taskID.IsZero() {
		return executor.ToolResult{}, errors.New(
			"a tool request must name the task it belongs to")
	}
	requireGrant := request.Classification.Outcome == executor.OutcomeTaskScoped
	matchedDecisionID := ""
	if requireGrant {
		matchedDecisionID = strings.TrimSpace(request.Classification.MatchedGrantID)
	}
	actionSHA256 := executor.ActionSHA256(request.Request)
	attributionID, err := attributionIdempotencyKey(taskID, request.Request.ID)
	if err != nil {
		return executor.ToolResult{}, err
	}

	attribution, err := service.store.ConsumeGrantForAttributedExecution(
		ctx, storage.ConsumeGrantForAttributedExecution{
			ID: attributionID, TaskID: taskID, LeaseID: service.leaseID,
			ToolName: string(request.Request.Name), ActionSHA256: actionSHA256,
			MatchedPermissionDecisionID: matchedDecisionID,
			RequireGrant:                requireGrant,
			IdempotencyKey:              attributionID,
		},
	)
	if err != nil {
		return executor.ToolResult{}, err
	}

	var result executor.ToolResult
	var executeErr error
	if executor.IsFileTool(request.Request.Name) {
		result, executeErr = executor.ExecuteFileTool(ctx, request)
	} else {
		result, executeErr = executor.ExecuteAuthorizedTool(ctx, request)
	}

	succeeded := executeErr == nil && result.State == "succeeded"
	summary := result.State
	if executeErr != nil && summary == "" {
		summary = "execution error"
	}
	if _, outcomeErr := service.store.RecordWorkerToolExecutionOutcome(
		ctx, storage.RecordWorkerToolExecutionOutcome{
			ID: attribution.ID, Succeeded: succeeded, Summary: summary,
		},
	); outcomeErr != nil && executeErr == nil {
		// The subprocess itself succeeded or failed on its own terms; a
		// failure to durably record that outcome is a separate, narrower
		// fact and must not be reported as though the command itself had
		// failed. It is still surfaced, rather than silently dropped.
		return result, fmt.Errorf(
			"tool executed but its outcome could not be durably recorded: %w",
			outcomeErr)
	}
	return result, executeErr
}

// attributionIdempotencyKey derives a stable, bounded key from the task and
// the model-issued request id.
//
// This makes a retry with the same request id collide on both the row's
// primary key and its UNIQUE (task_id, idempotency_key) constraint, rather
// than silently minting a second attribution -- but ConsumeGrantForAttributed
// Execution does not yet turn that collision into a graceful idempotent
// replay the way, e.g., RecordRunToolSchema does; today it surfaces as a
// write error. A caller that must tolerate the agent loop's own retries
// needs that handled explicitly, which is future work and is called out
// rather than silently assumed.
func attributionIdempotencyKey(taskID domain.TaskID, requestID string) (string, error) {
	trimmed := strings.TrimSpace(requestID)
	if trimmed == "" {
		return "", errors.New("a tool request needs a request id to attribute")
	}
	key := "worker-tool-execution:" + taskID.String() + ":" + trimmed
	if len(key) > 255 {
		return "", errors.New("attribution idempotency key exceeds the durable bound")
	}
	return key, nil
}

var (
	_ ToolExecutionAttributor = (*storage.Repositories)(nil)
	// ToolService satisfies the exact interface the live agent loop calls
	// its tool executor through (internal/agent/loop_types.go's
	// ToolExecutor), the same interface agent_tooling.go's
	// WorktreeToolExecutor satisfies today -- proof that this type is a
	// structural drop-in and not merely an analogous shape.
	_ agentloop.ToolExecutor = (*ToolService)(nil)
)
