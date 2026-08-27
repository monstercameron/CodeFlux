package coordinator

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/pipeline"
)

// PIPE-166a, at the choke point.
//
// The unit tests in internal/pipeline prove a record renders correctly and a
// sink cannot fail a run. What those cannot prove is the invariant that
// matters most here: that ONE stage decision produces EXACTLY ONE record, and
// that the record describes the row the database actually kept. Both are
// properties of recordMeasured's ordering, not of the logger, so both are
// tested through a real ledger writing to a real database.

// stageLogHarness drives a real ledger with its stage log pointed at a buffer.
type stageLogHarness struct {
	ledger *pipelineLedger
	sink   *bytes.Buffer
}

// closeStageLogAfterTest releases the ledger's sink before the test's
// TempDir is removed.
//
// Registered AFTER pipelineAttemptRepositoriesWithClock has taken its
// t.TempDir, so cleanup order (LIFO) runs this first: sink closed, then
// database closed, then directory removed. Getting that order wrong is not a
// style question on Windows -- an open handle makes the directory
// undeletable, and the failure surfaces as a TempDir cleanup error that names
// nothing about the ledger.
//
// This is what the live wiring exposed: while stageLogRoot resolved empty,
// every ledger in every test opened no file and nothing needed closing. The
// moment storage.DatabasePath landed, the same tests started leaking a real
// handle each.
func closeStageLogAfterTest(t *testing.T, ledger *pipelineLedger) {
	t.Helper()
	t.Cleanup(ledger.closeStageLog)
}

func newStageLogHarness(t *testing.T) *stageLogHarness {
	t.Helper()
	clock := func() time.Time { return time.Date(2026, 8, 27, 12, 0, 0, 0, time.UTC) }
	repositories := pipelineAttemptRepositoriesWithClock(t, clock)
	// A zero run identity, which is what every other ledger test uses:
	// pipelineAttemptScope mints a run ID without creating the run row, so a
	// non-zero one fails the foreign key and the stage is never recorded. The
	// ledger records against the task alone in that case, by design.
	taskID, _ := pipelineAttemptScope(t, repositories)
	ledger := newPipelineLedger(t.Context(), repositories, taskID, domain.RunID{})
	closeStageLogAfterTest(t, ledger)
	sink := &bytes.Buffer{}
	ledger.attachStageLog(pipeline.NewStageLoggerTo(sink, nil))
	return &stageLogHarness{ledger: ledger, sink: sink}
}

// lines decodes every emitted record.
func (harness *stageLogHarness) lines(t *testing.T) []map[string]any {
	t.Helper()
	text := strings.TrimRight(harness.sink.String(), "\n")
	if text == "" {
		return nil
	}
	var records []map[string]any
	for _, line := range strings.Split(text, "\n") {
		var decoded map[string]any
		if err := json.Unmarshal([]byte(line), &decoded); err != nil {
			t.Fatalf("emitted a line that is not JSON: %v (%s)", err, line)
		}
		records = append(records, decoded)
	}
	return records
}

// TestPIPE166a_EveryStageDecisionEmitsExactlyOneRecord is the harness
// invariant's first half.
//
// Exactly one, for each of the three verdicts a stage can reach. Not "at least
// one", because a duplicated record makes a reader count a stage twice; not
// "at most one", because a missing one makes the log an unreliable narrator of
// the run it claims to describe.
func TestPIPE166a_EveryStageDecisionEmitsExactlyOneRecord(t *testing.T) {
	harness := newStageLogHarness(t)

	harness.ledger.decide(t.Context(), pipeline.StageAtoms,
		held("3 atomic function(s)", map[string]any{"atoms": 3, "molecules": 1}))
	harness.ledger.decide(t.Context(), pipeline.StageMolecules,
		skippedEnvelope("the run composed nothing",
			pipeline.NewEmptyPopulationSkip(
				"boundary compositions among the produced functions",
				"atom/molecule classification of the parsed produced source")))
	harness.ledger.decide(t.Context(), pipeline.StageAtomExampleTests,
		broke("no test mentions Total", map[string]any{
			"untested_atoms": []string{"Total"}, "boundary_atoms": 1,
		}))

	records := harness.lines(t)
	if len(records) != 3 {
		t.Fatalf("3 stage decisions emitted %d record(s)", len(records))
	}

	byStage := map[string]int{}
	for _, record := range records {
		name, _ := record[pipeline.AttrStageName].(string)
		byStage[name]++
	}
	for _, name := range []string{"atoms", "molecules", "atom-example-tests"} {
		if byStage[name] != 1 {
			t.Errorf("stage %s emitted %d record(s), want exactly 1",
				name, byStage[name])
		}
	}

	states := map[string]string{}
	for _, record := range records {
		name, _ := record[pipeline.AttrStageName].(string)
		state, _ := record[pipeline.AttrStageState].(string)
		states[name] = state
	}
	for name, want := range map[string]string{
		"atoms":              string(pipeline.StateSatisfied),
		"molecules":          string(pipeline.StateSkipped),
		"atom-example-tests": string(pipeline.StateFailed),
	} {
		if states[name] != want {
			t.Errorf("stage %s emitted state %q, want %q", name, states[name], want)
		}
	}
}

// TestPIPE166a_TheRecordRoundTripsAgainstTheEnvelopeOfItsRow is the invariant's
// second half, and the reason emission lives after the durable write.
//
// The attributes must describe the row the database kept. Re-deriving them
// from anywhere else — the outcome, a second parse, the caller's copy — would
// let the log and the ledger disagree, which is exactly the class of
// contradiction the PIPE-163 campaign spent seven rounds removing.
func TestPIPE166a_TheRecordRoundTripsAgainstTheEnvelopeOfItsRow(t *testing.T) {
	harness := newStageLogHarness(t)

	evidence := pipeline.NewEmptyPopulationSkip(
		"boundary compositions among the produced functions",
		"atom/molecule classification of the parsed produced source")
	evidence.Population = &pipeline.StagePopulation{
		Subject:  "molecules",
		Examined: 4,
		Derivation: pipeline.EmptyCaseOnly(
			"no produced molecule owes a direct test"),
	}
	outcome := skippedEnvelope("the run composed nothing", evidence)

	harness.ledger.decide(t.Context(), pipeline.StageMolecules, outcome)

	records := harness.lines(t)
	if len(records) != 1 {
		t.Fatalf("one decision emitted %d record(s)", len(records))
	}
	record := records[0]

	// The row the ledger kept, and the envelope it parses back into.
	decided, kept := harness.ledger.history[pipeline.StageMolecules]
	if !kept {
		t.Fatal("the ledger recorded no row for the stage it just decided")
	}
	envelope, violations := pipeline.ParseStageEvidence(decided.evidence)
	if len(violations) != 0 {
		t.Errorf("the persisted row breaks the vocabulary gate: %+v", violations)
	}

	if got, want := record[pipeline.AttrSkipAuthority],
		string(envelope.Skip.Authority); got != want {
		t.Errorf("%s = %v, row says %q", pipeline.AttrSkipAuthority, got, want)
	}
	if got, want := record[pipeline.AttrPopulationSubject],
		envelope.Population.Subject; got != want {
		t.Errorf("%s = %v, row says %q", pipeline.AttrPopulationSubject, got, want)
	}
	if got, want := record[pipeline.AttrPopulationExamined],
		float64(envelope.Population.Examined); got != want {
		t.Errorf("%s = %v, row says %v", pipeline.AttrPopulationExamined, got, want)
	}
	if got, want := record[pipeline.AttrPopulationDerivation],
		string(envelope.Population.Derivation); got != want {
		t.Errorf("%s = %v, row says %q", pipeline.AttrPopulationDerivation, got, want)
	}
	// The digest is what joins the line to the row without copying the
	// evidence into the log.
	if got, want := record[pipeline.AttrEvidenceDigest],
		pipeline.EvidenceDigest(envelope); got != want {
		t.Errorf("%s = %v, which does not identify the row's evidence (%v)",
			pipeline.AttrEvidenceDigest, got, want)
	}
	// The detail is the row's already-redacted one, taken from the record
	// rather than re-derived.
	if got, want := record[pipeline.AttrStageDetail], decided.detail; got != want {
		t.Errorf("%s = %v, row stored %q", pipeline.AttrStageDetail, got, want)
	}
}

// TestPIPE166a_ARefusedDuplicateWriteEmitsNothing pins the ordering that makes
// "exactly one" true.
//
// A stage speaks once per attempt; a second write is refused before it reaches
// storage. A record for the refused write would describe a row the database
// does not have, and would make every duplicate look like two real decisions
// to anything counting lines.
func TestPIPE166a_ARefusedDuplicateWriteEmitsNothing(t *testing.T) {
	harness := newStageLogHarness(t)

	harness.ledger.decide(t.Context(), pipeline.StageAtoms,
		held("3 atomic function(s)", map[string]any{"atoms": 3}))
	harness.ledger.decide(t.Context(), pipeline.StageAtoms,
		broke("a second, contradictory verdict", map[string]any{"atoms": 0}))

	records := harness.lines(t)
	if len(records) != 1 {
		t.Fatalf("a stage written twice emitted %d record(s), want 1: the "+
			"refused duplicate describes a row storage never kept", len(records))
	}
	if state, _ := records[0][pipeline.AttrStageState].(string); state !=
		string(pipeline.StateSatisfied) {
		t.Errorf("the emitted record describes the losing write (%s); the "+
			"log and the database now disagree about the same stage", state)
	}
	if len(harness.ledger.duplicateWrites()) != 1 {
		t.Error("the ledger stopped counting the duplicate, so this test no " +
			"longer exercises the refusal path")
	}
}

// TestPIPE166a_ALedgerWithNoStorageEmitsNothing covers the other early return.
//
// A ledger with no repositories writes no row, so it has nothing to describe.
// Emitting anyway would produce a stage log for a run with no ledger at all,
// which is the most misleading artifact this ticket could produce.
func TestPIPE166a_ALedgerWithNoStorageEmitsNothing(t *testing.T) {
	taskID, _ := domain.NewTaskID()
	runID, _ := domain.NewRunID()
	ledger := newPipelineLedger(t.Context(), nil, taskID, runID)
	closeStageLogAfterTest(t, ledger)
	sink := &bytes.Buffer{}
	ledger.attachStageLog(pipeline.NewStageLoggerTo(sink, nil))

	ledger.decide(t.Context(), pipeline.StageAtoms,
		held("3 atomic function(s)", map[string]any{"atoms": 3}))

	if sink.Len() != 0 {
		t.Errorf("a ledger with no storage emitted %q; the log would describe "+
			"rows no database holds", sink.String())
	}
}

// TestPIPE166a_EmissionNeverFailsAStage is the stability guarantee at the
// ledger, where it actually has to hold.
//
// The unit test proves the logger survives a failing sink. This proves the
// LEDGER does: the stage still records, the history still holds it, and
// nothing about the run changes because the log could not be written.
func TestPIPE166a_EmissionNeverFailsAStage(t *testing.T) {
	clock := func() time.Time { return time.Date(2026, 8, 27, 12, 0, 0, 0, time.UTC) }
	repositories := pipelineAttemptRepositoriesWithClock(t, clock)
	taskID, _ := pipelineAttemptScope(t, repositories)
	ledger := newPipelineLedger(t.Context(), repositories, taskID, domain.RunID{})
	closeStageLogAfterTest(t, ledger)

	stageLog := pipeline.NewStageLoggerTo(alwaysFailingSink{}, nil)
	ledger.attachStageLog(stageLog)

	ledger.decide(t.Context(), pipeline.StageAtoms,
		held("3 atomic function(s)", map[string]any{"atoms": 3}))

	decided, kept := ledger.history[pipeline.StageAtoms]
	if !kept {
		t.Fatal("a stage whose log line could not be written was not recorded")
	}
	if decided.state != pipeline.StateSatisfied {
		t.Errorf("the stage's verdict changed to %s because its log failed",
			decided.state)
	}
	if stageLog.Dropped() != 1 {
		t.Errorf("the dropped line was not counted (%d), so a reader cannot "+
			"discover the log is incomplete", stageLog.Dropped())
	}
}

type alwaysFailingSink struct{}

func (alwaysFailingSink) Write([]byte) (int, error) {
	return 0, errNoSpace
}

var errNoSpace = &sinkError{"no space left on device"}

type sinkError struct{ text string }

func (err *sinkError) Error() string { return err.text }

// TestPIPE166a_TheRunRootIsTheDirectoryHoldingTheDatabase guards the wiring
// that makes production emission real.
//
// It began as the opposite: a sentinel asserting the run root did NOT resolve,
// because storage.Repositories exposed no path accessor and this lane could
// not add one. It was written to fail the moment the reported three-line
// accessor landed, and it did exactly that on 2026-08-27 -- which is what
// flipped it into the guard it is now.
//
// That flip earned its keep immediately. Live emission meant every ledger in
// every test opened a real file, and on Windows an unreleased handle makes the
// containing directory undeletable, so six tests started failing at TempDir
// cleanup with an error naming nothing about the ledger. The wiring being
// inert had hidden a lifecycle that did not exist.
//
// What it holds now: the run root resolves to the directory holding the
// database, and the ledger opened its log there.
func TestPIPE166a_TheRunRootIsTheDirectoryHoldingTheDatabase(t *testing.T) {
	repositories := pipelineAttemptRepositoriesWithClock(t,
		func() time.Time { return time.Date(2026, 8, 27, 12, 0, 0, 0, time.UTC) })
	taskID, _ := pipelineAttemptScope(t, repositories)
	ledger := newPipelineLedger(t.Context(), repositories, taskID, domain.RunID{})
	closeStageLogAfterTest(t, ledger)

	// The storage.DatabasePath accessor landed at integration (2026-08-27),
	// flipping this sentinel from records-the-gap to guards-the-wiring: the
	// run root must resolve to the directory holding the database, and the
	// ledger must have opened its log there.
	root := ledger.stageLogRoot()
	if root == "" {
		t.Fatal("the run root no longer resolves: storage.DatabasePath is " +
			"gone or empty, and production stage-log emission is silently off")
	}
	if ledger.stageLog == nil {
		t.Fatal("a ledger with a resolvable run root opened no stage log")
	}
	// Beside codeflux.sqlite3, which is the whole convention.
	if _, err := os.Stat(filepath.Join(root, "codeflux.sqlite3")); err != nil {
		t.Errorf("the resolved run root holds no database, so it is not the "+
			"run root: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, pipeline.StageLogSinkName)); err != nil {
		t.Errorf("no %s beside the database: %v",
			pipeline.StageLogSinkName, err)
	}
}

// TestPIPE166a_AFailedDurableWriteEmitsNothing is the third early return, and
// the one that makes emission's PLACEMENT load-bearing rather than incidental.
//
// The other two -- a duplicate, a ledger with no storage -- return before the
// write is even attempted, so an emit call almost anywhere in recordMeasured
// would still skip them. This one does not: the write is attempted and fails,
// and only an emit placed AFTER the successful write stays silent. A line here
// would describe a row the database rejected, which is the worst kind of log
// entry: confidently wrong about durable state.
//
// The failure is provoked with a task the database has never heard of, so the
// stage row's foreign key cannot resolve.
func TestPIPE166a_AFailedDurableWriteEmitsNothing(t *testing.T) {
	clock := func() time.Time { return time.Date(2026, 8, 27, 12, 0, 0, 0, time.UTC) }
	repositories := pipelineAttemptRepositoriesWithClock(t, clock)
	// Deliberately NOT pipelineAttemptScope: no project, thread or task row
	// exists for this identity.
	unregistered, _ := domain.NewTaskID()
	ledger := newPipelineLedger(t.Context(), repositories, unregistered, domain.RunID{})
	closeStageLogAfterTest(t, ledger)
	sink := &bytes.Buffer{}
	ledger.attachStageLog(pipeline.NewStageLoggerTo(sink, nil))

	ledger.decide(t.Context(), pipeline.StageAtoms,
		held("3 atomic function(s)", map[string]any{"atoms": 3}))

	if _, kept := ledger.history[pipeline.StageAtoms]; kept {
		t.Fatal("the fixture is meant to make the durable write fail; it " +
			"succeeded, so this test proves nothing")
	}
	if sink.Len() != 0 {
		t.Errorf("a stage whose write the database rejected emitted %q; the "+
			"log now claims a row that does not exist", sink.String())
	}
	// And the claim is released, so the log's silence matches the ledger's
	// own recovery rather than merely coinciding with it.
	if ledger.recorded[pipeline.StageAtoms] {
		t.Error("the failed write left the stage claimed, which would block " +
			"a legitimate retry")
	}
}

// PIPE-166a lifecycle. The stability rule has a sibling.
//
// "Emission never fails a run" says a broken sink must not stop the work.
// That rule alone is satisfied by a logger that silently buffers everything
// and is never flushed, which would lose the entire log of every run — a
// perfectly stable way to record nothing. So the sibling: RUN END NEVER LOSES
// BUFFERED RECORDS.
//
// These pin how the sink's life actually ends in production, because that is
// what the Windows handle leak made visible: while the wiring was inert,
// nothing opened a file, so nothing needed closing and no lifecycle existed to
// be wrong.

// TestPIPE166a_EveryRecordIsOnDiskBeforeTheLogIsClosed is the sibling rule,
// and it holds by construction rather than by remembering to flush.
//
// slog's JSON handler writes one record per Write call and this sink puts that
// straight onto the file descriptor: there is no userspace buffer between a
// stage decision and the disk. So a run killed mid-flight keeps every stage it
// had already decided, which is the property that makes the log usable for
// diagnosing a run that did not finish — the only kind anybody reads a log for.
//
// Asserted by reading the file while the ledger still holds it open. A future
// change that introduces buffering for throughput fails here, which is the
// moment to decide whether an explicit flush on close is worth the records
// lost when a run is killed.
func TestPIPE166a_EveryRecordIsOnDiskBeforeTheLogIsClosed(t *testing.T) {
	clock := func() time.Time { return time.Date(2026, 8, 27, 12, 0, 0, 0, time.UTC) }
	repositories := pipelineAttemptRepositoriesWithClock(t, clock)
	taskID, _ := pipelineAttemptScope(t, repositories)
	ledger := newPipelineLedger(t.Context(), repositories, taskID, domain.RunID{})
	closeStageLogAfterTest(t, ledger)

	root := ledger.stageLogRoot()
	if root == "" || ledger.stageLog == nil {
		t.Fatal("this test needs the live wiring; the run root did not resolve")
	}
	ledger.decide(t.Context(), pipeline.StageAtoms,
		held("3 atomic function(s)", map[string]any{"atoms": 3}))

	// Deliberately BEFORE any close.
	path := filepath.Join(root, pipeline.StageLogSinkName)
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("reading the still-open log: %v", err)
	}
	if !strings.Contains(string(content), `"codeflux.stage.name":"atoms"`) {
		t.Errorf("a decided stage is not on disk until the log is closed, so "+
			"a killed run loses every record it had already made. Log holds: %q",
			string(content))
	}
}

// TestPIPE166a_ClosingTheLedgerTwiceIsSafe pins the idempotence a real run
// depends on.
//
// agent_execution.go closes the ledger explicitly on the completion path, so
// the record is whole before the run announces it is finished, and the
// deferred close registered beside the ledger's construction runs again on the
// way out. Two closes, every successful run. A second close that double-closed
// the file, or panicked, would turn every clean finish into a crash.
func TestPIPE166a_ClosingTheLedgerTwiceIsSafe(t *testing.T) {
	clock := func() time.Time { return time.Date(2026, 8, 27, 12, 0, 0, 0, time.UTC) }
	repositories := pipelineAttemptRepositoriesWithClock(t, clock)
	taskID, _ := pipelineAttemptScope(t, repositories)
	ledger := newPipelineLedger(t.Context(), repositories, taskID, domain.RunID{})
	closeStageLogAfterTest(t, ledger)
	if ledger.stageLog == nil {
		t.Fatal("this test needs the live wiring; no stage log was opened")
	}

	ledger.decide(t.Context(), pipeline.StageAtoms,
		held("3 atomic function(s)", map[string]any{"atoms": 3}))

	ledger.closeStageLog()
	ledger.closeStageLog() // must not panic, double-close or error
	if ledger.stageLog != nil {
		t.Error("the sink survived close, so the handle is still held")
	}

	// And a decision after close writes nothing rather than touching a
	// released handle. A run whose ledger closed early still records its
	// stages durably; only the log stops.
	ledger.decide(t.Context(), pipeline.StageMolecules,
		held("1 composing function", map[string]any{"molecules": 1}))
	if _, kept := ledger.history[pipeline.StageMolecules]; !kept {
		t.Error("a stage decided after the log closed was not recorded; the " +
			"log's lifecycle is affecting the ledger's")
	}
}

// TestPIPE166a_TheRunClosesItsLedgerOnEveryExitPath is the production
// lifecycle, pinned at the one place it is decided.
//
// The sink is opened by newPipelineLedger and released by ledger.close. What
// makes that safe on the paths nobody writes a test for — a panic, a resume
// short-circuit, an early return from a failed attempt — is that the close is
// DEFERRED at the construction site, so it runs during unwinding as readily as
// on a clean return.
//
// Pinned by reading the source, because the guarantee is the deferral itself:
// a future edit turning `defer ledger.close(ctx)` into a plain call at the end
// of the happy path would leave every panicking or early-returning run holding
// its log handle, and no behavioural test in this package would notice.
func TestPIPE166a_TheRunClosesItsLedgerOnEveryExitPath(t *testing.T) {
	source := pipe164aSourceOf(t, "agent_execution.go")
	lines := strings.Split(source, "\n")

	construction := -1
	for index, line := range lines {
		if strings.Contains(line, "newPipelineLedger(ctx,") {
			construction = index
			break
		}
	}
	if construction < 0 {
		t.Fatal("agent_execution.go no longer constructs a pipelineLedger; " +
			"this pin describes a call site that does not exist")
	}
	// The deferral has to be at the construction site, not merely somewhere
	// in the file: a defer registered inside a later branch does not cover
	// the paths that return before reaching it.
	window := strings.Join(lines[construction:min(construction+3, len(lines))], "\n")
	if !strings.Contains(window, "defer ledger.close(ctx)") {
		t.Errorf("the ledger is constructed without a deferred close beside "+
			"it, so a panic or an early return leaves the stage log's file "+
			"handle held for the life of the process. Found instead:\n%s",
			window)
	}
}

// recordingCloser reports whether the sink it belongs to was closed.
type recordingCloser struct{ closed int }

func (closer *recordingCloser) Close() error {
	closer.closed++
	return nil
}

// TestPIPE166a_AttachingASinkClosesTheOneItReplaces pins the fix for the
// handle leak directly, rather than relying on TempDir cleanup to notice it.
//
// newPipelineLedger opens the run's log eagerly, so every attachStageLog after
// construction is replacing a live file handle. Dropping the reference without
// closing leaked it for the life of the process — and on Windows the leak did
// not present as a leak, it presented as six unrelated tests failing to remove
// their temporary directories.
//
// Asserted portably here, so the guarantee holds on platforms that would
// happily delete an open file and never surface the leak at all.
func TestPIPE166a_AttachingASinkClosesTheOneItReplaces(t *testing.T) {
	clock := func() time.Time { return time.Date(2026, 8, 27, 12, 0, 0, 0, time.UTC) }
	repositories := pipelineAttemptRepositoriesWithClock(t, clock)
	taskID, _ := pipelineAttemptScope(t, repositories)
	ledger := newPipelineLedger(t.Context(), repositories, taskID, domain.RunID{})
	closeStageLogAfterTest(t, ledger)

	first := &recordingCloser{}
	ledger.attachStageLog(pipeline.NewStageLoggerTo(&bytes.Buffer{}, first))

	second := &recordingCloser{}
	replacement := pipeline.NewStageLoggerTo(&bytes.Buffer{}, second)
	ledger.attachStageLog(replacement)

	if first.closed != 1 {
		t.Errorf("the replaced sink was closed %d time(s), want 1: its handle "+
			"is leaked for the life of the process", first.closed)
	}
	if second.closed != 0 {
		t.Errorf("the newly attached sink was closed %d time(s); attaching a "+
			"logger must not close it", second.closed)
	}

	// Re-attaching the SAME logger must not close the sink the caller just
	// asked to keep.
	ledger.attachStageLog(replacement)
	if second.closed != 0 {
		t.Errorf("attaching the same logger twice closed it (%d): a caller "+
			"re-asserting its own sink lost it", second.closed)
	}
}
