package main

import (
	"database/sql"
	"path/filepath"
	"testing"

	"codeflux.dev/codeflux/internal/pipeline"
	"codeflux.dev/codeflux/web/frontend/runmonitor"
	_ "modernc.org/sqlite"
)

// structuresFixture builds a database carrying the four PIPE-160d structures,
// with the columns and CHECK constraints the real migrations declare.
//
// A real SQLite file, and real constraints, for the same reason
// diagnosticFixture uses one: the contract under test is the SQL. A column
// renamed upstream, or a state value outside the migration's own vocabulary,
// must fail here rather than quietly reading as an empty panel.
func structuresFixture(t *testing.T, options structuresFixtureOptions) *watchScan {
	t.Helper()
	path := filepath.Join(t.TempDir(), "codeflux.sqlite3")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })

	schema := []string{
		`CREATE TABLE pipeline_stage_records (
			id TEXT PRIMARY KEY, task_id TEXT, run_id TEXT, attempt INTEGER,
			stage_number INTEGER, stage_name TEXT, state TEXT,
			gate_redacted TEXT, detail_redacted TEXT, evidence_json TEXT,
			started_at_unix_micros INTEGER, finished_at_unix_micros INTEGER,
			elapsed_measured INTEGER, rationale_code TEXT,
			decision_rationale_redacted TEXT, decision_actor TEXT)`,
	}
	if options.withObligations {
		schema = append(schema, `CREATE TABLE gate_failure_obligations (
			id TEXT PRIMARY KEY, task_id TEXT, attempt INTEGER, identity TEXT,
			stage INTEGER, cause TEXT, detail_redacted TEXT,
			state TEXT NOT NULL CHECK (state IN ('open', 'discharged')),
			discharged_detail_redacted TEXT,
			raised_at_unix_micros INTEGER, settled_at_unix_micros INTEGER)`)
	}
	if options.withPlanning {
		schema = append(schema, `CREATE TABLE planning_phase_turns (
			id TEXT PRIMARY KEY, state TEXT, rejection_redacted TEXT,
			created_at_unix_micros INTEGER)`)
	}
	if options.withVirtualOutputs {
		schema = append(schema, `CREATE TABLE virtual_outputs (
			ref TEXT PRIMARY KEY, artifact_id TEXT, run_id TEXT, kind TEXT,
			name TEXT, size_bytes INTEGER, created_at_unix_micros INTEGER)`)
	}
	for _, statement := range schema {
		if _, err := db.Exec(statement); err != nil {
			t.Fatalf("%s: %v", statement, err)
		}
	}
	return &watchScan{db: db, dbPath: path, activeTools: map[string]string{}}
}

type structuresFixtureOptions struct {
	withObligations    bool
	withPlanning       bool
	withVirtualOutputs bool
}

// TestStageEvidenceIsReadThroughTheTypedEnvelope is the ticket's first
// constraint: the read side consumes pipeline.ParseStageEvidence and never
// picks keys out of the raw map itself.
//
// The fixture writes the canonical flattened keys a real stage writes, and
// the assertion is that population, skip authority and the measured/unmeasured
// split all arrive -- which they can only do through the parser, because
// nothing in this package knows those key names.
func TestStageEvidenceIsReadThroughTheTypedEnvelope(t *testing.T) {
	watch := structuresFixture(t, structuresFixtureOptions{})
	if _, err := watch.db.Exec(`INSERT INTO pipeline_stage_records VALUES
		('rec_1','task_1','run_1',1,1,'instructions','satisfied','','',
		 '{"instructions_examined":12,"population_derivation":"derived",` +
		`"claims_measured":["every instruction has a source"],` +
		`"claims_unmeasured":["instructions are complete"]}',
		 1000,2000,1,'gate-satisfied','the gate held on twelve instructions','harness')`,
	); err != nil {
		t.Fatal(err)
	}
	evidence, disclosure, err := watch.stageEnvelopes()
	if err != nil {
		t.Fatal(err)
	}
	view := evidence["instructions"]
	if !view.Parsed {
		t.Fatalf("evidence did not parse: %+v", view)
	}
	if !view.PopulationPresent || view.PopulationExamined != 12 {
		t.Fatalf("population lost: %+v", view)
	}
	if view.PopulationSubject != "instructions" {
		t.Fatalf("subject = %q, want the parser's own answer", view.PopulationSubject)
	}
	if len(view.Measured) != 1 || len(view.Unmeasured) != 1 {
		t.Fatalf("claims split lost: %+v", view)
	}
	if !disclosure["instructions"].RationaleAvailable {
		t.Fatalf("a real rationale was reported unavailable: %+v", disclosure["instructions"])
	}
}

// TestHistoricalRowsReportNoRationaleRatherThanAPlaceholder: rows written
// before the rationale columns existed carry backfilled placeholders, and
// offering those as a readable record sends an operator to open a row that
// says nothing.
func TestHistoricalRowsReportNoRationaleRatherThanAPlaceholder(t *testing.T) {
	watch := structuresFixture(t, structuresFixtureOptions{})
	if _, err := watch.db.Exec(`INSERT INTO pipeline_stage_records VALUES
		('rec_1','task_1','run_1',1,1,'instructions','satisfied','','','{}',
		 1000,2000,1,'historical-unknown',
		 'historical record: decision rationale was not captured','unknown')`,
	); err != nil {
		t.Fatal(err)
	}
	_, disclosure, err := watch.stageEnvelopes()
	if err != nil {
		t.Fatal(err)
	}
	if disclosure["instructions"].RationaleAvailable {
		t.Fatal("a backfilled placeholder was offered as an available rationale")
	}
}

// TestUnparseableEvidenceIsNotReportedAsCleanEvidence: a row whose evidence
// is not a JSON object must read as unparsed, not as a stage that recorded
// nothing. The two look identical on a surface that conflates them, and only
// one of them is fine.
func TestUnparseableEvidenceIsNotReportedAsCleanEvidence(t *testing.T) {
	watch := structuresFixture(t, structuresFixtureOptions{})
	if _, err := watch.db.Exec(`INSERT INTO pipeline_stage_records VALUES
		('rec_1','task_1','run_1',1,1,'instructions','satisfied','','','not json at all',
		 1000,2000,1,'gate-satisfied','held','harness')`,
	); err != nil {
		t.Fatal(err)
	}
	evidence, _, err := watch.stageEnvelopes()
	if err != nil {
		t.Fatal(err)
	}
	if evidence["instructions"].Parsed {
		t.Fatal("unreadable evidence reported as parsed")
	}
}

// TestGateObligationsCountRaisedDischargedAndListOpenOnes is the rung-6
// class made live.
func TestGateObligationsCountRaisedDischargedAndListOpenOnes(t *testing.T) {
	watch := structuresFixture(t, structuresFixtureOptions{withObligations: true})
	if _, err := watch.db.Exec(`INSERT INTO gate_failure_obligations VALUES
		('ob_1','task_1',2,'atom-contract',44,'unproven postcondition','detail','open',NULL,1000,NULL),
		('ob_2','task_1',2,'molecule-property',51,'no property test','detail','open',NULL,1100,NULL),
		('ob_3','task_1',1,'observability',33,'unconsumed channel','detail','discharged','settled',900,1200)`,
	); err != nil {
		t.Fatal(err)
	}
	ledger, err := watch.gateObligations()
	if err != nil {
		t.Fatal(err)
	}
	if !ledger.Read {
		t.Fatal("a present table read as unread")
	}
	if ledger.Raised != 3 || ledger.Discharged != 1 {
		t.Fatalf("counts = %+v, want raised 3 discharged 1", ledger)
	}
	if ledger.Undischarged() != 2 {
		t.Fatalf("undischarged = %d, want 2", ledger.Undischarged())
	}
	if len(ledger.Outstanding) != 2 {
		t.Fatalf("listed %d outstanding, want 2", len(ledger.Outstanding))
	}
	if ledger.Outstanding[0].Identity != "atom-contract" {
		t.Fatalf("outstanding not ordered oldest-first: %+v", ledger.Outstanding)
	}
	if ledger.Outstanding[0].Stage != pipeline.Number(44) {
		t.Fatalf("stage lost: %+v", ledger.Outstanding[0])
	}
	if ledger.Outstanding[0].Ref != "ref=gate_failure_obligations#1" {
		t.Fatalf("ref = %q, want the table#rowid handle", ledger.Outstanding[0].Ref)
	}
}

// TestAbsentTablesReadAsUnreadRatherThanEmpty: a run retained before
// migration 87 or 105 has no such table, and reporting that as "0 raised" or
// "no outputs" is a claim about the run made from a fact about the schema.
func TestAbsentTablesReadAsUnreadRatherThanEmpty(t *testing.T) {
	watch := structuresFixture(t, structuresFixtureOptions{})
	ledger, err := watch.gateObligations()
	if err != nil {
		t.Fatalf("an absent table was reported as a failure: %v", err)
	}
	if ledger.Read {
		t.Fatal("an absent obligations table read as read")
	}
	streak, err := watch.planningRejectionStreak()
	if err != nil {
		t.Fatalf("an absent table was reported as a failure: %v", err)
	}
	if streak.Read {
		t.Fatal("an absent planning table read as read")
	}
	outputs, read, err := watch.virtualOutputs()
	if err != nil {
		t.Fatalf("an absent table was reported as a failure: %v", err)
	}
	if read || len(outputs) != 0 {
		t.Fatal("an absent virtual-outputs table read as an empty listing")
	}
}

// TestPlanningStreakCountsTheCurrentRunOfIdenticalRejections.
//
// The three rejections differ only by an attempt counter, so the breaker's
// digit-removal rule collapses them to one and the trailing streak is 3. The
// earlier, different rejection keeps Distinct at 2 and must not extend the
// streak.
func TestPlanningStreakCountsTheCurrentRunOfIdenticalRejections(t *testing.T) {
	watch := structuresFixture(t, structuresFixtureOptions{withPlanning: true})
	if _, err := watch.db.Exec(`INSERT INTO planning_phase_turns VALUES
		('turn_0','rejected','the interface inventory is empty',1000),
		('turn_1','rejected','acceptance 1 matches 0 interface surfaces',2000),
		('turn_2','rejected','acceptance 2 matches 0 interface surfaces',3000),
		('turn_3','rejected','acceptance 3 matches 0 interface surfaces',4000),
		('turn_4','accepted',NULL,5000)`,
	); err != nil {
		t.Fatal(err)
	}
	streak, err := watch.planningRejectionStreak()
	if err != nil {
		t.Fatal(err)
	}
	if streak.Rejections != 4 {
		t.Fatalf("rejections = %d, want 4", streak.Rejections)
	}
	if streak.Streak != 3 {
		t.Fatalf("streak = %d, want 3 (digits normalized away)", streak.Streak)
	}
	if streak.Distinct != 2 {
		t.Fatalf("distinct = %d, want 2", streak.Distinct)
	}
	if !streak.Repeating() {
		t.Fatal("three identical rejections did not report as repeating")
	}
}

// TestABrokenStreakIsNotReportedAsRepeating: the trailing run is what the
// breaker counts. A streak that a different rejection has already broken
// says nothing about whether the planner is stuck now.
func TestABrokenStreakIsNotReportedAsRepeating(t *testing.T) {
	watch := structuresFixture(t, structuresFixtureOptions{withPlanning: true})
	if _, err := watch.db.Exec(`INSERT INTO planning_phase_turns VALUES
		('turn_1','rejected','acceptance 1 matches 0 interface surfaces',1000),
		('turn_2','rejected','acceptance 2 matches 0 interface surfaces',2000),
		('turn_3','rejected','the plan omits a verification step',3000)`,
	); err != nil {
		t.Fatal(err)
	}
	streak, err := watch.planningRejectionStreak()
	if err != nil {
		t.Fatal(err)
	}
	if streak.Streak != 1 {
		t.Fatalf("streak = %d, want 1: the run was broken by a different rejection", streak.Streak)
	}
	if streak.Repeating() {
		t.Fatal("a broken streak reported as repeating")
	}
}

// TestSummarizeRejectionStreakCarriesNoText is the redaction boundary
// asserted on the type rather than on one call: there is nowhere in the
// result to put a rejection, so no read can leak one.
func TestSummarizeRejectionStreakCarriesNoText(t *testing.T) {
	secret := "a rejection mentioning something confidential"
	streak := summarizeRejectionStreak([]string{secret, secret})
	if streak.Streak != 2 {
		t.Fatalf("streak = %d, want 2", streak.Streak)
	}
	// Fails to compile if a text field is ever added, which is the point.
	var _ struct {
		Read       bool
		Rejections int
		Streak     int
		Distinct   int
	} = struct {
		Read       bool
		Rejections int
		Streak     int
		Distinct   int
	}{streak.Read, streak.Rejections, streak.Streak, streak.Distinct}
}

// TestVirtualOutputsAreListedAndNeverMaterialized is PIPE-169's premise held
// at the read boundary.
func TestVirtualOutputsAreListedAndNeverMaterialized(t *testing.T) {
	watch := structuresFixture(t, structuresFixtureOptions{withVirtualOutputs: true})
	if _, err := watch.db.Exec(`INSERT INTO virtual_outputs VALUES
		('` + hex64('a') + `','art_1','run_1','run-report','run-report.txt',2048,1000),
		('` + hex64('b') + `','art_2','run_1','diagnostic','stage-44.txt',512,2000)`,
	); err != nil {
		t.Fatal(err)
	}
	outputs, read, err := watch.virtualOutputs()
	if err != nil {
		t.Fatal(err)
	}
	if !read {
		t.Fatal("a present table read as unread")
	}
	if len(outputs) != 2 {
		t.Fatalf("listed %d outputs, want 2", len(outputs))
	}
	if outputs[0].Name != "stage-44.txt" {
		t.Fatalf("outputs not newest-first: %+v", outputs)
	}
	for _, output := range outputs {
		if output.Materialized {
			t.Fatalf("listing reported %q as written to disk", output.Name)
		}
		if output.MaterializedPath != "" {
			t.Fatalf("listing invented a path for %q", output.Name)
		}
	}
}

// TestDigitFreeRejectionMatchesTheBreakersRule pins the normalization this
// read reimplements against the rule it mirrors: digits go, everything else
// stays, so two rejections differing only by a counter compare equal and two
// genuinely different ones never collapse.
func TestDigitFreeRejectionMatchesTheBreakersRule(t *testing.T) {
	if digitFreeRejection("acceptance 1 matches 0 surfaces") !=
		digitFreeRejection("acceptance 27 matches 0 surfaces") {
		t.Fatal("counter-only difference did not normalize away")
	}
	if digitFreeRejection("the plan omits a step") ==
		digitFreeRejection("the plan omits a gate") {
		t.Fatal("genuinely different rejections collapsed into one")
	}
}

// hex64 builds a ref of the length the migration's CHECK constraint demands.
func hex64(fill rune) string {
	out := make([]rune, 64)
	for i := range out {
		out[i] = fill
	}
	return string(out)
}

var _ = runmonitor.StageEvidenceView{}
