package pipeline

import "testing"

// TestR38METRIC001_SevenCountersMoveIndependently proves each Record*
// method advances exactly one of the seven counters, leaving the other six
// untouched, and that Total is their sum.
func TestR38METRIC001_SevenCountersMoveIndependently(t *testing.T) {
	type step struct {
		name   string
		record func(*MetricCounters)
		reads  func(MetricCounters) int
	}
	steps := []step{
		{"CandidateRevisions", (*MetricCounters).RecordCandidateRevision, func(c MetricCounters) int { return c.CandidateRevisions }},
		{"ProviderCalls", (*MetricCounters).RecordProviderCall, func(c MetricCounters) int { return c.ProviderCalls }},
		{"DeterministicDerivations", (*MetricCounters).RecordDeterministicDerivation, func(c MetricCounters) int { return c.DeterministicDerivations }},
		{"VerifierSnapshots", (*MetricCounters).RecordVerifierSnapshot, func(c MetricCounters) int { return c.VerifierSnapshots }},
		{"RepairCycles", (*MetricCounters).RecordRepairCycle, func(c MetricCounters) int { return c.RepairCycles }},
		{"Rollbacks", (*MetricCounters).RecordRollback, func(c MetricCounters) int { return c.Rollbacks }},
		{"RecoveryTransitions", (*MetricCounters).RecordRecoveryTransition, func(c MetricCounters) int { return c.RecoveryTransitions }},
	}
	for _, moving := range steps {
		t.Run(moving.name, func(t *testing.T) {
			var counters MetricCounters
			moving.record(&counters)
			if got := moving.reads(counters); got != 1 {
				t.Fatalf("%s did not move to 1: got %d", moving.name, got)
			}
			for _, other := range steps {
				if other.name == moving.name {
					continue
				}
				if got := other.reads(counters); got != 0 {
					t.Fatalf("recording %s also moved %s to %d", moving.name, other.name, got)
				}
			}
			if counters.Total() != 1 {
				t.Fatalf("Total() = %d after one record, want 1", counters.Total())
			}
		})
	}
}

// TestR38METRIC001_TotalSumsAllSeven confirms Total is exactly the sum of
// all seven counters when several move together, not merely correct for one
// at a time.
func TestR38METRIC001_TotalSumsAllSeven(t *testing.T) {
	var counters MetricCounters
	counters.RecordCandidateRevision()
	counters.RecordCandidateRevision()
	counters.RecordProviderCall()
	counters.RecordProviderCall()
	counters.RecordProviderCall()
	counters.RecordDeterministicDerivation()
	counters.RecordVerifierSnapshot()
	counters.RecordRepairCycle()
	counters.RecordRollback()
	counters.RecordRecoveryTransition()
	want := 2 + 3 + 1 + 1 + 1 + 1 + 1
	if counters.Total() != want {
		t.Fatalf("Total() = %d, want %d (counters=%+v)", counters.Total(), want, counters)
	}
}

// TestR38METRIC001_WorkerOutcomeDistinctFromArtifactOutcome is the sharp
// pair: a worker that completed but produced a rejected artifact is valid
// (the run infrastructure worked; the answer was judged and failed), and a
// worker that crashed cannot claim an accepted or rejected artifact, because
// nothing was produced to judge. The two must be distinguishable, not
// collapsed into one status.
func TestR38METRIC001_WorkerOutcomeDistinctFromArtifactOutcome(t *testing.T) {
	valid := RunOutcomeSeparation{Worker: WorkerCompleted, Artifact: ArtifactRejected}
	if err := valid.Validate(); err != nil {
		t.Fatalf("worker-completed + artifact-rejected must be valid: %v", err)
	}

	invalid := RunOutcomeSeparation{Worker: WorkerCrashed, Artifact: ArtifactAccepted}
	if err := invalid.Validate(); err == nil {
		t.Fatal("expected worker-crashed + artifact-accepted to be refused")
	}

	// The contradiction is specific to Worker, not to Artifact != Unproduced
	// in general: WorkerCompleted may pair with any of the three artifact
	// outcomes.
	for _, artifact := range artifactOutcomes {
		pairing := RunOutcomeSeparation{Worker: WorkerCompleted, Artifact: artifact}
		if err := pairing.Validate(); err != nil {
			t.Fatalf("worker-completed + %q must be valid: %v", artifact, err)
		}
	}
	// A non-completed worker may only pair with ArtifactUnproduced.
	for _, worker := range []WorkerOutcome{WorkerCrashed, WorkerTimedOut, WorkerCancelled} {
		ok := RunOutcomeSeparation{Worker: worker, Artifact: ArtifactUnproduced}
		if err := ok.Validate(); err != nil {
			t.Fatalf("%q + artifact-unproduced must be valid: %v", worker, err)
		}
		for _, artifact := range []ArtifactOutcome{ArtifactAccepted, ArtifactRejected} {
			bad := RunOutcomeSeparation{Worker: worker, Artifact: artifact}
			if err := bad.Validate(); err == nil {
				t.Fatalf("expected %q + %q to be refused", worker, artifact)
			}
		}
	}
}

// TestR38METRIC001_ValidateRejectsUnrecognizedOutcomes confirms Validate
// checks membership, not just the pairing rule.
func TestR38METRIC001_ValidateRejectsUnrecognizedOutcomes(t *testing.T) {
	if err := (RunOutcomeSeparation{Worker: "made-up", Artifact: ArtifactUnproduced}).Validate(); err == nil {
		t.Fatal("expected an unrecognized worker outcome to be refused")
	}
	if err := (RunOutcomeSeparation{Worker: WorkerCompleted, Artifact: "made-up"}).Validate(); err == nil {
		t.Fatal("expected an unrecognized artifact outcome to be refused")
	}
}

// TestR38METRIC001_FrontierReductionShrinksGrowsAndHoldsSteady exercises
// ComputeFrontierReduction across a shrinking, a growing, and an unchanged
// frontier, and the openBefore==0 divide-by-zero guard.
func TestR38METRIC001_FrontierReductionShrinksGrowsAndHoldsSteady(t *testing.T) {
	shrunk, err := ComputeFrontierReduction(10, 4)
	if err != nil || shrunk.Reduced != 6 || shrunk.RatioReduced != 0.6 {
		t.Fatalf("shrinking frontier = %+v, err=%v", shrunk, err)
	}
	grown, err := ComputeFrontierReduction(4, 10)
	if err != nil || grown.Reduced != -6 || grown.RatioReduced != -1.5 {
		t.Fatalf("growing frontier = %+v, err=%v", grown, err)
	}
	steady, err := ComputeFrontierReduction(5, 5)
	if err != nil || steady.Reduced != 0 || steady.RatioReduced != 0 {
		t.Fatalf("steady frontier = %+v, err=%v", steady, err)
	}
	emptyBefore, err := ComputeFrontierReduction(0, 0)
	if err != nil || emptyBefore.RatioReduced != 0 {
		t.Fatalf("empty-before frontier = %+v, err=%v", emptyBefore, err)
	}
	if _, err := ComputeFrontierReduction(-1, 0); err == nil {
		t.Fatal("expected a negative openBefore to be refused")
	}
	if _, err := ComputeFrontierReduction(0, -1); err == nil {
		t.Fatal("expected a negative openAfter to be refused")
	}
}

// TestR38METRIC001_RepairRegretNeverGoesBelowZero confirms regret is the
// bounded shortfall against the prior best, never a negative "credit" for
// improving on it.
func TestR38METRIC001_RepairRegretNeverGoesBelowZero(t *testing.T) {
	worsened, err := ComputeRepairRegret(80, 50)
	if err != nil || worsened != 30 {
		t.Fatalf("worsening regret = %v, err=%v, want 30", worsened, err)
	}
	improved, err := ComputeRepairRegret(50, 80)
	if err != nil || improved != 0 {
		t.Fatalf("improving regret = %v, err=%v, want 0", improved, err)
	}
	matched, err := ComputeRepairRegret(80, 80)
	if err != nil || matched != 0 {
		t.Fatalf("matching regret = %v, err=%v, want 0", matched, err)
	}
	if _, err := ComputeRepairRegret(-1, 0); err == nil {
		t.Fatal("expected an out-of-range before score to be refused")
	}
	if _, err := ComputeRepairRegret(0, 101); err == nil {
		t.Fatal("expected an out-of-range after score to be refused")
	}
}

// TestR38METRIC001_MeasureRepairCycleCombinesBothMeasurements confirms
// MeasureRepairCycle reports both quantities for the same cycle rather than
// requiring two separate calls that could disagree about which cycle they
// describe.
func TestR38METRIC001_MeasureRepairCycleCombinesBothMeasurements(t *testing.T) {
	measurement, err := MeasureRepairCycle(80, 50, 10, 6)
	if err != nil {
		t.Fatalf("measure repair cycle: %v", err)
	}
	if measurement.Regret != 30 {
		t.Fatalf("measurement regret = %v, want 30", measurement.Regret)
	}
	if measurement.Frontier.Reduced != 4 || measurement.Frontier.OpenBefore != 10 || measurement.Frontier.OpenAfter != 6 {
		t.Fatalf("measurement frontier = %+v", measurement.Frontier)
	}
	if _, err := MeasureRepairCycle(80, 50, -1, 6); err == nil {
		t.Fatal("expected an invalid frontier count to propagate as an error")
	}
	if _, err := MeasureRepairCycle(-1, 50, 10, 6); err == nil {
		t.Fatal("expected an invalid score to propagate as an error")
	}
}
