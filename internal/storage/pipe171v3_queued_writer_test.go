package storage

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"testing"
	"time"
)

// PIPE-171v3. Adversarial tests for PIPE-169a's queued writer, written by a
// lane that did not author it. Each one names a claim the file's own doc
// comments make and puts the queue in the state that would break it.

// pipe171v3ProbeDatabase is queuedWriterFixture's scratch table without its
// t.Cleanup close, so a test that closes writers in a loop owns the lifecycle.
func pipe171v3ProbeDatabase(t *testing.T) *Database {
	t.Helper()
	database := openMigratedSchema(t)
	if _, err := database.sql.ExecContext(context.Background(),
		`CREATE TABLE queued_writer_probe (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			payload TEXT NOT NULL
		) STRICT`); err != nil {
		t.Fatal(err)
	}
	return database
}

// TestPIPE171v3_ARecordThatPanicsMustNotWedgeTheDrainGoroutine is the
// one-bad-record property.
//
// The queue carries observational records from every stage in the process, and
// each is written by a closure the queue does not control. A closure that
// panics must cost its own batch and nothing else. Before the fix it cost the
// whole process: the panic unwound through RunInTransaction with the
// transaction still open, and the deferred Conn.Close then blocked forever on
// that transaction's own lock, so the drain goroutine could not even finish
// dying. `finished` never closed, every awaiting caller blocked, and the
// process hung rather than crashing -- which is worse, because a crash at
// least reports itself.
//
// It re-execs the test binary so a regression wedges one child rather than the
// whole suite, and the child carries a deadline so a wedged queue reports as a
// failure rather than a stuck run.
func TestPIPE171v3_ARecordThatPanicsMustNotWedgeTheDrainGoroutine(t *testing.T) {
	if os.Getenv("PIPE171V3_PANIC_CHILD") == "1" {
		pipe171v3PanicChild(t)
		return
	}
	command := exec.Command(os.Args[0],
		"-test.run", "TestPIPE171v3_ARecordThatPanicsMustNotWedgeTheDrainGoroutine",
		"-test.v", "-test.timeout=90s")
	command.Env = append(os.Environ(), "PIPE171V3_PANIC_CHILD=1")
	output, err := command.CombinedOutput()
	if err != nil {
		t.Fatalf("a panicking record did not stay contained: %v\n%s",
			err, pipe171v3Tail(string(output)))
	}
}

// pipe171v3PanicChild runs inside the re-exec'd process.
func pipe171v3PanicChild(t *testing.T) {
	t.Helper()
	database := pipe171v3ProbeDatabase(t)
	t.Cleanup(func() { _ = database.Close(context.Background()) })
	writer := database.Writer()

	if !writer.EnqueueObservational(func(*Transaction) error {
		panic("one bad observational record")
	}) {
		t.Fatal("the panicking record was refused before it could be tried")
	}

	// Wait for the panicking record's own batch to be accounted for before
	// offering the next one. A batch is all-or-nothing by design, so a record
	// batched alongside the bad one is meant to fail with it; the property
	// under test is that the queue is still there for the batch AFTER.
	pipe171v3WaitForFailed(t, writer, 1)

	// The queue must still be alive. This record shares no batch with the
	// panicking one and must commit like any other.
	survived := make(chan error, 1)
	go func() {
		survived <- writer.EnqueueAwaitable(
			context.Background(), probeWrite("after-the-panic"), false)
	}()
	select {
	case err := <-survived:
		if err != nil {
			t.Fatalf("the queue stopped accepting work after one bad record: %v", err)
		}
	case <-time.After(20 * time.Second):
		t.Fatal("the queue wedged: a record enqueued after a panicking one " +
			"never committed and never failed")
	}
	if count := probeCount(t, database); count != 1 {
		t.Fatalf("committed %d rows, want only the record that followed the panic",
			count)
	}
	// The panicking record's batch is a counted failure, not a silent loss.
	if stats := writer.Stats(); stats.Failed == 0 {
		t.Errorf("the panicking record was not counted as failed: %+v", stats)
	}
}

func pipe171v3Tail(text string) string {
	const limit = 4000
	if len(text) <= limit {
		return text
	}
	return "..." + text[len(text)-limit:]
}

// TestPIPE171v3_AnAwaitableCallerRacingCloseMustNotBlockForever takes the
// shutdown-loses-nothing claim literally.
//
// EnqueueAwaitable checks `closed` and then sends onto the queue, and Close can
// land between the two. Once Close's stop channel is shut, the enqueue's select
// has two ready cases and Go picks between them at random, so a record can be
// accepted onto the queue after drainRemaining has already emptied it and
// returned. Nobody will ever deliver that record's outcome, and a caller
// holding a context.Background waits for it forever: the drain goroutine has
// exited, so the wait has no end.
//
// Every caller must leave with an answer -- the commit's outcome, or
// ErrQueuedWriterClosed. A caller that leaves with neither is the leak.
func TestPIPE171v3_AnAwaitableCallerRacingCloseMustNotBlockForever(t *testing.T) {
	database := pipe171v3ProbeDatabase(t)
	t.Cleanup(func() { _ = database.Close(context.Background()) })

	// The window is a handful of instructions wide, so the pressure has to be
	// sustained rather than one-shot: callers loop until the writer refuses
	// them, which keeps a supply of goroutines sitting between the closed
	// check and the queue send for as long as the shutdown takes. A single
	// burst released before Close is mostly through the window before the
	// close goroutine is even scheduled, and misses the race entirely.
	const attempts = 25
	const workers = 48
	const roundsPerWorker = 6
	for attempt := 0; attempt < attempts; attempt++ {
		// A writer per attempt rather than a database per attempt: the race is
		// in the writer's own shutdown, and migrating a fresh schema twenty
		// five times would make this test cost a minute to prove a millisecond.
		writer := newQueuedWriter(database, func(string) {})
		finished := make(chan struct{}, workers)
		for index := 0; index < workers; index++ {
			go func() {
				defer func() { finished <- struct{}{} }()
				for round := 0; round < roundsPerWorker; round++ {
					err := writer.EnqueueAwaitable(
						context.Background(), probeWrite("racing-close"), false)
					if err == nil {
						continue
					}
					// Either outcome is honest. Only silence is not.
					if errors.Is(err, ErrQueuedWriterClosed) {
						return
					}
					t.Errorf("attempt %d: unexpected outcome: %v", attempt, err)
					return
				}
			}()
		}
		go func() { _ = writer.Close() }()

		deadline := time.After(20 * time.Second)
		for index := 0; index < workers; index++ {
			select {
			case <-finished:
			case <-deadline:
				t.Fatalf("attempt %d: %d of %d awaitable callers were never told "+
					"anything -- a record was accepted onto the queue after the "+
					"drain goroutine had already exited, so nobody is left to "+
					"deliver its outcome", attempt, workers-index, workers)
			}
		}
	}
}

// pipe171v3WaitForAccepted blocks until the writer has taken `target` records.
func pipe171v3WaitForAccepted(t *testing.T, writer *QueuedWriter, target uint64) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if writer.Stats().Accepted >= target {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatalf("the writer never accepted %d records: %+v", target, writer.Stats())
}

// pipe171v3WaitForFailed blocks until the writer has accounted for `target`
// records as failed, which is how a test knows a batch has been flushed.
func pipe171v3WaitForFailed(t *testing.T, writer *QueuedWriter, target uint64) {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		if writer.Stats().Failed >= target {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatalf("the writer never failed %d records: %+v", target, writer.Stats())
}
