package storage

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"codeflux.dev/codeflux/internal/domain"
)

type ProjectLessonKeyObservation struct {
	ID                string
	ProjectID         domain.ProjectID
	LessonKey         string
	MemoryRevision    domain.MemoryArtifactRevisionID
	ClassifierVersion string
	StatementHash     string
	TaskID            domain.TaskID
	Action            string
	Ordinal           uint64
	SupersedesID      *string
	CreatedAt         time.Time
	// ObservedRung is the model rung the failure class that produced this
	// observation was running on, written model:effort, or empty when the
	// observation predates the column. It powers the smart escalation
	// bypass: a later run stalling on the same lesson key jumps past rungs
	// this class was already observed failing at.
	ObservedRung string
}

type RecordProjectLessonKeyObservation struct {
	ID                string
	ProjectID         domain.ProjectID
	LessonKey         string
	MemoryRevision    domain.MemoryArtifactRevisionID
	ClassifierVersion string
	StatementHash     string
	TaskID            domain.TaskID
	Action            string
	ObservedRung      string
}

func (repositories *Repositories) LatestProjectLessonKeyObservation(
	ctx context.Context, projectID domain.ProjectID, lessonKey string,
) (ProjectLessonKeyObservation, bool, error) {
	if projectID.IsZero() || lessonKey == "" {
		return ProjectLessonKeyObservation{}, false, nil
	}
	row := repositories.database.sql.QueryRowContext(ctx,
		projectLessonKeySelect+` WHERE project_id = ? AND lesson_key = ? ORDER BY ordinal DESC LIMIT 1`,
		projectID, lessonKey)
	record, err := scanProjectLessonKeyObservation(row)
	if errors.Is(err, sql.ErrNoRows) {
		return ProjectLessonKeyObservation{}, false, nil
	}
	return record, err == nil, classify("read latest project lesson key", err)
}

func (repositories *Repositories) RecordProjectLessonKeyObservation(
	ctx context.Context, input RecordProjectLessonKeyObservation,
) (ProjectLessonKeyObservation, error) {
	if input.ID == "" || input.ProjectID.IsZero() || input.MemoryRevision.IsZero() || input.TaskID.IsZero() {
		return ProjectLessonKeyObservation{}, errors.New("project lesson key observation identity is incomplete")
	}
	if err := validateBounded("project lesson key", input.LessonKey, 255); err != nil {
		return ProjectLessonKeyObservation{}, err
	}
	if err := validateBounded("project lesson classifier version", input.ClassifierVersion, 64); err != nil {
		return ProjectLessonKeyObservation{}, err
	}
	if !validSHA256(input.StatementHash) {
		return ProjectLessonKeyObservation{}, errors.New("project lesson statement hash must be lowercase SHA-256")
	}
	if input.Action != "created" && input.Action != "reconfirmed" && input.Action != "reformulated" {
		return ProjectLessonKeyObservation{}, errors.New("project lesson key action is not declared")
	}
	if err := validateBounded("project lesson observed rung", input.ObservedRung, 80); err != nil {
		return ProjectLessonKeyObservation{}, err
	}
	now, micros := repositories.timestamp()
	var record ProjectLessonKeyObservation
	err := repositories.database.RunInTransaction(ctx, func(transaction *Transaction) error {
		row := transaction.sql.QueryRowContext(ctx,
			projectLessonKeySelect+` WHERE project_id = ? AND lesson_key = ? ORDER BY ordinal DESC LIMIT 1`,
			input.ProjectID, input.LessonKey)
		latest, latestErr := scanProjectLessonKeyObservation(row)
		found := latestErr == nil
		if latestErr != nil && !errors.Is(latestErr, sql.ErrNoRows) {
			return classify("read project lesson key predecessor", latestErr)
		}
		ordinal := uint64(1)
		var supersedes any
		if found {
			ordinal = latest.Ordinal + 1
			supersedes = latest.ID
		}
		if input.Action == "created" && found {
			return errors.New("created project lesson key already has a predecessor")
		}
		if input.Action != "created" && !found {
			return errors.New("project lesson key action requires a predecessor")
		}
		if _, err := transaction.sql.ExecContext(ctx,
			`INSERT INTO project_lesson_key_observations (
			 id, project_id, lesson_key, memory_revision_id, classifier_version,
			 statement_hash, task_id, action, ordinal, supersedes_observation_id,
			 created_at_unix_micros, observed_rung
			) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			input.ID, input.ProjectID, input.LessonKey, input.MemoryRevision,
			input.ClassifierVersion, input.StatementHash, input.TaskID, input.Action,
			ordinal, supersedes, micros, input.ObservedRung); err != nil {
			return repositoryWriteError("record project lesson key observation", err)
		}
		record = ProjectLessonKeyObservation{
			ID: input.ID, ProjectID: input.ProjectID, LessonKey: input.LessonKey,
			MemoryRevision: input.MemoryRevision, ClassifierVersion: input.ClassifierVersion,
			StatementHash: input.StatementHash, TaskID: input.TaskID, Action: input.Action,
			Ordinal: ordinal, CreatedAt: now, ObservedRung: input.ObservedRung,
		}
		if found {
			value := latest.ID
			record.SupersedesID = &value
		}
		return nil
	})
	return record, err
}

const projectLessonKeySelect = `SELECT id, project_id, lesson_key,
 memory_revision_id, classifier_version, statement_hash, task_id, action,
 ordinal, supersedes_observation_id, created_at_unix_micros, observed_rung
 FROM project_lesson_key_observations`

func scanProjectLessonKeyObservation(row rowScanner) (ProjectLessonKeyObservation, error) {
	var record ProjectLessonKeyObservation
	var ordinal, micros int64
	var supersedes sql.NullString
	err := row.Scan(&record.ID, &record.ProjectID, &record.LessonKey,
		&record.MemoryRevision, &record.ClassifierVersion, &record.StatementHash,
		&record.TaskID, &record.Action, &ordinal, &supersedes, &micros,
		&record.ObservedRung)
	if err != nil {
		return ProjectLessonKeyObservation{}, err
	}
	record.Ordinal = uint64(ordinal)
	record.CreatedAt = time.UnixMicro(micros).UTC()
	if supersedes.Valid {
		record.SupersedesID = &supersedes.String
	}
	return record, nil
}
