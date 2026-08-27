package failurerationale

import (
	"context"
	"database/sql"
	"fmt"
	"sort"
	"strings"
	"time"
)

// DERIVATION. Every reader below projects rows the run already wrote.
//
// REDACTION IS INHERITED, NOT RE-ESTABLISHED. Each prose column read here was
// redacted at write time and is stored in a column named for that fact:
// planning_phase_turns.rejection_redacted, pipeline_stage_records.
// detail_redacted, gate_failure_obligations.detail_redacted, messages.
// body_redacted. This package copies those strings and never widens them, so
// no new boundary crossing happens on the derivation path. The one place a
// crossing WOULD be introduced is in-line capture of a refusal reason that
// never becomes durable, which is why the patch-refusal gap is reported
// rather than instrumented here -- see InstrumentationGaps.

const (
	// derivationRowLimit bounds each read, following PIPE-168a's
	// decisionRowLimit exactly. Rung 6's largest table here is 1845 rows; a
	// read that reaches this limit is reported as a note rather than
	// silently clipped, because a reader who cannot tell a complete
	// derivation from a truncated one cannot use it as evidence.
	derivationRowLimit = 200000

	// narrationScanLimit bounds the narration pass separately. Narration is
	// the weakest source and the largest table, so it is read only for the
	// two families that reach no other durable row.
	narrationScanLimit = 20000
)

// Derivation is one run's rationale, plus what could not be established.
type Derivation struct {
	Records []Record
	// Silence is the K7 detection, which needs raw stage and obligation rows
	// rather than rationale records: it is about an ask that is ABSENT, and
	// an absence produces no record to project.
	Silence []AskSilence
	// Notes record what the derivation could not establish. Never empty
	// merely to look complete.
	Notes []string
}

// DeriveFromDatabase projects one database's durable judgment rows into
// rationale records.
//
// The database is opened by the caller and is only read. Every query is
// bounded, and a source whose table is absent -- an older schema, a partial
// run -- becomes a note rather than an error, because a run that predates a
// table still has the rest of its reasoning worth reading.
func DeriveFromDatabase(ctx context.Context, database *sql.DB) (Derivation, error) {
	derivation := Derivation{}
	readers := []struct {
		name string
		read func(context.Context, *sql.DB, *Derivation) error
	}{
		{"planning_phase_turns", derivePlanningRejections},
		{"pipeline_stage_records", deriveStageFailures},
		{"gate_failure_obligations", deriveObligations},
		{"messages", deriveNarration},
	}
	for _, reader := range readers {
		if err := reader.read(ctx, database, &derivation); err != nil {
			if isMissingTable(err) {
				derivation.Notes = append(derivation.Notes,
					"no "+reader.name+" table in this database, so that source contributed nothing")
				continue
			}
			return Derivation{}, fmt.Errorf("derive %s: %w", reader.name, err)
		}
	}
	silence, err := deriveAskSilence(ctx, database)
	if err != nil && !isMissingTable(err) {
		return Derivation{}, fmt.Errorf("derive ask silence: %w", err)
	}
	derivation.Silence = silence
	sort.SliceStable(derivation.Records, func(i, j int) bool {
		if derivation.Records[i].Attempt != derivation.Records[j].Attempt {
			return derivation.Records[i].Attempt < derivation.Records[j].Attempt
		}
		return derivation.Records[i].At.Before(derivation.Records[j].At)
	})
	return derivation, nil
}

func isMissingTable(err error) bool {
	return err != nil && strings.Contains(strings.ToLower(err.Error()), "no such table")
}

// derivePlanningRejections projects the planning frontier's refusals.
//
// This is the richest source in the schema: the phase, the subject, both
// verdicts (decode and semantic, which are genuinely different refusals), and
// the validator's full text. adaptive_planning_execution.go writes the real
// Go error into rejection_redacted, so nothing is lost between the judgment
// and the row.
func derivePlanningRejections(ctx context.Context, database *sql.DB, into *Derivation) error {
	rows, err := database.QueryContext(ctx,
		`SELECT rowid, phase, subject, decode_result, semantic_result,
		        COALESCE(rejection_redacted, ''), created_at_unix_micros
		 FROM planning_phase_turns
		 WHERE state = 'rejected'
		 ORDER BY rowid LIMIT ?`, derivationRowLimit)
	if err != nil {
		return err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var rowID int64
		var phase, subject, decode, semantic, rejection string
		var micros sql.NullInt64
		if err := rows.Scan(&rowID, &phase, &subject, &decode, &semantic, &rejection, &micros); err != nil {
			return err
		}
		verdict := "semantic-rejected"
		if strings.EqualFold(decode, "rejected") {
			verdict = "decode-rejected"
		}
		record := New(
			SubjectPlanningTurn,
			Reference("planning_phase_turns", rowID),
			"planning-"+phase, verdict, rejection,
			0, microTime(micros),
		)
		if subject != "" {
			record.EvidenceRefs = append(record.EvidenceRefs, "subject="+subject)
		}
		into.Records = append(into.Records, record)
	}
	return rows.Err()
}

// deriveStageFailures projects every stage decision that did not hold.
func deriveStageFailures(ctx context.Context, database *sql.DB, into *Derivation) error {
	rows, err := database.QueryContext(ctx,
		`SELECT rowid, attempt, stage_number, stage_name, state,
		        COALESCE(detail_redacted, ''), COALESCE(rationale_code, ''),
		        finished_at_unix_micros
		 FROM pipeline_stage_records
		 WHERE state IN ('failed','blocked')
		 ORDER BY attempt, stage_number LIMIT ?`, derivationRowLimit)
	if err != nil {
		return err
	}
	defer func() { _ = rows.Close() }()
	count := 0
	for rows.Next() {
		var rowID int64
		var attempt, stageNumber uint64
		var stageName, state, detail, rationaleCode string
		var micros sql.NullInt64
		if err := rows.Scan(&rowID, &attempt, &stageNumber, &stageName, &state,
			&detail, &rationaleCode, &micros); err != nil {
			return err
		}
		// The rationale code is the machinery's own word for why, and it is
		// the only place upstream-blocked is stated as a fact rather than
		// guessed from prose.
		verdict := rationaleCode
		if verdict == "" {
			verdict = state
		}
		into.Records = append(into.Records, New(
			SubjectStage,
			Reference("pipeline_stage_records", rowID),
			stageName, verdict, detail,
			attempt, microTime(micros),
		))
		count++
	}
	if count >= derivationRowLimit {
		into.Notes = append(into.Notes,
			"pipeline_stage_records reached the read limit, so this derivation is incomplete")
	}
	return rows.Err()
}

// deriveObligations projects the asks a run raised and owed an answer on.
func deriveObligations(ctx context.Context, database *sql.DB, into *Derivation) error {
	rows, err := database.QueryContext(ctx,
		`SELECT rowid, attempt, stage, COALESCE(cause,''),
		        COALESCE(detail_redacted,''), state, raised_at_unix_micros
		 FROM gate_failure_obligations
		 ORDER BY attempt, stage LIMIT ?`, derivationRowLimit)
	if err != nil {
		return err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var rowID int64
		var attempt, stage uint64
		var cause, detail, state string
		var micros sql.NullInt64
		if err := rows.Scan(&rowID, &attempt, &stage, &cause, &detail, &state, &micros); err != nil {
			return err
		}
		judge := cause
		if judge == "" {
			judge = "stage-" + strings.TrimSpace(fmt.Sprint(stage))
		}
		into.Records = append(into.Records, New(
			SubjectObligation,
			Reference("gate_failure_obligations", rowID),
			judge, state, detail,
			attempt, microTime(micros),
		))
	}
	return rows.Err()
}

// deriveNarration projects the two failure families that reach no other
// durable row.
//
// DELIBERATELY NARROW. Narration is prose the run published for a person to
// read, and treating all of it as judgment evidence would flood every count
// with progress reports. Only the provider-unanswered and budget-exhausted
// families are taken, because both are real refusals that stop work and
// neither is recorded anywhere else: a provider that never answered produces
// no turn row to project, and an exhausted budget is a decision about the run
// rather than about any one stage.
func deriveNarration(ctx context.Context, database *sql.DB, into *Derivation) error {
	rows, err := database.QueryContext(ctx,
		`SELECT rowid, COALESCE(body_redacted,''), created_at_unix_micros
		 FROM messages
		 WHERE role = 'assistant'
		   AND (body_redacted LIKE '%provider did not answer%'
		     OR body_redacted LIKE '%could not reach the model%'
		     OR body_redacted LIKE '%retry budget is exhausted%')
		 ORDER BY rowid LIMIT ?`, narrationScanLimit)
	if err != nil {
		return err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var rowID int64
		var body string
		var micros sql.NullInt64
		if err := rows.Scan(&rowID, &body, &micros); err != nil {
			return err
		}
		into.Records = append(into.Records, New(
			SubjectNarration,
			Reference("messages", rowID),
			"run-narration", "reported", body,
			0, microTime(micros),
		))
	}
	return rows.Err()
}

// deriveAskSilence finds hard gates that kept failing after their ask stopped.
//
// THE K7 SHAPE AS A RUNTIME DETECTION. The registry records which ask
// categories are debt-caps, where going quiet past the cap is the defect; this
// finds the runs where it actually happened, by asking a question no single
// table answers: did this stage keep failing in attempts LATER than the last
// attempt that raised an obligation for it?
func deriveAskSilence(ctx context.Context, database *sql.DB) ([]AskSilence, error) {
	lastAsk := map[uint64]uint64{}
	askRows, err := database.QueryContext(ctx,
		`SELECT stage, MAX(attempt) FROM gate_failure_obligations GROUP BY stage`)
	if err != nil {
		return nil, err
	}
	for askRows.Next() {
		var stage, attempt uint64
		if err := askRows.Scan(&stage, &attempt); err != nil {
			_ = askRows.Close()
			return nil, err
		}
		lastAsk[stage] = attempt
	}
	_ = askRows.Close()
	if err := askRows.Err(); err != nil {
		return nil, err
	}

	failRows, err := database.QueryContext(ctx,
		`SELECT rowid, stage_number, stage_name, attempt
		 FROM pipeline_stage_records
		 WHERE state = 'failed'
		 ORDER BY stage_number, attempt LIMIT ?`, derivationRowLimit)
	if err != nil {
		return nil, err
	}
	defer func() { _ = failRows.Close() }()

	type accumulator struct {
		name        string
		silent      int
		first, last uint64
		refs        []string
	}
	byStage := map[uint64]*accumulator{}
	for failRows.Next() {
		var rowID int64
		var stage, attempt uint64
		var name string
		if err := failRows.Scan(&rowID, &stage, &name, &attempt); err != nil {
			return nil, err
		}
		asked, everAsked := lastAsk[stage]
		if !everAsked || attempt <= asked {
			continue
		}
		found := byStage[stage]
		if found == nil {
			found = &accumulator{name: name, first: attempt}
			byStage[stage] = found
		}
		found.silent++
		found.last = attempt
		if len(found.refs) < maximumFindingRefs {
			found.refs = append(found.refs, Reference("pipeline_stage_records", rowID))
		}
	}
	if err := failRows.Err(); err != nil {
		return nil, err
	}

	stages := make([]uint64, 0, len(byStage))
	for stage := range byStage {
		stages = append(stages, stage)
	}
	sort.Slice(stages, func(i, j int) bool { return stages[i] < stages[j] })

	var silences []AskSilence
	for _, stage := range stages {
		found := byStage[stage]
		category, pattern, known := AskCategoryFor(found.name)
		if !known {
			// A stage outside the five ask families has no cap to have gone
			// quiet past, so its silence is not the K7 shape and is not
			// reported as it.
			continue
		}
		silences = append(silences, AskSilence{
			Judge:          found.name,
			Category:       category,
			Pattern:        pattern,
			LastAskAttempt: lastAsk[stage],
			SilentFailures: found.silent,
			FirstSilent:    found.first,
			LastSilent:     found.last,
			Refs:           found.refs,
		})
	}
	return silences, nil
}

func microTime(micros sql.NullInt64) time.Time {
	if micros.Valid && micros.Int64 > 0 {
		return time.UnixMicro(micros.Int64).UTC()
	}
	return time.Time{}
}
