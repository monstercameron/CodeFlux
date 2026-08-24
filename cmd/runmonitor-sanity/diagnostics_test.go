package main

import (
	"database/sql"
	"path/filepath"
	"strings"
	"testing"

	_ "modernc.org/sqlite"
)

// diagnosticFixture builds a database shaped like a run's, with only the
// columns these reads name. A real SQLite file rather than a stub, because
// the contract under test is the SQL: a column renamed upstream must fail
// here rather than silently narrate nothing.
func diagnosticFixture(t *testing.T, withValidations bool) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "codeflux.sqlite3"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	schema := []string{
		`CREATE TABLE runs (id TEXT, state TEXT, attempt INTEGER, updated_at_unix_micros INTEGER)`,
		`INSERT INTO runs VALUES ('run_1', 'running', 1, 1000)`,
		`CREATE TABLE planning_phase_turns (id TEXT, phase TEXT, subject TEXT, state TEXT,
			decode_result TEXT, semantic_result TEXT, accepted_revision INTEGER,
			model_identifier TEXT, model_effort TEXT, turn_source TEXT,
			rejection_redacted TEXT, created_at_unix_micros INTEGER, updated_at_unix_micros INTEGER)`,
		`INSERT INTO planning_phase_turns VALUES ('turn_1','interface','external interaction inventory',
			'rejected','accepted','rejected',NULL,'gpt-5.6-sol','low','provider',
			'acceptance 1 matches 0 interface surfaces',2000,2000)`,
		`CREATE TABLE provider_request_attempts (id TEXT, attempt_number INTEGER, state TEXT,
			error_class TEXT, retryable INTEGER, partial_stream_observed INTEGER,
			started_at_unix_micros INTEGER, first_response_at_unix_micros INTEGER,
			completed_at_unix_micros INTEGER, updated_at_unix_micros INTEGER)`,
		`INSERT INTO provider_request_attempts VALUES ('att_1',1,'failed','stream-died',1,1,
			3000000,NULL,9000000,3000)`,
	}
	if withValidations {
		schema = append(schema,
			`CREATE TABLE validations (id TEXT, profile_name TEXT, state TEXT, severity TEXT,
				summary_redacted TEXT, updated_at_unix_micros INTEGER)`,
			`INSERT INTO validations VALUES ('val_1','integration-tests','failed','blocking',
				'two packages do not build',4000)`)
	}
	for _, statement := range schema {
		if _, err := db.Exec(statement); err != nil {
			t.Fatalf("%s: %v", statement, err)
		}
	}
	return db
}

func detailFor(t *testing.T, records []record, tag string) string {
	t.Helper()
	for _, entry := range records {
		if entry.tag == tag {
			return entry.detail
		}
	}
	t.Fatalf("no %q record in %+v", tag, records)
	return ""
}

func TestDiagnosticsCarryTheFactsAReaderWouldOtherwiseOpenTheDatabaseFor(t *testing.T) {
	db := diagnosticFixture(t, true)
	diag := newDiagnostics()
	records, problems := diag.poll(db)
	if len(problems) != 0 {
		t.Fatalf("diagnostic reads reported %v", problems)
	}

	if got := detailFor(t, records, "run"); !strings.Contains(got, "state=running attempt=1") {
		t.Fatalf("run record = %q", got)
	}
	phase := detailFor(t, records, "phase")
	for _, required := range []string{
		"interface/external interaction inventory",
		"state=rejected", "decode=accepted", "semantic=rejected", "rev=-",
		"model=gpt-5.6-sol", "effort=low", "source=provider",
		"rejection: acceptance 1 matches 0 interface surfaces",
	} {
		if !strings.Contains(phase, required) {
			t.Fatalf("phase record missing %q: %q", required, phase)
		}
	}
	provider := detailFor(t, records, "provider")
	for _, required := range []string{
		"state=failed", "error=stream-died", "retryable=true", "partial-stream=true", "total=6s",
	} {
		if !strings.Contains(provider, required) {
			t.Fatalf("provider record missing %q: %q", required, provider)
		}
	}
	// The codex-exec transport records no first response at all. Claiming one
	// never arrived would read as a dead stream on every successful turn.
	if strings.Contains(provider, "first-byte") {
		t.Fatalf("an unrecorded first response was reported as a fact: %q", provider)
	}
	gate := detailFor(t, records, "gate")
	for _, required := range []string{"integration-tests", "state=failed", "severity=blocking", "two packages do not build"} {
		if !strings.Contains(gate, required) {
			t.Fatalf("gate record missing %q: %q", required, gate)
		}
	}

	// Ordered as one timeline, not grouped by which table each fact came from.
	for index := 1; index < len(records); index++ {
		if records[index].at.Before(records[index-1].at) {
			t.Fatalf("records are out of time order at %d: %+v", index, records)
		}
	}

	if repeat, _ := diag.poll(db); len(repeat) != 0 {
		t.Fatalf("unchanged rows narrated again: %+v", repeat)
	}
}

func TestDiagnosticsNarrateOnlyRealChangesAndOnlyOnce(t *testing.T) {
	db := diagnosticFixture(t, true)
	diag := newDiagnostics()
	diag.poll(db)

	// A row whose state moves is a movement; a row merely touched is not.
	if _, err := db.Exec(`UPDATE runs SET state='paused', updated_at_unix_micros=5000`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`UPDATE validations SET updated_at_unix_micros=6000`); err != nil {
		t.Fatal(err)
	}
	records, _ := diag.poll(db)
	if len(records) != 1 {
		t.Fatalf("expected exactly the run-state change, got %+v", records)
	}
	if got := records[0].detail; !strings.Contains(got, "state=paused") ||
		!strings.Contains(got, "resumable: continue this root") {
		t.Fatalf("run record did not carry the resume decision: %q", got)
	}
}

func TestDiagnosticsReportAnAbsentFamilyOnceInsteadOfFailing(t *testing.T) {
	db := diagnosticFixture(t, false)
	diag := newDiagnostics()
	records, problems := diag.poll(db)
	if len(problems) != 0 {
		t.Fatalf("an absent table was reported as a failure: %v", problems)
	}
	absent := detailFor(t, records, "absent")
	if !strings.Contains(absent, "validations") {
		t.Fatalf("absent record = %q", absent)
	}
	if detailFor(t, records, "run") == "" {
		t.Fatal("one absent family suppressed the families that are present")
	}

	repeat, _ := diag.poll(db)
	for _, entry := range repeat {
		if entry.tag == "absent" {
			t.Fatal("an absent family was reported on every poll")
		}
	}
}

func TestGatesThatHeldAreCountedAndGatesThatDidNotAreNamed(t *testing.T) {
	db := diagnosticFixture(t, true)
	if _, err := db.Exec(`INSERT INTO validations VALUES
		('val_2','build','passed','blocking','workspace builds',4100),
		('val_3','unit-tests','passed','blocking','all packages pass',4200)`); err != nil {
		t.Fatal(err)
	}
	diag := newDiagnostics()
	records, _ := diag.poll(db)

	gates := 0
	for _, entry := range records {
		if entry.tag == "gate" {
			gates++
			if !strings.Contains(entry.detail, "integration-tests") {
				t.Fatalf("a gate that held was narrated individually: %q", entry.detail)
			}
		}
	}
	if gates != 1 {
		t.Fatalf("expected only the failing gate to get its own line, got %d", gates)
	}
	rollup := detailFor(t, records, "gates")
	if !strings.Contains(rollup, "held=2") {
		t.Fatalf("roll-up = %q", rollup)
	}
	// The count is only useful if the names are recoverable.
	if !strings.Contains(rollup, "FROM validations WHERE state='passed'") {
		t.Fatalf("roll-up did not say how to recover the names: %q", rollup)
	}

	// A poll that adds nothing must not re-announce the same count.
	if repeat, _ := diag.poll(db); len(repeat) != 0 {
		t.Fatalf("unchanged gates narrated again: %+v", repeat)
	}
}

func TestEveryDiagnosticLineCarriesItsRowHandle(t *testing.T) {
	db := diagnosticFixture(t, true)
	records, _ := newDiagnostics().poll(db)
	wanted := map[string]string{
		"run":      "ref=runs#",
		"phase":    "ref=planning_phase_turns#",
		"provider": "ref=provider_request_attempts#",
		"gate":     "ref=validations#",
	}
	for tag, prefix := range wanted {
		if got := detailFor(t, records, tag); !strings.Contains(got, prefix) {
			t.Fatalf("%s line cannot be traced back to its row: %q", tag, got)
		}
	}
}

func TestReferenceParsingAcceptsNarratedHandlesAndRefusesEverythingElse(t *testing.T) {
	for _, accepted := range []struct {
		token string
		table string
		row   int64
	}{
		{"runs#3", "runs", 3},
		{"ref=validations#37", "validations", 37},
		{" ref=planning_phase_turns#9 ", "planning_phase_turns", 9},
		{"seq=127", "session_events", 127},
		{"sequence=1", "session_events", 1},
		{"session_events#221", "session_events", 221},
	} {
		table, row, err := parseReference(accepted.token)
		if err != nil || table != accepted.table || row != accepted.row {
			t.Fatalf("parseReference(%q) = %q, %d, %v", accepted.token, table, row, err)
		}
	}
	// The token arrives from a log file, so an unknown name must never reach a
	// query, and neither must anything shaped like SQL.
	for _, refused := range []string{
		"", "ref=", "runs", "runs#0", "runs#-1", "runs#abc",
		"users#1", "validations#1; DROP TABLE runs", "sqlite_master#1",
		"validations'--#1", "seq=one",
	} {
		if table, row, err := parseReference(refused); err == nil {
			t.Fatalf("parseReference(%q) resolved to %q#%d", refused, table, row)
		}
	}
}

func TestResolveReferencePrintsTheWholeRowAndSaysWhenThereIsNone(t *testing.T) {
	db := diagnosticFixture(t, true)
	var out strings.Builder
	if err := resolveReference(db, &out, "validations", 1); err != nil {
		t.Fatal(err)
	}
	printed := out.String()
	for _, required := range []string{
		"validations#1", "profile_name", "integration-tests",
		"summary_redacted", "two packages do not build", "severity", "blocking",
	} {
		if !strings.Contains(printed, required) {
			t.Fatalf("resolved record missing %q:\n%s", required, printed)
		}
	}

	if err := resolveReference(db, &strings.Builder{}, "validations", 4242); err == nil {
		t.Fatal("a row that does not exist resolved without complaint")
	}
}

func TestQuickReferenceCoversEveryResolvableFamily(t *testing.T) {
	for table := range resolvableTables {
		if !strings.Contains(quickReference, table) {
			t.Fatalf("-ref-help does not mention %q, so a reader cannot find it", table)
		}
	}
	for _, tag := range []string{"run ", "phase ", "provider ", "gate ", "gates ", "event ", "dropped ", "stage "} {
		if !strings.Contains(quickReference, tag) {
			t.Fatalf("-ref-help does not map the %q line tag to a record", strings.TrimSpace(tag))
		}
	}
}
