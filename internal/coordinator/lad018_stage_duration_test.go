package coordinator

import (
	"context"
	"testing"
	"time"

	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/pipeline"
)

// TestLAD018_CarriedVerdictDoesNotClaimTheRepairRound proves a decision copied
// into a later attempt remains visible without claiming time spent elsewhere.
func TestLAD018_CarriedVerdictDoesNotClaimTheRepairRound(t *testing.T) {
	instant := time.Date(2026, 8, 8, 12, 0, 0, 0, time.UTC)
	clock := func() time.Time {
		instant = instant.Add(time.Second)
		return instant
	}
	repositories := pipelineAttemptRepositoriesWithClock(t, clock)
	taskID, _ := pipelineAttemptScope(t, repositories)
	ledger := newPipelineLedger(t.Context(), repositories, taskID, domain.RunID{})
	ledger.now = clock
	ledger.stageStarted = clock()

	ledger.satisfied(t.Context(), pipeline.StageInstructions, "accepted", nil)
	ledger.sealPreAttemptStages()
	// Stand in for a long implementation and repair round between attempts.
	instant = instant.Add(12 * time.Minute)
	ledger.beginAttempt(context.Background())

	records, err := repositories.ListPipelineStages(t.Context(), taskID, 2)
	if err != nil {
		t.Fatalf("reading attempt 2: %v", err)
	}
	if len(records) != 1 {
		t.Fatalf("attempt 2 records = %d, want 1", len(records))
	}
	carried := records[0]
	if carried.State != pipeline.StateSatisfied || carried.DetailRedacted != "accepted" {
		t.Fatalf("carried verdict = %+v", carried)
	}
	if carried.ElapsedMeasured {
		t.Errorf("carried stage claims a measured duration of %s", carried.Duration())
	}
	if carried.Duration() != 0 {
		t.Errorf("carried stage duration = %s, want 0", carried.Duration())
	}
}
