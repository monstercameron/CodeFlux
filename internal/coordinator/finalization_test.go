package coordinator

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/pipeline"
	"codeflux.dev/codeflux/internal/storage"
)

// TestARefinementGateDoesNotBlockCompletion is the decision recorded in code:
// path coverage and registration are advisory.
//
// Rung 3 crossed the completion floor with 29 stages satisfied and was held
// back by these three, which then left the task running because nothing
// downstream knew how to finish a run that had not passed everything.
func TestARefinementGateDoesNotBlockCompletion(t *testing.T) {
	for _, advisory := range []pipeline.Number{
		pipeline.StageNonFunctional,
		pipeline.StageAtomDocumentation,
		pipeline.StageAtomRegistration,
		pipeline.StageMoleculeRegistration,
	} {
		if !advisoryStages[advisory] {
			t.Errorf("stage %d blocks completion", advisory)
		}
	}
	// The floor itself must never be advisory. If any of these were, a program
	// that does not build could be reported as awaiting review.
	//
	// Path coverage belongs here rather than with the advisories. Uncovered
	// lines are repairable and are now asked for inside the attempt loop, so
	// making them advisory would mean discovering at finalisation something the
	// run had attempts left to fix — which is the one shape of failure the
	// refinement loop exists to prevent.
	for _, blocking := range []pipeline.Number{
		pipeline.StageAssembly,
		pipeline.StageIntegrationTests,
		pipeline.StageEndToEndTests,
		pipeline.StageAtomVerification,
		pipeline.StagePathCoverage,
	} {
		if advisoryStages[blocking] {
			t.Errorf("stage %d was made advisory; it is the completion floor",
				blocking)
		}
	}
}

func TestFinalValidationPromotionRetriesOneStaleRevision(t *testing.T) {
	reads := 0
	applies := 0
	transitioned, err := retryRunValidationTransition(
		func() (uint64, uint64, error) {
			reads++
			return uint64(reads), uint64(reads + 10), nil
		},
		func(taskRevision, runRevision uint64) (storage.TransitionedRunToValidation, error) {
			applies++
			if applies == 1 {
				return storage.TransitionedRunToValidation{}, storage.ErrStaleRevision
			}
			return storage.TransitionedRunToValidation{
				TaskRevision: taskRevision + 1, RunRevision: runRevision + 1,
			}, nil
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	if reads != 2 || applies != 2 {
		t.Fatalf("reads=%d applies=%d, want one fresh retry", reads, applies)
	}
	if transitioned.TaskRevision != 3 || transitioned.RunRevision != 13 {
		t.Fatalf("transition = %#v, want refreshed revisions", transitioned)
	}
}

func TestFinalValidationPromotionDoesNotOverrideLifecycleChanges(t *testing.T) {
	reads := 0
	applies := 0
	want := errors.New("run is recovery-required")
	_, err := retryRunValidationTransition(
		func() (uint64, uint64, error) {
			reads++
			return 7, 9, nil
		},
		func(uint64, uint64) (storage.TransitionedRunToValidation, error) {
			applies++
			return storage.TransitionedRunToValidation{}, want
		},
	)
	if !errors.Is(err, want) {
		t.Fatalf("error = %v, want lifecycle refusal", err)
	}
	if reads != 1 || applies != 1 {
		t.Fatalf("reads=%d applies=%d, lifecycle changes must not retry", reads, applies)
	}
}

// TestANonTerminalFinalizationIsNeverAccepted pins the invariant: a run may not
// return with its task still running.
func TestANonTerminalFinalizationIsNeverAccepted(t *testing.T) {
	for _, reason := range []string{
		"the work does not compile",
		"the work was never verified",
		"a stage the flow requires did not hold",
		"this build performs no completion",
		"the run declared no plan steps",
	} {
		result := finalization{Reason: reason}
		if result.Terminal {
			t.Errorf("%q was reported as a terminal ending", reason)
		}
	}
	done := finalization{Terminal: true, Reason: "every required gate held"}
	if !done.Terminal {
		t.Error("a completed run was not terminal")
	}
}

// TestFinalisingANonTerminalRunEndsTheTaskAndRunTogether reproduces PIPE-139r:
// the live rung 31 finalizer moved its task to failed while leaving the run
// that owned the work in running. Those two rows are one lifecycle decision;
// observing either one must never tell a different story from the other.
func TestFinalisingANonTerminalRunEndsTheTaskAndRunTogether(t *testing.T) {
	execution, scope, taskID, path := mustOpenRunEpisodeFixture(t)
	mustSetTaskState(t, path, taskID, domain.TaskStateRunning)
	runID, err := domain.NewRunID()
	if err != nil {
		t.Fatal(err)
	}
	mustCreateRunRow(t, path, taskID, runID)

	raw, err := sql.Open(
		"sqlite", "file:"+filepath.ToSlash(path)+"?_pragma=busy_timeout(5000)",
	)
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	if _, err := raw.ExecContext(t.Context(),
		`UPDATE runs SET state = 'running' WHERE id = ?`, runID,
	); err != nil {
		t.Fatal(err)
	}

	result := execution.finaliseNonTerminalRun(
		context.Background(), scope, taskID, runID, false, false,
		"a required gate did not hold",
	)
	if !result.Terminal || result.TaskState != domain.TaskStateFailed {
		t.Fatalf("finalization = %#v, want terminal failed", result)
	}
	task, err := execution.repositories.GetTask(t.Context(), taskID)
	if err != nil {
		t.Fatal(err)
	}
	if task.State != domain.TaskStateFailed {
		t.Fatalf("task state = %s, want failed", task.State)
	}
	var runState domain.RunState
	if err := raw.QueryRowContext(t.Context(),
		`SELECT state FROM runs WHERE id = ?`, runID,
	).Scan(&runState); err != nil {
		t.Fatal(err)
	}
	if runState != domain.RunStateFailed {
		t.Fatalf("run state = %s, want failed", runState)
	}
}

// TestAResumedRunCanBeGivenASecondEnding pins the idempotency-key scope of
// run endings. A resumed run ends once per window; when the key named only the
// task, the second window's ending collided with the first window's event
// ("idempotency key belongs to a different transition") and the run stayed
// running forever with no worker attached — rung 144 window 14 wedged this way.
func TestAResumedRunCanBeGivenASecondEnding(t *testing.T) {
	execution, scope, taskID, path := mustOpenRunEpisodeFixture(t)
	mustSetTaskState(t, path, taskID, domain.TaskStateRunning)
	runID, err := domain.NewRunID()
	if err != nil {
		t.Fatal(err)
	}
	mustCreateRunRow(t, path, taskID, runID)

	raw, err := sql.Open(
		"sqlite", "file:"+filepath.ToSlash(path)+"?_pragma=busy_timeout(5000)",
	)
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	if _, err := raw.ExecContext(t.Context(),
		`UPDATE runs SET state = 'running' WHERE id = ?`, runID,
	); err != nil {
		t.Fatal(err)
	}

	first := execution.finaliseNonTerminalRun(
		context.Background(), scope, taskID, runID, true, false,
		"window budget exhausted",
	)
	if !first.Terminal || first.TaskState != domain.TaskStatePaused {
		t.Fatalf("first finalization = %#v, want terminal paused", first)
	}

	// A resume puts task and run back to running; the ending transition
	// itself already bumped their revisions past the first window's read.
	if _, err := raw.ExecContext(t.Context(),
		`UPDATE tasks SET state = 'running' WHERE id = ?`, taskID,
	); err != nil {
		t.Fatal(err)
	}
	if _, err := raw.ExecContext(t.Context(),
		`UPDATE runs SET state = 'running' WHERE id = ?`, runID,
	); err != nil {
		t.Fatal(err)
	}

	second := execution.finaliseNonTerminalRun(
		context.Background(), scope, taskID, runID, true, false,
		"window budget exhausted again",
	)
	if !second.Terminal || second.TaskState != domain.TaskStatePaused {
		t.Fatalf("second finalization = %#v, want terminal paused", second)
	}
}

// TestTheTerminalRecordNamesTheStateAndTheReason keeps the message and the
// durable state describing one thing. A terminal message without a terminal
// database state is not terminal.
func TestTheTerminalRecordNamesTheStateAndTheReason(t *testing.T) {
	report := terminalReport(terminalFacts{
		status:     "failed",
		reason:     "a stage the flow requires did not hold",
		unresolved: "4 line(s) uncovered",
	})
	for _, wanted := range []string{
		"failed", "a stage the flow requires did not hold",
		"4 line(s) uncovered",
	} {
		if !strings.Contains(report, wanted) {
			t.Errorf("the terminal record never says %q:\n%s", wanted, report)
		}
	}
}

// TestTheTerminalRecordDoesNotContradictItself covers the invariant a restored
// run broke: the status and the verified revision describe one worktree.
//
// Ladder rung 5 ended with "restored=true verified_revision=28c3375abe72" and
// "Final status: failed — the work was never verified" in the same record.
func TestTheTerminalRecordDoesNotContradictItself(t *testing.T) {
	report := terminalReport(terminalFacts{
		status:            "awaiting-review",
		reason:            "every required gate held and the work is awaiting review",
		verifiedRevision:  "28c3375abe72",
		verifiedBecause:   "compiled, tests passed, acceptance matched",
		currentIsVerified: true,
		attempts:          6,
	})
	if strings.Contains(report, "never verified") {
		t.Errorf("a run holding a verified revision reported it as unverified:\n%s",
			report)
	}
	if !strings.Contains(report, "The worktree is that revision") {
		t.Errorf("the record does not say the worktree is the verified "+
			"revision:\n%s", report)
	}

	// And the other direction: a run with nothing verified must not imply it
	// has something.
	empty := terminalReport(terminalFacts{
		status: "failed", reason: "the work was never verified",
	})
	if !strings.Contains(empty, "No revision of this work was ever verified") {
		t.Errorf("a run with nothing verified did not say so:\n%s", empty)
	}
}

// TestTheRecordSeparatesTheThreeFacts covers the distinction rung 5 collapsed:
// whether the tree passes the floor, whether every gate held, and whether the
// tree is the verified one are three questions, not one.
func TestTheRecordSeparatesTheThreeFacts(t *testing.T) {
	restored := terminalReport(terminalFacts{
		status:            "failed",
		reason:            "a stage the flow requires did not hold",
		floorHeld:         true,
		gatesHeld:         false,
		verifiedRevision:  "28c3375abe72",
		verifiedBecause:   "compiled, tests passed, acceptance matched",
		currentIsVerified: true,
		unresolved:        "3 case(s) untried",
	})
	if !strings.Contains(restored, "builds, passes its tests") {
		t.Errorf("a tree that passes the floor was not said to:\n%s", restored)
	}
	if !strings.Contains(restored, "Not every required gate held") {
		t.Errorf("outstanding gates were not reported:\n%s", restored)
	}
	if strings.Contains(restored, "No revision of this work was ever verified") {
		t.Errorf("a restored verified revision was reported as none:\n%s", restored)
	}
}
