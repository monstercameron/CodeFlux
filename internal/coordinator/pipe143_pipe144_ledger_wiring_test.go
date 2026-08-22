package coordinator

import (
	"context"
	"strings"
	"testing"

	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/pipeline"
	"codeflux.dev/codeflux/internal/storage"
)

// TestPIPE143_ADecidedFailureRaisesADurableGateFailureObligation proves the
// ledger's decide funnel actually raises PIPE-143's obligation for a real
// stage failure, through real SQLite, not just that the storage-layer
// primitive works in isolation.
func TestPIPE143_ADecidedFailureRaisesADurableGateFailureObligation(t *testing.T) {
	repositories, taskID := ledgerWiringFixture(t)
	ledger := &pipelineLedger{
		repositories: repositories, taskID: taskID, attempt: 1,
		recorded: map[pipeline.Number]bool{},
		history:  map[pipeline.Number]decidedStage{},
	}

	ledger.decide(context.Background(), pipeline.StageControlFlow,
		brokeWithCause("coverage-below-floor", "branch coverage 41%",
			map[string]any{"coverage": 41}))

	obligations, err := repositories.ListGateFailureObligations(t.Context(), taskID, 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(obligations) != 1 {
		t.Fatalf("decide() raised %d gate failure obligation(s), want 1", len(obligations))
	}
	if obligations[0].Cause != "coverage-below-floor" {
		t.Errorf("obligation cause = %q, want coverage-below-floor", obligations[0].Cause)
	}
	if obligations[0].State != storage.GateFailureOpen {
		t.Errorf("obligation state = %q, want open", obligations[0].State)
	}

	// The evidence map recorded in the ledger must not carry the internal
	// bookkeeping key: it is an implementation seam, not part of the
	// evidence a reader of the stage's own record should see.
	recorded, err := repositories.ListPipelineStages(t.Context(), taskID, 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(recorded) != 1 {
		t.Fatalf("recorded %d stage(s), want 1", len(recorded))
	}
	if recorded[0].State != pipeline.StateFailed {
		t.Fatalf("stage state = %q, want failed", recorded[0].State)
	}
	if strings.Contains(recorded[0].EvidenceJSON, gateFailureCauseBookkeepingKey) {
		t.Errorf("the persisted evidence leaked the bookkeeping key: %s", recorded[0].EvidenceJSON)
	}
}

// TestPIPE144_ADecidedHeldOutcomeRecordsItsEvidenceLevel proves the same
// funnel for a satisfied stage: heldAt's level reaches storage and reads
// back correctly, and the bookkeeping key does not leak into evidence_json.
func TestPIPE144_ADecidedHeldOutcomeRecordsItsEvidenceLevel(t *testing.T) {
	repositories, taskID := ledgerWiringFixture(t)
	ledger := &pipelineLedger{
		repositories: repositories, taskID: taskID, attempt: 1,
		recorded: map[pipeline.Number]bool{},
		history:  map[pipeline.Number]decidedStage{},
	}

	ledger.decide(context.Background(), pipeline.StageProgram,
		heldAt(domain.MustEvidenceLevel(domain.AssuranceLevelModelVerified),
			"the reference model agreed", map[string]any{"agreement": true}))

	recorded, err := repositories.ListPipelineStages(t.Context(), taskID, 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(recorded) != 1 {
		t.Fatalf("recorded %d stage(s), want 1", len(recorded))
	}
	level, known := recorded[0].EvidenceLevel.Level()
	if !known || level != domain.AssuranceLevelModelVerified {
		t.Fatalf("evidence level = %+v (known=%v), want model-verified", recorded[0].EvidenceLevel, known)
	}
	if strings.Contains(recorded[0].EvidenceJSON, evidenceLevelBookkeepingKey) {
		t.Errorf("the persisted evidence leaked the bookkeeping key: %s", recorded[0].EvidenceJSON)
	}
}

// TestPIPE143_ALaterAttemptHoldingTheSameStageDischargesTheEarlierFailure
// proves the ledger's own discharge-on-satisfy wiring, end to end: attempt
// 1 fails a stage (raising an obligation), attempt 2 holds the same stage
// through decide, and the attempt-1 obligation reads back discharged rather
// than silently vanished -- the distinction §22's disappearance rule
// depends on.
func TestPIPE143_ALaterAttemptHoldingTheSameStageDischargesTheEarlierFailure(t *testing.T) {
	repositories, taskID := ledgerWiringFixture(t)

	attemptOne := &pipelineLedger{
		repositories: repositories, taskID: taskID, attempt: 1,
		recorded: map[pipeline.Number]bool{},
		history:  map[pipeline.Number]decidedStage{},
	}
	attemptOne.decide(context.Background(), pipeline.StageControlFlow,
		brokeWithCause("coverage-below-floor", "branch coverage 41%", nil))

	attemptTwo := &pipelineLedger{
		repositories: repositories, taskID: taskID, attempt: 2,
		recorded: map[pipeline.Number]bool{},
		history:  map[pipeline.Number]decidedStage{},
	}
	attemptTwo.decide(context.Background(), pipeline.StageControlFlow,
		held("branch coverage 96%", nil))

	obligations, err := repositories.ListGateFailureObligations(t.Context(), taskID, 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(obligations) != 1 || obligations[0].State != storage.GateFailureDischarged {
		t.Fatalf("attempt 1's obligation = %+v, want exactly one discharged row", obligations)
	}

	disappeared, err := repositories.DisappearedGateFailureObligationsBetweenAttempts(
		t.Context(), taskID, 1, 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(disappeared) != 0 {
		t.Fatalf("a legitimately fixed failure was reported disappeared: %v", disappeared)
	}
}

// ledgerWiringFixture opens a real, migrated SQLite database and seeds the
// minimal project/repository/thread/task chain a pipelineLedger needs to
// write through to storage.RecordPipelineStageResult and the gate failure
// obligation table, both of which carry a foreign key to tasks(id).
func ledgerWiringFixture(t *testing.T) (*storage.Repositories, domain.TaskID) {
	t.Helper()
	database, err := storage.Open(t.Context(), storage.OpenOptions{Path: t.TempDir() + "/pipe143-144-ledger.db"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = database.Close(context.Background()) })
	if _, err := database.Migrate(t.Context(), storage.MigrationOptions{
		ApplicationVersion: "pipe143-144-ledger-wiring",
		BackupDirectory:    t.TempDir(),
	}); err != nil {
		t.Fatal(err)
	}
	repositories, err := storage.NewRepositories(database, nil)
	if err != nil {
		t.Fatal(err)
	}

	projectID, err := domain.NewProjectID()
	if err != nil {
		t.Fatal(err)
	}
	repositoryID, err := domain.NewRepositoryID()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := repositories.CreateProject(t.Context(), storage.CreateProject{
		ID: projectID, Name: "PIPE-143/144 ledger wiring fixture",
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := repositories.CreateRepository(t.Context(), storage.CreateRepository{
		ID: repositoryID, ProjectID: projectID,
		CanonicalPath: "/fixture/pipe143-144/" + repositoryID.String(),
		GitIdentity:   "git-" + repositoryID.String(),
	}); err != nil {
		t.Fatal(err)
	}
	threadID, err := domain.NewThreadID()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := repositories.CreateThread(t.Context(), storage.CreateThread{
		ID: threadID, ProjectID: projectID, RepositoryID: repositoryID,
		Title: "PIPE-143/144 ledger wiring",
	}); err != nil {
		t.Fatal(err)
	}
	taskID, err := domain.NewTaskID()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := repositories.CreateTask(t.Context(), storage.CreateTask{
		ID: taskID, ThreadID: threadID, RepositoryID: repositoryID,
		PolicyPreset:      domain.PolicyPresetBalanced,
		ReasoningEffort:   domain.ReasoningEffortStandard,
		RiskLevel:         domain.RiskLevelRoutine,
		RequiredAssurance: domain.AssuranceLevelRuntimeOnly,
		IdempotencyKey:    "pipe143-144-ledger-wiring",
	}); err != nil {
		t.Fatal(err)
	}
	return repositories, taskID
}
