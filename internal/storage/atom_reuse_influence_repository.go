package storage

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"codeflux.dev/codeflux/internal/atomdoc"
	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/retrievalgate"
)

// AtomReuseInfluence is the explicit disposition of one admitted atom
// revision that pre-work recall presented to an episode.
type AtomReuseInfluence struct {
	ID                    string
	EpisodeID             domain.EpisodeID
	RevisionID            atomdoc.DocumentationRevisionID
	Action                retrievalgate.AgentInfluenceAction
	JustificationRedacted string
	IdempotencyKey        string
	RecordedAt            time.Time
}

type RecordAtomReuseInfluence struct {
	ID                    string
	EpisodeID             domain.EpisodeID
	RevisionID            atomdoc.DocumentationRevisionID
	Action                retrievalgate.AgentInfluenceAction
	JustificationRedacted string
	IdempotencyKey        string
}

// RecordAtomReuseInfluence records only an explicit used, adapted, or rejected
// report. The migration's project-boundary trigger prevents a caller from
// attributing another project's atom to this episode.
func (repositories *Repositories) RecordAtomReuseInfluence(
	ctx context.Context,
	input RecordAtomReuseInfluence,
) (AtomReuseInfluence, error) {
	switch {
	case input.ID == "":
		return AtomReuseInfluence{}, errors.New("atom reuse influence ID must not be empty")
	case input.EpisodeID.IsZero():
		return AtomReuseInfluence{}, errors.New("episode ID must not be empty")
	case input.RevisionID.IsZero():
		return AtomReuseInfluence{}, errors.New("atom documentation revision ID must not be empty")
	case input.Action != retrievalgate.AgentInfluenceActionUsed &&
		input.Action != retrievalgate.AgentInfluenceActionAdapted &&
		input.Action != retrievalgate.AgentInfluenceActionRejected:
		return AtomReuseInfluence{}, errors.New("atom reuse influence action is not declared")
	}
	if err := validateBounded("atom reuse influence justification", input.JustificationRedacted, 2048); err != nil {
		return AtomReuseInfluence{}, err
	}
	if err := validateBounded("atom reuse influence idempotency key", input.IdempotencyKey, 255); err != nil {
		return AtomReuseInfluence{}, err
	}

	now, micros := repositories.timestamp()
	var result AtomReuseInfluence
	err := repositories.database.RunInTransaction(ctx, func(transaction *Transaction) error {
		existing, found, err := findAtomReuseInfluenceByIdempotency(
			ctx, transaction.sql, input.EpisodeID, input.IdempotencyKey)
		if err != nil {
			return err
		}
		if found {
			if existing.ID != input.ID || existing.RevisionID != input.RevisionID || existing.Action != input.Action {
				return typedError(ErrConflict, "record atom reuse influence",
					errors.New("idempotency key belongs to a different atom influence record"))
			}
			result = existing
			return nil
		}
		_, err = transaction.sql.ExecContext(ctx, `INSERT INTO atom_reuse_influence_events (
			id, episode_id, atom_documentation_revision_id, action,
			justification_redacted, idempotency_key, recorded_at_unix_micros
		) VALUES (?, ?, ?, ?, ?, ?, ?)`, input.ID, input.EpisodeID.String(),
			input.RevisionID.String(), string(input.Action), input.JustificationRedacted,
			input.IdempotencyKey, micros)
		if err != nil {
			return repositoryWriteError("record atom reuse influence", err)
		}
		result = AtomReuseInfluence{
			ID: input.ID, EpisodeID: input.EpisodeID, RevisionID: input.RevisionID,
			Action: input.Action, JustificationRedacted: input.JustificationRedacted,
			IdempotencyKey: input.IdempotencyKey, RecordedAt: now,
		}
		return nil
	})
	if err != nil {
		return AtomReuseInfluence{}, err
	}
	return result, nil
}

func (repositories *Repositories) ListAtomReuseInfluenceByEpisode(
	ctx context.Context, episodeID domain.EpisodeID,
) ([]AtomReuseInfluence, error) {
	if episodeID.IsZero() {
		return nil, errors.New("episode ID must not be empty")
	}
	rows, err := repositories.database.sql.QueryContext(ctx,
		atomReuseInfluenceSelect+` WHERE episode_id = ? ORDER BY recorded_at_unix_micros, id`,
		episodeID.String())
	if err != nil {
		return nil, classify("list atom reuse influence", err)
	}
	defer rows.Close()
	return scanAtomReuseInfluence(rows)
}

const atomReuseInfluenceSelect = `SELECT id, episode_id,
	atom_documentation_revision_id, action, justification_redacted,
	idempotency_key, recorded_at_unix_micros FROM atom_reuse_influence_events`

func findAtomReuseInfluenceByIdempotency(
	ctx context.Context,
	queries interface {
		QueryContext(context.Context, string, ...any) (*sql.Rows, error)
	},
	episodeID domain.EpisodeID,
	key string,
) (AtomReuseInfluence, bool, error) {
	rows, err := queries.QueryContext(ctx,
		atomReuseInfluenceSelect+` WHERE episode_id = ? AND idempotency_key = ?`,
		episodeID.String(), key)
	if err != nil {
		return AtomReuseInfluence{}, false, classify("find atom reuse influence", err)
	}
	defer rows.Close()
	items, err := scanAtomReuseInfluence(rows)
	if err != nil {
		return AtomReuseInfluence{}, false, err
	}
	if len(items) == 0 {
		return AtomReuseInfluence{}, false, nil
	}
	return items[0], true, nil
}

func scanAtomReuseInfluence(rows *sql.Rows) ([]AtomReuseInfluence, error) {
	var result []AtomReuseInfluence
	for rows.Next() {
		var item AtomReuseInfluence
		var episodeID, revisionID, action string
		var recordedMicros int64
		if err := rows.Scan(&item.ID, &episodeID, &revisionID, &action,
			&item.JustificationRedacted, &item.IdempotencyKey, &recordedMicros); err != nil {
			return nil, classify("scan atom reuse influence", err)
		}
		parsedEpisode, err := domain.ParseEpisodeID(episodeID)
		if err != nil {
			return nil, err
		}
		parsedRevision, err := atomdoc.ParseDocumentationRevisionID(revisionID)
		if err != nil {
			return nil, err
		}
		item.EpisodeID = parsedEpisode
		item.RevisionID = parsedRevision
		item.Action = retrievalgate.AgentInfluenceAction(action)
		item.RecordedAt = time.UnixMicro(recordedMicros).UTC()
		result = append(result, item)
	}
	if err := rows.Err(); err != nil {
		return nil, classify("scan atom reuse influence", err)
	}
	return result, nil
}
