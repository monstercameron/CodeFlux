package coordinator

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	agentloop "codeflux.dev/codeflux/internal/agent"
	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/executor"
	"codeflux.dev/codeflux/internal/storage"
)

func TestCertifiedCandidateExecutionFenceSerializesWholeRunLifetimes(t *testing.T) {
	taskID := repairCoordinatorTaskID(t, 3800)
	unlockFirst := lockCandidateExecution(taskID)
	acquiredSecond := make(chan func(), 1)
	go func() { acquiredSecond <- lockCandidateExecution(taskID) }()
	select {
	case unlock := <-acquiredSecond:
		unlock()
		t.Fatal("duplicate execution entered while first lifetime held the fence")
	case <-time.After(25 * time.Millisecond):
	}
	unlockFirst()
	select {
	case unlock := <-acquiredSecond:
		unlock()
	case <-time.After(time.Second):
		t.Fatal("duplicate execution did not resume after certification lifetime ended")
	}
}

func TestCertifiedCandidateFreezeRejectsEntryUntilExplicitReopen(t *testing.T) {
	taskID := repairCoordinatorTaskID(t, 3801)
	states := &candidateStateStub{task: storage.Task{
		ID: taskID, State: domain.TaskStateAwaitingReview,
	}}

	err := requireActiveCandidate(t.Context(), states, taskID)
	if !errors.Is(err, ErrCertifiedCandidateFrozen) {
		t.Fatalf("awaiting-review entry error = %v, want certified freeze", err)
	}

	// ReviewService's request-repair decision is the existing durable reopen
	// transition. Once it has happened, this boundary restores authority.
	states.task.State = domain.TaskStateRunning
	if err := requireActiveCandidate(t.Context(), states, taskID); err != nil {
		t.Fatalf("explicitly reopened task remained frozen: %v", err)
	}
}

func TestCertifiedCandidateFreezePreventsStaleWorkerWrite(t *testing.T) {
	taskID := repairCoordinatorTaskID(t, 3802)
	states := &candidateStateStub{task: storage.Task{
		ID: taskID, State: domain.TaskStateAwaitingReview,
	}}
	inner := &recordingFreezeToolExecutor{}
	freeze := certifiedCandidateFreezeExecutor{
		inner: inner, states: states, taskID: taskID,
	}
	write := executor.AuthorizedToolRequest{Request: executor.ToolRequest{
		ID: "late-write", TaskID: taskID, Name: executor.ToolApplyEdit,
	}}

	result, err := freeze.ExecuteTool(t.Context(), write)
	if err != nil {
		t.Fatal(err)
	}
	if result.State != "failed" ||
		!strings.Contains(result.StderrRedacted, "certified candidate is frozen") {
		t.Fatalf("late write result = %#v", result)
	}
	if inner.calls != 0 {
		t.Fatalf("frozen write reached the filesystem executor %d time(s)", inner.calls)
	}

	// Test/build tools execute repository-owned code and are not read-only.
	// They must be refused too: a TestMain can rewrite the reviewed candidate.
	read := write
	read.Request.ID = "post-freeze-test"
	read.Request.Name = executor.ToolTest
	result, err = freeze.ExecuteTool(t.Context(), read)
	if err != nil {
		t.Fatal(err)
	}
	if result.State != "failed" || inner.calls != 0 {
		t.Fatalf("frozen subprocess was not refused: result=%#v calls=%d", result, inner.calls)
	}
}

func TestCertifiedCandidateFreezeAllowsToolsOnlyWhileRunning(t *testing.T) {
	taskID := repairCoordinatorTaskID(t, 3804)
	states := &candidateStateStub{task: storage.Task{ID: taskID, State: domain.TaskStateRunning}}
	inner := &recordingFreezeToolExecutor{}
	freeze := certifiedCandidateFreezeExecutor{inner: inner, states: states, taskID: taskID}
	result, err := freeze.ExecuteTool(t.Context(), executor.AuthorizedToolRequest{Request: executor.ToolRequest{
		ID: "current-test", TaskID: taskID, Name: executor.ToolTest,
	}})
	if err != nil || result.State != "succeeded" || inner.calls != 1 {
		t.Fatalf("active tool result=%#v err=%v calls=%d", result, err, inner.calls)
	}
}

func TestCertifiedCandidateFreezeFailsClosedWhenStateCannotBeRead(t *testing.T) {
	taskID := repairCoordinatorTaskID(t, 3803)
	inner := &recordingFreezeToolExecutor{}
	freeze := certifiedCandidateFreezeExecutor{
		inner:  inner,
		states: &candidateStateStub{err: errors.New("database unavailable")},
		taskID: taskID,
	}
	result, err := freeze.ExecuteTool(t.Context(), executor.AuthorizedToolRequest{
		Request: executor.ToolRequest{
			ID: "unconfirmed-write", TaskID: taskID, Name: executor.ToolApplyPatch,
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.State != "failed" || inner.calls != 0 {
		t.Fatalf("state-read failure did not fail closed: result=%#v calls=%d",
			result, inner.calls)
	}
}

type candidateStateStub struct {
	task storage.Task
	err  error
}

func (stub *candidateStateStub) GetTask(
	context.Context,
	domain.TaskID,
) (storage.Task, error) {
	return stub.task, stub.err
}

type recordingFreezeToolExecutor struct {
	calls int
}

func (recorder *recordingFreezeToolExecutor) ExecuteTool(
	context.Context,
	executor.AuthorizedToolRequest,
) (executor.ToolResult, error) {
	recorder.calls++
	return executor.ToolResult{State: "succeeded"}, nil
}

var _ agentloop.ToolExecutor = (*recordingFreezeToolExecutor)(nil)
