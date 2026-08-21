package coordinator

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/storage"
	"codeflux.dev/codeflux/internal/transport"
	"codeflux.dev/codeflux/internal/workspace"
)

const agentLiveResumeRootEnvironment = "CODEFLUX_AGENT_RESUME_ROOT"

// TestResumeRetainedAgentExecution is an opt-in operator recovery harness for
// a retained non-adaptive coding run. It resumes the same task/run/worktree;
// it never creates a replacement task or silently discards its history.
func TestResumeRetainedAgentExecution(t *testing.T) {
	if strings.TrimSpace(os.Getenv("CODEFLUX_LADDER")) == "" {
		t.Skip("set CODEFLUX_LADDER to opt in to a live provider resume")
	}
	root := strings.TrimSpace(os.Getenv(agentLiveResumeRootEnvironment))
	if root == "" {
		t.Skip("set " + agentLiveResumeRootEnvironment + " to resume one retained agent run")
	}
	if !filepath.IsAbs(root) {
		t.Fatal(agentLiveResumeRootEnvironment + " must be absolute")
	}
	key := ReadProviderKey(repositoryRootForTest(t))
	if key == "" && !usesCodexExecTransport() {
		t.Skip("no provider key or Codex exec transport")
	}
	runModels := &ladder{key: key}
	engine := resumeEscalatingEngineFixtureAt(t, runModels.models(), root)
	ctx, cancel := context.WithTimeout(t.Context(), 35*time.Minute)
	defer cancel()
	tasks, err := engine.repositories.Inspect(ctx, storage.InspectionQuery{Entity: storage.InspectTask, Limit: 2})
	if err != nil || len(tasks.Rows) != 1 {
		t.Fatalf("retained root must contain exactly one task: rows=%d err=%v", len(tasks.Rows), err)
	}
	runs, err := engine.repositories.Inspect(ctx, storage.InspectionQuery{Entity: storage.InspectRun, Limit: 2})
	if err != nil || len(runs.Rows) != 1 {
		t.Fatalf("retained root must contain exactly one run: rows=%d err=%v", len(runs.Rows), err)
	}
	taskID, err := domain.ParseTaskID(tasks.Rows[0].Fields["id"])
	if err != nil {
		t.Fatal(err)
	}
	runID, err := domain.ParseRunID(runs.Rows[0].Fields["id"])
	if err != nil {
		t.Fatal(err)
	}
	worktree := filepath.Join(root, "worktrees", engine.repositoryID.String(), taskID.String())
	if _, err := os.Stat(worktree); err != nil {
		t.Fatal(err)
	}
	control, err := engine.repositories.ReadTaskControl(ctx, taskID)
	if err != nil {
		t.Fatal(err)
	}
	if control.Disposition == storage.TaskControlRecovery {
		graphs, graphErr := engine.repositories.Inspect(ctx, storage.InspectionQuery{Entity: storage.InspectPlanningGraph, TaskID: taskID.String(), RunID: runID.String(), Limit: 2})
		if graphErr != nil {
			t.Fatal(graphErr)
		}
		if len(graphs.Rows) == 1 {
			resumeScope, scopeErr := engine.lifecycle.agent.(*AgentExecution).resolveScope(ctx, taskID)
			if scopeErr != nil {
				t.Fatal(scopeErr)
			}
			if epoch, epochErr := engine.repositories.LoadCurrentCanonicalRepairEpochByGraph(ctx, resumeScope.projectID, graphs.Rows[0].Fields["id"]); epochErr == nil {
				frontier, parseErr := strconv.ParseUint(graphs.Rows[0].Fields["current_revision"], 10, 64)
				if parseErr != nil {
					t.Fatal(parseErr)
				}
				eventID, eventErr := domain.NewEventID()
				if eventErr != nil {
					t.Fatal(eventErr)
				}
				control, err = engine.repositories.RecoverCanonicalPlanningRepairBoundary(ctx, storage.RecoverCanonicalPlanningRepairBoundary{
					EventID: eventID, TaskID: taskID, RunID: runID, ProjectID: epoch.Epoch.ProjectID, EpochID: epoch.Epoch.ID,
					GraphID: graphs.Rows[0].Fields["id"], FrontierRevision: frontier,
					ExpectedTaskRevision: control.TaskRevision, ExpectedRunRevision: control.RunRevision,
					ReasonRedacted: "operator authorized recovery of the exact retained canonical repair epoch",
					IdempotencyKey: fmt.Sprintf("operator-recover-canonical-repair-%s-%s-taskrev%d", runID, epoch.Epoch.ID, control.TaskRevision),
				})
				if err != nil {
					t.Fatalf("recover exact canonical planning repair boundary: %v", err)
				}
			} else if !errors.Is(epochErr, storage.ErrNotFound) {
				t.Fatal(epochErr)
			}
		}
	}
	if control.Disposition == storage.TaskControlRecovery {
		graphs, graphErr := engine.repositories.Inspect(ctx, storage.InspectionQuery{Entity: storage.InspectPlanningGraph, TaskID: taskID.String(), RunID: runID.String(), Limit: 2})
		if graphErr != nil {
			t.Fatal(graphErr)
		}
		if len(graphs.Rows) == 1 && graphs.Rows[0].Fields["state"] == "awaiting-final-review" {
			frontier, parseErr := strconv.ParseUint(graphs.Rows[0].Fields["current_revision"], 10, 64)
			if parseErr != nil {
				t.Fatal(parseErr)
			}
			eventID, eventErr := domain.NewEventID()
			if eventErr != nil {
				t.Fatal(eventErr)
			}
			control, err = engine.repositories.RecoverAwaitingPlanningReviewBoundary(ctx, storage.RecoverAwaitingPlanningReviewBoundary{EventID: eventID, TaskID: taskID, RunID: runID, GraphID: graphs.Rows[0].Fields["id"], FrontierRevision: frontier, ExpectedTaskRevision: control.TaskRevision, ExpectedRunRevision: control.RunRevision, ReasonRedacted: "operator authorized exact pending hostile planning review recovery", IdempotencyKey: fmt.Sprintf("operator-recover-awaiting-review-%s-r%d-taskrev%d", runID, frontier, control.TaskRevision)})
			if err != nil {
				t.Fatal(err)
			}
		}
	}
	if control.Disposition == storage.TaskControlRecovery {
		assessment, assessmentErr := engine.repositories.GetCurrentRecoveryAssessment(ctx, taskID, control.TaskRevision)
		if assessmentErr != nil {
			t.Fatal(assessmentErr)
		}
		command := transport.RecoveryPatchCommand{
			TaskID: taskID, ExpectedRevision: control.TaskRevision,
			ReasonRedacted: "operator authorized exact retained R101 candidate recovery",
			IdempotencyKey: fmt.Sprintf("operator-recover-r101-%s-taskrev%d", runID, control.TaskRevision),
		}
		switch assessment.Classification {
		case storage.RecoveryClassificationReconcile:
			if _, err = engine.application.recoveryDecisions.ReconcileTaskRecovery(ctx, command); err != nil {
				t.Fatal(err)
			}
		case storage.RecoveryClassificationSafeResume:
			if _, err = engine.application.recoveryDecisions.SafeResumeTaskRecovery(ctx, command); err != nil {
				t.Fatal(err)
			}
		default:
			digest, digestErr := workspace.ProducedTreeSHA256(worktree)
			if digestErr != nil {
				t.Fatal(digestErr)
			}
			eventID, eventErr := domain.NewEventID()
			if eventErr != nil {
				t.Fatal(eventErr)
			}
			control, err = engine.repositories.RecoverStoppedExecutionBoundary(ctx, storage.RecoverStoppedExecutionBoundary{
				EventID: eventID, TaskID: taskID, RunID: runID,
				ExpectedTaskRevision: control.TaskRevision, ExpectedRunRevision: control.RunRevision,
				ProducedTreeSHA256: digest,
				ReasonRedacted:     "operator authorized exact retained R101 stopped execution recovery",
				IdempotencyKey:     fmt.Sprintf("operator-recover-stopped-r101-%s-taskrev%d", runID, control.TaskRevision),
			})
			if err != nil {
				t.Fatalf("recover stopped execution (%s findings=%s): %v", assessment.Classification, assessment.FindingsJSON, err)
			}
		}
		control, err = engine.repositories.ReadTaskControl(ctx, taskID)
		if err != nil {
			t.Fatal(err)
		}
	}
	if control.Disposition == storage.TaskControlPaused {
		eventID, eventErr := domain.NewEventID()
		if eventErr != nil {
			t.Fatal(eventErr)
		}
		control, err = engine.repositories.ResumeControlledTask(ctx, storage.ResumeControlledTask{
			EventID: eventID, TaskID: taskID, RunID: runID,
			ExpectedTaskRevision: control.TaskRevision, ExpectedRunRevision: control.RunRevision,
			IdempotencyKey: fmt.Sprintf("operator-resume-%s-taskrev%d", runID, control.TaskRevision),
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	if control.Disposition != storage.TaskControlActive {
		t.Fatalf("retained task is not safely resumable: %s", control.Disposition)
	}
	planRevision, err := engine.repositories.GetCurrentPlanRevision(ctx, taskID)
	if err != nil && !errors.Is(err, storage.ErrNotFound) {
		t.Fatal(err)
	}
	if err == nil && planRevision.ApprovalID == nil {
		approvalID, approvalErr := domain.NewApprovalID()
		if approvalErr != nil {
			t.Fatal(approvalErr)
		}
		approval, approvalErr := engine.repositories.CreateApproval(ctx, storage.CreateApproval{
			ID: approvalID, TaskID: taskID, Scope: storage.PlanApprovalScope(planRevision),
			RequestReason:  "operator authorized exact retained R101 plan for fresh final-tree verification",
			IdempotencyKey: fmt.Sprintf("operator-recovered-plan-approval:%s:%d", taskID, planRevision.Revision),
		})
		if approvalErr != nil {
			t.Fatal(approvalErr)
		}
		approval, approvalErr = engine.repositories.ResolveApproval(ctx, storage.ResolveApproval{
			ID: approval.ID, ExpectedRevision: approval.Revision,
			To:               domain.ApprovalRequestStateGranted,
			ResolutionReason: "user directed the retained R101 candidate to completion with fresh validation",
		})
		if approvalErr != nil {
			t.Fatal(approvalErr)
		}
		if _, approvalErr = engine.repositories.ApprovePlanRevision(ctx, storage.ApprovePlanRevision{
			TaskID: taskID, PlanRevision: planRevision.Revision, ApprovalID: approval.ID,
			IdempotencyKey: fmt.Sprintf("operator-recovered-plan-binding:%s:%d", taskID, planRevision.Revision),
		}); approvalErr != nil {
			t.Fatal(approvalErr)
		}
	}
	lease, err := engine.repositories.AcquireWorkerLease(ctx, storage.AcquireWorkerLease{
		ID:     fmt.Sprintf("lease-agent-resume-%s-%d", runID, time.Now().UnixNano()),
		TaskID: taskID, RunID: runID, ProtocolVersion: 1, ToolSchemaVersion: 1,
		WorktreePath: worktree, Endpoint: "http://" + engine.application.Address(),
		SessionTokenSHA256: strings.Repeat("b", 64),
	})
	if err != nil {
		t.Fatal(err)
	}
	lease, err = engine.repositories.RecordWorkerProcessStarted(ctx, storage.RecordWorkerProcessStarted{ID: lease.ID, ExpectedRevision: lease.Revision, ProcessID: os.Getpid()})
	if err != nil {
		t.Fatal(err)
	}
	lease, err = engine.repositories.RecordWorkerHeartbeat(ctx, storage.RecordWorkerHeartbeat{ID: lease.ID, ExpectedRevision: lease.Revision, Sequence: 1, State: storage.WorkerLeaseRunning, ProcessID: os.Getpid(), ObservedAt: time.Now().UTC()})
	if err != nil {
		t.Fatal(err)
	}
	runCtx, cancelRun := context.WithCancel(ctx)
	defer cancelRun()
	heartbeatCtx, stopHeartbeat := context.WithCancel(runCtx)
	type heartbeatResult struct {
		lease storage.WorkerLease
		err   error
	}
	done := make(chan heartbeatResult, 1)
	go func(current storage.WorkerLease) {
		ticker := time.NewTicker(5 * time.Second)
		defer ticker.Stop()
		sequence := uint64(1)
		for {
			select {
			case <-heartbeatCtx.Done():
				done <- heartbeatResult{lease: current}
				return
			case now := <-ticker.C:
				sequence++
				next, heartbeatErr := engine.repositories.RecordWorkerHeartbeat(context.Background(), storage.RecordWorkerHeartbeat{ID: current.ID, ExpectedRevision: current.Revision, Sequence: sequence, State: storage.WorkerLeaseRunning, ProcessID: os.Getpid(), ObservedAt: now.UTC()})
				if heartbeatErr != nil {
					cancelRun()
					done <- heartbeatResult{lease: current, err: heartbeatErr}
					return
				}
				current = next
			}
		}
	}(lease)
	agent := engine.lifecycle.agent.(*AgentExecution)
	var runErr error
	for continuation := 0; continuation < 4; continuation++ {
		runErr = agent.Run(runCtx, taskID, runID)
		if runErr != nil {
			break
		}
		state, stateErr := engine.repositories.ReadTaskControl(runCtx, taskID)
		if stateErr != nil {
			runErr = stateErr
			break
		}
		if state.TaskState == domain.TaskStateAwaitingReview {
			break
		}
		if state.Disposition != storage.TaskControlActive {
			runErr = fmt.Errorf("continuation stopped at %s", state.Disposition)
			break
		}
	}
	stopHeartbeat()
	heartbeat := <-done
	lease = heartbeat.lease
	terminal := storage.WorkerLeaseExited
	exitCode := 0
	if runErr != nil {
		terminal, exitCode = storage.WorkerLeaseCrashed, 1
	}
	_, finishErr := engine.repositories.FinishWorkerLease(context.Background(), storage.FinishWorkerLease{ID: lease.ID, ExpectedRevision: lease.Revision, State: terminal, ExitCode: &exitCode})
	if runErr != nil || heartbeat.err != nil || finishErr != nil {
		t.Fatalf("resume run=%v heartbeat=%v finish=%v", runErr, heartbeat.err, finishErr)
	}
	after, err := engine.repositories.ReadTaskControl(ctx, taskID)
	if err != nil {
		t.Fatal(err)
	}
	if after.TaskState != domain.TaskStateAwaitingReview {
		t.Fatalf("retained run did not reach awaiting-review: disposition=%s task=%s run=%s", after.Disposition, after.TaskState, after.RunState)
	}
}
