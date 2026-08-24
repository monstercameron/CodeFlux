package coordinator

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"

	agentloop "codeflux.dev/codeflux/internal/agent"
	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/executor"
	"codeflux.dev/codeflux/internal/pipeline"
	"codeflux.dev/codeflux/internal/storage"
)

// ErrCertifiedCandidateFrozen reports an attempt to execute a certified task
// without first recording a review decision that reopens it.
var ErrCertifiedCandidateFrozen = errors.New("certified candidate is frozen")

// candidateExecutionFences serialize the complete mutation/certification
// lifetime of one task inside a coordinator process. The worker lease is the
// cross-process authority; this fence closes the smaller in-process race where
// a duplicate Run could pass a state check while the first Run was freezing
// its exact candidate. Holding it for the complete Run also covers direct
// enrichment/restoration writes and subprocesses, not only file tools.
var candidateExecutionFences sync.Map // map[domain.TaskID]*sync.Mutex

func lockCandidateExecution(taskID domain.TaskID) func() {
	value, _ := candidateExecutionFences.LoadOrStore(taskID, &sync.Mutex{})
	mutex := value.(*sync.Mutex)
	mutex.Lock()
	return mutex.Unlock
}

type candidateTaskStateReader interface {
	GetTask(context.Context, domain.TaskID) (storage.Task, error)
}

// requireActiveCandidate is the durable green-frontier boundary. Running is
// the only state with mutation authority. In particular, validating and
// awaiting-review are frozen: the former closes the small interval between
// the hard-gate decision and durable completion, and the latter preserves the
// exact candidate presented to the reviewer. A review repair already moves an
// awaiting-review task back to running, so it is the explicit reopen path.
func requireActiveCandidate(
	ctx context.Context,
	reader candidateTaskStateReader,
	taskID domain.TaskID,
) error {
	task, err := reader.GetTask(ctx, taskID)
	if err != nil {
		return fmt.Errorf("read candidate freeze state: %w", err)
	}
	if task.State == domain.TaskStateAwaitingReview ||
		task.State == domain.TaskStateValidating {
		return fmt.Errorf("%w: task %s is %s", ErrCertifiedCandidateFrozen,
			taskID, task.State)
	}
	if task.State != domain.TaskStateRunning {
		return fmt.Errorf("task %s has no write authority in state %s",
			taskID, task.State)
	}
	return nil
}

// prematureCertificationReopener is the storage surface the reopen below
// needs: the frozen task, the flow's newest verdicts, and the recorded
// transition back to running.
type prematureCertificationReopener interface {
	candidateTaskStateReader
	ListNewestPipelineStages(context.Context, domain.TaskID) ([]storage.PipelineStageRecord, error)
	TransitionTask(context.Context, storage.TransitionTask) (storage.TransitionedTask, error)
}

// reopenPrematurelyCertifiedCandidate moves an awaiting-review task back to
// running WHEN ITS OWN LEDGER says certification was premature: the newest
// verdict of at least one machine-satisfiable required stage is failed or
// not-implemented. The freeze exists to preserve the exact candidate a
// reviewer was shown; a candidate whose flow ledger still records undone
// required work is not a finished candidate, and resume-as-finisher's whole
// purpose is to finish it. Rung 4 (2026-08-24) certified with
// atom-documentation failed — the bounded documentation rounds gave up
// before the comment landed — and the frozen state made the failure
// unfixable by any resume. Person-gated stages (MaySatisfy false) never
// justify reopening: blocked-on-a-person is the CORRECT frozen state.
//
// It reports whether it reopened. Any refusal — wrong state, clean ledger,
// transition conflict — reports false with the cause, and the caller keeps
// the original freeze error.
func reopenPrematurelyCertifiedCandidate(
	ctx context.Context,
	repositories prematureCertificationReopener,
	taskID domain.TaskID,
) (bool, error) {
	task, err := repositories.GetTask(ctx, taskID)
	if err != nil {
		return false, err
	}
	if task.State != domain.TaskStateAwaitingReview {
		return false, nil
	}
	records, err := repositories.ListNewestPipelineStages(ctx, taskID)
	if err != nil {
		return false, err
	}
	var undone []string
	for _, record := range records {
		if record.State != pipeline.StateFailed &&
			record.State != pipeline.StateNotImplemented {
			continue
		}
		check, known := pipeline.CheckFor(record.Stage)
		if !known || !check.MaySatisfy {
			continue
		}
		undone = append(undone, record.Name)
	}
	if len(undone) == 0 {
		return false, nil
	}
	eventID, err := domain.NewEventID()
	if err != nil {
		return false, err
	}
	if _, err := repositories.TransitionTask(ctx, storage.TransitionTask{
		EventID:          eventID,
		TaskID:           taskID,
		ExpectedRevision: task.Revision,
		From:             domain.TaskStateAwaitingReview,
		To:               domain.TaskStateRunning,
		IdempotencyKey: fmt.Sprintf(
			"premature-certification-reopen:%s:%d", taskID, task.Revision),
	}); err != nil {
		return false, err
	}
	tracef("resume", "task %s reopened from awaiting-review: its own ledger "+
		"records undone required work (%s); certification was premature and "+
		"the resume finishes it", taskID, strings.Join(undone, ", "))
	return true, nil
}

// certifiedCandidateFreezeExecutor rechecks durable task state at the last
// boundary before a file mutation. The Run entry check prevents ordinary
// restarts; this check also stops a stale duplicate worker that was already
// alive when another execution froze the candidate.
type certifiedCandidateFreezeExecutor struct {
	inner  agentloop.ToolExecutor
	states candidateTaskStateReader
	taskID domain.TaskID
}

func (freeze certifiedCandidateFreezeExecutor) ExecuteTool(
	ctx context.Context,
	request executor.AuthorizedToolRequest,
) (executor.ToolResult, error) {
	// Tool names describe intent, not filesystem effects. Tests, builds, and
	// arbitrary commands execute repository-controlled code and can rewrite the
	// candidate just as surely as apply-edit. Consequently every tool execution
	// requires live mutation authority. Post-certification inspection runs on a
	// snapshot outside the agent tool surface.
	if err := requireActiveCandidate(ctx, freeze.states, freeze.taskID); err != nil {
		return executor.ToolResult{
			RequestID: request.Request.ID, SchemaVersion: executor.ToolSchemaVersion,
			State: "failed", StderrRedacted: "write refused: " + err.Error(),
		}, nil
	}
	return freeze.inner.ExecuteTool(ctx, request)
}

var _ agentloop.ToolExecutor = certifiedCandidateFreezeExecutor{}
