package storage

import (
	"context"
	"errors"
	"strings"
	"testing"

	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/redact"
)

// createPromptBoundaryTestRun inserts a minimal `runs` row directly, the
// same lightweight fixture style createPIPE072TestRun (run_provider_wait)
// already uses, so this repository's own tests do not need to drive the
// full execution-preflight pipeline just to get one row to bind boundaries
// to.
func createPromptBoundaryTestRun(
	t *testing.T,
	repositories *Repositories,
	taskID domain.TaskID,
	idempotencyKey string,
) domain.RunID {
	t.Helper()
	runID, err := domain.NewRunID()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := repositories.database.sql.ExecContext(
		context.Background(),
		`INSERT INTO runs (
			id, task_id, state, attempt, task_revision, idempotency_key,
			created_at_unix_micros, updated_at_unix_micros
		) VALUES (?, ?, 'running', 1, 0, ?, 1, 1)`,
		runID, taskID, idempotencyKey,
	); err != nil {
		t.Fatal(err)
	}
	return runID
}

func promptBoundaryReferenceSchema() domain.PromptBoundarySchema {
	return domain.PromptBoundarySchema{
		ToolNames:           []string{"apply_patch", "run_test"},
		ReplyRequiredFields: []string{"summary", "patch"},
	}
}

func promptBoundaryPassingReply() string {
	return `{"summary":"done","patch":"diff --git a/x b/x"}`
}

func recordAllFindings(
	t *testing.T,
	repositories *Repositories,
	boundaryID domain.PromptBoundaryID,
	kind domain.PromptBoundaryKind,
	envelope domain.PromptBoundaryEnvelope,
	schema domain.PromptBoundarySchema,
	reply string,
) {
	t.Helper()
	mechanical := domain.EvaluatePromptBoundaryMechanicalAxes(kind, envelope, schema, reply)
	all := append(append([]domain.PromptBoundaryReviewFinding{}, mechanical...),
		domain.ObligationFindingsForJudgementAxes()...)
	for _, finding := range all {
		if _, err := repositories.RecordPromptBoundaryReviewFinding(t.Context(), RecordPromptBoundaryReviewFinding{
			BoundaryID: boundaryID, Axis: finding.Axis, Outcome: finding.Outcome, Rationale: finding.Rationale,
		}); err != nil {
			t.Fatalf("record finding for axis %s: %v", finding.Axis, err)
		}
	}
}

// TestPIPE139cl_PromptBoundaryRoundTripsPerKind proves each of the three
// declared boundary kinds -- structured planning, initial implementation,
// and a named repair-category projection -- round-trips through storage
// with its exact retained prompt/schema/reply.
func TestPIPE139cl_PromptBoundaryRoundTripsPerKind(t *testing.T) {
	tests := []struct {
		name           string
		kind           domain.PromptBoundaryKind
		repairCategory string
	}{
		{"structured planning", domain.PromptBoundaryKindStructuredPlanning, ""},
		{"initial implementation", domain.PromptBoundaryKindInitialImplementation, ""},
		{"repair category projection", domain.PromptBoundaryKindRepairCategoryProjection, "coverage"},
	}
	for index, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			repositories, task := createTaskFixture(t, 40000+index*10)
			runID := createPromptBoundaryTestRun(t, repositories, task.ID, test.name)

			envelope := domain.PromptBoundaryEnvelope{
				TaskGoalRedacted:          "implement the widget",
				RepositoryContextRedacted: "package widget ...",
				ClaimsRepositoryContext:   true,
			}
			schema := promptBoundaryReferenceSchema()
			if test.kind == domain.PromptBoundaryKindStructuredPlanning {
				schema = domain.PromptBoundarySchema{}
			}
			reply := promptBoundaryPassingReply()
			if test.kind == domain.PromptBoundaryKindStructuredPlanning {
				reply = `{}`
			}

			recorded, err := repositories.RecordPromptBoundary(t.Context(), RecordPromptBoundary{
				TaskID: task.ID, RunID: runID, Kind: test.kind, RepairCategory: test.repairCategory,
				Envelope: envelope, Schema: schema, ReplyRedactedJSON: reply,
			})
			if err != nil {
				t.Fatalf("record: %v", err)
			}
			if recorded.SequenceIndex != 1 || recorded.Revision != 1 {
				t.Fatalf("recorded sequence/revision = %d/%d, want 1/1", recorded.SequenceIndex, recorded.Revision)
			}
			if recorded.DecisionState != domain.PromptBoundaryDecisionStatePending {
				t.Fatalf("decision state = %s, want pending", recorded.DecisionState)
			}

			loaded, err := repositories.GetPromptBoundary(t.Context(), recorded.ID)
			if err != nil {
				t.Fatalf("get: %v", err)
			}
			if loaded.Kind != test.kind || loaded.RepairCategory != test.repairCategory {
				t.Fatalf("loaded kind/category = %s/%q, want %s/%q", loaded.Kind, loaded.RepairCategory, test.kind, test.repairCategory)
			}
			if loaded.Envelope != envelope {
				t.Fatalf("loaded envelope = %#v, want %#v", loaded.Envelope, envelope)
			}
			if loaded.ReplyRedactedJSON != reply {
				t.Fatalf("loaded reply = %q, want %q", loaded.ReplyRedactedJSON, reply)
			}
		})
	}
}

// TestPIPE139cl_UnknownBoundaryKindIsRefused proves an undeclared kind is
// refused before any row is written -- never guessed or coerced.
func TestPIPE139cl_UnknownBoundaryKindIsRefused(t *testing.T) {
	repositories, task := createTaskFixture(t, 40100)
	runID := createPromptBoundaryTestRun(t, repositories, task.ID, "unknown-kind")

	_, err := repositories.RecordPromptBoundary(t.Context(), RecordPromptBoundary{
		TaskID: task.ID, RunID: runID, Kind: domain.PromptBoundaryKind("not-a-real-kind"),
		Schema: domain.PromptBoundarySchema{}, ReplyRedactedJSON: `{}`,
	})
	if !errors.Is(err, domain.ErrInvalidPromptBoundary) {
		t.Fatalf("error = %v, want wrapping domain.ErrInvalidPromptBoundary", err)
	}

	// The refused call must not have consumed sequence slot 1: a legitimate
	// first boundary still succeeds afterward.
	recorded, err := repositories.RecordPromptBoundary(t.Context(), RecordPromptBoundary{
		TaskID: task.ID, RunID: runID, Kind: domain.PromptBoundaryKindStructuredPlanning,
		Schema: domain.PromptBoundarySchema{}, ReplyRedactedJSON: `{}`,
	})
	if err != nil {
		t.Fatalf("legitimate record after refusal: %v", err)
	}
	if recorded.SequenceIndex != 1 {
		t.Fatalf("sequence index = %d, want 1 (refused attempt must not have consumed it)", recorded.SequenceIndex)
	}
}

// TestPIPE139cl_MismatchedBindingIsRefused proves a reply that omits a
// schema-required field is refused at write time, not merely flagged later
// by review.
func TestPIPE139cl_MismatchedBindingIsRefused(t *testing.T) {
	repositories, task := createTaskFixture(t, 40200)
	runID := createPromptBoundaryTestRun(t, repositories, task.ID, "mismatched-binding")

	_, err := repositories.RecordPromptBoundary(t.Context(), RecordPromptBoundary{
		TaskID: task.ID, RunID: runID, Kind: domain.PromptBoundaryKindInitialImplementation,
		Schema:            promptBoundaryReferenceSchema(),
		ReplyRedactedJSON: `{"summary":"done"}`, // omits the required "patch" field
	})
	if !errors.Is(err, domain.ErrPromptBoundaryBindingMismatch) {
		t.Fatalf("error = %v, want wrapping domain.ErrPromptBoundaryBindingMismatch", err)
	}
}

// TestPIPE139cl_NoLaterBoundaryUntilPredecessorDecided proves the storage
// layer actually enforces PIPE-139cl's sequencing gate: a second boundary is
// refused while the first is pending, and admitted once the first passes.
func TestPIPE139cl_NoLaterBoundaryUntilPredecessorDecided(t *testing.T) {
	repositories, task := createTaskFixture(t, 40300)
	runID := createPromptBoundaryTestRun(t, repositories, task.ID, "sequencing")

	envelope := domain.PromptBoundaryEnvelope{TaskGoalRedacted: "plan the widget"}
	first, err := repositories.RecordPromptBoundary(t.Context(), RecordPromptBoundary{
		TaskID: task.ID, RunID: runID, Kind: domain.PromptBoundaryKindStructuredPlanning,
		Envelope: envelope, Schema: domain.PromptBoundarySchema{}, ReplyRedactedJSON: `{}`,
	})
	if err != nil {
		t.Fatalf("record first boundary: %v", err)
	}

	_, err = repositories.RecordPromptBoundary(t.Context(), RecordPromptBoundary{
		TaskID: task.ID, RunID: runID, Kind: domain.PromptBoundaryKindInitialImplementation,
		Envelope: envelope, Schema: promptBoundaryReferenceSchema(), ReplyRedactedJSON: promptBoundaryPassingReply(),
	})
	if !errors.Is(err, ErrConflict) || !errors.Is(err, domain.ErrPromptBoundaryOutOfSequence) {
		t.Fatalf("second boundary while first pending: error = %v, want ErrConflict + ErrPromptBoundaryOutOfSequence", err)
	}

	recordAllFindings(t, repositories, first.ID, domain.PromptBoundaryKindStructuredPlanning,
		envelope, domain.PromptBoundarySchema{}, `{}`)
	decided, err := repositories.DecidePromptBoundary(t.Context(), first.ID)
	if err != nil {
		t.Fatalf("decide first boundary: %v", err)
	}
	if decided.DecisionState != domain.PromptBoundaryDecisionStatePassed {
		t.Fatalf("decision = %s, want passed", decided.DecisionState)
	}

	second, err := repositories.RecordPromptBoundary(t.Context(), RecordPromptBoundary{
		TaskID: task.ID, RunID: runID, Kind: domain.PromptBoundaryKindInitialImplementation,
		Envelope: envelope, Schema: promptBoundaryReferenceSchema(), ReplyRedactedJSON: promptBoundaryPassingReply(),
	})
	if err != nil {
		t.Fatalf("record second boundary after predecessor passed: %v", err)
	}
	if second.SequenceIndex != 2 {
		t.Fatalf("second boundary sequence index = %d, want 2", second.SequenceIndex)
	}
}

// TestPIPE139cm_RefusedBoundaryIsRepairedByASameSlotRetry proves a refused
// boundary is not a dead end: the same (kind, repair category) may retry as
// the very next boundary, but a genuinely different one may not run until
// that repair lands and passes.
func TestPIPE139cm_RefusedBoundaryIsRepairedByASameSlotRetry(t *testing.T) {
	repositories, task := createTaskFixture(t, 40400)
	runID := createPromptBoundaryTestRun(t, repositories, task.ID, "repair-retry")

	badEnvelope := domain.PromptBoundaryEnvelope{TaskGoalRedacted: ""} // fails task-completeness
	schema := promptBoundaryReferenceSchema()
	reply := promptBoundaryPassingReply()

	first, err := repositories.RecordPromptBoundary(t.Context(), RecordPromptBoundary{
		TaskID: task.ID, RunID: runID, Kind: domain.PromptBoundaryKindRepairCategoryProjection,
		RepairCategory: "coverage", Envelope: badEnvelope, Schema: schema, ReplyRedactedJSON: reply,
	})
	if err != nil {
		t.Fatalf("record first (deliberately bad) boundary: %v", err)
	}
	recordAllFindings(t, repositories, first.ID, domain.PromptBoundaryKindRepairCategoryProjection,
		badEnvelope, schema, reply)
	decided, err := repositories.DecidePromptBoundary(t.Context(), first.ID)
	if err != nil {
		t.Fatalf("decide first boundary: %v", err)
	}
	if decided.DecisionState != domain.PromptBoundaryDecisionStateRefused {
		t.Fatalf("decision = %s, want refused (empty task goal must fail task-completeness)", decided.DecisionState)
	}

	// A DIFFERENT boundary is refused while "coverage" sits refused.
	_, err = repositories.RecordPromptBoundary(t.Context(), RecordPromptBoundary{
		TaskID: task.ID, RunID: runID, Kind: domain.PromptBoundaryKindRepairCategoryProjection,
		RepairCategory: "performance", Envelope: badEnvelope, Schema: schema, ReplyRedactedJSON: reply,
	})
	if !errors.Is(err, domain.ErrPromptBoundaryOutOfSequence) {
		t.Fatalf("different slot after refusal: error = %v, want ErrPromptBoundaryOutOfSequence", err)
	}

	// The SAME slot, repaired, is admitted as the next boundary.
	goodEnvelope := domain.PromptBoundaryEnvelope{TaskGoalRedacted: "fix coverage gap in widget_test.go"}
	retry, err := repositories.RecordPromptBoundary(t.Context(), RecordPromptBoundary{
		TaskID: task.ID, RunID: runID, Kind: domain.PromptBoundaryKindRepairCategoryProjection,
		RepairCategory: "coverage", Envelope: goodEnvelope, Schema: schema, ReplyRedactedJSON: reply,
	})
	if err != nil {
		t.Fatalf("record same-slot repair retry: %v", err)
	}
	if retry.SequenceIndex != 2 || retry.Revision != 2 {
		t.Fatalf("retry sequence/revision = %d/%d, want 2/2", retry.SequenceIndex, retry.Revision)
	}
}

// TestPIPE139cm_ReviewProgressDistinguishesNoneFromPartialFromDecided proves
// the "partial database report" language: zero findings, some findings, and
// a full decided review are three distinguishable states, never collapsed.
func TestPIPE139cm_ReviewProgressDistinguishesNoneFromPartialFromDecided(t *testing.T) {
	repositories, task := createTaskFixture(t, 40500)
	runID := createPromptBoundaryTestRun(t, repositories, task.ID, "progress")

	envelope := domain.PromptBoundaryEnvelope{
		TaskGoalRedacted: "implement the widget", RepositoryContextRedacted: "package widget",
		ClaimsRepositoryContext: true,
	}
	schema := promptBoundaryReferenceSchema()
	reply := promptBoundaryPassingReply()

	boundary, err := repositories.RecordPromptBoundary(t.Context(), RecordPromptBoundary{
		TaskID: task.ID, RunID: runID, Kind: domain.PromptBoundaryKindInitialImplementation,
		Envelope: envelope, Schema: schema, ReplyRedactedJSON: reply,
	})
	if err != nil {
		t.Fatalf("record: %v", err)
	}

	recorded, total, err := repositories.PromptBoundaryReviewProgress(t.Context(), boundary.ID)
	if err != nil {
		t.Fatalf("progress (none): %v", err)
	}
	if recorded != 0 || total != 8 {
		t.Fatalf("progress (none) = %d/%d, want 0/8", recorded, total)
	}

	if _, err := repositories.DecidePromptBoundary(t.Context(), boundary.ID); !errors.Is(err, domain.ErrPromptBoundaryReviewIncomplete) {
		t.Fatalf("decide with zero findings: error = %v, want ErrPromptBoundaryReviewIncomplete", err)
	}

	mechanical := domain.EvaluatePromptBoundaryMechanicalAxes(
		domain.PromptBoundaryKindInitialImplementation, envelope, schema, reply,
	)
	for _, finding := range mechanical {
		if _, err := repositories.RecordPromptBoundaryReviewFinding(t.Context(), RecordPromptBoundaryReviewFinding{
			BoundaryID: boundary.ID, Axis: finding.Axis, Outcome: finding.Outcome, Rationale: finding.Rationale,
		}); err != nil {
			t.Fatalf("record mechanical finding %s: %v", finding.Axis, err)
		}
	}

	recorded, total, err = repositories.PromptBoundaryReviewProgress(t.Context(), boundary.ID)
	if err != nil {
		t.Fatalf("progress (partial): %v", err)
	}
	if recorded != 5 || total != 8 {
		t.Fatalf("progress (partial) = %d/%d, want 5/8", recorded, total)
	}
	if _, err := repositories.DecidePromptBoundary(t.Context(), boundary.ID); !errors.Is(err, domain.ErrPromptBoundaryReviewIncomplete) {
		t.Fatalf("decide with partial (5/8) findings: error = %v, want ErrPromptBoundaryReviewIncomplete", err)
	}

	for _, finding := range domain.ObligationFindingsForJudgementAxes() {
		if _, err := repositories.RecordPromptBoundaryReviewFinding(t.Context(), RecordPromptBoundaryReviewFinding{
			BoundaryID: boundary.ID, Axis: finding.Axis, Outcome: finding.Outcome, Rationale: finding.Rationale,
		}); err != nil {
			t.Fatalf("record obligation finding %s: %v", finding.Axis, err)
		}
	}

	recorded, total, err = repositories.PromptBoundaryReviewProgress(t.Context(), boundary.ID)
	if err != nil {
		t.Fatalf("progress (complete): %v", err)
	}
	if recorded != 8 || total != 8 {
		t.Fatalf("progress (complete) = %d/%d, want 8/8", recorded, total)
	}

	decided, err := repositories.DecidePromptBoundary(t.Context(), boundary.ID)
	if err != nil {
		t.Fatalf("decide with complete findings: %v", err)
	}
	if decided.DecisionState != domain.PromptBoundaryDecisionStatePassed {
		t.Fatalf("decision = %s, want passed", decided.DecisionState)
	}
	if decided.DecidedAt == nil {
		t.Fatal("decided boundary carries no DecidedAt")
	}

	// A decided boundary is decided exactly once: a second decide call finds
	// nothing left to move out of pending and is refused.
	if _, err := repositories.DecidePromptBoundary(t.Context(), boundary.ID); !errors.Is(err, ErrConflict) {
		t.Fatalf("second decide: error = %v, want ErrConflict", err)
	}

	// Later work cannot repeat a closed review: a finding may not be added
	// after the boundary is decided.
	_, err = repositories.RecordPromptBoundaryReviewFinding(t.Context(), RecordPromptBoundaryReviewFinding{
		BoundaryID: boundary.ID, Axis: domain.PromptBoundaryReviewAxisTaskCompleteness,
		Outcome: domain.PromptBoundaryReviewOutcomePassed, Rationale: "re-review after decision",
	})
	if !errors.Is(err, ErrConflict) {
		t.Fatalf("finding after decision: error = %v, want ErrConflict", err)
	}
}

// TestPIPE139cm_ReviewFindingRefusesFakedMechanicalObligation proves the
// repository layer, not just the domain layer, refuses a mechanically
// checkable axis recorded as an unexamined obligation.
func TestPIPE139cm_ReviewFindingRefusesFakedMechanicalObligation(t *testing.T) {
	repositories, task := createTaskFixture(t, 40600)
	runID := createPromptBoundaryTestRun(t, repositories, task.ID, "faked-obligation")

	boundary, err := repositories.RecordPromptBoundary(t.Context(), RecordPromptBoundary{
		TaskID: task.ID, RunID: runID, Kind: domain.PromptBoundaryKindStructuredPlanning,
		Envelope: domain.PromptBoundaryEnvelope{TaskGoalRedacted: "plan"},
		Schema:   domain.PromptBoundarySchema{}, ReplyRedactedJSON: `{}`,
	})
	if err != nil {
		t.Fatalf("record: %v", err)
	}

	_, err = repositories.RecordPromptBoundaryReviewFinding(t.Context(), RecordPromptBoundaryReviewFinding{
		BoundaryID: boundary.ID, Axis: domain.PromptBoundaryReviewAxisTaskCompleteness,
		Outcome: domain.PromptBoundaryReviewOutcomeObligationRecorded, Rationale: "skipped the actual check",
	})
	if !errors.Is(err, domain.ErrPromptBoundaryReviewFinding) {
		t.Fatalf("faked obligation: error = %v, want domain.ErrPromptBoundaryReviewFinding", err)
	}
}

// TestPIPE139cl_RedactedPromptContainsNoSecret proves a secret redacted
// through internal/redact before being handed to RecordPromptBoundary is
// never persisted in the clear: the retained text carries redact's own
// marker in its place.
func TestPIPE139cl_RedactedPromptContainsNoSecret(t *testing.T) {
	repositories, task := createTaskFixture(t, 40700)
	runID := createPromptBoundaryTestRun(t, repositories, task.ID, "redaction")

	secret := "sk-" + "test1234567890" + "abcdefghijklmnop" // assembled so the source carries no scannable key literal (repository check)
	pipeline, err := redact.NewPipeline(nil, redact.Limits{MaximumInputBytes: 4096, MaximumOutputBytes: 2048})
	if err != nil {
		t.Fatal(err)
	}
	defer pipeline.Close()
	result, err := pipeline.Redact(redact.BoundaryPromptPersistence, "task goal mentions "+secret+" by accident")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(result.Text, secret) {
		t.Fatal("redaction pipeline itself failed to remove the fabricated secret before storage was even involved")
	}
	if !strings.Contains(result.Text, redact.Marker) {
		t.Fatal("redacted text does not carry redact's own marker")
	}

	boundary, err := repositories.RecordPromptBoundary(t.Context(), RecordPromptBoundary{
		TaskID: task.ID, RunID: runID, Kind: domain.PromptBoundaryKindStructuredPlanning,
		Envelope:          domain.PromptBoundaryEnvelope{TaskGoalRedacted: result.Text},
		Schema:            domain.PromptBoundarySchema{},
		ReplyRedactedJSON: `{}`,
	})
	if err != nil {
		t.Fatalf("record: %v", err)
	}

	loaded, err := repositories.GetPromptBoundary(t.Context(), boundary.ID)
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if strings.Contains(loaded.Envelope.TaskGoalRedacted, secret) {
		t.Fatal("retained prompt envelope leaked the fabricated secret")
	}
	if !strings.Contains(loaded.Envelope.TaskGoalRedacted, redact.Marker) {
		t.Fatal("retained prompt envelope does not carry redact's marker where the secret was")
	}
}
