package pipeline

import (
	"bufio"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// PIPE-171-V1. The stage logger under load and under failure.
//
// Two claims in stage_log.go are load-bearing and neither is checked by the
// pinned tests, which emit records one at a time:
//
//	"slog's JSON handler issues exactly one Write per record and serialises
//	 them on its own mutex, so this is one open-append-close per stage
//	 decision with no interleaving, including when PIPE-058a runs a wave of
//	 stages concurrently"
//
//	"Dropped is how many records the sink refused. Non-zero means the log is
//	 incomplete, which a reader has to be able to discover."
//
// The first is a JSONL integrity claim: half a record interleaved with half of
// another produces a file where every line is syntactically plausible and one
// decision is missing. The second is an exactness claim -- a drop counter that
// is approximately right tells a reader the log is incomplete without telling
// them by how much, which is the same as not counting.

// countingRecordingSink records every Write as a separate payload, which is
// what makes the one-Write-per-record claim checkable rather than assumed.
type countingRecordingSink struct {
	mutex  sync.Mutex
	writes [][]byte
}

func (sink *countingRecordingSink) Write(payload []byte) (int, error) {
	// Copied: slog reuses its buffer between records, so retaining the slice
	// would leave every entry holding whatever was written last.
	captured := append([]byte(nil), payload...)
	sink.mutex.Lock()
	sink.writes = append(sink.writes, captured)
	sink.mutex.Unlock()
	return len(payload), nil
}

func (sink *countingRecordingSink) captured() [][]byte {
	sink.mutex.Lock()
	defer sink.mutex.Unlock()
	return append([][]byte(nil), sink.writes...)
}

// intermittentSink fails every third write, which is the shape of a disk
// filling up rather than a disk that was never there.
type intermittentSink struct {
	mutex    sync.Mutex
	attempts int
	refused  int
}

func (sink *intermittentSink) Write(payload []byte) (int, error) {
	sink.mutex.Lock()
	defer sink.mutex.Unlock()
	sink.attempts++
	if sink.attempts%3 == 0 {
		sink.refused++
		return 0, errors.New("no space left on device")
	}
	return len(payload), nil
}

func (sink *intermittentSink) counts() (int, int) {
	sink.mutex.Lock()
	defer sink.mutex.Unlock()
	return sink.attempts, sink.refused
}

// stormRecords builds distinguishable records so a lost one is identifiable
// rather than merely uncounted.
func stormRecords(t *testing.T, count int) []StageLogRecord {
	t.Helper()
	records := make([]StageLogRecord, 0, count)
	for index := 0; index < count; index++ {
		record, _ := NewStageLogRecord(
			"run-storm", "task-storm", uint64(index), StageMolecules,
			StateSatisfied, "held under load",
			map[string]any{
				"molecules_examined": index,
				"established_by":     "the storm fixture",
			},
			time.Duration(index)*time.Millisecond, true)
		records = append(records, record)
	}
	return records
}

// emitConcurrently runs the storm: goroutines emitters, each emitting each
// record once, all released together so the writes genuinely contend.
func emitConcurrently(stageLog *StageLogger, records []StageLogRecord, emitters int) {
	release := make(chan struct{})
	var waiting sync.WaitGroup
	for emitter := 0; emitter < emitters; emitter++ {
		waiting.Add(1)
		go func() {
			defer waiting.Done()
			<-release
			for _, record := range records {
				stageLog.Emit(record)
			}
		}()
	}
	close(release)
	waiting.Wait()
}

// TestPIPE171V1_AHundredConcurrentEmittersProduceWholeLines.
//
// The one-Write-per-record claim, asserted three ways at once: the sink is
// written to exactly as many times as records were emitted, every payload is
// exactly one line, and every line is a complete JSON object carrying the
// stage-decision message. A handler that split a record across two writes
// would satisfy none of them, and a file sink appending those two writes from
// different goroutines is how a stage decision goes missing from a log that
// still parses.
func TestPIPE171V1_AHundredConcurrentEmittersProduceWholeLines(t *testing.T) {
	const emitters = 100
	const perEmitter = 10

	sink := &countingRecordingSink{}
	stageLog := NewStageLoggerTo(sink, nil)
	stageLog.warn = func(string, ...any) {}

	emitConcurrently(stageLog, stormRecords(t, perEmitter), emitters)

	writes := sink.captured()
	if len(writes) != emitters*perEmitter {
		t.Errorf("%d write(s) for %d record(s); the handler is not issuing "+
			"exactly one Write per record, and a file sink appending from "+
			"several goroutines would interleave the fragments",
			len(writes), emitters*perEmitter)
	}
	if dropped := stageLog.Dropped(); dropped != 0 {
		t.Errorf("a sink that refused nothing produced %d drop(s)", dropped)
	}

	for index, payload := range writes {
		text := string(payload)
		if !strings.HasSuffix(text, "\n") {
			t.Fatalf("write %d does not end in a newline, so two records "+
				"share a line: %.120s", index, text)
		}
		if strings.Count(text, "\n") != 1 {
			t.Fatalf("write %d carries %d newline(s), so it is not one "+
				"record: %.120s", index, strings.Count(text, "\n"), text)
		}
		var decoded map[string]any
		if err := json.Unmarshal(payload, &decoded); err != nil {
			t.Fatalf("write %d is not a whole JSON object: %v\n%.200s",
				index, err, text)
		}
		if decoded["msg"] != "pipeline.stage.decided" {
			t.Fatalf("write %d is not a stage decision: %v", index, decoded["msg"])
		}
		if _, carried := decoded[AttrEvidenceDigest]; !carried {
			t.Fatalf("write %d carries no evidence digest, so it cannot be "+
				"joined to the row it describes", index)
		}
	}
}

// TestPIPE171V1_DropsAreCountedExactlyUnderConcurrency.
//
// "Non-zero means the log is incomplete" is only useful if the number is
// exact. Under a storm the counter is the one piece of shared mutable state
// in the type, so an off-by-any is a lost update, and a lost update here
// under-reports how much of the log is missing -- which is the direction that
// misleads.
func TestPIPE171V1_DropsAreCountedExactlyUnderConcurrency(t *testing.T) {
	const emitters = 100
	const perEmitter = 9

	sink := &intermittentSink{}
	stageLog := NewStageLoggerTo(sink, nil)
	var warnings int
	var warnMutex sync.Mutex
	stageLog.warn = func(string, ...any) {
		warnMutex.Lock()
		warnings++
		warnMutex.Unlock()
	}

	emitConcurrently(stageLog, stormRecords(t, perEmitter), emitters)

	attempts, refused := sink.counts()
	if attempts != emitters*perEmitter {
		t.Errorf("the sink saw %d write(s) for %d record(s)",
			attempts, emitters*perEmitter)
	}
	if refused == 0 {
		t.Fatal("the sink refused nothing, so nothing was under test")
	}
	if dropped := stageLog.Dropped(); dropped != int64(refused) {
		t.Errorf("the sink refused %d record(s) and %d were counted; a "+
			"reader is told the log is incomplete by the wrong amount",
			refused, dropped)
	}

	warnMutex.Lock()
	seen := warnings
	warnMutex.Unlock()
	if seen != 1 {
		t.Errorf("warned %d time(s) for %d drops; the warning is documented "+
			"as at most one", seen, refused)
	}
}

// TestPIPE171V1_TheFileSinkSurvivesAStormAsValidJSONL.
//
// The claim end to end, through the real open-append-close sink rather than
// through a writer a test controls. A hundred goroutines against one file, and
// afterwards every line must parse and the count must be exact. This is the
// check that would catch an O_APPEND assumption that does not hold on Windows.
func TestPIPE171V1_TheFileSinkSurvivesAStormAsValidJSONL(t *testing.T) {
	const emitters = 100
	const perEmitter = 5

	root := t.TempDir()
	stageLog, err := NewStageLogger(root)
	if err != nil {
		t.Fatalf("opening the stage log: %v", err)
	}
	stageLog.warn = func(string, ...any) {}
	defer func() {
		if closeErr := stageLog.Close(); closeErr != nil {
			t.Errorf("closing: %v", closeErr)
		}
	}()

	emitConcurrently(stageLog, stormRecords(t, perEmitter), emitters)

	if dropped := stageLog.Dropped(); dropped != 0 {
		t.Errorf("%d record(s) dropped against a writable temporary "+
			"directory", dropped)
	}

	file, err := os.Open(filepath.Join(root, StageLogSinkName))
	if err != nil {
		t.Fatalf("reading the stage log back: %v", err)
	}
	defer file.Close()

	lines := 0
	scanner := bufio.NewScanner(file)
	scanner.Buffer(make([]byte, 0, 1<<20), 1<<20)
	for scanner.Scan() {
		line := scanner.Bytes()
		if len(strings.TrimSpace(string(line))) == 0 {
			continue
		}
		var decoded map[string]any
		if err := json.Unmarshal(line, &decoded); err != nil {
			t.Fatalf("line %d of the stage log is not a whole JSON object, "+
				"so two concurrent appends interleaved: %v\n%.200s",
				lines+1, err, line)
		}
		if decoded["msg"] != "pipeline.stage.decided" {
			t.Fatalf("line %d is not a stage decision: %v", lines+1, decoded["msg"])
		}
		lines++
	}
	if err := scanner.Err(); err != nil {
		t.Fatalf("scanning the stage log: %v", err)
	}
	if lines != emitters*perEmitter {
		t.Errorf("the stage log holds %d line(s) for %d emitted record(s)",
			lines, emitters*perEmitter)
	}
}

// TestPIPE171V1_TwoLoggersOnOneRunRootDoNotInterleave.
//
// The sink is documented as safe when "PIPE-058a runs a wave of stages
// concurrently". That wording covers one logger shared by a wave; it does not
// obviously cover two loggers over the same run root, which is what a resumed
// run plus a live one, or two coordinators sharing a directory, would produce.
// The type holds no handle, so nothing prevents it -- which makes it worth
// knowing whether the operating system's append semantics carry the claim.
func TestPIPE171V1_TwoLoggersOnOneRunRootDoNotInterleave(t *testing.T) {
	const emitters = 25
	const perEmitter = 8

	root := t.TempDir()
	records := stormRecords(t, perEmitter)

	var loggers []*StageLogger
	for index := 0; index < 4; index++ {
		stageLog, err := NewStageLogger(root)
		if err != nil {
			t.Fatalf("opening logger %d: %v", index, err)
		}
		stageLog.warn = func(string, ...any) {}
		loggers = append(loggers, stageLog)
	}

	var waiting sync.WaitGroup
	release := make(chan struct{})
	for _, stageLog := range loggers {
		waiting.Add(1)
		go func(target *StageLogger) {
			defer waiting.Done()
			<-release
			emitConcurrently(target, records, emitters)
		}(stageLog)
	}
	close(release)
	waiting.Wait()

	for index, stageLog := range loggers {
		if dropped := stageLog.Dropped(); dropped != 0 {
			t.Errorf("logger %d dropped %d record(s)", index, dropped)
		}
		if err := stageLog.Close(); err != nil {
			t.Errorf("closing logger %d: %v", index, err)
		}
	}

	content, err := os.ReadFile(filepath.Join(root, StageLogSinkName))
	if err != nil {
		t.Fatalf("reading the stage log back: %v", err)
	}
	lines := 0
	for _, line := range strings.Split(string(content), "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		var decoded map[string]any
		if err := json.Unmarshal([]byte(line), &decoded); err != nil {
			t.Fatalf("four loggers over one run root interleaved their "+
				"appends; line %d does not parse: %v\n%.200s",
				lines+1, err, line)
		}
		lines++
	}
	if want := 4 * emitters * perEmitter; lines != want {
		t.Errorf("the stage log holds %d line(s) for %d emitted record(s)",
			lines, want)
	}
}

// TestPIPE171V1_ARunRootThatCannotHoldASinkIsRefusedNotPanicked.
//
// NewStageLogger is the one place in this type that can fail, and its contract
// is that it fails HERE or not at all. Windows supplies the interesting
// inputs: reserved device names, characters the filesystem refuses, a path
// where a file already sits, and paths past the legacy length limit. Every one
// of them must produce either a working logger or an error -- never a panic,
// never a nil logger with a nil error, and never a logger that silently
// counts every record as dropped.
func TestPIPE171V1_ARunRootThatCannotHoldASinkIsRefusedNotPanicked(t *testing.T) {
	base := t.TempDir()

	existingFile := filepath.Join(base, "not-a-directory")
	if err := os.WriteFile(existingFile, []byte("occupied"), 0o600); err != nil {
		t.Fatalf("preparing the fixture: %v", err)
	}
	occupiedSinkRoot := filepath.Join(base, "sink-is-a-directory")
	if err := os.MkdirAll(filepath.Join(occupiedSinkRoot, StageLogSinkName), 0o750); err != nil {
		t.Fatalf("preparing the fixture: %v", err)
	}

	for _, candidate := range []struct {
		name string
		root string
	}{
		{"empty", ""},
		{"blank", "   "},
		{"tab and newline", "\t\n"},
		{"a file where the directory should be", existingFile},
		{"a file below a file", filepath.Join(existingFile, "below")},
		{"the sink name already a directory", occupiedSinkRoot},
		{"a reserved device name", filepath.Join(base, "CON")},
		{"a second reserved device name", filepath.Join(base, "NUL")},
		{"a character the filesystem refuses", filepath.Join(base, "a*b?c")},
		{"a colon inside a segment", filepath.Join(base, "a:b")},
		{"a trailing dot", filepath.Join(base, "trailing.")},
		{"a trailing space", filepath.Join(base, "trailing ")},
		{"forward slashes", base + "/forward/slashes"},
		{"a nested path that does not exist", filepath.Join(base, "a", "b", "c")},
		{"a trailing separator", filepath.Join(base, "trailing-sep") + string(filepath.Separator)},
		{"past the legacy path limit",
			filepath.Join(base, strings.Repeat("d", 120), strings.Repeat("e", 120),
				strings.Repeat("f", 120))},
	} {
		t.Run(candidate.name, func(t *testing.T) {
			stageLog, err := NewStageLogger(candidate.root)

			if err != nil {
				if stageLog != nil {
					t.Errorf("refused with %v and still returned a logger; a "+
						"caller checking only one of the two gets the other",
						err)
				}
				if !strings.HasPrefix(err.Error(), "stage log: ") {
					t.Errorf("the error does not say which subsystem "+
						"refused: %v", err)
				}
				return
			}
			if stageLog == nil {
				t.Fatal("returned a nil logger and a nil error, which every " +
					"caller will dereference")
			}
			defer stageLog.Close()
			stageLog.warn = func(string, ...any) {}

			// Accepted means usable: a logger that constructs and then drops
			// everything is the silent stream of dropped records the probe
			// exists to prevent.
			record, _ := NewStageLogRecord("run-1", "task-1", 1, StageMolecules,
				StateSatisfied, "held", nil, time.Second, true)
			stageLog.Emit(record)
			if dropped := stageLog.Dropped(); dropped != 0 {
				t.Errorf("construction succeeded and %d record(s) were "+
					"dropped anyway; the probe passed and the sink does not "+
					"work", dropped)
			}
			path := filepath.Join(candidate.root, StageLogSinkName)
			if _, statErr := os.Stat(path); statErr != nil {
				t.Errorf("no sink at %s after a successful emit: %v",
					path, statErr)
			}
		})
	}
}
