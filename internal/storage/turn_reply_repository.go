package storage

// PIPE-168c: the durable coding-turn reply.
//
// This is a new file rather than an addition to an existing repository so that
// the write and the two reads it needs sit together with the reasoning that
// bounds them, and so this lands without touching files other lanes are
// currently editing.

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"
)

// MaximumTurnReplyBytes bounds one persisted coding-turn reply.
//
// 64 KiB, mirroring the schema CHECK on agent_turn_replies.reply_redacted. The
// number is measured rather than picked: the largest coding-turn reply
// observed across rung 6's 310 recorded turns is 13,051 bytes and the mean is
// 2,466, so this holds the worst observed case five times over. At a run's
// observed 380 rounds the worst case is bounded at about 24MB and the
// realistic case is about 1MB.
//
// It is a cap on what is STORED, never on what is hashed: RecordTurnReply
// hashes the whole redacted reply and records its true length, then stores a
// prefix and marks the row truncated. A reader therefore always knows both
// what the model actually produced and how much of it survives here.
const MaximumTurnReplyBytes = 64 << 10

// RecordTurnReply is one coding turn's redacted reply.
type RecordTurnReply struct {
	ID             string
	TaskID         string
	RunID          string
	Round          uint64
	ModelRequestID string
	// ModelIdentifier is the model that produced the reply, so a corpus built
	// from these rows can be filtered or weighted by which model wrote what.
	ModelIdentifier string
	// ReplyRedacted must already have crossed redact.Pipeline at
	// BoundaryPromptPersistence. This layer cannot verify that -- it has no
	// pipeline and no secret set -- so the contract lives with the caller, the
	// way every other *Redacted field in this package works.
	ReplyRedacted string
}

// TurnReplyRecord is one durable reply as read back.
type TurnReplyRecord struct {
	ID              string
	TaskID          string
	RunID           string
	Round           uint64
	ModelRequestID  string
	ModelIdentifier string
	ReplySHA256     string
	// ReplyBytes is the length of the whole redacted reply, which is larger
	// than len(ReplyRedacted) exactly when Truncated is set.
	ReplyBytes    int64
	ReplyRedacted string
	Truncated     bool
	CreatedAt     int64
}

// RecordTurnReply persists one coding turn's redacted reply.
//
// DIRECT, NOT QUEUED, and the reason is the queue's own contract. QueuedWriter
// batches records into one transaction and says so plainly: "A batch is
// all-or-nothing, so one record's failure fails its neighbours. That is
// acceptable precisely because governance writes are excluded."
//
// A reply capture can fail for ordinary data reasons -- a foreign key to a run
// row that a caller has not yet made durable is the obvious one -- and on the
// queue that failure would roll back whatever else happened to be batched
// beside it. Trading an unrelated subsystem's durable write for a
// best-effort evidence row is the wrong trade in the wrong direction, so this
// takes the direct path, where a capture failure costs exactly the capture.
//
// The cost is one small INSERT per round on the hot path. That is the same
// cost the prompt projection beside it already pays, and the two rows bracket
// the same provider call, so paying it twice per round is the shape this
// evidence already had.
func (repositories *Repositories) RecordTurnReply(
	ctx context.Context, input RecordTurnReply,
) error {
	if repositories == nil || repositories.database == nil {
		return errors.New("repositories are unavailable")
	}
	if err := validateRecordTurnReply(input); err != nil {
		return err
	}
	sum, whole := digestOfTurnReply(input.ReplyRedacted)
	stored := input.ReplyRedacted
	truncated := 0
	if whole > MaximumTurnReplyBytes {
		stored = boundedReplyPrefix(input.ReplyRedacted, MaximumTurnReplyBytes)
		truncated = 1
	}
	_, micros := repositories.timestamp()

	if _, err := repositories.database.sql.ExecContext(
		ctx,
		`INSERT INTO agent_turn_replies (
				id, task_id, run_id, round, model_request_id, model_identifier,
				reply_sha256, reply_bytes, reply_redacted, truncated,
				created_at_unix_micros
			) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT (model_request_id) DO NOTHING`,
		input.ID, input.TaskID, input.RunID, int64(input.Round),
		input.ModelRequestID, input.ModelIdentifier,
		sum, int64(whole), stored, truncated, micros,
	); err != nil {
		return repositoryWriteError("record turn reply", err)
	}
	return nil
}

// ListTurnRepliesForRun returns one run's captured replies in turn order.
//
// A run that predates PIPE-168c returns none. That is a real answer -- those
// replies were never written down and cannot be reconstructed -- and callers
// must render it as "not captured" rather than as an empty reply.
func (repositories *Repositories) ListTurnRepliesForRun(
	ctx context.Context, taskID, runID string,
) ([]TurnReplyRecord, error) {
	if repositories == nil || repositories.database == nil {
		return nil, errors.New("repositories are unavailable")
	}
	if strings.TrimSpace(taskID) == "" || strings.TrimSpace(runID) == "" {
		return nil, errors.New("task and run must identify a turn-reply read")
	}
	rows, err := repositories.database.sql.QueryContext(
		ctx,
		`SELECT id, task_id, run_id, round, model_request_id, model_identifier,
			reply_sha256, reply_bytes, reply_redacted, truncated,
			created_at_unix_micros
		 FROM agent_turn_replies
		 WHERE task_id = ? AND run_id = ?
		 ORDER BY round, id LIMIT ?`,
		taskID, runID, turnReplyReadLimit)
	if err != nil {
		return nil, classify("list turn replies", err)
	}
	defer func() { _ = rows.Close() }()

	var records []TurnReplyRecord
	for rows.Next() {
		var record TurnReplyRecord
		var truncated int
		if err := rows.Scan(&record.ID, &record.TaskID, &record.RunID,
			&record.Round, &record.ModelRequestID, &record.ModelIdentifier,
			&record.ReplySHA256, &record.ReplyBytes, &record.ReplyRedacted,
			&truncated, &record.CreatedAt); err != nil {
			return nil, classify("scan turn reply", err)
		}
		record.Truncated = truncated != 0
		records = append(records, record)
	}
	if err := rows.Err(); err != nil {
		return nil, classify("list turn replies", err)
	}
	return records, nil
}

// turnReplyReadLimit bounds one read. A run's rounds are bounded by the loop's
// own round ceiling; this is the storage-side backstop so a corrupt database
// cannot turn a read into an unbounded one.
const turnReplyReadLimit = 10000

func validateRecordTurnReply(input RecordTurnReply) error {
	switch {
	case strings.TrimSpace(input.ID) == "" || len(input.ID) > 255:
		return errors.New("turn reply identity must be non-empty and at most 255 bytes")
	case strings.TrimSpace(input.TaskID) == "":
		return errors.New("turn reply task is required")
	case strings.TrimSpace(input.RunID) == "":
		return errors.New("turn reply run is required")
	case input.Round == 0:
		return errors.New("turn reply round must be at least 1")
	case strings.TrimSpace(input.ModelRequestID) == "" ||
		len(input.ModelRequestID) > 255:
		return errors.New(
			"turn reply model request must be non-empty and at most 255 bytes")
	case strings.TrimSpace(input.ModelIdentifier) == "" ||
		len(input.ModelIdentifier) > 255:
		return errors.New(
			"turn reply model identifier must be non-empty and at most 255 bytes")
	case input.ReplyRedacted == "":
		// An empty reply is a real outcome -- the empty-turn repair ceiling
		// exists because models return them -- but it is recorded as the
		// absence of a reply, not as a captured empty one. Writing a row here
		// would make "the model said nothing" indistinguishable from "we
		// captured nothing", which is the exact confusion this ticket exists
		// to end.
		return fmt.Errorf("turn reply body is empty: %w", ErrNothingToRecord)
	}
	return nil
}

// ErrNothingToRecord marks a capture declined because there was nothing to
// capture, as distinct from a capture that failed.
var ErrNothingToRecord = errors.New("nothing to record")

// digestOfTurnReply hashes the whole redacted reply and reports its length.
func digestOfTurnReply(reply string) (string, int) {
	sum := sha256.Sum256([]byte(reply))
	return hex.EncodeToString(sum[:]), len(reply)
}

// boundedReplyPrefix cuts at a rune boundary so a truncated row is still valid
// UTF-8. Cutting mid-rune would store bytes no reader can decode, which is a
// worse answer than losing the last few characters of an already-truncated
// reply.
func boundedReplyPrefix(reply string, limit int) string {
	if len(reply) <= limit {
		return reply
	}
	cut := limit
	for cut > 0 && !utf8.RuneStart(reply[cut]) {
		cut--
	}
	return reply[:cut]
}
