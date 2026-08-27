package failurerationale

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"codeflux.dev/codeflux/internal/pipeline"

	_ "modernc.org/sqlite"
)

// TestPIPE170a_EveryFailureClassIsBacked is the discipline the campaign asked
// for, made mechanical: a class may not exist until something real produces
// it. Two of the ticket's sketched classes were dropped under this rule
// (population-mismatch, mechanism-not-attached); this is what stops them, or
// anything like them, from drifting back in.
func TestPIPE170a_EveryFailureClassIsBacked(t *testing.T) {
	backing := FailureClassBacking()
	if len(backing) == 0 {
		t.Fatal("the taxonomy is empty")
	}
	seen := map[FailureClass]bool{}
	for _, entry := range backing {
		if entry.Class == "" {
			t.Error("a backing entry names no class")
			continue
		}
		if seen[entry.Class] {
			t.Errorf("%s is backed twice; one class, one justification", entry.Class)
		}
		seen[entry.Class] = true
		if strings.TrimSpace(entry.Source) == "" {
			t.Errorf("%s names no source, so nothing says it can arise", entry.Class)
		}
		if strings.TrimSpace(entry.Instance) == "" {
			t.Errorf("%s names no observed instance, which makes it a hypothesis "+
				"rather than a member of a closed taxonomy", entry.Class)
		}
		if !entry.Class.Valid() {
			t.Errorf("%s is backed but not a member of the closed set", entry.Class)
		}
	}
	if FailureClass("invented-on-the-spot").Valid() {
		t.Error("Valid accepted a class that is not in the set, so the set is not closed")
	}
}

// TestPIPE170a_EveryClassificationRuleCitesItsEvidence holds the rule table to
// the same standard as the taxonomy: a phrase match is a claim about what runs
// actually say, and an uncited claim is a guess.
func TestPIPE170a_EveryClassificationRuleCitesItsEvidence(t *testing.T) {
	for _, rule := range ClassificationRules() {
		if strings.TrimSpace(rule.Contains) == "" {
			t.Error("a rule matches the empty string, which would classify everything")
		}
		if strings.ToLower(rule.Contains) != rule.Contains {
			t.Errorf("rule %q is not lowercase, so the case-insensitive match "+
				"will never fire", rule.Contains)
		}
		if !rule.Class.Valid() {
			t.Errorf("rule %q maps to %s, which is not in the closed taxonomy",
				rule.Contains, rule.Class)
		}
		if strings.TrimSpace(rule.Because) == "" {
			t.Errorf("rule %q cites no observation", rule.Contains)
		}
	}
}

// TestPIPE170a_TheSignatureCollapsesBookkeepingAndKeepsSignal pins both halves
// of the normalization: what it must merge, and what it must never merge.
func TestPIPE170a_TheSignatureCollapsesBookkeepingAndKeepsSignal(t *testing.T) {
	same := [][2]string{
		{
			"Attempt 3: the provider did not answer, so I am revising the files.",
			"Attempt 7: the provider did not answer, so I am revising the files.",
		},
		{
			"the tests caught 6 of 12 deliberate defects (50%; threshold 50%)",
			"the tests caught 11 of 12 deliberate defects (92%; threshold 50%)",
		},
		{
			`C:\Temp\run-1\cmd\generated\main.go is not covered`,
			"/var/folders/run-2/cmd/generated/main.go is not covered",
		},
	}
	for _, pair := range same {
		left, right := pipeline.NormalizeFailureSignature(pair[0]), pipeline.NormalizeFailureSignature(pair[1])
		if left != right {
			t.Errorf("these are the same failure and did not normalize alike:\n  %q\n  %q\n  -> %q\n  -> %q",
				pair[0], pair[1], left, right)
		}
	}
	different := [][2]string{
		{
			"2 of 8 synthesised case(s) are never tried",
			"1 decoding boundary(ies) were produced and no fuzz target was written",
		},
		{
			// Identifiers ARE the signal: two failures about different
			// symbols are different failures, and a normalization that
			// merged them would report a loop that is not happening.
			"evaluateOrder has no overflow classification",
			"renderInvoice has no overflow classification",
		},
	}
	for _, pair := range different {
		if pipeline.NormalizeFailureSignature(pair[0]) == pipeline.NormalizeFailureSignature(pair[1]) {
			t.Errorf("these are different failures and collapsed together:\n  %q\n  %q",
				pair[0], pair[1])
		}
	}
	if pipeline.NormalizeFailureSignature("") != "" {
		t.Error("the empty reason must normalize to the empty signature")
	}
	long := strings.Repeat("a", pipeline.FailureSignatureMaximumBytes*2)
	if got := len(pipeline.NormalizeFailureSignature(long)); got > pipeline.FailureSignatureMaximumBytes {
		t.Errorf("signature is unbounded: %d bytes", got)
	}
}

// TestPIPE170b_AlternationSeesWhatAStreakBreakerCannot is the PIPE-151br
// regression as a detection. The alternating pair is the exact shape that
// bought ten provider turns by never repeating consecutively.
func TestPIPE170b_AlternationSeesWhatAStreakBreakerCannot(t *testing.T) {
	var records []Record
	for round := 0; round < 4; round++ {
		records = append(records,
			fixtureRecord("unresolved-grace-transport", uint64(round)),
			fixtureRecord("unresolved-grace-value", uint64(round)),
		)
	}
	findings := findingsOfKind(Detect(records), PatternAlternation)
	if len(findings) != 1 {
		t.Fatalf("expected exactly one alternation, got %d", len(findings))
	}
	if got := len(findings[0].Signatures); got != 2 {
		t.Fatalf("expected a period-2 cycle, got period %d", got)
	}
	if findings[0].Count < MinimumCycleRepeats {
		t.Errorf("cycle reported %d repeats, below the %d threshold it passed",
			findings[0].Count, MinimumCycleRepeats)
	}

	// The negative half, and the one that matters: a run failing the same way
	// every time is identical recurrence, NOT alternation. Reporting both
	// would double-count one fact and inflate every loop tally taken over
	// these findings.
	var identical []Record
	for round := 0; round < 8; round++ {
		identical = append(identical, fixtureRecord("the same thing every time", uint64(round)))
	}
	if found := findingsOfKind(Detect(identical), PatternAlternation); len(found) != 0 {
		t.Errorf("a constant sequence was reported as alternation: %+v", found)
	}
	if found := findingsOfKind(Detect(identical), PatternIdenticalRecurrence); len(found) != 1 {
		t.Errorf("a constant sequence must be one identical recurrence, got %d", len(found))
	}
}

// TestPIPE170b_AlternationIsBounded proves the window is real. A detector that
// claims a bound and scans everything anyway has a bound in its comment only.
func TestPIPE170b_AlternationIsBounded(t *testing.T) {
	// A long, non-repeating prefix followed by nothing cyclical must not be
	// scanned into a finding, and must not cost more than the window.
	var records []Record
	for index := 0; index < CycleDetectionWindow*4; index++ {
		records = append(records, fixtureRecord(distinctSignature(index), uint64(index)))
	}
	if found := findingsOfKind(Detect(records), PatternAlternation); len(found) != 0 {
		t.Errorf("a non-repeating sequence produced an alternation: %+v", found)
	}
	// A cycle that exists ONLY outside the window must not be found, which is
	// what makes the bound observable rather than decorative.
	var stale []Record
	stale = append(stale,
		fixtureRecord("A", 0), fixtureRecord("B", 0),
		fixtureRecord("A", 0), fixtureRecord("B", 0),
		fixtureRecord("A", 0), fixtureRecord("B", 0))
	for index := 0; index < CycleDetectionWindow; index++ {
		stale = append(stale, fixtureRecord(distinctSignature(index), uint64(index)))
	}
	if found := findingsOfKind(Detect(stale), PatternAlternation); len(found) != 0 {
		t.Errorf("a cycle older than the window was still reported: %+v", found)
	}
}

// TestPIPE170b_CategoryChurnNamesTheAUDIT020Shape uses the catalogued
// signature as the fixture, per the ticket: a run that keeps failing the same
// KIND of check across many attempts without converging.
func TestPIPE170b_CategoryChurnNamesTheAUDIT020Shape(t *testing.T) {
	var records []Record
	for attempt := uint64(1); attempt <= 15; attempt++ {
		records = append(records, New(SubjectStage,
			Reference("pipeline_stage_records", int64(attempt)),
			"failure-handling", "gate-failed",
			"1 mechanically proven failure-handling defect(s) remain; "+
				"no fuzz target was written for the decoding boundary",
			attempt, time.Time{}))
	}
	findings := findingsOfKind(Detect(records), PatternCategoryChurn)
	if len(findings) != 1 {
		t.Fatalf("expected one churn finding, got %d: %+v", len(findings), findings)
	}
	if findings[0].Count != 15 {
		t.Errorf("churn spanned %d attempts, expected 15", findings[0].Count)
	}
	if findings[0].FirstAttempt != 1 || findings[0].LastAttempt != 15 {
		t.Errorf("churn span is %d..%d, expected 1..15",
			findings[0].FirstAttempt, findings[0].LastAttempt)
	}

	// A run that fails a few times and moves on is not churn. Without this,
	// the detection would fire on every ordinary run and mean nothing.
	var brief []Record
	for attempt := uint64(1); attempt <= 3; attempt++ {
		brief = append(brief, New(SubjectStage, "ref=x#1", "coverage", "gate-failed",
			"changed line(s) are never executed by any test", attempt, time.Time{}))
	}
	if found := findingsOfKind(Detect(brief), PatternCategoryChurn); len(found) != 0 {
		t.Errorf("three attempts were reported as churn: %+v", found)
	}
}

// TestPIPE170b_TheDetectorFindsRung6sRealLoops is the acceptance the ticket
// states outright: if it cannot find rung 6's loops, it does not work.
//
// Read-only, at the driver level, against the retained database. It skips
// rather than fails when the artifact is absent, because a retained run is
// evidence a checkout may not carry -- but it never passes vacuously: reaching
// the end without the database means a skip, and the assertions below are the
// only way to pass.
func TestPIPE170b_TheDetectorFindsRung6sRealLoops(t *testing.T) {
	path := rung6DatabasePath(t)
	if path == "" {
		t.Skip("rung 6's retained database is not in this checkout; " +
			"the detector's behaviour on it is proven by the fixtures above")
	}
	database, err := sql.Open("sqlite", "file:"+filepath.ToSlash(path)+"?mode=ro")
	if err != nil {
		t.Fatalf("open rung 6 read-only: %v", err)
	}
	defer func() { _ = database.Close() }()

	derivation, err := DeriveFromDatabase(context.Background(), database)
	if err != nil {
		t.Fatalf("derive: %v", err)
	}
	if len(derivation.Records) == 0 {
		t.Fatal("rung 6 produced no rationale records, which cannot be right " +
			"for a run that failed 30 stages")
	}
	t.Logf("derived %d rationale records; notes: %v",
		len(derivation.Records), derivation.Notes)

	// 1. THE EIGHT IDENTICAL PLANNING REJECTIONS. All eight rows are
	//    byte-identical 455-byte interface refusals, so a recurrence of at
	//    least eight must be reported for a planning judge.
	findings := Detect(derivation.Records)
	var planning *Finding
	for index := range findings {
		found := &findings[index]
		if found.Kind == PatternIdenticalRecurrence &&
			strings.HasPrefix(found.Judge, "planning-") && found.Count >= 8 {
			planning = found
			break
		}
	}
	if planning == nil {
		t.Fatalf("the eight identical planning rejections were not reported; findings: %+v",
			summarise(findings))
	}
	if planning.Class != ClassValidatorRefusedShape {
		t.Errorf("the planning recurrence classified as %s, expected %s",
			planning.Class, ClassValidatorRefusedShape)
	}
	t.Logf("identical recurrence: judge=%s count=%d class=%s refs=%v",
		planning.Judge, planning.Count, planning.Class, planning.Refs)

	// 2. CHURN. Rung 6 ran to attempt 213 with obligations open from 29
	//    onward; at least one class must dominate.
	churn := findingsOfKind(findings, PatternCategoryChurn)
	if len(churn) == 0 {
		t.Errorf("no category churn found in a run that reached attempt 213")
	}
	for _, found := range churn {
		t.Logf("category churn: class=%s attempts=%d span=%d..%d",
			found.Class, found.Count, found.FirstAttempt, found.LastAttempt)
	}

	// 3. Every record carries a reachable row handle. A finding a reader
	//    cannot follow back to the row is an assertion, not evidence.
	for _, record := range derivation.Records {
		if !strings.HasPrefix(record.SubjectRef, "ref=") {
			t.Fatalf("record has no row handle: %+v", record)
			break
		}
	}
	for _, silence := range derivation.Silence {
		t.Logf("silence-after-cap: stage=%s category=%s pattern=%s "+
			"lastAsk=%d silentFailures=%d span=%d..%d",
			silence.Judge, silence.Category, silence.Pattern,
			silence.LastAskAttempt, silence.SilentFailures,
			silence.FirstSilent, silence.LastSilent)
	}
}

// rung6DatabasePath locates the retained rung-6 database, or reports absence.
func rung6DatabasePath(t *testing.T) string {
	t.Helper()
	root, err := os.Getwd()
	if err != nil {
		return ""
	}
	for depth := 0; depth < 6; depth++ {
		candidates, _ := filepath.Glob(filepath.Join(root,
			".artifacts", "ladder", "*isolated-rung-6-*", "codeflux.sqlite3"))
		if len(candidates) > 0 {
			return candidates[0]
		}
		parent := filepath.Dir(root)
		if parent == root {
			break
		}
		root = parent
	}
	return ""
}

// distinctSignature builds signatures that stay distinct AFTER normalization.
//
// Written the long way deliberately: the obvious fixture, "unique-"+index,
// distinguishes its entries with DIGITS, and digits are exactly what the
// signature removes. That fixture produced a real period-7 cycle and this test
// caught the detector finding it -- correctly. Uniqueness in a signature
// fixture has to survive the normalization the fixture is testing around.
func distinctSignature(index int) string {
	return "sig-" + strings.Repeat("a", index+1)
}

func fixtureRecord(reason string, attempt uint64) Record {
	return New(SubjectStage, "ref=fixture#1", "fixture-gate", "gate-failed",
		reason, attempt, time.Time{})
}

func findingsOfKind(findings []Finding, kind PatternKind) []Finding {
	var out []Finding
	for _, found := range findings {
		if found.Kind == kind {
			out = append(out, found)
		}
	}
	return out
}

func summarise(findings []Finding) []string {
	out := make([]string, 0, len(findings))
	for _, found := range findings {
		out = append(out, string(found.Kind)+"/"+found.Judge+"/"+
			string(found.Class)+"/"+itoaTest(found.Count))
	}
	return out
}

func itoaTest(value int) string {
	if value == 0 {
		return "0"
	}
	digits := ""
	for value > 0 {
		digits = string(rune('0'+value%10)) + digits
		value /= 10
	}
	return digits
}

// TestPIPE170b_SilenceAfterCapFiresWhenTheAskGoesQuiet proves the K7
// detection by making it fire.
//
// IT NEEDS A FIXTURE BECAUSE RUNG 6 DOES NOT CONTAIN THE SHAPE. Measured on
// the retained database: every one of its eight failing stages has
// MAX(attempt) equal in pipeline_stage_records and gate_failure_obligations,
// so an obligation was raised on every failing attempt and nothing ever went
// quiet. That is a real negative result, not a broken join -- but a detection
// that has only ever stayed silent is unproven, so the firing case is built
// here.
func TestPIPE170b_SilenceAfterCapFiresWhenTheAskGoesQuiet(t *testing.T) {
	database := newSilenceFixture(t)
	silences, err := deriveAskSilence(context.Background(), database)
	if err != nil {
		t.Fatalf("derive ask silence: %v", err)
	}
	if len(silences) != 1 {
		t.Fatalf("expected one silence, got %d: %+v", len(silences), silences)
	}
	silence := silences[0]
	if silence.Category != "mutation" {
		t.Errorf("category = %q, want mutation", silence.Category)
	}
	// The load-bearing half. Lane B's K7 cross-check established that
	// mutation is a DEBT-cap: past its round cap the ask and the debt both
	// vanish while the hard gate keeps failing. A reader who sees this
	// finding needs to know it is the defect shape rather than a legal
	// teaching-cap falling silent.
	if silence.Pattern != "debt-cap" {
		t.Errorf("pattern = %q, want debt-cap: mutation going quiet in front "+
			"of a still-failing hard gate is the K7 defect, not a legal stop",
			silence.Pattern)
	}
	if silence.LastAskAttempt != 4 {
		t.Errorf("last ask attempt = %d, want 4", silence.LastAskAttempt)
	}
	if silence.SilentFailures != 3 {
		t.Errorf("silent failures = %d, want 3 (attempts 5, 6 and 7)", silence.SilentFailures)
	}
	if silence.FirstSilent != 5 || silence.LastSilent != 7 {
		t.Errorf("silent span = %d..%d, want 5..7", silence.FirstSilent, silence.LastSilent)
	}

	// A stage outside the five ask families has no cap to have gone quiet
	// past, so its silence must not be reported as the K7 shape.
	for _, found := range silences {
		if found.Judge == "deliver" {
			t.Error("a stage with no ask family was reported as silence-after-cap")
		}
	}
}

// newSilenceFixture builds the smallest database the detection can read: a
// stage that keeps failing after its ask stopped, and two controls.
func newSilenceFixture(t *testing.T) *sql.DB {
	t.Helper()
	database, err := sql.Open("sqlite", "file:silence?mode=memory&cache=shared")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = database.Close() })
	schema := []string{
		`CREATE TABLE pipeline_stage_records (
			attempt INTEGER, stage_number INTEGER, stage_name TEXT,
			state TEXT, detail_redacted TEXT, rationale_code TEXT,
			finished_at_unix_micros INTEGER)`,
		`CREATE TABLE gate_failure_obligations (
			attempt INTEGER, stage INTEGER, cause TEXT,
			detail_redacted TEXT, state TEXT, raised_at_unix_micros INTEGER)`,
	}
	for _, statement := range schema {
		if _, err := database.Exec(statement); err != nil {
			t.Fatal(err)
		}
	}
	// The defect: atom-mutation fails through attempt 7, asked only to 4.
	for attempt := 1; attempt <= 7; attempt++ {
		if _, err := database.Exec(
			`INSERT INTO pipeline_stage_records VALUES (?,13,'atom-mutation','failed',
				'the tests caught 6 of 12 deliberate defects','gate-failed',0)`,
			attempt); err != nil {
			t.Fatal(err)
		}
	}
	for attempt := 1; attempt <= 4; attempt++ {
		if _, err := database.Exec(
			`INSERT INTO gate_failure_obligations VALUES (?,13,'stage-13-gate',
				'2 behaviorally distinct candidates remain','open',0)`,
			attempt); err != nil {
			t.Fatal(err)
		}
	}
	// Control one: a stage whose ask never stopped.
	for attempt := 1; attempt <= 3; attempt++ {
		if _, err := database.Exec(
			`INSERT INTO pipeline_stage_records VALUES (?,25,'path-coverage','failed','x','gate-failed',0)`,
			attempt); err != nil {
			t.Fatal(err)
		}
		if _, err := database.Exec(
			`INSERT INTO gate_failure_obligations VALUES (?,25,'stage-25-gate','x','open',0)`,
			attempt); err != nil {
			t.Fatal(err)
		}
	}
	// Control two: a stage outside every ask family, silent by nature.
	if _, err := database.Exec(
		`INSERT INTO pipeline_stage_records VALUES (9,37,'deliver','failed','x','gate-failed',0)`); err != nil {
		t.Fatal(err)
	}
	if _, err := database.Exec(
		`INSERT INTO gate_failure_obligations VALUES (1,37,'stage-37-gate','x','open',0)`); err != nil {
		t.Fatal(err)
	}
	return database
}

// TestPIPE170a_TheRationaleAttributesObeyTheSharedVocabulary runs this
// package's attribute names through the SAME gate the 166a stage schema
// passes, rather than inventing a second convention beside it. An attribute
// that is greppable in stage-log.jsonl only if you already know its shape is
// not part of a vocabulary.
func TestPIPE170a_TheRationaleAttributesObeyTheSharedVocabulary(t *testing.T) {
	names := RationaleAttributeNames()
	if len(names) == 0 {
		t.Fatal("no rationale attributes are declared")
	}
	if violations := pipeline.CheckAttributeVocabulary(names); len(violations) != 0 {
		t.Errorf("rationale attributes violate the shared vocabulary: %+v", violations)
	}
	if !sort.StringsAreSorted(names) {
		t.Error("RationaleAttributeNames is not sorted, so a reader cannot diff two versions of it")
	}
	// The names must also not collide with the stage schema's, since both
	// share one stream and one reader.
	stage := map[string]bool{}
	for _, name := range pipeline.StageLogAttributeNames() {
		stage[name] = true
	}
	for _, name := range names {
		if stage[name] {
			t.Errorf("%s is declared by both the stage schema and this one", name)
		}
	}
}

// TestPIPE170a_EmissionOmitsAbsentFactsAndSurvivesABadSink pins the two
// operational properties the 166a logger established and this one inherits.
func TestPIPE170a_EmissionOmitsAbsentFactsAndSurvivesABadSink(t *testing.T) {
	var sink strings.Builder
	emitter := NewEmitterTo(&sink)
	emitter.EmitRationale("", "", Record{
		SubjectKind:  SubjectStage,
		SubjectRef:   "ref=pipeline_stage_records#7",
		FailureClass: ClassVerificationInsufficient,
		Signature:    "sig",
	})
	line := sink.String()
	if !strings.Contains(line, MessageRationale) {
		t.Fatalf("the record did not carry its message: %s", line)
	}
	// Absent facts must be absent, not blank.
	for _, absent := range []string{pipeline.AttrRunID, pipeline.AttrTaskID, AttrJudge, AttrVerdict, AttrReason} {
		if strings.Contains(line, absent) {
			t.Errorf("%s was emitted for a record that does not carry it: %s", absent, line)
		}
	}
	if !strings.Contains(line, AttrFailureClass) {
		t.Errorf("the failure class is not optional and was omitted: %s", line)
	}

	// A nil emitter is usable, and a panicking sink is counted rather than
	// escaping into the run being observed.
	var nilEmitter *Emitter
	nilEmitter.EmitRationale("r", "t", Record{})
	nilEmitter.EmitPattern("r", "t", Finding{})
	if nilEmitter.Dropped() != 0 {
		t.Error("a nil emitter counted a drop")
	}
	exploding := NewEmitterTo(panickingWriter{})
	exploding.EmitPattern("r", "t", Finding{Kind: PatternAlternation, Count: 3})
	if exploding.Dropped() != 1 {
		t.Errorf("a panicking sink was not counted as one drop: %d", exploding.Dropped())
	}
}

type panickingWriter struct{}

func (panickingWriter) Write([]byte) (int, error) { panic("sink failed") }
