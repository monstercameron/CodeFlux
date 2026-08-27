package storage

// PIPE-169a: the queued writer.
//
// SQLite takes one writer at a time. Every observational record that wants a
// transaction of its own therefore queues behind every other write in the
// process, and the run's own governance writes -- the ones with a consequence
// attached -- wait behind them. This file gives the bulk streams somewhere
// else to go: one bounded queue, one goroutine that owns it, and one
// transaction per batch instead of one per record.
//
// WHAT MAY NOT USE IT is the more important half of the contract. Governance
// writes -- ledger rows, turns, accounting -- stay synchronous and
// transactional, because durability-before-consequence is settled here
// (PIPE-166a's emit-after-durable-write proof). A queued write is durable at
// some point after it is accepted, which is exactly the property a governance
// write may not have: nothing may act on a fact that is still in a buffer.
// Routing one through this queue is a defect by definition, not a tuning
// choice, and QueuedWrite's doc comment says so where a caller will read it.
//
// The queue is for OBSERVATIONAL and BULK streams only: stage-log records,
// provider-turn observations, narration fan-out, and virtual-output blobs.

import (
	"context"
	"errors"
	"fmt"
	"os"
	"runtime/debug"
	"sync"
	"sync/atomic"
	"time"
)

// Registered bounds (PIPE-169a). Every number here is a bound a reader may
// need to reason about under load, so each is named, given a value, and given
// the reason it has that value rather than another.
const (
	// queuedWriterQueueCapacity bounds the records waiting to be written.
	// Four thousand keeps the queue's own memory trivial for the small
	// records it is meant to carry while absorbing a burst far larger than
	// any single stage's output. A full queue is a real condition with a real
	// consequence -- dropped observational records -- rather than unbounded
	// growth, which is the trade AGENTS.md asks for by name.
	queuedWriterQueueCapacity = 4096

	// queuedWriterBatchRecords is the first of the two flush triggers. Sixty
	// four records is small enough that one batch's transaction is short --
	// SQLite has one writer, so a long batch delays every other writer -- and
	// large enough that a burst amortizes the per-transaction cost across
	// dozens of records instead of paying it each time.
	queuedWriterBatchRecords = 64

	// queuedWriterBatchInterval is the second flush trigger, and it is also
	// THE MONITOR'S STALENESS BOUND. runmonitor polls this database from a
	// separate process, so it can only ever see committed rows; the longest a
	// record can sit invisible to it is one batch interval. Its narration
	// cadence is on the order of seconds, so 250ms is comfortably beneath the
	// resolution anyone reads it at, while still batching a burst usefully.
	queuedWriterBatchInterval = 250 * time.Millisecond

	// queuedWriterInFlightBlobs bounds how many virtual-output blobs may be
	// waiting at once. Blobs are orders of magnitude larger than the
	// observational records sharing the queue, so bounding them by COUNT
	// alongside VirtualOutputMaximumBytes bounds the queue's real memory:
	// eight in flight at the per-blob ceiling is the worst case, and an
	// awaitable caller blocking for a slot is correct backpressure rather
	// than a failure.
	queuedWriterInFlightBlobs = 8

	// queuedWriterShutdownTimeout bounds the flush a closing database waits
	// for. Shutdown must not lose buffered records, and it also must not hang
	// a process forever on a database that has stopped accepting writes, so
	// the wait is bounded and a timeout is reported rather than swallowed.
	queuedWriterShutdownTimeout = 10 * time.Second
)

// defaultQueuedWriterWarning reports queue pressure on stderr, the same place
// the stage log's own drop warning goes (PIPE-166a). Package-level rather than
// a logger dependency: this file is beneath every logging choice the process
// makes, and a full queue must be reportable before any of them exist.
func defaultQueuedWriterWarning(message string) {
	fmt.Fprintln(os.Stderr, "codeflux: "+message)
}

// ErrQueuedWriterClosed is returned to an awaitable caller that arrives after
// the writer has stopped. It is a distinct error because the caller's record
// was never accepted -- retrying against a closed database will not help, and
// a caller that cannot tell this from a commit failure would retry forever.
var ErrQueuedWriterClosed = errors.New("the queued writer is closed")

// QueuedWrite is one record's contribution to a batch transaction.
//
// It runs INSIDE a transaction shared with the rest of its batch, so it must
// do nothing but write: no I/O, no locking, no blocking. A batch is committed
// or rolled back as a unit, which is the reason this may carry only
// observational or bulk work -- a governance write cannot accept "durable
// unless something else in the same batch failed" as its durability rule.
//
// IT MUST NOT CARRY A CANCELLABLE CONTEXT into the statements it runs. The
// transaction belongs to the whole batch, so a statement that fails because
// one caller's context was cancelled rolls back every stranger's record
// alongside it -- and that caller's own record too, which contradicts what
// EnqueueAwaitable promises a caller that stops waiting. Use
// context.WithoutCancel, or context.Background, for the statements themselves;
// the caller's context still governs the enqueue and the wait.
type QueuedWrite func(*Transaction) error

// QueuedWriterStats is what the writer will say about itself, for the monitor
// and for tests that need to prove batching actually batched.
type QueuedWriterStats struct {
	// Accepted counts records taken onto the queue.
	Accepted uint64
	// Dropped counts observational records refused because the queue was
	// full. Counted rather than logged per record: a full queue drops in
	// bursts, and a line per drop would bury the warning that matters.
	Dropped uint64
	// Committed counts records whose batch transaction committed.
	Committed uint64
	// Failed counts records accepted onto the queue whose batch then failed
	// to commit. Kept apart from Dropped because they are different facts: a
	// drop was refused at the door, a failure was accepted and then lost.
	Failed uint64
	// Batches counts committed transactions. Committed divided by Batches is
	// the batching factor a load test asserts on.
	Batches uint64
}

// queuedRecord is one queued write plus, for an awaitable caller, the channel
// its outcome is delivered on.
type queuedRecord struct {
	write QueuedWrite
	// done is nil for an observational record -- nobody is waiting -- and
	// buffered with room for one result otherwise, so the drain goroutine
	// never blocks delivering an outcome to a caller that has gone away.
	done chan error
	// release returns a blob's in-flight slot once the record leaves the
	// queue. Nil for records that took no slot.
	release func()
}

// QueuedWriter owns one bounded queue and the single goroutine that drains it.
type QueuedWriter struct {
	database *Database
	queue    chan queuedRecord
	blobs    chan struct{}

	stop      chan struct{}
	finished  chan struct{}
	closeOnce sync.Once
	closed    atomic.Bool

	warnOnce sync.Once
	warn     func(string)

	accepted  atomic.Uint64
	dropped   atomic.Uint64
	committed atomic.Uint64
	failed    atomic.Uint64
	batches   atomic.Uint64
}

// newQueuedWriter starts the drain goroutine for one database.
func newQueuedWriter(database *Database, warn func(string)) *QueuedWriter {
	if warn == nil {
		warn = func(string) {}
	}
	writer := &QueuedWriter{
		database: database,
		queue:    make(chan queuedRecord, queuedWriterQueueCapacity),
		blobs:    make(chan struct{}, queuedWriterInFlightBlobs),
		stop:     make(chan struct{}),
		finished: make(chan struct{}),
		warn:     warn,
	}
	go writer.drain()
	return writer
}

// Stats reports the writer's accounting.
func (writer *QueuedWriter) Stats() QueuedWriterStats {
	if writer == nil {
		return QueuedWriterStats{}
	}
	return QueuedWriterStats{
		Accepted:  writer.accepted.Load(),
		Dropped:   writer.dropped.Load(),
		Committed: writer.committed.Load(),
		Failed:    writer.failed.Load(),
		Batches:   writer.batches.Load(),
	}
}

// EnqueueObservational offers a record and never blocks.
//
// This is PIPE-166a's sink discipline: an observational stream must not be
// able to stall the work it observes, so a full queue refuses the record and
// counts it. The refusal is reported once -- a burst that fills the queue
// drops many records and a line each would bury the one line that matters --
// and the running total stays available through Stats for anyone who wants
// the magnitude.
//
// It returns whether the record was accepted, so a caller that genuinely
// cannot tolerate loss can notice. Most callers correctly ignore it.
func (writer *QueuedWriter) EnqueueObservational(write QueuedWrite) bool {
	if writer == nil || write == nil || writer.closed.Load() {
		return false
	}
	select {
	case writer.queue <- queuedRecord{write: write}:
		writer.accepted.Add(1)
		return true
	default:
		writer.dropped.Add(1)
		writer.warnOnce.Do(func() {
			writer.warn(fmt.Sprintf(
				"the storage write queue is full (capacity %d); observational "+
					"records are being dropped and counted, and this warning "+
					"is reported once rather than per record",
				queuedWriterQueueCapacity))
		})
		return false
	}
}

// EnqueueAwaitable offers a record and waits for its batch to commit.
//
// A virtual output must not silently vanish: the caller asked for an export
// and gets either the durable fact or the error explaining why it is not
// durable. So this blocks -- for a queue slot, and then for the commit -- and
// returns the batch's outcome.
//
// blob marks a record carrying a virtual-output payload, which additionally
// waits for one of the bounded in-flight blob slots. That wait is the queue's
// memory bound doing its job, not a failure, so it is not an error condition.
func (writer *QueuedWriter) EnqueueAwaitable(
	ctx context.Context, write QueuedWrite, blob bool,
) error {
	if writer == nil || write == nil {
		return errors.New("queued writer and write must not be nil")
	}
	if writer.closed.Load() {
		return ErrQueuedWriterClosed
	}
	release := func() {}
	if blob {
		select {
		case writer.blobs <- struct{}{}:
			var once sync.Once
			release = func() { once.Do(func() { <-writer.blobs }) }
		case <-ctx.Done():
			return ctx.Err()
		case <-writer.stop:
			return ErrQueuedWriterClosed
		}
	}
	record := queuedRecord{write: write, done: make(chan error, 1), release: release}
	select {
	case writer.queue <- record:
		writer.accepted.Add(1)
	case <-ctx.Done():
		release()
		return ctx.Err()
	case <-writer.stop:
		release()
		return ErrQueuedWriterClosed
	}
	select {
	case err := <-record.done:
		return err
	case <-writer.finished:
		// The drain goroutine has returned. Either it committed this record
		// on its way out -- an outcome already sitting in the buffered done
		// channel, since commit delivers before drain returns -- or the record
		// was accepted after drainRemaining had emptied the queue and nobody
		// will ever write it. Without this case that second caller waits on a
		// channel with no sender left, which for a context.Background caller
		// is forever.
		select {
		case err := <-record.done:
			return err
		default:
			release()
			return ErrQueuedWriterClosed
		}
	case <-ctx.Done():
		// The record stays queued and will still be written; only this caller
		// stopped waiting. Saying so is more honest than implying the write
		// was cancelled, because it was not.
		return fmt.Errorf(
			"stopped waiting for the queued write to commit: %w", ctx.Err())
	}
}

// drain is the single goroutine that owns the queue.
//
// It accumulates records until either trigger fires and then commits them in
// one transaction. The timer starts when a batch's FIRST record arrives, not
// on a fixed tick: a batch's age is what the interval is meant to bound, and a
// free-running ticker would flush a one-record batch immediately after a
// commit and hold a full one for almost a whole interval.
func (writer *QueuedWriter) drain() {
	defer close(writer.finished)
	batch := make([]queuedRecord, 0, queuedWriterBatchRecords)
	timer := time.NewTimer(queuedWriterBatchInterval)
	if !timer.Stop() {
		<-timer.C
	}
	timerRunning := false
	stopTimer := func() {
		if timerRunning && !timer.Stop() {
			<-timer.C
		}
		timerRunning = false
	}
	flush := func() {
		if len(batch) == 0 {
			return
		}
		stopTimer()
		writer.commit(batch)
		batch = batch[:0]
	}
	for {
		select {
		case record := <-writer.queue:
			batch = append(batch, record)
			if len(batch) == 1 {
				timer.Reset(queuedWriterBatchInterval)
				timerRunning = true
			}
			if len(batch) >= queuedWriterBatchRecords {
				flush()
			}
		case <-timer.C:
			timerRunning = false
			flush()
		case <-writer.stop:
			// SHUTDOWN LOSES NOTHING. Everything already queued is taken and
			// committed before this goroutine returns, which is the
			// run-end-never-loses-buffered-records rule. Enqueue refuses new
			// records once closed is set, so this terminates.
			writer.drainRemaining(&batch, flush)
			flush()
			return
		}
	}
}

// drainRemaining moves every record still queued into the batch, flushing
// whenever the batch fills, so a shutdown with more than one batch pending
// still commits all of it.
func (writer *QueuedWriter) drainRemaining(batch *[]queuedRecord, flush func()) {
	for {
		select {
		case record := <-writer.queue:
			*batch = append(*batch, record)
			if len(*batch) >= queuedWriterBatchRecords {
				flush()
			}
		default:
			return
		}
	}
}

// commit writes one batch in one transaction and reports the outcome to every
// awaitable caller in it.
//
// A batch is all-or-nothing, so one record's failure fails its neighbours.
// That is acceptable precisely because governance writes are excluded: an
// observational record lost alongside a bad one is a counted loss, and an
// awaitable caller is told the error rather than left believing its export
// landed.
func (writer *QueuedWriter) commit(batch []queuedRecord) {
	err := writer.database.RunInTransaction(
		context.Background(), func(transaction *Transaction) error {
			for _, record := range batch {
				if record.write == nil {
					continue
				}
				if writeErr := writer.runOneWrite(
					record.write, transaction,
				); writeErr != nil {
					return writeErr
				}
			}
			return nil
		})
	if err == nil {
		writer.batches.Add(1)
		writer.committed.Add(uint64(len(batch)))
	} else {
		writer.failed.Add(uint64(len(batch)))
	}
	for _, record := range batch {
		if record.release != nil {
			record.release()
		}
		if record.done != nil {
			record.done <- err
		}
	}
}

// runOneWrite executes one record's write and turns a panic into an error.
//
// The queue writes closures it does not own, from every stage in the process,
// and a panic in one of them must cost its own batch and nothing more. Letting
// it unwind costs the process instead: it leaves RunInTransaction's
// transaction open, so the deferred Conn.Close blocks on that transaction's
// own lock and the drain goroutine never finishes dying -- `finished` stays
// open, every awaiting caller stays blocked, and the process hangs rather than
// crashing. Recovering here instead hands RunInTransaction an ordinary error,
// which rolls the batch back, releases the connection, and lets the next batch
// run.
//
// The batch still fails as a unit. That is the documented bargain, and it is
// the recovery's whole scope: containment, not rescue.
func (writer *QueuedWriter) runOneWrite(
	write QueuedWrite, transaction *Transaction,
) (err error) {
	defer func() {
		recovered := recover()
		if recovered == nil {
			return
		}
		// The stack goes to the warning sink rather than into the error: the
		// awaiting caller needs to know its batch failed and why in one line,
		// and whoever debugs the panicking closure needs the frames.
		writer.warn(fmt.Sprintf(
			"a queued write panicked and its batch was rolled back: %v\n%s",
			recovered, debug.Stack()))
		err = fmt.Errorf("the queued write panicked: %v", recovered)
	}()
	return write(transaction)
}

// Close stops accepting records, flushes everything already queued, and waits
// for the drain goroutine to finish.
//
// Bounded, because a close that can hang forever turns a stuck database into a
// stuck process. A timeout is reported rather than swallowed: buffered records
// were lost and the caller is entitled to know.
func (writer *QueuedWriter) Close() error {
	if writer == nil {
		return nil
	}
	var result error
	writer.closeOnce.Do(func() {
		writer.closed.Store(true)
		close(writer.stop)
		select {
		case <-writer.finished:
		case <-time.After(queuedWriterShutdownTimeout):
			result = fmt.Errorf(
				"the storage write queue did not flush within %s; %d record(s) "+
					"were accepted and %d committed",
				queuedWriterShutdownTimeout,
				writer.accepted.Load(), writer.committed.Load())
		}
	})
	return result
}

// Writer returns the database's queued writer, starting it on first use.
//
// Lazy rather than started at Open so a database nothing queues against never
// owns a goroutine -- most tests, and every read-only consumer such as the
// monitor's own connection. Started under a sync.Once, so concurrent first
// callers get the same writer rather than racing two drain goroutines onto one
// queue.
func (database *Database) Writer() *QueuedWriter {
	if database == nil {
		return nil
	}
	database.writerOnce.Do(func() {
		database.writer = newQueuedWriter(database, defaultQueuedWriterWarning)
	})
	return database.writer
}
