// Package storage: PIPE-139ct's append-only planning replay ledger.
//
// internal/planning.ReplayFrontier and internal/planning.DecomposeGraph
// already decide everything this file persists -- record kind, payload
// shape, and deterministic (timestamp, sequence) ordering -- from a graph
// that already passed Graph.Validate(). This repository adds no new
// decision: it is round-trip, content-addressed, immutable storage for
// that ledger. See migrations/000099_planning_frontier_records.sql for the
// schema and for why this table exists alongside, and does not duplicate,
// planning_frontier_revisions' snapshot storage, prompt_audit_boundaries'
// exact redacted prompt/schema/reply triple (migration 000095, PIPE-139cl/
// cm), or the excluded planning-graph session's own phase-route and
// hostile-review persistence.
package storage

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/planning"
)

// MaximumPlanningFrontierRecordPayloadBytes mirrors migration 000099's own
// payload_json CHECK bound.
const MaximumPlanningFrontierRecordPayloadBytes = 65536

// RecordPlanningFrontierRecord is one append-only ledger entry.
type RecordPlanningFrontierRecord struct {
	ProjectID   domain.ProjectID
	TaskID      domain.TaskID
	RunID       domain.RunID
	GraphID     string
	SequenceNo  uint64
	Kind        planning.RecordKind
	PayloadJSON string
}

// RecordPlanningFrontierRecords durably appends one ordered batch of ledger
// records for one graph, inside a single transaction.
//
// It is content-addressed idempotent under retry: migration 000099's
// UNIQUE(graph_id, record_kind, payload_sha256) index makes a retried write
// of the exact same record for the same graph and kind collapse onto the
// row already there (INSERT OR IGNORE), while a genuinely different record
// that reuses (graph_id, sequence_no) fails on the table's PRIMARY KEY
// instead of silently overwriting retained evidence.
func (repositories *Repositories) RecordPlanningFrontierRecords(
	ctx context.Context,
	inputs []RecordPlanningFrontierRecord,
) error {
	if repositories == nil || repositories.database == nil {
		return errors.New("record planning frontier records: repository is unavailable")
	}
	if len(inputs) == 0 {
		return errors.New("record planning frontier records: at least one record is required")
	}
	for _, input := range inputs {
		if input.ProjectID.IsZero() || input.TaskID.IsZero() || input.RunID.IsZero() ||
			cleanStorageID(input.GraphID) == "" || input.SequenceNo == 0 {
			return errors.New("record planning frontier records: binding or sequence number is invalid")
		}
		if !planning.ValidRecordKind(input.Kind) {
			return fmt.Errorf("record planning frontier records: kind %q is not recognized", input.Kind)
		}
		if input.PayloadJSON == "" || len(input.PayloadJSON) > MaximumPlanningFrontierRecordPayloadBytes ||
			!json.Valid([]byte(input.PayloadJSON)) {
			return errors.New("record planning frontier records: payload is invalid or too large")
		}
	}

	_, micros := repositories.timestamp()
	return repositories.database.RunInTransaction(ctx, func(transaction *Transaction) error {
		for _, input := range inputs {
			digest := planningBodySHA(input.PayloadJSON)
			if _, err := transaction.sql.ExecContext(ctx,
				`INSERT OR IGNORE INTO planning_frontier_records (
					project_id, task_id, run_id, graph_id, sequence_no,
					record_kind, payload_json, payload_sha256, recorded_at_unix_micros
				) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
				input.ProjectID, input.TaskID, input.RunID, input.GraphID, input.SequenceNo,
				string(input.Kind), input.PayloadJSON, digest, micros,
			); err != nil {
				return repositoryWriteError("record planning frontier record", err)
			}
		}
		return nil
	})
}

// LoadPlanningFrontierRecords reads one graph's complete ledger back,
// ordered by (recorded_at_unix_micros, sequence_no) -- ReplayFrontier's own
// deterministic tie-break -- so a caller that feeds the result straight
// into planning.ReplayFrontier needs no sort of its own, though
// ReplayFrontier re-sorts defensively regardless of the order it is given.
func (repositories *Repositories) LoadPlanningFrontierRecords(
	ctx context.Context,
	graphID string,
) ([]planning.PlanningRecord, error) {
	if repositories == nil || repositories.database == nil {
		return nil, errors.New("load planning frontier records: repository is unavailable")
	}
	if cleanStorageID(graphID) == "" {
		return nil, errors.New("load planning frontier records: graph ID is invalid")
	}
	rows, err := repositories.database.sql.QueryContext(ctx,
		`SELECT sequence_no, record_kind, payload_json, recorded_at_unix_micros
		   FROM planning_frontier_records
		  WHERE graph_id = ?
		  ORDER BY recorded_at_unix_micros, sequence_no`,
		graphID,
	)
	if err != nil {
		return nil, classify("load planning frontier records", err)
	}
	defer func() { _ = rows.Close() }()

	var records []planning.PlanningRecord
	for rows.Next() {
		var (
			record  planning.PlanningRecord
			kind    string
			payload string
		)
		if err := rows.Scan(&record.SequenceNo, &kind, &payload, &record.RecordedAtUnixMicros); err != nil {
			return nil, classify("scan planning frontier record", err)
		}
		record.Kind = planning.RecordKind(kind)
		record.PayloadJSON = []byte(payload)
		records = append(records, record)
	}
	if err := rows.Err(); err != nil {
		return nil, classify("iterate planning frontier records", err)
	}
	return records, nil
}
