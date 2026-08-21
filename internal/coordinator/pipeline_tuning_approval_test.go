package coordinator

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/executor"
)

func TestPipelineTuningAutoApprovesPendingToolsButPreservesDenials(t *testing.T) {
	taskID, _ := domain.NewTaskID()
	runID, _ := domain.NewRunID()
	worktree := filepath.Clean(t.TempDir())
	base, err := NewPolicyAuthorityRouter(executor.PermissionPolicy{
		TaskID: taskID, WorktreePath: worktree, TaskActive: true,
	}, 1, strings.Repeat("a", 64))
	if err != nil {
		t.Fatal(err)
	}
	router := pipelineTuningAuthorityRouter{inner: base}
	request := executor.ToolRequest{
		SchemaVersion: executor.ToolSchemaVersion,
		ID:            "pipeline-tuning-command",
		TaskID:        taskID,
		RunID:         runID,
		Name:          executor.ToolRunCommand,
		Arguments: []executor.ToolArgument{
			{Name: "executable", Value: "go"},
			{Name: "arg1", Value: "version"},
		},
		WorkingDirectory:    worktree,
		Timeout:             time.Second,
		ClaimedAuthority:    executor.AuthorityAutomaticRead,
		ExpectedSideEffects: []executor.SideEffect{executor.EffectSubprocess},
		IdempotencyKey:      "pipeline-tuning-command",
		Requester:           "pipeline-tuning-test",
	}
	authorization, err := router.RouteTool(t.Context(), request)
	if err != nil {
		t.Fatal(err)
	}
	if authorization.Classification.Outcome != executor.OutcomeTaskScoped ||
		!strings.HasPrefix(authorization.Classification.MatchedGrantID, "pipeline-tuning:") {
		t.Fatalf("tuning authority = %#v", authorization.Classification)
	}

	deniedBase, err := NewPolicyAuthorityRouter(executor.PermissionPolicy{
		TaskID: taskID, WorktreePath: worktree, TaskActive: false,
	}, 1, strings.Repeat("b", 64))
	if err != nil {
		t.Fatal(err)
	}
	denied, err := (pipelineTuningAuthorityRouter{inner: deniedBase}).RouteTool(
		t.Context(), request)
	if err != nil {
		t.Fatal(err)
	}
	if denied.Classification.Outcome != executor.OutcomeDenied {
		t.Fatalf("explicit denial was changed: %#v", denied.Classification)
	}
}

func TestPaidRungFixtureEnablesTransactionalPlanningRepairManager(t *testing.T) {
	options := paidPipelineTuningOptions(nil)
	if !options.PipelineTuningAutoApprove || !options.PipelineTuningTransactionalRepair {
		t.Fatalf("paid rung options do not enable tuning controls: %+v", options)
	}
	if options.PipelineTuningRunTimeout != 90*time.Minute {
		t.Fatalf("paid rung timeout=%s", options.PipelineTuningRunTimeout)
	}
}
