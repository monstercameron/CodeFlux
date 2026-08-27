package pipeline

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// PIPE-166a. The stage log's two contracts: the attribute schema is gated the
// way the evidence vocabulary is, and emission can never fail a run.

// TestPIPE166a_TheAttributeSchemaObeysItsOwnNamingRules gates the schema at
// thirteen names, which is the only moment gating it is free.
//
// The evidence keys reached 544 names with five spellings of "examined"
// because nothing checked them while checking was cheap. This is that lesson
// applied one ticket earlier than the damage.
func TestPIPE166a_TheAttributeSchemaObeysItsOwnNamingRules(t *testing.T) {
	names := StageLogAttributeNames()
	if len(names) < 13 {
		t.Fatalf("the schema declares %d attribute(s); it has been emptied",
			len(names))
	}
	if violations := CheckAttributeVocabulary(names); len(violations) != 0 {
		t.Errorf("the schema breaks its own rules: %+v", violations)
	}
	for index := 1; index < len(names); index++ {
		if names[index-1] >= names[index] {
			t.Errorf("StageLogAttributeNames is not sorted at %d: %q then %q",
				index, names[index-1], names[index])
		}
	}
}

// TestPIPE166a_TheAttributeGateCatchesTheDriftItExistsFor drives the gate on
// the shapes that would actually appear.
func TestPIPE166a_TheAttributeGateCatchesTheDriftItExistsFor(t *testing.T) {
	for _, test := range []struct {
		name      string
		names     []string
		violating string
	}{
		{"a well-formed name", []string{"codeflux.stage.number"}, ""},
		{"no namespace", []string{"stage.number"}, "stage.number"},
		{"another vendor's namespace", []string{"otel.stage.number"}, "otel.stage.number"},
		{"upper case", []string{"codeflux.stage.Number"}, "codeflux.stage.Number"},
		{"camelCase segment", []string{"codeflux.stage.durationMs"}, "codeflux.stage.durationMs"},
		{"a hyphen", []string{"codeflux.stage.duration-ms"}, "codeflux.stage.duration-ms"},
		{"an empty segment", []string{"codeflux..number"}, "codeflux..number"},
		{"a trailing dot", []string{"codeflux.stage."}, "codeflux.stage."},
		{"a doubled underscore", []string{"codeflux.stage.duration__ms"}, "codeflux.stage.duration__ms"},
		{"a trailing underscore", []string{"codeflux.stage.duration_"}, "codeflux.stage.duration_"},
		{"two facts one name", []string{"codeflux.a_b", "codeflux.a_b"}, "codeflux.a_b"},
	} {
		t.Run(test.name, func(t *testing.T) {
			violations := CheckAttributeVocabulary(test.names)
			if test.violating == "" {
				if len(violations) != 0 {
					t.Errorf("a well-formed name was rejected: %+v", violations)
				}
				return
			}
			for _, violation := range violations {
				if violation.Key == test.violating {
					return
				}
			}
			t.Errorf("%q was not reported; violations = %+v", test.violating,
				violations)
		})
	}
}

// TestPIPE166a_TheAttributesComeFromTheEnvelopeAndRoundTrip is the record's
// half of the harness invariant, at the unit where it is cheapest to state.
//
// The attributes ARE the envelope's fields. So an attribute set that cannot be
// read back into the same facts the envelope holds is not a rendering of the
// envelope, it is a second description of the same stage — which is exactly the
// class of defect the whole PIPE-163 campaign was about.
func TestPIPE166a_TheAttributesComeFromTheEnvelopeAndRoundTrip(t *testing.T) {
	evidence := NewEmptyPopulationSkip(
		"molecules among the produced functions",
		"atom/molecule classification of the parsed produced source")
	evidence.Population = &StagePopulation{
		Subject:  "molecules",
		Examined: 3,
		Derivation: EmptyCaseOnly(
			"no molecule owes a direct test"),
	}
	evidence.Claims = &StageClaims{
		Unmeasured: []string{"semantic completeness", "branch completeness"},
	}

	record, violations := NewStageLogRecord(
		"run-1", "task-1", 2, StageMolecules, StateSkipped,
		"the run composed nothing", evidence.Flatten(),
		1500*time.Millisecond, true)
	if len(violations) != 0 {
		t.Fatalf("the fixture writes keys the vocabulary gate refuses: %+v",
			violations)
	}

	attrs := map[string]any{}
	for _, attr := range record.Attrs() {
		if _, duplicate := attrs[attr.Key]; duplicate {
			t.Errorf("%q is emitted twice in one record", attr.Key)
		}
		attrs[attr.Key] = attr.Value.Any()
	}

	for key, want := range map[string]any{
		AttrRunID:                 "run-1",
		AttrTaskID:                "task-1",
		AttrAttempt:               uint64(2),
		AttrStageNumber:           int64(StageMolecules),
		AttrStageName:             "molecules",
		AttrStageState:            string(StateSkipped),
		AttrStageDurationMS:       int64(1500),
		AttrStageDetail:           "the run composed nothing",
		AttrSkipAuthority:         string(SkipAuthorityEmptyPopulation),
		AttrPopulationSubject:     "molecules",
		AttrPopulationExamined:    int64(3),
		AttrClaimsUnmeasuredCount: int64(2),
	} {
		if got := attrs[key]; got != want {
			t.Errorf("%s = %#v, want %#v", key, got, want)
		}
	}

	// The derivation round-trips as the same honesty marker the envelope holds.
	derivation, _ := attrs[AttrPopulationDerivation].(string)
	if Derivation(derivation).Kind() != "empty-case-only" {
		t.Errorf("%s = %q, which is not the envelope's derivation",
			AttrPopulationDerivation, derivation)
	}

	// And the digest identifies the evidence rather than merely existing.
	digest, _ := attrs[AttrEvidenceDigest].(string)
	if len(digest) != 64 {
		t.Errorf("%s = %q, want a sha256 hex digest", AttrEvidenceDigest, digest)
	}
	if digest != EvidenceDigest(evidence) {
		t.Error("the emitted digest does not identify the envelope it came from")
	}
	// A different envelope must produce a different digest, or the digest
	// joins nothing.
	other := NewEmptyPopulationSkip("atoms", "a different scan")
	if EvidenceDigest(other) == digest {
		t.Error("two different envelopes share one digest, so the digest " +
			"cannot tell a reader which row a line describes")
	}
}

// TestPIPE166a_AnUnmeasuredSpanEmitsNoDurationRatherThanZero keeps the honesty
// the durable row already carries.
func TestPIPE166a_AnUnmeasuredSpanEmitsNoDurationRatherThanZero(t *testing.T) {
	record, _ := NewStageLogRecord("", "task-1", 1, StageMolecules,
		StateBlocked, "awaiting a person", nil, 0, false)
	for _, attr := range record.Attrs() {
		if attr.Key == AttrStageDurationMS {
			t.Errorf("an unmeasured stage emitted a duration of %v; zero "+
				"milliseconds is a measurement and \"we did not measure\" is "+
				"not", attr.Value.Any())
		}
		if attr.Key == AttrRunID {
			t.Error("a ledger with no run identity emitted an empty run id, " +
				"which a query cannot distinguish from a real one")
		}
	}
}

// failingWriter fails every write, which is the sink condition the stability
// guarantee is about.
type failingWriter struct{ calls int }

func (writer *failingWriter) Write(payload []byte) (int, error) {
	writer.calls++
	return 0, errors.New("no space left on device")
}

// TestPIPE166a_AFailingSinkIsADroppedLineNotAFailedStage is the stability
// guarantee, pinned.
//
// A telemetry sink that can fail a pipeline stage has inverted the
// relationship between the work and the record of it. This asserts the
// inversion cannot happen: every emission returns, the failures are counted so
// a reader can discover the log is incomplete, and the warning is emitted once
// rather than once per stage.
func TestPIPE166a_AFailingSinkIsADroppedLineNotAFailedStage(t *testing.T) {
	sink := &failingWriter{}
	stageLog := NewStageLoggerTo(sink, nil)
	var warnings []string
	stageLog.warn = func(format string, arguments ...any) {
		warnings = append(warnings, format)
	}

	record, _ := NewStageLogRecord("run-1", "task-1", 1, StageMolecules,
		StateSatisfied, "held", map[string]any{"molecules": 2},
		time.Second, true)
	for index := 0; index < 5; index++ {
		stageLog.Emit(record)
	}

	if sink.calls == 0 {
		t.Fatal("the sink was never written to, so nothing was under test")
	}
	if dropped := stageLog.Dropped(); dropped != 5 {
		t.Errorf("dropped %d of 5 records; a reader cannot discover the log "+
			"is incomplete unless every drop is counted", dropped)
	}
	if len(warnings) != 1 {
		t.Errorf("warned %d time(s) for 5 drops; a sink failing on every "+
			"stage must not narrate every stage", len(warnings))
	}
	if err := stageLog.Close(); err != nil {
		t.Errorf("closing a logger with no closer errored: %v", err)
	}
}

// TestPIPE166a_ANilLoggerAndAPanickingHandlerAreBothSurvivable covers the
// other two ways emission could take a run down.
func TestPIPE166a_ANilLoggerAndAPanickingHandlerAreBothSurvivable(t *testing.T) {
	record, _ := NewStageLogRecord("run-1", "task-1", 1, StageMolecules,
		StateSatisfied, "held", nil, time.Second, true)

	var nilLogger *StageLogger
	nilLogger.Emit(record) // must not panic
	if nilLogger.Dropped() != 0 {
		t.Error("a nil logger reported a drop")
	}
	if err := nilLogger.Close(); err != nil {
		t.Errorf("closing a nil logger errored: %v", err)
	}

	// A writer that panics rather than erroring.
	stageLog := NewStageLoggerTo(panickingWriter{}, nil)
	stageLog.warn = func(string, ...any) {}
	stageLog.Emit(record) // must not panic
	if stageLog.Dropped() != 1 {
		t.Errorf("a panicking sink was not counted as a drop: %d",
			stageLog.Dropped())
	}
}

type panickingWriter struct{}

func (panickingWriter) Write([]byte) (int, error) { panic("sink went away") }

// TestPIPE166a_TheSinkWritesOneJSONLineUnderTheRunRoot pins the file contract:
// JSONL, in the run root, appended rather than truncated.
func TestPIPE166a_TheSinkWritesOneJSONLineUnderTheRunRoot(t *testing.T) {
	root := t.TempDir()
	stageLog, err := NewStageLogger(root)
	if err != nil {
		t.Fatalf("opening: %v", err)
	}
	record, _ := NewStageLogRecord("run-1", "task-1", 1, StageMolecules,
		StateSatisfied, "held", map[string]any{"molecules": 2},
		time.Second, true)
	stageLog.Emit(record)
	stageLog.Emit(record)
	if err := stageLog.Close(); err != nil {
		t.Fatalf("closing: %v", err)
	}

	path := filepath.Join(root, StageLogSinkName)
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("the sink wrote no %s in the run root: %v", StageLogSinkName, err)
	}
	lines := strings.Split(strings.TrimRight(string(content), "\n"), "\n")
	if len(lines) != 2 {
		t.Fatalf("wrote %d line(s) for 2 records", len(lines))
	}
	for _, line := range lines {
		var decoded map[string]any
		if err := json.Unmarshal([]byte(line), &decoded); err != nil {
			t.Fatalf("a line is not JSON: %v (%s)", err, line)
		}
		if decoded[AttrStageName] != "molecules" {
			t.Errorf("the line carries no stage name: %v", decoded)
		}
		if decoded["msg"] != "pipeline.stage.decided" {
			t.Errorf("the line's message is %v, which a tail cannot filter on",
				decoded["msg"])
		}
	}

	// Reopening appends rather than truncating, so a resumed run does not
	// erase the record of the attempts before it.
	reopened, err := NewStageLogger(root)
	if err != nil {
		t.Fatalf("reopening: %v", err)
	}
	reopened.Emit(record)
	if err := reopened.Close(); err != nil {
		t.Fatalf("closing the reopened log: %v", err)
	}
	content, err = os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Count(strings.TrimRight(string(content), "\n"), "\n") + 1; got != 3 {
		t.Errorf("reopening left %d line(s), want 3: a resumed run truncated "+
			"the record of the attempts before it", got)
	}
}

// TestPIPE166a_AnEmptyRunRootIsRefusedOnceRatherThanSilently keeps the one
// failure a caller can act on visible at the one moment it can act.
func TestPIPE166a_AnEmptyRunRootIsRefusedOnceRatherThanSilently(t *testing.T) {
	if _, err := NewStageLogger("   "); err == nil {
		t.Error("an empty run root was accepted, so a misconfigured run would " +
			"write its log nowhere and say nothing")
	}
}

// TestPIPE166a_TheFileSinkHoldsNoHandleBetweenRecords is the pin that keeps
// the whole lifecycle question dissolved.
//
// The first design held one file handle for the life of the run, which needed
// a lifecycle correct on every path — and the moment production emission went
// live it turned 23 ledger construction sites across eight test files into
// Windows failures, because an unreleased handle makes the containing
// directory undeletable. Appending per record removed the handle, and with it
// the lifecycle and every site that had to get it right.
//
// Asserted so it stays removed, and portably: removing the log while the
// logger is live must succeed, and the next record must recreate it. A
// long-lived handle fails the first half on Windows outright, and fails the
// second half everywhere else — a held descriptor keeps writing into the
// unlinked file, so the recreated one comes back missing the record that was
// supposed to land in it.
func TestPIPE166a_TheFileSinkHoldsNoHandleBetweenRecords(t *testing.T) {
	root := t.TempDir()
	stageLog, err := NewStageLogger(root)
	if err != nil {
		t.Fatalf("opening: %v", err)
	}
	t.Cleanup(func() { _ = stageLog.Close() })

	first, _ := NewStageLogRecord("run-1", "task-1", 1, StageAtoms,
		StateSatisfied, "the first decision", nil, time.Second, true)
	stageLog.Emit(first)

	path := filepath.Join(root, StageLogSinkName)
	if err := os.Remove(path); err != nil {
		t.Fatalf("the log could not be removed while the logger is live, so "+
			"a handle is held across records and every temporary run root "+
			"becomes undeletable on Windows: %v", err)
	}

	second, _ := NewStageLogRecord("run-1", "task-1", 1, StageMolecules,
		StateSatisfied, "the second decision", nil, time.Second, true)
	stageLog.Emit(second)

	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("the next record did not recreate the log: %v", err)
	}
	if !strings.Contains(string(content), "the second decision") {
		t.Errorf("the record after removal did not land in the recreated "+
			"log, so the sink is still writing through a handle opened "+
			"earlier. Log holds: %q", string(content))
	}
	if stageLog.Dropped() != 0 {
		t.Errorf("appending after removal was counted as %d drop(s)",
			stageLog.Dropped())
	}
}
