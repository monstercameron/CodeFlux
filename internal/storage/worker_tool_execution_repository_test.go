package storage

import (
	"context"
	"errors"
	"testing"

	"codeflux.dev/codeflux/internal/domain"
)

const workerToolExecutionActionSHA256 = "cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc"

// createAttributableLease acquires a worker lease and records its process
// id, so ConsumeGrantForAttributedExecution has a live worker to attribute
// to -- exactly the durable fact AUDIT-013 asks to be proven end to end.
func createAttributableLease(
	t *testing.T,
	repositories *Repositories,
	taskID domain.TaskID,
	runID domain.RunID,
	leaseID string,
	processID int,
) WorkerLease {
	t.Helper()
	ctx := context.Background()
	lease, err := repositories.AcquireWorkerLease(ctx, AcquireWorkerLease{
		ID: leaseID, TaskID: taskID, RunID: runID,
		ProtocolVersion: 1, ToolSchemaVersion: 1, PolicyRevision: 1,
		WorktreePath: "/fixture/worktree", Endpoint: "http://127.0.0.1:43118",
		SessionTokenSHA256: workerTokenHash,
	})
	if err != nil {
		t.Fatal(err)
	}
	started, err := repositories.RecordWorkerProcessStarted(ctx, RecordWorkerProcessStarted{
		ID: lease.ID, ExpectedRevision: lease.Revision, ProcessID: processID,
	})
	if err != nil {
		t.Fatal(err)
	}
	return started
}

// createToolGrant records a granted permission decision an attribution can
// consume.
func createToolGrant(
	t *testing.T,
	repositories *Repositories,
	taskID domain.TaskID,
	approvalID domain.ApprovalID,
	id, actionSHA256, grantMode string,
) PermissionDecision {
	t.Helper()
	mode := grantMode
	decision, err := repositories.RecordPermissionDecision(context.Background(), RecordPermissionDecision{
		ID: id, ApprovalID: &approvalID, TaskID: taskID,
		Decision: "granted", Capability: "network",
		ResourceScope: "worktree", Reason: "test fixture grant",
		Requester: "local-user", ToolName: "run-command",
		ActionSHA256:          actionSHA256,
		ArgumentsRedactedJSON: `["go","test"]`,
		SideEffectsJSON:       `["subprocess"]`, GrantMode: &mode,
	})
	if err != nil {
		t.Fatal(err)
	}
	return decision
}

func TestAUDIT013_WorkerPIDAndLeaseAreAttributedToAnExecutedCommand(t *testing.T) {
	ctx := context.Background()
	repositories, task := createTaskFixture(t, 1500)
	runID := createToolTestRun(t, repositories, task.ID, 1504)
	lease := createAttributableLease(t, repositories, task.ID, runID, "lease-1500", 24601)

	attribution, err := repositories.ConsumeGrantForAttributedExecution(ctx, ConsumeGrantForAttributedExecution{
		ID: "attribution-1500", TaskID: task.ID, LeaseID: lease.ID,
		ToolName: "list-directory", ActionSHA256: workerToolExecutionActionSHA256,
		RequireGrant: false, IdempotencyKey: "attribution-1500-key",
	})
	if err != nil {
		t.Fatal(err)
	}
	if attribution.Outcome != WorkerToolExecutionAttributed {
		t.Fatalf("outcome = %q, want attributed", attribution.Outcome)
	}
	if attribution.WorkerProcessID != 24601 {
		t.Fatalf("worker process id = %d, want 24601", attribution.WorkerProcessID)
	}
	if attribution.LeaseID != lease.ID {
		t.Fatalf("lease id = %q, want %q", attribution.LeaseID, lease.ID)
	}

	// Durability: read the row back from a fresh query, not the echoed
	// return value, so this proves the fact was written, not merely
	// computed.
	stored, err := repositories.ListWorkerToolExecutionAttributions(ctx, task.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(stored) != 1 || stored[0].WorkerProcessID != 24601 || stored[0].LeaseID != lease.ID {
		t.Fatalf("durable attribution = %#v", stored)
	}
}

func TestAUDIT013_CommandWithNoAttributableWorkerIsRefused(t *testing.T) {
	ctx := context.Background()
	repositories, task := createTaskFixture(t, 1510)
	runID := createToolTestRun(t, repositories, task.ID, 1514)

	// A lease that has never had RecordWorkerProcessStarted called on it has
	// no attributable PID at all -- the "starting" state every real worker
	// passes through before its first heartbeat.
	lease, err := repositories.AcquireWorkerLease(ctx, AcquireWorkerLease{
		ID: "lease-1510", TaskID: task.ID, RunID: runID,
		ProtocolVersion: 1, ToolSchemaVersion: 1, PolicyRevision: 1,
		WorktreePath: "/fixture/worktree", Endpoint: "http://127.0.0.1:43119",
		SessionTokenSHA256: workerTokenHash,
	})
	if err != nil {
		t.Fatal(err)
	}

	_, err = repositories.ConsumeGrantForAttributedExecution(ctx, ConsumeGrantForAttributedExecution{
		ID: "attribution-1510", TaskID: task.ID, LeaseID: lease.ID,
		ToolName: "list-directory", ActionSHA256: workerToolExecutionActionSHA256,
		RequireGrant: false, IdempotencyKey: "attribution-1510-key",
	})
	if !errors.Is(err, ErrWorkerToolExecutionUnattributed) {
		t.Fatalf("unattributed worker error = %v", err)
	}

	// No attribution row exists for a request that never named a real
	// worker process: there is nothing representable to write.
	stored, err := repositories.ListWorkerToolExecutionAttributions(ctx, task.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(stored) != 0 {
		t.Fatalf("attribution rows for an unattributable worker = %#v", stored)
	}
}

func TestAUDIT015_SubstitutedCommandIsRefusedWithATypedError(t *testing.T) {
	ctx := context.Background()
	repositories, task := createTaskFixture(t, 1520)
	runID := createToolTestRun(t, repositories, task.ID, 1524)
	lease := createAttributableLease(t, repositories, task.ID, runID, "lease-1520", 1111)
	approval := createResolvedToolApproval(t, repositories, task.ID, 1525, domain.ApprovalRequestStateGranted)
	grantedFor := "dddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddd"
	decision := createToolGrant(t, repositories, task.ID, approval.ID, "permission-1520", grantedFor, "allow-for-task")

	// The command actually about to run hashes to something else entirely --
	// the substitution M10-G02 exists to catch.
	attemptedAction := "eeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeee"
	_, err := repositories.ConsumeGrantForAttributedExecution(ctx, ConsumeGrantForAttributedExecution{
		ID: "attribution-1520", TaskID: task.ID, LeaseID: lease.ID,
		ToolName: "run-command", ActionSHA256: attemptedAction,
		MatchedPermissionDecisionID: decision.ID, RequireGrant: true,
		IdempotencyKey: "attribution-1520-key",
	})
	if !errors.Is(err, ErrWorkerToolExecutionSubstituted) {
		t.Fatalf("substitution error = %v", err)
	}

	stored, err := repositories.ListWorkerToolExecutionAttributions(ctx, task.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(stored) != 1 || stored[0].Outcome != WorkerToolExecutionDenied ||
		stored[0].DenialReason == nil || *stored[0].DenialReason != "substituted" {
		t.Fatalf("durable substitution denial = %#v", stored)
	}
}

func TestAUDIT015_ConsumedGrantCannotBeReplayed(t *testing.T) {
	ctx := context.Background()
	repositories, task := createTaskFixture(t, 1530)
	runID := createToolTestRun(t, repositories, task.ID, 1534)
	lease := createAttributableLease(t, repositories, task.ID, runID, "lease-1530", 2222)
	approval := createResolvedToolApproval(t, repositories, task.ID, 1535, domain.ApprovalRequestStateGranted)
	decision := createToolGrant(
		t, repositories, task.ID, approval.ID, "permission-1530",
		workerToolExecutionActionSHA256, "allow-once",
	)

	first, err := repositories.ConsumeGrantForAttributedExecution(ctx, ConsumeGrantForAttributedExecution{
		ID: "attribution-1530a", TaskID: task.ID, LeaseID: lease.ID,
		ToolName: "run-command", ActionSHA256: workerToolExecutionActionSHA256,
		MatchedPermissionDecisionID: decision.ID, RequireGrant: true,
		IdempotencyKey: "attribution-1530a-key",
	})
	if err != nil {
		t.Fatal(err)
	}
	if first.Outcome != WorkerToolExecutionAttributed {
		t.Fatalf("first consumption outcome = %q", first.Outcome)
	}

	_, err = repositories.ConsumeGrantForAttributedExecution(ctx, ConsumeGrantForAttributedExecution{
		ID: "attribution-1530b", TaskID: task.ID, LeaseID: lease.ID,
		ToolName: "run-command", ActionSHA256: workerToolExecutionActionSHA256,
		MatchedPermissionDecisionID: decision.ID, RequireGrant: true,
		IdempotencyKey: "attribution-1530b-key",
	})
	if !errors.Is(err, ErrWorkerToolExecutionReplayed) {
		t.Fatalf("replay error = %v", err)
	}

	stored, err := repositories.ListWorkerToolExecutionAttributions(ctx, task.ID)
	if err != nil {
		t.Fatal(err)
	}
	attributed, denied := 0, 0
	for _, row := range stored {
		switch row.Outcome {
		case WorkerToolExecutionAttributed:
			attributed++
		case WorkerToolExecutionDenied:
			denied++
			if row.DenialReason == nil || *row.DenialReason != "replayed" {
				t.Fatalf("denial reason = %#v", row.DenialReason)
			}
		}
	}
	if attributed != 1 || denied != 1 {
		t.Fatalf("attributed=%d denied=%d, want 1 and 1", attributed, denied)
	}
}

func TestAUDIT015_ExpiredGrantIsRefused(t *testing.T) {
	ctx := context.Background()
	repositories, task := createTaskFixture(t, 1540)
	runID := createToolTestRun(t, repositories, task.ID, 1544)
	lease := createAttributableLease(t, repositories, task.ID, runID, "lease-1540", 3333)
	approval := createResolvedToolApproval(t, repositories, task.ID, 1545, domain.ApprovalRequestStateGranted)
	decision := createToolGrant(
		t, repositories, task.ID, approval.ID, "permission-1540",
		workerToolExecutionActionSHA256, "allow-for-task",
	)

	if _, err := repositories.database.sql.ExecContext(
		ctx, `UPDATE tasks SET state = 'cancelled' WHERE id = ?`, task.ID,
	); err != nil {
		t.Fatal(err)
	}

	_, err := repositories.ConsumeGrantForAttributedExecution(ctx, ConsumeGrantForAttributedExecution{
		ID: "attribution-1540", TaskID: task.ID, LeaseID: lease.ID,
		ToolName: "run-command", ActionSHA256: workerToolExecutionActionSHA256,
		MatchedPermissionDecisionID: decision.ID, RequireGrant: true,
		IdempotencyKey: "attribution-1540-key",
	})
	if !errors.Is(err, ErrWorkerToolExecutionExpired) {
		t.Fatalf("expiry error = %v", err)
	}

	stored, err := repositories.ListWorkerToolExecutionAttributions(ctx, task.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(stored) != 1 || stored[0].Outcome != WorkerToolExecutionDenied ||
		stored[0].DenialReason == nil || *stored[0].DenialReason != "expired" {
		t.Fatalf("durable expiry denial = %#v", stored)
	}
}

func TestAUDIT015_UngrantedCommandIsDeniedAndTheDenialIsDurablyRecorded(t *testing.T) {
	ctx := context.Background()
	repositories, task := createTaskFixture(t, 1550)
	runID := createToolTestRun(t, repositories, task.ID, 1554)
	lease := createAttributableLease(t, repositories, task.ID, runID, "lease-1550", 4444)

	_, err := repositories.ConsumeGrantForAttributedExecution(ctx, ConsumeGrantForAttributedExecution{
		ID: "attribution-1550", TaskID: task.ID, LeaseID: lease.ID,
		ToolName: "run-command", ActionSHA256: workerToolExecutionActionSHA256,
		RequireGrant: true, IdempotencyKey: "attribution-1550-key",
	})
	if !errors.Is(err, ErrWorkerToolExecutionUngranted) {
		t.Fatalf("ungranted error = %v", err)
	}

	stored, err := repositories.ListWorkerToolExecutionAttributions(ctx, task.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(stored) != 1 || stored[0].Outcome != WorkerToolExecutionDenied ||
		stored[0].PermissionDecisionID != nil ||
		stored[0].DenialReason == nil || *stored[0].DenialReason != "ungranted" {
		t.Fatalf("durable ungranted denial = %#v", stored)
	}
}

// TestAUDIT015_GrantConsumptionAndAttributionCommitTogether proves the
// atomicity AUDIT-015 asks for directly: force the attribution insert to
// fail (a duplicate idempotency key inside the same task, which migration
// 000100's UNIQUE constraint refuses) after the grant-consumption insert
// would otherwise have already happened in the same transaction, and
// confirm the whole transaction rolled back -- the grant was never left
// consumed with no attribution to show for it.
func TestAUDIT015_GrantConsumptionAndAttributionCommitTogether(t *testing.T) {
	ctx := context.Background()
	repositories, task := createTaskFixture(t, 1560)
	runID := createToolTestRun(t, repositories, task.ID, 1564)
	lease := createAttributableLease(t, repositories, task.ID, runID, "lease-1560", 5555)
	approval := createResolvedToolApproval(t, repositories, task.ID, 1565, domain.ApprovalRequestStateGranted)
	decision := createToolGrant(
		t, repositories, task.ID, approval.ID, "permission-1560",
		workerToolExecutionActionSHA256, "allow-once",
	)

	// Occupy the idempotency key this task will reuse, via a prior
	// successful (unrelated) attribution, so the second call's INSERT hits
	// the UNIQUE (task_id, idempotency_key) constraint and fails after the
	// grant-consumption INSERT already ran earlier in the same transaction.
	if _, err := repositories.ConsumeGrantForAttributedExecution(ctx, ConsumeGrantForAttributedExecution{
		ID: "attribution-1560-occupant", TaskID: task.ID, LeaseID: lease.ID,
		ToolName: "list-directory", ActionSHA256: "f0f0f0f0f0f0f0f0f0f0f0f0f0f0f0f0f0f0f0f0f0f0f0f0f0f0f0f0f0f0f0f0",
		RequireGrant: false, IdempotencyKey: "attribution-1560-shared-key",
	}); err != nil {
		t.Fatal(err)
	}

	_, err := repositories.ConsumeGrantForAttributedExecution(ctx, ConsumeGrantForAttributedExecution{
		ID: "attribution-1560-conflict", TaskID: task.ID, LeaseID: lease.ID,
		ToolName: "run-command", ActionSHA256: workerToolExecutionActionSHA256,
		MatchedPermissionDecisionID: decision.ID, RequireGrant: true,
		IdempotencyKey: "attribution-1560-shared-key",
	})
	if err == nil {
		t.Fatal("expected the duplicate idempotency key to fail the attribution insert")
	}

	// The grant must show as NOT consumed: the transaction that would have
	// consumed it rolled back along with the failed insert.
	var used int
	if err := repositories.database.sql.QueryRowContext(
		ctx, `SELECT count(*) FROM permission_grant_uses WHERE permission_decision_id = ?`,
		decision.ID,
	).Scan(&used); err != nil {
		t.Fatal(err)
	}
	if used != 0 {
		t.Fatalf("grant uses after a rolled-back attribution = %d, want 0", used)
	}

	// The grant is therefore still usable: a fresh attempt with its own
	// idempotency key succeeds and consumes it exactly once.
	attributed, err := repositories.ConsumeGrantForAttributedExecution(ctx, ConsumeGrantForAttributedExecution{
		ID: "attribution-1560-retry", TaskID: task.ID, LeaseID: lease.ID,
		ToolName: "run-command", ActionSHA256: workerToolExecutionActionSHA256,
		MatchedPermissionDecisionID: decision.ID, RequireGrant: true,
		IdempotencyKey: "attribution-1560-retry-key",
	})
	if err != nil {
		t.Fatal(err)
	}
	if attributed.Outcome != WorkerToolExecutionAttributed {
		t.Fatalf("retry outcome = %q", attributed.Outcome)
	}
}

func TestAUDIT015_ExecutionOutcomeIsRecordedExactlyOnceAfterAttribution(t *testing.T) {
	ctx := context.Background()
	repositories, task := createTaskFixture(t, 1570)
	runID := createToolTestRun(t, repositories, task.ID, 1574)
	lease := createAttributableLease(t, repositories, task.ID, runID, "lease-1570", 6666)

	attribution, err := repositories.ConsumeGrantForAttributedExecution(ctx, ConsumeGrantForAttributedExecution{
		ID: "attribution-1570", TaskID: task.ID, LeaseID: lease.ID,
		ToolName: "list-directory", ActionSHA256: workerToolExecutionActionSHA256,
		RequireGrant: false, IdempotencyKey: "attribution-1570-key",
	})
	if err != nil {
		t.Fatal(err)
	}

	completed, err := repositories.RecordWorkerToolExecutionOutcome(ctx, RecordWorkerToolExecutionOutcome{
		ID: attribution.ID, Succeeded: true, Summary: "exit 0",
	})
	if err != nil {
		t.Fatal(err)
	}
	if !completed.ExitRecorded || completed.ExitSucceeded == nil || !*completed.ExitSucceeded {
		t.Fatalf("recorded outcome = %#v", completed)
	}

	if _, err := repositories.RecordWorkerToolExecutionOutcome(ctx, RecordWorkerToolExecutionOutcome{
		ID: attribution.ID, Succeeded: false, Summary: "exit 1",
	}); !errors.Is(err, ErrConflict) {
		t.Fatalf("second outcome write error = %v", err)
	}
}

func TestAUDIT015_DeniedRowHasNoSubprocessOutcomeToRecord(t *testing.T) {
	ctx := context.Background()
	repositories, task := createTaskFixture(t, 1580)
	runID := createToolTestRun(t, repositories, task.ID, 1584)
	lease := createAttributableLease(t, repositories, task.ID, runID, "lease-1580", 7777)

	_, err := repositories.ConsumeGrantForAttributedExecution(ctx, ConsumeGrantForAttributedExecution{
		ID: "attribution-1580", TaskID: task.ID, LeaseID: lease.ID,
		ToolName: "run-command", ActionSHA256: workerToolExecutionActionSHA256,
		RequireGrant: true, IdempotencyKey: "attribution-1580-key",
	})
	if !errors.Is(err, ErrWorkerToolExecutionUngranted) {
		t.Fatal(err)
	}

	if _, err := repositories.RecordWorkerToolExecutionOutcome(ctx, RecordWorkerToolExecutionOutcome{
		ID: "attribution-1580", Succeeded: true, Summary: "should be refused",
	}); !errors.Is(err, ErrConstraint) {
		t.Fatalf("outcome-on-denied error = %v", err)
	}
}
