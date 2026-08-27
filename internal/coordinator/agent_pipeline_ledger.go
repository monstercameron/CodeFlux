package coordinator

import (
	"context"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/pipeline"
	"codeflux.dev/codeflux/internal/storage"
)

// pipelineLedger records how far one run actually got through the flow.
//
// The flow's length is pipeline.Flow's, and this build performs a handful of
// its stages. The number is not written out here: it was recorded as
// thirty-two in four places and the flow had grown past it, so the record
// described a shorter flow than the one it performed (PIPE-007).
// Nothing forced that gap to be visible: a run recorded a plan, wrote a file,
// and reported success, and the record it left was indistinguishable from one
// that had also derived contracts, generated atoms against them, tested each
// atom before writing it, discharged composition obligations, measured branch
// coverage, and mutation-tested the result.
//
// So every stage is written down, and the ones nothing implements say so. The
// point is not to make the build look worse than it is; it is that "we did not
// check this" and "this passed" must never render the same way.
type pipelineLedger struct {
	repositories *storage.Repositories
	taskID       domain.TaskID
	runID        domain.RunID
	attempt      uint64
	// recorded remembers which stages this run has already spoken about, so
	// the closing sweep can fill in the rest without overwriting a real result
	// with a default one.
	recorded map[pipeline.Number]bool
	// history is what each stage of the current attempt decided, and perRun is
	// the subset decided before the attempt loop began. See beginAttempt.
	history map[pipeline.Number]decidedStage
	perRun  map[pipeline.Number]decidedStage
	// stageStarted is when the stage now being decided began (PIPE-006).
	//
	// The flow is sequential, so a stage starts when the previous one was
	// recorded. That makes the recorded span the stage's elapsed wall clock,
	// which is what a reader wants from a ledger. It is not the check's own
	// processing time, and it will stop being elapsed-per-stage when PIPE-058a
	// runs stages concurrently; that change has to stamp starts at each check
	// instead.
	stageStarted time.Time
	// now supplies the clock, so a test can measure a span without sleeping.
	now func() time.Time
	// duplicates collects every second write attempted for a stage in this
	// attempt (PIPE-002).
	//
	// Stage storage is first-write-wins, so a duplicate used to be a silent
	// discard: the second verdict was computed, sent, and dropped, and the
	// ledger showed the first one with nothing to say a better answer had
	// existed. Collecting them turns that into something a test can assert on
	// and a reader can see, without failing a user's run over a defect in the
	// recording rather than in the work.
	duplicates []duplicateStageWrite
	// mutex guards recorded, duplicates, and stageStarted against concurrent
	// writes (PIPE-058a).
	//
	// A pipelineLedger was never called from more than one goroutine before
	// PIPE-058a: agent_execution.go's own calls are all sequential, and
	// examineStructure's were a straight line of ledger.decide calls. Once
	// examineStructure's own scheduler runs a wave of stages concurrently,
	// every one of those goroutines calls back into this same ledger, and
	// without this mutex two goroutines racing on ledger.recorded — a plain
	// map — would corrupt it rather than merely disagree about a duplicate.
	// The mutex is unconditional rather than only taken by the concurrent
	// path: guarding the sequential path too costs nothing when it is never
	// contended, and a caller does not have to know or prove which path it
	// is on to be safe.
	mutex sync.Mutex
	// candidateModel is the exact model/effort whose candidate the mechanical
	// stage checks are evaluating. Empty means no model candidate exists yet.
	candidateModel string
	// stageLog emits one structured record per stage decision (PIPE-166a).
	//
	// Nil is the normal state for a ledger with no run root to write into --
	// every test ledger, and any production ledger whose storage cannot say
	// where it lives (see resolveStageLogRoot). A nil logger emits nothing and
	// costs nothing, which is the correct behaviour rather than a degraded
	// one: the log is a record OF the work, and a run that cannot write the
	// record still does the work.
	stageLog *pipeline.StageLogger
}

// duplicateStageWrite is one refused second write.
type duplicateStageWrite struct {
	Stage pipeline.Number
	State pipeline.State
}

// newPipelineLedger starts a ledger for one task attempt (PIPE-003).
//
// The attempt number is read from the ledger rather than pinned to one. It was
// hardcoded, so a task started a second time wrote every stage under attempt
// one, where the first run's rows already sat: ON CONFLICT DO NOTHING dropped
// the new run's whole record, and the interface then showed the first run's
// ledger under the newer run's identity.
//
// A ledger that cannot read its own history starts at attempt one rather than
// refusing to exist. That reproduces the old behaviour for that one run, which
// is worse than a correct number and much better than a run with no record.
func newPipelineLedger(
	ctx context.Context,
	repositories *storage.Repositories,
	taskID domain.TaskID,
	runID domain.RunID,
) *pipelineLedger {
	attempt := uint64(1)
	if repositories != nil {
		if next, err := repositories.NextPipelineAttempt(ctx, taskID); err == nil {
			attempt = next
		}
	}
	ledger := &pipelineLedger{
		repositories: repositories, taskID: taskID, runID: runID,
		attempt:  attempt,
		recorded: map[pipeline.Number]bool{},
		history:  map[pipeline.Number]decidedStage{},
		now:      time.Now,
	}
	ledger.stageStarted = ledger.clock()
	ledger.openStageLog()
	return ledger
}

// databasePathSource is the single fact the stage log needs from storage: the
// run root is the directory holding codeflux.sqlite3, which is the convention
// run_launcher_wiring.go already derives its worktree root from.
//
// Declared as an interface HERE, and satisfied by nothing today. storage
// .Repositories keeps its *Database private and exposes no path accessor, so
// there is no way for this package to learn the run root without a three-line
// addition to a file this lane does not own. That patch is REPORTED-ONLY; this
// assertion is what makes it the ONLY change needed -- the moment
// Repositories grows DatabasePath(), every run starts writing its stage log
// with no edit here and none at the ledger's caller.
//
// The alternative was inventing an environment variable or threading a new
// parameter through agent_execution.go, and both are worse: one adds
// configuration the design never asked for, the other edits a file this lane
// may not touch to carry a value storage already holds.
type databasePathSource interface {
	DatabasePath() string
}

// openStageLog attaches the run's stage log when the run root is discoverable.
//
// Never fails and never reports: a ledger that cannot open its log is a
// ledger with no log, which is exactly the nil case the field documents. The
// open error is the one failure a caller could act on, and there is no caller
// here that could -- newPipelineLedger already swallows a failed attempt
// lookup for the same reason.
func (ledger *pipelineLedger) openStageLog() {
	root := ledger.stageLogRoot()
	if root == "" {
		return
	}
	stageLog, err := pipeline.NewStageLogger(root)
	if err != nil {
		return
	}
	ledger.stageLog = stageLog
}

// stageLogRoot is the directory holding this run's database, or empty when
// storage cannot say.
func (ledger *pipelineLedger) stageLogRoot() string {
	if ledger == nil || ledger.repositories == nil {
		return ""
	}
	source, exposes := any(ledger.repositories).(databasePathSource)
	if !exposes {
		return ""
	}
	path := strings.TrimSpace(source.DatabasePath())
	if path == "" {
		return ""
	}
	return filepath.Dir(path)
}

// attachStageLog replaces the ledger's sink, CLOSING the one it replaces.
//
// It exists so a test can drive real emission against a writer it can read
// back, and so a caller that knows the run root when this package does not can
// supply one.
//
// The close is not tidiness. newPipelineLedger opens the run's log eagerly, so
// every attach after construction is replacing a real file handle, and
// dropping the reference without closing leaks it for the life of the process.
// On Windows that is not merely a leak: an open handle makes the containing
// directory undeletable, so the leak turns into a failure somewhere else
// entirely -- which is exactly how it surfaced, as six unrelated-looking
// TempDir cleanup errors the moment the run root became resolvable and this
// path started opening real files.
//
// Guarded against self-replacement, so attaching the same logger twice does
// not close the sink the caller just asked to keep.
func (ledger *pipelineLedger) attachStageLog(stageLog *pipeline.StageLogger) {
	if ledger == nil {
		return
	}
	ledger.mutex.Lock()
	previous := ledger.stageLog
	ledger.stageLog = stageLog
	ledger.mutex.Unlock()
	if previous != nil && previous != stageLog {
		_ = previous.Close()
	}
}

// decidedStage is one stage outcome, kept so a later attempt can carry
// forward what did not change.
type decidedStage struct {
	state    pipeline.State
	detail   string
	evidence map[string]any
	started  time.Time
}

// sealPreAttemptStages marks everything decided so far as belonging to the run
// rather than to one attempt.
//
// Intake, clarification and planning happen once, before the attempt loop.
// They are as true on attempt six as on attempt one, and an attempt that
// omitted them would read as though the run had stopped performing them.
func (ledger *pipelineLedger) sealPreAttemptStages() {
	if ledger == nil {
		return
	}
	ledger.mutex.Lock()
	defer ledger.mutex.Unlock()
	ledger.perRun = make(map[pipeline.Number]decidedStage, len(ledger.history))
	for stage, decided := range ledger.history {
		ledger.perRun[stage] = decided
	}
}

// beginAttempt moves the ledger onto the next attempt of the same run.
//
// A run's attempt loop revises the work and re-decides every stage it reaches,
// and until this existed the ledger was built once per run and every attempt
// wrote into attempt one. Storage keeps the first row for a (task, attempt,
// stage), so attempts after the first were discarded and the flow permanently
// described the first draft — a run that converged after six attempts still
// read as whatever failed on attempt one. The ledger was not merely
// incomplete, it disagreed with the outcome the same run reported.
//
// The stages sealed before the loop are re-recorded under the new number
// rather than left out. They did not happen again, but they are still true,
// and the alternative — recording them as never performed — was the first
// thing this change got wrong.
func (ledger *pipelineLedger) beginAttempt(ctx context.Context) {
	if ledger == nil {
		return
	}
	ledger.mutex.Lock()
	ledger.attempt++
	ledger.recorded = map[pipeline.Number]bool{}
	ledger.history = map[pipeline.Number]decidedStage{}
	carried := make(map[pipeline.Number]decidedStage, len(ledger.perRun))
	for stage, decided := range ledger.perRun {
		carried[stage] = decided
	}
	ledger.mutex.Unlock()

	ledger.stageStarted = ledger.clock()
	for stage, decided := range carried {
		// This verdict is still true for the new attempt, but the work that
		// established it was performed before the attempt began. Reusing its
		// original start makes storage finish the copied row now and attributes
		// the entire intervening repair round to a check that did not run.
		// Carry the decision and evidence, but explicitly carry no measurement.
		ledger.recordMeasured(
			ctx, stage, decided.state, decided.detail,
			decided.evidence, time.Time{},
		)
	}
}

// clock reads the ledger's time source.
func (ledger *pipelineLedger) clock() time.Time {
	if ledger == nil || ledger.now == nil {
		return time.Now()
	}
	return ledger.now()
}

// currentAttempt reports the attempt this ledger records under, so a reader
// assembled later looks at the same rows the run wrote.
func (ledger *pipelineLedger) currentAttempt() uint64 {
	if ledger == nil || ledger.attempt == 0 {
		return 1
	}
	return ledger.attempt
}

func (ledger *pipelineLedger) setCandidateModel(model string) {
	if ledger == nil {
		return
	}
	ledger.mutex.Lock()
	ledger.candidateModel = model
	ledger.mutex.Unlock()
}

// beginSequentialMeasurement resets the inferred sequential-stage clock after
// a caller completes a concurrent frontier. Concurrent decisions carry their
// own measured start times and deliberately do not advance stageStarted; if a
// sequential stage follows without this boundary, its duration incorrectly
// includes the whole frontier that preceded it.
func (ledger *pipelineLedger) beginSequentialMeasurement() {
	if ledger == nil {
		return
	}
	ledger.mutex.Lock()
	ledger.stageStarted = ledger.clock()
	ledger.mutex.Unlock()
}

// record writes one stage outcome, stamping its start as the moment the
// previous stage was recorded — correct only for a sequential caller, which
// is what every call site through this method is (PIPE-006's documented
// limitation). A caller that measures its own stage's start individually,
// because more than one stage can be "the previous one" at once, uses
// recordMeasured instead (PIPE-058a).
func (ledger *pipelineLedger) record(
	ctx context.Context,
	stage pipeline.Number,
	state pipeline.State,
	detail string,
	evidence map[string]any,
) {
	if ledger == nil {
		return
	}
	ledger.mutex.Lock()
	started := ledger.stageStarted
	ledger.mutex.Unlock()
	// The next sequential stage begins when this one was recorded, whether or
	// not the write succeeded: a failed write must not make the following
	// stage look as though it started before this one. This only ever
	// advances the shared cursor a purely sequential caller reads; a
	// concurrent caller does not touch it at all (see recordMeasured).
	defer func() {
		ledger.mutex.Lock()
		ledger.stageStarted = ledger.clock()
		ledger.mutex.Unlock()
	}()
	ledger.recordMeasured(ctx, stage, state, detail, evidence, started)
}

// recordMeasured writes one stage outcome using a start time the caller
// already measured itself, rather than inferring one from the ledger's
// shared, sequential-only stageStarted cursor (PIPE-006/PIPE-058a).
//
// A zero started reports the stage unmeasured, the same honest default
// storage.RecordPipelineStage.StartedAt already documents: ElapsedMeasured
// comes out false and the duration reads as "not measured" rather than a
// fabricated instant.
func (ledger *pipelineLedger) recordMeasured(
	ctx context.Context,
	stage pipeline.Number,
	state pipeline.State,
	detail string,
	evidence map[string]any,
	started time.Time,
) {
	if ledger == nil {
		return
	}
	// A stage speaks once per attempt. A second write is a programming error
	// in the caller, not a state change, and is refused here rather than sent
	// to storage to be silently dropped.
	//
	// The check and the claim happen under the same lock acquisition
	// (PIPE-063): a stage is marked recorded here, before this call ever
	// reaches storage, rather than only after a successful write returns.
	// That used to be two separate critical sections — check now, mark
	// later — with storage's own round trip in between. Storage's insert is
	// itself first-write-wins (`ON CONFLICT (task_id, attempt, stage_number)
	// DO NOTHING`) and reports no error to the loser, so two goroutines
	// racing to decide the same stage — a failed gate's cancelled dependent
	// racing a stray computed verdict for it, the case PIPE-063 exists to
	// close — could both pass the old check before either claimed it, both
	// write, and both then race to set ledger.history: the DB kept
	// whichever wrote first, but history recorded whichever of the two
	// goroutines happened to finish last, independent of which write
	// storage actually kept. That divergence was invisible: neither call
	// counted as a duplicate, because both had checked "not yet recorded"
	// before either had marked it so. Claiming the stage before the storage
	// call closes that window: only the first caller to acquire this lock
	// ever proceeds past it, and every other caller for the same stage is
	// unconditionally the duplicate the comment already claimed it would be.
	ledger.mutex.Lock()
	if ledger.recorded[stage] {
		ledger.duplicates = append(ledger.duplicates,
			duplicateStageWrite{Stage: stage, State: state})
		ledger.mutex.Unlock()
		return
	}
	if ledger.repositories == nil {
		// No storage is attached, so there is nothing for the claim below to
		// protect: this call could never race a real write. Leaving the
		// stage unclaimed here matches the pre-PIPE-063 behavior a caller
		// with no repository already depends on (TestPIPE002 drives the
		// marker by hand for exactly this case).
		ledger.mutex.Unlock()
		return
	}
	ledger.recorded[stage] = true
	candidateModel := ledger.candidateModel
	ledger.mutex.Unlock()
	// Truncate ONCE, here, so the durable row, the stage-log record, and the
	// in-memory history all carry the identical string. The repository bounds
	// its columns anyway as a backstop, but relying on that alone lets the
	// emitted detail and the stored detail drift apart -- the two-sources
	// defect stage_log.go's contract forbids (PIPE-171v4: an overlong
	// rationale used to reject the WHOLE write, silently losing the row).
	detail = storage.TruncateRedactedText(detail, storage.PipelineStageDetailLimit)
	// A stage belongs to a task; the run is how it is attributed. A ledger
	// holding no run identity records against the task alone rather than
	// failing the whole write on a foreign key, which matches this type's
	// existing stance that a record it cannot write must not stop the work it
	// is describing.
	var runID *domain.RunID
	if !ledger.runID.IsZero() {
		owned := ledger.runID
		runID = &owned
	}
	// The evidence map may carry PIPE-143's cause and PIPE-144's evidence
	// level under two reserved keys (see extractGateFailureBookkeeping):
	// decide, satisfied, and their siblings stash a stageOutcome's Cause and
	// EvidenceLevel there rather than widening every ledger method's
	// signature between a check and this one true chokepoint. Both are
	// stripped here so neither leaks into the persisted evidence_json blob.
	recordedLevel, gateFailureCause, cleanedEvidence := extractGateFailureBookkeeping(evidence)
	if _, err := ledger.repositories.RecordPipelineStageResult(
		ctx, storage.RecordPipelineStage{
			TaskID: ledger.taskID, RunID: runID, Attempt: ledger.attempt,
			Stage: stage, State: state, DetailRedacted: detail,
			Evidence: cleanedEvidence, StartedAt: started,
			EvidenceLevel: recordedLevel,
			Decision:      stageDecisionTelemetry(stage, state, detail, cleanedEvidence, candidateModel),
		},
	); err != nil {
		// A ledger that cannot be written must not stop the work it is
		// describing. The gap shows up as a missing stage row, which is itself
		// readable as "this run's record is incomplete". The claim taken
		// above is released rather than left standing: a write that never
		// reached storage must not permanently block a legitimate later
		// write for the same stage the way a genuine first write would.
		ledger.mutex.Lock()
		ledger.recorded[stage] = false
		ledger.mutex.Unlock()
		return
	}
	traceStage(stage, state, detail, started)
	// PIPE-166a: one structured record per stage decision, emitted HERE and
	// nowhere else in this file.
	//
	// After the durable write, deliberately. Every early return above -- a
	// duplicate write, a ledger with no storage, a write that failed -- is a
	// decision that did not become a row, and a log line for one would
	// describe a stage the database never recorded. "Exactly one record per
	// stage decision" is true because this line is reached exactly once per
	// row, by the same first-write-wins claim that guarantees the row.
	//
	// detail and cleanedEvidence are the values that just went to storage, not
	// re-derived ones: detail is what was written to DetailRedacted, so it has
	// already passed the redaction boundary, and cleanedEvidence is the map
	// that was persisted, with PIPE-143/144's reserved bookkeeping keys
	// already stripped. Re-reading either from anywhere else would be a second
	// source that could disagree.
	ledger.emitStageLog(stage, state, detail, cleanedEvidence, started)
	ledger.mutex.Lock()
	ledger.history[stage] = decidedStage{
		state: state, detail: detail, evidence: cleanedEvidence, started: started,
	}
	ledger.mutex.Unlock()
	// PIPE-143/PIPE-144 obligation bookkeeping runs after the stage's own
	// record is durable, and its own failure never unwinds that record: a
	// gate failure obligation that could not be raised, or an earlier one
	// that could not be discharged, is a gap in the obligation ledger, not a
	// reason to make the stage's own recorded verdict disappear.
	switch state {
	case pipeline.StateFailed:
		ledger.recordGateFailureObligation(ctx, stage, gateFailureCause, detail)
	case pipeline.StateSatisfied:
		ledger.dischargeGateFailureObligations(ctx, stage, detail)
	}
}

// recordDecision writes one stage outcome computed by
// pipeline.RunConcurrently, using the scheduler's own per-check measured
// span rather than the sequential stageStarted cursor (PIPE-058a).
//
// A stage RunConcurrently marked Blocked without ever calling its check
// (PIPE-063) carries Measured==false, which this passes through as a zero
// started time — an honestly unmeasured span, not a fabricated instant, for
// work that never ran.
func (ledger *pipelineLedger) recordDecision(
	ctx context.Context,
	decision pipeline.Decision,
) {
	started := decision.StartedAt
	if !decision.Measured {
		started = time.Time{}
	}
	ledger.recordMeasured(
		ctx, decision.Stage, decision.State, decision.Detail, decision.Evidence,
		started)
}

// satisfied records a stage that held, with what it produced.
func (ledger *pipelineLedger) satisfied(
	ctx context.Context,
	stage pipeline.Number,
	detail string,
	evidence map[string]any,
) {
	if evidence == nil {
		evidence = map[string]any{}
	}
	ledger.record(ctx, stage, pipeline.StateSatisfied, detail, evidence)
}

// failed records a stage whose gate did not hold.
func (ledger *pipelineLedger) failed(
	ctx context.Context,
	stage pipeline.Number,
	detail string,
) {
	ledger.record(ctx, stage, pipeline.StateFailed, detail, nil)
}

// close fills in every stage this run never spoke about.
//
// A stage the product cannot perform is recorded as not implemented rather
// than left absent, because an absent row reads as an oversight in the record
// while a present one is a statement about this build. The distinction is the
// whole reason the ledger exists.
func (ledger *pipelineLedger) close(ctx context.Context) {
	if ledger == nil {
		return
	}
	for _, stage := range pipeline.Flow {
		if ledger.recorded[stage.Number] {
			continue
		}
		ledger.record(ctx, stage.Number, pipeline.StateNotImplemented,
			"no part of this build performs this stage", nil)
	}
	// The sweep above is itself a set of stage decisions, so the sink closes
	// only after it has emitted them (PIPE-166a).
	ledger.closeStageLog()
}

// require records a stage and reports whether the run may go on.
//
// This is the difference between a ledger and a gate. Recording that a stage
// failed and then proceeding anyway produces an accurate history of an
// unjustified result: every later stage is built on something known to be
// broken, and the final claim inherits that without saying so. A gate makes
// the failure stop the thing it invalidates.
func (ledger *pipelineLedger) require(
	ctx context.Context,
	stage pipeline.Number,
	held bool,
	detail string,
	evidence map[string]any,
) bool {
	if held {
		ledger.satisfied(ctx, stage, detail, evidence)
		return true
	}
	ledger.failed(ctx, stage, detail)
	return false
}

// blocked records a stage that could not run because something before it did
// not hold.
//
// It is distinct from failed: the stage itself was never given a fair chance,
// and recording it as a failure would blame the wrong thing.
func (ledger *pipelineLedger) blocked(
	ctx context.Context,
	stage pipeline.Number,
	detail string,
) {
	ledger.record(ctx, stage, pipeline.StateBlocked, detail, nil)
}

// decide records the result of one performed check.
//
// It exists so a check can report three things rather than two. A stage this
// run had no need of is skipped, not failed: a program with no parsing
// boundary has not failed fuzzing, and recording it as a failure would make
// the ledger read as broken where it is merely inapplicable.
func (ledger *pipelineLedger) decide(
	ctx context.Context,
	stage pipeline.Number,
	outcome stageOutcome,
) {
	switch {
	case outcome.Skipped:
		// A skipped stage keeps its evidence. It was dropped, so a stage that
		// declined to claim anything also lost what it had found — which is
		// the reading a skip most needs, because "not done" with findings
		// attached is a different fact from "not done" alone (PIPE-010).
		ledger.record(ctx, stage, pipeline.StateSkipped, outcome.Detail,
			outcome.Evidence)
	case outcome.Held:
		// outcome.EvidenceLevel (PIPE-144) travels to recordMeasured under a
		// reserved evidence key rather than as a new parameter on satisfied,
		// record, and every other method between here and there — most of
		// which other tickets' call sites also use directly and must not
		// have to change. See extractGateFailureBookkeeping.
		evidence := withEvidenceLevelBookkeeping(outcome.Evidence, outcome.EvidenceLevel)
		ledger.satisfied(ctx, stage, outcome.Detail, evidence)
	default:
		// outcome.Cause (PIPE-143) travels the same way as EvidenceLevel
		// above, so a gate failure can be raised as a durable proof
		// obligation with a stable identity once it reaches recordMeasured.
		evidence := withGateFailureCauseBookkeeping(outcome.Evidence, outcome.Cause)
		ledger.record(ctx, stage, pipeline.StateFailed, outcome.Detail,
			evidence)
	}
}

// emitStageLog writes one structured record for a stage decision that reached
// storage (PIPE-166a).
//
// EMISSION NEVER FAILS THE RUN. This function returns nothing, and everything
// it calls is built not to fail: StageLogger.Emit recovers its own panics and
// counts sink errors as dropped lines. The guarantee is worth stating twice
// because the temptation to surface a telemetry error grows every time
// somebody debugs a missing log, and the moment a stage can fail because its
// log could not be written, the record has become more important than the work.
func (ledger *pipelineLedger) emitStageLog(
	stage pipeline.Number,
	state pipeline.State,
	detailRedacted string,
	evidence map[string]any,
	started time.Time,
) {
	ledger.mutex.Lock()
	stageLog := ledger.stageLog
	attempt := ledger.attempt
	ledger.mutex.Unlock()
	if stageLog == nil {
		return
	}
	// An unmeasured span is reported as unmeasured rather than as zero, the
	// same distinction storage.RecordPipelineStage.StartedAt already makes.
	duration, measured := time.Duration(0), false
	if !started.IsZero() {
		duration, measured = ledger.clock().Sub(started), true
	}
	runID := ""
	if !ledger.runID.IsZero() {
		runID = ledger.runID.String()
	}
	record, _ := pipeline.NewStageLogRecord(
		runID, ledger.taskID.String(), attempt, stage, state,
		detailRedacted, evidence, duration, measured)
	stageLog.Emit(record)
}

// closeStageLog releases the sink.
//
// IDEMPOTENT, and load-bearing that it is: a real run closes its ledger twice.
// agent_execution.go calls close explicitly on the completion path, so the
// record is whole before the run announces it is finished, and the deferred
// close registered beside the ledger's construction then runs again on the way
// out. The field is cleared under the lock before the handle is released, so
// the second call sees nil and does nothing.
//
// Clearing rather than merely closing also means a stage decided after the
// ledger closed emits nothing, instead of writing to a released handle.
func (ledger *pipelineLedger) closeStageLog() {
	if ledger == nil {
		return
	}
	ledger.mutex.Lock()
	stageLog := ledger.stageLog
	ledger.stageLog = nil
	ledger.mutex.Unlock()
	_ = stageLog.Close()
}

// duplicateWrites reports every second write this attempt refused.
//
// It exists so a test can assert a run records each stage exactly once. An
// empty result is the only correct outcome; a non-empty one names a stage the
// run tried to speak about twice.
func (ledger *pipelineLedger) duplicateWrites() []duplicateStageWrite {
	if ledger == nil {
		return nil
	}
	ledger.mutex.Lock()
	defer ledger.mutex.Unlock()
	return append([]duplicateStageWrite(nil), ledger.duplicates...)
}

// repairProgressVector snapshots the unresolved verification frontier at the
// moment an attempt is sent back. Unknown semantic distance stays explicit;
// the pipeline does not pretend a prose failure is a calibrated metric.
func (ledger *pipelineLedger) repairProgressVector(
	gate, failure string,
	repeatCount, threshold int,
	extra map[string]any,
) map[string]any {
	failed, blocked := []string{}, []string{}
	ledger.mutex.Lock()
	for number, decided := range ledger.history {
		name := pipelineStageName(number)
		switch decided.state {
		case pipeline.StateFailed:
			failed = append(failed, name)
		case pipeline.StateBlocked:
			blocked = append(blocked, name)
		}
	}
	ledger.mutex.Unlock()
	sort.Strings(failed)
	sort.Strings(blocked)
	contains := func(values []string, wanted string) int {
		for _, value := range values {
			if value == wanted {
				return 1
			}
		}
		return 0
	}
	vector := map[string]any{
		"unresolved_stage_claims": append(append([]string{}, failed...), blocked...),
		"failed_stages":           failed, "blocked_stages": blocked,
		"unresolved_obligations": contains(failed, "composition-obligations") + contains(failed, "control-obligations"),
		"property_failures":      contains(failed, "atom-property-tests") + contains(failed, "global-invariants"),
		"mutation_failures":      contains(failed, "atom-mutation"),
		"oracle_failures":        contains(failed, "acceptance-oracle") + contains(failed, "end-to-end-tests"),
		"coverage_gaps":          contains(failed, "path-coverage"),
		"new_regressions":        contains(failed, "integration-tests") + contains(failed, "repetition"),
		"repeat_count":           repeatCount, "escalation_threshold": threshold,
		"repeated_patch_topology": repeatCount > 1,
		"semantic_distance":       "unknown",
		"active_gate":             gate, "failure_fingerprint": failureFingerprint(failure),
	}
	for key, value := range extra {
		vector[key] = value
	}
	return vector
}
