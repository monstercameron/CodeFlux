package coordinator

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"codeflux.dev/codeflux/internal/codexmodel"
	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/storage"
	"codeflux.dev/codeflux/internal/workspace"
)

const adaptivePlanningResumeRootEnvironment = "CODEFLUX_ADAPTIVE_PLANNING_RESUME_ROOT"
const adaptivePlanningReviewOnlyEnvironment = "CODEFLUX_ADAPTIVE_PLANNING_REVIEW_ONLY"
const adaptivePlanningSealVerificationEnvironment = "CODEFLUX_ADAPTIVE_PLANNING_SEAL_VERIFICATION"
const adaptivePlanningRequestRepairEnvironment = "CODEFLUX_ADAPTIVE_PLANNING_REQUEST_REPAIR"
const adaptivePlanningReviewJSONEnvironment = "CODEFLUX_ADAPTIVE_PLANNING_REVIEW_JSON"

type retainedHostileReviewSpec struct {
	ProtocolVersion  string                                `json:"protocol_version"`
	GraphID          string                                `json:"graph_id"`
	TaskID           string                                `json:"task_id"`
	RunID            string                                `json:"run_id"`
	FrontierRevision uint64                                `json:"frontier_revision"`
	PhaseTurnID      string                                `json:"phase_turn_id"`
	ReviewID         string                                `json:"review_id"`
	ReviewerLineage  string                                `json:"reviewer_lineage"`
	Status           string                                `json:"status"`
	Report           string                                `json:"report"`
	Findings         []storage.RecordPlanningHostileReview `json:"findings"`
}

// retainedReviewForExactFrontier deliberately has no rung-specific defaults.
// A cleared review may use the compact opt-in because its identity is derived
// entirely from the retained frontier. A blocked review carries substantive
// authority and therefore must be supplied as an exact, versioned envelope.
// This prevents an older rung's findings or lineage from becoming inputs to a
// later deterministic repair merely because this live harness remembered them.
func retainedReviewForExactFrontier(
	t *testing.T,
	graph map[string]string,
	taskID domain.TaskID,
	runID domain.RunID,
	frontier uint64,
	accepted map[string]string,
) (status, report, reviewID, lineage string, findings []storage.RecordPlanningHostileReview) {
	t.Helper()
	if strings.EqualFold(strings.TrimSpace(os.Getenv(adaptivePlanningReviewOnlyEnvironment)), "cleared") {
		identity := textSHA(strings.Join([]string{
			graph["id"], taskID.String(), runID.String(), strconv.FormatUint(frontier, 10), accepted["id"],
		}, "\x00"))
		return "cleared",
			"Operator-attested independent hostile review cleared the exact retained adaptive planning frontier for one successor phase.",
			fmt.Sprintf("hostile-review-%s-r%d-cleared", identity[:16], frontier),
			"retained-frontier-hostile-review/v1", nil
	}
	raw := strings.TrimSpace(os.Getenv(adaptivePlanningReviewJSONEnvironment))
	if raw == "" {
		t.Fatalf("set %s=cleared for an exact clearance or supply %s with a versioned exact-frontier review", adaptivePlanningReviewOnlyEnvironment, adaptivePlanningReviewJSONEnvironment)
	}
	var spec retainedHostileReviewSpec
	if err := json.Unmarshal([]byte(raw), &spec); err != nil {
		t.Fatalf("decode %s: %v", adaptivePlanningReviewJSONEnvironment, err)
	}
	if spec.ProtocolVersion != "hostile-review/v1" ||
		spec.GraphID != graph["id"] || spec.TaskID != taskID.String() ||
		spec.RunID != runID.String() || spec.FrontierRevision != frontier ||
		spec.PhaseTurnID != accepted["id"] {
		t.Fatalf("%s is not bound to the exact retained graph/task/run/frontier/turn", adaptivePlanningReviewJSONEnvironment)
	}
	if spec.Status != "cleared" && spec.Status != "blocked" {
		t.Fatalf("%s status must be cleared or blocked", adaptivePlanningReviewJSONEnvironment)
	}
	if strings.TrimSpace(spec.ReviewID) == "" || strings.TrimSpace(spec.ReviewerLineage) == "" || strings.TrimSpace(spec.Report) == "" {
		t.Fatalf("%s requires review_id, reviewer_lineage, and report", adaptivePlanningReviewJSONEnvironment)
	}
	if spec.Status == "cleared" && len(spec.Findings) != 0 {
		t.Fatalf("a cleared exact-frontier review cannot carry blocking findings")
	}
	if spec.Status == "blocked" && len(spec.Findings) == 0 {
		t.Fatalf("a blocked exact-frontier review requires at least one finding")
	}
	for index := range spec.Findings {
		finding := &spec.Findings[index]
		// Linkage is coordinator-owned even though finding substance is operator
		// supplied. Foreign linkage is rejected instead of silently rewritten.
		if finding.GraphID != spec.GraphID || finding.FrontierRevision != frontier ||
			finding.PhaseTurnID != spec.PhaseTurnID || finding.PhaseReviewID != spec.ReviewID {
			t.Fatalf("finding %d is not bound to the exact review frontier", index+1)
		}
	}
	return spec.Status, spec.Report, spec.ReviewID, spec.ReviewerLineage, spec.Findings
}

// TestResumeRetainedAdaptivePlanningFrontier is the deliberately opt-in paid
// harness for advancing one already-retained adaptive planning graph by one
// independently reviewed phase. It exists separately from the ladder because
// a staged planner must resume the same run and graph; starting the rung again
// would manufacture a second source of planning truth.
func TestResumeRetainedAdaptivePlanningFrontier(t *testing.T) {
	if strings.TrimSpace(os.Getenv("CODEFLUX_LADDER")) == "" {
		t.Skip("set CODEFLUX_LADDER to opt in to a live provider resume")
	}
	if strings.TrimSpace(os.Getenv(adaptivePlanningStageAuditEnvironment)) == "" {
		t.Setenv(adaptivePlanningStageAuditEnvironment, "semantics")
	}
	root := strings.TrimSpace(os.Getenv(adaptivePlanningResumeRootEnvironment))
	if root == "" {
		t.Skip("set " + adaptivePlanningResumeRootEnvironment + " to resume one retained adaptive frontier")
	}
	if !filepath.IsAbs(root) {
		t.Fatal(adaptivePlanningResumeRootEnvironment + " must be absolute")
	}
	artifactRoot := filepath.Join(repositoryRootForTest(t), ".artifacts")
	relative, err := filepath.Rel(artifactRoot, root)
	if err != nil || relative == ".." || strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
		t.Fatalf("resume root must be retained beneath %s", artifactRoot)
	}
	for _, required := range []string{"codeflux.sqlite3", "repo"} {
		if _, err := os.Stat(filepath.Join(root, required)); err != nil {
			t.Fatalf("retained root is incomplete: %s: %v", required, err)
		}
	}
	audit, err := codexmodel.PromptAuditFromEnvironment()
	if err != nil {
		t.Fatal(err)
	}
	if audit == nil || audit.MaximumNewTurns < 1 {
		t.Fatal("retained adaptive resume requires a positive prompt audit boundary")
	}
	key := ReadProviderKey(repositoryRootForTest(t))
	if key == "" && !usesCodexExecTransport() {
		t.Skip("no provider key or Codex exec transport")
	}
	run := &ladder{key: key, promptAudit: audit}
	engine := resumeEscalatingEngineFixtureAt(t, run.models(), root)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Minute)
	defer cancel()

	graphs, err := engine.repositories.Inspect(ctx, storage.InspectionQuery{
		Entity: storage.InspectPlanningGraph, Limit: 2,
	})
	if err != nil || len(graphs.Rows) != 1 {
		t.Fatalf("retained root must contain exactly one planning graph: rows=%d err=%v", len(graphs.Rows), err)
	}
	graph := graphs.Rows[0].Fields
	taskID, err := domain.ParseTaskID(graph["task_id"])
	if err != nil {
		t.Fatal(err)
	}
	runID, err := domain.ParseRunID(graph["run_id"])
	if err != nil {
		t.Fatal(err)
	}
	frontier, err := strconv.ParseUint(graph["current_revision"], 10, 64)
	if err != nil {
		t.Fatalf("parse current planning revision: %v", err)
	}
	turns, err := engine.repositories.Inspect(ctx, storage.InspectionQuery{
		Entity: storage.InspectPlanningPhaseTurn, TaskID: taskID.String(),
		RunID: runID.String(), Limit: 128,
	})
	if err != nil {
		t.Fatal(err)
	}
	if graph["state"] == "compiled" {
		if strings.TrimSpace(os.Getenv(adaptivePlanningRequestRepairEnvironment)) != "" {
			t.Fatal(adaptivePlanningRequestRepairEnvironment + " no longer accepts " +
				"embedded rung-specific authority; record the exact task review decision " +
				"through the review command, then resume this frontier")
		}
		control, controlErr := engine.repositories.ReadTaskControl(ctx, taskID)
		if controlErr != nil {
			t.Fatal(controlErr)
		}
		worktree := filepath.Join(root, "worktrees", engine.repositoryID.String(), taskID.String())
		if control.TaskState == domain.TaskStateFailed && control.RunState == domain.RunStateFailed {
			digest, digestErr := workspace.ProducedTreeSHA256(worktree)
			if digestErr != nil {
				t.Fatal(digestErr)
			}
			eventID, eventErr := domain.NewEventID()
			if eventErr != nil {
				t.Fatal(eventErr)
			}
			control, controlErr = engine.repositories.RecoverStoppedExecutionBoundary(ctx, storage.RecoverStoppedExecutionBoundary{EventID: eventID, TaskID: taskID, RunID: runID, ExpectedTaskRevision: control.TaskRevision, ExpectedRunRevision: control.RunRevision, ProducedTreeSHA256: digest, ReasonRedacted: "operator authorized exact repaired failed tree for full revalidation", IdempotencyKey: fmt.Sprintf("recover-failed-tree-%s-%s", runID, digest)})
			if controlErr != nil {
				t.Fatal(controlErr)
			}
		}
		if control.Disposition == storage.TaskControlRecovery {
			eventID, eventErr := domain.NewEventID()
			if eventErr != nil {
				t.Fatal(eventErr)
			}
			control, controlErr = engine.repositories.RecoverCompiledPlanningBoundary(ctx, storage.RecoverCompiledPlanningBoundary{EventID: eventID, TaskID: taskID, RunID: runID, GraphID: graph["id"], FrontierRevision: frontier, ExpectedTaskRevision: control.TaskRevision, ExpectedRunRevision: control.RunRevision, ReasonRedacted: "operator authorized exact sealed compiled planning recovery", IdempotencyKey: fmt.Sprintf("recover-compiled-%s-r%d-taskrev%d", graph["id"], frontier, control.TaskRevision)})
			if controlErr != nil {
				t.Fatal(controlErr)
			}
		}
		if control.Disposition == storage.TaskControlPaused {
			eventID, eventErr := domain.NewEventID()
			if eventErr != nil {
				t.Fatal(eventErr)
			}
			control, controlErr = engine.repositories.ResumeControlledTask(ctx, storage.ResumeControlledTask{EventID: eventID, TaskID: taskID, RunID: runID, ExpectedTaskRevision: control.TaskRevision, ExpectedRunRevision: control.RunRevision, IdempotencyKey: fmt.Sprintf("resume-compiled-%s-r%d-taskrev%d", graph["id"], frontier, control.TaskRevision)})
			if controlErr != nil {
				t.Fatal(controlErr)
			}
		}
		// This harness invokes AgentExecution in-process, so it must retain the
		// same durable ownership a real worker would hold. Without a lease the
		// application's recovery monitor correctly quarantines the running pair
		// mid-finalization, leaving a fully verified rung recovery-required.
		leaseID := fmt.Sprintf("lease-live-resume-%s-%d", runID, time.Now().UnixNano())
		lease, leaseErr := engine.repositories.AcquireWorkerLease(ctx, storage.AcquireWorkerLease{
			ID: leaseID, TaskID: taskID, RunID: runID,
			ProtocolVersion: 1, ToolSchemaVersion: 1, WorktreePath: worktree,
			Endpoint:           "http://" + engine.application.Address(),
			SessionTokenSHA256: strings.Repeat("a", 64),
		})
		if leaseErr != nil {
			t.Fatal(leaseErr)
		}
		lease, leaseErr = engine.repositories.RecordWorkerProcessStarted(ctx, storage.RecordWorkerProcessStarted{
			ID: lease.ID, ExpectedRevision: lease.Revision, ProcessID: os.Getpid(),
		})
		if leaseErr != nil {
			t.Fatal(leaseErr)
		}
		lease, leaseErr = engine.repositories.RecordWorkerHeartbeat(ctx, storage.RecordWorkerHeartbeat{
			ID: lease.ID, ExpectedRevision: lease.Revision, Sequence: 1,
			State: storage.WorkerLeaseRunning, ProcessID: os.Getpid(), ObservedAt: time.Now().UTC(),
		})
		if leaseErr != nil {
			t.Fatal(leaseErr)
		}
		// The compiled coding run gets its own deadline rather than the
		// 5-minute inspection budget. attemptStartReserve holds back a full
		// model-loop plus finalisation (4 minutes), so under the shared
		// 5-minute ctx exactly one attempt could ever start: rung 144's
		// compile failure ended the run not because repair was impossible but
		// because the reserve refused attempt two with the deadline this
		// harness had set.
		//
		// Ninety minutes, not thirty: five windows in a row lost verified
		// late-attempt work to the deadline's checkpoint restore — the model
		// wrote the demanded artifacts in the window's tail, the deadline cut
		// the attempt before its validation could capture, and the next
		// window started from the wiped tree. A window long enough for the
		// whole repair arc removes the race instead of re-running it.
		runCtx, cancelRun := context.WithTimeout(t.Context(), 90*time.Minute)
		defer cancelRun()
		heartbeatCtx, stopHeartbeat := context.WithCancel(runCtx)
		type heartbeatResult struct {
			lease storage.WorkerLease
			err   error
		}
		heartbeatDone := make(chan heartbeatResult, 1)
		go func(current storage.WorkerLease) {
			ticker := time.NewTicker(5 * time.Second)
			defer ticker.Stop()
			sequence := uint64(1)
			for {
				select {
				case <-heartbeatCtx.Done():
					heartbeatDone <- heartbeatResult{lease: current}
					return
				case observed := <-ticker.C:
					sequence++
					next, heartbeatErr := engine.repositories.RecordWorkerHeartbeat(context.WithoutCancel(ctx), storage.RecordWorkerHeartbeat{
						ID: current.ID, ExpectedRevision: current.Revision, Sequence: sequence,
						State: storage.WorkerLeaseRunning, ProcessID: os.Getpid(), ObservedAt: observed.UTC(),
					})
					if heartbeatErr != nil {
						cancelRun()
						heartbeatDone <- heartbeatResult{lease: current, err: heartbeatErr}
						return
					}
					current = next
				}
			}
		}(lease)
		agent, ok := engine.lifecycle.agent.(*AgentExecution)
		if !ok {
			t.Fatal("application did not retain its adaptive agent execution")
		}
		runErr := agent.Run(runCtx, taskID, runID)
		stopHeartbeat()
		heartbeat := <-heartbeatDone
		lease = heartbeat.lease
		exitCode := 0
		finishState := storage.WorkerLeaseExited
		if runErr != nil || heartbeat.err != nil {
			exitCode = 1
			finishState = storage.WorkerLeaseCrashed
		}
		_, finishErr := engine.repositories.FinishWorkerLease(context.WithoutCancel(ctx), storage.FinishWorkerLease{
			ID: lease.ID, ExpectedRevision: lease.Revision, State: finishState, ExitCode: &exitCode,
		})
		if heartbeat.err != nil || finishErr != nil {
			t.Fatalf("worker ownership failed: heartbeat=%v finish=%v run=%v", heartbeat.err, finishErr, runErr)
		}
		if runErr != nil {
			t.Fatalf("run compiled adaptive implementation: %v", runErr)
		}
		t.Logf("ran sealed compiled graph %s revision %d through coding pipeline", graph["id"], frontier)
		return
	}
	var accepted map[string]string
	var rejected map[string]string
	for _, row := range turns.Rows {
		if row.Fields["accepted_revision"] == strconv.FormatUint(frontier, 10) {
			if accepted != nil {
				// A strict canonical promotion may have several authenticated
				// contributing repair turns. They are not competing producers: each
				// is bound to the same atomic promotion and carries repair authority.
				// Keep one exact turn as the legacy review bridge and reject multiple
				// ordinary phase producers.
				if accepted["repair_review_id"] == "" || row.Fields["repair_review_id"] == "" || accepted["phase"] != row.Fields["phase"] {
					t.Fatalf("frontier %d has multiple unrelated accepted turns", frontier)
				}
				continue
			}
			accepted = row.Fields
		}
		if row.Fields["state"] == "rejected" && row.Fields["predecessor_revision"] == strconv.FormatUint(frontier, 10) {
			rejected = row.Fields
		}
	}
	if accepted == nil {
		if rejected != nil {
			control, controlErr := engine.repositories.ReadTaskControl(ctx, taskID)
			if controlErr != nil {
				t.Fatal(controlErr)
			}
			if control.Disposition == storage.TaskControlRecovery {
				eventID, eventErr := domain.NewEventID()
				if eventErr != nil {
					t.Fatal(eventErr)
				}
				control, controlErr = engine.repositories.RecoverRejectedPlanningBoundary(ctx, storage.RecoverRejectedPlanningBoundary{EventID: eventID, TaskID: taskID, RunID: runID, GraphID: graph["id"], FrontierRevision: frontier, PhaseTurnID: rejected["id"], ExpectedTaskRevision: control.TaskRevision, ExpectedRunRevision: control.RunRevision, ReasonRedacted: "operator authorized recovery of exact fully retained rejected planning turn", IdempotencyKey: fmt.Sprintf("recover-rejected-planning-%s-r%d-%s-taskrev%d", graph["id"], frontier, rejected["id"], control.TaskRevision)})
				if controlErr != nil {
					t.Fatal(controlErr)
				}
			}
			if control.Disposition != storage.TaskControlPaused {
				t.Fatalf("rejected planning boundary did not recover to paused: %s", control.Disposition)
			}
			eventID, eventErr := domain.NewEventID()
			if eventErr != nil {
				t.Fatal(eventErr)
			}
			if _, controlErr = engine.repositories.ResumeControlledTask(ctx, storage.ResumeControlledTask{EventID: eventID, TaskID: taskID, RunID: runID, ExpectedTaskRevision: control.TaskRevision, ExpectedRunRevision: control.RunRevision, IdempotencyKey: fmt.Sprintf("resume-rejected-planning-%s-r%d-%s-taskrev%d", graph["id"], frontier, rejected["id"], control.TaskRevision)}); controlErr != nil {
				t.Fatal(controlErr)
			}
			agent := engine.lifecycle.agent.(*AgentExecution)
			if runErr := agent.Run(ctx, taskID, runID); runErr != nil {
				t.Fatal(runErr)
			}
			after, afterErr := engine.repositories.ReadTaskControl(ctx, taskID)
			if afterErr == nil && after.Disposition == storage.TaskControlActive {
				pauseScope, scopeErr := agent.resolveScope(ctx, taskID)
				if scopeErr != nil {
					t.Fatalf("resolve rejected retry scope: %v", scopeErr)
				}
				if pauseErr := agent.pauseForAdaptivePlanningReview(ctx, pauseScope, taskID, runID); pauseErr != nil {
					t.Fatalf("pause rejected interface retry: %v", pauseErr)
				}
				after, afterErr = engine.repositories.ReadTaskControl(ctx, taskID)
			}
			if afterErr != nil || after.Disposition != storage.TaskControlPaused {
				t.Fatalf("rejected interface retry did not stop at controlled pause: disposition=%s err=%v", after.Disposition, afterErr)
			}
			t.Logf("retained rejected %s turn %s retried on the same graph/frontier", rejected["phase"], rejected["id"])
			return
		}
		sealed, loadErr := engine.repositories.LoadSealedVerificationExecutionResume(ctx, graph["id"], taskID, runID)
		if loadErr != nil {
			t.Fatalf("frontier %d has no exact accepted producer turn: %v", frontier, loadErr)
		}
		control, controlErr := engine.repositories.ReadTaskControl(ctx, taskID)
		if controlErr != nil {
			t.Fatal(controlErr)
		}
		if control.Disposition == storage.TaskControlRecovery {
			eventID, eventErr := domain.NewEventID()
			if eventErr != nil {
				t.Fatal(eventErr)
			}
			control, controlErr = engine.repositories.RecoverSealedVerificationBoundary(ctx, storage.RecoverSealedVerificationBoundary{EventID: eventID, TaskID: taskID, RunID: runID, GraphID: graph["id"], FrontierRevision: sealed.Revision, ExpectedTaskRevision: control.TaskRevision, ExpectedRunRevision: control.RunRevision, ReasonRedacted: "operator authorized recovery of exact sealed verification promotion", IdempotencyKey: fmt.Sprintf("recover-sealed-verification-%s-r%d-taskrev%d", graph["id"], sealed.Revision, control.TaskRevision)})
			if controlErr != nil {
				t.Fatal(controlErr)
			}
		}
		if control.Disposition == storage.TaskControlPaused {
			eventID, eventErr := domain.NewEventID()
			if eventErr != nil {
				t.Fatal(eventErr)
			}
			control, controlErr = engine.repositories.ResumeControlledTask(ctx, storage.ResumeControlledTask{EventID: eventID, TaskID: taskID, RunID: runID, ExpectedTaskRevision: control.TaskRevision, ExpectedRunRevision: control.RunRevision, IdempotencyKey: fmt.Sprintf("resume-sealed-verification-%s-r%d", graph["id"], sealed.Revision)})
			if controlErr != nil {
				t.Fatal(controlErr)
			}
		}
		agent := engine.lifecycle.agent.(*AgentExecution)
		report, executionErr := agent.runAdaptivePlanningExecutionPhase(ctx, graph["id"], sealed)
		if executionErr != nil {
			t.Fatalf("compile execution phase: %v", executionErr)
		}
		pauseScope, scopeErr := agent.resolveScope(ctx, taskID)
		if scopeErr != nil {
			t.Fatalf("resolve execution pause scope: %v", scopeErr)
		}
		if pauseErr := agent.pauseForAdaptivePlanningReview(ctx, pauseScope, taskID, runID); pauseErr != nil {
			t.Fatalf("pause compiled plan: %v", pauseErr)
		}
		t.Log(report)
		return
	}
	if accepted["phase"] != "interface" && accepted["phase"] != "semantics" && accepted["phase"] != "architecture" && accepted["phase"] != "behavior" && accepted["phase"] != "verification" && accepted["phase"] != "execution" {
		t.Fatalf("refusing to advance: current accepted frontier is phase %q", accepted["phase"])
	}
	// A sealed review already retained for this exact graph/frontier/turn is
	// the review authority. Requiring an operator to restate its full finding
	// payload just to resume the repair epoch creates a second, potentially
	// divergent source of truth. Only an unreviewed frontier accepts the
	// explicit operator envelope below.
	reviews, inspectErr := engine.repositories.Inspect(ctx, storage.InspectionQuery{Entity: storage.InspectPlanningPhaseReview, TaskID: taskID.String(), RunID: runID.String(), Limit: 128})
	if inspectErr != nil {
		t.Fatal(inspectErr)
	}
	reviewID := ""
	for _, row := range reviews.Rows {
		if row.Fields["frontier_revision"] == strconv.FormatUint(frontier, 10) && row.Fields["phase_turn_id"] == accepted["id"] {
			if reviewID != "" && reviewID != row.Fields["id"] {
				t.Fatalf("frontier %d has multiple sealed review identities", frontier)
			}
			reviewID = row.Fields["id"]
		}
	}
	if reviewID == "" {
		reviewStatus, report, suppliedReviewID, reviewerLineage, findings := retainedReviewForExactFrontier(
			t, graph, taskID, runID, frontier, accepted,
		)
		reviewID = suppliedReviewID
		reviewErr := engine.repositories.RecordSealedPlanningPhaseReview(ctx,
			storage.RecordSealedPlanningPhaseReview{Review: storage.RecordPlanningPhaseReview{
				ID: reviewID, GraphID: graph["id"], FrontierRevision: frontier,
				PhaseTurnID: accepted["id"], ReviewerIdentifier: "carson-hostile-review",
				ReviewerProvider: "operator-attested", ReviewerLineage: reviewerLineage,
				ReviewerRank: 3, Status: reviewStatus, ReportSHA256: textSHA(report),
				ReportRedacted: report,
			}, Findings: findings})
		if reviewErr != nil {
			t.Fatalf("seal interface review: %v", reviewErr)
		}
	}
	if strings.EqualFold(strings.TrimSpace(os.Getenv(adaptivePlanningReviewOnlyEnvironment)), "cleared") {
		if strings.EqualFold(strings.TrimSpace(os.Getenv(adaptivePlanningSealVerificationEnvironment)), "1") {
			control, controlErr := engine.repositories.ReadTaskControl(ctx, taskID)
			if controlErr != nil {
				t.Fatal(controlErr)
			}
			if control.Disposition == storage.TaskControlRecovery {
				eventID, eventErr := domain.NewEventID()
				if eventErr != nil {
					t.Fatal(eventErr)
				}
				control, controlErr = engine.repositories.RecoverReviewedPlanningBoundary(ctx, storage.RecoverReviewedPlanningBoundary{EventID: eventID, TaskID: taskID, RunID: runID, GraphID: graph["id"], FrontierRevision: frontier, PhaseTurnID: accepted["id"], PhaseReviewID: reviewID, ExpectedTaskRevision: control.TaskRevision, ExpectedRunRevision: control.RunRevision, ReasonRedacted: "operator authorized recovery of the exact sealed verification review boundary", IdempotencyKey: fmt.Sprintf("recover-reviewed-verification-%s-r%d-taskrev%d", graph["id"], frontier, control.TaskRevision)})
				if controlErr != nil {
					t.Fatal(controlErr)
				}
			}
			sealed, sealErr := engine.repositories.SealPlanningVerificationFrontier(ctx, graph["id"], frontier, 1, fmt.Sprintf("verification-acceptance-r%d", frontier), fmt.Sprintf("verification-properties-r%d", frontier))
			if sealErr != nil {
				t.Fatalf("seal verification frontier: %v", sealErr)
			}
			control, controlErr = engine.repositories.ReadTaskControl(ctx, taskID)
			if controlErr != nil {
				t.Fatal(controlErr)
			}
			if control.Disposition == storage.TaskControlPaused {
				eventID, eventErr := domain.NewEventID()
				if eventErr != nil {
					t.Fatal(eventErr)
				}
				control, controlErr = engine.repositories.ResumeControlledTask(ctx, storage.ResumeControlledTask{EventID: eventID, TaskID: taskID, RunID: runID, ExpectedTaskRevision: control.TaskRevision, ExpectedRunRevision: control.RunRevision, IdempotencyKey: fmt.Sprintf("resume-sealed-verification-%s-r%d", graph["id"], sealed.Revision)})
				if controlErr != nil {
					t.Fatal(controlErr)
				}
			}
			agent := engine.lifecycle.agent.(*AgentExecution)
			report, executionErr := agent.runAdaptivePlanningExecutionPhase(ctx, graph["id"], sealed)
			if executionErr != nil {
				t.Fatalf("compile execution phase: %v", executionErr)
			}
			pauseScope, scopeErr := agent.resolveScope(ctx, taskID)
			if scopeErr != nil {
				t.Fatalf("resolve compiled-plan pause scope: %v", scopeErr)
			}
			if pauseErr := agent.pauseForAdaptivePlanningReview(ctx, pauseScope, taskID, runID); pauseErr != nil {
				t.Fatalf("pause compiled plan: %v", pauseErr)
			}
			t.Log(report)
			return
		}
		t.Logf("sealed independent clearance for graph %s revision %d", graph["id"], frontier)
		return
	}

	control, err := engine.repositories.ReadTaskControl(ctx, taskID)
	if err != nil {
		t.Fatal(err)
	}
	if control.Disposition == storage.TaskControlRecovery {
		// A timed-out live harness may leave an exact canonical repair epoch as
		// the newest checkpoint. Close only an unanswered provider turn and its
		// owning attempt, then recover that epoch instead of misclassifying it as
		// a checkpoint-free legacy review boundary.
		resumeScope, scopeErr := engine.lifecycle.agent.(*AgentExecution).resolveScope(ctx, taskID)
		if scopeErr != nil {
			t.Fatal(scopeErr)
		}
		if epoch, epochErr := engine.repositories.LoadCurrentCanonicalRepairEpochByGraph(ctx, resumeScope.projectID, graph["id"]); epochErr == nil {
			if work, workErr := engine.repositories.LoadNextCanonicalRepairWork(ctx, epoch.Epoch.ProjectID, epoch.Epoch.ID); workErr == nil && work.CurrentAttemptID != nil && len(work.LiveTurnIDs) != 0 {
				for _, liveTurnID := range work.LiveTurnIDs {
					_ = engine.repositories.AbandonPlanningPhaseDispatch(ctx, storage.RejectPlanningPhase{ID: liveTurnID, ReasonRedacted: "retained live resume abandoned an unanswered provider dispatch"})
				}
				evidence := planningHash("retained-live-resume-abandoned-dispatch\x00" + work.CurrentAttemptID.String())
				if failErr := engine.repositories.FailRepairGroupAttempt(ctx, epoch.Epoch.ProjectID, work.Group.Group.ID, *work.CurrentAttemptID, domain.RepairFailureProvider, evidence); failErr != nil {
					t.Fatal(failErr)
				}
			}
			eventID, eventErr := domain.NewEventID()
			if eventErr != nil {
				t.Fatal(eventErr)
			}
			control, err = engine.repositories.RecoverCanonicalPlanningRepairBoundary(ctx, storage.RecoverCanonicalPlanningRepairBoundary{EventID: eventID, TaskID: taskID, RunID: runID, ProjectID: epoch.Epoch.ProjectID, EpochID: epoch.Epoch.ID, GraphID: graph["id"], FrontierRevision: frontier, ExpectedTaskRevision: control.TaskRevision, ExpectedRunRevision: control.RunRevision, ReasonRedacted: "operator authorized recovery of the exact open canonical repair epoch", IdempotencyKey: fmt.Sprintf("recover-canonical-repair-%s-%s-taskrev%d", graph["id"], epoch.Epoch.ID, control.TaskRevision)})
			if err != nil {
				t.Fatalf("recover exact canonical planning repair boundary: %v", err)
			}
		} else if !errors.Is(epochErr, storage.ErrNotFound) {
			t.Fatal(epochErr)
		}
	}
	if control.Disposition == storage.TaskControlRecovery {
		eventID, err := domain.NewEventID()
		if err != nil {
			t.Fatal(err)
		}
		control, err = engine.repositories.RecoverReviewedPlanningBoundary(ctx, storage.RecoverReviewedPlanningBoundary{
			EventID: eventID, TaskID: taskID, RunID: runID, GraphID: graph["id"],
			FrontierRevision: frontier, PhaseTurnID: accepted["id"], PhaseReviewID: reviewID,
			ExpectedTaskRevision: control.TaskRevision, ExpectedRunRevision: control.RunRevision,
			ReasonRedacted: "operator authorized recovery of the exact sealed adaptive planning review boundary",
			IdempotencyKey: fmt.Sprintf("recover-reviewed-planning-%s-r%d-taskrev%d", graph["id"], frontier, control.TaskRevision),
		})
		if err != nil {
			t.Fatalf("recover exact reviewed planning boundary: %v; assessments=%+v", err, engine.application.RecoveryAssessments())
		}
	}
	if control.Disposition == storage.TaskControlPaused {
		eventID, err := domain.NewEventID()
		if err != nil {
			t.Fatal(err)
		}
		if _, err := engine.repositories.ResumeControlledTask(ctx, storage.ResumeControlledTask{
			EventID: eventID, TaskID: taskID, RunID: runID,
			ExpectedTaskRevision: control.TaskRevision, ExpectedRunRevision: control.RunRevision,
			NonOverlappingFiles: []string{},
			IdempotencyKey:      fmt.Sprintf("resume-reviewed-planning-%s-r%d-taskrev%d", graph["id"], frontier, control.TaskRevision),
		}); err != nil {
			t.Fatalf("resume reviewed interface frontier: %v", err)
		}
	} else if control.Disposition != storage.TaskControlActive {
		t.Fatalf("retained task cannot resume from disposition %s", control.Disposition)
	}
	agent, ok := engine.lifecycle.agent.(*AgentExecution)
	if !ok {
		t.Fatal("application did not retain its adaptive agent execution")
	}
	// The in-process resume is a real worker execution and must carry the same
	// durable ownership as the compiled branch above. Without it the recovery
	// monitor may correctly quarantine the running task while the deterministic
	// compilation attachment is being persisted.
	worktree := filepath.Join(root, "worktrees", engine.repositoryID.String(), taskID.String())
	lease, err := engine.repositories.AcquireWorkerLease(ctx, storage.AcquireWorkerLease{
		ID: fmt.Sprintf("lease-planning-resume-%s-%d", runID, time.Now().UnixNano()), TaskID: taskID, RunID: runID,
		ProtocolVersion: 1, ToolSchemaVersion: 1, WorktreePath: worktree,
		Endpoint: "http://" + engine.application.Address(), SessionTokenSHA256: strings.Repeat("b", 64),
	})
	if err != nil {
		t.Fatal(err)
	}
	lease, err = engine.repositories.RecordWorkerProcessStarted(ctx, storage.RecordWorkerProcessStarted{
		ID: lease.ID, ExpectedRevision: lease.Revision, ProcessID: os.Getpid(),
	})
	if err != nil {
		t.Fatal(err)
	}
	lease, err = engine.repositories.RecordWorkerHeartbeat(ctx, storage.RecordWorkerHeartbeat{
		ID: lease.ID, ExpectedRevision: lease.Revision, Sequence: 1,
		State: storage.WorkerLeaseRunning, ProcessID: os.Getpid(), ObservedAt: time.Now().UTC(),
	})
	if err != nil {
		t.Fatal(err)
	}
	runErr := agent.Run(ctx, taskID, runID)
	exitCode := 0
	leaseState := storage.WorkerLeaseExited
	if runErr != nil {
		exitCode = 1
		leaseState = storage.WorkerLeaseCrashed
	}
	if _, finishErr := engine.repositories.FinishWorkerLease(context.WithoutCancel(ctx), storage.FinishWorkerLease{
		ID: lease.ID, ExpectedRevision: lease.Revision, State: leaseState, ExitCode: &exitCode,
	}); finishErr != nil {
		t.Fatalf("finish planning resume worker lease: %v (run=%v)", finishErr, runErr)
	}
	if runErr != nil {
		t.Fatalf("advance reviewed adaptive frontier: %v", runErr)
	}
	after, err := engine.repositories.ReadTaskControl(ctx, taskID)
	if err != nil {
		t.Fatal(err)
	}
	if after.Disposition != storage.TaskControlPaused {
		t.Fatalf("semantics successor did not stop at hostile review boundary: %s", after.Disposition)
	}
	afterGraphs, err := engine.repositories.Inspect(ctx, storage.InspectionQuery{
		Entity: storage.InspectPlanningGraph, TaskID: taskID.String(), RunID: runID.String(), Limit: 2,
	})
	if err != nil || len(afterGraphs.Rows) != 1 {
		t.Fatalf("inspect advanced graph: rows=%d err=%v", len(afterGraphs.Rows), err)
	}
	afterRevision, parseErr := strconv.ParseUint(afterGraphs.Rows[0].Fields["current_revision"], 10, 64)
	reconciledCompiledFrontier := afterGraphs.Rows[0].Fields["state"] == "compiled" && afterRevision == frontier
	if parseErr != nil || (afterRevision <= frontier && !reconciledCompiledFrontier) {
		t.Fatalf("planning frontier advanced to %s, want a successor after %d", afterGraphs.Rows[0].Fields["current_revision"], frontier)
	}
	if reconciledCompiledFrontier {
		t.Logf("retained adaptive graph %s reconciled reviewed %s revision %d directly to compiled", graph["id"], accepted["phase"], frontier)
		return
	}
	t.Logf("retained adaptive graph %s advanced from reviewed %s revision %d to paused successor revision %d", graph["id"], accepted["phase"], frontier, afterRevision)
}
