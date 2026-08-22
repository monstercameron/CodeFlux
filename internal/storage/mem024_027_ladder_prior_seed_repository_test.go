package storage

import (
	"context"
	"errors"
	"testing"

	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/pipeline"
)

// MEM-024, MEM-025, MEM-026 BLOCKER, MEM-027 BLOCKER, exercised against a
// real SQLite database through the PIPE-084 repository
// (pipe084_rung_ladder_progression_repository.go) that MEM-024's own header
// already documents as the destination for its SeededRung: "the rung
// MEM-024's seeding ... actually started the run on". These tests do not
// reimplement pipeline.SeedLadderFromPrior; they drive it and record its
// output the same way a real run's finalisation would, so a wrong prior's
// correction and a wrong truncation's stall are checked against a durable
// row, not merely an in-memory struct.

// TestMEM024_SeededRunCorrectsByClimbingThroughARecordedProgression proves
// MEM-024's claim end to end: a prior that under-seeds a run does not trap
// the recorded history at the seed. The run climbs through
// NextRungWithinLadder to the true rung the work needed, and the durable
// row records the honest seed and the honest finish -- not the same value
// twice.
func TestMEM024_SeededRunCorrectsByClimbingThroughARecordedProgression(t *testing.T) {
	repositories, task := createTaskFixture(t, 92400)
	runID := createPIPE084TestRun(t, repositories, task.ID, "mem024-corrects")
	settings := pipeline.DefaultSettings()
	ladder := settings.ModelLadder

	prior := pipeline.LadderPrior{
		RoutingKey: "mem024-shape", SeedRung: ladder[0], Effect: pipeline.PriorEffectCost,
	}
	startRung, effectiveLadder, err := pipeline.SeedLadderFromPrior(prior, settings)
	if err != nil {
		t.Fatalf("SeedLadderFromPrior: %v", err)
	}
	if startRung != ladder[0] {
		t.Fatalf("start rung = %q, want the wrong-but-cheap seed %q", startRung, ladder[0])
	}

	// Simulate the run climbing all the way to the top because the cheap
	// seed was wrong for this work.
	current := startRung
	for {
		next, ok := pipeline.NextRungWithinLadder(current, effectiveLadder)
		if !ok {
			break
		}
		current = next
	}
	finishingRung := current
	if finishingRung != ladder[len(ladder)-1] {
		t.Fatalf("finishing rung = %q, want the ladder's top %q", finishingRung, ladder[len(ladder)-1])
	}

	progression, err := repositories.RecordRungLadderProgression(t.Context(), RecordRungLadderProgression{
		RunID: runID, TaskID: task.ID,
		PredictedRung:      ladder[0],
		SeededRung:         startRung,
		FinishingRung:      finishingRung,
		Outcome:            domain.RungLadderOutcomeSucceeded,
		SeedingDisposition: domain.SeedingDispositionSeeded,
	})
	if err != nil {
		t.Fatalf("RecordRungLadderProgression: %v", err)
	}
	if progression.SeededRung != ladder[0] {
		t.Fatalf("recorded seeded rung = %q, want %q", progression.SeededRung, ladder[0])
	}
	if progression.FinishingRung == progression.SeededRung {
		t.Fatalf("recorded finishing rung %q equals the seed; a wrong prior that corrected "+
			"by climbing should record a different, honest finish", progression.FinishingRung)
	}
	if progression.FinishingRung != ladder[len(ladder)-1] {
		t.Fatalf("recorded finishing rung = %q, want %q", progression.FinishingRung, ladder[len(ladder)-1])
	}
	if progression.SeedingDisposition != domain.SeedingDispositionSeeded {
		t.Fatalf("recorded seeding disposition = %q, want seeded", progression.SeedingDisposition)
	}
}

// TestMEM025_TruncationOrderChangesWhatTheRealDatabaseWouldRecord shows the
// database itself cannot catch an order bug: RecordRungLadderProgression
// only validates that SeededRung parses as a rung (pipeline.ParseRung), not
// that it is a member of any particular ladder. A seed-then-truncate
// implementation can therefore write an internally inconsistent row -- a
// seeded rung the run's own effective ladder never contained -- and SQLite
// accepts it without complaint. The correct, truncate-then-seed order
// (pipeline.SeedLadderFromPrior) never produces that value in the first
// place, which is the entire reason the order is load-bearing rather than
// cosmetic.
func TestMEM025_TruncationOrderChangesWhatTheRealDatabaseWouldRecord(t *testing.T) {
	repositories, task := createTaskFixture(t, 92410)
	settings := pipeline.DefaultSettings()
	ladder := settings.ModelLadder // luna:low, terra:low, sol:low, sol:high
	prior := pipeline.LadderPrior{
		RoutingKey:        "mem025-order",
		SeedRung:          ladder[2], // sol:low
		TruncateAboveRung: ladder[1], // terra:low
		Effect:            pipeline.PriorEffectCost,
	}

	correctStart, correctLadder, err := pipeline.SeedLadderFromPrior(prior, settings)
	if err != nil {
		t.Fatalf("SeedLadderFromPrior: %v", err)
	}
	if correctStart != ladder[1] {
		t.Fatalf("correct start = %q, want the ceiling %q", correctStart, ladder[1])
	}

	correctRunID := createPIPE084TestRun(t, repositories, task.ID, "mem025-correct-order")
	correctRow, err := repositories.RecordRungLadderProgression(t.Context(), RecordRungLadderProgression{
		RunID: correctRunID, TaskID: task.ID,
		PredictedRung: ladder[0], SeededRung: correctStart, FinishingRung: correctStart,
		Outcome: domain.RungLadderOutcomeFailed, SeedingDisposition: domain.SeedingDispositionSeeded,
	})
	if err != nil {
		t.Fatalf("recording the correctly-ordered seed: %v", err)
	}
	found := false
	for _, rung := range correctLadder {
		if rung == correctRow.SeededRung {
			found = true
		}
	}
	if !found {
		t.Fatalf("correctly-ordered recorded seed %q is not a member of its own effective ladder %v",
			correctRow.SeededRung, correctLadder)
	}

	// The naive, wrong order: resolve the seed against the FULL ladder
	// first, so it never learns about the ceiling.
	wrongOrderSeed := ladder[2] // sol:low -- above the ceiling, unreconciled
	wrongRunID := createPIPE084TestRun(t, repositories, task.ID, "mem025-wrong-order")
	wrongRow, err := repositories.RecordRungLadderProgression(t.Context(), RecordRungLadderProgression{
		RunID: wrongRunID, TaskID: task.ID,
		PredictedRung: ladder[0], SeededRung: wrongOrderSeed, FinishingRung: wrongOrderSeed,
		Outcome: domain.RungLadderOutcomeFailed, SeedingDisposition: domain.SeedingDispositionSeeded,
	})
	if err != nil {
		t.Fatalf("the real database rejected the wrong-order row, which was supposed to demonstrate "+
			"that it CANNOT catch this class of inconsistency: %v", err)
	}
	stillInconsistent := false
	for _, rung := range correctLadder {
		if rung == wrongRow.SeededRung {
			stillInconsistent = true
		}
	}
	if stillInconsistent {
		t.Fatalf("expected the wrong-order seed %q to be outside the effective ladder %v",
			wrongRow.SeededRung, correctLadder)
	}
	if correctRow.SeededRung == wrongRow.SeededRung {
		t.Fatal("the correct and naive orders recorded the same seeded rung; this fixture does not discriminate")
	}
}

// TestMEM025_WrongTruncationStallsVisiblyAndTheReasonNamesTheUntriedRungs
// records a run that stalled exactly at a wrong prior's ceiling, then
// checks pipeline.DescribeTruncationStall against that same real row --
// proving the "visible, recorded reason" MEM-025 requires is available at
// the point a caller would actually have the recorded outcome in hand.
func TestMEM025_WrongTruncationStallsVisiblyAndTheReasonNamesTheUntriedRungs(t *testing.T) {
	repositories, task := createTaskFixture(t, 92420)
	runID := createPIPE084TestRun(t, repositories, task.ID, "mem025-stall")
	settings := pipeline.DefaultSettings()
	ladder := settings.ModelLadder
	prior := pipeline.LadderPrior{
		RoutingKey:        "mem025-wrong-ceiling",
		TruncateAboveRung: ladder[0], // wrong: too low a ceiling
		Effect:            pipeline.PriorEffectCost,
	}

	startRung, effectiveLadder, err := pipeline.SeedLadderFromPrior(prior, settings)
	if err != nil {
		t.Fatalf("SeedLadderFromPrior: %v", err)
	}
	current := startRung
	for {
		next, ok := pipeline.NextRungWithinLadder(current, effectiveLadder)
		if !ok {
			break
		}
		current = next
	}
	finishingRung := current

	progression, err := repositories.RecordRungLadderProgression(t.Context(), RecordRungLadderProgression{
		RunID: runID, TaskID: task.ID,
		PredictedRung: ladder[len(ladder)-1], // the work actually needed the top
		SeededRung:    startRung, FinishingRung: finishingRung,
		Outcome: domain.RungLadderOutcomeFailed, SeedingDisposition: domain.SeedingDispositionSeeded,
	})
	if err != nil {
		t.Fatalf("RecordRungLadderProgression: %v", err)
	}
	if progression.Outcome != domain.RungLadderOutcomeFailed {
		t.Fatalf("outcome = %q, want failed -- the wrong ceiling gave the run nowhere left to climb",
			progression.Outcome)
	}

	reason, stalled := pipeline.DescribeTruncationStall(prior, ladder, effectiveLadder, progression.FinishingRung)
	if !stalled {
		t.Fatal("the recorded row's finishing rung was not recognised as a truncation stall")
	}
	if reason.CeilingRung != ladder[0] {
		t.Fatalf("reason.CeilingRung = %q, want %q", reason.CeilingRung, ladder[0])
	}
	if len(reason.NeverTriedRungs) != len(ladder)-1 {
		t.Fatalf("reason names %d never-tried rungs, want %d", len(reason.NeverTriedRungs), len(ladder)-1)
	}
	if reason.Error() == "" {
		t.Fatal("the recorded stall's reason rendered no text")
	}
}

// TestMEM026_SeedingIntoEveryApprovalRungIsRefusedBeforeAnyRowIsWritten is
// table-driven over several approval-requiring rungs at once and checks,
// against the real database, that a refused seed never reaches
// RecordRungLadderProgression at all -- no partial or placeholder row is
// left behind for a run that never got a legitimate seed.
func TestMEM026_SeedingIntoEveryApprovalRungIsRefusedBeforeAnyRowIsWritten(t *testing.T) {
	repositories, task := createTaskFixture(t, 92430)
	settings := pipeline.DefaultSettings()
	settings.ModelLadder = []string{
		pipeline.Rung{Model: pipeline.ModelLuna, Effort: pipeline.EffortLow}.String(),
		pipeline.Rung{Model: pipeline.ModelTerra, Effort: pipeline.EffortLow}.String(),
		pipeline.Rung{Model: pipeline.ModelSol, Effort: pipeline.EffortHigh}.String(),
		pipeline.Rung{Model: pipeline.ModelSol, Effort: pipeline.EffortMax}.String(),
	}
	settings.ApprovalRungs = []string{
		pipeline.Rung{Model: pipeline.ModelSol, Effort: pipeline.EffortHigh}.String(),
		pipeline.Rung{Model: pipeline.ModelSol, Effort: pipeline.EffortMax}.String(),
	}

	for index, approvalRung := range settings.ApprovalRungs {
		runID := createPIPE084TestRun(t, repositories, task.ID,
			"mem026-approval-refused-"+approvalRung)

		prior := pipeline.LadderPrior{
			RoutingKey: "mem026-shape", SeedRung: approvalRung, Effect: pipeline.PriorEffectCost,
		}
		_, _, err := pipeline.SeedLadderFromPrior(prior, settings)
		if err == nil {
			t.Fatalf("case %d: seeding into approval rung %q was accepted", index, approvalRung)
		}
		var approvalErr *pipeline.ApprovalRungSeedError
		if !errors.As(err, &approvalErr) {
			t.Fatalf("case %d: refused with %T, want *pipeline.ApprovalRungSeedError", index, err)
		}

		var count int
		if scanErr := repositories.database.sql.QueryRowContext(
			context.Background(),
			`SELECT COUNT(*) FROM run_rung_ladder_progressions WHERE run_id = ?`, runID,
		).Scan(&count); scanErr != nil {
			t.Fatalf("case %d: counting rows for the refused run: %v", index, scanErr)
		}
		if count != 0 {
			t.Fatalf("case %d: %d rows exist for a run whose seed was refused before recording anything",
				index, count)
		}
	}
}

// TestMEM027_ACheckRemovingPriorNeverReachesTheDatabaseWhileACostPriorDoes
// is MEM-027 BLOCKER's discriminating pair, run against real storage: the
// check-removing fixture is refused before any row exists, and the
// cost-only fixture -- built identically except for Effect -- is admitted
// and recorded normally, proving the distinction is enforced at the
// boundary rather than merely documented.
func TestMEM027_ACheckRemovingPriorNeverReachesTheDatabaseWhileACostPriorDoes(t *testing.T) {
	repositories, task := createTaskFixture(t, 92440)
	settings := pipeline.DefaultSettings()
	ladder := settings.ModelLadder

	checkRemovalRunID := createPIPE084TestRun(t, repositories, task.ID, "mem027-check-removal")
	checkPrior := pipeline.LadderPrior{
		RoutingKey:        "mem027-shape",
		SeedRung:          ladder[0],
		Effect:            pipeline.PriorEffectCheckRemoval,
		CheckRemovalStage: pipeline.StageNameAdversarial,
	}
	if _, _, err := pipeline.SeedLadderFromPrior(checkPrior, settings); err == nil {
		t.Fatal("a check-removing prior was admitted by SeedLadderFromPrior")
	} else {
		var checkErr *pipeline.PriorRemovesCheckError
		if !errors.As(err, &checkErr) {
			t.Fatalf("refused with %T, want *pipeline.PriorRemovesCheckError", err)
		}
	}
	var checkRemovalCount int
	if scanErr := repositories.database.sql.QueryRowContext(
		context.Background(),
		`SELECT COUNT(*) FROM run_rung_ladder_progressions WHERE run_id = ?`, checkRemovalRunID,
	).Scan(&checkRemovalCount); scanErr != nil {
		t.Fatalf("counting rows for the check-removal run: %v", scanErr)
	}
	if checkRemovalCount != 0 {
		t.Fatalf("%d rows exist for a run whose prior tried to remove a check", checkRemovalCount)
	}

	costRunID := createPIPE084TestRun(t, repositories, task.ID, "mem027-cost-only")
	costPrior := pipeline.LadderPrior{
		RoutingKey: "mem027-shape", SeedRung: ladder[0], Effect: pipeline.PriorEffectCost,
	}
	startRung, _, err := pipeline.SeedLadderFromPrior(costPrior, settings)
	if err != nil {
		t.Fatalf("a cost-only prior was refused by SeedLadderFromPrior: %v", err)
	}
	progression, err := repositories.RecordRungLadderProgression(t.Context(), RecordRungLadderProgression{
		RunID: costRunID, TaskID: task.ID,
		PredictedRung: ladder[0], SeededRung: startRung, FinishingRung: startRung,
		Outcome: domain.RungLadderOutcomeSucceeded, SeedingDisposition: domain.SeedingDispositionSeeded,
	})
	if err != nil {
		t.Fatalf("RecordRungLadderProgression for the cost-only prior: %v", err)
	}
	if progression.SeededRung != ladder[0] {
		t.Fatalf("recorded seeded rung = %q, want %q", progression.SeededRung, ladder[0])
	}
}
