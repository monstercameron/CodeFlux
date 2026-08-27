package main

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"codeflux.dev/codeflux/internal/events"
	"codeflux.dev/codeflux/internal/pipeline"
	"codeflux.dev/codeflux/internal/runmonitortransport"
	"codeflux.dev/codeflux/internal/transportspike"
	"codeflux.dev/codeflux/web/frontend/pipelineledger"
	"codeflux.dev/codeflux/web/frontend/primitives"
	"codeflux.dev/codeflux/web/frontend/runmonitor"

	"github.com/monstercameron/GoWebComponents/v5/css"
	"github.com/monstercameron/GoWebComponents/v5/ui"
	_ "modernc.org/sqlite"
)

// watchScan reads everything new from a live run's SQLite database and
// returns it as updates plus whether anything changed. The connection is
// read-only: this tool must never be able to influence the run it watches,
// only observe it. WAL mode lets the harness keep writing while these
// queries run; a busy timeout keeps a poll colliding with a checkpoint from
// erroring instead of waiting its turn.
type watchScan struct {
	db              *sql.DB
	lastSeq         uint64
	lastActivitySeq uint64
	lastStages      int
	lastStageView   string
	activity        []runmonitor.ActivityEntry
	activityDropped int
	metadata        []runmonitor.MetadataFact
	artifacts       runmonitor.ReviewArtifacts
	artifactView    string
	activeTools     map[string]string
	dbPath          string

	// PIPE-160d. Last-emitted values, so each structure is published only
	// when it actually changed rather than on every poll.
	lastRungRowID uint64
	obligations   runmonitor.ObligationLedger
	planning      runmonitor.PlanningRejectionStreak
	lastOutputs   []runmonitor.VirtualOutputView
}

// obligationsDiffer compares the counts and the listed roster. Comparing only
// the counts would miss one obligation being discharged as another is raised,
// which leaves the backlog identical and the roster wrong.
func obligationsDiffer(previous, current runmonitor.ObligationLedger) bool {
	if previous.Raised != current.Raised ||
		previous.Discharged != current.Discharged ||
		len(previous.Outstanding) != len(current.Outstanding) {
		return true
	}
	for i := range current.Outstanding {
		if previous.Outstanding[i] != current.Outstanding[i] {
			return true
		}
	}
	return false
}

func virtualOutputsDiffer(previous, current []runmonitor.VirtualOutputView) bool {
	if len(previous) != len(current) {
		return true
	}
	for i := range current {
		if previous[i] != current[i] {
			return true
		}
	}
	return false
}

func openWatch(dbPath string) (*watchScan, error) {
	db, err := sql.Open("sqlite", "file:"+dbPath+"?mode=ro&_pragma=busy_timeout(3000)")
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	if err := db.Ping(); err != nil {
		return nil, fmt.Errorf("open %s: %w", dbPath, err)
	}
	return &watchScan{db: db, dbPath: dbPath, activeTools: make(map[string]string)}, nil
}

// poll pulls new session events and the newest attempt's stage rows.
func (w *watchScan) poll(monitor runmonitor.Monitor) ([]runmonitor.Update, bool, error) {
	var updates []runmonitor.Update

	rows, err := w.db.Query(`
		SELECT sequence, kind, payload_json, timestamp_unix_micros
		  FROM session_events
		 WHERE sequence > ?
		 ORDER BY sequence ASC`,
		w.lastActivitySeq)
	if err != nil {
		return nil, false, fmt.Errorf("query session_events: %w", err)
	}
	latestActivitySeq := w.lastActivitySeq
	activityChanged := false
	for rows.Next() {
		var seq uint64
		var kind, payload string
		var micros int64
		if err := rows.Scan(&seq, &kind, &payload, &micros); err != nil {
			rows.Close()
			return nil, false, err
		}
		at := time.UnixMicro(micros)
		w.appendActivity(runmonitor.ActivityEntry{
			Sequence: seq,
			At:       at,
			Kind:     kind,
			Summary:  activitySummary(kind, payload),
		})
		activityChanged = true
		if seq > latestActivitySeq {
			latestActivitySeq = seq
		}
		switch kind {
		case "attempt-death":
			var envelope struct {
				Death *events.AttemptDeath `json:"attempt_death"`
			}
			if err := json.Unmarshal([]byte(payload), &envelope); err != nil {
				rows.Close()
				return nil, false, fmt.Errorf("parse attempt-death seq %d: %w", seq, err)
			}
			if envelope.Death == nil {
				rows.Close()
				return nil, false, fmt.Errorf("parse attempt-death seq %d: payload is missing attempt_death", seq)
			}
			updates = append(updates, runmonitor.Update{
				Kind: runmonitor.UpdateAttemptDeath, Seq: seq, AT: at, Attempt: *envelope.Death,
			})
		case "task-state-changed":
			var envelope struct {
				Changed *struct {
					From string `json:"from"`
					To   string `json:"to"`
				} `json:"task_state_changed"`
			}
			if err := json.Unmarshal([]byte(payload), &envelope); err != nil {
				rows.Close()
				return nil, false, fmt.Errorf("parse task-state-changed seq %d: %w", seq, err)
			}
			if envelope.Changed == nil {
				rows.Close()
				return nil, false, fmt.Errorf("parse task-state-changed seq %d: payload is missing task_state_changed", seq)
			}
			updates = append(updates, runmonitor.Update{
				Kind: runmonitor.UpdateTaskState, Seq: seq, AT: at,
				TaskState: runmonitor.TaskStateChanged{From: envelope.Changed.From, To: envelope.Changed.To},
			})
		case "tool-started", "tool-completed":
			var envelope struct {
				Tool *events.Tool `json:"tool"`
			}
			if err := json.Unmarshal([]byte(payload), &envelope); err != nil {
				rows.Close()
				return nil, false, fmt.Errorf("parse %s seq %d: %w", kind, seq, err)
			}
			if envelope.Tool != nil && envelope.Tool.ExecutionID != "" {
				if kind == "tool-started" && envelope.Tool.State == "running" {
					w.activeTools[envelope.Tool.ExecutionID] = envelope.Tool.RedactedSummary
				} else {
					delete(w.activeTools, envelope.Tool.ExecutionID)
				}
			}
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, false, err
	}
	w.lastActivitySeq = latestActivitySeq

	stageRows, attempt, history, metrics, changed, err := w.newestStageRows(monitor)
	if err != nil {
		return nil, false, err
	}
	if changed {
		// PIPE-160d. The evidence envelope and the disclosure availability
		// are per-stage facts from the same rows, so they ride the same
		// wholesale ledger update rather than racing it as a second one.
		// An unreadable envelope degrades this section only: the ledger is
		// what the surface is for, and losing the whole tracker over an
		// evidence column would be the wrong trade.
		evidence, disclosure, envelopeErr := w.stageEnvelopes()
		if envelopeErr != nil {
			log.Printf("stage evidence unreadable (the ledger is unaffected): %v", envelopeErr)
		}
		updates = append(updates, runmonitor.Update{
			Kind: runmonitor.UpdateLedger,
			Ledger: runmonitor.LedgerUpdate{
				Attempt: attempt, Rows: stageRows, History: history, Metrics: metrics,
				Evidence: evidence, Disclosure: disclosure,
			},
		})
	}

	// Sequence advances only after every event update has been built, so a
	// query failing midway cannot silently skip events on the next poll.
	for _, u := range updates {
		if u.Seq > w.lastSeq {
			w.lastSeq = u.Seq
		}
	}
	// The run's self-description is stamped once at rung start, but the
	// watcher may well have opened the database before that write landed --
	// and it follows across rung boundaries into runs that have not been
	// stamped yet — so it is re-read every poll and emitted only when it
	// actually says something new.
	facts, metadataErr := w.runReviewMetadata()
	if metadataErr != nil {
		log.Printf("run metadata unreadable (the rest of the monitor is unaffected): %v", metadataErr)
	} else if metadataDiffers(w.metadata, facts) {
		w.metadata = facts
		updates = append(updates, runmonitor.Update{
			Kind:     runmonitor.UpdateMetadata,
			Metadata: facts,
		})
	}
	artifactChanged := false
	artifacts, artifactErr := w.reviewArtifacts()
	if artifactErr != nil {
		log.Printf("plan/source review unreadable (the rest of the monitor is unaffected): %v", artifactErr)
	} else if encoded, marshalErr := json.Marshal(artifacts); marshalErr != nil {
		log.Printf("fingerprint plan/source review: %v", marshalErr)
	} else if string(encoded) != w.artifactView {
		w.artifactView = string(encoded)
		w.artifacts = artifacts
		artifactChanged = true
	}

	// PIPE-160d structures. Each is read every poll and emitted only when it
	// changed, on the same reasoning as the metadata read above: they are
	// cheap counted reads, and a surface that only refreshed them on a
	// ledger change would go stale exactly when a run stops recording stages
	// and starts accumulating unproven obligations.
	if ledger, err := w.gateObligations(); err != nil {
		log.Printf("gate obligations unreadable (the rest of the monitor is unaffected): %v", err)
	} else if ledger.Read && obligationsDiffer(w.obligations, ledger) {
		w.obligations = ledger
		updates = append(updates, runmonitor.Update{
			Kind: runmonitor.UpdateObligations, Obligations: ledger,
		})
	}
	if streak, err := w.planningRejectionStreak(); err != nil {
		log.Printf("planning rejections unreadable (the rest of the monitor is unaffected): %v", err)
	} else if streak.Read && streak != w.planning {
		w.planning = streak
		updates = append(updates, runmonitor.Update{
			Kind: runmonitor.UpdatePlanningRejections, Planning: streak,
		})
	}
	// PIPE-160c. Rung movements are durable rows, not stream events, so they
	// are read on the same poll and deduped in the reducer by row handle.
	if moves, err := w.rungTransitions(); err != nil {
		log.Printf("rung transitions unreadable (the rest of the monitor is unaffected): %v", err)
	} else {
		for _, move := range moves {
			updates = append(updates, runmonitor.Update{
				Kind: runmonitor.UpdateRungTransition, Rung: move,
			})
		}
	}
	if outputs, read, err := w.virtualOutputs(); err != nil {
		log.Printf("virtual outputs unreadable (the rest of the monitor is unaffected): %v", err)
	} else if read && virtualOutputsDiffer(w.lastOutputs, outputs) {
		w.lastOutputs = outputs
		updates = append(updates, runmonitor.Update{
			Kind: runmonitor.UpdateVirtualOutputs, VirtualOutputs: outputs,
		})
	}

	anything := len(updates) > 0 || activityChanged || artifactChanged
	if len(stageRows) != w.lastStages {
		w.lastStages = len(stageRows)
		anything = true
	}
	return updates, anything, nil
}

const (
	maximumSourcePreviewBytes = 128 << 10
	maximumSourceTotalBytes   = 512 << 10
	maximumPlanOverviewBytes  = 16 << 10
)

// reviewArtifacts joins the immutable structured plan to source currently in
// the selected rung's isolated worktree. Source enumeration is plan-bound:
// database text can name only a relative expected file, and no directory walk
// or arbitrary event path is ever copied into the browser.
func (w *watchScan) reviewArtifacts() (runmonitor.ReviewArtifacts, error) {
	var present int
	if err := w.db.QueryRow(
		`SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name='agent_plan_revisions'`,
	).Scan(&present); err != nil {
		return runmonitor.ReviewArtifacts{}, fmt.Errorf("look up agent plan storage: %w", err)
	}
	if present == 0 {
		return runmonitor.ReviewArtifacts{}, nil
	}

	var taskID, overview string
	var revision uint64
	if err := w.db.QueryRow(`
		SELECT task_id, revision, user_summary
		  FROM agent_plan_revisions
		 ORDER BY created_at_unix_micros DESC, revision DESC LIMIT 1`,
	).Scan(&taskID, &revision, &overview); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return runmonitor.ReviewArtifacts{}, nil
		}
		return runmonitor.ReviewArtifacts{}, fmt.Errorf("read latest agent plan: %w", err)
	}
	plan := runmonitor.PlanReview{
		Present: true, Revision: revision, Overview: planOverview(overview),
	}
	rows, err := w.db.Query(`
		SELECT ordinal, step_kind, title, detail_redacted, expected_files_json
		  FROM agent_plan_steps
		 WHERE task_id = ? AND plan_revision = ?
		 ORDER BY ordinal`, taskID, revision)
	if err != nil {
		return runmonitor.ReviewArtifacts{}, fmt.Errorf("read agent plan steps: %w", err)
	}
	defer rows.Close()
	var expected []string
	seen := make(map[string]bool)
	for rows.Next() {
		var step runmonitor.PlanStepReview
		var filesJSON string
		if err := rows.Scan(&step.Ordinal, &step.Kind, &step.Title, &step.Detail, &filesJSON); err != nil {
			return runmonitor.ReviewArtifacts{}, err
		}
		if err := json.Unmarshal([]byte(filesJSON), &step.Files); err != nil {
			return runmonitor.ReviewArtifacts{}, fmt.Errorf("parse expected files for plan step %d: %w", step.Ordinal, err)
		}
		plan.Steps = append(plan.Steps, step)
		for _, path := range step.Files {
			if !seen[path] {
				seen[path] = true
				expected = append(expected, path)
			}
		}
	}
	if err := rows.Err(); err != nil {
		return runmonitor.ReviewArtifacts{}, err
	}

	artifacts := runmonitor.ReviewArtifacts{Plan: plan}
	worktree, worktreeOK := taskWorktreeFor(w.dbPath, taskID)
	remaining := int64(maximumSourceTotalBytes)
	for _, path := range expected {
		active := w.sourceIsActive(path)
		if !worktreeOK {
			state := "unavailable"
			if active {
				state = "in progress"
			}
			artifacts.Sources = append(artifacts.Sources, runmonitor.SourceReview{Path: path, State: state})
			continue
		}
		preview := readPlannedSource(worktree, path, active, remaining)
		artifacts.Sources = append(artifacts.Sources, preview)
		remaining -= int64(len(preview.Content))
		if remaining < 0 {
			remaining = 0
		}
	}
	return artifacts, nil
}

func planOverview(summary string) string {
	if before, _, found := strings.Cut(summary, "\nSteps:\n"); found {
		summary = before
	}
	if len(summary) > maximumPlanOverviewBytes {
		end := maximumPlanOverviewBytes
		for end > 0 && !utf8.ValidString(summary[:end]) {
			end--
		}
		summary = summary[:end] + "\n… overview truncated"
	}
	return strings.TrimSpace(summary)
}

func taskWorktreeFor(dbPath, taskID string) (string, bool) {
	if taskID == "" || filepath.Base(taskID) != taskID || taskID == "." {
		return "", false
	}
	root := filepath.Join(filepath.Dir(dbPath), "worktrees")
	repositories, err := os.ReadDir(root)
	if err != nil {
		return "", false
	}
	var found string
	for _, repository := range repositories {
		if !repository.IsDir() {
			continue
		}
		candidate := filepath.Join(root, repository.Name(), taskID)
		if info, err := os.Stat(candidate); err == nil && info.IsDir() {
			if found != "" {
				return "", false
			}
			found = candidate
		}
	}
	return found, found != ""
}

func (w *watchScan) sourceIsActive(path string) bool {
	want := filepath.ToSlash(filepath.Clean(filepath.FromSlash(path)))
	for _, summary := range w.activeTools {
		candidate := strings.TrimSpace(summary)
		if before, _, found := strings.Cut(candidate, " — "); found {
			candidate = before
		}
		if before, _, found := strings.Cut(candidate, " -- "); found {
			candidate = before
		}
		if filepath.ToSlash(filepath.Clean(filepath.FromSlash(candidate))) == want {
			return true
		}
	}
	return false
}

func readPlannedSource(worktree, relative string, active bool, remaining int64) runmonitor.SourceReview {
	view := runmonitor.SourceReview{Path: relative, State: "pending"}
	clean := filepath.Clean(filepath.FromSlash(relative))
	if clean == "." || filepath.IsAbs(clean) || clean == ".." || strings.HasPrefix(clean, ".."+string(filepath.Separator)) {
		view.State = "unreadable"
		return view
	}
	target := filepath.Join(worktree, clean)
	rel, err := filepath.Rel(worktree, target)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		view.State = "unreadable"
		return view
	}
	resolvedRoot, rootErr := filepath.EvalSymlinks(worktree)
	resolvedTarget, targetErr := filepath.EvalSymlinks(target)
	if targetErr == nil {
		resolvedRel, relErr := filepath.Rel(resolvedRoot, resolvedTarget)
		if rootErr != nil || relErr != nil || resolvedRel == ".." || strings.HasPrefix(resolvedRel, ".."+string(filepath.Separator)) {
			view.State = "unreadable"
			return view
		}
	}
	info, err := os.Stat(target)
	if err != nil {
		if active {
			view.State = "in progress"
		}
		return view
	}
	view.Bytes = info.Size()
	if info.IsDir() || remaining <= 0 {
		view.State = "unreadable"
		view.Truncated = remaining <= 0
		return view
	}
	limit := min(int64(maximumSourcePreviewBytes), remaining)
	file, err := os.Open(target)
	if err != nil {
		view.State = "unreadable"
		return view
	}
	defer file.Close()
	content, err := io.ReadAll(io.LimitReader(file, limit+1))
	if err != nil {
		view.State = "unreadable"
		return view
	}
	if int64(len(content)) > limit {
		content = content[:limit]
		view.Truncated = true
	}
	if !utf8.Valid(content) && view.Truncated {
		for removed := 0; removed < utf8.UTFMax && len(content) > 0 && !utf8.Valid(content); removed++ {
			content = content[:len(content)-1]
		}
	}
	if !utf8.Valid(content) || strings.IndexByte(string(content), 0) >= 0 {
		view.State = "unreadable"
		return view
	}
	view.State = "written"
	if active {
		view.State = "in progress"
	}
	view.Content = string(content)
	return view
}

const maximumActivityEntries = 200

func (w *watchScan) appendActivity(entry runmonitor.ActivityEntry) {
	w.activity = append(w.activity, entry)
	if excess := len(w.activity) - maximumActivityEntries; excess > 0 {
		w.activityDropped += excess
		w.activity = append(w.activity[:0], w.activity[excess:]...)
	}
}

// newestStageRows reads the run's latest KNOWN state per stage: each
// stage's row from the highest attempt that recorded one. Reading only
// MAX(attempt)'s rows made every in-flight attempt render as "5 satisfied,
// 60 not reached" from its first second — the newborn attempt had not
// re-recorded the later stages yet — which the operator read, reasonably,
// as a run stuck in planning for hours (2026-08-24, rung 2, attempt 95).
// The reported attempt number stays the overall maximum; a ladder database
// holds one task's runs, and if this ever watches a multi-task database the
// task filter is where the boundary predicate goes.
func (w *watchScan) newestStageRows(monitor runmonitor.Monitor) ([]pipelineledger.StageRow, uint64, map[string]runmonitor.StageHistory, runmonitor.RunMetrics, bool, error) {
	rows, err := w.db.Query(`
		SELECT record.attempt, record.stage_number, record.stage_name, record.state,
		       record.started_at_unix_micros, record.finished_at_unix_micros,
		       record.elapsed_measured
		  FROM pipeline_stage_records record
		  JOIN (SELECT stage_number, MAX(attempt) AS attempt
		          FROM pipeline_stage_records GROUP BY stage_number) latest
		    ON latest.stage_number = record.stage_number
		   AND latest.attempt = record.attempt
		 ORDER BY record.stage_number ASC`)
	if err != nil {
		return nil, 0, nil, runmonitor.RunMetrics{}, false, fmt.Errorf("query pipeline_stage_records: %w", err)
	}
	defer rows.Close()

	var out []pipelineledger.StageRow
	attempt := uint64(0)
	for rows.Next() {
		var number int64
		var name, state string
		var attemptInt int64
		var started, finished int64
		var elapsedMeasured int
		if err := rows.Scan(&attemptInt, &number, &name, &state, &started, &finished, &elapsedMeasured); err != nil {
			return nil, 0, nil, runmonitor.RunMetrics{}, false, err
		}
		parsed := pipeline.State(state)
		if !parsed.Valid() {
			return nil, 0, nil, runmonitor.RunMetrics{}, false, fmt.Errorf("stage %q carries invalid state %q", name, state)
		}
		out = append(out, pipelineledger.StageRow{
			Number:          pipeline.Number(number),
			Name:            name,
			State:           parsed,
			ElapsedMeasured: elapsedMeasured == 1,
			Elapsed:         time.Duration(finished-started) * time.Microsecond,
		})
		if uint64(attemptInt) > attempt {
			attempt = uint64(attemptInt)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, 0, nil, runmonitor.RunMetrics{}, false, err
	}
	history, metrics, err := w.reviewMetrics()
	if err != nil {
		return nil, 0, nil, runmonitor.RunMetrics{}, false, err
	}
	fingerprintBytes, err := json.Marshal(struct {
		Rows    []pipelineledger.StageRow
		History map[string]runmonitor.StageHistory
		Metrics runmonitor.RunMetrics
	}{Rows: out, History: history, Metrics: metrics})
	if err != nil {
		return nil, 0, nil, runmonitor.RunMetrics{}, false, fmt.Errorf("fingerprint pipeline_stage_records: %w", err)
	}
	fingerprint := string(fingerprintBytes)
	changed := attempt != monitor.Attempt || fingerprint != w.lastStageView
	w.lastStageView = fingerprint
	return out, attempt, history, metrics, changed, nil
}

// runReviewMetadata reads the run's self-description, key-sorted.
//
// Migration 103 added run_review_metadata, so every run retained before it
// has no such table at all. That is not an error and must not stop the
// watcher: a missing table means "this run predates the facts", which the
// page states, while a query failure would take the whole monitor down over
// a section that is decoration around the ledger. The table is therefore
// looked up in sqlite_master first rather than letting the SELECT fail --
// distinguishing "absent" from "broken" instead of treating every error as
// absence, which would hide a genuinely unreadable database.
func (w *watchScan) runReviewMetadata() ([]runmonitor.MetadataFact, error) {
	var present int
	if err := w.db.QueryRow(
		`SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name='run_review_metadata'`,
	).Scan(&present); err != nil {
		return nil, fmt.Errorf("look up run_review_metadata: %w", err)
	}
	if present == 0 {
		return nil, nil
	}
	rows, err := w.db.Query(
		`SELECT key, value_redacted FROM run_review_metadata ORDER BY key`)
	if err != nil {
		return nil, fmt.Errorf("query run_review_metadata: %w", err)
	}
	defer rows.Close()

	var facts []runmonitor.MetadataFact
	for rows.Next() {
		var fact runmonitor.MetadataFact
		if err := rows.Scan(&fact.Key, &fact.Value); err != nil {
			return nil, err
		}
		facts = append(facts, fact)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return facts, nil
}

// metadataDiffers reports whether a fresh read says anything new. The facts
// are stamped once at rung start and never change afterwards, so re-emitting
// an identical set every 750ms would append an update, force a render, and
// report the run as "changed" when nothing did.
func metadataDiffers(previous, current []runmonitor.MetadataFact) bool {
	if len(previous) != len(current) {
		return true
	}
	for i := range current {
		if previous[i] != current[i] {
			return true
		}
	}
	return false
}

func (w *watchScan) close() error { return w.db.Close() }

// followInterval is how often a following watcher re-asks which run is
// newest. It is far slower than the poll: a rung boundary is a minutes-scale
// event, and re-reading the ladder directory on every 750ms poll would be
// directory traffic in exchange for nothing.
const followInterval = 5 * time.Second

type watchSelection struct {
	identity string
	result   chan error
}

type watchFollow struct {
	enabled bool
	result  chan error
}

// runWatchMode tails a live run's database: every poll applies new events
// and stage rows to the projection, logs what changed, and rewrites the
// rendered monitor under .artifacts so a browser (or a person) can watch
// the flow move in near-realtime. -once performs a single scan. When
// httpAddr is non-empty, the latest rendered page is also served on that
// loopback address so a browser can follow the run; the handler serves
// whatever the last scan produced, so it can never show anything the
// projection did not actually compute.
//
// With follow set, the watcher stays on an active selected run, then advances
// to the newest available ladder after that selection becomes terminal or
// stale. This keeps an in-flight review steady without stranding the monitor
// on a completed or abandoned rung.
func runWatchMode(dbPath string, once bool, poll time.Duration, outDir string, mode primitives.Mode, runs []runmonitor.RunRef, httpAddr string, follow bool, attach *attachTarget) {
	log.SetPrefix("runmonitor-sanity: ")
	log.SetFlags(log.Ltime)

	if err := os.MkdirAll(outDir, 0o700); err != nil {
		log.Fatalf("create output directory: %v", err)
	}
	// An attach target has no database yet by definition: the harness it was
	// launched beside has not created one. The page is served immediately
	// anyway, so the operator can open the monitor from the launch line
	// instead of watching for the run to appear and then starting a monitor.
	// Progress goes to standard output as plain lines while the watcher's own
	// diagnostics stay on standard error, so the run can be followed live by
	// something that reads text rather than renders a page.
	narrate := newNarrator(os.Stdout)
	// The diagnostic families are per-run: their marks describe one database
	// and must be dropped whenever the watcher moves to another.
	diag := newDiagnostics()
	var w *watchScan
	if attach == nil {
		opened, err := openWatch(dbPath)
		if err != nil {
			log.Fatalf("open watch: %v", err)
		}
		w = opened
		log.Printf("watching %s (read-only), poll=%s", dbPath, poll)
		narrate.watching("watching", filepath.Base(filepath.Dir(dbPath)), dbPath, rungOfPath(dbPath))
	} else {
		log.Printf("waiting for rung %d started at or after %s (giving up after %s), poll=%s",
			attach.rung, attach.since.Format(time.RFC3339), attach.timeout, poll)
		narrate.waiting(*attach)
	}
	defer func() {
		if w != nil {
			w.close()
		}
	}()
	if httpAddr != "" && len(runs) == 0 && dbPath != "" {
		if ladders, discoverErr := discoverLadders(); discoverErr == nil {
			for _, candidate := range ladders {
				if filepath.Clean(candidate.dbPath) == filepath.Clean(dbPath) {
					runs = runRefsFor(ladders, candidate)
					break
				}
			}
		}
	}

	var pageMu sync.RWMutex
	var currentPage []byte
	var snapshotService *runmonitortransport.Service
	var shellTemplate []byte
	selectionRequests := make(chan watchSelection)
	followRequests := make(chan watchFollow)
	if httpAddr != "" {
		assets, shell, assetErr := prepareMonitorAssets(context.Background(), outDir)
		if assetErr != nil {
			log.Fatalf("prepare browser client: %v", assetErr)
		}
		shellTemplate = shell
		secretBytes := make([]byte, 32)
		if _, err := rand.Read(secretBytes); err != nil {
			log.Fatalf("generate browser launch secret: %v", err)
		}
		launchSecret := hex.EncodeToString(secretBytes)
		snapshotService = &runmonitortransport.Service{
			OnSelect: func(ctx context.Context, identity string) error {
				request := watchSelection{identity: identity, result: make(chan error, 1)}
				select {
				case selectionRequests <- request:
				case <-ctx.Done():
					return ctx.Err()
				}
				select {
				case err := <-request.result:
					return err
				case <-ctx.Done():
					return ctx.Err()
				}
			},
			OnFollow: func(ctx context.Context, enabled bool) error {
				request := watchFollow{enabled: enabled, result: make(chan error, 1)}
				select {
				case followRequests <- request:
				case <-ctx.Done():
					return ctx.Err()
				}
				select {
				case err := <-request.result:
					return err
				case <-ctx.Done():
					return ctx.Err()
				}
			},
		}
		bridge, err := runmonitortransport.NewBridge(snapshotService, launchSecret)
		if err != nil {
			log.Fatalf("create gRPC bridge: %v", err)
		}
		mux := http.NewServeMux()
		mux.Handle("/grpc", bridge)
		mux.Handle("/wasm_exec.js", noStoreFile(filepath.Join(assets, "wasm_exec.js")))
		mux.Handle("/bin/main.wasm", noStoreFile(filepath.Join(assets, "bin", "main.wasm")))
		mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/" || (r.Method != http.MethodGet && r.Method != http.MethodHead) {
				http.NotFound(w, r)
				return
			}
			pageMu.RLock()
			defer pageMu.RUnlock()
			applyMonitorSecurityHeaders(w.Header())
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			http.SetCookie(w, runmonitortransport.SessionCookie(launchSecret))
			if len(currentPage) == 0 {
				http.Error(w, "first scan still running — reload in a moment", http.StatusServiceUnavailable)
				return
			}
			_, _ = w.Write(currentPage)
		})
		listener, err := transportspike.ListenLoopbackAt(httpAddr)
		if err != nil {
			log.Fatalf("listen on %s: %v", httpAddr, err)
		}
		go func() {
			if err := transportspike.NewHTTPServer(mux).Serve(listener); err != nil && err != http.ErrServerClosed {
				log.Printf("http server stopped: %v", err)
			}
		}()
		narrate.serving(listener.Addr().String())
		log.Printf("serving persistent live monitor at http://%s/ over gRPC  (Ctrl+C stops the watcher)", listener.Addr())
	}

	monitor := runmonitor.NewMonitor()
	followingLatest := follow

	// The GWC classes only style a page if the rules emitted during render
	// are actually served with it: StyleBlock serializes everything the
	// render pass emitted, Preflight adds the reset, and the body globals
	// keep the page from rendering as unstyled text on a white field.
	css.Preflight()
	css.Global("body",
		css.Bg(css.Hex(string(mode.Tokens().Colors.Surface1))),
		css.TextColor(css.Hex(string(mode.Tokens().Colors.TextPrimary))),
		css.Padding(css.Px(mode.Tokens().Spacing.LG)),
		css.Font(css.FontStackOf("system-ui", "sans-serif")),
	)
	wrapClass := css.New(
		css.MaxWidth(css.Px(960)),
		css.MarginX(css.Auto),
	).String()
	render := func(reason string) {
		groups, unphased := runmonitor.Spine(monitor)
		props := runmonitor.Props{
			Mode: mode, State: runmonitor.Ready, Monitor: monitor, Runs: runs,
			FollowLatest: followingLatest,
		}
		if w == nil {
			// Nothing is attached yet, so there is no ledger to report. Saying
			// so is the point: an empty spine rendered as Ready would claim a
			// run reached no stages when it has not started.
			props.State = runmonitor.Loading
			props.Note = attach.describe()
		} else {
			props.Activity = w.activity
			props.ActivityDropped = w.activityDropped
			props.Artifacts = w.artifacts
		}
		card := runmonitor.RunMonitorCard(props)
		output, err := ui.RenderToString(card)
		if err != nil {
			log.Printf("render: %v", err)
			return
		}
		styles := css.StyleBlock()
		page := "<!DOCTYPE html>\n<html>\n<head>\n<meta charset=\"utf-8\">\n<title>run monitor</title>\n" + styles +
			"</head>\n<body>\n<div class=\"" + wrapClass + "\">\n" + output + "\n</div>\n</body>\n</html>"
		if len(shellTemplate) > 0 {
			identifiedStyles := strings.Replace(styles, "<style", `<style id="run-monitor-styles"`, 1)
			page = strings.Replace(string(shellTemplate), "</head>", identifiedStyles+"\n</head>", 1)
			app := `<div id="app"><div class="` + wrapClass + `">` + output + `</div></div>`
			page = strings.Replace(page, `<div id="app"></div>`, app, 1)
		}
		pageMu.Lock()
		currentPage = []byte(page)
		pageMu.Unlock()
		if snapshotService != nil {
			if err := snapshotService.Publish(output, styles); err != nil {
				log.Printf("publish browser snapshot: %v", err)
			}
		}
		outPath := filepath.Join(outDir, "monitor.html")
		if err := os.WriteFile(outPath, []byte(page), 0o600); err != nil {
			log.Printf("write: %v", err)
			return
		}
		satisfied, failed, blocked, declined, unrecorded := monitor.Counts()
		log.Printf("[%s] rendered %s: attempt=%d stages=%d ok=%d fail=%d blocked=%d declined=%d unreached=%d transitions=%d unphased=%d",
			reason, outPath, monitor.Attempt, len(monitor.Stages),
			satisfied, failed, blocked, declined, unrecorded, len(monitor.Transitions), len(unphased))
		for _, group := range groups {
			log.Printf("  %-14s reached=%2d not-reached=%2d", group.Phase, len(group.Stages)-group.Unrecorded, group.Unrecorded)
		}
	}

	scans := 0
	lastFollowCheck := time.Now()
	discoverContinuously := httpAddr != ""
	waitingSince := time.Now()
	announcedWait := false
	for {
		select {
		case request := <-selectionRequests:
			ladders, discoverErr := discoverLadders()
			selected, found := ladderByID(ladders, request.identity)
			if discoverErr != nil {
				request.result <- fmt.Errorf("discover retained runs: %w", discoverErr)
			} else if !found {
				request.result <- fmt.Errorf("retained run %q is not available", request.identity)
			} else if candidate, openErr := openWatch(selected.dbPath); openErr != nil {
				request.result <- fmt.Errorf("open retained run: %w", openErr)
			} else {
				if w != nil {
					w.close()
				}
				w = candidate
				dbPath = selected.dbPath
				monitor = runmonitor.NewMonitor()
				runs = runRefsFor(ladders, selected)
				scans = 0
				log.Printf("selected retained rung %d started %s (follow-latest=%t)", selected.rung, selected.started.Format(time.RFC3339), followingLatest)
				log.Printf("watching %s (read-only), poll=%s", dbPath, poll)
				narrate.watching("selected", filepath.Base(selected.dir), selected.dbPath, selected.rung)
				diag = newDiagnostics()
				request.result <- nil
			}
		case request := <-followRequests:
			followingLatest = request.enabled
			lastFollowCheck = time.Time{}
			log.Printf("follow-latest=%t", followingLatest)
			render("follow policy")
			request.result <- nil
		default:
		}

		// An unattached monitor searches for its run instead of being handed
		// one. The launcher cannot name the directory -- the harness invents
		// it -- so rung number plus launch time is the whole address, and the
		// search costs one directory read per poll.
		if w == nil {
			if !announcedWait {
				render("awaiting rung")
				announcedWait = true
			}
			candidate, found, findErr := attach.find()
			switch {
			case findErr != nil:
				log.Printf("searching for rung %d (will retry): %v", attach.rung, findErr)
			case found:
				// The same ordering rule the follow path relies on: a run
				// directory exists before the database inside it does, so an
				// unreadable candidate is not yet the run, it is the run
				// arriving.
				opened, openErr := openWatch(candidate.dbPath)
				if openErr != nil {
					log.Printf("rung %d run %s is not readable yet: %v",
						attach.rung, filepath.Base(candidate.dir), openErr)
					break
				}
				w = opened
				dbPath = candidate.dbPath
				monitor = runmonitor.NewMonitor()
				scans = 0
				if ladders, discoverErr := discoverLadders(); discoverErr == nil {
					runs = runRefsFor(ladders, candidate)
				}
				log.Printf("attached to rung %d run %s after %s",
					attach.rung, filepath.Base(candidate.dir), time.Since(waitingSince).Round(time.Second))
				log.Printf("watching %s (read-only), poll=%s", dbPath, poll)
				narrate.watching("attached", filepath.Base(candidate.dir), candidate.dbPath, candidate.rung)
				diag = newDiagnostics()
			}
			if w == nil {
				if time.Since(waitingSince) >= attach.timeout {
					narrate.line(time.Now(), "gave-up", "rung=%d elapsed=%s no run appeared",
						attach.rung, time.Since(waitingSince).Round(time.Second))
					log.Fatalf("no rung %d run started within %s of %s; nothing to watch",
						attach.rung, attach.timeout, attach.since.Format(time.RFC3339))
				}
				narrate.heartbeat(*attach, waitingSince)
				time.Sleep(poll)
				continue
			}
		}

		pickerChanged := false
		// Follow the ladder, not the path this started on. The picker is
		// refreshed on every check even when the selection does not move, so
		// a run that started since this watcher did still appears in the list
		// and still shows as live.
		if discoverContinuously && !once && time.Since(lastFollowCheck) >= followInterval {
			lastFollowCheck = time.Now()
			if newest, selected, refs, differs, ok := currentLadders(dbPath); ok {
				pickerChanged = runRefsDiffer(runs, refs)
				runs = refs
				if followingLatest && differs && selected.endedForFollow() {
					// Open the new database BEFORE dropping the old one: a
					// harness creates the run directory before the database
					// inside it, so a candidate that is not readable yet must
					// leave the current run on screen rather than blanking it.
					candidate, err := openWatch(newest.dbPath)
					if err != nil {
						log.Printf("newer ladder (rung %d) not readable yet, staying on the current run: %v", newest.rung, err)
					} else {
						w.close()
						w = candidate
						dbPath = newest.dbPath
						monitor = runmonitor.NewMonitor()
						if _, _, latestRefs, _, refreshed := currentLadders(dbPath); refreshed {
							runs = latestRefs
						}
						scans = 0
						log.Printf("followed to newer ladder: rung %d started %s",
							newest.rung, newest.started.Format(time.RFC3339))
						log.Printf("watching %s (read-only), poll=%s", dbPath, poll)
						narrate.watching("followed", filepath.Base(newest.dir), newest.dbPath, newest.rung)
						diag = newDiagnostics()
					}
				}
			}
		}

		updates, changed, err := w.poll(monitor)
		changed = changed || pickerChanged
		if err != nil {
			log.Printf("poll error (will retry): %v", err)
		} else if !changed && scans > 0 && !once {
			// nothing new; keep waiting quietly
		} else {
			for _, u := range updates {
				before := len(monitor.Transitions)
				monitor = runmonitor.Reduce(monitor, u)
				extra := ""
				if u.Kind == runmonitor.UpdateAttemptDeath && len(monitor.Transitions) == before {
					extra = " (redelivery absorbed)"
				}
				log.Printf("update %-14s seq=%d%s", u.Kind, u.Seq, extra)
			}
			render(fmt.Sprintf("scan %d", scans+1))
		}
		// Narrated after reduction and on every scan, including the quiet ones:
		// the activity feed advances without producing a monitor update, and a
		// reader following stdout must see those events as they land.
		narrate.observe(monitor, w.activity, w.activityDropped)
		narrate.describeRun(w.metadata)
		narrate.handoff(w.metadata)
		diagnosed, problems := diag.poll(w.db)
		for _, problem := range problems {
			log.Printf("diagnostic read failed (the rest of the stream is unaffected): %v", problem)
		}
		narrate.diagnose(diagnosed)
		scans++
		if once {
			log.Printf("single scan done")
			return
		}
		time.Sleep(poll)
	}
}

func prepareMonitorAssets(ctx context.Context, outDir string) (string, []byte, error) {
	assets := filepath.Join(outDir, "browser")
	absAssets, err := filepath.Abs(assets)
	if err != nil {
		return "", nil, err
	}
	absOut, err := filepath.Abs(outDir)
	if err != nil {
		return "", nil, err
	}
	relative, err := filepath.Rel(absOut, absAssets)
	if err != nil || relative == "." || strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
		return "", nil, errors.New("browser assets must remain beneath the monitor output directory")
	}
	if err := os.RemoveAll(absAssets); err != nil {
		return "", nil, fmt.Errorf("clear browser assets: %w", err)
	}

	repository, err := repositoryRootFromWorkingDirectory()
	if err != nil {
		return "", nil, err
	}
	module := exec.CommandContext(ctx, "go", "list", "-m", "-f", "{{.Dir}}", "github.com/monstercameron/GoWebComponents/v5")
	module.Dir = repository
	moduleOutput, err := module.Output()
	if err != nil {
		return "", nil, fmt.Errorf("resolve GoWebComponents: %w", err)
	}
	scaffold := exec.CommandContext(ctx, "go", "run", "./tools/gwc", "scaffold",
		"-kind", "app", "-root", filepath.Dir(absAssets), "-dir", filepath.Base(absAssets),
		"-name", "Run Monitor", "-module", "codeflux.dev/codeflux/runmonitor-assets", "-no-input", "-json")
	scaffold.Dir = strings.TrimSpace(string(moduleOutput))
	if output, err := scaffold.CombinedOutput(); err != nil {
		return "", nil, fmt.Errorf("generate GWC boot shell: %w: %s", err, strings.TrimSpace(string(output)))
	}
	for _, generatedSource := range []string{"main.go", "starter_test.go", "go.mod", "go.sum"} {
		if err := os.Remove(filepath.Join(absAssets, generatedSource)); err != nil && !os.IsNotExist(err) {
			return "", nil, err
		}
	}

	goRoot := exec.CommandContext(ctx, "go", "env", "GOROOT")
	goRoot.Dir = repository
	goRootOutput, err := goRoot.Output()
	if err != nil {
		return "", nil, fmt.Errorf("resolve GOROOT: %w", err)
	}
	shim := filepath.Join(strings.TrimSpace(string(goRootOutput)), "lib", "wasm", "wasm_exec.js")
	if _, err := os.Stat(shim); err != nil {
		shim = filepath.Join(strings.TrimSpace(string(goRootOutput)), "misc", "wasm", "wasm_exec.js")
	}
	if err := copyFile(shim, filepath.Join(absAssets, "wasm_exec.js")); err != nil {
		return "", nil, err
	}
	bin := filepath.Join(absAssets, "bin")
	if err := os.MkdirAll(bin, 0o755); err != nil {
		return "", nil, err
	}
	build := exec.CommandContext(ctx, "go", "build", "-trimpath", "-o", filepath.Join(bin, "main.wasm"), "./cmd/runmonitor-client")
	build.Dir = repository
	build.Env = append(os.Environ(), "GOOS=js", "GOARCH=wasm")
	if output, err := build.CombinedOutput(); err != nil {
		return "", nil, fmt.Errorf("build monitor WASM client: %w: %s", err, strings.TrimSpace(string(output)))
	}
	shell, err := os.ReadFile(filepath.Join(absAssets, "index.html"))
	return absAssets, shell, err
}

func repositoryRootFromWorkingDirectory() (string, error) {
	directory, err := os.Getwd()
	if err != nil {
		return "", err
	}
	for {
		if _, err := os.Stat(filepath.Join(directory, "go.mod")); err == nil {
			return directory, nil
		}
		parent := filepath.Dir(directory)
		if parent == directory {
			return "", errors.New("repository root not found")
		}
		directory = parent
	}
}

func copyFile(source, destination string) error {
	in, err := os.Open(source)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(destination, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

func noStoreFile(path string) http.Handler {
	return http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if request.Method != http.MethodGet && request.Method != http.MethodHead {
			http.Error(writer, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		applyMonitorSecurityHeaders(writer.Header())
		if filepath.Ext(path) == ".wasm" {
			writer.Header().Set("Content-Type", "application/wasm")
		} else {
			writer.Header().Set("Content-Type", "text/javascript; charset=utf-8")
		}
		http.ServeFile(writer, request, path)
	})
}

func applyMonitorSecurityHeaders(header http.Header) {
	header.Set("Cache-Control", "no-store")
	header.Set("X-Content-Type-Options", "nosniff")
	header.Set("Referrer-Policy", "no-referrer")
	header.Set("Cross-Origin-Opener-Policy", "same-origin")
	header.Set("Content-Security-Policy", "default-src 'self'; connect-src 'self' ws:; script-src 'self' 'unsafe-inline' 'wasm-unsafe-eval'; style-src 'self' 'unsafe-inline'; object-src 'none'; base-uri 'none'; frame-ancestors 'none'")
}
