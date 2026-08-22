package storage

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	"codeflux.dev/codeflux/internal/domain"
)

// PipelineEpochKindRecord is one durable, typed classification of what a
// pipeline epoch/attempt row IS for -- planning boundary, coding model,
// validation, repair, or recovery -- recorded once at creation
// (R36-SPINE-010).
type PipelineEpochKindRecord struct {
	SubjectKind domain.PipelineEpochSubjectKind
	SubjectID   string
	TaskID      domain.TaskID
	Kind        domain.PipelineEpochKind
	RecordedAt  time.Time
}

// RecordPipelineEpochKind declares intent to persist the kind of one
// pipeline epoch/attempt row, alongside whichever of the five existing
// mechanisms just minted it.
type RecordPipelineEpochKind struct {
	SubjectKind domain.PipelineEpochSubjectKind
	SubjectID   string
	TaskID      domain.TaskID
	Kind        domain.PipelineEpochKind
}

// RecordPipelineEpochKind persists input exactly once per (SubjectKind,
// SubjectID).
//
// A retry naming the same subject with an identical Kind is idempotent and
// returns the already-recorded row: the table is immutable by trigger, so a
// second identical call can only be observing what the first one wrote. A
// retry that disagrees about TaskID or Kind is refused with a typed
// ErrConflict rather than silently reclassifying a row that was already
// classified -- a kind fixed at creation and never guessed also means never
// silently changed.
func (repositories *Repositories) RecordPipelineEpochKind(
	ctx context.Context,
	input RecordPipelineEpochKind,
) (PipelineEpochKindRecord, error) {
	if !input.SubjectKind.IsValid() {
		return PipelineEpochKindRecord{}, errors.New("pipeline epoch subject kind is not one of the declared subjects")
	}
	if strings.TrimSpace(input.SubjectID) == "" || input.SubjectID != strings.TrimSpace(input.SubjectID) ||
		len(input.SubjectID) > 255 {
		return PipelineEpochKindRecord{}, errors.New("pipeline epoch subject ID is invalid")
	}
	if input.TaskID.IsZero() {
		return PipelineEpochKindRecord{}, errors.New("pipeline epoch task ID is required")
	}
	if !input.Kind.IsValid() {
		return PipelineEpochKindRecord{}, errors.New(
			"pipeline epoch kind must be one of the five declared creation kinds; unknown may never be asserted")
	}

	now, micros := repositories.timestamp()
	var result PipelineEpochKindRecord
	err := repositories.database.RunInTransaction(ctx, func(transaction *Transaction) error {
		existing, found, findErr := findPipelineEpochKind(
			ctx, transaction.sql, input.SubjectKind, input.SubjectID,
		)
		if findErr != nil {
			return findErr
		}
		if found {
			if existing.TaskID != input.TaskID || existing.Kind != input.Kind {
				return typedError(
					ErrConflict, "record pipeline epoch kind",
					errors.New("this subject already has a different recorded kind"),
				)
			}
			result = existing
			return nil
		}
		if _, execErr := transaction.sql.ExecContext(
			ctx,
			`INSERT INTO pipeline_epoch_kinds (
				subject_kind, subject_id, task_id, kind, recorded_at_unix_micros
			) VALUES (?, ?, ?, ?, ?)`,
			input.SubjectKind, input.SubjectID, input.TaskID, input.Kind, micros,
		); execErr != nil {
			return repositoryWriteError("record pipeline epoch kind", execErr)
		}
		result = PipelineEpochKindRecord{
			SubjectKind: input.SubjectKind, SubjectID: input.SubjectID,
			TaskID: input.TaskID, Kind: input.Kind, RecordedAt: now,
		}
		return nil
	})
	if err != nil {
		return PipelineEpochKindRecord{}, err
	}
	return result, nil
}

// GetPipelineEpochKind returns the recorded kind for one subject.
//
// A subject with no row -- a legacy row minted before this seam existed, or
// one whose creation call site has not yet been wired to record into it --
// reads back as (domain.PipelineEpochKindUnknown, false, nil): no error, and
// specifically no attempt to guess a kind from the subject's own shape or
// its neighbors. That is the entire point of this function existing: a
// legacy row reads as unknown, never as a guess.
func (repositories *Repositories) GetPipelineEpochKind(
	ctx context.Context,
	subjectKind domain.PipelineEpochSubjectKind,
	subjectID string,
) (domain.PipelineEpochKind, bool, error) {
	if !subjectKind.IsValid() || strings.TrimSpace(subjectID) == "" {
		return domain.PipelineEpochKindUnknown, false, errors.New("pipeline epoch subject is invalid")
	}
	record, found, err := findPipelineEpochKind(ctx, repositories.database.sql, subjectKind, subjectID)
	if err != nil {
		return domain.PipelineEpochKindUnknown, false, err
	}
	if !found {
		return domain.PipelineEpochKindUnknown, false, nil
	}
	return record.Kind, true, nil
}

func findPipelineEpochKind(
	ctx context.Context,
	queries acceptanceQuerier,
	subjectKind domain.PipelineEpochSubjectKind,
	subjectID string,
) (PipelineEpochKindRecord, bool, error) {
	row := queries.QueryRowContext(
		ctx,
		`SELECT task_id, kind, recorded_at_unix_micros
		 FROM pipeline_epoch_kinds WHERE subject_kind = ? AND subject_id = ?`,
		subjectKind, subjectID,
	)
	var value PipelineEpochKindRecord
	var micros int64
	err := row.Scan(&value.TaskID, &value.Kind, &micros)
	if errors.Is(err, sql.ErrNoRows) {
		return PipelineEpochKindRecord{}, false, nil
	}
	if err != nil {
		return PipelineEpochKindRecord{}, false, classify("get pipeline epoch kind", err)
	}
	value.SubjectKind = subjectKind
	value.SubjectID = subjectID
	value.RecordedAt = repositoryTime(micros)
	return value, true, nil
}
