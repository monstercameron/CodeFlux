package storage

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	"codeflux.dev/codeflux/internal/acceptance"
)

// TestAUDIT024_RejectAcceptanceReviewReplayIsIdempotentAndDivergenceConflicts
// covers AUDIT-024's idempotency requirement for the "reject" review
// decision: one idempotency key must survive request, settlement, and
// replay. A replay carrying the same key and an IDENTICAL payload must be
// idempotent and return the original settlement rather than a fresh row; a
// replay carrying the same key and a DIVERGENT payload must conflict and
// name the field it diverged on.
//
// Before this test, RejectAcceptanceReview's replay branch only compared
// existingID != input.ID.String(). Every production caller (ReviewMutation
// Service.RejectChange) derives input.ID deterministically from
// (taskID, idempotencyKey), so that comparison could never be true and a
// divergent replay -- a different reason, a different actor, a different
// review binding -- was silently accepted and the OLD row handed back. This
// is exactly the failure mode PIPE-148b closed for episode attempt
// transitions (episode_attempt_transition_repository.go): idempotency means
// "this exact event, again"; anything else is a typed conflict that names
// the field it tripped on.
func TestAUDIT024_RejectAcceptanceReviewReplayIsIdempotentAndDivergenceConflicts(t *testing.T) {
	fixture, report, review, _ := createAcceptanceReviewFixture(t, 37_500)
	const key = "audit-024-reject-once"
	input := RecordReviewRejection{
		ID: acceptance.RejectionID(strings.Repeat("7", 64)), TaskID: fixture.task.ID, ReviewID: review.ID,
		ExpectedReviewRevision: review.Revision, ExpectedReportID: report.ID, ExpectedDiffIdentity: report.DiffIdentity,
		PreservePatch: true, ReasonRedacted: "The change regresses the timeout budget.",
		RejectedBy: "user:fixture", IdempotencyKey: key,
	}

	original, err := fixture.repositories.RejectAcceptanceReview(t.Context(), input)
	if err != nil {
		t.Fatal(err)
	}
	if !original.PreservePatch || original.ReportID != report.ID || original.DiffIdentity != report.DiffIdentity {
		t.Fatalf("original rejection = %#v", original)
	}

	// Replay: identical payload under the same key settles to the ORIGINAL
	// outcome rather than performing the rejection again.
	replayed, err := fixture.repositories.RejectAcceptanceReview(t.Context(), input)
	if err != nil {
		t.Fatalf("identical-payload replay error = %v", err)
	}
	if !reflect.DeepEqual(replayed, original) {
		t.Fatalf("identical-payload replay = %#v, want %#v", replayed, original)
	}
	var rowCount int
	if err := fixture.repositories.database.sql.QueryRowContext(
		t.Context(), `SELECT COUNT(*) FROM acceptance_rejections WHERE task_id = ? AND idempotency_key = ?`,
		fixture.task.ID, key,
	).Scan(&rowCount); err != nil {
		t.Fatal(err)
	}
	if rowCount != 1 {
		t.Fatalf("acceptance_rejections rows for key %q = %d, want 1 (replay must not insert a second row)", key, rowCount)
	}

	// Replay: same key, a divergent reason. Must conflict and name the field.
	divergentReason := input
	divergentReason.ReasonRedacted = "A completely different rationale for rejecting."
	_, err = fixture.repositories.RejectAcceptanceReview(t.Context(), divergentReason)
	if !errors.Is(err, ErrConflict) {
		t.Fatalf("divergent reason replay error = %v, want ErrConflict", err)
	}
	if !strings.Contains(err.Error(), "reason_redacted") {
		t.Fatalf("divergent reason replay error = %v, want it to name reason_redacted", err)
	}

	// Replay: same key, a divergent actor. Must also conflict and name that
	// field -- proving the comparison covers more than one hand-picked field.
	divergentActor := input
	divergentActor.RejectedBy = "user:someone-else"
	_, err = fixture.repositories.RejectAcceptanceReview(t.Context(), divergentActor)
	if !errors.Is(err, ErrConflict) {
		t.Fatalf("divergent actor replay error = %v, want ErrConflict", err)
	}
	if !strings.Contains(err.Error(), "rejected_by") {
		t.Fatalf("divergent actor replay error = %v, want it to name rejected_by", err)
	}

	// A conflicting replay must not have inserted or mutated any row.
	if err := fixture.repositories.database.sql.QueryRowContext(
		t.Context(), `SELECT COUNT(*) FROM acceptance_rejections WHERE task_id = ? AND idempotency_key = ?`,
		fixture.task.ID, key,
	).Scan(&rowCount); err != nil {
		t.Fatal(err)
	}
	if rowCount != 1 {
		t.Fatalf("acceptance_rejections rows after conflicting replays = %d, want 1", rowCount)
	}
	reread, err := loadReviewRejection(t.Context(), fixture.repositories.database.sql, fixture.task.ID, original.ID)
	if err != nil {
		t.Fatal(err)
	}
	if reread.ReasonRedacted != original.ReasonRedacted || reread.RejectedBy != original.RejectedBy {
		t.Fatalf("stored rejection mutated by a conflicting replay: %#v", reread)
	}
}
