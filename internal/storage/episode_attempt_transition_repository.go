// Package storage: episode attempt transitions (MEM-002). See
// migrations/000035_episode_lifecycle_wiring.sql for the schema this file
// persists into, and that migration's doc comment for why this is not named
// "episode action events": that phrase already denotes the pre-existing
// M21-032 mechanism (*Repositories).ListEpisodeActionEvents reads from the
// task_events journal.
//
// Before this, the gate that evaluated an attempt, the failure that sent it
// back, the rung it ran on, and what happened next (sent back on the same
// rung, escalated, decomposed, stopped for approval, or converged) existed
// only as narrated chat strings inside internal/coordinator/agent_execution.
// go's sendBack closure -- readable by a person watching the session, but
// not a fact any extractor could read from the store. This file is where
// those facts become durable, append-only rows.
package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"codeflux.dev/codeflux/internal/domain"
)

// EpisodeAttemptOutcome classifies what happened after one attempt was
// evaluated against its gate.
type EpisodeAttemptOutcome string

const (
	// EpisodeAttemptOutcomeSentBack: the attempt failed its gate and the
	// next attempt runs on the same rung.
	EpisodeAttemptOutcomeSentBack EpisodeAttemptOutcome = "sent-back"
	// EpisodeAttemptOutcomeEscalated: the attempt failed and the run moved
	// up its model ladder for the next attempt.
	EpisodeAttemptOutcomeEscalated EpisodeAttemptOutcome = "escalated"
	// EpisodeAttemptOutcomeDecomposed: the attempt failed and the run is
	// being broken into smaller pieces rather than retried as-is.
	EpisodeAttemptOutcomeDecomposed EpisodeAttemptOutcome = "decomposed"
	// EpisodeAttemptOutcomeAwaitingApproval: the attempt failed and the
	// ladder's next rung needs an approval this run will not take on its
	// own; the run stops rather than continuing unattended.
	EpisodeAttemptOutcomeAwaitingApproval EpisodeAttemptOutcome = "awaiting-approval"
	// EpisodeAttemptOutcomeConverged: the attempt satisfied its gate and
	// the run's own attempt loop ended.
	EpisodeAttemptOutcomeConverged EpisodeAttemptOutcome = "converged"
)

var allEpisodeAttemptOutcomes = []EpisodeAttemptOutcome{
	EpisodeAttemptOutcomeSentBack, EpisodeAttemptOutcomeEscalated, EpisodeAttemptOutcomeDecomposed,
	EpisodeAttemptOutcomeAwaitingApproval, EpisodeAttemptOutcomeConverged,
}

// IsValid reports whether the attempt outcome is one of the declared ones.
func (value EpisodeAttemptOutcome) IsValid() bool {
	for _, candidate := range allEpisodeAttemptOutcomes {
		if candidate == value {
			return true
		}
	}
	return false
}

// EpisodeAttemptTransition is one durable record of what happened to one
// attempt: the gate that evaluated it, the normalised failure that sent it
// back (nil exactly when Outcome is Converged), the rung it ran on, and the
// outcome.
type EpisodeAttemptTransition struct {
	ID                       string
	EpisodeID                domain.EpisodeID
	Attempt                  uint64
	Ordinal                  uint64
	Gate                     string
	NormalizedFailure        *string
	Rung                     string
	Outcome                  EpisodeAttemptOutcome
	IdempotencyKey           string
	RecordedAt               time.Time
	RoutingRationaleRedacted string
	RoutingActor             string
	NextRung                 string
	ProgressVectorJSON       string
	TelemetrySchemaVersion   uint64
}

// RecordEpisodeAttemptTransition declares one input record for
// (*Repositories).RecordEpisodeAttemptTransition.
type RecordEpisodeAttemptTransition struct {
	ID                       string
	EpisodeID                domain.EpisodeID
	Attempt                  uint64
	Gate                     string
	NormalizedFailure        *string
	Rung                     string
	Outcome                  EpisodeAttemptOutcome
	IdempotencyKey           string
	RoutingRationaleRedacted string
	RoutingActor             string
	NextRung                 string
	ProgressVector           map[string]any
	TelemetrySchemaVersion   uint64
}

// RecordEpisodeAttemptTransition persists one attempt's transition,
// allocating the next ordinal for (episode, attempt) idempotently, or
// returning the existing row on a retried idempotency key (MEM-002). The
// storage-layer episode_attempt_transitions CHECK constraint enforces that
// NormalizedFailure is present if and only if Outcome is not Converged,
// surfaced here as ErrConstraint the same way every other episode
// sub-table's schema-level rule is.
func (repositories *Repositories) RecordEpisodeAttemptTransition(
	ctx context.Context,
	input RecordEpisodeAttemptTransition,
) (EpisodeAttemptTransition, error) {
	switch {
	case input.ID == "":
		return EpisodeAttemptTransition{}, errors.New("episode attempt transition ID must not be empty")
	case input.EpisodeID.IsZero():
		return EpisodeAttemptTransition{}, errors.New("episode ID must not be empty")
	case input.Attempt == 0:
		return EpisodeAttemptTransition{}, errors.New("attempt must be at least 1")
	}
	if err := validateBounded("episode attempt transition gate", input.Gate, 128); err != nil {
		return EpisodeAttemptTransition{}, err
	}
	if err := validateBounded("episode attempt transition rung", input.Rung, 64); err != nil {
		return EpisodeAttemptTransition{}, err
	}
	if !input.Outcome.IsValid() {
		return EpisodeAttemptTransition{}, errors.New("episode attempt transition outcome is not declared")
	}
	if err := validateBounded("episode attempt transition idempotency key", input.IdempotencyKey, 255); err != nil {
		return EpisodeAttemptTransition{}, err
	}
	if input.NormalizedFailure != nil {
		if err := validateBounded("episode attempt transition normalized failure", *input.NormalizedFailure, 2048); err != nil {
			return EpisodeAttemptTransition{}, err
		}
	}
	if input.RoutingRationaleRedacted == "" {
		input.RoutingRationaleRedacted = "the attempt outcome followed the recorded gate verdict"
	}
	if err := validateBounded("attempt routing rationale", input.RoutingRationaleRedacted, 4096); err != nil {
		return EpisodeAttemptTransition{}, err
	}
	if input.RoutingActor == "" {
		input.RoutingActor = "mechanical"
	}
	if input.RoutingActor != "unknown" && input.RoutingActor != "mechanical" &&
		input.RoutingActor != "model" && input.RoutingActor != "external" &&
		input.RoutingActor != "human" {
		return EpisodeAttemptTransition{}, errors.New("attempt routing actor is not declared")
	}
	if len(input.NextRung) > 64 {
		return EpisodeAttemptTransition{}, errors.New("attempt next rung exceeds 64 bytes")
	}
	if input.ProgressVector == nil {
		input.ProgressVector = map[string]any{}
	}
	progressJSON, err := json.Marshal(input.ProgressVector)
	if err != nil {
		return EpisodeAttemptTransition{}, fmt.Errorf("encode attempt progress vector: %w", err)
	}
	if input.TelemetrySchemaVersion == 0 {
		input.TelemetrySchemaVersion = 1
	}
	now, micros := repositories.timestamp()
	var record EpisodeAttemptTransition
	err = repositories.database.RunInTransaction(ctx, func(transaction *Transaction) error {
		existing, found, err := findEpisodeAttemptTransitionByIdempotency(ctx, transaction.sql, input.EpisodeID, input.IdempotencyKey)
		if err != nil {
			return err
		}
		if found {
			if divergence := episodeAttemptTransitionDivergence(existing, input, progressJSON); divergence != "" {
				return typedError(ErrConflict, "record episode attempt transition",
					fmt.Errorf("idempotency key belongs to a different attempt transition: %s", divergence))
			}
			record = existing
			return nil
		}
		var ordinal uint64
		if err := transaction.sql.QueryRowContext(
			ctx,
			`SELECT COALESCE(MAX(ordinal), -1) + 1 FROM episode_attempt_transitions WHERE episode_id = ? AND attempt = ?`,
			input.EpisodeID, input.Attempt,
		).Scan(&ordinal); err != nil {
			return classify("allocate episode attempt transition ordinal", err)
		}
		var normalizedFailure any
		if input.NormalizedFailure != nil {
			normalizedFailure = *input.NormalizedFailure
		}
		if _, err := transaction.sql.ExecContext(
			ctx,
			`INSERT INTO episode_attempt_transitions (
				id, episode_id, attempt, ordinal, gate, normalized_failure, rung, outcome,
				idempotency_key, recorded_at_unix_micros,
				routing_rationale_redacted, routing_actor, next_rung, progress_vector_json,
				telemetry_schema_version
			) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			input.ID, input.EpisodeID, input.Attempt, ordinal, input.Gate, normalizedFailure,
			input.Rung, input.Outcome, input.IdempotencyKey, micros,
			input.RoutingRationaleRedacted, input.RoutingActor, input.NextRung, string(progressJSON),
			input.TelemetrySchemaVersion,
		); err != nil {
			return repositoryWriteError("record episode attempt transition", err)
		}
		record = EpisodeAttemptTransition{
			ID: input.ID, EpisodeID: input.EpisodeID, Attempt: input.Attempt, Ordinal: ordinal,
			Gate: input.Gate, NormalizedFailure: input.NormalizedFailure, Rung: input.Rung,
			Outcome: input.Outcome, IdempotencyKey: input.IdempotencyKey, RecordedAt: now,
			RoutingRationaleRedacted: input.RoutingRationaleRedacted,
			RoutingActor:             input.RoutingActor,
			NextRung:                 input.NextRung, ProgressVectorJSON: string(progressJSON),
			TelemetrySchemaVersion: input.TelemetrySchemaVersion,
		}
		return nil
	})
	if err != nil {
		return EpisodeAttemptTransition{}, err
	}
	return record, nil
}

// ListEpisodeAttemptTransitions reads every transition recorded for
// episodeID, ordered by attempt then ordinal.
func (repositories *Repositories) ListEpisodeAttemptTransitions(
	ctx context.Context,
	episodeID domain.EpisodeID,
) ([]EpisodeAttemptTransition, error) {
	if episodeID.IsZero() {
		return nil, errors.New("episode ID must not be empty")
	}
	rows, err := repositories.database.sql.QueryContext(
		ctx, episodeAttemptTransitionSelect+` WHERE episode_id = ? ORDER BY attempt, ordinal`, episodeID,
	)
	if err != nil {
		return nil, classify("list episode attempt transitions", err)
	}
	defer rows.Close()
	return scanEpisodeAttemptTransitions(rows)
}

const episodeAttemptTransitionSelect = `SELECT
	id, episode_id, attempt, ordinal, gate, normalized_failure, rung, outcome,
	idempotency_key, recorded_at_unix_micros, routing_rationale_redacted, routing_actor,
	next_rung, progress_vector_json, telemetry_schema_version
 FROM episode_attempt_transitions`

func findEpisodeAttemptTransitionByIdempotency(
	ctx context.Context,
	queries interface {
		QueryContext(context.Context, string, ...any) (*sql.Rows, error)
	},
	episodeID domain.EpisodeID,
	key string,
) (EpisodeAttemptTransition, bool, error) {
	rows, err := queries.QueryContext(
		ctx, episodeAttemptTransitionSelect+` WHERE episode_id = ? AND idempotency_key = ?`, episodeID, key,
	)
	if err != nil {
		return EpisodeAttemptTransition{}, false, classify("find episode attempt transition by idempotency", err)
	}
	defer rows.Close()
	records, err := scanEpisodeAttemptTransitions(rows)
	if err != nil {
		return EpisodeAttemptTransition{}, false, err
	}
	if len(records) == 0 {
		return EpisodeAttemptTransition{}, false, nil
	}
	return records[0], true, nil
}

func scanEpisodeAttemptTransitions(rows *sql.Rows) ([]EpisodeAttemptTransition, error) {
	var records []EpisodeAttemptTransition
	for rows.Next() {
		var (
			record            EpisodeAttemptTransition
			attempt, ordinal  int64
			normalizedFailure sql.NullString
			outcome           string
			recordedMicros    int64
		)
		if err := rows.Scan(
			&record.ID, &record.EpisodeID, &attempt, &ordinal, &record.Gate, &normalizedFailure,
			&record.Rung, &outcome, &record.IdempotencyKey, &recordedMicros,
			&record.RoutingRationaleRedacted, &record.RoutingActor, &record.NextRung,
			&record.ProgressVectorJSON, &record.TelemetrySchemaVersion,
		); err != nil {
			return nil, classify("scan episode attempt transition", err)
		}
		record.Attempt = uint64(attempt)
		record.Ordinal = uint64(ordinal)
		record.Outcome = EpisodeAttemptOutcome(outcome)
		if normalizedFailure.Valid {
			value := normalizedFailure.String
			record.NormalizedFailure = &value
		}
		record.RecordedAt = repositoryTime(recordedMicros)
		records = append(records, record)
	}
	if err := rows.Err(); err != nil {
		return nil, classify("list episode attempt transitions", err)
	}
	return records, nil
}

// episodeAttemptTransitionDivergence reports the first field on which a
// redelivered attempt transition disagrees with the row already stored under
// its idempotency key, or "" when the two describe the same event (PIPE-148b).
//
// WHY THE WHOLE PAYLOAD AND NOT THREE FIELDS.
//
// This comparison used to check ID, Attempt and Outcome, which are the fields
// that make two transitions obviously different. The fields it did not check
// are the ones that carry the MEANING: Gate says which check sent the attempt
// back, Rung says what it was running on, NormalizedFailure says why, NextRung
// says where it went, and the progress vector says how far it got.
//
// A redelivery that agrees on the three checked fields and disagrees on any of
// the rest was silently accepted, returning the OLD row -- so the caller
// believed its record had been stored, and MEM-002's telemetry kept the earlier
// story. That is worse than a lost write: the attempt-death and routing
// analyses built on this table would be answering questions from data that
// looks complete and is not.
//
// Idempotency means "this exact event, again". Anything else is a conflict, and
// the sibling boundaries already treat it that way -- FailRepairGroupAttempt
// conflicts on full divergence.
//
// The comparison names the field it tripped on. A bare "conflict" against a
// fourteen-field record leaves the caller to diff it by hand.
func episodeAttemptTransitionDivergence(
	existing EpisodeAttemptTransition,
	input RecordEpisodeAttemptTransition,
	progressJSON []byte,
) string {
	normalizedFailure := ""
	if input.NormalizedFailure != nil {
		normalizedFailure = *input.NormalizedFailure
	}
	existingFailure := ""
	if existing.NormalizedFailure != nil {
		existingFailure = *existing.NormalizedFailure
	}
	for _, field := range []struct {
		name                string
		stored, redelivered string
	}{
		{"id", existing.ID, input.ID},
		{"gate", existing.Gate, input.Gate},
		{"rung", existing.Rung, input.Rung},
		{"outcome", string(existing.Outcome), string(input.Outcome)},
		{"normalized_failure", existingFailure, normalizedFailure},
		{"next_rung", existing.NextRung, input.NextRung},
		{"routing_actor", existing.RoutingActor, input.RoutingActor},
		{"routing_rationale", existing.RoutingRationaleRedacted, input.RoutingRationaleRedacted},
		{"progress_vector", existing.ProgressVectorJSON, string(progressJSON)},
	} {
		if field.stored != field.redelivered {
			return fmt.Sprintf("%s stored %q, redelivered %q",
				field.name, field.stored, field.redelivered)
		}
	}
	if existing.Attempt != input.Attempt {
		return fmt.Sprintf("attempt stored %d, redelivered %d", existing.Attempt, input.Attempt)
	}
	if existing.TelemetrySchemaVersion != input.TelemetrySchemaVersion {
		return fmt.Sprintf("telemetry_schema_version stored %d, redelivered %d",
			existing.TelemetrySchemaVersion, input.TelemetrySchemaVersion)
	}
	return ""
}
