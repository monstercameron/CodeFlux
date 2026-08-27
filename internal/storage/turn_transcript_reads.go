package storage

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	"codeflux.dev/codeflux/internal/domain"
)

// TurnTranscriptReadLimit bounds any single transcript read (PIPE-168b).
//
// A run that has churned for hours accumulates hundreds of model turns, and an
// unbounded scan of prompt bodies is a multi-megabyte read. The limit is a
// declared ceiling rather than a paging cursor: the caller is told when it was
// reached, so a clipped transcript can never be mistaken for a complete one.
const TurnTranscriptReadLimit = 2048

// PlanningTurnBody carries the redacted bodies of one planning turn.
//
// The existing InspectPlanningPhaseTurn projection returns each body's SHA-256
// but not the body, because inspection exists for orientation rather than for
// reading model output. The turn transcript needs the text itself, so this is
// a separate, narrower read rather than a widening of that projection.
type PlanningTurnBody struct {
	TurnID             string
	PromptRedacted     string
	PromptSHA256       string
	SchemaRedactedJSON string
	SchemaSHA256       string
	ReplyRedacted      string
	ReplySHA256        string
}

// PromptProjectionRecord is one durable coding-loop prompt projection.
//
// It is the full redacted prompt the coding model received for one round,
// together with the per-section byte counts that say how the context budget
// was spent. There is no reply column: a coding turn's reply is not durably
// captured, which is what PIPE-168c exists to change.
type PromptProjectionRecord struct {
	ID                     string
	RunID                  string
	Round                  uint64
	ProviderAdapter        string
	ProviderAdapterVersion string
	ModelIdentifier        string
	ModelRevision          string
	TaskGoalBytes          uint64
	RepositoryContextBytes uint64
	PlanBytes              uint64
	FactualEventsBytes     uint64
	ToolSchemasBytes       uint64
	PreviousResultsBytes   uint64
	TotalProjectionBytes   uint64
	ProjectionSHA256       string
	ProjectionRedactedJSON string
	CreatedAt              time.Time
}

// ModelResponseEvidenceRecord is one terminal provider response as it survives
// today: a redacted summary line and the content hash, never the text.
//
// The kind is fixed at effect-observed with final set, because a partial
// stream fragment is not a reply and presenting one as a turn's answer would
// misdescribe what the model said.
type ModelResponseEvidenceRecord struct {
	EvidenceID       string
	AttemptID        string
	AttemptNumber    uint64
	LogicalRequestID string
	RunID            string
	ModelIdentifier  string
	ModelVersion     string
	AdapterName      string
	SummaryRedacted  string
	ContentSHA256    string
	ByteCount        uint64
	StartedAt        time.Time
	CompletedAt      time.Time
	CreatedAt        time.Time
}

// ListPlanningTurnBodiesForRun returns the redacted prompt, schema, and reply
// of every planning turn owned by one run, ordered as the turns were created.
//
// The bodies are returned exactly as stored. Redaction happened before
// persistence; this read never has an unredacted form available to it, which
// is the property that lets a corpus export quote a body without a second
// redaction pass.
func (repositories *Repositories) ListPlanningTurnBodiesForRun(
	ctx context.Context,
	taskID domain.TaskID,
	runID string,
) ([]PlanningTurnBody, error) {
	if repositories == nil || repositories.database == nil {
		return nil, errors.New("planning turn body read requires an open database")
	}
	if taskID.IsZero() || strings.TrimSpace(runID) == "" {
		return nil, errors.New("task and run must identify a planning turn body read")
	}
	rows, err := repositories.database.sql.QueryContext(ctx,
		`SELECT turn.id, turn.provider_prompt_redacted, turn.provider_prompt_sha256,
			turn.schema_redacted_json, turn.schema_sha256,
			turn.reply_redacted, turn.reply_sha256
		 FROM planning_phase_turns AS turn
		 JOIN planning_graphs AS graph ON graph.id = turn.graph_id
		 WHERE graph.task_id = ? AND graph.run_id = ?
		 ORDER BY turn.predecessor_revision, turn.created_at_unix_micros, turn.id
		 LIMIT ?`, taskID, runID, TurnTranscriptReadLimit)
	if err != nil {
		return nil, classify("list planning turn bodies", err)
	}
	defer func() { _ = rows.Close() }()
	var bodies []PlanningTurnBody
	for rows.Next() {
		var body PlanningTurnBody
		var reply, replySHA sql.NullString
		if err := rows.Scan(&body.TurnID, &body.PromptRedacted, &body.PromptSHA256,
			&body.SchemaRedactedJSON, &body.SchemaSHA256, &reply, &replySHA); err != nil {
			return nil, classify("scan planning turn body", err)
		}
		body.ReplyRedacted = reply.String
		body.ReplySHA256 = replySHA.String
		bodies = append(bodies, body)
	}
	if err := rows.Err(); err != nil {
		return nil, classify("read planning turn bodies", err)
	}
	return bodies, nil
}

// ListPromptProjectionsForRun returns one run's coding-loop prompt projections
// in the order they were recorded.
//
// Ordering is by recorded time rather than by round, because the round counter
// restarts with each attempt: sorting by round would interleave the third
// round of one attempt with the first round of the next and present the result
// as a sequence.
func (repositories *Repositories) ListPromptProjectionsForRun(
	ctx context.Context,
	taskID domain.TaskID,
	runID string,
) ([]PromptProjectionRecord, error) {
	if repositories == nil || repositories.database == nil {
		return nil, errors.New("prompt projection read requires an open database")
	}
	if taskID.IsZero() || strings.TrimSpace(runID) == "" {
		return nil, errors.New("task and run must identify a prompt projection read")
	}
	rows, err := repositories.database.sql.QueryContext(ctx,
		`SELECT id, run_id, round, provider_adapter, provider_adapter_version,
			model_identifier, model_revision, task_goal_bytes,
			repository_context_bytes, plan_bytes, factual_events_bytes,
			tool_schemas_bytes, previous_results_bytes, total_projection_bytes,
			projection_sha256, projection_redacted_json, created_at_unix_micros
		 FROM agent_prompt_projections
		 WHERE task_id = ? AND run_id = ?
		 ORDER BY created_at_unix_micros, id
		 LIMIT ?`, taskID, runID, TurnTranscriptReadLimit)
	if err != nil {
		return nil, classify("list prompt projections", err)
	}
	defer func() { _ = rows.Close() }()
	var projections []PromptProjectionRecord
	for rows.Next() {
		var record PromptProjectionRecord
		var createdMicros int64
		if err := rows.Scan(&record.ID, &record.RunID, &record.Round,
			&record.ProviderAdapter, &record.ProviderAdapterVersion,
			&record.ModelIdentifier, &record.ModelRevision, &record.TaskGoalBytes,
			&record.RepositoryContextBytes, &record.PlanBytes,
			&record.FactualEventsBytes, &record.ToolSchemasBytes,
			&record.PreviousResultsBytes, &record.TotalProjectionBytes,
			&record.ProjectionSHA256, &record.ProjectionRedactedJSON,
			&createdMicros); err != nil {
			return nil, classify("scan prompt projection", err)
		}
		record.CreatedAt = time.UnixMicro(createdMicros).UTC()
		projections = append(projections, record)
	}
	if err := rows.Err(); err != nil {
		return nil, classify("read prompt projections", err)
	}
	return projections, nil
}

// ListModelResponseEvidenceForRun returns the terminal response evidence of
// every provider attempt owned by one run, oldest first.
//
// This is the only durable trace a coding-loop reply leaves. It carries a
// redacted one-line summary and the content hash, so a reader can tell that a
// response arrived, how large it was, and whether two responses were identical
// -- and cannot read what the model actually wrote.
func (repositories *Repositories) ListModelResponseEvidenceForRun(
	ctx context.Context,
	taskID domain.TaskID,
	runID string,
) ([]ModelResponseEvidenceRecord, error) {
	if repositories == nil || repositories.database == nil {
		return nil, errors.New("model response evidence read requires an open database")
	}
	if taskID.IsZero() || strings.TrimSpace(runID) == "" {
		return nil, errors.New("task and run must identify a model response evidence read")
	}
	rows, err := repositories.database.sql.QueryContext(ctx,
		`SELECT evidence.id, evidence.attempt_id, attempt.attempt_number,
			request.id, request.run_id, request.model_identifier,
			request.model_version, request.adapter_name,
			evidence.summary_redacted, evidence.content_sha256,
			evidence.byte_count, attempt.started_at_unix_micros,
			attempt.completed_at_unix_micros, evidence.created_at_unix_micros
		 FROM provider_attempt_evidence AS evidence
		 JOIN provider_request_attempts AS attempt ON attempt.id = evidence.attempt_id
		 JOIN provider_logical_requests AS request
			ON request.id = attempt.logical_request_id
		 WHERE request.task_id = ? AND request.run_id = ?
		   AND evidence.kind = 'effect-observed' AND evidence.final = 1
		 ORDER BY evidence.created_at_unix_micros, evidence.id
		 LIMIT ?`, taskID, runID, TurnTranscriptReadLimit)
	if err != nil {
		return nil, classify("list model response evidence", err)
	}
	defer func() { _ = rows.Close() }()
	var records []ModelResponseEvidenceRecord
	for rows.Next() {
		var record ModelResponseEvidenceRecord
		var runIdentifier sql.NullString
		var startedMicros, completedMicros sql.NullInt64
		var createdMicros int64
		if err := rows.Scan(&record.EvidenceID, &record.AttemptID,
			&record.AttemptNumber, &record.LogicalRequestID, &runIdentifier,
			&record.ModelIdentifier, &record.ModelVersion, &record.AdapterName,
			&record.SummaryRedacted, &record.ContentSHA256, &record.ByteCount,
			&startedMicros, &completedMicros, &createdMicros); err != nil {
			return nil, classify("scan model response evidence", err)
		}
		record.RunID = runIdentifier.String
		if startedMicros.Valid {
			record.StartedAt = time.UnixMicro(startedMicros.Int64).UTC()
		}
		if completedMicros.Valid {
			record.CompletedAt = time.UnixMicro(completedMicros.Int64).UTC()
		}
		record.CreatedAt = time.UnixMicro(createdMicros).UTC()
		records = append(records, record)
	}
	if err := rows.Err(); err != nil {
		return nil, classify("read model response evidence", err)
	}
	return records, nil
}
