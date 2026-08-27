package pipeline

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

// PIPE-166a: the stage log's attribute schema.
//
// Every stage decision emits one structured record, and its attributes ARE the
// PIPE-164 envelope's fields. That is the whole design: the envelope is the
// source of the attributes, never a re-derivation of them, so a log line and
// the durable row it describes cannot disagree about what the stage found.
//
// WHY OUR OWN CONSTANTS RATHER THAN go.opentelemetry.io/otel/semconv.
// otel is an INDIRECT dependency today (go.mod lines 34-36, v1.43.0), and
// importing it here would promote it to a direct one. Weighed concretely:
// every attribute below is in the codeflux.* namespace, which semconv does
// not and will never define, so importing it buys exactly zero name reuse.
// What it would cost is a shim, because semconv speaks attribute.KeyValue and
// log/slog speaks slog.Attr, so each attribute would need converting at every
// emission. The thing worth adopting from OpenTelemetry here is its NAMING
// CONVENTION, not its symbols: lowercase dotted namespaces, snake_case within
// a segment, one name per fact. That is free, and CheckAttributeVocabulary
// below enforces it.
//
// PIPE-166c promotes otel to a direct dependency when the OTLP exporter needs
// attribute.KeyValue for real. That is the right moment to pay for it: an
// exporter cannot be written without the types, and this schema can.

// Attribute names. These strings are the contract PIPE-166b's spans and
// PIPE-166c's exporter both build on, and they are what a reader greps for in
// stage-log.jsonl, so they change only deliberately.
const (
	AttrRunID           = "codeflux.run_id"
	AttrTaskID          = "codeflux.task_id"
	AttrAttempt         = "codeflux.attempt"
	AttrStageNumber     = "codeflux.stage.number"
	AttrStageName       = "codeflux.stage.name"
	AttrStageState      = "codeflux.stage.state"
	AttrStageDurationMS = "codeflux.stage.duration_ms"
	// AttrStageDetail carries the row's ALREADY-REDACTED detail. Not in the
	// ticket's enumerated list, added because the directive requires the
	// detail to pass the redaction boundary before emission -- which only
	// means anything if the detail is emitted. A stage log without the reason
	// answers "which stage" and not "why", which is the same gap the stderr
	// trace was widened to close.
	AttrStageDetail           = "codeflux.stage.detail"
	AttrSkipAuthority         = "codeflux.skip.authority"
	AttrPopulationSubject     = "codeflux.population.subject"
	AttrPopulationExamined    = "codeflux.population.examined"
	AttrPopulationDerivation  = "codeflux.population.derivation"
	AttrClaimsUnmeasuredCount = "codeflux.claims.unmeasured_count"
	AttrEvidenceDigest        = "codeflux.evidence.digest"
)

// StageLogAttributeNames is the closed set, sorted, for a caller that needs to
// enumerate rather than name one.
func StageLogAttributeNames() []string {
	names := []string{
		AttrRunID, AttrTaskID, AttrAttempt,
		AttrStageNumber, AttrStageName, AttrStageState, AttrStageDurationMS,
		AttrStageDetail,
		AttrSkipAuthority,
		AttrPopulationSubject, AttrPopulationExamined, AttrPopulationDerivation,
		AttrClaimsUnmeasuredCount, AttrEvidenceDigest,
	}
	sort.Strings(names)
	return names
}

// attributeNamePattern is the OpenTelemetry naming convention, reduced to what
// is checkable: a dotted path of lowercase segments, each segment a snake_case
// word, no empty segment.
var attributeSegmentRule = func(segment string) bool {
	if segment == "" {
		return false
	}
	for index := 0; index < len(segment); index++ {
		character := segment[index]
		switch {
		case character >= 'a' && character <= 'z':
		case character >= '0' && character <= '9':
		case character == '_':
			// No leading or doubled underscore, and none at the end.
			if index == 0 || index == len(segment)-1 || segment[index-1] == '_' {
				return false
			}
		default:
			return false
		}
	}
	return true
}

// CheckAttributeVocabulary applies the same discipline to attribute names that
// CheckVocabulary applies to evidence keys, and for the same reason.
//
// The evidence keys drifted into 544 names with five spellings of "examined"
// because nothing checked them while they were cheap to fix. This schema is
// thirteen names old. Gating it now costs nothing and is the only moment at
// which it costs nothing.
//
// The rules:
//
//	codeflux. prefix    the namespace is what makes a codeflux attribute
//	                    distinguishable from a semconv one in a shared
//	                    exporter, which is the whole point of namespacing
//	lowercase dotted    otel's convention; a reader greps one casing
//	snake_case segments no leading, trailing or doubled underscore
//	one name per fact   duplicates mean two facts share a name, which is the
//	                    exact defect the evidence vocabulary sweep found
func CheckAttributeVocabulary(names []string) []VocabularyViolation {
	var violations []VocabularyViolation
	seen := map[string]bool{}
	for _, name := range names {
		if seen[name] {
			violations = append(violations, VocabularyViolation{
				Key: name, Rule: "one name per fact",
				Detail: "declared twice, so two facts share a name",
			})
			continue
		}
		seen[name] = true
		if !strings.HasPrefix(name, "codeflux.") {
			violations = append(violations, VocabularyViolation{
				Key: name, Rule: "codeflux. namespace",
				Detail: "an unnamespaced attribute collides with semconv in " +
					"any shared exporter",
			})
			continue
		}
		segments := strings.Split(name, ".")
		malformed := false
		for _, segment := range segments {
			if !attributeSegmentRule(segment) {
				malformed = true
				break
			}
		}
		if malformed {
			violations = append(violations, VocabularyViolation{
				Key: name, Rule: "lowercase dotted snake_case segments",
				Detail: "OpenTelemetry's naming convention, which is the one " +
					"thing worth adopting from it here",
			})
		}
	}
	return violations
}

// StageLogRecord is one stage decision, in the shape it is emitted.
//
// Detail is REDACTED ALREADY. It is not redacted here and must never be: the
// value carried in this field is the same string the durable row stored in its
// DetailRedacted column, taken from the record rather than re-derived, so the
// log passes the boundary exactly once and cannot pass a different one.
// Re-redacting would be worse than useless — two redaction passes over one
// string is two chances to disagree, and the log would be the copy nobody
// checked.
type StageLogRecord struct {
	RunID     string
	TaskID    string
	Attempt   uint64
	Stage     Number
	StageName string
	State     State
	Duration  time.Duration
	Measured  bool
	Detail    string
	Evidence  StageEvidence
}

// NewStageLogRecord builds the record for one decision from the row's own
// values.
//
// evidence is the flattened map that was persisted; it is parsed through
// ParseStageEvidence so the attributes come from the envelope rather than
// from a second reading of the same map. Any vocabulary violation in the row
// is returned rather than logged over: a stage writing a key the gate refuses
// is a finding, and the log is not the place to launder it.
func NewStageLogRecord(
	runID, taskID string,
	attempt uint64,
	stage Number,
	state State,
	detailRedacted string,
	evidence map[string]any,
	duration time.Duration,
	measured bool,
) (StageLogRecord, []VocabularyViolation) {
	envelope, violations := ParseStageEvidence(evidence)
	name := "unknown"
	if declared, found := StageByNumber(stage); found {
		name = declared.Name
	}
	return StageLogRecord{
		RunID: runID, TaskID: taskID, Attempt: attempt,
		Stage: stage, StageName: name, State: state,
		Duration: duration, Measured: measured,
		Detail: detailRedacted, Evidence: envelope,
	}, violations
}

// Attrs renders the record as slog attributes.
//
// Only facts that exist are emitted. An absent skip authority writes no
// attribute rather than an empty one, because "" and "this stage did not skip"
// are different statements and a query filtering on the attribute must not
// have to know which one it is looking at.
func (record StageLogRecord) Attrs() []slog.Attr {
	attrs := []slog.Attr{
		slog.String(AttrTaskID, record.TaskID),
		slog.Uint64(AttrAttempt, record.Attempt),
		slog.Int(AttrStageNumber, int(record.Stage)),
		slog.String(AttrStageName, record.StageName),
		slog.String(AttrStageState, string(record.State)),
	}
	// Already redacted upstream; see StageLogRecord.Detail.
	if record.Detail != "" {
		attrs = append(attrs, slog.String(AttrStageDetail, record.Detail))
	}
	if record.RunID != "" {
		attrs = append(attrs, slog.String(AttrRunID, record.RunID))
	}
	// An unmeasured span writes no duration rather than a zero one: zero
	// milliseconds is a measurement, and "we did not measure" is not. This is
	// the same honesty ElapsedMeasured already carries on the durable row.
	if record.Measured {
		attrs = append(attrs, slog.Int64(AttrStageDurationMS,
			record.Duration.Milliseconds()))
	}
	if skip := record.Evidence.Skip; skip != nil && skip.Authority != "" {
		attrs = append(attrs, slog.String(AttrSkipAuthority,
			string(skip.Authority)))
	}
	if population := record.Evidence.Population; population != nil {
		if population.Subject != "" {
			attrs = append(attrs,
				slog.String(AttrPopulationSubject, population.Subject),
				slog.Int(AttrPopulationExamined, population.Examined))
		}
		if population.Derivation != "" {
			attrs = append(attrs, slog.String(AttrPopulationDerivation,
				string(population.Derivation)))
		}
	}
	if claims := record.Evidence.Claims; claims != nil {
		attrs = append(attrs, slog.Int(AttrClaimsUnmeasuredCount,
			len(claims.Unmeasured)))
	}
	attrs = append(attrs, slog.String(AttrEvidenceDigest,
		EvidenceDigest(record.Evidence)))
	return attrs
}

// EvidenceDigest is the content hash of an envelope's flattened form.
//
// It is what lets a reader join a log line to the durable row it describes
// without copying the evidence into the log: two digests matching means the
// same evidence, and a digest that does not match the row is a log line
// describing something else. Computed over the FLATTENED form, because that is
// what was persisted, and over canonical JSON so map ordering cannot change it.
func EvidenceDigest(evidence StageEvidence) string {
	flat := evidence.Flatten()
	encoded, err := json.Marshal(canonicalise(flat))
	if err != nil {
		// A map that cannot be marshalled has no digest, and saying so is
		// better than a digest of nothing that would compare equal to every
		// other unmarshalable row.
		return "unhashable"
	}
	sum := sha256.Sum256(encoded)
	return hex.EncodeToString(sum[:])
}

// canonicalise renders a map through encoding/json's own ordering, so an int
// and a float64 holding the same value hash identically -- which is what a
// reader comparing a live record against a row read back out of SQLite needs.
func canonicalise(flat map[string]any) any {
	encoded, err := json.Marshal(flat)
	if err != nil {
		return flat
	}
	var normalized any
	if err := json.Unmarshal(encoded, &normalized); err != nil {
		return flat
	}
	return normalized
}

// StageLogSinkName is the file every run writes its stage log to, inside the
// run root -- the directory holding codeflux.sqlite3.
const StageLogSinkName = "stage-log.jsonl"

// StageLogger emits one JSON line per stage decision.
//
// EMISSION MUST NEVER FAIL A RUN. That is not a nicety, it is the whole
// stability guarantee: a full disk, a read-only directory or a revoked handle
// are all conditions under which the work is still correct and the log is
// merely absent. A telemetry sink that can fail a pipeline stage has inverted
// the relationship between the work and the record of it, which is the same
// inversion the ledger already refuses ("a ledger that cannot be written must
// not stop the work it is describing", recordMeasured).
//
// So every failure path here is a counter and at most one warning. Dropped
// counts them; the warning is emitted once, to stderr, because a sink that is
// silently dropping everything is worse than one that is loudly absent.
type StageLogger struct {
	mutex   sync.Mutex
	logger  *slog.Logger
	closer  io.Closer
	dropped int64
	warned  bool
	warn    func(string, ...any)
}

// NewStageLogger opens the run's stage log beneath runRoot.
//
// IT HOLDS NO FILE HANDLE. Each record is appended by an open-write-close, and
// that is a deliberate design choice rather than an oversight, because the
// alternative was measurably worse:
//
// A long-lived handle needs a lifecycle, and a lifecycle has to be correct on
// every path -- normal return, panic, resume short-circuit, and every test
// that constructs a ledger. The first version held one, and the moment
// production emission went live it turned 23 ledger construction sites across
// eight test files into latent failures: on Windows an unreleased handle makes
// the containing directory undeletable, so each one failed at temporary-
// directory cleanup with an error naming nothing about the stage log. Seven of
// those files belong to other lanes. Fixing them one at a time would have
// distributed a defect class instead of removing it, and left the same trap
// armed for the next test anybody writes.
//
// So there is nothing to release. The cost is one open/close pair per stage
// decision -- roughly 65 per attempt, against stages that shell out to `go
// test` -- which is not measurable. What it buys: no handle to leak, no
// lifecycle to get wrong, no buffered records to lose, and a log that survives
// a run killed with SIGKILL intact up to its last decision.
//
// A failure to prepare the sink is reported to the caller ONCE, here, where a
// caller can decide whether it matters. After construction nothing fails: the
// returned logger is either appending or counting drops.
func NewStageLogger(runRoot string) (*StageLogger, error) {
	if strings.TrimSpace(runRoot) == "" {
		return nil, fmt.Errorf("stage log: no run root")
	}
	if err := os.MkdirAll(runRoot, 0o750); err != nil {
		return nil, fmt.Errorf("stage log: create run root: %w", err)
	}
	path := filepath.Join(runRoot, StageLogSinkName)
	// Probed once, so an unwritable run root is the caller's error rather than
	// a silent stream of dropped records. Append rather than truncate: a run
	// that resumes writes into the same file instead of erasing the record of
	// the attempts before it.
	probe, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o640)
	if err != nil {
		return nil, fmt.Errorf("stage log: open %s: %w", path, err)
	}
	if err := probe.Close(); err != nil {
		return nil, fmt.Errorf("stage log: close %s: %w", path, err)
	}
	stageLog := NewStageLoggerTo(nil, nil)
	stageLog.retarget(&appendingSink{owner: stageLog, path: path})
	return stageLog, nil
}

// appendingSink appends one record and closes again.
//
// slog's JSON handler issues exactly one Write per record and serialises them
// on its own mutex, so this is one open-append-close per stage decision with
// no interleaving, including when PIPE-058a runs a wave of stages
// concurrently.
type appendingSink struct {
	owner *StageLogger
	path  string
}

func (sink *appendingSink) Write(payload []byte) (int, error) {
	file, err := os.OpenFile(sink.path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o640)
	if err != nil {
		return 0, err
	}
	written, writeErr := file.Write(payload)
	closeErr := file.Close()
	if writeErr != nil {
		return written, writeErr
	}
	return written, closeErr
}

// NewStageLoggerTo builds a logger over any writer, which is what lets a test
// assert on the emitted lines without a file.
func NewStageLoggerTo(writer io.Writer, closer io.Closer) *StageLogger {
	logger := &StageLogger{closer: closer, warn: defaultStageLogWarning}
	if writer != nil {
		logger.retarget(writer)
	}
	return logger
}

// retarget points the logger at a writer, wrapping it so a sink error becomes
// a counted drop rather than the error slog would discard silently.
func (stageLog *StageLogger) retarget(writer io.Writer) {
	counting := &countingWriter{owner: stageLog, inner: writer}
	stageLog.logger = slog.New(slog.NewJSONHandler(counting, &slog.HandlerOptions{
		Level: slog.LevelInfo,
	}))
}

// Emit writes one record. It never returns an error and never panics.
func (stageLog *StageLogger) Emit(record StageLogRecord) {
	if stageLog == nil || stageLog.logger == nil {
		return
	}
	// A handler that panics -- a writer closed underneath us, a nil embedded
	// in an attribute -- must not take the stage down with it. This is the
	// outermost guarantee, and it is deliberately here rather than at the
	// call site, so no caller can forget it.
	defer func() {
		if recovered := recover(); recovered != nil {
			stageLog.recordDrop(fmt.Sprintf("panic: %v", recovered))
		}
	}()
	stageLog.logger.LogAttrs(context.Background(), slog.LevelInfo, "pipeline.stage.decided",
		record.Attrs()...)
}

// Dropped is how many records the sink refused. Non-zero means the log is
// incomplete, which a reader has to be able to discover.
func (stageLog *StageLogger) Dropped() int64 {
	if stageLog == nil {
		return 0
	}
	stageLog.mutex.Lock()
	defer stageLog.mutex.Unlock()
	return stageLog.dropped
}

// Close releases the sink.
//
// A path-backed logger holds nothing, so this is a no-op for it and correct
// rather than merely harmless: there is no handle whose release could be
// forgotten. It still matters for a writer-backed logger, which is how tests
// and any caller supplying its own sink use this type.
//
// A close error is reported for a caller that wants it and is never a reason
// to fail anything.
func (stageLog *StageLogger) Close() error {
	if stageLog == nil || stageLog.closer == nil {
		return nil
	}
	return stageLog.closer.Close()
}

func (stageLog *StageLogger) recordDrop(reason string) {
	stageLog.mutex.Lock()
	stageLog.dropped++
	first := !stageLog.warned
	stageLog.warned = true
	warn := stageLog.warn
	stageLog.mutex.Unlock()
	if first && warn != nil {
		warn("codeflux: stage log dropped a record and will stop warning "+
			"about it: %s", reason)
	}
}

func defaultStageLogWarning(format string, arguments ...any) {
	fmt.Fprintf(os.Stderr, format+"\n", arguments...)
}

// countingWriter turns a sink error into a counted drop instead of an error
// slog would discard silently.
//
// slog already ignores a handler's error, so without this a failing sink is
// indistinguishable from a working one. Counting is what makes "the log is
// incomplete" a fact a reader can find.
type countingWriter struct {
	owner *StageLogger
	inner io.Writer
}

func (writer *countingWriter) Write(payload []byte) (int, error) {
	written, err := writer.inner.Write(payload)
	if err != nil {
		writer.owner.recordDrop(err.Error())
		// Reported as written: slog discards the error anyway, and claiming a
		// short write would only produce a second, noisier failure inside the
		// handler for a condition already counted.
		return len(payload), nil
	}
	return written, nil
}
