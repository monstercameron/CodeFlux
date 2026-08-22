package storage

import (
	"context"
	"errors"
	"fmt"
	"time"

	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/pipeline"
)

// UnitDifficultyTierOutcome is one decomposition unit's PIPE-090 record: the
// difficulty tier PIPE-086's rubric named it, if any, beside what actually
// happened building it -- so the calibration question can be answered
// directly: of the units rated structural, how many did the cheapest rung
// handle unaided?
type UnitDifficultyTierOutcome struct {
	ID     domain.TierOutcomeID
	RunID  domain.RunID
	TaskID domain.TaskID
	// UnitID names the decomposition unit (the planning graph's own
	// component identity, PIPE-018a).
	UnitID string
	// Tier is nil when this unit's tier was never recorded -- the rating
	// stage did not run, or this write predates it -- and is read back as
	// unknown, never coerced to the most common tier.
	Tier          *string
	StartingRung  string
	FinishingRung string
	// CheapestRung is the run's own configured ladder's cheapest rung,
	// stamped at write time so "did the cheapest rung handle it" always
	// answers against the ladder actually in force for this unit.
	CheapestRung string
	Outcome      domain.RungLadderOutcome
	RecordedAt   time.Time
}

// RecordUnitDifficultyTierOutcome is intent to write one unit's PIPE-090
// tier-outcome record.
type RecordUnitDifficultyTierOutcome struct {
	RunID         domain.RunID
	TaskID        domain.TaskID
	UnitID        string
	Tier          *string
	StartingRung  string
	FinishingRung string
	CheapestRung  string
	Outcome       domain.RungLadderOutcome
}

// RecordUnitDifficultyTierOutcome durably writes one unit's tier-outcome
// record. A second call for the same (RunID, UnitID) is rejected as
// ErrConflict, mirroring RecordRungLadderProgression's one-row-per-run
// immutability, scoped here to one row per unit per run.
func (repositories *Repositories) RecordUnitDifficultyTierOutcome(
	ctx context.Context,
	input RecordUnitDifficultyTierOutcome,
) (UnitDifficultyTierOutcome, error) {
	if input.RunID.IsZero() {
		return UnitDifficultyTierOutcome{}, errors.New("unit tier outcome run ID must not be empty")
	}
	if input.TaskID.IsZero() {
		return UnitDifficultyTierOutcome{}, errors.New("unit tier outcome task ID must not be empty")
	}
	if err := validateBounded("unit ID", input.UnitID, 255); err != nil {
		return UnitDifficultyTierOutcome{}, err
	}
	if input.Tier != nil {
		if err := pipeline.ValidateTier(*input.Tier); err != nil {
			return UnitDifficultyTierOutcome{}, err
		}
	}
	if _, err := pipeline.ParseRung(input.StartingRung); err != nil {
		return UnitDifficultyTierOutcome{}, fmt.Errorf("starting rung: %w", err)
	}
	// FinishingRung is required on every outcome, including a failed one, for
	// the same reason RecordRungLadderProgression requires it: a unit that
	// failed still names the last rung it was actually on.
	if _, err := pipeline.ParseRung(input.FinishingRung); err != nil {
		return UnitDifficultyTierOutcome{}, fmt.Errorf("finishing rung: %w", err)
	}
	if _, err := pipeline.ParseRung(input.CheapestRung); err != nil {
		return UnitDifficultyTierOutcome{}, fmt.Errorf("cheapest rung: %w", err)
	}
	if !input.Outcome.Valid() {
		return UnitDifficultyTierOutcome{}, fmt.Errorf(
			"%q is not a valid rung ladder outcome", input.Outcome)
	}

	id, err := domain.NewTierOutcomeID()
	if err != nil {
		return UnitDifficultyTierOutcome{}, err
	}
	now, micros := repositories.timestamp()
	result := UnitDifficultyTierOutcome{
		ID: id, RunID: input.RunID, TaskID: input.TaskID, UnitID: input.UnitID,
		Tier: input.Tier, StartingRung: input.StartingRung,
		FinishingRung: input.FinishingRung, CheapestRung: input.CheapestRung,
		Outcome: input.Outcome, RecordedAt: now,
	}
	err = repositories.database.RunInTransaction(ctx, func(transaction *Transaction) error {
		_, execErr := transaction.sql.ExecContext(
			ctx,
			`INSERT INTO unit_difficulty_tier_outcomes (
				id, run_id, task_id, unit_id, tier, starting_rung, finishing_rung,
				cheapest_rung, outcome, recorded_at_unix_micros
			) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			id, input.RunID, input.TaskID, input.UnitID, input.Tier,
			input.StartingRung, input.FinishingRung, input.CheapestRung,
			string(input.Outcome), micros,
		)
		return execErr
	})
	if err != nil {
		return UnitDifficultyTierOutcome{}, repositoryWriteError("record unit difficulty tier outcome", err)
	}
	return result, nil
}

// TierUnknown labels the bucket a unit whose tier was never recorded falls
// into. It is never a value written to the tier column -- that column is
// NULL for such a unit -- only the label the report below uses so an unrated
// unit is visibly separate from every named tier rather than silently
// merged into the most common one.
const TierUnknown = "unknown"

// TierCalibrationSummary answers PIPE-090's calibration question for one
// tier bucket: of the units rated this tier, how many did the cheapest rung
// handle unaided -- meaning the unit finished on its own recorded cheapest
// rung, having never escalated, and succeeded there.
type TierCalibrationSummary struct {
	// Tier is one of pipeline.KnownTiers(), or TierUnknown for units whose
	// tier was never recorded.
	Tier                       string
	TotalUnits                 int
	HandledByCheapestRungAlone int
}

// ReportTierCalibration groups every recorded unit-tier outcome by tier,
// counting how many of each were handled by the cheapest rung unaided. A
// unit with no recorded tier is grouped under TierUnknown rather than
// omitted or folded into whichever tier has the most rows, so a nobody
// reading the report can mistake silence for a rating.
func (repositories *Repositories) ReportTierCalibration(
	ctx context.Context,
) ([]TierCalibrationSummary, error) {
	rows, err := repositories.database.sql.QueryContext(
		ctx,
		`SELECT COALESCE(tier, ?), finishing_rung, cheapest_rung, outcome
		 FROM unit_difficulty_tier_outcomes`,
		TierUnknown,
	)
	if err != nil {
		return nil, classify("report tier calibration", err)
	}
	defer rows.Close()

	counts := map[string]*TierCalibrationSummary{}
	var order []string
	for rows.Next() {
		var tier, finishing, cheapest, outcomeRaw string
		if scanErr := rows.Scan(&tier, &finishing, &cheapest, &outcomeRaw); scanErr != nil {
			return nil, classify("report tier calibration", scanErr)
		}
		summary, found := counts[tier]
		if !found {
			summary = &TierCalibrationSummary{Tier: tier}
			counts[tier] = summary
			order = append(order, tier)
		}
		summary.TotalUnits++
		if outcomeRaw == string(domain.RungLadderOutcomeSucceeded) && finishing == cheapest {
			summary.HandledByCheapestRungAlone++
		}
	}
	if err := rows.Err(); err != nil {
		return nil, classify("report tier calibration", err)
	}

	summaries := make([]TierCalibrationSummary, 0, len(order))
	for _, tier := range order {
		summaries = append(summaries, *counts[tier])
	}
	return summaries, nil
}
