package main

// PIPE-171 lane V4: adversarial testing of the PIPE-168a decision-tree read
// path against hostile durable rows.
//
// The decision tree renders strings that Codeflux itself did not author.
// stage_name, detail_redacted, rationale_code, cause, normalized_failure,
// routing_rationale_redacted, rejection_redacted and a planning turn's subject
// all originate in model or tool output, which AGENTS.md classifies as
// untrusted data. The report is a text file an operator reads with `cat`, so
// "untrusted" here has a concrete meaning: a stored string must not be able to
// move the operator's cursor, repaint their screen, or make the file stop
// being valid UTF-8.
//
// These tests fix the sanitization rule rather than merely observing it,
// because the alternative -- deciding it case by case the next time a run
// stores something strange -- is how the rule drifts.

import (
	"context"
	"database/sql"
	"fmt"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"
	"unicode"
	"unicode/utf8"

	"codeflux.dev/codeflux/internal/buildinfo"
	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/storage"
)

const (
	hostileTask = "tsk_019fe947-6420-7888-93b5-058d8e0a1777"
	hostileRun  = "run_019fe947-6420-7999-93b5-058d8e0a1778"
	hostileBase = int64(1787000000000000)
)

// newHostileDatabase builds a migrated database holding only the scaffolding
// every decision row needs, then applies the caller's statements.
//
// It writes through a foreign-keys-off connection for the same reason the
// PIPE-168a fixture does: the subject is a read-only projection, and standing
// up projects, budgets and approvals to reach five tables would test the write
// path instead. Every CHECK constraint on the rows themselves still applies.
func newHostileDatabase(t *testing.T, apply func(*sql.DB)) string {
	t.Helper()
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "codeflux.sqlite3")
	database, err := storage.Open(ctx, storage.OpenOptions{Path: path})
	if err != nil {
		t.Fatalf("open hostile database: %v", err)
	}
	if _, err := database.Migrate(ctx, storage.MigrationOptions{
		ApplicationVersion: buildinfo.Current().Version,
		BackupDirectory:    filepath.Join(filepath.Dir(path), "backups"),
	}); err != nil {
		t.Fatalf("migrate hostile database: %v", err)
	}
	if err := database.Close(ctx); err != nil {
		t.Fatalf("close hostile database: %v", err)
	}
	if apply == nil {
		return path
	}
	writer, err := sql.Open("sqlite", "file:"+path+"?_pragma=foreign_keys(0)")
	if err != nil {
		t.Fatalf("open hostile writer: %v", err)
	}
	defer func() { _ = writer.Close() }()
	apply(writer)
	return path
}

// seedHostileScaffolding inserts the thread, task, run, episode and planning
// graph that the decision rows hang from.
func seedHostileScaffolding(t *testing.T, writer *sql.DB) {
	t.Helper()
	seedRow(t, writer, `INSERT INTO threads
		(id, project_id, repository_id, title,
		 created_at_unix_micros, updated_at_unix_micros)
	 VALUES ('thr_hostile', 'prj_hostile', 'rep_hostile', 'hostile', ?, ?)`,
		hostileBase, hostileBase)
	seedRow(t, writer, `INSERT INTO tasks
		(id, thread_id, repository_id, state, policy_preset, reasoning_effort,
		 risk_level, required_assurance, idempotency_key,
		 created_at_unix_micros, updated_at_unix_micros)
	 VALUES (?, 'thr_hostile', 'rep_hostile', 'awaiting-review', 'balanced',
		 'standard', 'routine', 'runtime-only', 'idem-hostile-task', ?, ?)`,
		hostileTask, hostileBase, hostileBase)
	seedRow(t, writer, `INSERT INTO runs
		(id, task_id, state, attempt, task_revision, idempotency_key,
		 created_at_unix_micros, updated_at_unix_micros)
	 VALUES (?, ?, 'validating', 1, 1, 'idem-hostile-run', ?, ?)`,
		hostileRun, hostileTask, hostileBase, hostileBase)
	seedRow(t, writer, `INSERT INTO episodes
		(id, project_id, repository_id, task_id, attempt,
		 fingerprint_schema_version, fingerprint_hash, starting_revision,
		 status, idempotency_key, started_at_unix_micros)
	 VALUES ('epi_hostile', 'prj_hostile', 'rep_hostile', ?, 1, 1,
		 '0000000000000000000000000000000000000000000000000000000000000000',
		 'rev-start', 'open', 'idem-hostile-episode', ?)`,
		hostileTask, hostileBase)
	seedRow(t, writer, `INSERT INTO planning_graphs
		(id, task_id, run_id, schema_version, repository_revision,
		 requirement_revision, max_phase_nodes, current_revision, state,
		 created_at_unix_micros, updated_at_unix_micros)
	 VALUES ('graph_hostile', ?, ?, 1, 'rev-start', 1, 16, 1, 'planning', ?, ?)`,
		hostileTask, hostileRun, hostileBase, hostileBase+1)
}

// insertHostileStage writes one stage row with caller-chosen text and clock.
func insertHostileStage(
	t *testing.T, writer *sql.DB,
	attempt, number int, name, state, detail, evidence string,
	startedMicros, finishedMicros int64, measured int,
) {
	t.Helper()
	seedRow(t, writer, `INSERT INTO pipeline_stage_records
		(id, task_id, run_id, attempt, stage_number, stage_name, state,
		 gate_redacted, detail_redacted, evidence_json,
		 started_at_unix_micros, finished_at_unix_micros, elapsed_measured,
		 candidate_model)
	 VALUES (?, ?, ?, ?, ?, ?, ?, 'gate', ?, ?, ?, ?, ?, 'gpt-5.6-terra:low')`,
		fmt.Sprintf("stage:%d:%d", attempt, number), hostileTask, hostileRun,
		attempt, number, name, state, detail, evidence,
		startedMicros, finishedMicros, measured)
}

func seedRow(t *testing.T, writer *sql.DB, statement string, arguments ...any) {
	t.Helper()
	if _, err := writer.ExecContext(
		context.Background(), statement, arguments...); err != nil {
		t.Fatalf("seed hostile row: %v\n%s", err, statement)
	}
}

func loadHostileStream(t *testing.T, path string) decisionStream {
	t.Helper()
	stream, err := loadDecisionStream(
		context.Background(), path, hostileTask, hostileRun)
	if err != nil {
		t.Fatalf("derive decisions: %v", err)
	}
	return stream
}

// renderHostileTree renders the decision tree and the ledger summary through
// the production writers.
//
// It deliberately does not re-implement the rendering loop. A helper that
// formats its own lines tests the helper, and the first version of this one
// did exactly that -- it built its own "still open:" line and so reported the
// ledger summary clean while the real one was still emitting raw escapes.
func renderHostileTree(t *testing.T, path string) string {
	t.Helper()
	taskID, err := domain.ParseTaskID(hostileTask)
	if err != nil {
		t.Fatal(err)
	}
	data := runReportData{
		DatabasePath: path,
		Task:         runReportTask{ID: taskID, State: "awaiting-review"},
		Run:          runReportRun{ID: hostileRun, State: "validating"},
		Decisions:    loadHostileStream(t, path),
	}
	var rendered strings.Builder
	if err := writeDecisionTree(&rendered, data); err != nil {
		t.Fatalf("render decision tree: %v", err)
	}
	if err := writeFinalLedgerSummary(&rendered, data); err != nil {
		t.Fatalf("render ledger summary: %v", err)
	}
	return rendered.String()
}

// controlCharacters reports every control rune in the text, excluding the
// newline that separates one decision from the next.
func controlCharacters(text string) []rune {
	var found []rune
	for _, character := range text {
		if character == '\n' {
			continue
		}
		if unicode.IsControl(character) {
			found = append(found, character)
		}
	}
	return found
}

// A run stores what a model and its tools said. A stage name carrying
// "\x1b[2J" would clear the operator's screen when the report is read, and a
// bell character would ring their terminal -- from a file, days later, with no
// process involved. The report must render the fact that such a string was
// stored without re-executing it.
func TestPIPE171V4_StoredTerminalEscapesCannotCorruptTheReport(t *testing.T) {
	const escape = "\x1b[2J\x1b[1;31m"
	path := newHostileDatabase(t, func(writer *sql.DB) {
		seedHostileScaffolding(t, writer)
		insertHostileStage(t, writer, 1, 12,
			"atom-fuzz"+escape+"HIJACKED", "failed",
			"the gate did not hold"+escape+"\x07\x00 and then some",
			"{}", hostileBase, hostileBase+1_000_000, 1)
		seedRow(t, writer, `INSERT INTO episode_attempt_transitions
			(id, episode_id, attempt, ordinal, gate, normalized_failure, rung,
			 outcome, idempotency_key, recorded_at_unix_micros,
			 routing_rationale_redacted, routing_actor, next_rung)
		 VALUES ('trans:1:0', 'epi_hostile', 1, 0, ?, ?, 'gpt-5.6-luna:low',
			 'escalated', 'idem-t-1-0', ?, ?, ?, 'gpt-5.6-terra:low')`,
			"atom-fuzz"+escape, "failure"+escape, hostileBase+2_000_000,
			"rationale"+escape, "mechanical")
		seedRow(t, writer, `INSERT INTO gate_failure_obligations
			(id, task_id, attempt, identity, stage, cause, detail_redacted,
			 state, raised_at_unix_micros, settled_at_unix_micros)
		 VALUES ('gfo:open:0001', ?, 1, 'identity-1', 12, ?, ?, 'open', ?, NULL)`,
			hostileTask, "stage-12-gate"+escape, "detail"+escape,
			hostileBase+1_500_000)
	})

	rendered := renderHostileTree(t, path)
	if found := controlCharacters(rendered); len(found) != 0 {
		t.Errorf("the rendered tree carries %d control characters (%q); a stored "+
			"escape sequence reaches the operator's terminal intact:\n%s",
			len(found), found, rendered)
	}
	// Neutralising the escape must not delete the surrounding evidence: an
	// operator still has to see which stage stored it.
	if !strings.Contains(rendered, "atom-fuzz") {
		t.Errorf("sanitising the escape also removed the stage name:\n%s", rendered)
	}
	if !strings.Contains(rendered, "HIJACKED") {
		t.Errorf("sanitising the escape discarded text that followed it:\n%s", rendered)
	}
}

// A detail is bounded because the ref on the same line recovers all of it.
// Bounding it by bytes cuts multi-byte runes in half, and the report stops
// being a valid UTF-8 document -- which breaks every tool that reads it,
// including the terminal that was supposed to display it.
func TestPIPE171V4_ATruncatedDetailStaysValidUTF8(t *testing.T) {
	for _, probe := range []struct {
		name   string
		detail string
	}{
		{"two-byte runes on an odd boundary", "x" + strings.Repeat("é", 200)},
		{"three-byte runes on an odd boundary", "xx" + strings.Repeat("あ", 200)},
		{"four-byte runes", strings.Repeat("𝄞", 200)},
	} {
		t.Run(probe.name, func(t *testing.T) {
			condensed := condenseReportDetail(probe.detail)
			if !utf8.ValidString(condensed) {
				t.Errorf("truncation produced invalid UTF-8: %q", condensed)
			}
			if !strings.HasSuffix(condensed, "...") {
				t.Errorf("a truncated detail does not say it was truncated: %q",
					condensed)
			}
		})
	}
}

// The subject column exists so the outcome column can be scanned vertically.
// Padding it by byte count aligns nothing the moment a stage name is not
// ASCII: two subjects of the same visible width get different padding.
func TestPIPE171V4_TheSubjectColumnAlignsByRunesNotBytes(t *testing.T) {
	ascii := renderDecisionLine(decisionEvent{
		Kind: decisionStage, Depth: 1, Subject: "stage 12 abcdefgh",
		Outcome: "FAILED",
	})
	unicodeSubject := renderDecisionLine(decisionEvent{
		Kind: decisionStage, Depth: 1, Subject: "stage 12 ébcdefgh",
		Outcome: "FAILED",
	})
	asciiColumn := strings.Index(ascii, "FAILED")
	unicodeColumn := len([]rune(unicodeSubject[:strings.Index(unicodeSubject, "FAILED")]))
	if asciiColumn != unicodeColumn {
		t.Errorf("the outcome column lands at %d for an ASCII subject and %d "+
			"for a same-width unicode one:\n%s\n%s",
			asciiColumn, unicodeColumn, ascii, unicodeSubject)
	}
}

// The row limit exists so a corrupt database cannot turn a report into an
// unbounded read. Its own documentation promises that a read which reaches it
// is reported rather than silently clipped, because a reader who cannot tell a
// complete stream from a clipped one cannot use it as evidence. That promise
// has to be kept by code, not by a comment.
func TestPIPE171V4_AClippedReadIsReportedNotSilentlyDropped(t *testing.T) {
	previous := decisionRowLimit
	decisionRowLimit = 3
	t.Cleanup(func() { decisionRowLimit = previous })

	path := newHostileDatabase(t, func(writer *sql.DB) {
		seedHostileScaffolding(t, writer)
		for number := 1; number <= 12; number++ {
			insertHostileStage(t, writer, 1, number,
				fmt.Sprintf("stage-%02d", number), "failed", "did not hold", "{}",
				hostileBase, hostileBase+1_000_000, 1)
		}
	})

	stream := loadHostileStream(t, path)
	clipped := false
	for _, note := range stream.Notes {
		if strings.Contains(note, "row limit") || strings.Contains(note, "clipped") {
			clipped = true
		}
	}
	if !clipped {
		t.Errorf("a read that hit the row limit produced no note; the stream "+
			"claims to be complete when it is not. notes=%q", stream.Notes)
	}
}

// A migrated database with no runs in it is the state every fresh installation
// is in. Deriving nothing from it is correct; failing, or printing a tree that
// implies decisions were made, is not.
func TestPIPE171V4_AnEmptyMigratedDatabaseIsReportedAsEmptyNotAsFailure(t *testing.T) {
	path := newHostileDatabase(t, nil)
	stream, err := loadDecisionStream(context.Background(), path, hostileTask, "")
	if err != nil {
		t.Fatalf("an empty migrated database failed to derive: %v", err)
	}
	if len(stream.Events) != 0 {
		t.Errorf("an empty database derived %d decisions", len(stream.Events))
	}
	if stream.Totals.Attempts != 0 {
		t.Errorf("an empty database reported %d attempts", stream.Totals.Attempts)
	}
}

// Evidence JSON is the payload the tree deliberately does not read -- it is
// what --full is for. The schema already refuses a malformed or empty evidence
// column (migrations/000030_pipeline_stage_ledger.sql:45,
// CHECK (json_valid(evidence_json))), so the reachable hostile case is a
// well-formed but enormous one. It must change nothing about the tree.
func TestPIPE171V4_LargeEvidenceJSONDoesNotReachTheTree(t *testing.T) {
	huge := `{"payload":"` + strings.Repeat("A", 2*1024*1024) + `"}`
	path := newHostileDatabase(t, func(writer *sql.DB) {
		seedHostileScaffolding(t, writer)
		insertHostileStage(t, writer, 1, 12, "atom-fuzz", "failed", "did not hold",
			"{}", hostileBase, hostileBase+1_000_000, 1)
		insertHostileStage(t, writer, 1, 14, "atom-recall", "failed", "did not hold",
			huge, hostileBase, hostileBase+1_000_000, 1)
	})

	rendered := renderHostileTree(t, path)
	if !strings.Contains(rendered, "stage 12 atom-fuzz") ||
		!strings.Contains(rendered, "stage 14 atom-recall") {
		t.Errorf("a huge evidence column suppressed its stage:\n%s", rendered)
	}
	if strings.Contains(rendered, strings.Repeat("A", 200)) {
		t.Errorf("evidence JSON leaked into the decision tree:\n%s", rendered)
	}
}

// The tree is evidence, so two derivations of one unchanged database have to
// agree byte for byte. Four reads feed maps here, and a map iterated without
// being sorted is the standard way this property is lost.
func TestPIPE171V4_TheSameDatabaseDerivesTheSameTreeEveryTime(t *testing.T) {
	path := newHostileDatabase(t, func(writer *sql.DB) {
		seedHostileScaffolding(t, writer)
		for attempt := 1; attempt <= 9; attempt++ {
			for number := 1; number <= 6; number++ {
				state := "satisfied"
				if number%3 == 0 {
					state = "failed"
				}
				seedRow(t, writer, `INSERT INTO pipeline_stage_records
					(id, task_id, run_id, attempt, stage_number, stage_name, state,
					 gate_redacted, detail_redacted, evidence_json,
					 started_at_unix_micros, finished_at_unix_micros,
					 elapsed_measured, candidate_model)
				 VALUES (?, ?, ?, ?, ?, ?, ?, 'gate', 'detail', '{}', ?, ?, 1, ?)`,
					fmt.Sprintf("stage:%d:%d", attempt, number), hostileTask,
					hostileRun, attempt, number,
					fmt.Sprintf("stage-%02d", number), state,
					hostileBase, hostileBase+1_000_000,
					fmt.Sprintf("model-%d", number%4))
			}
			seedRow(t, writer, `INSERT INTO episode_attempt_transitions
				(id, episode_id, attempt, ordinal, gate, normalized_failure, rung,
				 outcome, idempotency_key, recorded_at_unix_micros,
				 routing_rationale_redacted, routing_actor, next_rung)
			 VALUES (?, 'epi_hostile', ?, 0, 'atom-fuzz', 'failure',
				 'gpt-5.6-luna:low', 'escalated', ?, ?, 'rationale',
				 'mechanical', 'gpt-5.6-terra:low')`,
				fmt.Sprintf("trans:%d:0", attempt), attempt,
				fmt.Sprintf("idem-t-%d", attempt), hostileBase+int64(attempt))
			seedRow(t, writer, `INSERT INTO gate_failure_obligations
				(id, task_id, attempt, identity, stage, cause, detail_redacted,
				 state, raised_at_unix_micros, settled_at_unix_micros)
			 VALUES (?, ?, ?, ?, 3, 'stage-03-gate', 'detail', 'open', ?, NULL)`,
				fmt.Sprintf("gfo:obligation:%04d", attempt), hostileTask, attempt,
				fmt.Sprintf("identity-%d", attempt), hostileBase+int64(attempt))
		}
	})

	first := renderHostileTree(t, path)
	for repeat := 0; repeat < 6; repeat++ {
		if again := renderHostileTree(t, path); again != first {
			t.Fatalf("derivation %d differs from the first:\n%s\n---\n%s",
				repeat+2, first, again)
		}
	}
}

// Rung 6 retained 1845 stage rows across 213 attempts, and the ticket exists
// because that run has to be readable. A derivation that is quadratic in
// attempts is one that stops working exactly when it is needed. This measures
// the shape rather than asserting a wall-clock budget, which would be a flake
// on a loaded machine.
func TestPIPE171V4_TheDerivationScalesLinearlyInAttempts(t *testing.T) {
	if testing.Short() {
		t.Skip("scaling measurement is not a short test")
	}
	measure := func(attempts int) (time.Duration, int) {
		path := newHostileDatabase(t, func(writer *sql.DB) {
			seedHostileScaffolding(t, writer)
			transaction, err := writer.Begin()
			if err != nil {
				t.Fatalf("begin bulk seed: %v", err)
			}
			for attempt := 1; attempt <= attempts; attempt++ {
				for number := 1; number <= 9; number++ {
					state := "satisfied"
					if number == 9 {
						state = "failed"
					}
					if _, err := transaction.Exec(`INSERT INTO pipeline_stage_records
						(id, task_id, run_id, attempt, stage_number, stage_name,
						 state, gate_redacted, detail_redacted, evidence_json,
						 started_at_unix_micros, finished_at_unix_micros,
						 elapsed_measured, candidate_model)
					 VALUES (?, ?, ?, ?, ?, ?, ?, 'gate', 'detail', '{}', ?, ?, 1,
						 'gpt-5.6-terra:low')`,
						fmt.Sprintf("stage:%d:%d", attempt, number), hostileTask,
						hostileRun, attempt, number,
						fmt.Sprintf("stage-%02d", number), state,
						hostileBase, hostileBase+1_000_000); err != nil {
						t.Fatalf("bulk seed stage: %v", err)
					}
				}
				if _, err := transaction.Exec(`INSERT INTO gate_failure_obligations
					(id, task_id, attempt, identity, stage, cause, detail_redacted,
					 state, raised_at_unix_micros, settled_at_unix_micros)
				 VALUES (?, ?, ?, ?, 9, 'stage-09-gate', 'detail', 'open', ?, NULL)`,
					fmt.Sprintf("gfo:obligation:%04d", attempt), hostileTask, attempt,
					fmt.Sprintf("identity-%d", attempt),
					hostileBase+int64(attempt)); err != nil {
					t.Fatalf("bulk seed obligation: %v", err)
				}
			}
			if err := transaction.Commit(); err != nil {
				t.Fatalf("commit bulk seed: %v", err)
			}
		})
		started := time.Now()
		stream := loadHostileStream(t, path)
		elapsed := time.Since(started)
		return elapsed, len(stream.Events)
	}

	smallTime, smallEvents := measure(125)
	largeTime, largeEvents := measure(500)

	// Four times the attempts must produce about four times the lines. A
	// quadratic assembly shows up here first, and unambiguously.
	if ratio := float64(largeEvents) / float64(smallEvents); ratio > 4.5 {
		t.Errorf("4x the attempts produced %.2fx the lines (%d -> %d): the tree "+
			"is not linear in attempts", ratio, smallEvents, largeEvents)
	}
	// Time is the weaker signal, so the bound is deliberately loose: it is
	// here to catch a genuine O(n^2), not to police constant factors.
	if largeTime > 25*smallTime && largeTime > 2*time.Second {
		t.Errorf("4x the attempts took %.1fx the time (%s -> %s)",
			float64(largeTime)/float64(smallTime), smallTime, largeTime)
	}
	t.Logf("125 attempts: %s / %d lines; 500 attempts: %s / %d lines",
		smallTime, smallEvents, largeTime, largeEvents)
}

// runmonitorResolvableFamilies is what cmd/runmonitor-sanity -ref actually
// accepts, from its own -ref-help output. Four of the five families the
// decision tree emits handles for are not in it.
var runmonitorResolvableFamilies = map[string]bool{
	"runs":                      true,
	"planning_phase_turns":      true,
	"provider_request_attempts": true,
	"validations":               true,
	"session_events":            true,
}

// Every truncation in this report is justified by the ref on the same line
// recovering the untruncated text -- "short lines, nothing lost". That trade
// only holds if the reader can actually resolve the handle, and the tree's own
// header tells them to do it with runmonitor-sanity. But the tree addresses
// five tables and that tool resolves one of them, so for the great majority of
// lines the instruction printed at the top of every report does not work.
//
// The report must therefore either emit only handles that tool accepts, or say
// plainly how to resolve the ones it does not.
func TestPIPE171V4_TheTreeOnlyPromisesResolutionItCanDeliver(t *testing.T) {
	_, stream := loadFixtureStream(t)

	unresolvable := map[string]bool{}
	for _, event := range stream.Events {
		table, _, found := strings.Cut(strings.TrimPrefix(event.Ref, "ref="), "#")
		if !found || table == "" {
			continue
		}
		if !runmonitorResolvableFamilies[table] {
			unresolvable[table] = true
		}
	}
	if len(unresolvable) == 0 {
		t.Skip("the tree emits only families runmonitor-sanity resolves")
	}

	header := renderFixtureReport(t, reportLayers{})
	if !strings.Contains(header, "rowid") {
		names := make([]string, 0, len(unresolvable))
		for table := range unresolvable {
			names = append(names, table)
		}
		sort.Strings(names)
		t.Errorf("the tree emits handles for %v, which runmonitor-sanity "+
			"refuses, yet the report names that tool as the way to resolve a "+
			"line and offers no other. Every truncated detail in this report "+
			"is justified by a ref the reader cannot follow.", names)
	}
}

// An obligation is raised against a stage. When no stage row was retained for
// it -- which is exactly rung 6's stages 40 and 41 -- the obligation still has
// to appear, because an ask nobody answered is the report's most important
// single fact.
func TestPIPE171V4_AnObligationWithNoStageRowStillAppears(t *testing.T) {
	path := newHostileDatabase(t, func(writer *sql.DB) {
		seedHostileScaffolding(t, writer)
		insertHostileStage(t, writer, 1, 12, "atom-fuzz", "failed", "did not hold",
			"{}", hostileBase, hostileBase+1_000_000, 1)
		seedRow(t, writer, `INSERT INTO gate_failure_obligations
			(id, task_id, attempt, identity, stage, cause, detail_redacted,
			 state, raised_at_unix_micros, settled_at_unix_micros)
		 VALUES ('gfo:orphan', ?, 1, 'identity-orphan', 40, 'stage-40-gate',
			 'no atom reached the registry', 'open', ?, NULL)`,
			hostileTask, hostileBase+2_000_000)
	})

	stream := loadHostileStream(t, path)
	rendered := renderHostileTree(t, path)
	if stream.Totals.AsksOpen != 1 {
		t.Errorf("an obligation with no stage row was counted %d times, not once",
			stream.Totals.AsksOpen)
	}
	if !strings.Contains(rendered, "stage-40-gate") {
		t.Errorf("an obligation with no matching stage row vanished:\n%s", rendered)
	}
	if !strings.Contains(rendered, "STILL OPEN") {
		t.Errorf("an undischarged obligation is not stated as open:\n%s", rendered)
	}
}
