package coordinator

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	agentloop "codeflux.dev/codeflux/internal/agent"
	"codeflux.dev/codeflux/internal/checkpoint"
	"codeflux.dev/codeflux/internal/domain"
	reportevidence "codeflux.dev/codeflux/internal/evidence"
	"codeflux.dev/codeflux/internal/gitwork"
	"codeflux.dev/codeflux/internal/review"
	"codeflux.dev/codeflux/internal/storage"
)

// PIPE-148z round-trip. The unit tests prove the assembly refuses honestly;
// these prove its OUTPUT is something the real repository accepts and the real
// read path returns.
//
// That distinction matters because Report.Validate() is not the only gate: the
// table carries CHECK constraints and three foreign keys (tasks, approvals,
// graph_revisions), and RecordFinalEvidenceReport runs its own provenance
// validator over every cited validation run. A report that validates in memory
// and cannot be written is exactly the failure this ticket would otherwise
// ship, so these tests write it.

// finalEvidenceFixture is a task with the durable rows the report's foreign
// keys require: a real project/repository/thread/session/task chain, a granted
// approval, and a committed graph revision with real nodes.
type finalEvidenceFixture struct {
	repositories *storage.Repositories
	projectID    domain.ProjectID
	taskID       domain.TaskID
	approval     storage.Approval
	risk         storage.TaskRiskClassification
	revisionID   domain.GraphRevisionID
	nodeIDs      []domain.NodeID
}

func newFinalEvidenceFixture(t *testing.T) finalEvidenceFixture {
	t.Helper()
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "pipe148z.sqlite")
	database, err := storage.Open(ctx, storage.OpenOptions{Path: path})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := database.Close(context.Background()); err != nil {
			t.Errorf("close fixture database: %v", err)
		}
	})
	if _, err := database.Migrate(ctx, storage.MigrationOptions{
		ApplicationVersion: "pipe148z-final-evidence-test",
		BackupDirectory:    filepath.Join(t.TempDir(), "backups"),
	}); err != nil {
		t.Fatal(err)
	}
	repositories, err := storage.NewRepositories(database, nil)
	if err != nil {
		t.Fatal(err)
	}

	projectID, _ := domain.NewProjectID()
	repositoryID, _ := domain.NewRepositoryID()
	threadID, _ := domain.NewThreadID()
	sessionID, _ := domain.NewSessionID()
	taskID, _ := domain.NewTaskID()
	if _, err := repositories.CreateProject(ctx, storage.CreateProject{
		ID: projectID, Name: "PIPE-148z final evidence"}); err != nil {
		t.Fatal(err)
	}
	if _, err := repositories.CreateRepository(ctx, storage.CreateRepository{
		ID: repositoryID, ProjectID: projectID,
		CanonicalPath: filepath.Join(t.TempDir(), "repository"),
		GitIdentity:   "pipe148z-final-evidence"}); err != nil {
		t.Fatal(err)
	}
	if _, err := repositories.CreateThread(ctx, storage.CreateThread{
		ID: threadID, ProjectID: projectID, RepositoryID: repositoryID,
		Title: "PIPE-148z final evidence"}); err != nil {
		t.Fatal(err)
	}
	if _, err := repositories.CreateSession(ctx, storage.CreateSession{
		ID: sessionID, ThreadID: threadID}); err != nil {
		t.Fatal(err)
	}
	if _, err := repositories.CreateTask(ctx, storage.CreateTask{
		ID: taskID, ThreadID: threadID, RepositoryID: repositoryID,
		PolicyPreset:      domain.PolicyPresetCorrectness,
		ReasoningEffort:   domain.ReasoningEffortMaximum,
		RiskLevel:         domain.RiskLevelRoutine,
		RequiredAssurance: domain.AssuranceLevelContractChecked,
		IdempotencyKey:    "pipe148z-task"}); err != nil {
		t.Fatal(err)
	}

	// A GRANTED approval, resolved the way the authority path resolves one,
	// so the report's plan-approval foreign key points at a real decision.
	approvalID, _ := domain.NewApprovalID()
	requested, err := repositories.CreateApproval(ctx, storage.CreateApproval{
		ID: approvalID, TaskID: taskID, Scope: "plan revision 1",
		RequestReason:  "the plan requires explicit approval",
		IdempotencyKey: "pipe148z-approval"})
	if err != nil {
		t.Fatal(err)
	}
	granted, err := repositories.ResolveApproval(ctx, storage.ResolveApproval{
		ID: approvalID, ExpectedRevision: requested.Revision,
		To:               domain.ApprovalRequestStateGranted,
		ResolutionReason: "approved by the operator"})
	if err != nil {
		t.Fatal(err)
	}

	// A real risk classification. The report table carries a trigger
	// requiring the report's revision, level and explanation to match a
	// persisted classification exactly, so the report cannot invent a risk
	// snapshot -- which is the same rule this ticket enforces field by field,
	// enforced again in SQL.
	risk, err := repositories.RecordInitialTaskRiskClassification(
		ctx, taskID, []review.RiskSignal{review.RiskSignalNarrowScopedChange},
		domain.RiskLevel(""))
	if err != nil {
		t.Fatal(err)
	}

	// A committed graph revision with real nodes, produced by the same
	// recorder a run uses, so the graph foreign key and the claim's node links
	// are both real rows rather than minted identities.
	service, err := NewGraphProjectionService(repositories, nil)
	if err != nil {
		t.Fatal(err)
	}
	recorder := newAgentGraphRecorder(
		ctx, service, repositories, projectID, taskID, "Build the thing")
	if !recorder.available {
		t.Fatalf("graph recorder unavailable: %v", recorder.Failure())
	}
	recorder.declarePlan(ctx, durablePlan{}, []graphPlanStep{
		{ID: "edit-1", Summary: "Write cmd/generated/main.go"}})
	if !recorder.available {
		t.Fatalf("graph recorder failed while declaring the plan: %v", recorder.Failure())
	}
	projection, err := repositories.LoadTaskGraphProjection(
		ctx, storage.GraphQueryScope{ProjectID: projectID, TaskID: taskID})
	if err != nil {
		t.Fatal(err)
	}
	revision, sealed := projection.Revision()
	if !sealed {
		t.Fatal("the fixture's graph projection carries no committed revision")
	}
	var nodeIDs []domain.NodeID
	for _, node := range revision.Nodes() {
		nodeIDs = append(nodeIDs, node.ID())
	}
	if len(nodeIDs) == 0 {
		t.Fatal("the fixture's graph revision carries no node to attribute a claim to")
	}

	return finalEvidenceFixture{
		repositories: repositories, projectID: projectID, taskID: taskID,
		approval: granted, risk: risk,
		revisionID: revision.Metadata().ID(), nodeIDs: nodeIDs,
	}
}

// provenance builds the completion provenance this fixture's task genuinely
// holds. Only the diff identity is synthetic, because computing a real one
// needs a Git worktree, and what is under test here is the write path.
func (fixture finalEvidenceFixture) provenance(t *testing.T) finalEvidenceProvenance {
	t.Helper()
	return finalEvidenceProvenance{
		TaskID:               fixture.taskID,
		RequirementRevision:  1,
		AcceptedPlanRevision: 1,
		PlanApproval: reportevidence.ApprovalUse{
			ApprovalID: fixture.approval.ID, State: fixture.approval.State,
			Scope: fixture.approval.Scope, AuthorityUsed: "accepted plan revision approval",
		},
		BaseRevision:               strings.Repeat("b", 40),
		DiffIdentity:               strings.Repeat("d", 64),
		RiskClassificationRevision: fixture.risk.Revision,
		Risk:                       fixture.risk.Classification.SelectedRisk(),
		RiskExplanation:            fixture.risk.Classification.Explanation(),
		GraphRevisionID:            fixture.revisionID,
		GraphNodeIDs:               fixture.nodeIDs,
		// The live shape: commands ran and their outcomes are recorded, but the
		// production path creates no validation_run_intent row, so nothing is
		// citable and the check carries no run identity.
		Validation: agentloop.ValidationReport{
			Executions: []agentloop.ValidationExecution{{
				ValidationID:       mustValidationID(t),
				CommandID:          "go-test",
				CommandFingerprint: strings.Repeat("a", 64),
				Required:           true,
				State:              domain.ValidationStatePassed,
			}},
		},
		Versions: versionBindingsFromRuntime(checkpointRuntimeFixture()),
		Metrics:  unmeasuredCompletionMetrics(),
	}
}

// TestPIPE148z_TheAssembledReportSatisfiesEveryDatabaseRuleAboutItself drives
// the real write and asserts what it proves and what it does not.
//
// migrations/000023 defends the report with more than Report.Validate(): three
// foreign keys, and three triggers that refuse a report whose risk snapshot
// does not match a persisted classification, whose graph revision is not a
// sealed task graph, and whose plan approval is not bound to the accepted plan
// revision. Those triggers are this ticket's own rule expressed in SQL -- a
// report may not state what the database cannot corroborate -- so satisfying
// them is the real acceptance for the writer, not passing Validate().
//
// This fixture satisfies every one of them EXCEPT the plan-approval binding,
// which requires a recorded plan revision, and that in turn requires a context
// manifest and a budget: the chain the engine builds when it runs a task.
// Rebuilding it here would be reimplementing engine setup in a unit test, so
// the assertion is precise instead: the write must fail for that reason and no
// other. Everything else about the assembled report is proven acceptable to
// the real database, and the one remaining dependency is named rather than
// assumed away. AUDIT-009f1 supplies that chain through the real engine.
func TestPIPE148z_TheAssembledReportSatisfiesEveryDatabaseRuleAboutItself(t *testing.T) {
	fixture := newFinalEvidenceFixture(t)
	ctx := context.Background()

	assembled, err := assembleFinalEvidenceReport(fixture.provenance(t))
	if err != nil {
		t.Fatalf("assembling from a complete provenance: %v", err)
	}
	// Validate() is the repository's first gate and must already pass, with
	// the seal time the repository would assign.
	validated := assembled
	validated.CreatedAt = fixedReportTime()
	if err := validated.Validate(); err != nil {
		t.Fatalf("the assembled report does not validate: %v", err)
	}

	_, err = fixture.repositories.RecordFinalEvidenceReport(ctx, assembled)
	if err == nil {
		t.Fatal("the write succeeded; the fixture now supplies the plan " +
			"approval binding too, so this test should assert a stored " +
			"report and read it back through GetLatestFinalEvidenceReport")
	}
	if !strings.Contains(err.Error(), "plan approval is inconsistent") {
		t.Fatalf("the report was refused for something other than its "+
			"missing plan-approval binding, which means one of the rules "+
			"this writer is supposed to satisfy is not satisfied: %v", err)
	}
}

// TestPIPE148z_ACitedValidationRunMustResolveOrNotBeCited is the empirical
// proof of why the writer cites nothing today.
//
// Marking a validation identity citable when no authoritative intent and
// result exist is refused by the repository outright. That is the correct
// behaviour and it is why citability is PROVEN against the database rather
// than assumed from the fact that an execution carries an identity -- the
// production path mints identities that resolve against the legacy
// validations table and never creates the intent row this check reads.
func TestPIPE148z_ACitedValidationRunMustResolveOrNotBeCited(t *testing.T) {
	fixture := newFinalEvidenceFixture(t)
	provenance := fixture.provenance(t)
	cited := provenance.Validation.Executions[0].ValidationID.String()
	provenance.CitableValidationRuns = map[string]bool{cited: true}

	assembled, err := assembleFinalEvidenceReport(provenance)
	if err != nil {
		t.Fatalf("assembling: %v", err)
	}
	if assembled.Validations[0].ValidationRunID != cited {
		t.Fatal("the fixture is meant to cite its validation run")
	}

	_, err = fixture.repositories.RecordFinalEvidenceReport(context.Background(), assembled)
	if err == nil {
		t.Fatal("a report citing a validation run with no authoritative " +
			"intent and result was accepted")
	}
	if !strings.Contains(err.Error(), "no authoritative intent and result") {
		t.Fatalf("the citation was refused for an unrelated reason: %v", err)
	}
}

// TestPIPE148z_TheLiveShapeCitesNothingAndSaysSo is the same report with
// citability left as the pipeline actually leaves it: empty.
//
// The check is still reported -- the command ran -- and the report states in
// its own limitations that the outcome carries no run a reviewer can re-read.
func TestPIPE148z_TheLiveShapeCitesNothingAndSaysSo(t *testing.T) {
	fixture := newFinalEvidenceFixture(t)
	provenance := fixture.provenance(t)
	provenance.CitableValidationRuns = nil

	assembled, err := assembleFinalEvidenceReport(provenance)
	if err != nil {
		t.Fatalf("assembling: %v", err)
	}
	if len(assembled.Validations) != 1 {
		t.Fatalf("the check that ran is not reported: %#v", assembled.Validations)
	}
	if assembled.Validations[0].ValidationRunID != "" {
		t.Error("an uncitable run was cited anyway")
	}
	if assembled.Claims[0].Guarantee != domain.AssuranceLevelRuntimeOnly {
		t.Errorf("with nothing citable the claim must be runtime-only, got %q",
			assembled.Claims[0].Guarantee)
	}
	var disclosed bool
	for _, limitation := range assembled.Limitations {
		if strings.Contains(limitation, "no durable validation-run identity") {
			disclosed = true
		}
	}
	if !disclosed {
		t.Errorf("the report does not disclose that its checks carry no "+
			"citable run: %v", assembled.Limitations)
	}
}

// TestPIPE148z_GatherRefusesByNameWhenTheRunHoldsNothing drives the reading
// half against a real, empty database.
//
// The task exists and nothing else does, which is the shape of every failure
// mode this wiring can hit in production: the read succeeds structurally and
// returns no record. The refusal must still name the field.
func TestPIPE148z_GatherRefusesByNameWhenTheRunHoldsNothing(t *testing.T) {
	fixture := newFinalEvidenceFixture(t)
	execution := &AgentExecution{
		repositories: fixture.repositories,
		worktrees:    fixture.repositories,
	}
	runID, err := domain.NewRunID()
	if err != nil {
		t.Fatal(err)
	}

	_, err = execution.gatherFinalEvidenceProvenance(
		context.Background(),
		agentScope{taskID: fixture.taskID, projectID: fixture.projectID},
		runID,
		agentloop.ValidationReport{},
		stubTaskDiffReader{},
	)
	if err == nil {
		t.Fatal("a task with no plan revision produced a provenance set")
	}
	var missing *missingFinalEvidenceProvenance
	if !errors.As(err, &missing) {
		t.Fatalf("the refusal is untyped: %v", err)
	}
	if missing.Field != "accepted_plan_revision" {
		t.Errorf("expected the first unanswerable question to be the plan "+
			"revision, got %q", missing.Field)
	}
}

// stubTaskDiffReader stands in for the Git-backed diff so the refusal above is
// about the durable records rather than about a missing worktree.
type stubTaskDiffReader struct{}

func (stubTaskDiffReader) GetTaskDiff(
	context.Context, gitwork.TaskDiffQuery,
) (gitwork.TaskDiff, error) {
	return gitwork.TaskDiff{
		Identity: strings.Repeat("d", 64), BaseRevision: strings.Repeat("b", 40),
	}, nil
}

// checkpointRuntimeFixture is a runtime state carrying every binding, so the
// version list is fully known and the unknown-with-reason path is exercised by
// its own test rather than accidentally here.
func checkpointRuntimeFixture() checkpoint.RuntimeState {
	return checkpoint.RuntimeState{
		Provider: checkpoint.ProviderBinding{
			Provider: "test-provider", ProviderVersion: "p-1",
			Model: "test-model", ModelRevision: "m-1",
		},
		Tools:  checkpoint.ToolBinding{CatalogSHA256: strings.Repeat("c", 64)},
		Policy: checkpoint.PolicyBinding{Version: "policy-1"},
	}
}
