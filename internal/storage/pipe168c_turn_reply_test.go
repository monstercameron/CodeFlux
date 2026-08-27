package storage

// PIPE-168c acceptance, storage half. What these pin is not "the insert
// works": it is that a row can never claim to hold a whole reply when it holds
// a prefix, that a hash always attests the whole redacted reply, and that "the
// model said nothing" stays distinguishable from "nothing was captured".

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strings"
	"testing"
)

func turnReplyFixture(t *testing.T, base int) (*Repositories, string, string) {
	t.Helper()
	repositories, task := createTaskFixture(t, base)
	runID := "run_019fe947-6420-7999-93b5-05" + strings.Repeat("0", 8) + "1"
	if _, err := repositories.database.sql.ExecContext(
		context.Background(),
		`INSERT INTO runs (id, task_id, state, attempt, task_revision,
			idempotency_key, created_at_unix_micros, updated_at_unix_micros)
		 VALUES (?, ?, 'validating', 1, 1, 'idem-turn-reply-run', 1, 1)`,
		runID, task.ID.String(),
	); err != nil {
		t.Fatalf("seed run: %v", err)
	}
	return repositories, task.ID.String(), runID
}

func recordFixtureReply(
	t *testing.T, repositories *Repositories,
	taskID, runID, id, requestID, reply string, round uint64,
) error {
	t.Helper()
	return repositories.RecordTurnReply(context.Background(), RecordTurnReply{
		ID: id, TaskID: taskID, RunID: runID, Round: round,
		ModelRequestID: requestID, ModelIdentifier: "gpt-5.6-terra",
		ReplyRedacted: reply,
	})
}

func TestPIPE168c_AReplyRoundTripsWithItsHashOverTheStoredBytes(t *testing.T) {
	repositories, taskID, runID := turnReplyFixture(t, 9100)
	const reply = `{"tool_calls":[{"name":"write_file","arguments":{"path":"main.go"}}]}`
	if err := recordFixtureReply(
		t, repositories, taskID, runID, "reply-1", "req-1", reply, 1,
	); err != nil {
		t.Fatalf("record reply: %v", err)
	}
	records, err := repositories.ListTurnRepliesForRun(
		context.Background(), taskID, runID)
	if err != nil {
		t.Fatalf("list replies: %v", err)
	}
	if len(records) != 1 {
		t.Fatalf("replies = %d, want 1", len(records))
	}
	record := records[0]
	if record.ReplyRedacted != reply {
		t.Errorf("reply body did not round-trip:\n got: %q\nwant: %q",
			record.ReplyRedacted, reply)
	}
	if record.Truncated {
		t.Error("a reply well under the bound was marked truncated")
	}
	if record.ReplyBytes != int64(len(reply)) {
		t.Errorf("reply bytes = %d, want %d", record.ReplyBytes, len(reply))
	}
	sum := sha256.Sum256([]byte(reply))
	if record.ReplySHA256 != hex.EncodeToString(sum[:]) {
		t.Errorf("reply sha256 = %s, want %s",
			record.ReplySHA256, hex.EncodeToString(sum[:]))
	}
	if record.Round != 1 || record.ModelRequestID != "req-1" {
		t.Errorf("turn identity = round %d request %q",
			record.Round, record.ModelRequestID)
	}
}

// A truncated row must be self-describing. The failure this prevents is a
// corpus builder reading a 64 KiB prefix as if it were a complete reply and
// training on a sentence that stops mid-token.
func TestPIPE168c_AnOversizedReplyIsMarkedAndStillHashesWhole(t *testing.T) {
	repositories, taskID, runID := turnReplyFixture(t, 9200)
	whole := strings.Repeat("x", MaximumTurnReplyBytes+4096)
	if err := recordFixtureReply(
		t, repositories, taskID, runID, "reply-2", "req-2", whole, 1,
	); err != nil {
		t.Fatalf("record oversized reply: %v", err)
	}
	records, err := repositories.ListTurnRepliesForRun(
		context.Background(), taskID, runID)
	if err != nil || len(records) != 1 {
		t.Fatalf("list replies = %d rows, err %v", len(records), err)
	}
	record := records[0]
	if !record.Truncated {
		t.Error("an oversized reply was stored without being marked truncated")
	}
	if len(record.ReplyRedacted) > MaximumTurnReplyBytes {
		t.Errorf("stored %d bytes, above the %d bound",
			len(record.ReplyRedacted), MaximumTurnReplyBytes)
	}
	if record.ReplyBytes != int64(len(whole)) {
		t.Errorf("reply bytes = %d, want the whole reply's %d",
			record.ReplyBytes, len(whole))
	}
	sum := sha256.Sum256([]byte(whole))
	if record.ReplySHA256 != hex.EncodeToString(sum[:]) {
		t.Error("the hash attests the stored prefix rather than the whole " +
			"redacted reply, so a truncated row cannot be checked against " +
			"what the model actually produced")
	}
}

// A truncated reply must still decode. Cutting at a byte offset inside a
// multi-byte rune stores bytes nothing can read.
func TestPIPE168c_TruncationCutsAtARuneBoundary(t *testing.T) {
	repositories, taskID, runID := turnReplyFixture(t, 9300)
	// Three-byte runes divide 64 KiB unevenly, so a naive byte cut lands
	// inside one.
	whole := strings.Repeat("世", (MaximumTurnReplyBytes/3)+64)
	if err := recordFixtureReply(
		t, repositories, taskID, runID, "reply-3", "req-3", whole, 1,
	); err != nil {
		t.Fatalf("record wide reply: %v", err)
	}
	records, err := repositories.ListTurnRepliesForRun(
		context.Background(), taskID, runID)
	if err != nil || len(records) != 1 {
		t.Fatalf("list replies = %d rows, err %v", len(records), err)
	}
	stored := records[0].ReplyRedacted
	if !records[0].Truncated {
		t.Fatal("the wide reply was not truncated, so this proves nothing")
	}
	if !strings.HasPrefix(whole, stored) {
		t.Error("the stored prefix is not a prefix of the reply")
	}
	for index, rune := range stored {
		if rune == '�' {
			t.Fatalf("truncation cut inside a rune at byte %d", index)
		}
	}
}

// "The model said nothing" and "nothing was captured" are different facts. A
// row for an empty reply would collapse them, so the write declines with a
// sentinel the caller can recognise rather than an error it must parse.
func TestPIPE168c_AnEmptyReplyIsDeclinedNotStored(t *testing.T) {
	repositories, taskID, runID := turnReplyFixture(t, 9400)
	err := recordFixtureReply(
		t, repositories, taskID, runID, "reply-4", "req-4", "", 1)
	if !errors.Is(err, ErrNothingToRecord) {
		t.Fatalf("empty reply error = %v, want ErrNothingToRecord", err)
	}
	records, listErr := repositories.ListTurnRepliesForRun(
		context.Background(), taskID, runID)
	if listErr != nil {
		t.Fatal(listErr)
	}
	if len(records) != 0 {
		t.Errorf("an empty reply produced %d rows", len(records))
	}
}

// The turn, not the round, is the unit. Rung 6 has round 1 appearing 213
// times, so a capture retried under the same model request must not
// accumulate rows, and two different turns sharing a round number must both
// survive.
func TestPIPE168c_TheTurnIsTheUnitAndARepeatIsIdempotent(t *testing.T) {
	repositories, taskID, runID := turnReplyFixture(t, 9500)
	if err := recordFixtureReply(
		t, repositories, taskID, runID, "reply-5", "req-5", "first", 1,
	); err != nil {
		t.Fatal(err)
	}
	if err := recordFixtureReply(
		t, repositories, taskID, runID, "reply-5b", "req-5", "first", 1,
	); err != nil {
		t.Fatalf("a repeated capture of the same turn failed: %v", err)
	}
	// A second attempt's round 1: same round, different turn.
	if err := recordFixtureReply(
		t, repositories, taskID, runID, "reply-6", "req-6", "second", 1,
	); err != nil {
		t.Fatalf("a second turn sharing round 1 was refused: %v", err)
	}
	records, err := repositories.ListTurnRepliesForRun(
		context.Background(), taskID, runID)
	if err != nil {
		t.Fatal(err)
	}
	if len(records) != 2 {
		t.Fatalf("replies = %d, want 2 (one per turn, not one per round)",
			len(records))
	}
}

// A run that predates the capture has no rows and can never have any. The read
// must say that by returning nothing, so a caller renders "not captured"
// rather than inventing an empty reply.
func TestPIPE168c_ARunFromBeforeTheUpgradeReturnsNoRepliesAtAll(t *testing.T) {
	repositories, taskID, runID := turnReplyFixture(t, 9600)
	records, err := repositories.ListTurnRepliesForRun(
		context.Background(), taskID, runID)
	if err != nil {
		t.Fatalf("a run with no captures must read cleanly, got %v", err)
	}
	if len(records) != 0 {
		t.Errorf("a run with no captures returned %d rows", len(records))
	}
}
