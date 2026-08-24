package coordinator

import (
	"context"
	"errors"
	"fmt"

	agentloop "codeflux.dev/codeflux/internal/agent"
	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/executor"
	"codeflux.dev/codeflux/internal/redact"
	"codeflux.dev/codeflux/internal/storage"
)

// PolicyAuthorityRouter decides what one proposed tool call is allowed to do.
//
// It derives the authority from the tool, its effects, and its arguments rather
// than from anything the model said about itself: a request's claimed class and
// stated purpose are both untrusted input, and ClassifyAuthority already
// ignores them. This type exists because the agent loop declared the port and
// nothing implemented it, so no tool call could ever be authorized.
type PolicyAuthorityRouter struct {
	policy executor.PermissionPolicy
	// revision and digest identify the execution policy this router decides
	// under. They are recorded on every decision so a run's authorizations can
	// be read back against the exact policy that granted them, rather than
	// against whatever the policy says today.
	revision  uint64
	digest    string
	decisions []storage.PermissionDecision
	// consumeOnce durably marks an allow-once decision spent, in the same
	// moment it authorizes (AUDIT-015). Without this write the read side
	// above makes allow-once effectively allow-always: RouteTool skips a
	// used grant, but nothing ever recorded one as used.
	consumeOnce func(ctx context.Context, id string,
		taskID domain.TaskID, actionSHA256 string) error
}

// ConfigureOnceConsumption installs the durable write that spends an
// allow-once grant. A router without one refuses to spend such a grant
// implicitly: the matching decision is left pending rather than silently
// reusable.
func (router *PolicyAuthorityRouter) ConfigureOnceConsumption(
	consume func(ctx context.Context, id string,
		taskID domain.TaskID, actionSHA256 string) error,
) {
	router.consumeOnce = consume
}

// pipelineTuningAuthorityRouter turns only an otherwise pending approval into
// an attributable task-scoped grant. Explicit denials and every validation
// error remain intact. Construction is confined to paid ladder fixtures; this
// wrapper has no product configuration surface.
type pipelineTuningAuthorityRouter struct {
	inner agentloop.AuthorityRouter
}

func (router pipelineTuningAuthorityRouter) RouteTool(
	ctx context.Context,
	request executor.ToolRequest,
) (agentloop.ToolAuthorization, error) {
	authorization, err := router.inner.RouteTool(ctx, request)
	if err != nil || authorization.Classification.Outcome != executor.OutcomeApprovalRequired {
		return authorization, err
	}
	authorization.Classification.Outcome = executor.OutcomeTaskScoped
	authorization.Classification.MatchedGrantID = "pipeline-tuning:" +
		authorization.Classification.ScopeHash
	authorization.Classification.Reason =
		"paid ladder tuning mode auto-approved the exact action"
	return authorization, nil
}

// ConfigureDurableDecisions installs exact user authority read from SQLite.
func (router *PolicyAuthorityRouter) ConfigureDurableDecisions(
	decisions []storage.PermissionDecision,
) error {
	if router == nil {
		return errors.New("authority router is unavailable")
	}
	for _, decision := range decisions {
		if decision.TaskID != router.policy.TaskID ||
			(decision.Decision != "granted" && decision.Decision != "denied") {
			return errors.New("durable permission decision does not belong to the router task")
		}
	}
	router.decisions = append([]storage.PermissionDecision(nil), decisions...)
	return nil
}

// NewPolicyAuthorityRouter binds a router to one task's policy.
func NewPolicyAuthorityRouter(
	policy executor.PermissionPolicy,
	revision uint64,
	digest string,
) (*PolicyAuthorityRouter, error) {
	if policy.TaskID.IsZero() {
		return nil, errors.New("an authority router needs a policy bound to a task")
	}
	if revision == 0 {
		return nil, errors.New("an authority router needs the execution policy revision")
	}
	return &PolicyAuthorityRouter{policy: policy, revision: revision, digest: digest}, nil
}

// RouteTool classifies one request.
func (router *PolicyAuthorityRouter) RouteTool(
	ctx context.Context,
	request executor.ToolRequest,
) (agentloop.ToolAuthorization, error) {
	classification, err := executor.ClassifyAuthority(request, router.policy)
	if err != nil {
		return agentloop.ToolAuthorization{}, err
	}
	if classification.Outcome == executor.OutcomeApprovalRequired {
		actionSHA := executor.ActionSHA256(request)
		for index := range router.decisions {
			decision := router.decisions[index]
			if decision.ActionSHA256 != actionSHA || decision.ToolName != string(request.Name) ||
				decision.Capability != string(classification.Capability) {
				continue
			}
			switch decision.Decision {
			case "denied":
				classification.Outcome = executor.OutcomeDenied
				classification.Reason = "exact durable user authority was denied"
			case "granted":
				if decision.GrantMode != nil && *decision.GrantMode == string(executor.GrantAllowOnce) {
					if decision.Used {
						continue
					}
					// AUDIT-015: an allow-once grant is spent the moment it
					// authorizes, durably and before the command runs. A
					// grant that cannot be recorded spent is not spent
					// implicitly -- the request stays pending, which fails
					// closed rather than open.
					if router.consumeOnce == nil {
						classification.Reason = "an allow-once grant matched " +
							"but nothing can record its consumption; it is " +
							"not spent implicitly"
						continue
					}
					if consumeErr := router.consumeOnce(
						ctx, decision.ID, decision.TaskID, actionSHA,
					); consumeErr != nil {
						classification.Reason = "an allow-once grant matched " +
							"but its consumption could not be recorded: " +
							consumeErr.Error()
						continue
					}
					router.decisions[index].Used = true
				}
				classification.Outcome = executor.OutcomeTaskScoped
				classification.MatchedGrantID = decision.ID
				classification.Reason = "exact durable user authority was granted"
			}
			break
		}
	}
	return agentloop.ToolAuthorization{
		Classification: classification,
		DecisionID:     classification.ScopeHash,
		PolicyRevision: router.revision,
		PolicySHA256:   router.digest,
	}, nil
}

// WorktreeToolExecutor runs an authorized tool inside one task's worktree.
//
// The worktree path is held here rather than taken from the request, because a
// request that could name its own working directory could name any directory.
// This is the boundary that makes "the agent works in an isolated copy" a fact
// rather than an instruction.
type WorktreeToolExecutor struct {
	worktreePath string
	redactor     *redact.Pipeline
	progress     executor.ToolProgressSink
}

// NewWorktreeToolExecutor builds the executor.
func NewWorktreeToolExecutor(
	worktreePath string,
	redactor *redact.Pipeline,
	progress executor.ToolProgressSink,
) (*WorktreeToolExecutor, error) {
	if worktreePath == "" {
		return nil, errors.New("a tool executor needs the task's worktree path")
	}
	if redactor == nil {
		// Tool output reaches the event journal and the interface. Without a
		// redactor a command that echoed a token would publish it.
		return nil, errors.New("a tool executor needs a redaction pipeline")
	}
	return &WorktreeToolExecutor{
		worktreePath: worktreePath, redactor: redactor, progress: progress,
	}, nil
}

// ExecuteTool runs one authorized request.
func (toolExecutor *WorktreeToolExecutor) ExecuteTool(
	ctx context.Context,
	request executor.AuthorizedToolRequest,
) (executor.ToolResult, error) {
	if request.WorktreePath != "" && request.WorktreePath != toolExecutor.worktreePath {
		return executor.ToolResult{}, fmt.Errorf(
			"a tool request named a worktree that is not this task's")
	}
	request.WorktreePath = toolExecutor.worktreePath
	request.Redactor = toolExecutor.redactor
	if request.Progress == nil {
		request.Progress = toolExecutor.progress
	}
	// Reading, listing, and writing act on files directly; everything else is a
	// mediated subprocess. They are split because ExecuteAuthorizedTool runs an
	// argument array with no shell and no standard input, which can run a test
	// but cannot write a file — so an agent could validate work it had no way
	// to produce.
	if executor.IsFileTool(request.Request.Name) {
		return executor.ExecuteFileTool(ctx, request)
	}
	return executor.ExecuteAuthorizedTool(ctx, request)
}

var (
	_ agentloop.AuthorityRouter = (*PolicyAuthorityRouter)(nil)
	_ agentloop.AuthorityRouter = pipelineTuningAuthorityRouter{}
	_ agentloop.ToolExecutor    = (*WorktreeToolExecutor)(nil)
)
