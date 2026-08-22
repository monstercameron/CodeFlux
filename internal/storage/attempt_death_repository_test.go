package storage

import (
	"strings"
	"testing"

	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/events"
)

// PIPE-147i. The distribution has to be trustworthy before it is worth
// querying, which means two properties: it counts what actually happened, and
// it keeps apart the cases whose difference the epoch's decisions rest on.

func attemptDeath(
	sessionID domain.SessionID,
	task Task,
	attempt uint32,
	phase, gate, correction, cause string,
	terminal bool,
) events.NewSessionEvent {
	taskID := task.ID
	return events.NewSessionEvent{
		SessionID: sessionID, ThreadID: task.ThreadID, TaskID: &taskID,
		Kind: events.KindAttemptDeath, PayloadVersion: 1,
		Payload: AttemptDeathEvent(attempt, phase, gate, correction, cause, terminal),
	}
}

// TestPIPE147i_TheDistributionMatchesAHandTally is the reconciliation the
// ticket asks for, performed against a journal whose contents are known
// exactly.
//
// The tally below is written out by hand from the events above it, in the same
// way a person reads a run report: five deaths, four buckets, one of which was
// reached twice by the same attempt.
func TestPIPE147i_TheDistributionMatchesAHandTally(t *testing.T) {
	repositories, task, sessionID := createSessionEventFixture(t, 84_100)
	for _, event := range []events.NewSessionEvent{
		attemptDeath(sessionID, task, 1, "adaptive-planning", "literal-grounding", "advisory-annotate", "literal is not grounded by exact evidence", false),
		attemptDeath(sessionID, task, 1, "adaptive-planning", "literal-grounding", "advisory-annotate", "literal is not grounded by exact evidence", false),
		attemptDeath(sessionID, task, 2, "adaptive-planning", "print-only", "semantic-block", "print only", false),
		attemptDeath(sessionID, task, 3, "coding", "", "none", "the run wrote no program", true),
		attemptDeath(sessionID, task, 3, "adaptive-planning", "literal-grounding", "advisory-annotate", "literal is not grounded by exact evidence", true),
	} {
		if _, err := repositories.PersistSessionEvent(t.Context(), event); err != nil {
			t.Fatalf("persist attempt death: %v", err)
		}
	}

	distribution, err := repositories.AttemptDeathDistributionForTask(t.Context(), task.ID)
	if err != nil {
		t.Fatalf("read distribution: %v", err)
	}
	if distribution.TotalDeaths != 5 {
		t.Fatalf("total deaths = %d, want the 5 that were written", distribution.TotalDeaths)
	}
	if len(distribution.Causes) != 4 {
		t.Fatalf("buckets = %d, want 4: %#v", len(distribution.Causes), distribution.Causes)
	}

	// Largest bucket first: two retried advisory literal-grounding deaths, both
	// from attempt 1. Deaths and Attempts differ here on purpose -- that is the
	// case the two counters exist to separate, and it is the shape rung 151
	// actually produced when one attempt hit the same gate twice in a row.
	top := distribution.Causes[0]
	if top.Gate != "literal-grounding" || top.Correction != "advisory-annotate" ||
		top.Terminal || top.Deaths != 2 || top.Attempts != 1 {
		t.Fatalf("top bucket = %#v, want 2 retried advisory literal-grounding deaths from 1 attempt", top)
	}

	// THE DISTINCTION THE EPOCH RESTS ON: a death on a demoted check and a
	// death on a semantic block must not share a bucket, and a retried death
	// must not be counted as a terminal one.
	advisory, semantic, terminalAdvisory, unattributed := uint64(0), uint64(0), uint64(0), uint64(0)
	for _, cause := range distribution.Causes {
		switch {
		case cause.Correction == "advisory-annotate" && !cause.Terminal:
			advisory += cause.Deaths
		case cause.Correction == "advisory-annotate" && cause.Terminal:
			terminalAdvisory += cause.Deaths
		case cause.Correction == "semantic-block":
			semantic += cause.Deaths
		case cause.Correction == "none":
			unattributed += cause.Deaths
		}
	}
	if advisory != 2 || terminalAdvisory != 1 || semantic != 1 || unattributed != 1 {
		t.Fatalf("hand tally disagrees: advisory=%d terminal-advisory=%d semantic=%d unattributed=%d "+
			"(want 2/1/1/1)", advisory, terminalAdvisory, semantic, unattributed)
	}
}

// TestPIPE147i_AnUnattributableDeathIsRecordedWithNoGate. A fabricated
// attribution is worse than an absent one: it moves a death into a bucket whose
// size is being used to decide whether a gate earns its keep.
func TestPIPE147i_AnUnattributableDeathIsRecordedWithNoGate(t *testing.T) {
	repositories, task, sessionID := createSessionEventFixture(t, 84_101)
	if _, err := repositories.PersistSessionEvent(t.Context(),
		attemptDeath(sessionID, task, 1, "coding", "", "none", "the run wrote no program", true),
	); err != nil {
		t.Fatal(err)
	}
	distribution, err := repositories.AttemptDeathDistributionForTask(t.Context(), task.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(distribution.Causes) != 1 {
		t.Fatalf("buckets = %d, want 1", len(distribution.Causes))
	}
	if distribution.Causes[0].Gate != "" || distribution.Causes[0].Correction != "none" {
		t.Fatalf("an unattributable death was given a gate: %#v", distribution.Causes[0])
	}
	lines := distribution.Summary(0)
	if len(lines) != 1 || lines[0] == "" {
		t.Fatalf("summary = %#v", lines)
	}
	// It reads as an absence, not as an empty column.
	if !strings.Contains(lines[0], "gate=(no gate)") {
		t.Fatalf("summary does not state the absence: %#v", lines)
	}
}

// TestPIPE147i_TheOrderingIsStableAcrossReplays. Two replays of the same
// journal must produce the same report, or the difference costs somebody an
// hour of explaining.
func TestPIPE147i_TheOrderingIsStableAcrossReplays(t *testing.T) {
	repositories, task, sessionID := createSessionEventFixture(t, 84_102)
	// Several buckets of equal size, which is the case a map-order bug shows
	// up in and a size-only ordering cannot resolve.
	for index, gate := range []string{"print-only", "literal-grounding", "one-line-framing", "requires-key"} {
		if _, err := repositories.PersistSessionEvent(t.Context(),
			attemptDeath(sessionID, task, uint32(index+1), "adaptive-planning", gate, "semantic-block", gate, false),
		); err != nil {
			t.Fatal(err)
		}
	}
	first, err := repositories.AttemptDeathDistributionForTask(t.Context(), task.ID)
	if err != nil {
		t.Fatal(err)
	}
	for replay := 0; replay < 10; replay++ {
		again, err := repositories.AttemptDeathDistributionForTask(t.Context(), task.ID)
		if err != nil {
			t.Fatal(err)
		}
		if len(again.Causes) != len(first.Causes) {
			t.Fatalf("replay %d produced %d buckets, first produced %d", replay, len(again.Causes), len(first.Causes))
		}
		for index := range first.Causes {
			if again.Causes[index] != first.Causes[index] {
				t.Fatalf("replay %d differs at bucket %d: %#v vs %#v",
					replay, index, again.Causes[index], first.Causes[index])
			}
		}
	}
}

// TestPIPE147i_ATaskWithNoDeathsReportsZeroRatherThanNothing. A silent empty
// result reads as "not measured"; the whole point is that it now is.
func TestPIPE147i_ATaskWithNoDeathsReportsZeroRatherThanNothing(t *testing.T) {
	repositories, task, _ := createSessionEventFixture(t, 84_103)
	distribution, err := repositories.AttemptDeathDistributionForTask(t.Context(), task.ID)
	if err != nil {
		t.Fatalf("a task with no deaths errored: %v", err)
	}
	if distribution.TotalDeaths != 0 || len(distribution.Causes) != 0 {
		t.Fatalf("distribution = %#v", distribution)
	}
	if lines := distribution.Summary(5); len(lines) != 1 || lines[0] != "attempt deaths: 0 recorded" {
		t.Fatalf("summary = %#v, want an explicit zero", lines)
	}
}

// TestPIPE147i_TheEventRefusesARowThatExplainsNothing. A death with no phase or
// no cause inflates a count and explains nothing, which is worse than no row:
// it makes the distribution look measured.
func TestPIPE147i_TheEventRefusesARowThatExplainsNothing(t *testing.T) {
	repositories, task, sessionID := createSessionEventFixture(t, 84_104)
	for _, testCase := range []struct {
		name  string
		death *events.AttemptDeath
	}{
		{"no phase", &events.AttemptDeath{Attempt: 1, Cause: "something"}},
		{"no cause", &events.AttemptDeath{Attempt: 1, Phase: "coding"}},
		{"no attempt", &events.AttemptDeath{Phase: "coding", Cause: "something"}},
		{"invented correction", &events.AttemptDeath{Attempt: 1, Phase: "coding", Cause: "x", Correction: "probably-fine"}},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			taskID := task.ID
			_, err := repositories.PersistSessionEvent(t.Context(), events.NewSessionEvent{
				SessionID: sessionID, ThreadID: task.ThreadID, TaskID: &taskID,
				Kind: events.KindAttemptDeath, PayloadVersion: 1,
				Payload: events.Payload{AttemptDeath: testCase.death},
			})
			if err == nil {
				t.Fatalf("an attempt death that explains nothing was accepted: %#v", testCase.death)
			}
		})
	}
}
