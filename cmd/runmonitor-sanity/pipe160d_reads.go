package main

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"sort"
	"time"

	"codeflux.dev/codeflux/internal/pipeline"
	"codeflux.dev/codeflux/web/frontend/runmonitor"
)

// PIPE-160d read side. Four structures the campaign made durable, pulled from
// the observed run's database over the same read-only connection and the same
// 750ms poll as everything else on this surface.
//
// Every read here obeys three rules.
//
// POST-COMMIT ONLY. The connection is mode=ro and sees committed rows. The
// queued writer batches at 250ms, comfortably inside the poll interval, so
// these reads inherit the staleness bound the monitor already had and do not
// widen it.
//
// ABSENT IS NOT BROKEN. Retained ladder databases span a hundred migrations;
// virtual_outputs arrived at 105 and gate_failure_obligations at 87, so a
// perfectly readable older run simply has no such table. Each read looks the
// table up in sqlite_master first, exactly as runReviewMetadata does, so a
// missing table reports "this run predates the fact" while a genuine failure
// still reports as a failure. Treating every error as absence would hide an
// unreadable database behind a tidy empty panel.
//
// BOUNDED. Every listing has a LIMIT. This runs every 750ms against a
// database a live harness is writing to, and an unbounded scan on that path
// is the monitor becoming the thing it watches.

// maximumListedObligations bounds the outstanding-obligation listing. The
// COUNT is exact regardless; this bounds only how many get their own line,
// because the number is the signal and the roster is the detail.
const maximumListedObligations = 25

// maximumListedVirtualOutputs bounds the virtual-output listing for the same
// reason.
const maximumListedVirtualOutputs = 50

// maximumScannedPlanningRejections bounds the rejection scan. The breaker
// trips in single digits, so a window this size cannot miss a live streak,
// and a run with thousands of rejected turns has a different problem.
const maximumScannedPlanningRejections = 500

// tablePresent distinguishes a table that does not exist from a query that
// failed. Both look like an error at the call site otherwise, and only one of
// them is one.
func tablePresent(db *sql.DB, name string) (bool, error) {
	var count int
	if err := db.QueryRow(
		`SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name=?`, name,
	).Scan(&count); err != nil {
		return false, fmt.Errorf("look up %s: %w", name, err)
	}
	return count > 0, nil
}

// stageEnvelopes reads the typed evidence envelope and the disclosure
// availability for the newest row of every stage.
//
// The evidence map is handed to pipeline.ParseStageEvidence and never
// interpreted here. That is the point of the typed envelope: one parser owns
// the vocabulary, and a second reader picking keys out of the raw JSON is how
// the 544 ad-hoc keys the envelope replaced came about in the first place.
// Vocabulary violations are counted and surfaced rather than dropped, because
// a stage whose evidence does not typecheck must not render as clean.
func (w *watchScan) stageEnvelopes() (
	map[string]runmonitor.StageEvidenceView,
	map[string]runmonitor.StageDisclosure,
	error,
) {
	rows, err := w.db.Query(`
		SELECT record.stage_name, record.evidence_json, record.rationale_code,
		       record.decision_actor, record.decision_rationale_redacted
		  FROM pipeline_stage_records record
		  JOIN (SELECT stage_number, MAX(attempt) AS attempt
		          FROM pipeline_stage_records GROUP BY stage_number) latest
		    ON latest.stage_number = record.stage_number
		   AND latest.attempt = record.attempt
		 ORDER BY record.stage_number ASC`)
	if err != nil {
		return nil, nil, fmt.Errorf("query stage evidence: %w", err)
	}
	defer rows.Close()

	evidence := map[string]runmonitor.StageEvidenceView{}
	disclosure := map[string]runmonitor.StageDisclosure{}
	for rows.Next() {
		var name, evidenceJSON, rationaleCode, actor, rationale string
		if err := rows.Scan(&name, &evidenceJSON, &rationaleCode, &actor, &rationale); err != nil {
			return nil, nil, err
		}
		evidence[name] = parseStageEvidenceView(evidenceJSON)
		disclosure[name] = runmonitor.StageDisclosure{
			RationaleAvailable: runmonitor.RationaleIsAvailable(rationaleCode, actor) && rationale != "",
			RationaleCode:      rationaleCode,
			RationaleActor:     actor,
			LogAvailable:       rationale != "",
		}
	}
	if err := rows.Err(); err != nil {
		return nil, nil, err
	}
	return evidence, disclosure, nil
}

// parseStageEvidenceView flattens one stage's evidence_json through the typed
// envelope.
//
// A row whose evidence is not a JSON object is reported as unparsed rather
// than as empty evidence. The two are different facts and the surface renders
// them differently: unparsed says the monitor could not read it, empty says
// the stage recorded nothing.
func parseStageEvidenceView(raw string) runmonitor.StageEvidenceView {
	if raw == "" {
		return runmonitor.StageEvidenceView{}
	}
	var flat map[string]any
	if err := json.Unmarshal([]byte(raw), &flat); err != nil || flat == nil {
		return runmonitor.StageEvidenceView{}
	}
	parsed, violations := pipeline.ParseStageEvidence(flat)
	view := runmonitor.StageEvidenceView{
		Parsed:     true,
		Violations: len(violations),
	}
	if parsed.Population != nil {
		view.PopulationPresent = true
		view.PopulationSubject = parsed.Population.Subject
		view.PopulationExamined = parsed.Population.Examined
		view.PopulationDerivation = string(parsed.Population.Derivation)
	}
	if parsed.Skip != nil {
		view.SkipAuthority = string(parsed.Skip.Authority)
		view.SkipPopulation = parsed.Skip.Population
	}
	if parsed.Claims != nil {
		view.Measured = append([]string(nil), parsed.Claims.Measured...)
		view.Unmeasured = append([]string(nil), parsed.Claims.Unmeasured...)
	}
	return view
}

// gateObligations reads the raised-versus-discharged standing.
//
// Raised is every obligation the run recorded, discharged or not, so the
// panel can say what proportion was settled rather than only what is left.
func (w *watchScan) gateObligations() (runmonitor.ObligationLedger, error) {
	present, err := tablePresent(w.db, "gate_failure_obligations")
	if err != nil {
		return runmonitor.ObligationLedger{}, err
	}
	if !present {
		return runmonitor.ObligationLedger{}, nil
	}
	ledger := runmonitor.ObligationLedger{Read: true}
	if err := w.db.QueryRow(`
		SELECT COUNT(*),
		       COALESCE(SUM(CASE WHEN state = 'discharged' THEN 1 ELSE 0 END), 0)
		  FROM gate_failure_obligations`,
	).Scan(&ledger.Raised, &ledger.Discharged); err != nil {
		return runmonitor.ObligationLedger{}, fmt.Errorf("count gate obligations: %w", err)
	}
	rows, err := w.db.Query(`
		SELECT rowid, identity, stage, attempt, cause, raised_at_unix_micros
		  FROM gate_failure_obligations
		 WHERE state = 'open'
		 ORDER BY raised_at_unix_micros ASC, rowid ASC
		 LIMIT ?`, maximumListedObligations)
	if err != nil {
		return runmonitor.ObligationLedger{}, fmt.Errorf("list open gate obligations: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var handle uint64
		var identity, cause string
		var stage, attempt int64
		var raised int64
		if err := rows.Scan(&handle, &identity, &stage, &attempt, &cause, &raised); err != nil {
			return runmonitor.ObligationLedger{}, err
		}
		ledger.Outstanding = append(ledger.Outstanding, runmonitor.ObligationView{
			Identity: identity,
			Stage:    pipeline.Number(stage),
			Attempt:  uint32(attempt),
			Cause:    cause,
			RaisedAt: time.UnixMicro(raised),
			Ref:      reference("gate_failure_obligations", handle),
		})
	}
	if err := rows.Err(); err != nil {
		return runmonitor.ObligationLedger{}, err
	}
	return ledger, nil
}

// planningRejectionStreak counts the identical-rejection breaker's state.
//
// The normalization is the breaker's own: attempt counters are the only part
// of an unchanged rejection that changes, so digits are removed before two
// rejections are compared. It is reimplemented here rather than imported
// because digitFreePlanningRejection is unexported in internal/coordinator,
// and this read must not be a reason to widen that package's surface. The
// rule is four lines and is asserted against the same fixtures.
//
// Only counts leave this function. The rejection text is read, compared, and
// discarded.
func (w *watchScan) planningRejectionStreak() (runmonitor.PlanningRejectionStreak, error) {
	present, err := tablePresent(w.db, "planning_phase_turns")
	if err != nil {
		return runmonitor.PlanningRejectionStreak{}, err
	}
	if !present {
		return runmonitor.PlanningRejectionStreak{}, nil
	}
	rows, err := w.db.Query(`
		SELECT COALESCE(rejection_redacted, '')
		  FROM planning_phase_turns
		 WHERE state = 'rejected' AND rejection_redacted IS NOT NULL
		 ORDER BY created_at_unix_micros ASC
		 LIMIT ?`, maximumScannedPlanningRejections)
	if err != nil {
		return runmonitor.PlanningRejectionStreak{}, fmt.Errorf("list planning rejections: %w", err)
	}
	defer rows.Close()
	var normalized []string
	for rows.Next() {
		var rejection string
		if err := rows.Scan(&rejection); err != nil {
			return runmonitor.PlanningRejectionStreak{}, err
		}
		if rejection == "" {
			continue
		}
		normalized = append(normalized, digitFreeRejection(rejection))
	}
	if err := rows.Err(); err != nil {
		return runmonitor.PlanningRejectionStreak{}, err
	}
	return summarizeRejectionStreak(normalized), nil
}

// digitFreeRejection mirrors the coordinator's own normalization for the
// identical-rejection breaker: strip digits, keep everything else, so two
// rejections that differ only by an attempt counter compare equal and two
// genuinely different ones never collapse into one.
func digitFreeRejection(report string) string {
	out := make([]rune, 0, len(report))
	for _, character := range report {
		if character < '0' || character > '9' {
			out = append(out, character)
		}
	}
	return string(out)
}

// summarizeRejectionStreak turns normalized rejections, oldest first, into
// the counts the panel renders.
//
// Streak is the CURRENT trailing run, not the longest ever seen: it is the
// number the breaker is counting toward its threshold right now, and a
// historical streak that a different rejection has already broken says
// nothing about whether the planner is stuck at this moment.
func summarizeRejectionStreak(normalized []string) runmonitor.PlanningRejectionStreak {
	streak := runmonitor.PlanningRejectionStreak{
		Read:       true,
		Rejections: len(normalized),
	}
	distinct := make(map[string]struct{}, len(normalized))
	for _, rejection := range normalized {
		distinct[rejection] = struct{}{}
	}
	streak.Distinct = len(distinct)
	for i := len(normalized) - 1; i >= 0; i-- {
		if normalized[i] != normalized[len(normalized)-1] {
			break
		}
		streak.Streak++
	}
	return streak
}

// virtualOutputs lists what the run produced as rows rather than files.
//
// Listing only: this reads the classification table and never touches
// artifacts.sanitized_content, so a listing costs nothing proportional to the
// bytes. Materialized is left false because listing an output is not writing
// it, which is the entire premise of PIPE-169.
func (w *watchScan) virtualOutputs() ([]runmonitor.VirtualOutputView, bool, error) {
	present, err := tablePresent(w.db, "virtual_outputs")
	if err != nil {
		return nil, false, err
	}
	if !present {
		return nil, false, nil
	}
	rows, err := w.db.Query(`
		SELECT ref, kind, name, size_bytes, created_at_unix_micros
		  FROM virtual_outputs
		 ORDER BY created_at_unix_micros DESC, ref
		 LIMIT ?`, maximumListedVirtualOutputs)
	if err != nil {
		return nil, false, fmt.Errorf("list virtual outputs: %w", err)
	}
	defer rows.Close()
	var outputs []runmonitor.VirtualOutputView
	for rows.Next() {
		var ref, kind, name string
		var size, created int64
		if err := rows.Scan(&ref, &kind, &name, &size, &created); err != nil {
			return nil, false, err
		}
		outputs = append(outputs, runmonitor.VirtualOutputView{
			Ref:       ref,
			Kind:      kind,
			Name:      name,
			SizeBytes: size,
			CreatedAt: time.UnixMicro(created).UTC(),
		})
	}
	if err := rows.Err(); err != nil {
		return nil, false, err
	}
	sort.SliceStable(outputs, func(a, b int) bool {
		return outputs[a].CreatedAt.After(outputs[b].CreatedAt)
	})
	return outputs, true, nil
}
