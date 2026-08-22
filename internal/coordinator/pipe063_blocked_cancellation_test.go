package coordinator

import (
	"context"
	"strings"
	"sync"
	"testing"

	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/pipeline"
)

// TestPIPE063_ADependentAlreadyComputingWhenItsGateFailsCannotOverwriteTheBlockedVerdict
// proves the case a scheduling bug or a stray legacy call site could
// produce: a stage's real check is already mid-computation -- it started
// before anything knew its gate would fail -- and only finishes, and tries
// to write its "real" verdict, after the scheduler has already recorded the
// stage Blocked because the gate it required failed.
//
// The late, computed write must be refused as a duplicate rather than
// silently winning: a first-write-wins storage row that a slower, wasted
// computation then overwrites in the in-memory ledger is exactly what
// PIPE-063 exists to prevent, and what the confirmed defect this test guards
// against actually did before the fix (see recordMeasured's PIPE-063
// comment): the DB kept the Blocked row, but ledger.history read back
// Satisfied, and neither call was ever flagged as a duplicate.
func TestPIPE063_ADependentAlreadyComputingWhenItsGateFailsCannotOverwriteTheBlockedVerdict(t *testing.T) {
	repositories := pipelineAttemptRepositories(t)
	taskID, _ := pipelineAttemptScope(t, repositories)
	// A ledger holding no run identity records against the task alone
	// (recordMeasured's own documented fallback), which is what every other
	// ledger test in this package that does not need a real run row does.
	ledger := newPipelineLedger(context.Background(), repositories, taskID, domain.RunID{})

	dependentStarted := make(chan struct{})
	releaseDependent := make(chan struct{})
	dependentDone := make(chan struct{})

	// The dependent's own check is already running -- it started before the
	// gate's failure was known -- and only writes once released.
	go func() {
		defer close(dependentDone)
		close(dependentStarted)
		<-releaseDependent
		ledger.satisfied(context.Background(), pipeline.StageAtomicInstructions,
			"computed a real result nobody should ever read", map[string]any{"late": true})
	}()

	<-dependentStarted
	// The gate the dependent required fails, and the scheduler cancels the
	// dependent: it records the dependent Blocked without ever having called
	// its check, naming the gate that blocked it.
	ledger.blocked(context.Background(), pipeline.StageAtomicInstructions,
		"blocked: this stage requires clarification, which failed")
	// Only now does the dependent's already-in-flight computation finish and
	// try to write its own verdict.
	close(releaseDependent)
	<-dependentDone

	duplicates := ledger.duplicateWrites()
	if len(duplicates) != 1 {
		t.Fatalf("got %d duplicate writes, want exactly 1 (the late computed "+
			"verdict): %+v", len(duplicates), duplicates)
	}
	if duplicates[0].Stage != pipeline.StageAtomicInstructions ||
		duplicates[0].State != pipeline.StateSatisfied {
		t.Errorf("the caught duplicate does not describe the refused late "+
			"write: %+v", duplicates[0])
	}

	// The persisted row is the Blocked verdict, not the late Satisfied one.
	records, err := repositories.ListPipelineStages(
		context.Background(), taskID, ledger.currentAttempt())
	if err != nil {
		t.Fatalf("reading the ledger: %v", err)
	}
	var persisted pipeline.State
	found := false
	for _, record := range records {
		if record.Stage == pipeline.StageAtomicInstructions {
			persisted = record.State
			found = true
			if !strings.Contains(record.DetailRedacted, "clarification") {
				t.Errorf("persisted detail does not name the blocking gate: %q",
					record.DetailRedacted)
			}
		}
	}
	if !found {
		t.Fatal("no row was ever persisted for the dependent")
	}
	if persisted != pipeline.StateBlocked {
		t.Fatalf("persisted state = %v, want blocked: the late computed "+
			"verdict must not win the first-write-wins row", persisted)
	}

	// The in-memory ledger must agree with what was actually persisted. This
	// is the fact the pre-fix defect broke: both calls checked "not yet
	// recorded" before either had marked it so, so the DB kept the first
	// write while history silently took whichever goroutine finished last.
	ledger.mutex.Lock()
	inMemory, tracked := ledger.history[pipeline.StageAtomicInstructions]
	ledger.mutex.Unlock()
	if !tracked {
		t.Fatal("the winning write left no history entry")
	}
	if inMemory.state != persisted {
		t.Fatalf("in-memory history says %v but the persisted row says %v -- "+
			"the ledger disagrees with its own storage", inMemory.state, persisted)
	}
}

// TestPIPE063_AGenuineConcurrentRaceForOneStageNeverCorruptsTheLedger drives
// the same race with no channel ordering at all -- both writers start at
// the same instant via a barrier -- repeated many times, because a race that
// depends on goroutine scheduling passes most of the time on a correct
// machine and is exactly the kind of defect `-race` and repetition exist to
// catch rather than a single lucky run.
//
// Whichever verdict wins is allowed to be either one: this is a true race
// with no ordering guarantee. What must hold on every iteration is the
// invariant PIPE-063 depends on: exactly one write ever reaches storage,
// exactly one duplicate is ever recorded, and the in-memory ledger names the
// same winner storage does.
func TestPIPE063_AGenuineConcurrentRaceForOneStageNeverCorruptsTheLedger(t *testing.T) {
	// The fix makes the outcome deterministic (the claim is taken under the
	// same lock as the check, so there is no timing window left to lose),
	// so this is no longer chasing a flaky window the way it would against
	// the pre-fix code. A handful of iterations is enough to keep that
	// property honest against a future regression without paying a full
	// SQLite migration's cost per iteration many more times over.
	for attempt := 0; attempt < 8; attempt++ {
		repositories := pipelineAttemptRepositories(t)
		taskID, _ := pipelineAttemptScope(t, repositories)
		ledger := newPipelineLedger(context.Background(), repositories, taskID, domain.RunID{})

		var start sync.WaitGroup
		start.Add(1)
		var done sync.WaitGroup
		done.Add(2)
		go func() {
			defer done.Done()
			start.Wait()
			ledger.blocked(context.Background(), pipeline.StageAtomicInstructions,
				"blocked: requires clarification, which failed")
		}()
		go func() {
			defer done.Done()
			start.Wait()
			ledger.satisfied(context.Background(), pipeline.StageAtomicInstructions,
				"a real computed result", map[string]any{})
		}()
		start.Done()
		done.Wait()

		records, err := repositories.ListPipelineStages(
			context.Background(), taskID, ledger.currentAttempt())
		if err != nil {
			t.Fatalf("iteration %d: reading the ledger: %v", attempt, err)
		}
		matches := 0
		var persisted pipeline.State
		for _, record := range records {
			if record.Stage == pipeline.StageAtomicInstructions {
				matches++
				persisted = record.State
			}
		}
		if matches != 1 {
			t.Fatalf("iteration %d: stage was persisted %d times, want exactly 1 "+
				"(first-write-wins): %+v", attempt, matches, records)
		}

		duplicates := ledger.duplicateWrites()
		if len(duplicates) != 1 {
			t.Fatalf("iteration %d: got %d duplicates, want exactly 1: %+v",
				attempt, len(duplicates), duplicates)
		}

		ledger.mutex.Lock()
		inMemory, tracked := ledger.history[pipeline.StageAtomicInstructions]
		ledger.mutex.Unlock()
		if !tracked {
			t.Fatalf("iteration %d: no history entry for the winner", attempt)
		}
		if inMemory.state != persisted {
			t.Fatalf("iteration %d: in-memory history=%v disagrees with the "+
				"persisted row=%v", attempt, inMemory.state, persisted)
		}
		// The winner and the duplicate must be complementary: whichever state
		// did not persist is the one recorded as refused.
		if duplicates[0].State == persisted {
			t.Fatalf("iteration %d: the duplicate (%v) is the same state as "+
				"the winner (%v); the loser should be the OTHER call",
				attempt, duplicates[0].State, persisted)
		}
	}
}
