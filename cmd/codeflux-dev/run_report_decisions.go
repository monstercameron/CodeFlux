package main

// PIPE-168a: the run report's spine is the decision tree.
//
// The complaint this answers is not that the report was wrong; it is that the
// report dumped everything at one altitude. Rung 6's report is 7.6MB of
// per-stage evidence JSON for 1845 stage records, and the thing an operator
// actually wants from it -- what did this run DECIDE, and why did it decide it
// again 213 times -- is not written down anywhere. It has to be reconstructed
// by reading the wall. This file derives that decision stream from the durable
// rows and renders it as a tree, so the wall becomes an appendix (--full)
// rather than the front page.
//
// Read-only, and deliberately its own connection. Two choices here need
// stating because the obvious alternatives are worse:
//
//   - The reader opens the database itself, read-only, with database/sql,
//     rather than going through storage.Repositories. Every line of this tree
//     ends in a ref=<table>#<rowid> handle, and rowid is the whole point of
//     that convention (cmd/runmonitor-sanity/diagnostics.go: the identifiers
//     these tables carry run to a hundred characters, the rowid addresses the
//     same row in three). No storage API exposes rowid, and three of the five
//     tables read here have no inspection entity at all, so routing this
//     through storage would mean widening a shared, cross-lane API to serve
//     one diagnostic projection. cmd/runmonitor-sanity -- the tool that
//     defines the ref convention -- already reads this way, for this reason.
//     Nothing here writes, and there is no code path here that could: every
//     statement is a fixed SELECT with bound parameters on a mode=ro handle.
//
//   - It scopes by task, not by task AND run. That is not sloppiness. Rung 6
//     retains eighteen pipeline_stage_records rows -- stages 40 and 41 across
//     nine attempts -- whose run_id is NULL, and the report's existing reader
//     (storage.ListPipelineStagesForRun, WHERE run_id = ?) drops every one of
//     them. Today's report therefore prints "attempt 29 stages=63" and never
//     mentions atom-registration or molecule-registration, while
//     gate_failure_obligations shows both of their gates still open. A tree
//     that inherited that filter would inherit the silence. Rows not bound to
//     the selected run are counted and named in the stream's notes instead.

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"
)

const (
	// decisionDetailWidth bounds one rendered detail. The ref on the same
	// line recovers the untruncated text, which is the trade the runmonitor
	// convention exists to make: short lines, nothing lost.
	decisionDetailWidth = 96
)

// decisionKind names what sort of decision one line reports. The set is
// closed: every renderer branch is exhaustive over it, so a new kind cannot be
// added and silently render as a blank line.
type decisionKind string

// decisionRowLimit bounds each read. It is far above any observed run (rung
// 6's largest table here is 1845 rows) and exists so a corrupt or pathological
// database cannot turn a report into an unbounded read. A read that reaches it
// is reported, never silently clipped -- see noteClippedRead.
//
// It is a variable rather than a constant only so the clipping path can be
// exercised without seeding two hundred thousand rows. Nothing outside a test
// assigns to it.
var decisionRowLimit = 200000

const (
	decisionAttempt     decisionKind = "attempt"
	decisionStage       decisionKind = "stage"
	decisionGate        decisionKind = "gate"
	decisionRouted      decisionKind = "routed"
	decisionAskRaised   decisionKind = "ask-raised"
	decisionAskCleared  decisionKind = "ask-cleared"
	decisionAskOpen     decisionKind = "ask-open"
	decisionPlanning    decisionKind = "planning"
	decisionCompletion  decisionKind = "completion"
	decisionTerminal    decisionKind = "terminal"
	decisionPlanningTop decisionKind = "planning-branch"
)

// decisionEvent is one decision, at one depth, addressing one durable row.
//
// Depth carries causality rather than formatting: an attempt is depth 0, a
// verdict or a gate that fired inside it is depth 1, and the consequence that
// verdict or gate produced is depth 2. Reading the indentation is therefore
// reading the causal chain, which is the whole reason the tree replaces the
// old ASCII workflow section.
type decisionEvent struct {
	Kind    decisionKind
	Depth   int
	Attempt uint64
	// At is when the row says the decision was recorded. Zero means the row
	// carries no time, which is rendered as such and never guessed.
	At time.Time
	// Duration is meaningful only when Measured is true. An unmeasured
	// duration renders as "unmeasured", never as 0s: a stage that did not
	// time itself and a stage that took no time are different facts.
	Duration time.Duration
	Measured bool
	Subject  string
	Outcome  string
	Rung     string
	NextRung string
	Detail   string
	// Ref is the row handle (ref=<table>#<rowid>) or, for a derived line
	// that aggregates many rows rather than reporting one, the query handle
	// that produced it. The two are visibly different so a reader never
	// mistakes a summary for a record.
	Ref string
}

// decisionSummary is the final ledger: the counted shape of the run, so the
// default report closes with what the tree just showed, in totals.
type decisionSummary struct {
	Attempts        int
	StageStates     map[string]int
	GateOutcomes    map[string]int
	AsksRaised      int
	AsksDischarged  int
	AsksOpen        int
	OpenAskSubjects []string
	PlanningStates  map[string]int
	RunUnboundRows  int
}

// decisionStream is one run's decisions in causal order, plus everything the
// derivation could not establish. Notes are not decoration: a reader who
// cannot tell a complete stream from a clipped one cannot use it as evidence.
type decisionStream struct {
	TaskID string
	RunID  string
	Events []decisionEvent
	Notes  []string
	Totals decisionSummary
}

// loadDecisionStream derives one run's decision tree from its durable rows.
func loadDecisionStream(
	ctx context.Context,
	databasePath, taskID, runID string,
) (decisionStream, error) {
	if strings.TrimSpace(databasePath) == "" || strings.TrimSpace(taskID) == "" {
		return decisionStream{}, errors.New("decision stream needs a database and a task")
	}
	database, err := sql.Open("sqlite",
		"file:"+databasePath+"?mode=ro&_pragma=busy_timeout(3000)")
	if err != nil {
		return decisionStream{}, fmt.Errorf("open run database read-only: %w", err)
	}
	defer func() { _ = database.Close() }()

	stream := decisionStream{TaskID: taskID, RunID: runID, Totals: decisionSummary{
		StageStates:    map[string]int{},
		GateOutcomes:   map[string]int{},
		PlanningStates: map[string]int{},
	}}
	attempts, err := readAttemptDecisions(ctx, database, &stream)
	if err != nil {
		return decisionStream{}, err
	}
	stages, err := readStageDecisions(ctx, database, &stream)
	if err != nil {
		return decisionStream{}, err
	}
	gates, err := readGateDecisions(ctx, database, &stream)
	if err != nil {
		return decisionStream{}, err
	}
	asks, err := readAskDecisions(ctx, database, &stream)
	if err != nil {
		return decisionStream{}, err
	}
	assembleAttemptBranches(&stream, attempts, stages, gates, asks)
	if err := appendPlanningDecisions(ctx, database, &stream); err != nil {
		return decisionStream{}, err
	}
	if err := appendCompletionDecisions(ctx, database, &stream); err != nil {
		return decisionStream{}, err
	}
	return stream, nil
}

// attemptFacts is the aggregate one attempt's stage rows establish about it.
type attemptFacts struct {
	Number       uint64
	Stages       int
	States       map[string]int
	Models       []string
	Started      time.Time
	Finished     time.Time
	Measured     bool
	UnboundRows  int
	BoundToRunID bool
}

func readAttemptDecisions(
	ctx context.Context, database *sql.DB, stream *decisionStream,
) ([]attemptFacts, error) {
	rows, err := database.QueryContext(ctx,
		`SELECT attempt, state, candidate_model, run_id,
			started_at_unix_micros, finished_at_unix_micros, elapsed_measured
		 FROM pipeline_stage_records
		 WHERE task_id = ?
		 ORDER BY attempt, stage_number LIMIT ?`, stream.TaskID, decisionRowLimit)
	if err != nil {
		return nil, fmt.Errorf("read attempt shape: %w", err)
	}
	defer func() { _ = rows.Close() }()

	byAttempt := map[uint64]*attemptFacts{}
	var order []uint64
	scanned := 0
	seenModel := map[string]bool{}
	for rows.Next() {
		scanned++
		var attempt uint64
		var state, model string
		var runID sql.NullString
		var startedMicros, finishedMicros sql.NullInt64
		var measured int
		if err := rows.Scan(&attempt, &state, &model, &runID,
			&startedMicros, &finishedMicros, &measured); err != nil {
			return nil, fmt.Errorf("scan attempt shape: %w", err)
		}
		facts, known := byAttempt[attempt]
		if !known {
			facts = &attemptFacts{Number: attempt, States: map[string]int{}}
			byAttempt[attempt] = facts
			order = append(order, attempt)
		}
		facts.Stages++
		facts.States[state]++
		stream.Totals.StageStates[state]++
		if trimmed := strings.TrimSpace(model); trimmed != "" {
			key := fmt.Sprint(attempt, "\x00", trimmed)
			if !seenModel[key] {
				seenModel[key] = true
				facts.Models = append(facts.Models, trimmed)
			}
		}
		if !runID.Valid || strings.TrimSpace(runID.String) == "" {
			facts.UnboundRows++
			stream.Totals.RunUnboundRows++
		} else if runID.String == stream.RunID {
			facts.BoundToRunID = true
		}
		if startedMicros.Valid && startedMicros.Int64 > 0 {
			started := time.UnixMicro(startedMicros.Int64).UTC()
			if facts.Started.IsZero() || started.Before(facts.Started) {
				facts.Started = started
			}
		}
		if finishedMicros.Valid && finishedMicros.Int64 > 0 {
			finished := time.UnixMicro(finishedMicros.Int64).UTC()
			if finished.After(facts.Finished) {
				facts.Finished = finished
			}
		}
		if measured != 0 {
			facts.Measured = true
		}
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read attempt shape: %w", err)
	}
	noteClippedRead(stream, "pipeline_stage_records (attempt shape)", scanned)
	sort.Slice(order, func(i, j int) bool { return order[i] < order[j] })
	collected := make([]attemptFacts, 0, len(order))
	for _, attempt := range order {
		facts := byAttempt[attempt]
		sort.Strings(facts.Models)
		collected = append(collected, *facts)
	}
	stream.Totals.Attempts = len(collected)
	if stream.Totals.RunUnboundRows != 0 {
		stream.Notes = append(stream.Notes, fmt.Sprintf(
			"%d retained stage rows carry no run_id. They are included here and "+
				"marked run-unbound. The report's run-scoped reader "+
				"(storage.ListPipelineStagesForRun, WHERE run_id = ?) omits them "+
				"entirely, so --full will show fewer stages for those attempts "+
				"than this tree does.", stream.Totals.RunUnboundRows))
	}
	return collected, nil
}

// stageDecision is one non-satisfied stage verdict. Satisfied verdicts are
// counted on the attempt line and not listed: a stage that held decided
// nothing a reader needs to adjudicate, and listing 1620 of them is the
// verbosity this ticket exists to remove. The counts stay on the attempt line
// so a held stage is summarised, never absent.
type stageDecision struct {
	RowID    int64
	Attempt  uint64
	Number   uint64
	Name     string
	State    string
	Detail   string
	Duration time.Duration
	Measured bool
	At       time.Time
}

func readStageDecisions(
	ctx context.Context, database *sql.DB, stream *decisionStream,
) ([]stageDecision, error) {
	rows, err := database.QueryContext(ctx,
		`SELECT rowid, attempt, stage_number, stage_name, state,
			detail_redacted, rationale_code,
			started_at_unix_micros, finished_at_unix_micros, elapsed_measured
		 FROM pipeline_stage_records
		 WHERE task_id = ? AND state <> 'satisfied'
		 ORDER BY attempt, stage_number LIMIT ?`, stream.TaskID, decisionRowLimit)
	if err != nil {
		return nil, fmt.Errorf("read stage verdicts: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var decisions []stageDecision
	for rows.Next() {
		var decision stageDecision
		var detail, rationale sql.NullString
		var startedMicros, finishedMicros sql.NullInt64
		var measured int
		if err := rows.Scan(&decision.RowID, &decision.Attempt, &decision.Number,
			&decision.Name, &decision.State, &detail, &rationale,
			&startedMicros, &finishedMicros, &measured); err != nil {
			return nil, fmt.Errorf("scan stage verdict: %w", err)
		}
		decision.Detail = strings.TrimSpace(detail.String)
		if decision.Detail == "" {
			decision.Detail = strings.TrimSpace(rationale.String)
		}
		if startedMicros.Valid && startedMicros.Int64 > 0 {
			decision.At = time.UnixMicro(startedMicros.Int64).UTC()
		}
		if measured != 0 && startedMicros.Valid && finishedMicros.Valid {
			decision.Measured = true
			decision.Duration = time.UnixMicro(finishedMicros.Int64).
				Sub(time.UnixMicro(startedMicros.Int64))
		}
		decisions = append(decisions, decision)
	}
	noteClippedRead(stream, "pipeline_stage_records (stage verdicts)", len(decisions))
	return decisions, rows.Err()
}

// gateDecision is one routing decision: a gate fired and the router chose what
// the run does next.
type gateDecision struct {
	RowID     int64
	Attempt   uint64
	Ordinal   uint64
	Gate      string
	Outcome   string
	Rung      string
	NextRung  string
	Actor     string
	Failure   string
	Rationale string
	At        time.Time
}

func readGateDecisions(
	ctx context.Context, database *sql.DB, stream *decisionStream,
) ([]gateDecision, error) {
	rows, err := database.QueryContext(ctx,
		`SELECT transition.rowid, transition.attempt, transition.ordinal,
			transition.gate, transition.outcome, transition.rung,
			transition.next_rung, transition.routing_actor,
			transition.normalized_failure, transition.routing_rationale_redacted,
			transition.recorded_at_unix_micros
		 FROM episode_attempt_transitions AS transition
		 JOIN episodes AS episode ON episode.id = transition.episode_id
		 WHERE episode.task_id = ?
		 ORDER BY transition.attempt, transition.ordinal LIMIT ?`,
		stream.TaskID, decisionRowLimit)
	if err != nil {
		return nil, fmt.Errorf("read gate routing: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var decisions []gateDecision
	for rows.Next() {
		var decision gateDecision
		var nextRung, actor, failure, rationale sql.NullString
		var recordedMicros sql.NullInt64
		if err := rows.Scan(&decision.RowID, &decision.Attempt, &decision.Ordinal,
			&decision.Gate, &decision.Outcome, &decision.Rung, &nextRung, &actor,
			&failure, &rationale, &recordedMicros); err != nil {
			return nil, fmt.Errorf("scan gate routing: %w", err)
		}
		decision.NextRung = strings.TrimSpace(nextRung.String)
		decision.Actor = strings.TrimSpace(actor.String)
		decision.Failure = strings.TrimSpace(failure.String)
		decision.Rationale = strings.TrimSpace(rationale.String)
		if recordedMicros.Valid && recordedMicros.Int64 > 0 {
			decision.At = time.UnixMicro(recordedMicros.Int64).UTC()
		}
		stream.Totals.GateOutcomes[decision.Outcome]++
		decisions = append(decisions, decision)
	}
	noteClippedRead(stream, "episode_attempt_transitions", len(decisions))
	return decisions, rows.Err()
}

// askDecision is one gate-failure obligation: a category the run raised and
// owed an answer on. Whether it was ever cleared is the interesting half.
type askDecision struct {
	RowID    int64
	Attempt  uint64
	Identity string
	Stage    uint64
	Cause    string
	State    string
	Detail   string
	Raised   time.Time
	Settled  time.Time
}

func readAskDecisions(
	ctx context.Context, database *sql.DB, stream *decisionStream,
) ([]askDecision, error) {
	rows, err := database.QueryContext(ctx,
		`SELECT rowid, attempt, identity, stage, cause, state,
			detail_redacted, raised_at_unix_micros, settled_at_unix_micros
		 FROM gate_failure_obligations
		 WHERE task_id = ?
		 ORDER BY attempt, raised_at_unix_micros, rowid LIMIT ?`,
		stream.TaskID, decisionRowLimit)
	if err != nil {
		return nil, fmt.Errorf("read ask obligations: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var decisions []askDecision
	for rows.Next() {
		var decision askDecision
		var cause, detail sql.NullString
		var raisedMicros, settledMicros sql.NullInt64
		if err := rows.Scan(&decision.RowID, &decision.Attempt, &decision.Identity,
			&decision.Stage, &cause, &decision.State, &detail,
			&raisedMicros, &settledMicros); err != nil {
			return nil, fmt.Errorf("scan ask obligation: %w", err)
		}
		decision.Cause = strings.TrimSpace(cause.String)
		decision.Detail = strings.TrimSpace(detail.String)
		if raisedMicros.Valid && raisedMicros.Int64 > 0 {
			decision.Raised = time.UnixMicro(raisedMicros.Int64).UTC()
		}
		if settledMicros.Valid && settledMicros.Int64 > 0 {
			decision.Settled = time.UnixMicro(settledMicros.Int64).UTC()
		}
		stream.Totals.AsksRaised++
		if decision.State == "discharged" {
			stream.Totals.AsksDischarged++
		} else {
			stream.Totals.AsksOpen++
			stream.Totals.OpenAskSubjects = append(stream.Totals.OpenAskSubjects,
				fmt.Sprintf("stage %d %s (attempt %d)",
					decision.Stage, valueOrDash(decision.Cause), decision.Attempt))
		}
		decisions = append(decisions, decision)
	}
	noteClippedRead(stream, "gate_failure_obligations", len(decisions))
	return decisions, rows.Err()
}

// assembleAttemptBranches turns four flat reads into one causal tree. The
// ordering inside an attempt is the order the run actually decided in: stages
// produce verdicts, verdicts raise asks, and the router reads the resulting
// frontier and routes. Anything whose attempt has no retained stage rows is
// still emitted, under its own attempt heading, because a routing decision
// that lost its attempt is exactly the kind of record that must not vanish.
func assembleAttemptBranches(
	stream *decisionStream,
	attempts []attemptFacts,
	stages []stageDecision,
	gates []gateDecision,
	asks []askDecision,
) {
	stagesByAttempt := map[uint64][]stageDecision{}
	for _, stage := range stages {
		stagesByAttempt[stage.Attempt] = append(stagesByAttempt[stage.Attempt], stage)
	}
	gatesByAttempt := map[uint64][]gateDecision{}
	for _, gate := range gates {
		gatesByAttempt[gate.Attempt] = append(gatesByAttempt[gate.Attempt], gate)
	}
	asksByAttempt := map[uint64][]askDecision{}
	for _, ask := range asks {
		asksByAttempt[ask.Attempt] = append(asksByAttempt[ask.Attempt], ask)
	}

	known := map[uint64]bool{}
	for _, facts := range attempts {
		known[facts.Number] = true
	}
	var orphans []uint64
	for attempt := range gatesByAttempt {
		if !known[attempt] {
			orphans = append(orphans, attempt)
		}
	}
	for attempt := range asksByAttempt {
		if !known[attempt] && !containsAttempt(orphans, attempt) {
			orphans = append(orphans, attempt)
		}
	}
	sort.Slice(orphans, func(i, j int) bool { return orphans[i] < orphans[j] })
	for _, attempt := range orphans {
		attempts = append(attempts, attemptFacts{
			Number: attempt, States: map[string]int{},
		})
	}
	sort.Slice(attempts, func(i, j int) bool { return attempts[i].Number < attempts[j].Number })
	if len(orphans) != 0 {
		stream.Notes = append(stream.Notes, fmt.Sprintf(
			"%d attempts decided something without retaining any pipeline stage "+
				"row: %s. They are shown with a stage count of 0 rather than "+
				"omitted.", len(orphans), formatAttemptList(orphans)))
	}

	for _, facts := range attempts {
		stream.Events = append(stream.Events, attemptEvent(facts))
		askedHere := asksByAttempt[facts.Number]
		asksByStage := map[uint64][]askDecision{}
		for _, ask := range askedHere {
			asksByStage[ask.Stage] = append(asksByStage[ask.Stage], ask)
		}
		attachedAsks := map[int64]bool{}
		for _, stage := range stagesByAttempt[facts.Number] {
			stream.Events = append(stream.Events, stageEvent(stage))
			for _, ask := range asksByStage[stage.Number] {
				attachedAsks[ask.RowID] = true
				stream.Events = append(stream.Events, askEvents(ask, 2)...)
			}
		}
		for _, ask := range askedHere {
			if !attachedAsks[ask.RowID] {
				stream.Events = append(stream.Events, askEvents(ask, 1)...)
			}
		}
		for _, gate := range gatesByAttempt[facts.Number] {
			stream.Events = append(stream.Events, gateEvent(gate), routedEvent(gate))
		}
	}
}

func containsAttempt(attempts []uint64, wanted uint64) bool {
	for _, attempt := range attempts {
		if attempt == wanted {
			return true
		}
	}
	return false
}

func formatAttemptList(attempts []uint64) string {
	rendered := make([]string, 0, len(attempts))
	for _, attempt := range attempts {
		rendered = append(rendered, fmt.Sprintf("%d", attempt))
	}
	return strings.Join(rendered, ", ")
}

func attemptEvent(facts attemptFacts) decisionEvent {
	rung := "unrecorded"
	if len(facts.Models) != 0 {
		rung = strings.Join(facts.Models, ",")
	}
	outcome := fmt.Sprintf("%d stages", facts.Stages)
	if facts.Stages != 0 {
		outcome += fmt.Sprintf(" (ok %d, failed %d, blocked %d, skipped %d)",
			facts.States["satisfied"], facts.States["failed"],
			facts.States["blocked"],
			facts.States["skipped"]+facts.States["not-implemented"])
	}
	detail := ""
	if facts.UnboundRows != 0 {
		detail = fmt.Sprintf("%d stage rows are run-unbound", facts.UnboundRows)
	}
	event := decisionEvent{
		Kind: decisionAttempt, Depth: 0, Attempt: facts.Number,
		At: facts.Started, Subject: fmt.Sprintf("attempt %03d", facts.Number),
		Outcome: outcome, Rung: rung, Detail: detail,
		Ref: fmt.Sprintf("rows=pipeline_stage_records[attempt=%d]", facts.Number),
	}
	if facts.Measured && !facts.Started.IsZero() && facts.Finished.After(facts.Started) {
		event.Measured = true
		event.Duration = facts.Finished.Sub(facts.Started)
	}
	return event
}

func stageEvent(stage stageDecision) decisionEvent {
	return decisionEvent{
		Kind: decisionStage, Depth: 1, Attempt: stage.Attempt, At: stage.At,
		Duration: stage.Duration, Measured: stage.Measured,
		Subject: fmt.Sprintf("stage %02d %s", stage.Number, stage.Name),
		Outcome: strings.ToUpper(stage.State), Detail: stage.Detail,
		Ref: reportReference("pipeline_stage_records", stage.RowID),
	}
}

// askEvents renders one obligation as the pair of decisions it really is: the
// raise, and its fate. An obligation that was never discharged renders as an
// explicit "still open" line rather than as a raise with nothing under it,
// because absence of a clearing line is exactly the fact a reader would
// otherwise have to notice by not seeing something.
func askEvents(ask askDecision, depth int) []decisionEvent {
	raised := decisionEvent{
		Kind: decisionAskRaised, Depth: depth, Attempt: ask.Attempt, At: ask.Raised,
		Subject: fmt.Sprintf("ask %s", valueOrDash(ask.Cause)),
		Outcome: "raised", Detail: ask.Detail,
		Ref: reportReference("gate_failure_obligations", ask.RowID),
	}
	fate := decisionEvent{
		Kind: decisionAskOpen, Depth: depth + 1, Attempt: ask.Attempt,
		Subject: fmt.Sprintf("ask %s", valueOrDash(ask.Cause)),
		Outcome: "STILL OPEN",
		Detail:  "never discharged; the run ended owing this answer",
		Ref:     reportReference("gate_failure_obligations", ask.RowID),
	}
	if ask.State == "discharged" {
		fate.Kind = decisionAskCleared
		fate.Outcome = "cleared"
		fate.Detail = ""
		fate.At = ask.Settled
		if !ask.Raised.IsZero() && ask.Settled.After(ask.Raised) {
			fate.Measured = true
			fate.Duration = ask.Settled.Sub(ask.Raised)
		}
	}
	return []decisionEvent{raised, fate}
}

func gateEvent(gate gateDecision) decisionEvent {
	return decisionEvent{
		Kind: decisionGate, Depth: 1, Attempt: gate.Attempt, At: gate.At,
		Subject: fmt.Sprintf("gate %s", gate.Gate), Outcome: gate.Outcome,
		Rung: gate.Rung, NextRung: gate.NextRung, Detail: gate.Failure,
		Ref: reportReference("episode_attempt_transitions", gate.RowID),
	}
}

func routedEvent(gate gateDecision) decisionEvent {
	consequence := fmt.Sprintf("continue on %s", valueOrDash(gate.NextRung))
	if gate.NextRung != "" && gate.NextRung != gate.Rung {
		consequence = fmt.Sprintf("%s -> %s", gate.Rung, gate.NextRung)
	}
	return decisionEvent{
		Kind: decisionRouted, Depth: 2, Attempt: gate.Attempt, At: gate.At,
		Subject: fmt.Sprintf("routed by %s", valueOrDash(gate.Actor)),
		Outcome: consequence, Detail: gate.Rationale,
		Ref: reportReference("episode_attempt_transitions", gate.RowID),
	}
}

// appendPlanningDecisions adds the adaptive-planning branch. Planning turns
// are deliberately not folded into an attempt: they carry no pipeline attempt
// number, and the existing report already says so in as many words. Inventing
// an attempt for them to hang under would be the report asserting a link the
// schema does not record.
func appendPlanningDecisions(
	ctx context.Context, database *sql.DB, stream *decisionStream,
) error {
	if strings.TrimSpace(stream.RunID) == "" {
		return nil
	}
	rows, err := database.QueryContext(ctx,
		`SELECT turn.rowid, turn.phase, turn.subject, turn.state,
			turn.decode_result, turn.semantic_result, turn.model_identifier,
			turn.model_effort, turn.rejection_redacted, turn.turn_source,
			turn.created_at_unix_micros, turn.updated_at_unix_micros
		 FROM planning_phase_turns AS turn
		 JOIN planning_graphs AS graph ON graph.id = turn.graph_id
		 WHERE graph.run_id = ?
		 ORDER BY turn.created_at_unix_micros, turn.rowid LIMIT ?`,
		stream.RunID, decisionRowLimit)
	if err != nil {
		return fmt.Errorf("read planning turns: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var turns []decisionEvent
	for rows.Next() {
		var rowID int64
		var phase, subject, state string
		var decode, semantic, model, effort, rejection, source sql.NullString
		var createdMicros, updatedMicros sql.NullInt64
		if err := rows.Scan(&rowID, &phase, &subject, &state, &decode, &semantic,
			&model, &effort, &rejection, &source,
			&createdMicros, &updatedMicros); err != nil {
			return fmt.Errorf("scan planning turn: %w", err)
		}
		stream.Totals.PlanningStates[state]++
		rung := strings.TrimSpace(model.String)
		if rung == "" {
			rung = strings.TrimSpace(source.String)
		}
		if trimmedEffort := strings.TrimSpace(effort.String); trimmedEffort != "" {
			rung = strings.TrimSpace(rung + ":" + trimmedEffort)
		}
		detail := strings.TrimSpace(rejection.String)
		verdicts := fmt.Sprintf("decode=%s semantic=%s",
			valueOrDash(strings.TrimSpace(decode.String)),
			valueOrDash(strings.TrimSpace(semantic.String)))
		if detail == "" {
			detail = verdicts
		} else {
			detail = verdicts + "; " + detail
		}
		event := decisionEvent{
			Kind: decisionPlanning, Depth: 1, At: reportMicroTime(createdMicros),
			Subject: fmt.Sprintf("planning %s: %s", phase, subject),
			Outcome: strings.ToUpper(state), Rung: rung, Detail: detail,
			Ref: reportReference("planning_phase_turns", rowID),
		}
		if createdMicros.Valid && updatedMicros.Valid &&
			updatedMicros.Int64 > createdMicros.Int64 {
			event.Measured = true
			event.Duration = time.UnixMicro(updatedMicros.Int64).
				Sub(time.UnixMicro(createdMicros.Int64))
		}
		turns = append(turns, event)
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("read planning turns: %w", err)
	}
	noteClippedRead(stream, "planning_phase_turns", len(turns))
	if len(turns) == 0 {
		return nil
	}
	stream.Events = append(stream.Events, decisionEvent{
		Kind: decisionPlanningTop, Depth: 0,
		Subject: "adaptive planning", Outcome: fmt.Sprintf("%d turns", len(turns)),
		Detail: "not pipeline attempts; the schema records no attempt for these",
		Ref:    "rows=planning_phase_turns[run]",
	})
	stream.Events = append(stream.Events, turns...)
	return nil
}

func appendCompletionDecisions(
	ctx context.Context, database *sql.DB, stream *decisionStream,
) error {
	rows, err := database.QueryContext(ctx,
		`SELECT rowid, revision, diff_sha256, implementation_complete,
			validation_complete, created_at_unix_micros
		 FROM completion_candidates
		 WHERE task_id = ?
		 ORDER BY created_at_unix_micros, rowid LIMIT ?`,
		stream.TaskID, decisionRowLimit)
	if err != nil {
		return fmt.Errorf("read completion candidates: %w", err)
	}
	defer func() { _ = rows.Close() }()

	candidates := 0
	for rows.Next() {
		candidates++
		var rowID int64
		var revision uint64
		var diffSHA sql.NullString
		var implementationComplete, validationComplete int
		var createdMicros sql.NullInt64
		if err := rows.Scan(&rowID, &revision, &diffSHA,
			&implementationComplete, &validationComplete, &createdMicros); err != nil {
			return fmt.Errorf("scan completion candidate: %w", err)
		}
		stream.Events = append(stream.Events, decisionEvent{
			Kind: decisionCompletion, Depth: 0, At: reportMicroTime(createdMicros),
			Subject: "completion candidate",
			Outcome: fmt.Sprintf("revision %d", revision),
			Detail: fmt.Sprintf("implementation-complete=%t validation-complete=%t diff-sha256=%s",
				implementationComplete != 0, validationComplete != 0,
				valueOrDash(strings.TrimSpace(diffSHA.String))),
			Ref: reportReference("completion_candidates", rowID),
		})
	}
	noteClippedRead(stream, "completion_candidates", candidates)
	return rows.Err()
}

// noteClippedRead records that one read returned as many rows as the limit
// allows.
//
// A read that came back exactly at the limit is a read that probably left rows
// behind: the stream is then a prefix of what the database holds, and every
// total derived from it undercounts. That is precisely the state this file
// says a reader must be able to detect -- "a reader who cannot tell a complete
// stream from a clipped one cannot use it as evidence" -- so the detection has
// to be code rather than a comment describing code.
//
// It cannot distinguish a clipped read from one that happened to hold exactly
// the limit, and does not try. Announcing a complete read as possibly-clipped
// costs one note; announcing a clipped read as complete costs the report its
// standing as evidence, which is not a trade worth making for a case this rare.
func noteClippedRead(stream *decisionStream, source string, rows int) {
	if rows < decisionRowLimit {
		return
	}
	stream.Notes = append(stream.Notes, fmt.Sprintf(
		"the read of %s returned %d rows, the row limit this report will load, "+
			"so the decisions below are a prefix of what the database holds "+
			"and every total under them undercounts.", source, rows))
}

func reportMicroTime(micros sql.NullInt64) time.Time {
	if !micros.Valid || micros.Int64 <= 0 {
		return time.Time{}
	}
	return time.UnixMicro(micros.Int64).UTC()
}

// reportReference is the runmonitor handle: the row this line came from, in a
// form -ref reads back.
func reportReference(table string, rowID int64) string {
	return fmt.Sprintf("ref=%s#%d", table, rowID)
}
