package main

// PIPE-168a acceptance. These tests pin the two properties the operator
// directive actually asked for -- that the default report is legible, and that
// nothing it stops printing has been lost -- plus the one defect the
// derivation was built to stop repeating.

import (
	"bytes"
	"context"
	"database/sql"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"codeflux.dev/codeflux/internal/buildinfo"
	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/pipeline"
	"codeflux.dev/codeflux/internal/storage"
)

const (
	decisionFixtureTask = "tsk_019fe947-6420-7888-93b5-058d8e0a1594"
	decisionFixtureRun  = "run_019fe947-6420-7999-93b5-058d8e0a1595"
	decisionFixtureBase = int64(1787000000000000)
)

// newDecisionFixtureDatabase builds a migrated database and writes one run's
// worth of decision rows into it.
//
// The rows go in through a second, write-enabled connection with foreign keys
// off rather than through storage's repositories. That is deliberate and
// bounded: the shapes under test are pipeline stage records, attempt
// transitions, obligations, planning turns and a completion candidate, and
// reaching all five through the real write paths would mean standing up
// projects, repositories, plans, budgets and approvals for a test whose
// subject is a read-only projection. The schema is the real migrated schema,
// so every CHECK constraint on these tables still has to be satisfied by the
// fixture -- which is the part that keeps the fixture honest.
func newDecisionFixtureDatabase(t *testing.T) string {
	t.Helper()
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "codeflux.sqlite3")
	database, err := storage.Open(ctx, storage.OpenOptions{Path: path})
	if err != nil {
		t.Fatalf("open fixture database: %v", err)
	}
	if _, err := database.Migrate(ctx, storage.MigrationOptions{
		ApplicationVersion: buildinfo.Current().Version,
		BackupDirectory:    filepath.Join(filepath.Dir(path), "backups"),
	}); err != nil {
		t.Fatalf("migrate fixture database: %v", err)
	}
	if err := database.Close(ctx); err != nil {
		t.Fatalf("close fixture database: %v", err)
	}

	writer, err := sql.Open("sqlite", "file:"+path+"?_pragma=foreign_keys(0)")
	if err != nil {
		t.Fatalf("open fixture writer: %v", err)
	}
	defer func() { _ = writer.Close() }()
	for _, statement := range decisionFixtureStatements() {
		if _, err := writer.ExecContext(ctx, statement); err != nil {
			t.Fatalf("seed fixture row: %v\n%s", err, statement)
		}
	}
	return path
}

func decisionFixtureStatements() []string {
	stage := func(
		attempt, number int, name, state, detail string,
		runBound bool, startOffset, endOffset int64,
	) string {
		runValue := "'" + decisionFixtureRun + "'"
		if !runBound {
			runValue = "NULL"
		}
		return fmt.Sprintf(
			`INSERT INTO pipeline_stage_records
				(id, task_id, run_id, attempt, stage_number, stage_name, state,
				 gate_redacted, detail_redacted, evidence_json,
				 started_at_unix_micros, finished_at_unix_micros,
				 elapsed_measured, candidate_model)
			 VALUES ('stage:%d:%d', '%s', %s, %d, %d, '%s', '%s',
				 'gate', '%s', '{}', %d, %d, 1, 'gpt-5.6-terra:low')`,
			attempt, number, decisionFixtureTask, runValue, attempt, number,
			name, state, detail,
			decisionFixtureBase+startOffset, decisionFixtureBase+endOffset)
	}
	return []string{
		// Attempt 1: everything held. One line, no children.
		stage(1, 1, "instructions", "satisfied", "", true, 0, 1_000_000),
		stage(1, 2, "clarification", "satisfied", "", true, 1_000_000, 2_000_000),
		// Attempt 2: two verdicts that did not hold, one of them carrying an
		// obligation that was later cleared, plus a run-unbound row.
		stage(2, 12, "atom-fuzz", "failed", "no fuzz target was written",
			true, 10_000_000, 11_000_000),
		stage(2, 13, "atom-mutation", "blocked", "requires 12, which failed",
			true, 11_000_000, 11_500_000),
		stage(2, 40, "atom-registration", "skipped", "no atom reached the registry",
			false, 12_000_000, 12_100_000),

		// episodes_task_boundary refuses an episode whose project and
		// repository do not match its task's, so the fixture has to state that
		// identity rather than assert an episode into existence beside it.
		fmt.Sprintf(
			`INSERT INTO threads
				(id, project_id, repository_id, title,
				 created_at_unix_micros, updated_at_unix_micros)
			 VALUES ('thr_fixture', 'prj_fixture', 'rep_fixture', 'fixture thread',
				 %d, %d)`,
			decisionFixtureBase, decisionFixtureBase),
		fmt.Sprintf(
			`INSERT INTO tasks
				(id, thread_id, repository_id, state, policy_preset,
				 reasoning_effort, risk_level, required_assurance,
				 idempotency_key, created_at_unix_micros, updated_at_unix_micros)
			 VALUES ('%s', 'thr_fixture', 'rep_fixture', 'awaiting-review',
				 'balanced', 'standard', 'routine', 'runtime-only', 'idem-task', %d, %d)`,
			decisionFixtureTask, decisionFixtureBase, decisionFixtureBase),
		// planning_graph_task_run_consistency refuses a graph whose run does
		// not belong to its task.
		fmt.Sprintf(
			`INSERT INTO runs
				(id, task_id, state, attempt, task_revision, idempotency_key,
				 created_at_unix_micros, updated_at_unix_micros)
			 VALUES ('%s', '%s', 'validating', 1, 1, 'idem-run', %d, %d)`,
			decisionFixtureRun, decisionFixtureTask,
			decisionFixtureBase, decisionFixtureBase),

		`INSERT INTO episodes
			(id, project_id, repository_id, task_id, attempt,
			 fingerprint_schema_version, fingerprint_hash, starting_revision,
			 status, idempotency_key, started_at_unix_micros)
		 VALUES ('epi_fixture', 'prj_fixture', 'rep_fixture', '` +
			decisionFixtureTask + `', 1, 1,
			 '0000000000000000000000000000000000000000000000000000000000000000',
			 'rev-start', 'open', 'idem-episode', ` +
			fmt.Sprint(decisionFixtureBase) + `)`,

		fmt.Sprintf(
			`INSERT INTO episode_attempt_transitions
				(id, episode_id, attempt, ordinal, gate, normalized_failure, rung,
				 outcome, idempotency_key, recorded_at_unix_micros,
				 routing_rationale_redacted, routing_actor, next_rung)
			 VALUES ('trans:2:0', 'epi_fixture', 2, 0, 'atom-fuzz',
				 'the fuzz gate did not hold', 'gpt-5.6-luna:low', 'escalated',
				 'idem-trans-2-0', %d, 'the ladder had a higher rung left',
				 'mechanical', 'gpt-5.6-terra:low')`,
			decisionFixtureBase+13_000_000),
		// Attempt 3 decided something and retained no stage row at all. The
		// derivation must still show it.
		fmt.Sprintf(
			`INSERT INTO episode_attempt_transitions
				(id, episode_id, attempt, ordinal, gate, normalized_failure, rung,
				 outcome, idempotency_key, recorded_at_unix_micros,
				 routing_rationale_redacted, routing_actor, next_rung)
			 VALUES ('trans:3:0', 'epi_fixture', 3, 0, 'observability',
				 'the probe found nothing', 'gpt-5.6-terra:low', 'sent-back',
				 'idem-trans-3-0', %d, 'the frontier remains actionable',
				 'mechanical', '')`,
			decisionFixtureBase+14_000_000),

		fmt.Sprintf(
			`INSERT INTO gate_failure_obligations
				(id, task_id, attempt, identity, stage, cause, detail_redacted,
				 state, raised_at_unix_micros, settled_at_unix_micros)
			 VALUES ('gfo:cleared:2', '%s', 2, 'identity-fuzz-0001', 12,
				 'stage-12-gate', 'no fuzz target was written', 'discharged',
				 %d, %d)`,
			decisionFixtureTask,
			decisionFixtureBase+10_500_000, decisionFixtureBase+70_500_000),
		fmt.Sprintf(
			`INSERT INTO gate_failure_obligations
				(id, task_id, attempt, identity, stage, cause, detail_redacted,
				 state, raised_at_unix_micros, settled_at_unix_micros)
			 VALUES ('gfo:open:2', '%s', 2, 'identity-registration-1', 40,
				 'stage-40-gate', 'no atom reached the registry', 'open',
				 %d, NULL)`,
			decisionFixtureTask, decisionFixtureBase+12_050_000),

		fmt.Sprintf(
			`INSERT INTO planning_graphs
				(id, task_id, run_id, schema_version, repository_revision,
				 requirement_revision, max_phase_nodes, current_revision, state,
				 created_at_unix_micros, updated_at_unix_micros)
			 VALUES ('graph-fixture', '%s', '%s', 1, 'rev-start', 1, 16, 1,
				 'planning', %d, %d)`,
			decisionFixtureTask, decisionFixtureRun,
			decisionFixtureBase, decisionFixtureBase+1),
		planningTurnStatement("turn-rejected", "rejected", "accepted", "rejected",
			"the interface answer contradicted itself", 20_000_000, 50_000_000),
		planningTurnStatement("turn-accepted", "accepted", "accepted", "accepted",
			"", 51_000_000, 60_000_000),

		// completion_candidates_consistency requires a run_plan_bindings row,
		// which requires agent_plan_revisions, run_execution_bindings, a
		// budget and three more revisions -- a write-side attribution
		// invariant about how a candidate comes to exist. The subject here is
		// a reader, so the fixture drops that one BEFORE INSERT trigger in its
		// own throwaway database rather than standing up four more tables. The
		// candidate's own CHECK constraints still apply, so the row this
		// reader reads is still a well-formed candidate.
		`DROP TRIGGER completion_candidates_consistency`,
		fmt.Sprintf(
			`INSERT INTO completion_candidates
				(task_id, run_id, plan_revision, revision, expected_task_revision,
				 expected_run_revision, event_id, event_idempotency_key,
				 repository_status_json, diff_summary_json, diff_sha256,
				 validation_summary_json, budget_summary_json, assumptions_json,
				 limitations_json, implementation_complete, validation_complete,
				 idempotency_key, created_at_unix_micros)
			 VALUES ('%s', '%s', 1, 1, 1, 1, 'evt-fixture', 'idem-evt',
				 '{}', '{}',
				 'aaaabbbbccccddddeeeeffff0000111122223333444455556666777788889999',
				 '{}', '{}', '[]', '[]', 1, 1, 'idem-candidate', %d)`,
			decisionFixtureTask, decisionFixtureRun,
			decisionFixtureBase+80_000_000),
	}
}

func planningTurnStatement(
	id, state, decode, semantic, rejection string,
	createdOffset, updatedOffset int64,
) string {
	rejectionValue := "NULL"
	if rejection != "" {
		rejectionValue = "'" + rejection + "'"
	}
	const emptySHA = "0000000000000000000000000000000000000000000000000000000000000000"
	return fmt.Sprintf(
		`INSERT INTO planning_phase_turns
			(id, graph_id, predecessor_revision, phase, subject, state,
			 dispatch_key, model_identifier, producer_provider, producer_lineage,
			 producer_rank, model_effort, route_basis_redacted,
			 provider_prompt_sha256, provider_prompt_redacted,
			 replay_prompt_sha256, replay_prompt_redacted,
			 schema_sha256, schema_redacted_json,
			 decode_result, semantic_result, rejection_redacted,
			 created_at_unix_micros, updated_at_unix_micros, turn_source)
		 VALUES ('%s', 'graph-fixture', 0, 'interface',
			 'external interaction inventory', '%s', 'dispatch-%s',
			 'gpt-5.6-sol', 'openai', 'lineage', 1, 'low', 'route basis',
			 '%s', 'prompt', '%s', 'prompt', '%s', '{}',
			 '%s', '%s', %s, %d, %d, 'provider')`,
		id, state, id, emptySHA, emptySHA, emptySHA, decode, semantic,
		rejectionValue,
		decisionFixtureBase+createdOffset, decisionFixtureBase+updatedOffset)
}

func loadFixtureStream(t *testing.T) (string, decisionStream) {
	t.Helper()
	path := newDecisionFixtureDatabase(t)
	stream, err := loadDecisionStream(
		context.Background(), path, decisionFixtureTask, decisionFixtureRun)
	if err != nil {
		t.Fatalf("derive decisions: %v", err)
	}
	return path, stream
}

func renderFixtureReport(t *testing.T, layers reportLayers) string {
	t.Helper()
	return renderFixtureReportWith(t, layers, nil)
}

func renderFixtureReportWith(
	t *testing.T, layers reportLayers, transcript transcriptResolver,
) string {
	t.Helper()
	path, stream := loadFixtureStream(t)
	taskID, err := domain.ParseTaskID(decisionFixtureTask)
	if err != nil {
		t.Fatal(err)
	}
	data := runReportData{
		DatabasePath: path,
		Task: runReportTask{
			ID: taskID, State: "awaiting-review", RiskLevel: "routine",
			CreatedAt: time.UnixMicro(decisionFixtureBase).UTC(),
		},
		Run: runReportRun{
			ID: decisionFixtureRun, State: "validating",
			CreatedAt: time.UnixMicro(decisionFixtureBase).UTC(),
		},
		Attempts: []runReportAttempt{{Number: 1, Stages: []storage.PipelineStageRecord{{
			Attempt: 1, Stage: pipeline.StageInstructions, Name: "instructions",
			State: pipeline.StateSatisfied, EvidenceJSON: "{}",
		}}}},
		Decisions: stream,
	}
	var report bytes.Buffer
	if err := writeRunReport(context.Background(), &report, data, layers, transcript); err != nil {
		t.Fatalf("render report: %v", err)
	}
	return report.String()
}

// A held stage decided nothing that needs adjudicating, so the tree counts it
// and moves on. Every verdict it does list is one that did not hold, and the
// counts on the attempt line are what keep the held ones from being absent
// rather than merely unlisted.
func TestPIPE168a_TheTreeListsOnlyVerdictsThatDidNotHold(t *testing.T) {
	_, stream := loadFixtureStream(t)
	for _, event := range stream.Events {
		if event.Kind == decisionStage && event.Outcome == "SATISFIED" {
			t.Fatalf("a satisfied verdict was listed as a decision: %+v", event)
		}
	}
	rendered := renderDecisionLine(findFixtureEvent(t, stream, decisionAttempt, "attempt 001"))
	if !strings.Contains(rendered, "ok 2") {
		t.Errorf("the attempt line does not account for its held stages: %s", rendered)
	}
	for _, wanted := range []string{"stage 12 atom-fuzz", "stage 13 atom-mutation"} {
		if findFixtureEventOrNil(stream, decisionStage, wanted) == nil {
			t.Errorf("verdict %q that did not hold is missing from the tree", wanted)
		}
	}
}

// Indentation is the claim that one decision caused another, so it is worth a
// test of its own: a gate sits under its attempt, and the routing it produced
// sits under the gate.
func TestPIPE168a_IndentationTracksCausality(t *testing.T) {
	_, stream := loadFixtureStream(t)
	attempt := findFixtureEvent(t, stream, decisionAttempt, "attempt 002")
	stage := findFixtureEvent(t, stream, decisionStage, "stage 12 atom-fuzz")
	ask := findFixtureEvent(t, stream, decisionAskRaised, "ask stage-12-gate")
	cleared := findFixtureEvent(t, stream, decisionAskCleared, "ask stage-12-gate")
	gate := findFixtureEvent(t, stream, decisionGate, "gate atom-fuzz")
	routed := findFixtureEvent(t, stream, decisionRouted, "routed by mechanical")
	for _, check := range []struct {
		name  string
		event decisionEvent
		depth int
	}{
		{"attempt", attempt, 0},
		{"stage verdict", stage, 1},
		{"ask raised by that verdict", ask, 2},
		{"the ask being cleared", cleared, 3},
		{"gate", gate, 1},
		{"routing the gate produced", routed, 2},
	} {
		if check.event.Depth != check.depth {
			t.Errorf("%s sits at depth %d, want %d", check.name, check.event.Depth, check.depth)
		}
	}
}

// The tree exists to be read back into the database, so every line that
// reports one row has to name that row. A line that aggregates rows must be
// visibly different, or a reader will resolve a summary as if it were a
// record.
func TestPIPE168a_EveryDecisionNamesTheRowBehindIt(t *testing.T) {
	path, stream := loadFixtureStream(t)
	writer, err := sql.Open("sqlite", "file:"+path+"?mode=ro")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = writer.Close() }()

	rowRefs := 0
	for _, event := range stream.Events {
		if event.Ref == "" {
			t.Errorf("decision carries no reference: %+v", event)
			continue
		}
		if strings.HasPrefix(event.Ref, "rows=") {
			continue
		}
		if !strings.HasPrefix(event.Ref, "ref=") || !strings.Contains(event.Ref, "#") {
			t.Errorf("reference %q is not the runmonitor ref=<table>#<rowid> form", event.Ref)
			continue
		}
		table, rowID, found := strings.Cut(strings.TrimPrefix(event.Ref, "ref="), "#")
		if !found {
			t.Errorf("reference %q has no row handle", event.Ref)
			continue
		}
		var present int
		// #nosec -- the table name comes from this package's own closed set of
		// reference constructors, never from input.
		if err := writer.QueryRow(
			"SELECT COUNT(*) FROM "+table+" WHERE rowid = ?", rowID,
		).Scan(&present); err != nil {
			t.Errorf("resolve %q: %v", event.Ref, err)
			continue
		}
		if present != 1 {
			t.Errorf("reference %q resolves to %d rows, want exactly 1", event.Ref, present)
		}
		rowRefs++
	}
	if rowRefs == 0 {
		t.Fatal("no decision addressed a durable row; the tree links to nothing")
	}
}

// The defect this derivation was built around. Rung 6 retains eighteen
// pipeline_stage_records rows with a NULL run_id, and the report's run-scoped
// reader drops every one of them -- so the report claimed attempt 29 had 63
// stages and never mentioned that atom-registration and molecule-registration
// had been skipped, while their gates sat permanently open. A tree derived
// through the same filter would have inherited the same silence.
func TestPIPE168a_RunUnboundStageRowsAreShownNotDropped(t *testing.T) {
	_, stream := loadFixtureStream(t)
	if findFixtureEventOrNil(stream, decisionStage, "stage 40 atom-registration") == nil {
		t.Fatal("the run-unbound stage verdict is missing: the tree inherited " +
			"the run-scoped reader's blind spot")
	}
	if stream.Totals.RunUnboundRows != 1 {
		t.Errorf("run-unbound rows counted = %d, want 1", stream.Totals.RunUnboundRows)
	}
	joined := strings.Join(stream.Notes, "\n")
	if !strings.Contains(joined, "no run_id") {
		t.Errorf("the run-unbound rows are shown but not explained:\n%s", joined)
	}
	attempt := findFixtureEvent(t, stream, decisionAttempt, "attempt 002")
	if !strings.Contains(attempt.Detail, "run-unbound") {
		t.Errorf("attempt 002 does not disclose its run-unbound rows: %+v", attempt)
	}
}

// An obligation the run never discharged is a promise it broke. Absence of a
// clearing line is not a report of that; the tree has to say it.
func TestPIPE168a_AnUndischargedAskIsStatedNotImplied(t *testing.T) {
	_, stream := loadFixtureStream(t)
	open := findFixtureEvent(t, stream, decisionAskOpen, "ask stage-40-gate")
	if open.Outcome != "STILL OPEN" {
		t.Errorf("an undischarged ask renders as %q", open.Outcome)
	}
	if stream.Totals.AsksOpen != 1 || stream.Totals.AsksDischarged != 1 {
		t.Errorf("ask ledger = %d open, %d discharged; want 1 and 1",
			stream.Totals.AsksOpen, stream.Totals.AsksDischarged)
	}
	report := renderFixtureReport(t, reportLayers{})
	if !strings.Contains(report, "still open: stage 40 stage-40-gate") {
		t.Errorf("the final ledger does not name the open ask:\n%s", report)
	}
}

// An attempt whose stage rows were never retained still decided something.
// Walking only the retained attempts would drop it silently -- the same class
// of bug PIPE-139cn fixed in the old renderer.
func TestPIPE168a_AnAttemptWithNoRetainedStagesStillAppears(t *testing.T) {
	_, stream := loadFixtureStream(t)
	attempt := findFixtureEvent(t, stream, decisionAttempt, "attempt 003")
	if !strings.Contains(attempt.Outcome, "0 stages") {
		t.Errorf("attempt 003 reports %q, want a zero stage count", attempt.Outcome)
	}
	if findFixtureEventOrNil(stream, decisionGate, "gate observability") == nil {
		t.Error("the gate that attempt 003 fired is missing from the tree")
	}
	if !strings.Contains(strings.Join(stream.Notes, "\n"), "without retaining any pipeline stage") {
		t.Error("the stage-less attempt is shown but not explained")
	}
}

// Planning turns carry no pipeline attempt. Hanging them under one would be
// the report asserting a link the schema does not record.
func TestPIPE168a_PlanningIsItsOwnBranchNotAnAttempt(t *testing.T) {
	_, stream := loadFixtureStream(t)
	branch := findFixtureEvent(t, stream, decisionPlanningTop, "adaptive planning")
	if branch.Attempt != 0 {
		t.Errorf("the planning branch claims attempt %d", branch.Attempt)
	}
	for _, event := range stream.Events {
		if event.Kind == decisionPlanning && event.Attempt != 0 {
			t.Errorf("a planning turn claims attempt %d: %+v", event.Attempt, event)
		}
	}
	if stream.Totals.PlanningStates["rejected"] != 1 ||
		stream.Totals.PlanningStates["accepted"] != 1 {
		t.Errorf("planning ledger = %v", stream.Totals.PlanningStates)
	}
}

// The deliverable: the default report is the header, the tree and the ledger,
// and the wall it replaced is still there one flag away.
func TestPIPE168a_TheDefaultIsTheTreeAndFullStillHoldsTheWall(t *testing.T) {
	standard := renderFixtureReport(t, reportLayers{})
	full := renderFixtureReport(t, reportLayers{Full: true})
	for _, required := range []string{
		"CODEFLUX DETERMINISTIC RUN REPORT", "DECISION TREE",
		"FINAL LEDGER SUMMARY", "attempt 001",
	} {
		if !strings.Contains(standard, required) {
			t.Errorf("the default report is missing %q", required)
		}
	}
	for _, forbidden := range []string{
		"ASCII WORKFLOW", "ATTEMPT AND STAGE DATA", "GENERATED SOURCE",
		"TOOL JOURNAL", "ADAPTIVE PLANNING JOURNAL",
	} {
		if strings.Contains(standard, forbidden) {
			t.Errorf("the default report still carries %q; the wall did not move", forbidden)
		}
	}
	for _, required := range []string{
		"DECISION TREE", "ASCII WORKFLOW", "ATTEMPT AND STAGE DATA",
		"TOOL JOURNAL", "GENERATED SOURCE",
	} {
		if !strings.Contains(full, required) {
			t.Errorf("--full lost %q: layering deleted content instead of moving it", required)
		}
	}
	if len(full) <= len(standard) {
		t.Errorf("--full (%d bytes) is not larger than the default (%d bytes)",
			len(full), len(standard))
	}
}

// --transcript on a build with no transcript view must say so. An empty
// section would read as "this run had no model turns", which is a false claim
// about a run whose whole subject is model turns.
func TestPIPE168a_TranscriptSaysWhenItHasNoViewToShow(t *testing.T) {
	absent := renderFixtureReportWith(t, reportLayers{Transcript: true}, nil)
	if !strings.Contains(absent, "no turn-transcript view installed") {
		t.Errorf("--transcript with no view installed does not say so:\n%s", absent)
	}

	installed := func(ctx context.Context) ([]reportSection, error) {
		if ctx == nil {
			return nil, fmt.Errorf("the resolver was handed no context")
		}
		return []reportSection{{Title: "TURN TRANSCRIPT", Body: "turn 1"}}, nil
	}
	present := renderFixtureReportWith(t, reportLayers{Transcript: true}, installed)
	if !strings.Contains(present, "TURN TRANSCRIPT") ||
		!strings.Contains(present, "turn 1") {
		t.Errorf("the installed transcript view did not render:\n%s", present)
	}
	if strings.Contains(present, "no turn-transcript view installed") {
		t.Error("an installed view still reported itself absent")
	}
}

// An unmeasured duration and a zero duration are different facts about a
// stage, and a report that renders the first as the second is lying quietly.
func TestPIPE168a_AnUnmeasuredDurationIsNamedNotZeroed(t *testing.T) {
	line := renderDecisionLine(decisionEvent{
		Kind: decisionStage, Depth: 1, Subject: "stage 12 atom-fuzz",
		Outcome: "FAILED", Ref: "ref=pipeline_stage_records#1",
	})
	if !strings.Contains(line, "unmeasured") {
		t.Errorf("an unmeasured stage renders as %q", line)
	}
	if strings.Contains(line, " 0s ") {
		t.Errorf("an unmeasured stage claims a measured zero: %q", line)
	}
}

func findFixtureEvent(
	t *testing.T, stream decisionStream, kind decisionKind, subject string,
) decisionEvent {
	t.Helper()
	event := findFixtureEventOrNil(stream, kind, subject)
	if event == nil {
		t.Fatalf("no %s decision named %q in the stream", kind, subject)
	}
	return *event
}

func findFixtureEventOrNil(
	stream decisionStream, kind decisionKind, subject string,
) *decisionEvent {
	for index, event := range stream.Events {
		if event.Kind == kind && strings.HasPrefix(event.Subject, subject) {
			return &stream.Events[index]
		}
	}
	return nil
}
