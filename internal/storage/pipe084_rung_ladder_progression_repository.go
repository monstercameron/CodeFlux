package storage

import (
	"context"
	"errors"
	"fmt"
	"time"

	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/pipeline"
)

// RungLadderProgression is one run's PIPE-084 record: the rung the
// difficulty rating predicted, the rung seeding actually started the run on,
// and the rung the run finished on -- so the ladder's own settings can be
// calibrated against what runs actually needed. It is recorded once, at the
// point the run's outcome is known.
type RungLadderProgression struct {
	ID     domain.RungLadderProgressionID
	RunID  domain.RunID
	TaskID domain.TaskID
	// PredictedRung is what the difficulty rating (docs/plan.md §33 "The
	// Rating") forecast before anything was built.
	PredictedRung string
	// SeededRung is the rung the run actually started on, after MEM-024's
	// seeding, MEM-026's approval-rung refusal, and MEM-028's exploration
	// fraction were applied. It may differ from PredictedRung: a wrong
	// prediction still corrects along the ladder's own climb path.
	SeededRung string
	// FinishingRung is the rung the run was on when it stopped, whether it
	// never climbed past the seed, climbed several rungs, or failed before
	// reaching a verdict. It is always the true last rung, never blank and
	// never silently defaulted to SeededRung on a failed run.
	FinishingRung string
	Outcome       domain.RungLadderOutcome
	// RoutingKeyProjectionVersion carries MEM-022's projection version. It is
	// nil until MEM-022 exists; a caller that cannot supply it honestly
	// records nothing rather than a fabricated version.
	RoutingKeyProjectionVersion *string
	// SeedingDisposition carries MEM-028's seeded/exploring flag. It is
	// domain.SeedingDispositionUnknown until MEM-028 exists.
	SeedingDisposition domain.SeedingDisposition
	RecordedAt         time.Time
}

// RecordRungLadderProgression is intent to write one run's PIPE-084 rung
// record.
type RecordRungLadderProgression struct {
	RunID                       domain.RunID
	TaskID                      domain.TaskID
	PredictedRung               string
	SeededRung                  string
	FinishingRung               string
	Outcome                     domain.RungLadderOutcome
	RoutingKeyProjectionVersion *string
	// SeedingDisposition may be left zero, which records
	// domain.SeedingDispositionUnknown -- the honest reading while MEM-028
	// does not exist, rather than a caller guessing "seeded".
	SeedingDisposition domain.SeedingDisposition
}

// RecordRungLadderProgression durably writes one run's rung progression. A
// second call for the same RunID is rejected as ErrConflict: the schema's
// UNIQUE(run_id) and the immutability trigger both exist so a recorded
// finishing rung cannot later be edited to agree with the seed.
func (repositories *Repositories) RecordRungLadderProgression(
	ctx context.Context,
	input RecordRungLadderProgression,
) (RungLadderProgression, error) {
	if input.RunID.IsZero() {
		return RungLadderProgression{}, errors.New("rung ladder progression run ID must not be empty")
	}
	if input.TaskID.IsZero() {
		return RungLadderProgression{}, errors.New("rung ladder progression task ID must not be empty")
	}
	if _, err := pipeline.ParseRung(input.PredictedRung); err != nil {
		return RungLadderProgression{}, fmt.Errorf("predicted rung: %w", err)
	}
	if _, err := pipeline.ParseRung(input.SeededRung); err != nil {
		return RungLadderProgression{}, fmt.Errorf("seeded rung: %w", err)
	}
	// FinishingRung is validated identically to the other two rungs, on
	// every outcome including a failed one: there is no branch here that
	// tolerates an empty or missing value when the run failed, which is what
	// makes "recorded honestly rather than left blank" a property the type
	// system enforces rather than a convention a caller might skip.
	if _, err := pipeline.ParseRung(input.FinishingRung); err != nil {
		return RungLadderProgression{}, fmt.Errorf("finishing rung: %w", err)
	}
	if !input.Outcome.Valid() {
		return RungLadderProgression{}, fmt.Errorf(
			"%q is not a valid rung ladder outcome", input.Outcome)
	}
	disposition := input.SeedingDisposition
	if disposition == "" {
		disposition = domain.SeedingDispositionUnknown
	}
	if !disposition.Valid() {
		return RungLadderProgression{}, fmt.Errorf(
			"%q is not a valid seeding disposition", disposition)
	}
	if input.RoutingKeyProjectionVersion != nil {
		if err := validateBounded(
			"routing key projection version", *input.RoutingKeyProjectionVersion, 255,
		); err != nil {
			return RungLadderProgression{}, err
		}
	}

	id, err := domain.NewRungLadderProgressionID()
	if err != nil {
		return RungLadderProgression{}, err
	}
	now, micros := repositories.timestamp()
	result := RungLadderProgression{
		ID: id, RunID: input.RunID, TaskID: input.TaskID,
		PredictedRung: input.PredictedRung, SeededRung: input.SeededRung,
		FinishingRung: input.FinishingRung, Outcome: input.Outcome,
		RoutingKeyProjectionVersion: input.RoutingKeyProjectionVersion,
		SeedingDisposition:          disposition,
		RecordedAt:                  now,
	}
	err = repositories.database.RunInTransaction(ctx, func(transaction *Transaction) error {
		_, execErr := transaction.sql.ExecContext(
			ctx,
			`INSERT INTO run_rung_ladder_progressions (
				id, run_id, task_id, predicted_rung, seeded_rung, finishing_rung,
				outcome, routing_key_projection_version, seeding_disposition,
				recorded_at_unix_micros
			) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			id, input.RunID, input.TaskID, input.PredictedRung, input.SeededRung,
			input.FinishingRung, string(input.Outcome), input.RoutingKeyProjectionVersion,
			string(disposition), micros,
		)
		return execErr
	})
	if err != nil {
		return RungLadderProgression{}, repositoryWriteError("record rung ladder progression", err)
	}
	return result, nil
}

// RungReachSummary is how often one rung was reached, over a fixture of
// recorded runs, against a candidate ladder to calibrate.
type RungReachSummary struct {
	Rung string
	// RunsFinishedHere counts runs whose FinishingRung is exactly this rung.
	RunsFinishedHere int
	// RunsReached counts runs whose FinishingRung is at least this rung
	// (pipeline.RungAtLeast): the run passed through or landed on this rung
	// on its way to wherever it finished, since the ladder only climbs.
	RunsReached int
}

// ReportRungReachFrequency answers PIPE-084's calibration question -- how
// often each rung of a candidate ladder was reached -- over every recorded
// run. The ladder is supplied by the caller rather than read from settings,
// because the report is calibrating a specific candidate ladder, which may
// be the currently configured one or one being considered.
func (repositories *Repositories) ReportRungReachFrequency(
	ctx context.Context,
	ladder []string,
) ([]RungReachSummary, error) {
	if len(ladder) == 0 {
		return nil, errors.New("cannot report rung reach frequency over an empty ladder")
	}
	rows, err := repositories.database.sql.QueryContext(
		ctx, `SELECT finishing_rung FROM run_rung_ladder_progressions`,
	)
	if err != nil {
		return nil, classify("report rung reach frequency", err)
	}
	defer rows.Close()

	var finishingRungs []string
	for rows.Next() {
		var finishing string
		if scanErr := rows.Scan(&finishing); scanErr != nil {
			return nil, classify("report rung reach frequency", scanErr)
		}
		finishingRungs = append(finishingRungs, finishing)
	}
	if err := rows.Err(); err != nil {
		return nil, classify("report rung reach frequency", err)
	}

	summaries := make([]RungReachSummary, len(ladder))
	for index, rung := range ladder {
		summaries[index] = RungReachSummary{Rung: rung}
	}
	for _, finishing := range finishingRungs {
		for index, rung := range ladder {
			if finishing == rung {
				summaries[index].RunsFinishedHere++
			}
			reached, reachErr := pipeline.RungAtLeast(rung, finishing)
			if reachErr != nil {
				return nil, fmt.Errorf("report rung reach frequency: %w", reachErr)
			}
			if reached {
				summaries[index].RunsReached++
			}
		}
	}
	return summaries, nil
}
