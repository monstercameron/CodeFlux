package worker

import (
	"database/sql"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"testing"
	"time"

	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/executor"
	"codeflux.dev/codeflux/internal/redact"
	"codeflux.dev/codeflux/internal/storage"
	"codeflux.dev/codeflux/internal/testfixtures"

	_ "modernc.org/sqlite"
)

// TestAUDIT027_AnInjectedFaultReachesTheRealWorkerAttributionBoundary covers
// the worker half of AUDIT-027, reconciling part of M22-036 through M22-050
// and M22-G03.
//
// internal/executor already consults the declared fault vocabulary at the
// mediated command boundary. What AUDIT-027 also names is "worker": the
// worker-resident ToolService that attributes a command to its own durable
// lease and OS process, consumes the exact durable grant that authorizes it,
// and records the subprocess outcome -- all BEFORE and AFTER the same
// executor call the command test already covers. Nothing wired that path
// before this test: ToolService.go had no test file at all, and its own doc
// comment says it "is not yet wired in as the production path" (reserved for
// agent_execution.go, excluded from this packet).
//
// This runs the real ToolService against a real migrated SQLite database and
// arms the same FaultPointBeforeCommandStart the executor package's own test
// arms, then checks the state a worker-specific fault could leave torn: the
// durable attribution row and the grant it consumed.
func TestAUDIT027_AnInjectedFaultReachesTheRealWorkerAttributionBoundary(t *testing.T) {
	repositories, taskID, runID, worktree := seedRealTaskForWorkerFaultTest(t, 27_100)
	lease := createAttributableWorkerLease(t, repositories, taskID, runID, "lease-27100", 27100)

	request, actionSHA256 := realCommandToolRequest(t, taskID, runID, worktree, "audit027-fault-worker")
	decision := createGrantedPermissionDecision(t, repositories, taskID, 27_101, actionSHA256)
	classification := executor.AuthorityClassification{
		Outcome:        executor.OutcomeTaskScoped,
		Required:       executor.RequiredAuthority(request),
		ScopeHash:      actionSHA256,
		MatchedGrantID: decision.ID,
	}

	pipeline := workerFaultTestRedactor(t)
	service, err := NewToolService(repositories, worktree, lease.ID, 27100, pipeline, nil)
	if err != nil {
		t.Fatal(err)
	}

	injector := testfixtures.NewFaultInjector()
	if err := injector.Arm(
		testfixtures.FaultPoint(executor.FaultPointBeforeCommandStart), 1,
		"audit-027 worker boundary check",
	); err != nil {
		t.Fatal(err)
	}

	_, err = service.ExecuteTool(t.Context(), executor.AuthorizedToolRequest{
		Request: request, Classification: classification,
		Faults: testfixtures.StringPointInjector{Injector: injector},
	})
	if !errors.Is(err, testfixtures.ErrInjectedFault) {
		t.Fatalf("ExecuteTool returned %v, want the injected fault", err)
	}
	if injector.Fired(testfixtures.FaultPoint(executor.FaultPointBeforeCommandStart)) != 1 {
		t.Fatalf("the point fired %d times; the worker boundary was not reached",
			injector.Fired(testfixtures.FaultPoint(executor.FaultPointBeforeCommandStart)))
	}
	if injector.Remaining(testfixtures.FaultPoint(executor.FaultPointBeforeCommandStart)) != 0 {
		t.Error("the arm was not consumed, so the worker boundary did not check it")
	}

	// STATE INTACT, not merely reported. A worker-attributed command that
	// crashes before its process exists must not leave the durable
	// attribution row open forever -- that is the worker-specific "orphaned
	// lock" this boundary can produce, distinct from the command boundary's
	// own file/process concerns, which internal/executor's test already
	// covers.
	attributions, err := repositories.ListWorkerToolExecutionAttributions(t.Context(), taskID)
	if err != nil {
		t.Fatal(err)
	}
	if len(attributions) != 1 {
		t.Fatalf("attribution rows = %d, want exactly 1", len(attributions))
	}
	attribution := attributions[0]
	if attribution.Outcome != storage.WorkerToolExecutionAttributed {
		t.Fatalf("attribution outcome = %q, want attributed", attribution.Outcome)
	}
	if !attribution.ExitRecorded {
		t.Fatal("the attribution was left open (exit not recorded) after the fault -- " +
			"an orphaned attribution a later reconciliation pass would have to find")
	}
	if attribution.ExitSucceeded == nil || *attribution.ExitSucceeded {
		t.Fatalf("exit succeeded = %v, want a recorded failure", attribution.ExitSucceeded)
	}
	if attribution.CompletedAt == nil {
		t.Fatal("the attribution has no completion timestamp despite exit_recorded=true")
	}

	// The grant was consumed exactly once, not left pending and not spent
	// twice: a fault before the process exists must not let the same
	// allow-once grant be silently reusable, and must not double-spend it
	// either.
	uses, err := repositories.CountRowsForTest("permission_grant_uses")
	if err != nil {
		t.Fatal(err)
	}
	if uses != 1 {
		t.Fatalf("permission_grant_uses rows = %d, want exactly 1", uses)
	}
}

// TestAUDIT027_AnUnarmedWorkerInjectorChangesNothing proves wiring the fault
// check into the worker's attribution layer costs nothing when no fault is
// armed: the real command still runs to completion and its outcome is
// durably recorded as a success.
func TestAUDIT027_AnUnarmedWorkerInjectorChangesNothing(t *testing.T) {
	repositories, taskID, runID, worktree := seedRealTaskForWorkerFaultTest(t, 27_200)
	lease := createAttributableWorkerLease(t, repositories, taskID, runID, "lease-27200", 27200)

	request, actionSHA256 := realCommandToolRequest(t, taskID, runID, worktree, "audit027-unarmed-worker")
	decision := createGrantedPermissionDecision(t, repositories, taskID, 27_201, actionSHA256)
	classification := executor.AuthorityClassification{
		Outcome:        executor.OutcomeTaskScoped,
		Required:       executor.RequiredAuthority(request),
		ScopeHash:      actionSHA256,
		MatchedGrantID: decision.ID,
	}

	pipeline := workerFaultTestRedactor(t)
	service, err := NewToolService(repositories, worktree, lease.ID, 27200, pipeline, nil)
	if err != nil {
		t.Fatal(err)
	}
	injector := testfixtures.NewFaultInjector()

	result, err := service.ExecuteTool(t.Context(), executor.AuthorizedToolRequest{
		Request: request, Classification: classification,
		Faults: testfixtures.StringPointInjector{Injector: injector},
	})
	if err != nil {
		t.Fatalf("an unarmed injector broke a real worker-attributed execution: %v", err)
	}
	if result.State != "succeeded" {
		t.Fatalf("state = %q, want succeeded", result.State)
	}

	attributions, err := repositories.ListWorkerToolExecutionAttributions(t.Context(), taskID)
	if err != nil {
		t.Fatal(err)
	}
	if len(attributions) != 1 || attributions[0].ExitSucceeded == nil || !*attributions[0].ExitSucceeded {
		t.Fatalf("attribution rows = %#v, want exactly one successful record", attributions)
	}
}

// seedRealTaskForWorkerFaultTest opens a fresh migrated SQLite database and
// creates the project/repository/thread/task chain a worker-attributed
// execution needs, mirroring internal/gitwork's own real-database fixture
// pattern (edit_event_integration_test.go) so this test exercises the same
// kind of real boundary rather than a map fake.
func seedRealTaskForWorkerFaultTest(
	t *testing.T, seed int,
) (repositories *storage.Repositories, taskID domain.TaskID, runID domain.RunID, worktree string) {
	t.Helper()
	root := t.TempDir()
	databasePath := filepath.Join(root, "codeflux.sqlite3")
	database, err := storage.Open(t.Context(), storage.OpenOptions{Path: databasePath})
	if err != nil {
		t.Fatalf("open database: %v", err)
	}
	t.Cleanup(func() { _ = database.Close(t.Context()) })
	if _, err := database.Migrate(t.Context(), storage.MigrationOptions{
		ApplicationVersion: "audit-027-worker-test",
		BackupDirectory:    filepath.Join(root, "backups"),
		AvailableBytes:     func(string) (uint64, error) { return ^uint64(0), nil },
	}); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	repositories, err = storage.NewRepositories(database, time.Now)
	if err != nil {
		t.Fatalf("build repositories: %v", err)
	}

	projectID, _ := domain.NewProjectID()
	repositoryID, _ := domain.NewRepositoryID()
	threadID, _ := domain.NewThreadID()
	taskID, _ = domain.NewTaskID()
	runID, _ = domain.NewRunID()
	if _, err := repositories.CreateProject(t.Context(), storage.CreateProject{
		ID: projectID, Name: "AUDIT-027 worker fixture",
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := repositories.CreateRepository(t.Context(), storage.CreateRepository{
		ID: repositoryID, ProjectID: projectID,
		CanonicalPath: filepath.Join(root, "repository"),
		GitIdentity:   "audit-027-worker-repository",
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := repositories.CreateThread(t.Context(), storage.CreateThread{
		ID: threadID, ProjectID: projectID, RepositoryID: repositoryID, Title: "AUDIT-027",
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := repositories.CreateTask(t.Context(), storage.CreateTask{
		ID: taskID, ThreadID: threadID, RepositoryID: repositoryID,
		PolicyPreset:    domain.PolicyPresetBalanced,
		ReasoningEffort: domain.ReasoningEffortStandard, RiskLevel: domain.RiskLevelRoutine,
		RequiredAssurance: domain.AssuranceLevelRuntimeOnly, SettingsRevision: 0,
		IdempotencyKey: "audit-027-worker-task",
	}); err != nil {
		t.Fatal(err)
	}
	// No exported narrow constructor exists for a bare `runs` row -- every
	// production path reaches it through the larger preflight/execution
	// pipeline this packet does not own. internal/storage's own test suite
	// inserts the row directly for the same reason (createToolTestRun); this
	// does the same over a short-lived second connection to the same file,
	// closed immediately after the one insert.
	insertRawRunFixture(t, databasePath, runID, taskID)

	return repositories, taskID, runID, filepath.Join(root, "worktree")
}

// insertRawRunFixture writes the one `runs` row a worker lease's foreign key
// requires. It is deliberately narrow: one INSERT, one short-lived
// connection, closed before the real repositories connection does anything
// else with the file.
func insertRawRunFixture(t *testing.T, databasePath string, runID domain.RunID, taskID domain.TaskID) {
	t.Helper()
	urlPath := filepath.ToSlash(databasePath)
	if filepath.VolumeName(databasePath) != "" {
		urlPath = "/" + urlPath
	}
	location := &url.URL{Scheme: "file", Path: urlPath}
	query := location.Query()
	query.Add("_pragma", "foreign_keys(1)")
	query.Add("_pragma", "busy_timeout(5000)")
	query.Set("_txlock", "immediate")
	location.RawQuery = query.Encode()

	connection, err := sql.Open("sqlite", location.String())
	if err != nil {
		t.Fatalf("open raw run fixture connection: %v", err)
	}
	defer connection.Close()
	if _, err := connection.ExecContext(
		t.Context(),
		`INSERT INTO runs (
			id, task_id, state, attempt, task_revision, idempotency_key,
			created_at_unix_micros, updated_at_unix_micros
		) VALUES (?, ?, 'pending', 1, 0, ?, 1, 1)`,
		runID.String(), taskID.String(), "audit-027-worker-run-"+runID.String(),
	); err != nil {
		t.Fatalf("insert raw run fixture: %v", err)
	}
}

// createAttributableWorkerLease acquires a real worker lease and records its
// process id, mirroring internal/storage's own createAttributableLease
// fixture (worker_tool_execution_repository_test.go) so ConsumeGrant
// ForAttributedExecution has a live worker to attribute to.
func createAttributableWorkerLease(
	t *testing.T,
	repositories *storage.Repositories,
	taskID domain.TaskID,
	runID domain.RunID,
	leaseID string,
	processID int,
) storage.WorkerLease {
	t.Helper()
	ctx := t.Context()
	lease, err := repositories.AcquireWorkerLease(ctx, storage.AcquireWorkerLease{
		ID: leaseID, TaskID: taskID, RunID: runID,
		ProtocolVersion: 1, ToolSchemaVersion: 1, PolicyRevision: 1,
		WorktreePath: "/fixture/worktree", Endpoint: "http://127.0.0.1:43119",
		SessionTokenSHA256: "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb",
	})
	if err != nil {
		t.Fatal(err)
	}
	started, err := repositories.RecordWorkerProcessStarted(ctx, storage.RecordWorkerProcessStarted{
		ID: lease.ID, ExpectedRevision: lease.Revision, ProcessID: processID,
	})
	if err != nil {
		t.Fatal(err)
	}
	return started
}

// createGrantedPermissionDecision records a real granted decision matching
// the exact action hash the request will present, so ConsumeGrantFor
// AttributedExecution's task-scoped branch has a real durable grant to
// consume rather than a denial.
func createGrantedPermissionDecision(
	t *testing.T,
	repositories *storage.Repositories,
	taskID domain.TaskID,
	seed int,
	actionSHA256 string,
) storage.PermissionDecision {
	t.Helper()
	ctx := t.Context()
	approvalID, err := domain.NewApprovalID()
	if err != nil {
		t.Fatal(err)
	}
	approval, err := repositories.CreateApproval(ctx, storage.CreateApproval{
		ID: approvalID, TaskID: taskID,
		Scope: "tool-authority", RequestReason: "audit-027 worker fixture",
		IdempotencyKey: "audit-027-worker-approval",
	})
	if err != nil {
		t.Fatal(err)
	}
	approval, err = repositories.ResolveApproval(ctx, storage.ResolveApproval{
		ID: approval.ID, ExpectedRevision: approval.Revision,
		To: domain.ApprovalRequestStateGranted, ResolutionReason: "audit-027 worker fixture",
	})
	if err != nil {
		t.Fatal(err)
	}
	mode := "allow-once"
	decision, err := repositories.RecordPermissionDecision(ctx, storage.RecordPermissionDecision{
		ID: "audit-027-worker-decision", ApprovalID: &approval.ID, TaskID: taskID,
		Decision: "granted", Capability: "privileged", ResourceScope: "worktree",
		Reason: "audit-027 worker fixture", Requester: "local-user",
		ToolName: string(executor.ToolRunCommand), ActionSHA256: actionSHA256,
		ArgumentsRedactedJSON: `["executable","argument"]`,
		SideEffectsJSON:       `["subprocess"]`, GrantMode: &mode,
	})
	if err != nil {
		t.Fatal(err)
	}
	return decision
}

// realCommandToolRequest builds a real run-command request whose executable
// is this test binary itself, invoked with a run filter matching nothing
// (`-test.run=^$`): it starts a real process and exits almost immediately
// with no test executed, which is what lets the "unarmed injector" test run
// the command all the way to a real success rather than only proving the
// fault path.
func realCommandToolRequest(
	t *testing.T,
	taskID domain.TaskID,
	runID domain.RunID,
	worktree string,
	idempotencyKey string,
) (executor.ToolRequest, string) {
	t.Helper()
	if err := os.MkdirAll(worktree, 0o700); err != nil {
		t.Fatal(err)
	}
	request := executor.ToolRequest{
		SchemaVersion: executor.ToolSchemaVersion,
		ID:            "req-" + idempotencyKey,
		TaskID:        taskID, RunID: runID,
		Name: executor.ToolRunCommand,
		Arguments: []executor.ToolArgument{
			{Name: "executable", Value: os.Args[0]},
			{Name: "argument", Value: "-test.run=^$"},
		},
		WorkingDirectory:    worktree,
		Timeout:             10 * time.Second,
		ClaimedAuthority:    executor.AuthorityPrivileged,
		ExpectedSideEffects: []executor.SideEffect{executor.EffectSubprocess},
		IdempotencyKey:      idempotencyKey,
		Requester:           "audit-027-worker-test",
	}
	return request, executor.ActionSHA256(request)
}

func workerFaultTestRedactor(t *testing.T) *redact.Pipeline {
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
