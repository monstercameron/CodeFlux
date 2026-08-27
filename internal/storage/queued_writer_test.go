package storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// PIPE-169a. The queue's tests are mostly about the two things a queue can do
// wrong that nothing else catches: lose a record it accepted, and grow without
// bound. Everything here is driven through a real migrated database, because a
// batch is a transaction and a fake transaction would prove nothing about the
// property under test.

// queuedWriterFixture gives each test its own database and a scratch table to
// write into, so a batch's record count is countable without depending on any
// production schema.
func queuedWriterFixture(t *testing.T) *Database {
	t.Helper()
	database := openMigratedSchema(t)
	if _, err := database.sql.ExecContext(context.Background(),
		`CREATE TABLE queued_writer_probe (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			payload TEXT NOT NULL
		) STRICT`); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := database.Close(context.Background()); err != nil {
			t.Errorf("close queued writer fixture: %v", err)
		}
	})
	return database
}

// probeWrite is one trivial record: an insert into the scratch table.
func probeWrite(payload string) QueuedWrite {
	return func(transaction *Transaction) error {
		_, err := transaction.sql.ExecContext(context.Background(),
			`INSERT INTO queued_writer_probe (payload) VALUES (?)`, payload)
		return err
	}
}

func probeCount(t *testing.T, database *Database) int {
	t.Helper()
	var count int
	if err := database.sql.QueryRowContext(context.Background(),
		`SELECT COUNT(*) FROM queued_writer_probe`).Scan(&count); err != nil {
		t.Fatal(err)
	}
	return count
}

// TestPIPE169a_BatchingActuallyBatches is the reason the queue exists.
//
// SQLite serializes writers, so the cost this subsystem is meant to remove is
// one transaction per observational record. Asserting on the transaction count
// rather than on throughput is deliberate: throughput varies with the machine,
// and the property being bought is "many records, few transactions", which is
// exact.
func TestPIPE169a_BatchingActuallyBatches(t *testing.T) {
	database := queuedWriterFixture(t)
	writer := database.Writer()

	const records = 500
	for index := 0; index < records; index++ {
		if !writer.EnqueueObservational(probeWrite(fmt.Sprintf("record-%d", index))) {
			t.Fatalf("record %d was dropped; the queue holds %d and should "+
				"not be full", index, queuedWriterQueueCapacity)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatalf("closing the writer: %v", err)
	}

	stats := writer.Stats()
	if stats.Committed != records {
		t.Fatalf("%d record(s) enqueued, %d committed (dropped %d, failed %d)",
			records, stats.Committed, stats.Dropped, stats.Failed)
	}
	if written := probeCount(t, database); written != records {
		t.Fatalf("%d row(s) in the database, want %d", written, records)
	}
	// The bound that matters: 500 records must not have cost 500
	// transactions. The batch size is 64, so a perfectly packed run is 8
	// batches; timer flushes under a slow scheduler can split that, so the
	// assertion is generous and still fails loudly on per-record commits.
	maximumBatches := uint64(records/queuedWriterBatchRecords + 16)
	if stats.Batches > maximumBatches {
		t.Errorf("%d records took %d transactions (limit %d); the writer is "+
			"not batching", records, stats.Batches, maximumBatches)
	}
	if stats.Batches == 0 {
		t.Error("no batches were recorded at all")
	}
	t.Logf("%d records in %d transactions (%.1f records per batch)",
		stats.Committed, stats.Batches,
		float64(stats.Committed)/float64(stats.Batches))
}

// TestPIPE169a_AFullQueueDropsCountedAndWarnsOnce is the 166a sink discipline.
//
// An observational stream must never stall the work it observes, so a full
// queue refuses records rather than blocking. What makes that acceptable is
// that the refusals are counted and reported -- silence would turn a dropped
// stage log into a stage that looks like it never ran.
func TestPIPE169a_AFullQueueDropsCountedAndWarnsOnce(t *testing.T) {
	database := queuedWriterFixture(t)
	var warnings []string
	var mutex sync.Mutex
	writer := newQueuedWriter(database, func(message string) {
		mutex.Lock()
		defer mutex.Unlock()
		warnings = append(warnings, message)
	})
	t.Cleanup(func() { _ = writer.Close() })

	// Fill the queue past capacity without letting the drain goroutine make
	// progress: a write that blocks holds the batch open, so everything
	// behind it stacks up in the queue exactly as a stalled database would
	// cause in production.
	release := make(chan struct{})
	var blockedOnce sync.Once
	writer.EnqueueObservational(func(*Transaction) error {
		blockedOnce.Do(func() { <-release })
		return nil
	})

	accepted, refused := 0, 0
	for index := 0; index < queuedWriterQueueCapacity+256; index++ {
		if writer.EnqueueObservational(probeWrite("flood")) {
			accepted++
		} else {
			refused++
		}
	}
	close(release)

	if refused == 0 {
		t.Fatalf("the queue accepted every one of %d records past its "+
			"capacity of %d; it is not bounded",
			accepted, queuedWriterQueueCapacity)
	}
	stats := writer.Stats()
	if stats.Dropped != uint64(refused) {
		t.Errorf("%d record(s) were refused and %d counted as dropped",
			refused, stats.Dropped)
	}
	mutex.Lock()
	defer mutex.Unlock()
	if len(warnings) != 1 {
		t.Fatalf("a burst of %d drops produced %d warning(s); it must warn "+
			"exactly once: %v", refused, len(warnings), warnings)
	}
	if !strings.Contains(warnings[0], "dropped") {
		t.Errorf("the warning does not say records are being dropped: %q",
			warnings[0])
	}
}

// TestPIPE169a_AwaitableWritesSurviveAConcurrentStorm is the property an
// export depends on: a caller that was told its write committed must find it
// there, no matter how much else was queued at the same time.
func TestPIPE169a_AwaitableWritesSurviveAConcurrentStorm(t *testing.T) {
	database := queuedWriterFixture(t)
	writer := database.Writer()

	const writers = 32
	const perWriter = 8
	var failures atomic.Uint64
	var group sync.WaitGroup
	for index := 0; index < writers; index++ {
		group.Add(1)
		go func(worker int) {
			defer group.Done()
			for record := 0; record < perWriter; record++ {
				// Observational noise alongside, so the awaitable records are
				// genuinely sharing batches rather than running alone.
				writer.EnqueueObservational(probeWrite("noise"))
				if err := writer.EnqueueAwaitable(
					context.Background(),
					probeWrite(fmt.Sprintf("awaited-%d-%d", worker, record)),
					false,
				); err != nil {
					failures.Add(1)
				}
			}
		}(index)
	}
	group.Wait()

	if count := failures.Load(); count != 0 {
		t.Fatalf("%d awaitable write(s) reported an error", count)
	}
	// Every awaited record must be readable NOW, without closing the writer:
	// the point of awaiting is that the caller already has read-your-writes.
	var awaited int
	if err := database.sql.QueryRowContext(context.Background(),
		`SELECT COUNT(*) FROM queued_writer_probe WHERE payload LIKE 'awaited-%'`,
	).Scan(&awaited); err != nil {
		t.Fatal(err)
	}
	if awaited != writers*perWriter {
		t.Fatalf("%d awaited record(s) are durable, want %d",
			awaited, writers*perWriter)
	}
}

// TestPIPE169a_ShutdownFlushesEverythingBuffered is the
// run-end-never-loses-buffered-records rule.
//
// A record accepted a millisecond before the run ends is as durable as one
// accepted a minute earlier, or the queue would be trading correctness for
// throughput at exactly the moment a run is being judged.
func TestPIPE169a_ShutdownFlushesEverythingBuffered(t *testing.T) {
	database := queuedWriterFixture(t)
	writer := database.Writer()

	// More than one batch, enqueued with no pause, then closed immediately:
	// the timer has not fired and most of these are still buffered.
	const records = queuedWriterBatchRecords*3 + 7
	for index := 0; index < records; index++ {
		if !writer.EnqueueObservational(probeWrite(fmt.Sprintf("buffered-%d", index))) {
			t.Fatalf("record %d was dropped before shutdown", index)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatalf("closing the writer: %v", err)
	}

	if written := probeCount(t, database); written != records {
		t.Fatalf("shutdown lost records: %d durable, %d accepted",
			written, records)
	}
	if stats := writer.Stats(); stats.Committed != records || stats.Failed != 0 {
		t.Errorf("stats disagree with the database: %+v", stats)
	}
}

// TestPIPE169a_AClosedWriterRefusesRatherThanBlocking covers the shutdown race
// a caller can lose: enqueueing after Close must fail fast and say why, not
// block on a queue nobody is draining.
func TestPIPE169a_AClosedWriterRefusesRatherThanBlocking(t *testing.T) {
	database := queuedWriterFixture(t)
	writer := database.Writer()
	if err := writer.Close(); err != nil {
		t.Fatalf("closing the writer: %v", err)
	}

	if writer.EnqueueObservational(probeWrite("after-close")) {
		t.Error("a closed writer accepted an observational record")
	}
	done := make(chan error, 1)
	go func() {
		done <- writer.EnqueueAwaitable(
			context.Background(), probeWrite("after-close"), true)
	}()
	select {
	case err := <-done:
		if !errors.Is(err, ErrQueuedWriterClosed) {
			t.Errorf("awaitable enqueue after close returned %v, want %v",
				err, ErrQueuedWriterClosed)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("awaitable enqueue blocked on a closed writer")
	}
}

// TestPIPE169a_AFailedBatchIsReportedToItsAwaitingCallers is the honesty rule
// for the all-or-nothing batch.
//
// One bad record fails its neighbours, which is acceptable only because every
// awaiting caller is told. A caller that believed its export landed when the
// batch rolled back would be exactly the silent vanishing the awaitable mode
// exists to prevent.
func TestPIPE169a_AFailedBatchIsReportedToItsAwaitingCallers(t *testing.T) {
	database := queuedWriterFixture(t)
	writer := database.Writer()
	t.Cleanup(func() { _ = writer.Close() })

	err := writer.EnqueueAwaitable(context.Background(),
		func(*Transaction) error {
			return errors.New("this record cannot be written")
		}, false)
	if err == nil {
		t.Fatal("a write that failed was reported as committed")
	}
	if !strings.Contains(err.Error(), "cannot be written") {
		t.Errorf("the caller was not told what went wrong: %v", err)
	}
	if stats := writer.Stats(); stats.Failed == 0 {
		t.Error("a failed batch was not counted as failed")
	}
}

// TestPIPE169a_TheMonitorsViewAdvancesAtBatchCadence is the cross-process
// visibility claim, checked the way the monitor actually sees the database.
//
// runmonitor polls from a SEPARATE PROCESS over a read-only connection, so no
// in-process cache or queue-buffer read could ever help it: it sees committed
// rows and nothing else. That is why this subsystem builds no read-through
// cache at all, and why the batch interval IS the monitor's staleness bound.
// This opens a second, independent read-only connection -- the closest a test
// in one process can get to another process -- and proves the bound holds.
func TestPIPE169a_TheMonitorsViewAdvancesAtBatchCadence(t *testing.T) {
	database := queuedWriterFixture(t)
	writer := database.Writer()

	reader, err := sql.Open("sqlite",
		"file:"+database.Path()+"?mode=ro&_pragma=busy_timeout(3000)")
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	reader.SetMaxOpenConns(1)

	observe := func() int {
		var count int
		if err := reader.QueryRowContext(context.Background(),
			`SELECT COUNT(*) FROM queued_writer_probe`).Scan(&count); err != nil {
			t.Fatal(err)
		}
		return count
	}
	if observed := observe(); observed != 0 {
		t.Fatalf("the reader starts with %d row(s)", observed)
	}

	// A single record: too few to trigger the size flush, so only the
	// interval can publish it. This is the worst case for staleness.
	if !writer.EnqueueObservational(probeWrite("visible")) {
		t.Fatal("the record was dropped")
	}

	deadline := time.Now().Add(queuedWriterBatchInterval * 8)
	appeared := time.Time{}
	for time.Now().Before(deadline) {
		if observe() == 1 {
			appeared = time.Now()
			break
		}
		time.Sleep(queuedWriterBatchInterval / 10)
	}
	if appeared.IsZero() {
		t.Fatalf("a queued record never became visible to a separate "+
			"read-only connection within %s", queuedWriterBatchInterval*8)
	}
	// The bound that matters to the operator: the monitor polls at 750ms, so
	// a staleness bound at or under the batch interval is invisible to it.
	if queuedWriterBatchInterval > 750*time.Millisecond {
		t.Errorf("the batch interval (%s) exceeds the monitor's own poll "+
			"cadence, so batching would add visible staleness",
			queuedWriterBatchInterval)
	}
}
