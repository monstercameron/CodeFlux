package coordinator

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	codefluxv1 "codeflux.dev/codeflux/api/gen/codeflux/v1"
	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/storage"
	"codeflux.dev/codeflux/internal/transport"
	"codeflux.dev/codeflux/migrations"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/metadata"
)

func TestAUDIT009a_StartupFlowUsesRealApplicationDatabaseHealthAndRecovery(t *testing.T) {
	t.Run("clean migrated database", func(t *testing.T) {
		root := t.TempDir()
		application, err := StartApplication(t.Context(), audit009aApplicationOptions(root))
		if err != nil {
			t.Fatal(err)
		}
		assertAUDIT009aHealthyApplication(t, application)
		if len(application.RecoveryCandidates()) != 0 ||
			len(application.TaskRunRecoveryCandidates()) != 0 ||
			len(application.RecoveryAssessments()) != 0 {
			t.Fatal("clean startup invented a recovery candidate")
		}
		if duplicate, err := StartApplication(t.Context(), audit009aApplicationOptions(root)); err == nil {
			_ = duplicate.Shutdown(context.Background())
			t.Fatal("second coordinator acquired the same database instance lock")
		} else if !strings.Contains(err.Error(), "another Codeflux coordinator") {
			t.Fatalf("duplicate startup error = %v, want instance-lock refusal", err)
		}
		if err := application.Shutdown(t.Context()); err != nil {
			t.Fatal(err)
		}
	})

	t.Run("committed incomplete run", func(t *testing.T) {
		root := t.TempDir()
		databasePath := filepath.Join(root, "codeflux.db")
		command := exec.Command(os.Args[0], "-test.run=^TestApplicationCrashHelper$")
		command.Env = append(
			os.Environ(),
			applicationCrashDatabase+"="+databasePath,
			applicationCrashParentPID+"="+itoa(os.Getpid()),
		)
		if output, err := command.CombinedOutput(); err != nil {
			t.Fatalf("seed crash recovery database: %v\n%s", err, output)
		}

		application, err := StartApplication(t.Context(), audit009aApplicationOptions(root))
		if err != nil {
			t.Fatal(err)
		}
		defer func() {
			if err := application.Shutdown(context.Background()); err != nil {
				t.Errorf("shutdown recovered application: %v", err)
			}
		}()
		assertAUDIT009aHealthyApplication(t, application)
		_, _, _, taskID, runID := crashFixtureIDs(t)
		candidates := application.RecoveryCandidates()
		if len(candidates) != 1 || candidates[0].Lease.TaskID != taskID ||
			candidates[0].Lease.RunID != runID {
			t.Fatalf("startup recovery candidates = %#v", candidates)
		}
		if taskRuns := application.TaskRunRecoveryCandidates(); len(taskRuns) != 0 {
			t.Fatalf("leased run was also classified as unowned: %#v", taskRuns)
		}
		assessments := application.RecoveryAssessments()
		if len(assessments) != 1 || assessments[0].TaskID != taskID ||
			assessments[0].RunID != runID {
			t.Fatalf("startup recovery assessments = %#v", assessments)
		}
		if task, err := application.Repositories().GetTask(t.Context(), taskID); err != nil {
			t.Fatal(err)
		} else if task.State != "recovery-required" {
			t.Fatalf("incomplete task startup state = %s", task.State)
		}
	})
}

func audit009aApplicationOptions(root string) ApplicationOptions {
	return ApplicationOptions{
		DatabasePath:      filepath.Join(root, "codeflux.db"),
		BackupDirectory:   filepath.Join(root, "backups"),
		ListenAddress:     "127.0.0.1:0",
		TaskListenAddress: "127.0.0.1:0",
		Random: func(destination []byte) (int, error) {
			for index := range destination {
				destination[index] = byte(index + 1)
			}
			return len(destination), nil
		},
	}
}

func assertAUDIT009aHealthyApplication(t *testing.T, application *Application) {
	t.Helper()
	for _, address := range []string{application.Address(), application.TaskControlAddress()} {
		host, port, err := net.SplitHostPort(address)
		if err != nil {
			t.Fatalf("startup address %q: %v", address, err)
		}
		if host != "127.0.0.1" || port == "" || port == "0" {
			t.Fatalf("startup bound outside deterministic loopback policy: %q", address)
		}
	}
	response, err := (&http.Client{Timeout: 5 * time.Second}).Get(
		"http://" + application.Address() + "/healthz",
	)
	if err != nil {
		t.Fatalf("startup health request: %v", err)
	}
	defer response.Body.Close()
	body, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatal(err)
	}
	if response.StatusCode != http.StatusOK ||
		!strings.Contains(string(body), `"status":"ok"`) ||
		!strings.Contains(string(body), `"migrations":"current"`) {
		t.Fatalf("startup health = %d %s", response.StatusCode, body)
	}
	diagnostics, err := application.database.Diagnose(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if diagnostics.SchemaVersion != migrations.LatestVersion() || diagnostics.FailedMigrations != 0 {
		t.Fatalf("startup migration diagnostics = %#v", diagnostics)
	}
}

func TestAUDIT009c3_RequirementJourneyThroughGeneratedClients(t *testing.T) {
	root := t.TempDir()
	repositoryPath := filepath.Join(root, "repo")
	initializeCoordinatorGitRepository(t, repositoryPath)
	application, err := StartApplication(t.Context(), ApplicationOptions{
		DatabasePath:    filepath.Join(root, "codeflux.sqlite3"),
		BackupDirectory: filepath.Join(root, "backups"),
		ListenAddress:   "127.0.0.1:0", TaskListenAddress: "127.0.0.1:0",
		WorktreeRoot:     filepath.Join(root, "worktrees"),
		WorkerExecutable: buildCoordinatorWorkerExecutable(t),
		TaskControls:     &applicationTaskControlStub{},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = application.Shutdown(context.Background()) })

	projectID, _ := domain.NewProjectID()
	repositoryID, _ := domain.NewRepositoryID()
	seedThreadID, _ := domain.NewThreadID()
	seedTaskID, _ := domain.NewTaskID()
	workspaceID, _ := domain.NewWorkspaceID()
	if _, err := application.repos.CreateProject(t.Context(), storage.CreateProject{ID: projectID, Name: "Generated journey"}); err != nil {
		t.Fatal(err)
	}
	if _, err := application.repos.CreateRepository(t.Context(), storage.CreateRepository{
		ID: repositoryID, ProjectID: projectID, CanonicalPath: repositoryPath,
		GitIdentity: strings.Repeat("f", 40),
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := application.repos.CreateThread(t.Context(), storage.CreateThread{
		ID: seedThreadID, ProjectID: projectID, RepositoryID: repositoryID, Title: "Workspace seed",
	}); err != nil {
		t.Fatal(err)
	}
	seedTask, err := application.repos.CreateTask(t.Context(), storage.CreateTask{
		ID: seedTaskID, ThreadID: seedThreadID, RepositoryID: repositoryID,
		PolicyPreset: domain.PolicyPresetBalanced, ReasoningEffort: domain.ReasoningEffortStandard,
		RiskLevel: domain.RiskLevelRoutine, RequiredAssurance: domain.AssuranceLevelRuntimeOnly,
		IdempotencyKey: "journey-workspace-seed",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := application.repos.CreateWorktreeBinding(t.Context(), storage.CreateWorktreeBinding{
		WorkspaceID: workspaceID, TaskID: seedTask.ID, RepositoryID: repositoryID,
		BaseRevision: strings.Repeat("1", 40), HeadRevision: strings.Repeat("1", 40),
		BranchName: "codeflux/journey-seed", WorktreePath: repositoryPath,
	}); err != nil {
		t.Fatal(err)
	}

	connection, err := grpc.NewClient(application.TaskControlAddress(), grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = connection.Close() })
	threadClient := codefluxv1.NewThreadServiceClient(connection)
	taskClient := codefluxv1.NewTaskServiceClient(connection)
	ctx := metadata.AppendToOutgoingContext(t.Context(), transport.SessionMetadataKey, application.BrowserSessionSecret())
	control := func(key string, revision uint64) *codefluxv1.MutationControl {
		return &codefluxv1.MutationControl{IdempotencyKey: key, ExpectedRevision: &revision}
	}
	workspaceIdentity, _ := transport.WorkspaceIDToProto(workspaceID)
	thread, err := threadClient.CreateThread(ctx, &codefluxv1.CreateThreadRequest{
		Control:     &codefluxv1.MutationControl{IdempotencyKey: "journey-thread"},
		WorkspaceId: workspaceIdentity, Title: "Deterministic scheduling",
	})
	if err != nil {
		t.Fatal(err)
	}
	threadID := thread.GetThread().GetThreadId()

	submitted, err := threadClient.SendMessage(ctx, &codefluxv1.SendMessageRequest{
		Control:         control("submit-01", thread.GetThread().GetRevision()),
		ThreadId:        threadID,
		Body:            "Add internal/scheduler/scheduler.go with deterministic scheduling.",
		CreateDraftTask: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if submitted.DraftTask.GetState() != "draft" || submitted.DraftTask.GetPlanRevision() != 0 {
		t.Fatalf("submit result = %+v", submitted.DraftTask)
	}

	duplicate, err := threadClient.SendMessage(ctx, &codefluxv1.SendMessageRequest{
		Control:         control("submit-01", thread.GetThread().GetRevision()),
		ThreadId:        threadID,
		Body:            "Add internal/scheduler/scheduler.go with deterministic scheduling.",
		CreateDraftTask: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if duplicate.Message.GetMessageId().GetValue() != submitted.Message.GetMessageId().GetValue() {
		t.Fatal("duplicate delivery did not return the original result")
	}

	created, err := taskClient.CreateTask(ctx, &codefluxv1.CreateTaskRequest{
		Control:  &codefluxv1.MutationControl{IdempotencyKey: "forecast-01"},
		ThreadId: threadID, SourceMessageId: submitted.Message.GetMessageId(),
		Requirement: submitted.Message.GetBody().GetValue(), TaskClass: "feature",
		AffectedPackages: []string{"internal/scheduler"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if created.Task.GetTaskId().GetValue() != submitted.DraftTask.GetTaskId().GetValue() {
		t.Fatalf("forecast did not reuse submitted draft: submitted=%#v created=%#v", submitted.DraftTask, created.Task)
	}
	forecasted, err := taskClient.GetTask(ctx, &codefluxv1.GetTaskRequest{TaskId: created.Task.GetTaskId()})
	if err != nil {
		t.Fatal(err)
	}
	if forecasted.Task.GetForecast() == nil || forecasted.Task.GetHardBudget() == nil {
		t.Fatalf("forecast or hard budget is absent from authoritative task: %#v", forecasted.Task)
	}
	built, err := taskClient.BuildPlan(ctx, &codefluxv1.BuildPlanRequest{
		Control: control("plan-01", created.Task.GetRevision()), TaskId: created.Task.GetTaskId(),
	})
	if err != nil {
		t.Fatal(err)
	}
	if built.Plan.GetRevision() != 1 || built.Task.GetState() != string(domain.TaskStateAwaitingPlanApproval) {
		t.Fatalf("built plan = %#v, task = %#v", built.Plan, built.Task)
	}
	page, err := threadClient.GetThreadPage(ctx, &codefluxv1.GetThreadPageRequest{ThreadId: threadID, Page: &codefluxv1.PageRequest{Limit: 10}})
	if err != nil {
		t.Fatal(err)
	}
	redirect, err := threadClient.SendMessage(ctx, &codefluxv1.SendMessageRequest{
		Control: control("redirect-01", page.Thread.GetRevision()), ThreadId: threadID,
		Body: "Revise the plan to validate cancellation at every boundary.",
	})
	if err != nil {
		t.Fatal(err)
	}
	revised, err := taskClient.RevisePlan(ctx, &codefluxv1.RevisePlanRequest{
		Control: control("revise-01", built.Task.GetRevision()), TaskId: built.Task.GetTaskId(),
		ExpectedPlanRevision: built.Plan.GetRevision(), SourceMessageId: redirect.Message.GetMessageId(),
	})
	if err != nil {
		t.Fatal(err)
	}
	if revised.Plan.GetRevision() != 2 || revised.Plan.GetSupersedesRevision() != 1 {
		t.Fatalf("revised plan = %#v", revised.Plan)
	}
	approved, err := taskClient.ApprovePlan(ctx, &codefluxv1.ApprovePlanRequest{
		Control: control("approve-01", revised.Task.GetRevision()), TaskId: revised.Task.GetTaskId(),
	})
	if err != nil {
		t.Fatal(err)
	}
	if approved.Task.GetState() != string(domain.TaskStateReady) || approved.PreflightRevision == 0 {
		t.Fatalf("approval = %#v", approved)
	}
	started, err := taskClient.StartTask(ctx, &codefluxv1.StartTaskRequest{
		Control: control("start-01", approved.Task.GetRevision()), TaskId: approved.Task.GetTaskId(),
		ApprovedPlanRevision: revised.Plan.GetRevision(), PreflightRevision: approved.PreflightRevision,
	})
	if err != nil {
		t.Fatal(err)
	}
	if started.Task.GetState() != "running" {
		t.Fatalf("started state = %q", started.Task.GetState())
	}
	taskID, err := transport.TaskIDFromProto(created.Task.GetTaskId())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := application.repos.GetWorktreeBinding(ctx, taskID); err != nil {
		t.Fatalf("start did not create a real worktree: %v", err)
	}
	durablePlan, err := application.repos.GetCurrentPlanRevision(ctx, taskID)
	if err != nil {
		t.Fatal(err)
	}
	if durablePlan.Revision != revised.Plan.GetRevision() || durablePlan.ApprovalID == nil ||
		durablePlan.RedirectMessageID == nil {
		t.Fatalf("started run lacks exact revised-plan authority: %#v", durablePlan)
	}
}

func TestValidationReviewDecisionMatrix(t *testing.T) {
	t.Parallel()

	t.Run("accept", func(t *testing.T) {
		review := reviewFlow{diff: "diff-2", validationRevision: 4, taskRevision: 7, state: "review"}
		if err := review.accept("diff-2", 4, 7); err != nil {
			t.Fatal(err)
		}
		if review.state != "accepted" || !review.episodeFinalized {
			t.Fatalf("accept = %+v", review)
		}
	})
	t.Run("repair reject rollback", func(t *testing.T) {
		review := reviewFlow{diff: "diff-2", validationRevision: 4, taskRevision: 7, state: "review"}
		review.repair()
		if review.state != "planning" || review.planRevision != 1 {
			t.Fatalf("repair = %+v", review)
		}
		review.state = "review"
		review.reject()
		if review.state != "rejected" {
			t.Fatalf("reject = %+v", review)
		}
		review.rollback()
		if review.state != "rolled-back" || !review.checkpointRestored {
			t.Fatalf("rollback = %+v", review)
		}
	})
	t.Run("stale review", func(t *testing.T) {
		review := reviewFlow{diff: "diff-2", validationRevision: 4, taskRevision: 7, state: "review"}
		before := review
		err := review.accept("diff-1", 3, 6)
		if !errors.Is(err, errStaleReview) {
			t.Fatalf("accept error = %v", err)
		}
		if !reflect.DeepEqual(review, before) {
			t.Fatalf("stale review mutated state: before=%+v after=%+v", before, review)
		}
	})
}

func TestReconnectReplayCommitDuplicateAndStaleProjection(t *testing.T) {
	t.Parallel()

	journal := replayJournal{}
	first := journal.append("task-running")
	if first.delivered || !first.committed {
		t.Fatalf("append exposed an uncommitted event: %+v", first)
	}
	journal.deliver(1)
	journal.deliver(1)
	journal.append("task-review")
	journal.deliver(2)
	if !slices.Equal(journal.projection, []string{"task-running", "task-review"}) {
		t.Fatalf("duplicate changed projection: %v", journal.projection)
	}
	replay := journal.reconnect(0, 1)
	if !replay.snapshot || !slices.Equal(replay.events, []string{"task-running", "task-review"}) {
		t.Fatalf("stale replay = %+v", replay)
	}
	resume := journal.reconnect(1, 1)
	if resume.snapshot || !slices.Equal(resume.events, []string{"task-review"}) {
		t.Fatalf("resume replay = %+v", resume)
	}
}

func TestCrashClassificationNeverRepeatsAmbiguousAction(t *testing.T) {
	t.Parallel()

	testCases := []struct {
		name           string
		intent         bool
		started        bool
		outcome        bool
		patch          bool
		corrupt        bool
		want           string
		wantExecutions int
	}{
		{name: "no intent", want: "safe-resume", wantExecutions: 1},
		{name: "ambiguous", intent: true, started: true, want: "reconcile-only"},
		{name: "known outcome", intent: true, started: true, outcome: true, want: "safe-resume", wantExecutions: 1},
		{name: "patch survives", intent: true, started: true, patch: true, want: "patch-only"},
		{name: "corruption", intent: true, corrupt: true, want: "unrecoverable"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			classification, executions := classifyCrash(testCase.intent, testCase.started, testCase.outcome, testCase.patch, testCase.corrupt)
			if classification != testCase.want || executions != testCase.wantExecutions {
				t.Fatalf("classification/executions = %s/%d; want %s/%d", classification, executions, testCase.want, testCase.wantExecutions)
			}
			if classification == "reconcile-only" && executions != 0 {
				t.Fatal("ambiguous action was repeated")
			}
		})
	}
}

func TestPreWorkRetrievalAndAtomAdmissionEnforceEligibility(t *testing.T) {
	t.Parallel()

	artifacts := []retrievalArtifact{
		{id: "exact-current", fingerprint: "fp-1", similarity: 0.4, applicable: true, assured: true},
		{id: "vector-ineligible", fingerprint: "fp-old", similarity: 0.99, applicable: false, assured: true},
		{id: "vector-unassured", fingerprint: "fp-old", similarity: 0.98, applicable: true, assured: false},
		{id: "vector-eligible", fingerprint: "fp-old", similarity: 0.85, applicable: true, assured: true},
	}
	result := retrieveEvidence("fp-1", artifacts)
	if !slices.Equal(result, []string{"exact-current", "vector-eligible"}) {
		t.Fatalf("retrieval result = %v", result)
	}
	if admitAtom("bad name", "Summary\nEvidence: e-1\nApplicability: all\nInvalidation: never") {
		t.Fatal("invalid atom name admitted")
	}
	if admitAtom("safe-retry", "Summary only") {
		t.Fatal("undocumented atom admitted")
	}
	if !admitAtom("safe-retry", "Summary\nEvidence: e-1\nApplicability: retryable-effects\nInvalidation: provider-change") {
		t.Fatal("eligible atom rejected")
	}
}

var errStaleReview = errors.New("stale review")

type reviewFlow struct {
	diff               string
	validationRevision uint64
	taskRevision       uint64
	planRevision       uint64
	state              string
	episodeFinalized   bool
	checkpointRestored bool
}

func (flow *reviewFlow) accept(diff string, validationRevision, taskRevision uint64) error {
	if diff != flow.diff || validationRevision != flow.validationRevision || taskRevision != flow.taskRevision {
		return errStaleReview
	}
	flow.state = "accepted"
	flow.episodeFinalized = true
	return nil
}

func (flow *reviewFlow) repair() {
	flow.state = "planning"
	flow.planRevision++
}

func (flow *reviewFlow) reject() {
	flow.state = "rejected"
}

func (flow *reviewFlow) rollback() {
	flow.state = "rolled-back"
	flow.checkpointRestored = true
}

type replayEvent struct {
	sequence  int
	body      string
	committed bool
	delivered bool
}

type replayJournal struct {
	events     []replayEvent
	projection []string
	applied    map[int]bool
}

func (journal *replayJournal) append(body string) replayEvent {
	event := replayEvent{sequence: len(journal.events) + 1, body: body, committed: true}
	journal.events = append(journal.events, event)
	return event
}

func (journal *replayJournal) deliver(sequence int) {
	if journal.applied == nil {
		journal.applied = make(map[int]bool)
	}
	event := &journal.events[sequence-1]
	if !event.committed || journal.applied[sequence] {
		return
	}
	event.delivered = true
	journal.applied[sequence] = true
	journal.projection = append(journal.projection, event.body)
}

type replayResult struct {
	snapshot bool
	events   []string
}

func (journal replayJournal) reconnect(after, retainedAfter int) replayResult {
	result := replayResult{snapshot: after < retainedAfter}
	for _, event := range journal.events {
		if event.sequence > after {
			result.events = append(result.events, event.body)
		}
	}
	return result
}

func classifyCrash(intent, started, outcome, patch, corrupt bool) (string, int) {
	switch {
	case corrupt:
		return "unrecoverable", 0
	case patch:
		return "patch-only", 0
	case intent && started && !outcome:
		return "reconcile-only", 0
	default:
		return "safe-resume", 1
	}
}

type retrievalArtifact struct {
	id          string
	fingerprint string
	similarity  float64
	applicable  bool
	assured     bool
}

func retrieveEvidence(fingerprint string, artifacts []retrievalArtifact) []string {
	var exact []string
	var vector []retrievalArtifact
	for _, artifact := range artifacts {
		if !artifact.applicable || !artifact.assured {
			continue
		}
		if artifact.fingerprint == fingerprint {
			exact = append(exact, artifact.id)
			continue
		}
		if artifact.similarity >= 0.8 {
			vector = append(vector, artifact)
		}
	}
	slices.SortFunc(vector, func(left, right retrievalArtifact) int {
		switch {
		case left.similarity > right.similarity:
			return -1
		case left.similarity < right.similarity:
			return 1
		default:
			return 0
		}
	})
	for _, artifact := range vector {
		exact = append(exact, artifact.id)
	}
	return exact
}

func admitAtom(name, documentation string) bool {
	if name == "" {
		return false
	}
	for _, character := range name {
		if (character < 'a' || character > 'z') && (character < '0' || character > '9') && character != '-' {
			return false
		}
	}
	required := []string{"Evidence:", "Applicability:", "Invalidation:"}
	for _, heading := range required {
		if !contains(documentation, heading) {
			return false
		}
	}
	return true
}

func contains(value, fragment string) bool {
	for index := 0; index+len(fragment) <= len(value); index++ {
		if value[index:index+len(fragment)] == fragment {
			return true
		}
	}
	return false
}

func itoa(value int) string {
	if value == 0 {
		return "0"
	}
	var digits [20]byte
	index := len(digits)
	for value > 0 {
		index--
		digits[index] = byte('0' + value%10)
		value /= 10
	}
	return string(digits[index:])
}
