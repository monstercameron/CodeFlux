// Package storage: the reuse-regret record and its per-project rollup
// (MEM-036).
//
// internal/coordinator's classifyReuseRegret already decides, for every
// produced declaration a run WROTE rather than reused, whether the atom
// registry held a matching contract hash and recall's search missed it
// (recall-miss) or the registry never held it (registry-gap). It wrote that
// into per-run stage evidence and nowhere else, so the distribution across runs
// -- the thing that says which of two very different fixes is the real one --
// could not be read.
//
// This file is the durable record and the bounded rollup. It decides nothing:
// the classification is computed upstream, and MeasureReuseRegret only counts
// what was recorded, never inferring a classification it was not given.
package storage

import (
	"context"
	"errors"

	"codeflux.dev/codeflux/internal/domain"
)

// ReuseRegretClassification names why a produced declaration was written
// instead of reused.
type ReuseRegretClassification string

const (
	// ReuseRegretRecallMiss: the registry held a matching contract hash and
	// recall's own artifact-based search did not find it. The search surface is
	// the defect, and widening discovery is the fix.
	ReuseRegretRecallMiss ReuseRegretClassification = "recall-miss"
	// ReuseRegretRegistryGap: the registry did not hold it. Capture is the
	// defect, and widening discovery would be wasted work.
	ReuseRegretRegistryGap ReuseRegretClassification = "registry-gap"
)

// IsValid reports whether the classification is one of the two declared values.
func (value ReuseRegretClassification) IsValid() bool {
	return value == ReuseRegretRecallMiss || value == ReuseRegretRegistryGap
}

// RecordReuseRegrets is one run's complete regret set.
type RecordReuseRegrets struct {
	ProjectID domain.ProjectID
	TaskID    domain.TaskID
	RunID     domain.RunID
	// Regrets maps a produced declaration name to its classification, exactly
	// as classifyReuseRegret returned it.
	Regrets map[string]ReuseRegretClassification
}

// ReuseRegretMeasurement is the bounded per-project rollup.
//
// RunsWithRegrets is carried alongside the two counts because a rate over
// declarations and a rate over runs answer different questions, and one run
// that wrote forty declarations should not read like forty runs that each
// missed one.
type ReuseRegretMeasurement struct {
	RecallMisses    int
	RegistryGaps    int
	RunsWithRegrets int
}

// Total returns every recorded regret.
func (value ReuseRegretMeasurement) Total() int {
	return value.RecallMisses + value.RegistryGaps
}

// Answered reports whether any regret has been recorded at all.
//
// Deliberately explicit rather than left to a zero Total: "no regrets recorded"
// and "recall never missed" are different facts, and reporting the second when
// only the first is true would be exactly the false-confidence this measurement
// exists to remove. A caller must be able to say "unanswered" (MEM-036).
func (value ReuseRegretMeasurement) Answered() bool {
	return value.Total() > 0
}

// DominantClassification names which defect the recorded distribution points
// at, or false when the measurement cannot discriminate.
//
// It refuses to answer on a tie or on no data at all, because the whole point
// of the measurement is to choose between two pieces of work: a coin flip
// dressed as a verdict is worse than an honest "not yet".
func (value ReuseRegretMeasurement) DominantClassification() (ReuseRegretClassification, bool) {
	switch {
	case !value.Answered():
		return "", false
	case value.RecallMisses > value.RegistryGaps:
		return ReuseRegretRecallMiss, true
	case value.RegistryGaps > value.RecallMisses:
		return ReuseRegretRegistryGap, true
	default:
		return "", false
	}
}

// RecordReuseRegrets durably records one run's regret classifications.
//
// An empty Regrets map is a legitimate, meaningful input -- a run that reused
// everything it needed has no regrets -- and writes nothing rather than
// erroring, so a caller does not have to special-case its own success.
func (repositories *Repositories) RecordReuseRegrets(
	ctx context.Context,
	input RecordReuseRegrets,
) error {
	switch {
	case input.ProjectID.IsZero():
		return errors.New("project ID must not be empty")
	case input.TaskID.IsZero():
		return errors.New("task ID must not be empty")
	case input.RunID.IsZero():
		return errors.New("run ID must not be empty")
	}
	for name, classification := range input.Regrets {
		if name == "" {
			return errors.New("reuse regret declaration name must not be empty")
		}
		if !classification.IsValid() {
			return errors.New("reuse regret classification must be recall-miss or registry-gap")
		}
	}
	if len(input.Regrets) == 0 {
		return nil
	}
	_, micros := repositories.timestamp()
	return repositories.database.RunInTransaction(ctx, func(transaction *Transaction) error {
		for name, classification := range input.Regrets {
			if _, err := transaction.sql.ExecContext(
				ctx,
				`INSERT OR IGNORE INTO memory_reuse_regrets
				 (project_id, task_id, run_id, declaration_name, classification, recorded_at_unix_micros)
				 VALUES (?, ?, ?, ?, ?, ?)`,
				input.ProjectID, input.TaskID, input.RunID, name, string(classification), micros,
			); err != nil {
				return repositoryWriteError("record reuse regret", err)
			}
		}
		return nil
	})
}

// MeasureReuseRegret rolls one project's recorded regrets up into the
// distribution that decides whether the search surface or capture is the
// defect (MEM-036).
func (repositories *Repositories) MeasureReuseRegret(
	ctx context.Context,
	projectID domain.ProjectID,
) (ReuseRegretMeasurement, error) {
	if projectID.IsZero() {
		return ReuseRegretMeasurement{}, errors.New("project ID must not be empty")
	}
	var measurement ReuseRegretMeasurement
	if err := repositories.database.sql.QueryRowContext(
		ctx,
		`SELECT
		   COALESCE(SUM(CASE WHEN classification = 'recall-miss' THEN 1 ELSE 0 END), 0),
		   COALESCE(SUM(CASE WHEN classification = 'registry-gap' THEN 1 ELSE 0 END), 0),
		   COUNT(DISTINCT run_id)
		 FROM memory_reuse_regrets WHERE project_id = ?`,
		projectID,
	).Scan(&measurement.RecallMisses, &measurement.RegistryGaps, &measurement.RunsWithRegrets); err != nil {
		return ReuseRegretMeasurement{}, classify("measure reuse regret", err)
	}
	return measurement, nil
}
