package storage

import (
	"context"
	"errors"
	"testing"

	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/pipeline"
)

func createPIPE090TestRun(
	t *testing.T,
	repositories *Repositories,
	taskID domain.TaskID,
	idempotencyKey string,
) domain.RunID {
	t.Helper()
	runID, err := domain.NewRunID()
	if err != nil {
		t.Fatal(err)
	}
	var existing int
	if err := repositories.database.sql.QueryRowContext(
		context.Background(), `SELECT COUNT(*) FROM runs WHERE task_id = ?`, taskID,
	).Scan(&existing); err != nil {
		t.Fatal(err)
	}
	if _, err := repositories.database.sql.ExecContext(
		context.Background(),
		`INSERT INTO runs (
			id, task_id, state, attempt, task_revision, idempotency_key,
			created_at_unix_micros, updated_at_unix_micros
		) VALUES (?, ?, ?, ?, 0, ?, 1, 1)`,
		runID, taskID, string(domain.RunStateRunning), existing+1, idempotencyKey,
	); err != nil {
		t.Fatal(err)
	}
	return runID
}

func tierPtr(tier string) *string { return &tier }

func TestPIPE090_RecordsAUnitsTierAgainstItsOutcome(t *testing.T) {
	repositories, task := createTaskFixture(t, 9000)
	runID := createPIPE090TestRun(t, repositories, task.ID, "pipe090-basic")
	ladder := pipeline.DefaultLadder()

	outcome, err := repositories.RecordUnitDifficultyTierOutcome(t.Context(), RecordUnitDifficultyTierOutcome{
		RunID: runID, TaskID: task.ID, UnitID: "unit-1",
		Tier:         tierPtr(pipeline.TierStructural),
		StartingRung: ladder[2], FinishingRung: ladder[2], CheapestRung: ladder[0],
		Outcome: domain.RungLadderOutcomeSucceeded,
	})
	if err != nil {
		t.Fatal(err)
	}
	if outcome.Tier == nil || *outcome.Tier != pipeline.TierStructural {
		t.Fatalf("tier = %v, want %q", outcome.Tier, pipeline.TierStructural)
	}
	if outcome.UnitID != "unit-1" {
		t.Fatalf("unit ID = %q, want unit-1", outcome.UnitID)
	}
}

func TestPIPE090_RecordUnitDifficultyTierOutcomeRejectsAnUnknownTier(t *testing.T) {
	repositories, task := createTaskFixture(t, 9010)
	runID := createPIPE090TestRun(t, repositories, task.ID, "pipe090-bad-tier")
	ladder := pipeline.DefaultLadder()

	_, err := repositories.RecordUnitDifficultyTierOutcome(t.Context(), RecordUnitDifficultyTierOutcome{
		RunID: runID, TaskID: task.ID, UnitID: "unit-1",
		Tier:         tierPtr("legendary"),
		StartingRung: ladder[0], FinishingRung: ladder[0], CheapestRung: ladder[0],
		Outcome: domain.RungLadderOutcomeSucceeded,
	})
	if err == nil {
		t.Fatal("want an error for an unknown tier, got nil")
	}
}

func TestPIPE090_RecordUnitDifficultyTierOutcomeRejectsAnEmptyFinishingRung(t *testing.T) {
	repositories, task := createTaskFixture(t, 9020)
	runID := createPIPE090TestRun(t, repositories, task.ID, "pipe090-blank-finish")
	ladder := pipeline.DefaultLadder()

	_, err := repositories.RecordUnitDifficultyTierOutcome(t.Context(), RecordUnitDifficultyTierOutcome{
		RunID: runID, TaskID: task.ID, UnitID: "unit-1",
		Tier:         tierPtr(pipeline.TierDirect),
		StartingRung: ladder[0], FinishingRung: "", CheapestRung: ladder[0],
		Outcome: domain.RungLadderOutcomeFailed,
	})
	if err == nil {
		t.Fatal("want an error recording a blank finishing rung, got nil")
	}
}

func TestPIPE090_RecordUnitDifficultyTierOutcomeAllowsANilTierForAnUnratedUnit(t *testing.T) {
	repositories, task := createTaskFixture(t, 9030)
	runID := createPIPE090TestRun(t, repositories, task.ID, "pipe090-nil-tier")
	ladder := pipeline.DefaultLadder()

	outcome, err := repositories.RecordUnitDifficultyTierOutcome(t.Context(), RecordUnitDifficultyTierOutcome{
		RunID: runID, TaskID: task.ID, UnitID: "unit-1",
		Tier:          nil,
		StartingRung:  ladder[0],
		FinishingRung: ladder[0],
		CheapestRung:  ladder[0],
		Outcome:       domain.RungLadderOutcomeSucceeded,
	})
	if err != nil {
		t.Fatal(err)
	}
	if outcome.Tier != nil {
		t.Fatalf("tier = %v, want nil for an unrated unit", outcome.Tier)
	}
}

func TestPIPE090_RecordUnitDifficultyTierOutcomeRejectsASecondRowForTheSameUnit(t *testing.T) {
	repositories, task := createTaskFixture(t, 9040)
	runID := createPIPE090TestRun(t, repositories, task.ID, "pipe090-duplicate")
	ladder := pipeline.DefaultLadder()
	first := RecordUnitDifficultyTierOutcome{
		RunID: runID, TaskID: task.ID, UnitID: "unit-1",
		Tier:         tierPtr(pipeline.TierDirect),
		StartingRung: ladder[0], FinishingRung: ladder[0], CheapestRung: ladder[0],
		Outcome: domain.RungLadderOutcomeSucceeded,
	}
	if _, err := repositories.RecordUnitDifficultyTierOutcome(t.Context(), first); err != nil {
		t.Fatal(err)
	}
	_, err := repositories.RecordUnitDifficultyTierOutcome(t.Context(), first)
	if !errors.Is(err, ErrConflict) {
		t.Fatalf("second record for the same (run, unit) = %v, want ErrConflict", err)
	}
}

// TestPIPE090_ReportTierCalibrationAnswersTheStructuralQuestionOverAKnownFixture
// is the discriminating fixture for the ticket's calibration question: of
// the units rated structural, how many did the cheapest rung handle
// unaided? Six units:
//
//	1: structural, cheapest=rung0, finished=rung0, succeeded  -> unaided
//	2: structural, cheapest=rung0, finished=rung1, succeeded  -> escalated, not unaided
//	3: structural, cheapest=rung0, finished=rung0, FAILED     -> not unaided (must succeed)
//	4: structural, cheapest=rung0, finished=rung0, succeeded  -> unaided
//	5: direct,     cheapest=rung0, finished=rung0, succeeded  -> a different tier entirely
//	6: no tier recorded (nil)                                  -> must land under "unknown",
//	   never silently folded into structural even though structural is the
//	   most common recorded tier in this fixture
//
// Expected: structural{total: 4, unaided: 2}; direct{total: 1, unaided: 1};
// unknown{total: 1}.
func TestPIPE090_ReportTierCalibrationAnswersTheStructuralQuestionOverAKnownFixture(t *testing.T) {
	repositories, task := createTaskFixture(t, 9050)
	ladder := pipeline.DefaultLadder()

	record := func(unitID string, tier *string, finishing string, outcome domain.RungLadderOutcome) {
		t.Helper()
		runID := createPIPE090TestRun(t, repositories, task.ID, "pipe090-calibration-"+unitID)
		if _, err := repositories.RecordUnitDifficultyTierOutcome(t.Context(), RecordUnitDifficultyTierOutcome{
			RunID: runID, TaskID: task.ID, UnitID: unitID,
			Tier: tier, StartingRung: ladder[0], FinishingRung: finishing, CheapestRung: ladder[0],
			Outcome: outcome,
		}); err != nil {
			t.Fatal(err)
		}
	}
	record("unit-1", tierPtr(pipeline.TierStructural), ladder[0], domain.RungLadderOutcomeSucceeded)
	record("unit-2", tierPtr(pipeline.TierStructural), ladder[1], domain.RungLadderOutcomeSucceeded)
	record("unit-3", tierPtr(pipeline.TierStructural), ladder[0], domain.RungLadderOutcomeFailed)
	record("unit-4", tierPtr(pipeline.TierStructural), ladder[0], domain.RungLadderOutcomeSucceeded)
	record("unit-5", tierPtr(pipeline.TierDirect), ladder[0], domain.RungLadderOutcomeSucceeded)
	record("unit-6", nil, ladder[0], domain.RungLadderOutcomeSucceeded)

	summaries, err := repositories.ReportTierCalibration(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	byTier := map[string]TierCalibrationSummary{}
	for _, summary := range summaries {
		byTier[summary.Tier] = summary
	}

	structural, found := byTier[pipeline.TierStructural]
	if !found {
		t.Fatalf("no structural bucket in %#v", summaries)
	}
	if structural.TotalUnits != 4 {
		t.Fatalf("structural total = %d, want 4", structural.TotalUnits)
	}
	if structural.HandledByCheapestRungAlone != 2 {
		t.Fatalf("structural handled unaided = %d, want 2 (unit-1 and unit-4)", structural.HandledByCheapestRungAlone)
	}

	direct, found := byTier[pipeline.TierDirect]
	if !found {
		t.Fatalf("no direct bucket in %#v", summaries)
	}
	if direct.TotalUnits != 1 || direct.HandledByCheapestRungAlone != 1 {
		t.Fatalf("direct = %#v, want total 1, handled 1", direct)
	}

	// The one never-rated unit must appear under TierUnknown, not be
	// dropped and not be counted toward structural, which is the most
	// common recorded tier in this fixture -- proving a missing tier is
	// never silently read as the mode.
	unknown, found := byTier[TierUnknown]
	if !found {
		t.Fatalf("no unknown bucket in %#v, want unit-6 counted there", summaries)
	}
	if unknown.TotalUnits != 1 {
		t.Fatalf("unknown total = %d, want 1", unknown.TotalUnits)
	}
	if structural.TotalUnits+direct.TotalUnits+unknown.TotalUnits != 6 {
		t.Fatalf("bucketed total = %d, want 6 units accounted for across all buckets",
			structural.TotalUnits+direct.TotalUnits+unknown.TotalUnits)
	}
}

func TestPIPE090_ReportTierCalibrationOverAnEmptyFixtureReturnsNoRows(t *testing.T) {
	repositories, _ := createTaskFixture(t, 9060)
	summaries, err := repositories.ReportTierCalibration(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if len(summaries) != 0 {
		t.Fatalf("summaries = %#v, want none over an empty fixture", summaries)
	}
}
