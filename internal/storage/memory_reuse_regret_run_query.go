// Package storage: the per-RUN reuse-regret rollup (PIPE-055).
//
// memory_reuse_regret_repository.go's MeasureReuseRegret already rolls one
// PROJECT's recorded regrets up into the distribution that decides whether
// the search surface or capture is the defect (MEM-036). That answers "what
// does this project's history say", which is the right question for
// choosing a fix. It is the wrong question for a run summary, which needs
// to say what THIS run's own regret count was, beside THIS run's own skip
// ratio (see internal/coordinator's pipe055_run_regret_summary.go) --
// exactly the scope PIPE-055's ticket text asks for.
package storage

import (
	"context"
	"errors"

	"codeflux.dev/codeflux/internal/domain"
)

// MeasureReuseRegretForRun rolls up one run's own recorded regret
// classifications, scoped to (task, run) rather than to the whole project.
// It decides nothing new: the same two classifications MeasureReuseRegret
// already counts, counted over a narrower row set.
func (repositories *Repositories) MeasureReuseRegretForRun(
	ctx context.Context,
	taskID domain.TaskID,
	runID domain.RunID,
) (ReuseRegretMeasurement, error) {
	if taskID.IsZero() {
		return ReuseRegretMeasurement{}, errors.New("task ID must not be empty")
	}
	if runID.IsZero() {
		return ReuseRegretMeasurement{}, errors.New("run ID must not be empty")
	}
	var measurement ReuseRegretMeasurement
	if err := repositories.database.sql.QueryRowContext(
		ctx,
		`SELECT
		   COALESCE(SUM(CASE WHEN classification = 'recall-miss' THEN 1 ELSE 0 END), 0),
		   COALESCE(SUM(CASE WHEN classification = 'registry-gap' THEN 1 ELSE 0 END), 0),
		   COUNT(DISTINCT run_id)
		 FROM memory_reuse_regrets WHERE task_id = ? AND run_id = ?`,
		taskID, runID,
	).Scan(&measurement.RecallMisses, &measurement.RegistryGaps, &measurement.RunsWithRegrets); err != nil {
		return ReuseRegretMeasurement{}, classify("measure reuse regret for run", err)
	}
	return measurement, nil
}
