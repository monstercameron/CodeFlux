package coordinator

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	agentloop "codeflux.dev/codeflux/internal/agent"
	"codeflux.dev/codeflux/internal/checkpoint"
	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/executor"
	"codeflux.dev/codeflux/internal/gitwork"
	"codeflux.dev/codeflux/internal/storage"
)

func TestAUDIT009e1_TaskControlsPersistAtEveryDurableEffectBoundary(
	t *testing.T,
) {
	for _, boundary := range []string{
		"before-intent",
		"after-intent",
		"after-effect",
		"after-outcome",
	} {
		t.Run(boundary, func(t *testing.T) {
			fixture := newAUDIT009dFixtureWithSettings(t, true)
			checkpointing, err := newApplicationCheckpointing(
				filepath.Join(t.TempDir(), "codeflux.sqlite3"),
				fixture.repositories,
			)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if err := checkpointing.close(); err != nil {
					t.Errorf("close checkpointing: %v", err)
				}
			})
			fixture = prepareAUDIT009eWorktree(t, fixture, checkpointing)
			seedAUDIT009eBoundary(t, fixture, boundary)
			service, err := NewTaskControlService(TaskControlDependencies{
				Store:       fixture.repositories,
				Actions:     NewActiveActionRegistry(),
				Workers:     &taskControlWorkersStub{},
				Checkpoints: checkpointing.checkpoints,
				Facts:       taskControlFactsStub{},
				Resume: &resumeVerifierStub{assessment: compatibleResumeAssessment(
					PausedEditsUnchanged,
					nil,
				)},
			})
			if err != nil {
				t.Fatal(err)
			}

			current, err := fixture.repositories.ReadTaskControl(
				t.Context(),
				fixture.taskID,
			)
			if err != nil {
				t.Fatal(err)
			}
			paused, err := service.PauseTask(t.Context(), PauseTaskInput{
				RequestEventID:       newTaskControlEventID(t),
				PausedEventID:        newTaskControlEventID(t),
				TaskID:               fixture.taskID,
				RunID:                fixture.runID,
				ExpectedTaskRevision: current.TaskRevision,
				ExpectedRunRevision:  current.RunRevision,
				ReasonRedacted:       "audit boundary pause",
				IdempotencyKey:       "audit-009e1-" + boundary + "-pause",
			})
			if err != nil {
				t.Fatal(err)
			}
			if paused.Disposition != storage.TaskControlPaused ||
				paused.TaskState != domain.TaskStatePaused ||
				paused.RunState != domain.RunStatePaused {
				t.Fatalf("paused control = %#v", paused)
			}
			assertAUDIT009eCheckpoint(t, fixture, boundary)

			resumed, err := service.ResumeTask(t.Context(), ResumeTaskInput{
				ResumedEventID:       newTaskControlEventID(t),
				BlockedEventID:       newTaskControlEventID(t),
				TaskID:               fixture.taskID,
				RunID:                fixture.runID,
				ExpectedTaskRevision: paused.TaskRevision,
				ExpectedRunRevision:  paused.RunRevision,
				IdempotencyKey:       "audit-009e1-" + boundary + "-resume",
			})
			if err != nil {
				t.Fatal(err)
			}
			if resumed.Control.Disposition != storage.TaskControlActive ||
				resumed.Control.TaskState != domain.TaskStateRunning ||
				resumed.Control.RunState != domain.RunStateStarting {
				t.Fatalf("resumed control = %#v", resumed.Control)
			}

			cancelled, err := service.CancelTask(t.Context(), CancelTaskInput{
				EventID:              newTaskControlEventID(t),
				TaskID:               fixture.taskID,
				RunID:                fixture.runID,
				ExpectedTaskRevision: resumed.Control.TaskRevision,
				ExpectedRunRevision:  resumed.Control.RunRevision,
				ReasonRedacted:       "audit boundary cancellation",
				IdempotencyKey:       "audit-009e1-" + boundary + "-cancel",
			})
			if err != nil {
				t.Fatal(err)
			}
			stored, err := fixture.repositories.ReadTaskControl(
				t.Context(), fixture.taskID,
			)
			if err != nil {
				t.Fatal(err)
			}
			if cancelled.Disposition != storage.TaskControlCancelled ||
				stored.Disposition != storage.TaskControlCancelled ||
				stored.TaskState != domain.TaskStateCancelled ||
				stored.RunState != domain.RunStateCancelled ||
				stored.TaskRevision != cancelled.TaskRevision ||
				stored.RunRevision != cancelled.RunRevision {
				t.Fatalf("cancelled=%#v stored=%#v", cancelled, stored)
			}
		})
	}
}

func prepareAUDIT009eWorktree(
	t *testing.T,
	fixture audit009dFixture,
	checkpointing applicationCheckpointing,
) audit009dFixture {
	t.Helper()
	task, err := fixture.repositories.GetTask(t.Context(), fixture.taskID)
	if err != nil {
		t.Fatal(err)
	}
	repository, err := fixture.repositories.GetRepository(
		t.Context(), task.RepositoryID,
	)
	if err != nil {
		t.Fatal(err)
	}
	base, err := checkpointing.worktrees.ResolveRevision(
		t.Context(), repository.CanonicalPath, "HEAD",
	)
	if err != nil {
		t.Fatal(err)
	}
	created, err := checkpointing.worktrees.CreateTaskWorktree(
		t.Context(),
		gitwork.CreateWorktreeInput{
			TaskID: fixture.taskID, RepositoryID: task.RepositoryID,
			RepositoryPath: repository.CanonicalPath, BaseRevision: base,
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	fixture.worktree = created.Binding.WorktreePath
	fixture.router, err = NewPolicyAuthorityRouter(executor.PermissionPolicy{
		TaskID: fixture.taskID, WorktreePath: fixture.worktree, TaskActive: true,
	}, 1, strings.Repeat("a", 64))
	if err != nil {
		t.Fatal(err)
	}
	settings, err := fixture.repositories.GetLatestSettingsRevisionForScope(
		t.Context(), storage.SettingsScopeUser, nil,
	)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fixture.repositories.RecordRunConfiguration(
		t.Context(),
		storage.RecordRunConfiguration{
			RunID: fixture.runID, SettingsRevision: settings.Revision,
			EffectiveJSON: settings.ConfigurationJSON,
			SourcesJSON:   `{"audit":"task-control"}`,
		},
	); err != nil {
		t.Fatal(err)
	}
	return fixture
}

func seedAUDIT009eBoundary(
	t *testing.T,
	fixture audit009dFixture,
	boundary string,
) {
	t.Helper()
	if boundary == "before-intent" {
		return
	}
	request := audit009dReadRequest(
		fixture,
		"audit-009e1-"+boundary,
		"go.mod",
	)
	modelRequestID := persistAUDIT009eIntent(t, fixture, request)
	if boundary == "after-intent" {
		return
	}
	if err := os.WriteFile(
		filepath.Join(fixture.worktree, "audit-effect.txt"),
		[]byte("effect crossed\n"),
		0o600,
	); err != nil {
		t.Fatal(err)
	}
	if boundary == "after-effect" {
		return
	}
	audit009dPersistResult(
		t,
		fixture,
		request,
		executor.ToolResult{State: "succeeded", ExitCode: 0},
		storage.AgentToolResultSucceeded,
	)
	planned, err := fixture.repositories.GetProviderLogicalRequest(
		t.Context(), modelRequestID,
	)
	if err != nil {
		t.Fatal(err)
	}
	inFlight, err := fixture.repositories.TransitionProviderLogicalRequest(
		t.Context(), storage.TransitionProviderLogicalRequest{
			ID: planned.ID, ExpectedRevision: planned.Revision,
			From:             storage.ProviderLogicalRequestPlanned,
			To:               storage.ProviderLogicalRequestInFlight,
			AccountingStatus: storage.ProviderAccountingUnknown,
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fixture.repositories.TransitionProviderLogicalRequest(
		t.Context(), storage.TransitionProviderLogicalRequest{
			ID: inFlight.ID, ExpectedRevision: inFlight.Revision,
			From:             storage.ProviderLogicalRequestInFlight,
			To:               storage.ProviderLogicalRequestSucceeded,
			AccountingStatus: storage.ProviderAccountingUnknown,
		},
	); err != nil {
		t.Fatal(err)
	}
}

func persistAUDIT009eIntent(
	t *testing.T,
	fixture audit009dFixture,
	request executor.ToolRequest,
) domain.ModelRequestID {
	t.Helper()
	authorization, err := fixture.router.RouteTool(t.Context(), request)
	if err != nil {
		t.Fatal(err)
	}
	arguments, err := json.Marshal(map[string]string{
		"path": request.Arguments[0].Value,
	})
	if err != nil {
		t.Fatal(err)
	}
	digest := sha256.Sum256(arguments)
	modelRequestID, err := domain.NewModelRequestID()
	if err != nil {
		t.Fatal(err)
	}
	if err := fixture.journal.PersistToolStart(
		t.Context(), agentloop.ToolStartRecord{
			TaskID: fixture.taskID, RunID: fixture.runID,
			PlanRevision: fixture.plan.Revision,
			PlanStepID:   fixture.plan.Plan.Steps[0].ID,
			Round:        1, RequestID: request.ID, ModelRequestID: modelRequestID,
			ToolName: request.Name, ToolSchemaVersion: request.SchemaVersion,
			ArgumentsRedactedJSON: string(arguments),
			ArgumentsSHA256:       hex.EncodeToString(digest[:]),
			Authorization:         authorization,
		},
	); err != nil {
		t.Fatal(err)
	}
	return modelRequestID
}

func assertAUDIT009eCheckpoint(
	t *testing.T,
	fixture audit009dFixture,
	boundary string,
) {
	t.Helper()
	persisted, err := fixture.repositories.LatestCheckpoint(
		t.Context(), fixture.taskID, fixture.runID,
	)
	if err != nil {
		t.Fatal(err)
	}
	if persisted.ID.IsZero() {
		t.Fatal("pause checkpoint identity is empty")
	}
	state, err := checkpoint.DecodeCanonicalState(
		persisted.StateJSON,
		persisted.StateSHA256,
	)
	if err != nil {
		t.Fatal(err)
	}
	wantAmbiguous := boundary == "after-intent" || boundary == "after-effect"
	if state.Snapshot.ExternalOutcomeAmbiguous != wantAmbiguous {
		t.Fatalf(
			"%s ambiguity = %t, want %t: %#v",
			boundary,
			state.Snapshot.ExternalOutcomeAmbiguous,
			wantAmbiguous,
			state.Snapshot.AmbiguousExternalActions,
		)
	}
	wantDirty := boundary == "after-effect" || boundary == "after-outcome"
	hasEffect := false
	for _, dirty := range state.Snapshot.DirtyFiles {
		if dirty.Path == "audit-effect.txt" {
			hasEffect = true
		}
	}
	if hasEffect != wantDirty {
		t.Fatalf("%s effect in checkpoint = %t, want %t", boundary, hasEffect, wantDirty)
	}
	requests, err := fixture.repositories.CountRowsForTest("agent_tool_requests")
	if err != nil {
		t.Fatal(err)
	}
	results, err := fixture.repositories.CountRowsForTest("agent_tool_results")
	if err != nil {
		t.Fatal(err)
	}
	wantRequests, wantResults := 0, 0
	if boundary != "before-intent" {
		wantRequests = 1
	}
	if boundary == "after-outcome" {
		wantResults = 1
	}
	if requests != wantRequests || results != wantResults {
		t.Fatalf(
			"%s durable tool rows = requests %d/results %d, want %d/%d",
			boundary, requests, results, wantRequests, wantResults,
		)
	}
}
