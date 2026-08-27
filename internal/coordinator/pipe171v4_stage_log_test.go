package coordinator

// PIPE-171 lane V4: an adversarial read of the stage-log emission path.
//
// This file is test-only. PIPE-166a owns the emission code, and anything found
// here is reported to that lane rather than repaired here.
//
// The property under test is the one the emission path states about itself:
// that the detail it emits is the string the durable row kept, taken from the
// record rather than re-derived, "so the log passes the boundary exactly once
// and cannot pass a different one" (internal/pipeline/stage_log.go:163-171,
// echoed at agent_pipeline_ledger.go:471-476). That claim is what makes the
// log safe to read as a description of the database, and it is worth an
// independent check because both halves of it are asserted in prose.

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/pipeline"
	"codeflux.dev/codeflux/internal/storage"
)

// v4StageLogHarness is PIPE-166a's stageLogHarness plus the two handles this
// file needs: the repositories, so an emitted record can be compared against
// the row it claims to describe, and the task, so those rows can be found.
//
// It is a local harness rather than an extension of the shared one because
// that harness belongs to the lane that owns the emission code; widening it
// from here would edit their fixture to serve an adversarial read of it.
type v4StageLogHarness struct {
	ledger       *pipelineLedger
	sink         *bytes.Buffer
	repositories *storage.Repositories
	taskID       domain.TaskID
}

func newStageLogHarnessV4(t *testing.T) *v4StageLogHarness {
	t.Helper()
	clock := func() time.Time { return time.Date(2026, 8, 27, 12, 0, 0, 0, time.UTC) }
	repositories := pipelineAttemptRepositoriesWithClock(t, clock)
	taskID, _ := pipelineAttemptScope(t, repositories)
	ledger := newPipelineLedger(t.Context(), repositories, taskID, domain.RunID{})
	// Registered after the TempDir above, so LIFO cleanup closes the sink
	// before the directory holding the database is removed.
	closeStageLogAfterTest(t, ledger)
	sink := &bytes.Buffer{}
	ledger.attachStageLog(pipeline.NewStageLoggerTo(sink, nil))
	return &v4StageLogHarness{
		ledger: ledger, sink: sink,
		repositories: repositories, taskID: taskID,
	}
}

func (harness *v4StageLogHarness) lines(t *testing.T) []map[string]any {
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

// stageDetail reads back the durable detail one stage kept, and whether the
// stage produced a row at all.
func stageDetail(
	t *testing.T, harness *v4StageLogHarness, stage pipeline.Number,
) (string, bool) {
	t.Helper()
	stages, err := harness.repositories.ListPipelineStages(
		t.Context(), harness.taskID, 1)
	if err != nil {
		t.Fatalf("read the durable rows back: %v", err)
	}
	for _, record := range stages {
		if record.Stage == stage {
			return record.DetailRedacted, true
		}
	}
	return "", false
}

// REPRODUCTION -- THIS TEST IS EXPECTED TO FAIL. It pins a defect in code this
// lane does not own (PIPE-166a / storage), reported rather than repaired.
//
// A stage whose detail runs past 4096 bytes loses its entire durable row, and
// loses it silently. The chain:
//
//  1. stageDecisionTelemetry (agent_decision_telemetry.go) sets the decision's
//     RationaleRedacted to the untruncated detail.
//  2. RecordPipelineStageResult truncates DetailRedacted to 4096
//     (pipeline_stage_repository.go:151-154) but leaves the rationale alone.
//  3. normalizePipelineDecisionTelemetry then rejects the whole write:
//     "pipeline decision rationale is empty or exceeds 4096 bytes".
//  4. recordMeasured swallows that error by design, releases its claim and
//     returns (agent_pipeline_ledger.go:448-459).
//
// The stage therefore appears nowhere: no row, no stage-log record, no line in
// the run report's decision tree, and no note anywhere saying a decision went
// missing. It fails precisely when a stage has the most to say -- a gate that
// enumerates every violation it found is exactly the long-detail case -- so
// the record is thinnest where the evidence mattered most.
//
// The 4096-byte bound is a real column CHECK
// (migrations/000082_pipeline_stage_records_widen_for_renumber.sql:73-75), so
// the fix is to truncate the rationale the way the detail is already
// truncated, on a rune boundary, rather than to widen the column.
func TestPIPE171V4_AStageWithAnOverlongDetailStillReachesTheLedger(t *testing.T) {
	harness := newStageLogHarnessV4(t)

	// Just past the bound. A real failing gate listing several hundred
	// violations reaches this comfortably.
	detail := "violation: " + strings.Repeat("x", 4200)
	harness.ledger.decide(t.Context(), pipeline.StageAtoms,
		broke(detail, map[string]any{"atoms": 0}))

	stored, recorded := stageDetail(t, harness, pipeline.StageAtoms)
	if !recorded {
		t.Fatalf("a stage decision with a %d-byte detail wrote no durable row "+
			"at all; the decision is absent from the ledger, from the stage log "+
			"and from the run report, and nothing reports the loss", len(detail))
	}
	if len(stored) == 0 {
		t.Fatalf("the stage recorded an empty detail")
	}

	records := harness.lines(t)
	if len(records) != 1 {
		t.Fatalf("one stage decision emitted %d records", len(records))
	}
	emitted, _ := records[0][pipeline.AttrStageDetail].(string)
	// stage_log.go:163-171 documents the emitted detail as "the same string
	// the durable row stored". Once the row above exists, that claim is
	// checkable -- and a truncating fix must truncate both sides identically
	// or it trades this defect for a quieter one.
	if emitted != stored {
		t.Errorf("the emitted detail is not the detail the row kept: the log "+
			"carries %d bytes and the row kept %d, though stage_log.go "+
			"documents them as the same string",
			len(emitted), len(stored))
	}
}

// The control case for the test above: below the bound, the row exists and the
// emitted detail really is the stored one. This one passes, which is what
// makes the failure above a cliff at 4096 rather than a broken path.
func TestPIPE171V4_TheEmittedDetailIsTheDetailTheRowKept(t *testing.T) {
	harness := newStageLogHarnessV4(t)

	detail := "violation: " + strings.Repeat("x", 3000)
	harness.ledger.decide(t.Context(), pipeline.StageAtoms,
		broke(detail, map[string]any{"atoms": 0}))

	stored, recorded := stageDetail(t, harness, pipeline.StageAtoms)
	if !recorded {
		t.Fatal("a stage decision below the detail bound wrote no durable row")
	}
	records := harness.lines(t)
	if len(records) != 1 {
		t.Fatalf("one stage decision emitted %d records", len(records))
	}
	if emitted, _ := records[0][pipeline.AttrStageDetail].(string); emitted != stored {
		t.Errorf("emitted detail (%d bytes) differs from the stored one (%d bytes)",
			len(emitted), len(stored))
	}
}

// Every emitted line has to be one self-contained JSON object. A reader
// streams this file line by line, so a record split across lines or a line
// holding two records both turn the log into something no consumer can parse
// incrementally.
func TestPIPE171V4_EveryEmittedLineIsOneSelfContainedJSONObject(t *testing.T) {
	harness := newStageLogHarnessV4(t)

	// A detail carrying the characters that break naive line protocols: a
	// newline, a quote, a backslash, and a control byte.
	harness.ledger.decide(t.Context(), pipeline.StageAtoms,
		broke("first line\nsecond \"quoted\" line\\ and \x1b[2J a control byte",
			map[string]any{"atoms": 0}))
	harness.ledger.decide(t.Context(), pipeline.StageMolecules,
		held("2 boundary composition(s)", map[string]any{"molecules": 2}))

	text := strings.TrimRight(harness.sink.String(), "\n")
	lines := strings.Split(text, "\n")
	if len(lines) != 2 {
		t.Fatalf("two stage decisions produced %d lines; a detail's newline "+
			"escaped into the line protocol:\n%s", len(lines), text)
	}
	for index, line := range lines {
		var decoded map[string]any
		if err := json.Unmarshal([]byte(line), &decoded); err != nil {
			t.Fatalf("line %d is not one JSON object: %v\n%s", index+1, err, line)
		}
		if decoded[pipeline.AttrTaskID] == nil {
			t.Errorf("line %d carries no task identity: %s", index+1, line)
		}
	}
}

// The evidence map is summarised as a digest rather than emitted. That is what
// keeps an arbitrarily large or sensitive evidence payload out of the log, so
// it is worth pinning rather than assuming: a change that started emitting the
// map would be invisible to every other test here.
func TestPIPE171V4_EvidenceIsDigestedRatherThanEmitted(t *testing.T) {
	harness := newStageLogHarnessV4(t)

	const marker = "SENSITIVE-EVIDENCE-VALUE-9f3a"
	harness.ledger.decide(t.Context(), pipeline.StageAtoms,
		held("3 atomic function(s)", map[string]any{
			"atoms": 3, "transcript": marker,
		}))

	emitted := harness.sink.String()
	if strings.Contains(emitted, marker) {
		t.Errorf("an evidence value reached the emitted record verbatim:\n%s",
			emitted)
	}
	records := harness.lines(t)
	if len(records) != 1 {
		t.Fatalf("one stage decision emitted %d records", len(records))
	}
	if records[0][pipeline.AttrEvidenceDigest] == nil {
		t.Errorf("evidence was dropped without leaving a digest: %v", records[0])
	}
}
