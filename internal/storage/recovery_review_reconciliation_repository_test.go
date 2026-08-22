package storage

import (
	"errors"
	"testing"

	"codeflux.dev/codeflux/internal/domain"
)

// r36spine009Fixture assembles a task with a SEALED final evidence report
// whose required (hard-gate) checks are exactly the caller-chosen set, a
// bound run, and both forced into recovery-required -- the durable state
// this ticket's guarded reconciliation starts from.
type r36spine009Fixture struct {
	repositories *Repositories
	taskID       domain.TaskID
	runID        domain.RunID
	diffIdentity string
}

func createR36SPINE009Fixture(
	t *testing.T,
	base int,
	onlyRequired []string,
) r36spine009Fixture {
	t.Helper()
	graph := createGraphQueryFixture(t, base)
	report := createFinalEvidenceReportFixture(t, graph)

	// Strip validation-run provenance from every check, and downgrade the
	// claims accordingly (the same transformation
	// createAcceptanceReviewFixture applies in acceptance_repository_test.go
	// for the same reason): with no validation.RunIntent cited, every
	// check's Required flag is free for this test to set independently,
	// rather than being pinned to whatever the underlying (single, shared)
	// validation_run_intents row happened to be created with.
	for index := range report.Validations {
		report.Validations[index].ValidationRunID = ""
	}
	for claimIndex := range report.Claims {
		report.Claims[claimIndex].ValidationRunIDs = nil
		report.Claims[claimIndex].Guarantee = domain.AssuranceLevelRuntimeOnly
		report.Claims[claimIndex].GuaranteeReason = "R36-SPINE-009 fixture exercises the guarded reconciliation without claiming executed validation provenance."
	}

	required := map[string]bool{}
	for _, id := range onlyRequired {
		required[id] = true
	}
	for index := range report.Validations {
		report.Validations[index].Required = required[report.Validations[index].CheckID]
	}
	if _, err := graph.repositories.RecordFinalEvidenceReport(t.Context(), report); err != nil {
		t.Fatal(err)
	}
	// createFinalEvidenceReportFixture already created exactly one run row
	// for this task (as the now-provenance-stripped "passed" check's
	// underlying validation_run_intents binding); reuse it rather than
	// inserting a second one, since `runs` enforces one row per
	// (task_id, attempt) and createToolTestRun always inserts attempt 1.
	var runID domain.RunID
	if err := graph.repositories.database.sql.QueryRowContext(
		t.Context(), `SELECT id FROM runs WHERE task_id = ?`, graph.task.ID,
	).Scan(&runID); err != nil {
		t.Fatal(err)
	}
	setTaskRunStates(
		t, graph.repositories, graph.task.ID, runID,
		domain.TaskStateRecoveryRequired, domain.RunStateRecoveryRequired,
	)
	return r36spine009Fixture{
		repositories: graph.repositories, taskID: graph.task.ID, runID: runID,
		diffIdentity: report.DiffIdentity,
	}
}

func currentR36SPINE009Revisions(
	t *testing.T, repositories *Repositories, taskID domain.TaskID, runID domain.RunID,
) (taskRevision, runRevision uint64) {
	t.Helper()
	if err := repositories.database.sql.QueryRowContext(
		t.Context(), `SELECT revision FROM tasks WHERE id = ?`, taskID,
	).Scan(&taskRevision); err != nil {
		t.Fatal(err)
	}
	if err := repositories.database.sql.QueryRowContext(
		t.Context(), `SELECT revision FROM runs WHERE id = ?`, runID,
	).Scan(&runRevision); err != nil {
		t.Fatal(err)
	}
	return taskRevision, runRevision
}

// TestR36SPINE009_ExactTreeAndFullyPassedHardGatesReconcileToAwaitingReview
// is the happy path: the sealed report's diff identity matches what the
// caller observed, and its one hard gate ("check-passed") is exactly
// "passed" -- the task moves to awaiting-review and the run to completed,
// with no acceptance or delivery touched.
func TestR36SPINE009_ExactTreeAndFullyPassedHardGatesReconcileToAwaitingReview(t *testing.T) {
	fixture := createR36SPINE009Fixture(t, 9500, []string{"check-passed"})
	taskRevision, runRevision := currentR36SPINE009Revisions(t, fixture.repositories, fixture.taskID, fixture.runID)

	eventID, err := domain.NewEventID()
	if err != nil {
		t.Fatal(err)
	}
	control, err := fixture.repositories.ReconcileRecoveryRequiredToAwaitingReview(
		t.Context(),
		ReconcileRecoveryRequiredToAwaitingReview{
			EventID: eventID, TaskID: fixture.taskID, RunID: fixture.runID,
			ExpectedTaskRevision: taskRevision, ExpectedRunRevision: runRevision,
			ObservedDiffIdentity: fixture.diffIdentity,
			IdempotencyKey:       "r36spine009-happy-path",
		},
	)
	if err != nil {
		t.Fatalf("guarded reconciliation was refused: %v", err)
	}
	if control.TaskState != domain.TaskStateAwaitingReview {
		t.Fatalf("task state = %q, want awaiting-review", control.TaskState)
	}
	if control.RunState != domain.RunStateCompleted {
		t.Fatalf("run state = %q, want completed", control.RunState)
	}

	// Terminal acceptance/delivery machinery was never touched: no review
	// was opened, no acceptance decision exists, no resolution was recorded.
	var reviewCount, decisionCount, resolutionCount int
	for table, dest := range map[string]*int{
		"acceptance_reviews":            &reviewCount,
		"acceptance_decisions":          &decisionCount,
		"acceptance_review_resolutions": &resolutionCount,
	} {
		if err := fixture.repositories.database.sql.QueryRowContext(
			t.Context(), "SELECT count(*) FROM "+table+" WHERE task_id = ?", fixture.taskID,
		).Scan(dest); err != nil {
			t.Fatal(err)
		}
	}
	if reviewCount != 0 || decisionCount != 0 || resolutionCount != 0 {
		t.Fatalf(
			"guarded reconciliation touched acceptance-authority tables: reviews=%d decisions=%d resolutions=%d",
			reviewCount, decisionCount, resolutionCount,
		)
	}
}

// TestR36SPINE009_TableDrivenPartialHardGateCombinationsAreAllRefused is the
// ticket's central table-driven proof: every partial combination short of
// the FULL hard-gate set passing outright is refused, and the task/run
// terminal states are left exactly as recovery-required.
func TestR36SPINE009_TableDrivenPartialHardGateCombinationsAreAllRefused(t *testing.T) {
	cases := []struct {
		name     string
		required []string
	}{
		{"no hard gate declared required at all", nil},
		{"the required gate is itself failed", []string{"check-failed"}},
		{"the required gate is waived, not passed", []string{"check-waived"}},
		{"the required gate is skipped", []string{"check-skipped"}},
		{"the required gate is unavailable", []string{"check-unavailable"}},
		{"the required gate is cancelled", []string{"check-cancelled"}},
		{"the required gate is invalidated", []string{"check-invalidated"}},
		{"one passed and one failed required together", []string{"check-passed", "check-failed"}},
		{"one passed and one waived required together", []string{"check-passed", "check-waived"}},
		{"every non-passed status required alongside the passed one", []string{
			"check-passed", "check-failed", "check-waived", "check-skipped",
			"check-unavailable", "check-cancelled", "check-invalidated",
		}},
	}
	for index, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := createR36SPINE009Fixture(t, 9510+index*10, testCase.required)
			taskRevision, runRevision := currentR36SPINE009Revisions(t, fixture.repositories, fixture.taskID, fixture.runID)
			eventID, err := domain.NewEventID()
			if err != nil {
				t.Fatal(err)
			}
			_, err = fixture.repositories.ReconcileRecoveryRequiredToAwaitingReview(
				t.Context(),
				ReconcileRecoveryRequiredToAwaitingReview{
					EventID: eventID, TaskID: fixture.taskID, RunID: fixture.runID,
					ExpectedTaskRevision: taskRevision, ExpectedRunRevision: runRevision,
					ObservedDiffIdentity: fixture.diffIdentity,
					IdempotencyKey:       "r36spine009-partial",
				},
			)
			if err == nil {
				t.Fatal("a partial hard-gate combination was accepted rather than refused")
			}
			if !errors.Is(err, ErrRecoveryReconciliationHardGateNotSatisfied) && !errors.Is(err, ErrConstraint) {
				t.Fatalf("error = %v, want ErrRecoveryReconciliationHardGateNotSatisfied (wrapped in ErrConstraint)", err)
			}

			// The task and run are exactly as they were: still
			// recovery-required, never promoted toward acceptance.
			var taskState domain.TaskState
			var runState domain.RunState
			if err := fixture.repositories.database.sql.QueryRowContext(
				t.Context(), `SELECT state FROM tasks WHERE id = ?`, fixture.taskID,
			).Scan(&taskState); err != nil {
				t.Fatal(err)
			}
			if err := fixture.repositories.database.sql.QueryRowContext(
				t.Context(), `SELECT state FROM runs WHERE id = ?`, fixture.runID,
			).Scan(&runState); err != nil {
				t.Fatal(err)
			}
			if taskState != domain.TaskStateRecoveryRequired || runState != domain.RunStateRecoveryRequired {
				t.Fatalf("refused reconciliation still changed state: task=%q run=%q", taskState, runState)
			}
		})
	}
}

// TestR36SPINE009_ATreeMismatchIsRefused proves the "exact verified tree"
// half of the guard independently of the hard-gate half: even with a fully
// passed hard-gate set, an observed tree that does not match the sealed
// report's diff identity is refused.
func TestR36SPINE009_ATreeMismatchIsRefused(t *testing.T) {
	fixture := createR36SPINE009Fixture(t, 9600, []string{"check-passed"})
	taskRevision, runRevision := currentR36SPINE009Revisions(t, fixture.repositories, fixture.taskID, fixture.runID)
	eventID, err := domain.NewEventID()
	if err != nil {
		t.Fatal(err)
	}
	mutatedTree := "f" + fixture.diffIdentity[1:]
	_, err = fixture.repositories.ReconcileRecoveryRequiredToAwaitingReview(
		t.Context(),
		ReconcileRecoveryRequiredToAwaitingReview{
			EventID: eventID, TaskID: fixture.taskID, RunID: fixture.runID,
			ExpectedTaskRevision: taskRevision, ExpectedRunRevision: runRevision,
			ObservedDiffIdentity: mutatedTree,
			IdempotencyKey:       "r36spine009-tree-mismatch",
		},
	)
	if err == nil {
		t.Fatal("a mismatched observed tree was accepted rather than refused")
	}
	if !errors.Is(err, ErrRecoveryReconciliationTreeMismatch) {
		t.Fatalf("error = %v, want ErrRecoveryReconciliationTreeMismatch", err)
	}
}

// TestR36SPINE009_NoSealedEvidenceIsRefused proves a task with nothing to
// reuse is refused rather than treated as vacuously satisfied.
func TestR36SPINE009_NoSealedEvidenceIsRefused(t *testing.T) {
	repositories, task := createTaskFixture(t, 9700)
	runID := createToolTestRun(t, repositories, task.ID, 9705)
	setTaskRunStates(t, repositories, task.ID, runID, domain.TaskStateRecoveryRequired, domain.RunStateRecoveryRequired)
	taskRevision, runRevision := currentR36SPINE009Revisions(t, repositories, task.ID, runID)
	eventID, err := domain.NewEventID()
	if err != nil {
		t.Fatal(err)
	}
	_, err = repositories.ReconcileRecoveryRequiredToAwaitingReview(
		t.Context(),
		ReconcileRecoveryRequiredToAwaitingReview{
			EventID: eventID, TaskID: task.ID, RunID: runID,
			ExpectedTaskRevision: taskRevision, ExpectedRunRevision: runRevision,
			ObservedDiffIdentity: "abcd1234abcd1234abcd1234abcd1234abcd1234abcd1234abcd1234abcd1234"[:64],
			IdempotencyKey:       "r36spine009-no-evidence",
		},
	)
	if err == nil {
		t.Fatal("a task with no sealed evidence report was reconciled")
	}
	if !errors.Is(err, ErrRecoveryReconciliationNoSealedEvidence) {
		t.Fatalf("error = %v, want ErrRecoveryReconciliationNoSealedEvidence", err)
	}
}

// TestR36SPINE009_NotRecoveryRequiredIsRefused proves the transition is
// gated on the exact starting state, not merely on the evidence.
func TestR36SPINE009_NotRecoveryRequiredIsRefused(t *testing.T) {
	fixture := createR36SPINE009Fixture(t, 9800, []string{"check-passed"})
	// Move the task/run to "running" instead of leaving them recovery-required.
	setTaskRunStates(t, fixture.repositories, fixture.taskID, fixture.runID, domain.TaskStateRunning, domain.RunStateRunning)
	taskRevision, runRevision := currentR36SPINE009Revisions(t, fixture.repositories, fixture.taskID, fixture.runID)
	eventID, err := domain.NewEventID()
	if err != nil {
		t.Fatal(err)
	}
	_, err = fixture.repositories.ReconcileRecoveryRequiredToAwaitingReview(
		t.Context(),
		ReconcileRecoveryRequiredToAwaitingReview{
			EventID: eventID, TaskID: fixture.taskID, RunID: fixture.runID,
			ExpectedTaskRevision: taskRevision, ExpectedRunRevision: runRevision,
			ObservedDiffIdentity: fixture.diffIdentity,
			IdempotencyKey:       "r36spine009-not-recovery-required",
		},
	)
	if err == nil {
		t.Fatal("a task that is not recovery-required was reconciled")
	}
	if !errors.Is(err, ErrStaleRevision) {
		t.Fatalf("error = %v, want ErrStaleRevision", err)
	}
}

// TestR36SPINE009_InvalidInputIsRefused covers the remaining boundary
// refusals.
func TestR36SPINE009_InvalidInputIsRefused(t *testing.T) {
	fixture := createR36SPINE009Fixture(t, 9900, []string{"check-passed"})
	taskRevision, runRevision := currentR36SPINE009Revisions(t, fixture.repositories, fixture.taskID, fixture.runID)
	eventID, err := domain.NewEventID()
	if err != nil {
		t.Fatal(err)
	}
	base := ReconcileRecoveryRequiredToAwaitingReview{
		EventID: eventID, TaskID: fixture.taskID, RunID: fixture.runID,
		ExpectedTaskRevision: taskRevision, ExpectedRunRevision: runRevision,
		ObservedDiffIdentity: fixture.diffIdentity, IdempotencyKey: "r36spine009-invalid",
	}
	for name, mutate := range map[string]func(*ReconcileRecoveryRequiredToAwaitingReview){
		"no event": func(r *ReconcileRecoveryRequiredToAwaitingReview) { r.EventID = domain.EventID{} },
		"no task":  func(r *ReconcileRecoveryRequiredToAwaitingReview) { r.TaskID = domain.TaskID{} },
		"no run":   func(r *ReconcileRecoveryRequiredToAwaitingReview) { r.RunID = domain.RunID{} },
		"malformed observed tree": func(r *ReconcileRecoveryRequiredToAwaitingReview) {
			r.ObservedDiffIdentity = "not-a-digest"
		},
		"no idempotency key": func(r *ReconcileRecoveryRequiredToAwaitingReview) { r.IdempotencyKey = "" },
	} {
		t.Run(name+" is refused", func(t *testing.T) {
			input := base
			mutate(&input)
			if _, err := fixture.repositories.ReconcileRecoveryRequiredToAwaitingReview(t.Context(), input); err == nil {
				t.Fatal("invalid reconciliation input was accepted")
			}
		})
	}
}

// TestR36SPINE009_RetryWithTheSameIdempotencyKeyReplaysWithoutRepeating
// proves the mutation is safe to retry.
func TestR36SPINE009_RetryWithTheSameIdempotencyKeyReplaysWithoutRepeating(t *testing.T) {
	fixture := createR36SPINE009Fixture(t, 9950, []string{"check-passed"})
	taskRevision, runRevision := currentR36SPINE009Revisions(t, fixture.repositories, fixture.taskID, fixture.runID)
	eventID, err := domain.NewEventID()
	if err != nil {
		t.Fatal(err)
	}
	input := ReconcileRecoveryRequiredToAwaitingReview{
		EventID: eventID, TaskID: fixture.taskID, RunID: fixture.runID,
		ExpectedTaskRevision: taskRevision, ExpectedRunRevision: runRevision,
		ObservedDiffIdentity: fixture.diffIdentity, IdempotencyKey: "r36spine009-retry",
	}
	first, err := fixture.repositories.ReconcileRecoveryRequiredToAwaitingReview(t.Context(), input)
	if err != nil {
		t.Fatalf("first reconciliation: %v", err)
	}
	second, err := fixture.repositories.ReconcileRecoveryRequiredToAwaitingReview(t.Context(), input)
	if err != nil {
		t.Fatalf("retry with the same idempotency key was refused: %v", err)
	}
	if first.TaskState != second.TaskState || first.RunState != second.RunState ||
		first.TaskRevision != second.TaskRevision || first.RunRevision != second.RunRevision {
		t.Fatalf("retry returned a different result: first=%+v second=%+v", first, second)
	}
}
