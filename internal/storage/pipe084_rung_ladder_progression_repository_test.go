package storage

import (
	"context"
	"errors"
	"testing"

	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/pipeline"
)

// createPIPE084TestRun inserts a minimal `runs` row directly, the same
// lightweight fixture style createPIPE072TestRun uses, so this repository's
// own tests do not need to drive the full execution-preflight pipeline just
// to get one row a rung-ladder progression can reference by foreign key.
func createPIPE084TestRun(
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
	// `runs` enforces UNIQUE(task_id, attempt) and several rung-progression
	// fixtures create many runs against one task, so the attempt number is
	// derived from how many runs the task already has rather than fixed at 1.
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

func TestPIPE084_RecordsAllThreeRungsOnARunThatNeverClimbed(t *testing.T) {
	repositories, task := createTaskFixture(t, 8400)
	runID := createPIPE084TestRun(t, repositories, task.ID, "pipe084-no-climb")

	progression, err := repositories.RecordRungLadderProgression(t.Context(), RecordRungLadderProgression{
		RunID: runID, TaskID: task.ID,
		PredictedRung: pipeline.DefaultLadder()[0],
		SeededRung:    pipeline.DefaultLadder()[0],
		FinishingRung: pipeline.DefaultLadder()[0],
		Outcome:       domain.RungLadderOutcomeSucceeded,
	})
	if err != nil {
		t.Fatal(err)
	}
	if progression.PredictedRung != pipeline.DefaultLadder()[0] ||
		progression.SeededRung != pipeline.DefaultLadder()[0] ||
		progression.FinishingRung != pipeline.DefaultLadder()[0] {
		t.Fatalf("progression = %#v, want all three rungs = %q", progression, pipeline.DefaultLadder()[0])
	}
	if progression.SeedingDisposition != domain.SeedingDispositionUnknown {
		t.Fatalf("seeding disposition = %q, want unknown when not supplied", progression.SeedingDisposition)
	}
	if progression.RoutingKeyProjectionVersion != nil {
		t.Fatalf("routing key projection version = %v, want nil when not supplied", progression.RoutingKeyProjectionVersion)
	}
}

func TestPIPE084_RecordsAllThreeRungsOnARunThatClimbedSeveralRungs(t *testing.T) {
	repositories, task := createTaskFixture(t, 8410)
	runID := createPIPE084TestRun(t, repositories, task.ID, "pipe084-climbs")
	ladder := pipeline.DefaultLadder()

	progression, err := repositories.RecordRungLadderProgression(t.Context(), RecordRungLadderProgression{
		RunID: runID, TaskID: task.ID,
		PredictedRung: ladder[0],
		SeededRung:    ladder[0],
		FinishingRung: ladder[3],
		Outcome:       domain.RungLadderOutcomeSucceeded,
	})
	if err != nil {
		t.Fatal(err)
	}
	if progression.PredictedRung != ladder[0] || progression.SeededRung != ladder[0] {
		t.Fatalf("progression start = %#v, want predicted and seeded both %q", progression, ladder[0])
	}
	if progression.FinishingRung != ladder[3] {
		t.Fatalf("finishing rung = %q, want the top rung %q after climbing", progression.FinishingRung, ladder[3])
	}
}

// TestPIPE084_AFailedRunRecordsItsFinishingRungHonestly is the discriminating
// test for the ticket's explicit requirement: "a run that FAILED before
// finishing records a finishing rung honestly rather than leaving it blank
// or defaulting to the seed." The run here is seeded at the bottom rung,
// escalates once, and fails there -- so a defaulting bug that silently wrote
// SeededRung into FinishingRung on a failed outcome would make this fail.
func TestPIPE084_AFailedRunRecordsItsFinishingRungHonestly(t *testing.T) {
	repositories, task := createTaskFixture(t, 8420)
	runID := createPIPE084TestRun(t, repositories, task.ID, "pipe084-failed")
	ladder := pipeline.DefaultLadder()

	progression, err := repositories.RecordRungLadderProgression(t.Context(), RecordRungLadderProgression{
		RunID: runID, TaskID: task.ID,
		PredictedRung: ladder[0],
		SeededRung:    ladder[0],
		FinishingRung: ladder[1],
		Outcome:       domain.RungLadderOutcomeFailed,
	})
	if err != nil {
		t.Fatal(err)
	}
	if progression.FinishingRung == "" {
		t.Fatal("finishing rung is blank on a failed run, want the true last rung")
	}
	if progression.FinishingRung == progression.SeededRung {
		t.Fatalf("finishing rung %q equals seeded rung %q on a failed run that escalated once; "+
			"want the honest last rung %q", progression.FinishingRung, progression.SeededRung, ladder[1])
	}
	if progression.FinishingRung != ladder[1] {
		t.Fatalf("finishing rung = %q, want %q", progression.FinishingRung, ladder[1])
	}
	if progression.Outcome != domain.RungLadderOutcomeFailed {
		t.Fatalf("outcome = %q, want failed", progression.Outcome)
	}
}

func TestPIPE084_RecordRungLadderProgressionRejectsAnEmptyFinishingRung(t *testing.T) {
	repositories, task := createTaskFixture(t, 8430)
	runID := createPIPE084TestRun(t, repositories, task.ID, "pipe084-blank-finish")
	ladder := pipeline.DefaultLadder()

	_, err := repositories.RecordRungLadderProgression(t.Context(), RecordRungLadderProgression{
		RunID: runID, TaskID: task.ID,
		PredictedRung: ladder[0],
		SeededRung:    ladder[0],
		FinishingRung: "",
		Outcome:       domain.RungLadderOutcomeFailed,
	})
	if err == nil {
		t.Fatal("want an error recording a blank finishing rung, got nil")
	}
}

func TestPIPE084_RecordRungLadderProgressionRejectsASecondRowForTheSameRun(t *testing.T) {
	repositories, task := createTaskFixture(t, 8440)
	runID := createPIPE084TestRun(t, repositories, task.ID, "pipe084-duplicate")
	ladder := pipeline.DefaultLadder()
	first := RecordRungLadderProgression{
		RunID: runID, TaskID: task.ID,
		PredictedRung: ladder[0], SeededRung: ladder[0], FinishingRung: ladder[0],
		Outcome: domain.RungLadderOutcomeSucceeded,
	}
	if _, err := repositories.RecordRungLadderProgression(t.Context(), first); err != nil {
		t.Fatal(err)
	}
	_, err := repositories.RecordRungLadderProgression(t.Context(), first)
	if !errors.Is(err, ErrConflict) {
		t.Fatalf("second record for the same run = %v, want ErrConflict", err)
	}
}

func TestPIPE084_RecordRungLadderProgressionRejectsAnInvalidOutcome(t *testing.T) {
	repositories, task := createTaskFixture(t, 8450)
	runID := createPIPE084TestRun(t, repositories, task.ID, "pipe084-bad-outcome")
	ladder := pipeline.DefaultLadder()

	_, err := repositories.RecordRungLadderProgression(t.Context(), RecordRungLadderProgression{
		RunID: runID, TaskID: task.ID,
		PredictedRung: ladder[0], SeededRung: ladder[0], FinishingRung: ladder[0],
		Outcome: domain.RungLadderOutcome("celebrating"),
	})
	if err == nil {
		t.Fatal("want an error for an invalid outcome, got nil")
	}
}

func TestPIPE084_RecordRungLadderProgressionCarriesRoutingKeyVersionAndSeedingDisposition(t *testing.T) {
	repositories, task := createTaskFixture(t, 8460)
	runID := createPIPE084TestRun(t, repositories, task.ID, "pipe084-mem-fields")
	ladder := pipeline.DefaultLadder()
	version := "routing-key-v1"

	progression, err := repositories.RecordRungLadderProgression(t.Context(), RecordRungLadderProgression{
		RunID: runID, TaskID: task.ID,
		PredictedRung: ladder[2], SeededRung: ladder[2], FinishingRung: ladder[2],
		Outcome:                     domain.RungLadderOutcomeSucceeded,
		RoutingKeyProjectionVersion: &version,
		SeedingDisposition:          domain.SeedingDispositionSeeded,
	})
	if err != nil {
		t.Fatal(err)
	}
	if progression.RoutingKeyProjectionVersion == nil || *progression.RoutingKeyProjectionVersion != version {
		t.Fatalf("routing key projection version = %v, want %q", progression.RoutingKeyProjectionVersion, version)
	}
	if progression.SeedingDisposition != domain.SeedingDispositionSeeded {
		t.Fatalf("seeding disposition = %q, want seeded", progression.SeedingDisposition)
	}

	// A second run recorded with SeedingDispositionExploring confirms a round
	// trip through storage reads the disposition actually given back, rather
	// than collapsing every non-empty value to "seeded".
	exploringVersion := "routing-key-v1"
	exploringRun := createPIPE084TestRun(t, repositories, task.ID, "pipe084-exploring")
	exploring, err := repositories.RecordRungLadderProgression(t.Context(), RecordRungLadderProgression{
		RunID: exploringRun, TaskID: task.ID,
		PredictedRung: ladder[2], SeededRung: ladder[0], FinishingRung: ladder[0],
		Outcome:                     domain.RungLadderOutcomeSucceeded,
		RoutingKeyProjectionVersion: &exploringVersion,
		SeedingDisposition:          domain.SeedingDispositionExploring,
	})
	if err != nil {
		t.Fatal(err)
	}
	if exploring.SeedingDisposition != domain.SeedingDispositionExploring {
		t.Fatalf("seeding disposition = %q, want exploring", exploring.SeedingDisposition)
	}
}

// TestPIPE084_ReportRungReachFrequencyMatchesAKnownFixture is the
// discriminating fixture for "report how often each rung was reached".
// Five runs over the default four-rung ladder (index 0 cheapest, index 3
// dearest):
//
//	A: predicted=seeded=finished=rung0                 (never climbed)
//	B: predicted=seeded=rung0, finished=rung3           (climbed 3 rungs)
//	C: predicted=seeded=finished=rung1                  (seeded above bottom)
//	D: predicted=seeded=rung0, finished=rung1, FAILED    (climbed once, died)
//	E: predicted=seeded=finished=rung2
//
// A rung is "reached" by a run whose finishing rung is at least that rung
// (pipeline.RungAtLeast), so:
//
//	rung0 reached by A,B,C,D,E = 5; finished-here = A only = 1
//	rung1 reached by B,C,D,E   = 4; finished-here = C and D = 2
//	rung2 reached by B,E       = 2; finished-here = E only = 1
//	rung3 reached by B         = 1; finished-here = B only = 1
func TestPIPE084_ReportRungReachFrequencyMatchesAKnownFixture(t *testing.T) {
	repositories, task := createTaskFixture(t, 8470)
	ladder := pipeline.DefaultLadder()

	record := func(idempotency string, predicted, seeded, finishing string, outcome domain.RungLadderOutcome) {
		t.Helper()
		runID := createPIPE084TestRun(t, repositories, task.ID, idempotency)
		if _, err := repositories.RecordRungLadderProgression(t.Context(), RecordRungLadderProgression{
			RunID: runID, TaskID: task.ID,
			PredictedRung: predicted, SeededRung: seeded, FinishingRung: finishing,
			Outcome: outcome,
		}); err != nil {
			t.Fatal(err)
		}
	}
	record("A", ladder[0], ladder[0], ladder[0], domain.RungLadderOutcomeSucceeded)
	record("B", ladder[0], ladder[0], ladder[3], domain.RungLadderOutcomeSucceeded)
	record("C", ladder[1], ladder[1], ladder[1], domain.RungLadderOutcomeSucceeded)
	record("D", ladder[0], ladder[0], ladder[1], domain.RungLadderOutcomeFailed)
	record("E", ladder[2], ladder[2], ladder[2], domain.RungLadderOutcomeSucceeded)

	summaries, err := repositories.ReportRungReachFrequency(t.Context(), ladder)
	if err != nil {
		t.Fatal(err)
	}
	if len(summaries) != 4 {
		t.Fatalf("summaries = %d rungs, want 4", len(summaries))
	}
	want := []RungReachSummary{
		{Rung: ladder[0], RunsFinishedHere: 1, RunsReached: 5},
		{Rung: ladder[1], RunsFinishedHere: 2, RunsReached: 4},
		{Rung: ladder[2], RunsFinishedHere: 1, RunsReached: 2},
		{Rung: ladder[3], RunsFinishedHere: 1, RunsReached: 1},
	}
	for index, expect := range want {
		got := summaries[index]
		if got != expect {
			t.Fatalf("summary[%d] = %#v, want %#v", index, got, expect)
		}
	}
}

func TestPIPE084_ReportRungReachFrequencyRejectsAnEmptyLadder(t *testing.T) {
	repositories, _ := createTaskFixture(t, 8480)
	if _, err := repositories.ReportRungReachFrequency(t.Context(), nil); err == nil {
		t.Fatal("want an error reporting against an empty ladder, got nil")
	}
}
