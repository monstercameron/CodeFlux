package coordinator

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"path/filepath"
	"strings"
	"testing"

	codefluxv1 "codeflux.dev/codeflux/api/gen/codeflux/v1"
	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/storage"
	"codeflux.dev/codeflux/internal/testfixtures"
	"codeflux.dev/codeflux/internal/transport"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/metadata"
)

// TestAUDIT027_AnInjectedFaultReachesTheRealCoordinatorEventCommitBoundary
// covers the coordinator half of AUDIT-027, reconciling part of M22-036
// through M22-050 and M22-G03.
//
// agent_execution.go and supervisor.go are excluded from this packet, but
// ThreadApplication.SendMessage (thread_service.go, application.go's
// StartApplication) is real, reachable coordinator production code that is
// neither: it commits a message and an optional draft task, then -- when a
// draft task was created -- durably records a requirement-graph event
// through the exact storage.Repositories.AppendTaskEvent boundary AUDIT-027
// already wired with FaultPointDiskFullOnEventAppend
// (internal/storage/transaction.go, appendTaskEventTransaction). This test
// arms that already-declared vocabulary and drives the coordinator's own
// real production path -- StartApplication's gRPC ThreadService -- to it,
// rather than inventing a second coordinator-specific fault point for a
// boundary that already has one.
//
// PIPE-035's rule applies here as everywhere else: a returned error alone is
// not the whole assertion. The coordinator-specific state this boundary can
// leave torn is the durable requirement-graph event -- a half-written or
// duplicated one would desync the graph from what the coordinator actually
// told the caller happened.
func TestAUDIT027_AnInjectedFaultReachesTheRealCoordinatorEventCommitBoundary(t *testing.T) {
	root := t.TempDir()
	application, err := StartApplication(t.Context(), ApplicationOptions{
		DatabasePath: filepath.Join(root, "codeflux.sqlite3"), BackupDirectory: filepath.Join(root, "backups"),
		ListenAddress: "127.0.0.1:0", TaskListenAddress: "127.0.0.1:0",
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := application.Shutdown(context.Background()); err != nil {
			t.Error(err)
		}
	})

	projectID, _ := domain.NewProjectID()
	repositoryID, _ := domain.NewRepositoryID()
	seedThreadID, _ := domain.NewThreadID()
	seedTaskID, _ := domain.NewTaskID()
	workspaceID, _ := domain.NewWorkspaceID()
	if _, err := application.repos.CreateProject(t.Context(), storage.CreateProject{
		ID: projectID, Name: "AUDIT-027 coordinator fixture",
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := application.repos.CreateRepository(t.Context(), storage.CreateRepository{
		ID: repositoryID, ProjectID: projectID,
		CanonicalPath: filepath.Join(root, "repository"), GitIdentity: "audit-027-coordinator-fixture",
	}); err != nil {
		t.Fatal(err)
	}
	// A workspace scope is resolved through an existing worktree binding, so
	// (mirroring thread_service_test.go's own fixture) a seed thread, task,
	// and binding establish it before the RPC-created thread this test
	// actually exercises.
	if _, err := application.repos.CreateThread(t.Context(), storage.CreateThread{
		ID: seedThreadID, ProjectID: projectID, RepositoryID: repositoryID, Title: "Workspace seed",
	}); err != nil {
		t.Fatal(err)
	}
	seedTask, err := application.repos.CreateTask(t.Context(), storage.CreateTask{
		ID: seedTaskID, ThreadID: seedThreadID, RepositoryID: repositoryID,
		PolicyPreset: domain.PolicyPresetBalanced, ReasoningEffort: domain.ReasoningEffortStandard,
		RiskLevel: domain.RiskLevelRoutine, RequiredAssurance: domain.AssuranceLevelRuntimeOnly,
		SettingsRevision: 0, IdempotencyKey: "audit-027-coordinator-seed",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := application.repos.CreateWorktreeBinding(t.Context(), storage.CreateWorktreeBinding{
		WorkspaceID: workspaceID, TaskID: seedTask.ID, RepositoryID: repositoryID,
		BaseRevision: strings.Repeat("1", 40), HeadRevision: strings.Repeat("1", 40),
		BranchName: "codeflux/audit-027-coordinator", WorktreePath: filepath.Join(root, "worktree"),
	}); err != nil {
		t.Fatal(err)
	}

	connection, err := grpc.NewClient(
		application.TaskControlAddress(), grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = connection.Close() })
	client := codefluxv1.NewThreadServiceClient(connection)
	ctx := metadata.AppendToOutgoingContext(t.Context(), transport.SessionMetadataKey, application.BrowserSessionSecret())
	workspaceIdentity, _ := transport.WorkspaceIDToProto(workspaceID)

	created, err := client.CreateThread(ctx, &codefluxv1.CreateThreadRequest{
		Control:     &codefluxv1.MutationControl{IdempotencyKey: "audit-027-create"},
		WorkspaceId: workspaceIdentity, Title: "AUDIT-027 coordinator fault",
	})
	if err != nil {
		t.Fatal(err)
	}
	threadID, err := transport.ThreadIDFromProto(created.GetThread().GetThreadId())
	if err != nil {
		t.Fatal(err)
	}

	const idempotencyKey = "audit-027-coordinator-send"
	injector := testfixtures.NewFaultInjector()
	if err := injector.Arm(testfixtures.FaultDiskFullOnEventAppend, 1, "audit-027 coordinator boundary check"); err != nil {
		t.Fatal(err)
	}
	application.database.SetFaultInjector(testfixtures.StringPointInjector{Injector: injector})

	sendRevision := created.GetThread().GetRevision()
	if _, err := client.SendMessage(ctx, &codefluxv1.SendMessageRequest{
		Control:  &codefluxv1.MutationControl{IdempotencyKey: idempotencyKey, ExpectedRevision: &sendRevision},
		ThreadId: created.GetThread().GetThreadId(), Body: "AUDIT-027 fault probe", CreateDraftTask: true,
	}); err == nil {
		t.Fatal("SendMessage succeeded despite the armed fault at the requirement-graph event append")
	}
	if injector.Fired(testfixtures.FaultDiskFullOnEventAppend) != 1 {
		t.Fatalf("the point fired %d times; the coordinator boundary was not reached",
			injector.Fired(testfixtures.FaultDiskFullOnEventAppend))
	}
	if injector.Remaining(testfixtures.FaultDiskFullOnEventAppend) != 0 {
		t.Error("the arm was not consumed, so the coordinator boundary did not check it")
	}

	// The message and its draft task were committed BEFORE the fault-armed
	// requirement-graph append runs, and that first commit is untouched by
	// this fault point -- so they must still be found. Losing an
	// already-durable message because a LATER step failed would itself be a
	// form of corruption this boundary must not produce.
	page, err := application.repos.ListMessages(t.Context(), storage.ListMessages{ThreadID: threadID, Limit: 10})
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Messages) != 1 {
		t.Fatalf("messages after the faulted send = %d, want exactly 1", len(page.Messages))
	}
	task, found, err := application.repos.GetTaskByRequestMessage(t.Context(), page.Messages[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	if !found {
		t.Fatal("the draft task committed alongside the message was not found")
	}

	// STATE INTACT: no half-written requirement-graph event. The fault fired
	// before AppendTaskEvent's INSERT committed, so the event this call was
	// trying to write must not exist at all yet.
	eventKey := requirementGraphEventKeyForTest(idempotencyKey)
	if _, eventFound, err := application.repos.FindTaskEventByIdempotencyKey(t.Context(), task.ID, eventKey); err != nil {
		t.Fatal(err)
	} else if eventFound {
		t.Fatal("a requirement-graph event exists despite the append that would create it having faulted")
	}

	// Recovery: the same idempotency key, unfaulted, must both replay the
	// already-committed message/task and complete the requirement-graph
	// event exactly once -- proving the faulted attempt left nothing behind
	// that would make this retry produce a duplicate or a conflict.
	application.database.SetFaultInjector(nil)
	retried, err := client.SendMessage(ctx, &codefluxv1.SendMessageRequest{
		Control:  &codefluxv1.MutationControl{IdempotencyKey: idempotencyKey, ExpectedRevision: &sendRevision},
		ThreadId: created.GetThread().GetThreadId(), Body: "AUDIT-027 fault probe", CreateDraftTask: true,
	})
	if err != nil {
		t.Fatalf("the recovery retry after clearing the fault failed: %v", err)
	}
	retriedTaskID, err := transport.TaskIDFromProto(retried.GetDraftTask().GetTaskId())
	if err != nil {
		t.Fatal(err)
	}
	if retriedTaskID != task.ID {
		t.Fatalf("recovery retry produced a different task: got %s, want %s", retriedTaskID, task.ID)
	}
	event, eventFound, err := application.repos.FindTaskEventByIdempotencyKey(t.Context(), task.ID, eventKey)
	if err != nil {
		t.Fatal(err)
	}
	if !eventFound {
		t.Fatal("the recovery retry did not complete the requirement-graph event")
	}
	if event.EventType != "task.requirement-accepted" {
		t.Fatalf("recovered event type = %q, want task.requirement-accepted", event.EventType)
	}
}

// requirementGraphEventKeyForTest reproduces thread_service.go's own
// ensureDraftTaskRequirementGraph idempotency-key derivation (unexported,
// same package) so this test can look the event up without depending on a
// response body a faulted RPC call never returned.
func requirementGraphEventKeyForTest(commandKey string) string {
	digest := sha256.Sum256([]byte(commandKey))
	return "graph-requirement:" + base64.RawURLEncoding.EncodeToString(digest[:])
}
