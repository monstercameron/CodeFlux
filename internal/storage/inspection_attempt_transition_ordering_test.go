package storage

import (
	"context"
	"testing"
	"time"
)

// TestPIPE139cn_AttemptTransitionInspectionOrdersEqualTimestampsDeterministically
// proves a defect found while building the run-report assembly harness for
// PIPE-139cn/PIPE-139cu: InspectAttemptTransition's statement ordered only by
// `recorded_at_unix_micros DESC`, with no tie-break. Two transitions sharing
// one microsecond timestamp (a real possibility -- the recorded clock is
// microsecond resolution, and two transitions can be persisted inside the
// same microsecond under load) left SQLite free to return them in either
// order on different executions, which is exactly the failure mode this run
// report cannot tolerate: a report bound by Inspect's Limit could truncate a
// different subset of rows on two reads of the identical retained history,
// silently changing what the hostile reviewer sees. The fix adds
// `transition.attempt DESC, transition.ordinal DESC` as an explicit
// tie-break so the same retained rows always sort the same way.
func TestPIPE139cn_AttemptTransitionInspectionOrdersEqualTimestampsDeterministically(t *testing.T) {
	ctx := context.Background()
	repositories, task := createTaskFixture(t, 41300)
	projectID := testProjectID(t, 41300)
	repositoryID := testRepositoryID(t, 41301)
	episode := mustOpenEpisode(t, repositories, 41303, projectID, repositoryID, task)

	// A second Repositories handle over the SAME database, but with a frozen
	// clock, forces every transition below to share one recorded_at value --
	// the tie this test exists to exercise. Legitimate: NewRepositories takes
	// its clock as an explicit parameter for exactly this kind of control.
	frozen := time.Date(2026, 8, 21, 12, 0, 0, 0, time.UTC)
	tiedClock, err := NewRepositories(repositories.database, func() time.Time { return frozen })
	if err != nil {
		t.Fatal(err)
	}

	failure := "deterministic ordering fixture failure"
	const transitionCount = 6
	for attempt := uint64(1); attempt <= transitionCount; attempt++ {
		if _, err := tiedClock.RecordEpisodeAttemptTransition(ctx, RecordEpisodeAttemptTransition{
			ID: testEpisodeID(t, 41400+int(attempt)).String(), EpisodeID: episode.ID,
			Attempt: attempt, Gate: "assembly", NormalizedFailure: &failure,
			Rung: "gpt-5.6-luna/standard", Outcome: EpisodeAttemptOutcomeSentBack,
			IdempotencyKey: testEpisodeID(t, 41400+int(attempt)).String(),
		}); err != nil {
			t.Fatalf("record tied-timestamp transition %d: %v", attempt, err)
		}
	}

	// Confirm the fixture actually produced ties: every row must share the
	// same recorded_at, or this test proves nothing about the tie-break.
	first, err := repositories.Inspect(ctx, InspectionQuery{
		Entity: InspectAttemptTransition, TaskID: task.ID.String(), Limit: MaximumInspectionLimit,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(first.Rows) != transitionCount {
		t.Fatalf("retained %d transitions, want %d", len(first.Rows), transitionCount)
	}
	tiedTimestamp := first.Rows[0].Fields["recorded_at_unix_micros"]
	for _, row := range first.Rows {
		if row.Fields["recorded_at_unix_micros"] != tiedTimestamp {
			t.Fatalf("fixture did not tie every timestamp: %#v", row.Fields)
		}
	}

	// Repeated inspections of the identical retained rows must return
	// byte-identical order every time. Without the tie-break this loop is
	// the one most likely to flake, since SQLite is free to vary tied order
	// between executions of the same statement.
	var wantOrder []string
	for attempt := 0; attempt < 20; attempt++ {
		result, err := repositories.Inspect(ctx, InspectionQuery{
			Entity: InspectAttemptTransition, TaskID: task.ID.String(), Limit: MaximumInspectionLimit,
		})
		if err != nil {
			t.Fatal(err)
		}
		order := make([]string, len(result.Rows))
		for index, row := range result.Rows {
			order[index] = row.Fields["id"]
		}
		if wantOrder == nil {
			wantOrder = order
			continue
		}
		for index := range order {
			if order[index] != wantOrder[index] {
				t.Fatalf("attempt-transition inspection order is not deterministic under equal timestamps:\nfirst:  %v\nlater:  %v", wantOrder, order)
			}
		}
	}

	// The tie-break must be the domain ordering key (attempt, ordinal), not
	// an incidental one: descending attempt, since the statement orders
	// everything DESC.
	for index, id := range wantOrder {
		wantAttempt := transitionCount - index
		wantID := testEpisodeID(t, 41400+wantAttempt).String()
		if id != wantID {
			t.Fatalf("attempt-transition order[%d] = %q, want attempt %d's row %q: %v", index, id, wantAttempt, wantID, wantOrder)
		}
	}
}
