package main

import (
	"database/sql"
	"fmt"
	"sort"
	"strings"
	"time"
)

// diagnostics reads the four record families that decide what actually
// happened to a run and turns each new one into a narration record. The
// browser surface projects the flow; these tables carry the reasons, and a
// reader following the progress stream cannot open the database to get them:
//
//   - planning_phase_turns: the adaptive cascade, phase by phase, with the
//     rejection text when a phase is refused. Every recent planner diagnosis
//     started here.
//   - provider_request_attempts: the model transport, one turn at a time with
//     its duration and end state. Provider weather dominates wall clock and
//     appears nowhere in the event stream.
//   - validations: gate outcomes with their redacted summary.
//   - runs: the run's own state. Terminal state is what decides resume
//     against relaunch, and it is not an event.
//
// Only *_redacted and structural columns are read. Prompts, replies, and
// payload blobs are never narrated: the stream is a durable log file, and
// the redacted columns exist precisely so a reader gets the fact without the
// content.
type diagnostics struct {
	// marks remember what has already been narrated per family, keyed by row
	// identity, holding the variant last seen. A row that is updated -- a
	// planning turn moving from dispatched to rejected, a provider attempt
	// moving from running to failed -- narrates again; an unchanged row on
	// the next poll does not.
	marks map[string]map[string]string
	// watermarks bound each read to rows touched since the last poll, so a
	// long run does not re-read its whole history every second.
	watermarks map[string]int64
	// missing remembers families this database does not have, so a run that
	// predates a table is reported once rather than every poll.
	missing map[string]bool
	// passedGates is how many gates have held. Passing gates are the bulk of
	// the validation rows and the least informative line in the stream -- one
	// rung recorded fifty-five of them, all identical in shape -- so they are
	// carried as a count with a query that names them, while anything that did
	// not pass is narrated in full.
	passedGates int
}

// record is one narration line waiting to be written: the moment it
// describes, its tag, and its detail.
type record struct {
	at     time.Time
	tag    string
	detail string
}

func newDiagnostics() *diagnostics {
	return &diagnostics{
		marks:      map[string]map[string]string{},
		watermarks: map[string]int64{},
		missing:    map[string]bool{},
	}
}

// poll returns every diagnostic record that is new since the last call, in
// the order a reader wants them: the run's own state first, then the
// planning cascade, the transport underneath it, and the gates it produced.
// Query failures are returned as errors for the caller to log; they never
// stop the other families, because one absent table must not blind the rest.
func (d *diagnostics) poll(db *sql.DB) ([]record, []error) {
	var records []record
	var problems []error
	for _, family := range []struct {
		name string
		read func(*sql.DB) ([]record, error)
	}{
		{"runs", d.readRunState},
		{"planning_phase_turns", d.readPlanningTurns},
		{"provider_request_attempts", d.readProviderAttempts},
		{"validations", d.readValidations},
	} {
		if d.missing[family.name] {
			continue
		}
		present, err := d.tablePresent(db, family.name)
		if err != nil {
			problems = append(problems, err)
			continue
		}
		if !present {
			d.missing[family.name] = true
			records = append(records, record{
				at: time.Now(), tag: "absent",
				detail: fmt.Sprintf("%s is not in this run's database; those facts will not appear in this stream", family.name),
			})
			continue
		}
		found, err := family.read(db)
		if err != nil {
			problems = append(problems, fmt.Errorf("%s: %w", family.name, err))
			continue
		}
		records = append(records, found...)
	}
	// Ordered by the moment each record describes, not by which table it came
	// from: a reader reconstructing what happened wants one timeline, and the
	// families are only an implementation detail of where the facts live.
	sort.SliceStable(records, func(a, b int) bool { return records[a].at.Before(records[b].at) })
	return records, problems
}

func (d *diagnostics) tablePresent(db *sql.DB, table string) (bool, error) {
	var present int
	if err := db.QueryRow(
		`SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name=?`, table,
	).Scan(&present); err != nil {
		return false, fmt.Errorf("look up %s: %w", table, err)
	}
	return present > 0, nil
}

// changed reports whether this row's variant is new, and remembers it. The
// watermark advances to the newest row the family has seen so the next read
// starts there.
func (d *diagnostics) changed(family, identity, variant string, stamp int64) bool {
	seen, ok := d.marks[family]
	if !ok {
		seen = map[string]string{}
		d.marks[family] = seen
	}
	if stamp > d.watermarks[family] {
		d.watermarks[family] = stamp
	}
	if seen[identity] == variant {
		return false
	}
	seen[identity] = variant
	return true
}

// readRunState narrates the run's lifecycle. `paused` and `recovery-required`
// are resumable and `failed` is not, which is the whole resume-or-relaunch
// decision, so the state is narrated with the attempt it belongs to.
func (d *diagnostics) readRunState(db *sql.DB) ([]record, error) {
	rows, err := db.Query(`
		SELECT rowid, id, state, attempt, updated_at_unix_micros
		  FROM runs
		 WHERE updated_at_unix_micros >= ?
		 ORDER BY updated_at_unix_micros ASC
		 LIMIT 200`, d.watermarks["runs"])
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var records []record
	for rows.Next() {
		var id, state string
		var handle, attempt uint64
		var updated int64
		if err := rows.Scan(&handle, &id, &state, &attempt, &updated); err != nil {
			return nil, err
		}
		if !d.changed("runs", id, state, updated) {
			continue
		}
		records = append(records, record{
			at: time.UnixMicro(updated), tag: "run",
			detail: fmt.Sprintf("state=%s attempt=%d%s %s", state, attempt, resumability(state),
				reference("runs", handle)),
		})
	}
	return records, rows.Err()
}

// resumability spells out what a run state means for the next action rather
// than leaving a reader to remember the table.
func resumability(state string) string {
	switch state {
	case "paused", "recovery-required":
		return " (resumable: continue this root, do not relaunch)"
	case "failed":
		return " (not resumable: no write authority; relaunch)"
	case "completed":
		return " (terminal: drill the floor)"
	case "cancelled":
		return " (terminal: stopped by the operator or a cap)"
	}
	return ""
}

// readPlanningTurns narrates the adaptive cascade. Phase, subject, and the
// two acceptance verdicts are the shape of a planning failure; the rejection
// text is the repair instruction the next turn will be given, so it is
// carried in full up to the record bound rather than summarized away.
func (d *diagnostics) readPlanningTurns(db *sql.DB) ([]record, error) {
	rows, err := db.Query(`
		SELECT rowid, id, phase, subject, state,
		       COALESCE(decode_result, ''), COALESCE(semantic_result, ''),
		       COALESCE(accepted_revision, 0), COALESCE(model_identifier, ''),
		       COALESCE(model_effort, ''), COALESCE(turn_source, ''),
		       COALESCE(rejection_redacted, ''),
		       COALESCE(updated_at_unix_micros, created_at_unix_micros)
		  FROM planning_phase_turns
		 WHERE COALESCE(updated_at_unix_micros, created_at_unix_micros) >= ?
		 ORDER BY COALESCE(updated_at_unix_micros, created_at_unix_micros) ASC
		 LIMIT 200`, d.watermarks["planning_phase_turns"])
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var records []record
	for rows.Next() {
		var id, phase, subject, state, decode, semantic, model, effort, source, rejection string
		var revision, handle uint64
		var updated int64
		if err := rows.Scan(&handle, &id, &phase, &subject, &state, &decode, &semantic,
			&revision, &model, &effort, &source, &rejection, &updated); err != nil {
			return nil, err
		}
		if !d.changed("planning_phase_turns", id, state+"/"+decode+"/"+semantic, updated) {
			continue
		}
		detail := fmt.Sprintf("%s/%s state=%s decode=%s semantic=%s rev=%s model=%s effort=%s source=%s",
			phase, orNone(subject), orNone(state), orNone(decode), orNone(semantic),
			revisionOrNone(revision), orNone(model), orNone(effort), orNone(source))
		detail += " " + reference("planning_phase_turns", handle)
		if trimmed := strings.TrimSpace(rejection); trimmed != "" {
			detail += " rejection: " + trimmed
		}
		records = append(records, record{
			at: time.UnixMicro(updated), tag: "phase",
			detail: truncateActivitySummary(detail, 400),
		})
	}
	return records, rows.Err()
}

// readProviderAttempts narrates the model transport one attempt at a time:
// how long each turn ran, and how it ended. Duration is the signal a reader
// can actually use -- on the codex-exec transport a whole rung's attempts
// record no first response at all, because it shells out to a CLI rather
// than streaming, so a turn's length and its end state are what separate
// provider weather from a harness defect.
func (d *diagnostics) readProviderAttempts(db *sql.DB) ([]record, error) {
	rows, err := db.Query(`
		SELECT rowid, id, attempt_number, state, COALESCE(error_class, ''),
		       retryable, partial_stream_observed,
		       COALESCE(started_at_unix_micros, 0),
		       COALESCE(first_response_at_unix_micros, 0),
		       COALESCE(completed_at_unix_micros, 0),
		       updated_at_unix_micros
		  FROM provider_request_attempts
		 WHERE updated_at_unix_micros >= ?
		 ORDER BY updated_at_unix_micros ASC
		 LIMIT 500`, d.watermarks["provider_request_attempts"])
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var records []record
	for rows.Next() {
		var id, state, errorClass string
		var handle, attempt uint64
		var retryable, partial int
		var started, firstResponse, completed, updated int64
		if err := rows.Scan(&handle, &id, &attempt, &state, &errorClass, &retryable, &partial,
			&started, &firstResponse, &completed, &updated); err != nil {
			return nil, err
		}
		if !d.changed("provider_request_attempts", id, state, updated) {
			continue
		}
		detail := fmt.Sprintf("attempt=%d state=%s", attempt, state)
		if strings.TrimSpace(errorClass) != "" {
			detail += " error=" + errorClass
		}
		if state != "succeeded" {
			detail += fmt.Sprintf(" retryable=%t partial-stream=%t", retryable != 0, partial != 0)
		}
		detail += " " + attemptTiming(started, firstResponse, completed) +
			" " + reference("provider_request_attempts", handle)
		records = append(records, record{
			at: time.UnixMicro(updated), tag: "provider", detail: detail,
		})
	}
	return records, rows.Err()
}

// attemptTiming describes how long an attempt ran, and how quickly it first
// answered when the transport records that at all. A transport that never
// writes a first response -- codex-exec does not -- must produce no
// first-byte claim rather than "never", which would read as a dead stream on
// every successful turn.
func attemptTiming(started, firstResponse, completed int64) string {
	if started == 0 {
		return "timing=unrecorded"
	}
	begin := time.UnixMicro(started)
	timing := ""
	if firstResponse != 0 {
		timing = "first-byte=" + time.UnixMicro(firstResponse).Sub(begin).Round(time.Millisecond).String() + " "
	}
	if completed == 0 {
		return timing + "total=still-running"
	}
	return timing + "total=" + time.UnixMicro(completed).Sub(begin).Round(time.Millisecond).String()
}

// readValidations narrates gate outcomes. Anything that did not pass is a
// line of its own, with severity, because an advisory failure and a blocking
// failure are different facts and a reader deciding whether a rung is really
// green needs the difference. Gates that held are carried as a running count
// with the query that names them: fifty-five identical passes are the
// stream's largest family and its smallest signal.
func (d *diagnostics) readValidations(db *sql.DB) ([]record, error) {
	rows, err := db.Query(`
		SELECT rowid, id, COALESCE(profile_name, ''), state, COALESCE(severity, ''),
		       COALESCE(summary_redacted, ''), updated_at_unix_micros
		  FROM validations
		 WHERE updated_at_unix_micros >= ?
		 ORDER BY updated_at_unix_micros ASC
		 LIMIT 500`, d.watermarks["validations"])
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var records []record
	held := d.passedGates
	passedAt := time.Now()
	for rows.Next() {
		var id, profile, state, severity, summary string
		var handle uint64
		var updated int64
		if err := rows.Scan(&handle, &id, &profile, &state, &severity, &summary, &updated); err != nil {
			return nil, err
		}
		if !d.changed("validations", id, state, updated) {
			continue
		}
		if state == "passed" {
			d.passedGates++
			passedAt = time.UnixMicro(updated)
			continue
		}
		detail := fmt.Sprintf("%s state=%s severity=%s %s%s",
			orNone(profile), orNone(state), orNone(severity),
			reference("validations", handle), detailSuffix(summary))
		records = append(records, record{
			at: time.UnixMicro(updated), tag: "gate",
			detail: truncateActivitySummary(detail, 300),
		})
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if d.passedGates > held {
		records = append(records, record{
			at: passedAt, tag: "gates",
			detail: fmt.Sprintf("held=%d (names: SELECT profile_name, summary_redacted FROM validations WHERE state='passed')",
				d.passedGates),
		})
	}
	return records, nil
}

// reference is the compact handle that turns a narrated line back into the
// whole row. SQLite gives every one of these tables an integer rowid, which
// is an order of magnitude shorter than the identifiers they carry -- a
// planning turn's own id runs to ninety characters -- and it addresses the
// row exactly. It is what lets these lines stay short without the detail
// being lost: what is cut is a query away, and the line says which query.
func reference(table string, handle uint64) string {
	return fmt.Sprintf("ref=%s#%d", table, handle)
}

func revisionOrNone(revision uint64) string {
	if revision == 0 {
		return "-"
	}
	return fmt.Sprint(revision)
}
