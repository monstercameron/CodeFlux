package pipeline

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"
)

// PIPE-171-V1. Adversarial verification of the PIPE-164a envelope's TOTALITY
// claim, expressed as a Go native fuzz target rather than a table.
//
// ParseStageEvidence documents itself as total: "it never returns an error and
// never drops a key ... so Flatten(ParseStageEvidence(m)) reproduces m". The
// pinned tests establish that over 71 real rows and eight hand-written shapes.
// Neither can reach the shapes a durable row could legally hold but this
// particular rung-6 run happened not to produce -- a whitespace subject, a
// derivation whose value is plain "derived", a key that differs from a
// canonical one only by surrounding space. Those are exactly where a total
// parser stops being total, so they are what the fuzzer is pointed at.
//
// The comparison is CANONICAL JSON, matching the pinned tests: JSON is what a
// durable reader sees, so an int 3 and a float64 3 are the same row and a
// dropped key is not.

// canonicalEvidenceJSON renders a value the way a durable reader sees it,
// after a database round trip through encoding/json.
func canonicalEvidenceJSON(value any) (string, error) {
	encoded, err := json.Marshal(value)
	if err != nil {
		return "", err
	}
	var normalized any
	if err := json.Unmarshal(encoded, &normalized); err != nil {
		return "", err
	}
	again, err := json.Marshal(normalized)
	if err != nil {
		return "", err
	}
	return string(again), nil
}

// realCorpusRows returns all 71 real durable evidence rows as raw JSON, so a
// fuzz target's mutations start from shapes stages actually write rather than
// from invented ones.
func realCorpusRows(f *testing.F) []string {
	f.Helper()
	content, err := os.ReadFile("testdata/rung6_stage_evidence.tsv")
	if err != nil {
		f.Fatalf("reading the rung-6 corpus: %v", err)
	}
	var rows []string
	for _, line := range strings.Split(string(content), "\n") {
		line = strings.TrimRight(line, "\r")
		if strings.TrimSpace(line) == "" {
			continue
		}
		parts := strings.SplitN(line, "\t", 2)
		if len(parts) != 2 {
			continue
		}
		rows = append(rows, parts[1])
	}
	if len(rows) < 60 {
		f.Fatalf("only %d corpus seed(s); the corpus has been truncated and "+
			"the fuzz target is starting from nothing real", len(rows))
	}
	return rows
}

// FuzzParseStageEvidenceRoundTrip is the totality property as a fuzz target.
//
// Three assertions, in the order a failure is worth reading:
//
//  1. ParseStageEvidence does not panic on any JSON object. A parser whose job
//     is reading rows nobody can rewrite may not choose which ones it survives.
//  2. Flatten(Parse(m)) canonicalises to m. A key that changes spelling or
//     disappears is a durable row this package silently rewrote.
//  3. The violation report is stable: parsing the same map twice reports the
//     same violations, in the same order.
func FuzzParseStageEvidenceRoundTrip(f *testing.F) {
	for _, row := range realCorpusRows(f) {
		f.Add(row)
	}
	for _, seed := range []string{
		`{}`,
		`{"examined":4}`,
		`{"atoms_examined":3,"atoms_derivation":"derived"}`,
		`{" _examined":1}`,
		`{" atoms_examined":1}`,
		`{"skip_authority":"declared-run-profile","population":"p","established_by":"m"}`,
		`{"claims_measured":["a"],"claims_unmeasured":["b"]}`,
		`{"claims_measured":[]}`,
		`{"claims_measured":[1]}`,
		`{"atoms_examined":3,"established_by":"m","skip_authority":"x"}`,
		`{"stages_total":65}`,
		`{"nested":{"deep":[1,"two",null]}}`,
		`{"atoms_examined":1e3}`,
		`{"atoms_examined":3.5}`,
		`{"états_examined":2}`,
	} {
		f.Add(seed)
	}

	f.Fuzz(func(t *testing.T, encoded string) {
		var flat map[string]any
		if err := json.Unmarshal([]byte(encoded), &flat); err != nil || flat == nil {
			t.Skip()
		}
		before, err := canonicalEvidenceJSON(flat)
		if err != nil {
			t.Skip()
		}

		envelope, violations := ParseStageEvidence(flat)
		rebuilt := envelope.Flatten()

		after, err := canonicalEvidenceJSON(rebuilt)
		if err != nil {
			t.Fatalf("the envelope emitted a map that does not marshal, from "+
				"a row that did: %v\n  row: %s", err, before)
		}
		if before != after {
			t.Fatalf("ParseStageEvidence is not total: the round trip "+
				"rewrote a durable row.\n before: %s\n  after: %s",
				before, after)
		}

		_, second := ParseStageEvidence(flat)
		if !reflect.DeepEqual(violations, second) {
			t.Fatalf("the violation report is not stable across two parses "+
				"of one map.\n first: %+v\nsecond: %+v", violations, second)
		}
	})
}

// FuzzStageLogEmissionJoinsItsRow is the second target: the stage log's own
// claim, over arbitrary rows and arbitrary redacted detail.
//
// A log line exists to be joined to the durable row it describes, and the
// digest attribute is the whole join. Three things have to hold for any row a
// database can hold and any detail the redactor can produce:
//
//  1. one Emit produces exactly one Write, which is exactly one line;
//  2. the line is a whole JSON object -- a detail carrying quotes, newlines,
//     control characters or invalid UTF-8 must be escaped, not emitted raw;
//  3. the digest attribute equals sha256 over the row's own canonical JSON,
//     so a reader holding only the row can compute the join.
func FuzzStageLogEmissionJoinsItsRow(f *testing.F) {
	for _, row := range realCorpusRows(f) {
		f.Add(row, "run-1", "task-1", "held")
	}
	for _, seed := range []string{
		`{}`,
		`{"skip_authority":"declared-run-profile","population":"p","established_by":"m"}`,
		`{"atoms_examined":3,"atoms_derivation":"not-derived: nothing scans"}`,
		`{"claims_unmeasured":["semantic completeness"]}`,
	} {
		f.Add(seed, "run-1", "task-1", "held")
	}
	f.Add(`{}`, "", "", "")
	f.Add(`{}`, "run\n1", "task\t1", "a detail with \"quotes\" and \x00 a nul")
	f.Add(`{}`, "run-1", "task-1", "\xff\xfe invalid utf-8")

	f.Fuzz(func(t *testing.T, encoded, runID, taskID, detail string) {
		var flat map[string]any
		if err := json.Unmarshal([]byte(encoded), &flat); err != nil || flat == nil {
			t.Skip()
		}
		canonical, err := canonicalEvidenceJSON(flat)
		if err != nil {
			t.Skip()
		}

		record, _ := NewStageLogRecord(runID, taskID, 1, StageMolecules,
			StateSatisfied, detail, flat, time.Second, true)

		sink := &countingRecordingSink{}
		stageLog := NewStageLoggerTo(sink, nil)
		stageLog.warn = func(string, ...any) {}
		stageLog.Emit(record)

		if dropped := stageLog.Dropped(); dropped != 0 {
			t.Fatalf("a sink that refused nothing dropped %d record(s)", dropped)
		}
		writes := sink.captured()
		if len(writes) != 1 {
			t.Fatalf("one Emit produced %d write(s); the one-write-per-record "+
				"claim is what keeps concurrent appends from interleaving",
				len(writes))
		}
		line := writes[0]
		if strings.Count(string(line), "\n") != 1 ||
			!strings.HasSuffix(string(line), "\n") {
			t.Fatalf("the record is not exactly one line: %q", line)
		}

		var decoded map[string]any
		if err := json.Unmarshal(line, &decoded); err != nil {
			t.Fatalf("the emitted line is not a whole JSON object: %v\n%q",
				err, line)
		}

		sum := sha256.Sum256([]byte(canonical))
		want := hex.EncodeToString(sum[:])
		if got := decoded[AttrEvidenceDigest]; got != want {
			t.Fatalf("the emitted digest does not identify the row it "+
				"describes.\n  emitted: %v\n     want: %v\n      row: %s",
				got, want, canonical)
		}
	})
}
