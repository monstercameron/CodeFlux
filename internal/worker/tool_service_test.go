package worker

// This exercises ToolService.ExecuteTool's real subprocess boundary --
// executor.ExecuteAuthorizedTool's actual exec.Command path, via the same
// self-reexec technique internal/executor/command_test.go uses -- against a
// narrow in-memory fake of ToolExecutionAttributor rather than real SQLite.
// The durable storage semantics ConsumeGrantForAttributedExecution and
// RecordWorkerToolExecutionOutcome actually enforce (attribution,
// substitution, replay, expiry, denial, and their atomicity) are proven
// separately and thoroughly against real SQLite in
// internal/storage/worker_tool_execution_repository_test.go; a package
// storage test importing this package to drive a real *storage.Repositories
// through ToolService was tried and rejected -- Go itself refuses it
// ("import cycle not allowed in test"), since worker already imports
// storage in production code. What this file adds on top of that is the
// half those tests cannot reach at all: a real OS process actually started
// and exited through ToolService, and the adapter logic around it (worktree
// confinement, action-hash re-derivation from the exact request about to
// run, and the order attribution/execution/outcome calls happen in).

import (
	"context"
	"errors"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/executor"
	"codeflux.dev/codeflux/internal/redact"
	"codeflux.dev/codeflux/internal/storage"
)

const toolServiceHelperMode = "CODEFLUX_TOOL_SERVICE_HELPER_MODE"

// TestToolServiceHelperProcess is the real OS subprocess ExecuteTool
// launches, reached by re-executing this test binary.
func TestToolServiceHelperProcess(t *testing.T) {
	marker := os.Getenv(toolServiceHelperMode)
	if marker == "" {
		return
	}
	if strings.HasSuffix(marker, ".fail") {
		os.Exit(7)
	}
	if err := os.WriteFile(marker, []byte("ran"), 0o600); err != nil {
		os.Exit(2)
	}
}

// fakeToolExecutionAttributor is an in-memory ToolExecutionAttributor that
// records every call it saw, so a test can assert the order and content
// ToolService made them in without a real database.
type fakeToolExecutionAttributor struct {
	mu deniableMutex

	// grantedDecisionID, when set, is the only permission decision id this
	// fake treats as valid; RequireGrant with any other id (or empty, when
	// one is required) is refused.
	grantedDecisionID string
	// grantedActionSHA256 is the exact action the granted decision
	// authorizes; a caller whose ActionSHA256 differs is a substitution.
	grantedActionSHA256 string
	consumed            bool

	consumeCalls []storage.ConsumeGrantForAttributedExecution
	outcomeCalls []storage.RecordWorkerToolExecutionOutcome
}

// deniableMutex is sync.Mutex under a name that makes "this fake is not
// concurrency-hardened production code" obvious at every call site; a plain
// unexported mutex would read as an oversight instead of a choice.
type deniableMutex = sync.Mutex

func (fake *fakeToolExecutionAttributor) ConsumeGrantForAttributedExecution(
	_ context.Context, input storage.ConsumeGrantForAttributedExecution,
) (storage.WorkerToolExecutionAttribution, error) {
	fake.mu.Lock()
	defer fake.mu.Unlock()
	fake.consumeCalls = append(fake.consumeCalls, input)
	if !input.RequireGrant {
		return storage.WorkerToolExecutionAttribution{
			ID: input.ID, Outcome: storage.WorkerToolExecutionAttributed,
		}, nil
	}
	if input.MatchedPermissionDecisionID != fake.grantedDecisionID ||
		input.ActionSHA256 != fake.grantedActionSHA256 {
		return storage.WorkerToolExecutionAttribution{}, errors.New(
			"fake: worker tool execution command does not match its claimed durable grant")
	}
	if fake.consumed {
		return storage.WorkerToolExecutionAttribution{}, errors.New(
			"fake: worker tool execution grant was already consumed")
	}
	fake.consumed = true
	return storage.WorkerToolExecutionAttribution{
		ID: input.ID, Outcome: storage.WorkerToolExecutionAttributed,
	}, nil
}

func (fake *fakeToolExecutionAttributor) RecordWorkerToolExecutionOutcome(
	_ context.Context, input storage.RecordWorkerToolExecutionOutcome,
) (storage.WorkerToolExecutionAttribution, error) {
	fake.mu.Lock()
	defer fake.mu.Unlock()
	fake.outcomeCalls = append(fake.outcomeCalls, input)
	return storage.WorkerToolExecutionAttribution{
		ID: input.ID, Outcome: storage.WorkerToolExecutionAttributed,
		ExitRecorded: true, ExitSucceeded: &input.Succeeded,
	}, nil
}

func TestAUDIT013_ToolServiceRunsARealSubprocessAndAttributesItBeforeRecordingOutcome(t *testing.T) {
	worktree := t.TempDir()
	marker := worktree + string(os.PathSeparator) + "ran-marker"
	fake := &fakeToolExecutionAttributor{}

	redactor := toolServiceTestRedactor(t)
	service, err := NewToolService(fake, worktree, "lease-9001", 24601, redactor, nil)
	if err != nil {
		t.Fatal(err)
	}

	request := toolServiceCommandRequest(t, worktree, marker)
	result, err := service.ExecuteTool(context.Background(), executor.AuthorizedToolRequest{
		Request:            request,
		Classification:     toolServiceClassification(t, request, worktree, executor.OutcomeAutomatic, ""),
		WorktreePath:       worktree,
		Environment:        map[string]string{toolServiceHelperMode: marker},
		AllowedEnvironment: []string{toolServiceHelperMode},
	})
	if err != nil {
		t.Fatalf("execute tool: %v", err)
	}
	if result.State != "succeeded" || result.ExitCode != 0 {
		t.Fatalf("result = %#v", result)
	}
	if _, statErr := os.Stat(marker); statErr != nil {
		t.Fatalf("real subprocess did not run: %v", statErr)
	}

	if len(fake.consumeCalls) != 1 || len(fake.outcomeCalls) != 1 {
		t.Fatalf("consume calls = %d, outcome calls = %d", len(fake.consumeCalls), len(fake.outcomeCalls))
	}
	consumed := fake.consumeCalls[0]
	if consumed.LeaseID != "lease-9001" || consumed.RequireGrant {
		t.Fatalf("consumed attribution = %#v", consumed)
	}
	if fake.outcomeCalls[0].ID != consumed.ID || !fake.outcomeCalls[0].Succeeded {
		t.Fatalf("outcome call = %#v, want id %q and succeeded", fake.outcomeCalls[0], consumed.ID)
	}
}

func TestAUDIT013_ToolServiceRecordsAFailedSubprocessOutcome(t *testing.T) {
	worktree := t.TempDir()
	marker := worktree + string(os.PathSeparator) + "fail-marker.fail"
	fake := &fakeToolExecutionAttributor{}
	redactor := toolServiceTestRedactor(t)
	service, err := NewToolService(fake, worktree, "lease-9002", 24602, redactor, nil)
	if err != nil {
		t.Fatal(err)
	}

	request := toolServiceCommandRequest(t, worktree, marker)
	result, err := service.ExecuteTool(context.Background(), executor.AuthorizedToolRequest{
		Request:            request,
		Classification:     toolServiceClassification(t, request, worktree, executor.OutcomeAutomatic, ""),
		WorktreePath:       worktree,
		Environment:        map[string]string{toolServiceHelperMode: marker},
		AllowedEnvironment: []string{toolServiceHelperMode},
	})
	if err != nil {
		t.Fatalf("a nonzero exit is a tool result, not a Go error: %v", err)
	}
	if result.State == "succeeded" || result.ExitCode == 0 {
		t.Fatalf("result = %#v, want a failing exit", result)
	}
	if len(fake.outcomeCalls) != 1 || fake.outcomeCalls[0].Succeeded {
		t.Fatalf("outcome calls = %#v", fake.outcomeCalls)
	}
}

func TestAUDIT015_ToolServiceRequiresTheExactGrantedActionAndRefusesSubstitution(t *testing.T) {
	worktree := t.TempDir()
	marker := worktree + string(os.PathSeparator) + "should-not-run"
	granted := toolServiceCommandRequest(t, worktree, marker)
	grantedAction := executor.ActionSHA256(granted)
	fake := &fakeToolExecutionAttributor{
		grantedDecisionID: "decision-1", grantedActionSHA256: grantedAction,
	}
	redactor := toolServiceTestRedactor(t)
	service, err := NewToolService(fake, worktree, "lease-9003", 24603, redactor, nil)
	if err != nil {
		t.Fatal(err)
	}

	// The request actually about to run differs from what "decision-1"
	// authorized (a different argument), so its action hash differs too --
	// the substitution ConsumeGrantForAttributedExecution's real
	// implementation refuses, exercised here through the fake's mirror of
	// that same check.
	substituted := granted
	substituted.Arguments = append([]executor.ToolArgument(nil), granted.Arguments...)
	substituted.Arguments = append(substituted.Arguments, executor.ToolArgument{
		Name: "argument", Value: "-extra-argument-nobody-approved",
	})

	_, err = service.ExecuteTool(context.Background(), executor.AuthorizedToolRequest{
		Request: substituted,
		Classification: toolServiceClassification(
			t, substituted, worktree, executor.OutcomeTaskScoped, "decision-1"),
		WorktreePath:       worktree,
		Environment:        map[string]string{toolServiceHelperMode: marker},
		AllowedEnvironment: []string{toolServiceHelperMode},
	})
	if err == nil {
		t.Fatal("expected the substituted command to be refused")
	}
	if _, statErr := os.Stat(marker); !os.IsNotExist(statErr) {
		t.Fatalf("substituted command's subprocess ran anyway: stat = %v", statErr)
	}
	if len(fake.outcomeCalls) != 0 {
		t.Fatalf("a refused command must never reach outcome recording: %#v", fake.outcomeCalls)
	}
}

func TestAUDIT013_ToolServiceRefusesAnUnattributableConstruction(t *testing.T) {
	redactor := toolServiceTestRedactor(t)
	fake := &fakeToolExecutionAttributor{}
	if _, err := NewToolService(fake, t.TempDir(), "", 1, redactor, nil); err == nil {
		t.Fatal("expected a tool service with no lease id to be refused")
	}
	if _, err := NewToolService(fake, t.TempDir(), "lease-1", 0, redactor, nil); err == nil {
		t.Fatal("expected a tool service with no process id to be refused")
	}
}

// toolServiceClassification derives a real Required/ScopeHash from the
// exact request about to run via executor.ClassifyAuthority -- exactly what
// ExecuteAuthorizedTool itself re-validates -- then overrides only Outcome
// and MatchedGrantID, mirroring how agent_tooling.go's PolicyAuthorityRouter
// layers a durable decision's outcome on top of a freshly derived
// classification rather than fabricating one from scratch.
func toolServiceClassification(
	t *testing.T, request executor.ToolRequest, worktree string,
	outcome executor.PolicyOutcome, matchedGrantID string,
) executor.AuthorityClassification {
	t.Helper()
	policy := executor.PermissionPolicy{
		TaskID: request.TaskID, WorktreePath: worktree, TaskActive: true,
	}
	classification, err := executor.ClassifyAuthority(request, policy)
	if err != nil {
		t.Fatal(err)
	}
	classification.Outcome = outcome
	classification.MatchedGrantID = matchedGrantID
	return classification
}

func toolServiceCommandRequest(t *testing.T, worktree, marker string) executor.ToolRequest {
	t.Helper()
	taskID, err := domain.NewTaskID()
	if err != nil {
		t.Fatal(err)
	}
	runID, err := domain.NewRunID()
	if err != nil {
		t.Fatal(err)
	}
	return executor.ToolRequest{
		SchemaVersion:    executor.ToolSchemaVersion,
		ID:               "tool-request-1",
		TaskID:           taskID,
		RunID:            runID,
		Name:             executor.ToolRunCommand,
		WorkingDirectory: worktree,
		Timeout:          20 * time.Second,
		ClaimedAuthority: executor.AuthorityPrivileged,
		Arguments: []executor.ToolArgument{
			{Name: "executable", Value: os.Args[0]},
			{Name: "argument", Value: "-test.run=^TestToolServiceHelperProcess$"},
		},
		ExpectedSideEffects: []executor.SideEffect{executor.EffectSubprocess},
		IdempotencyKey:      "tool-service-test-" + marker,
		Requester:           "agent",
	}
}

func toolServiceTestRedactor(t *testing.T) *redact.Pipeline {
	t.Helper()
	pipeline, err := redact.NewPipeline(nil, redact.Limits{
		MaximumInputBytes: 4096, MaximumOutputBytes: 1024,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pipeline.Close)
	return pipeline
}
