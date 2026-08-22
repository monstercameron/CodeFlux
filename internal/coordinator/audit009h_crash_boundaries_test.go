package coordinator

import (
	"path/filepath"
	"strings"
	"testing"

	"codeflux.dev/codeflux/internal/checkpoint"
	"codeflux.dev/codeflux/internal/storage"
)

// TestAUDIT009h_NamedCrashBoundariesNeverRepeatAnAmbiguousEffect covers
// M07-089: the fake in-memory classifyCrash(intent, started, outcome, patch,
// corrupt bool) that used to live in this package is replaced with the real
// persisted intents, outcomes, worker leases, and checkpoints, at two named
// crash boundaries -- one where the coordinator is the process that dies,
// one where the worker is -- proving in both cases that the durable
// ambiguous action a real ClassifyCheckpointRecovery (recovery_classifier.go)
// names is never silently treated as safe to repeat.
//
// This builds directly on already-closed AUDIT-009d1/e1/e2 machinery
// (newAUDIT009dFixtureWithSettings, prepareAUDIT009eWorktree,
// persistAUDIT009eIntent, newApplicationCheckpointing) rather than
// reinventing it: those tickets already proved a checkpoint captures
// ExternalOutcomeAmbiguous/AmbiguousExternalActions correctly at the
// "after-intent" boundary. What AUDIT-009h adds is the second half: naming
// which process died at that boundary, and proving the durable recovery
// classification -- not a boolean -- is what refuses to let the ambiguous
// effect repeat.
func TestAUDIT009h_NamedCrashBoundariesNeverRepeatAnAmbiguousEffect(t *testing.T) {
	t.Run("coordinator crash boundary: intent committed, no worker fault, outcome never recorded", func(t *testing.T) {
		ctx := t.Context()
		fixture := newAUDIT009dFixtureWithSettings(t, true)
		checkpointing, err := newApplicationCheckpointing(
			filepath.Join(t.TempDir(), "codeflux.sqlite3"), fixture.repositories,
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

		// The coordinator is the process that owns recording a tool's outcome.
		// Persist exactly the intent it committed just before dying, and
		// nothing else: this is the "after-intent" boundary AUDIT-009e1 already
		// proves a checkpoint captures as ambiguous.
		request := audit009dReadRequest(fixture, "audit-009h-coordinator", "go.mod")
		persistAUDIT009eIntent(t, fixture, request)

		service, err := NewTaskControlService(TaskControlDependencies{
			Store: fixture.repositories, Actions: NewActiveActionRegistry(),
			Workers: &taskControlWorkersStub{}, Checkpoints: checkpointing.checkpoints,
			Facts: taskControlFactsStub{},
			Resume: &resumeVerifierStub{
				assessment: compatibleResumeAssessment(PausedEditsUnchanged, nil),
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		current, err := fixture.repositories.ReadTaskControl(ctx, fixture.taskID)
		if err != nil {
			t.Fatal(err)
		}
		// PauseTask durably checkpoints exactly the state a coordinator crash
		// right here would leave behind: intent recorded, no result, no dirty
		// effect file, nothing to say the tool ever ran to completion.
		if _, err := service.PauseTask(ctx, PauseTaskInput{
			RequestEventID: newTaskControlEventID(t), PausedEventID: newTaskControlEventID(t),
			TaskID: fixture.taskID, RunID: fixture.runID,
			ExpectedTaskRevision: current.TaskRevision, ExpectedRunRevision: current.RunRevision,
			ReasonRedacted: "simulated coordinator crash boundary",
			IdempotencyKey: "audit-009h-coordinator-pause",
		}); err != nil {
			t.Fatal(err)
		}

		assessment := audit009hClassifyLatestCheckpoint(t, fixture)
		if assessment.Classification != RecoveryReconcileRequired {
			t.Fatalf(
				"coordinator crash left an ambiguous effect but recovery classified it as %s, not %s: %#v",
				assessment.Classification, RecoveryReconcileRequired, assessment,
			)
		}
		// The checkpoint's after-intent boundary leaves two durable rows with
		// no recorded outcome -- the tool request itself and the provider
		// logical request that carried it -- and both must be named, not
		// merged into a single count that could hide one of them.
		if !audit009hContainsAction(assessment.ActionsThatMustNotBeRepeated, request.ID) {
			t.Fatalf(
				"coordinator crash must-not-repeat actions = %#v, want %q among them",
				assessment.ActionsThatMustNotBeRepeated, request.ID,
			)
		}
		if len(assessment.ActionsThatMustNotBeRepeated) != 2 {
			t.Fatalf("coordinator crash must-not-repeat actions = %#v, want exactly 2", assessment.ActionsThatMustNotBeRepeated)
		}
		// The durable outcome is still unknown: recovery never invented a
		// result to justify skipping reconciliation.
		results, err := fixture.repositories.CountRowsForTest("agent_tool_results")
		if err != nil {
			t.Fatal(err)
		}
		if results != 0 {
			t.Fatalf("a result row exists for an action nobody ever executed: %d", results)
		}
	})

	t.Run("worker crash boundary: the lease itself is durably crashed while the same intent is pending", func(t *testing.T) {
		ctx := t.Context()
		fixture := newAUDIT009dFixtureWithSettings(t, true)
		checkpointing, err := newApplicationCheckpointing(
			filepath.Join(t.TempDir(), "codeflux.sqlite3"), fixture.repositories,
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

		lease, err := fixture.repositories.AcquireWorkerLease(ctx, storage.AcquireWorkerLease{
			ID: "lease-audit-009h-worker", TaskID: fixture.taskID, RunID: fixture.runID,
			ProtocolVersion: 1, ToolSchemaVersion: 1, WorktreePath: fixture.worktree,
			Endpoint: "http://127.0.0.1:0", SessionTokenSHA256: strings.Repeat("c", 64),
		})
		if err != nil {
			t.Fatal(err)
		}

		request := audit009dReadRequest(fixture, "audit-009h-worker", "go.mod")
		persistAUDIT009eIntent(t, fixture, request)

		// The worker process itself is what died here -- record that as its
		// own durable fact, distinct from the coordinator's own checkpoint
		// boundary above, using the exact production transition
		// FinishWorkerLease requires for a crash (not a heartbeat timeout).
		finished, err := fixture.repositories.FinishWorkerLease(ctx, storage.FinishWorkerLease{
			ID: lease.ID, ExpectedRevision: lease.Revision, State: storage.WorkerLeaseCrashed,
		})
		if err != nil {
			t.Fatal(err)
		}
		if finished.State != storage.WorkerLeaseCrashed {
			t.Fatalf("worker lease state = %s, want %s", finished.State, storage.WorkerLeaseCrashed)
		}

		service, err := NewTaskControlService(TaskControlDependencies{
			Store: fixture.repositories, Actions: NewActiveActionRegistry(),
			Workers: &taskControlWorkersStub{}, Checkpoints: checkpointing.checkpoints,
			Facts: taskControlFactsStub{},
			Resume: &resumeVerifierStub{
				assessment: compatibleResumeAssessment(PausedEditsUnchanged, nil),
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		current, err := fixture.repositories.ReadTaskControl(ctx, fixture.taskID)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := service.PauseTask(ctx, PauseTaskInput{
			RequestEventID: newTaskControlEventID(t), PausedEventID: newTaskControlEventID(t),
			TaskID: fixture.taskID, RunID: fixture.runID,
			ExpectedTaskRevision: current.TaskRevision, ExpectedRunRevision: current.RunRevision,
			ReasonRedacted: "simulated worker crash boundary",
			IdempotencyKey: "audit-009h-worker-pause",
		}); err != nil {
			t.Fatal(err)
		}

		// As with the coordinator boundary, the pending tool request and its
		// underlying provider logical request both remain must-not-repeat.
		assessment := audit009hClassifyLatestCheckpoint(t, fixture)
		if assessment.Classification != RecoveryReconcileRequired ||
			len(assessment.ActionsThatMustNotBeRepeated) != 2 ||
			!audit009hContainsAction(assessment.ActionsThatMustNotBeRepeated, request.ID) {
			t.Fatalf("worker crash assessment = %#v, want %q among the must-not-repeat actions", assessment, request.ID)
		}

		// A naive reassignment must not silently forget the pending ambiguous
		// action: re-acquiring a fresh lease for the same run (as a supervisor
		// would when handing the task to a new worker) leaves the exact same
		// action still flagged as must-not-repeat, because the fact lives in
		// the durable tool-request/checkpoint rows, not in the lease itself.
		if _, err := fixture.repositories.AcquireWorkerLease(ctx, storage.AcquireWorkerLease{
			ID: "lease-audit-009h-worker-retry", TaskID: fixture.taskID, RunID: fixture.runID,
			ProtocolVersion: 1, ToolSchemaVersion: 1, WorktreePath: fixture.worktree,
			Endpoint: "http://127.0.0.1:0", SessionTokenSHA256: strings.Repeat("d", 64),
		}); err != nil {
			t.Fatal(err)
		}
		reassessed := audit009hClassifyLatestCheckpoint(t, fixture)
		if reassessed.Classification != RecoveryReconcileRequired ||
			len(reassessed.ActionsThatMustNotBeRepeated) != len(assessment.ActionsThatMustNotBeRepeated) ||
			!audit009hContainsAction(reassessed.ActionsThatMustNotBeRepeated, request.ID) {
			t.Fatalf("reassessment after lease reassignment = %#v, want the same pending actions as %#v", reassessed, assessment)
		}
	})
}

// audit009hClassifyLatestCheckpoint reads the real latest persisted
// checkpoint back from SQLite and runs it through the real production
// classifier, ClassifyCheckpointRecovery, with an observation that matches
// the checkpoint's own worktree/compatibility facts exactly -- isolating any
// pending ambiguous action as the sole reason recovery is not classified
// safe-resume.
func audit009hClassifyLatestCheckpoint(t *testing.T, fixture audit009dFixture) RecoveryAssessment {
	t.Helper()
	persisted, err := fixture.repositories.LatestCheckpoint(t.Context(), fixture.taskID, fixture.runID)
	if err != nil {
		t.Fatal(err)
	}
	state, err := checkpoint.DecodeCanonicalState(persisted.StateJSON, persisted.StateSHA256)
	if err != nil {
		t.Fatal(err)
	}
	snapshot := state.Snapshot
	assessment, err := ClassifyCheckpointRecovery(RecoveryClassificationInput{
		CheckpointID: persisted.ID,
		Checkpoint:   snapshot,
		Observation: RecoveryObservation{
			RepositoryPathMatches: true, RepositoryIdentityMatches: true, BaseRevisionAvailable: true,
			WorktreeExists: true, WorktreeOwned: true,
			WorktreeBindingRevision: snapshot.WorktreeBindingRevision,
			WorktreeHead:            snapshot.WorktreeHead,
			DirtyFiles:              snapshot.DirtyFiles,
			DiffSHA256:              snapshot.DiffSHA256,
			PolicyCompatible:        true, ProviderCompatible: true, ToolsCompatible: true,
			DurableEventSequence:     snapshot.LastDurableEventSequence,
			AmbiguousExternalActions: snapshot.AmbiguousExternalActions,
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	return assessment
}

func audit009hContainsAction(actions []string, want string) bool {
	for _, action := range actions {
		if action == want {
			return true
		}
	}
	return false
}
