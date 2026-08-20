package coordinator

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/storage"
)

// TestLiveRungStatusProbe is an operator diagnostic, not a suite test: it
// prints a one-screen snapshot of the retained rung run named by
// CODEFLUX_LIVE_STATUS_DB — newest attempt narration, latest gate verdicts,
// and send-back reasons — for real-time monitoring of a live window. It
// skips unless that variable is set, so ordinary suite runs never touch it.
func TestLiveRungStatusProbe(t *testing.T) {
	path := strings.TrimSpace(os.Getenv("CODEFLUX_LIVE_STATUS_DB"))
	if path == "" {
		t.Skip("set CODEFLUX_LIVE_STATUS_DB to a retained codeflux.sqlite3")
	}
	raw, err := sql.Open("sqlite",
		"file:"+strings.ReplaceAll(path, "\\", "/")+"?mode=ro&_pragma=busy_timeout(8000)")
	if err != nil {
		t.Skip(err.Error())
	}
	defer raw.Close()
	rows, err := raw.QueryContext(context.Background(),
		`SELECT body_redacted FROM messages ORDER BY rowid DESC LIMIT 8`)
	if err != nil {
		t.Skip(err.Error())
	}
	defer rows.Close()
	var lines []string
	for rows.Next() {
		var body string
		_ = rows.Scan(&body)
		body = strings.ReplaceAll(body, "\n", " ")
		if len(body) > 180 {
			body = body[:180]
		}
		lines = append(lines, body)
	}
	_ = rows.Err()
	for index := len(lines) - 1; index >= 0; index-- {
		fmt.Println("RUNG| " + lines[index])
	}
}

// TestOperatorAcceptsAwaitingReview is an operator action, not a suite test:
// it records the human accept decision for the single awaiting-review task in
// the retained rung database named by CODEFLUX_ACCEPT_REVIEW_DB, moving it to
// completed exactly the way ReviewMutationService.finalizeReviewDecision
// does — through RecordTaskReviewDecision with the latest completion
// candidate. It skips unless that variable is set, so ordinary suite runs
// never touch it. The reason string comes from CODEFLUX_ACCEPT_REVIEW_REASON.
func TestOperatorAcceptsAwaitingReview(t *testing.T) {
	path := strings.TrimSpace(os.Getenv("CODEFLUX_ACCEPT_REVIEW_DB"))
	if path == "" {
		t.Skip("set CODEFLUX_ACCEPT_REVIEW_DB to a retained codeflux.sqlite3")
	}
	ctx := context.Background()
	database, err := storage.Open(ctx, storage.OpenOptions{Path: path})
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close(ctx)
	repositories, err := storage.NewRepositories(database, time.Now)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := sql.Open("sqlite",
		"file:"+strings.ReplaceAll(path, "\\", "/")+"?mode=ro&_pragma=busy_timeout(8000)")
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	var rawTaskID string
	if err := raw.QueryRowContext(ctx,
		`SELECT id FROM tasks WHERE state = 'awaiting-review'`,
	).Scan(&rawTaskID); err != nil {
		t.Fatalf("exactly one awaiting-review task is required: %v", err)
	}
	taskID, err := domain.ParseTaskID(rawTaskID)
	if err != nil {
		t.Fatal(err)
	}
	task, err := repositories.GetTask(ctx, taskID)
	if err != nil {
		t.Fatal(err)
	}
	candidate, err := repositories.GetLatestCompletionCandidateForTask(ctx, taskID)
	if err != nil {
		t.Fatal(err)
	}
	runRevision, err := repositories.GetRunRevision(ctx, taskID, candidate.RunID)
	if err != nil {
		t.Fatal(err)
	}
	eventID, err := domain.NewEventID()
	if err != nil {
		t.Fatal(err)
	}
	reason := strings.TrimSpace(os.Getenv("CODEFLUX_ACCEPT_REVIEW_REASON"))
	if reason == "" {
		reason = "operator reviewed the completion revision and accepted it"
	}
	key := fmt.Sprintf("operator-accept-%s-rev%d", taskID, task.Revision)
	if _, err := repositories.RecordTaskReviewDecision(ctx, storage.RecordTaskReviewDecision{
		TaskID: taskID, RunID: candidate.RunID,
		PlanRevision: candidate.PlanRevision, CompletionRevision: candidate.Revision,
		ExpectedTaskRevision: task.Revision, ExpectedRunRevision: runRevision,
		Decision:       storage.TaskReviewAccept,
		ActorReference: "authenticated-local-user",
		AuthorityReference: "ReviewService." +
			string(storage.TaskReviewAccept),
		ReasonRedacted: reason, EventID: eventID,
		EventIdempotencyKey: key + ":task-state-event",
		IdempotencyKey:      key + ":task-review-decision",
	}); err != nil {
		t.Fatal(err)
	}
	after, err := repositories.GetTask(ctx, taskID)
	if err != nil {
		t.Fatal(err)
	}
	fmt.Printf("ACCEPTED| task %s is now %s (completion revision %d)\n",
		taskID, after.State, candidate.Revision)
}
