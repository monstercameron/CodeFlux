package storage

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/pipeline"
)

// RecordPipelineStage is one stage of the delivery flow, as it went.
type RecordPipelineStage struct {
	TaskID  domain.TaskID
	RunID   *domain.RunID
	Attempt uint64
	Stage   pipeline.Number
	State   pipeline.State
	// DetailRedacted says what happened in this run's particular case, where
	// the stage's gate says what has to hold in general.
	DetailRedacted string
	// Evidence is whatever the stage produced. It is structured rather than
	// prose so a later reader can compare two runs rather than read two
	// paragraphs.
	Evidence map[string]any
	// Decision records primitive telemetry facts. Callers may leave it empty;
	// the repository then stores an explicit unknown/default rather than
	// manufacturing provenance or assurance.
	Decision PipelineDecisionTelemetry
	// EvidenceLevel is §10's guarantee-provenance vocabulary for this stage
	// (PIPE-144), meaningful when State is StateSatisfied. A caller that
	// leaves it as the zero value records domain.EvidenceLevelUnknown rather
	// than any positive claim -- the same reading a legacy row written
	// before this field existed gets back, never the strongest level.
	EvidenceLevel domain.EvidenceLevel
	// StartedAt is when this stage began (PIPE-006).
	//
	// Both timestamp columns used to receive the write time, so the schema
	// modelled a duration and no duration was recordable: every stage in every
	// run took zero. A zero value here still writes the finish time into both,
	// which keeps a caller that does not track starts honest rather than
	// inventing a span for it.
	StartedAt time.Time
}

// PipelineDecisionTelemetry explains why a stage reached its verdict and how
// much assurance its evidence carries. These are primitive facts; aggregate
// claim-to-evidence matrices are derived from them.
type PipelineDecisionTelemetry struct {
	RationaleCode          string
	RationaleRedacted      string
	Actor                  string
	CandidateModel         string
	VerificationMethod     string
	EvidenceSource         string
	AssuranceStrength      string
	Independence           string
	Claims                 []string
	Reproducibility        map[string]any
	TelemetrySchemaVersion uint64
}

// PipelineStageRecord is one recorded stage.
type PipelineStageRecord struct {
	TaskID         domain.TaskID
	Attempt        uint64
	Stage          pipeline.Number
	Name           string
	State          pipeline.State
	Gate           string
	DetailRedacted string
	EvidenceJSON   string
	// StartedAt and FinishedAt bound the stage. They are equal for a stage
	// recorded without a tracked start.
	StartedAt  time.Time
	FinishedAt time.Time
	// ElapsedMeasured reports whether StartedAt was actually tracked for this
	// stage, as opposed to defaulted to FinishedAt because no caller-supplied
	// start was accepted (PIPE-006b).
	//
	// StartedAt and FinishedAt alone cannot carry this distinction: an
	// untracked stage stores its finish time in both columns, which is
	// bit-for-bit identical to a genuinely measured stage that happened to
	// take zero elapsed microseconds. Duration() would report zero for both,
	// so a reader relying on it alone reads "not measured" as "instant". This
	// field is written once, at insert time, by the same code that decides
	// whether to accept the caller's start, so it is not subject to that
	// ambiguity.
	ElapsedMeasured bool
	Decision        PipelineDecisionTelemetry
	// EvidenceLevel is §10's guarantee-provenance vocabulary as actually
	// recorded (PIPE-144). A row written before this column existed, or by a
	// caller that never set RecordPipelineStage.EvidenceLevel, reads back as
	// domain.EvidenceLevelUnknown -- never promoted to the strongest level.
	EvidenceLevel domain.EvidenceLevel
}

// Duration reports how long the stage took, or zero when no span was recorded.
//
// A zero result is ambiguous on its own: it means either that the span was
// never measured, or that it was measured and genuinely came out to zero
// elapsed microseconds. Callers that must tell those apart read
// ElapsedMeasured alongside this value rather than testing it against zero.
func (record PipelineStageRecord) Duration() time.Duration {
	if record.StartedAt.IsZero() || record.FinishedAt.IsZero() {
		return 0
	}
	return record.FinishedAt.Sub(record.StartedAt)
}

// RecordPipelineStageResult appends one stage outcome to the ledger.
//
// Every stage of the flow is recorded, including the ones this build cannot
// perform. A run that skipped two thirds of the flow and a run that satisfied
// all of it otherwise produce the same evidence — a green result and a written
// file — and the difference between them is the entire question a person is
// asking when they look at this record.
func (repositories *Repositories) RecordPipelineStageResult(
	ctx context.Context,
	input RecordPipelineStage,
) (PipelineStageRecord, error) {
	if repositories == nil || repositories.database == nil {
		return PipelineStageRecord{}, errors.New("repositories are unavailable")
	}
	stage, known := pipeline.StageByNumber(input.Stage)
	if !known {
		return PipelineStageRecord{}, fmt.Errorf(
			"stage %d is not part of the flow", input.Stage)
	}
	if !input.State.Valid() {
		return PipelineStageRecord{}, fmt.Errorf(
			"stage state %q is not one the ledger accepts", input.State)
	}
	if input.TaskID.IsZero() {
		return PipelineStageRecord{}, errors.New("a stage must belong to a task")
	}
	if input.Attempt == 0 {
		input.Attempt = 1
	}
	evidence := input.Evidence
	if evidence == nil {
		evidence = map[string]any{}
	}
	encoded, err := json.Marshal(evidence)
	if err != nil {
		return PipelineStageRecord{}, fmt.Errorf("encode stage evidence: %w", err)
	}
	detail := TruncateRedactedText(input.DetailRedacted, PipelineStageDetailLimit)
	decision, decisionErr := normalizePipelineDecisionTelemetry(input.Decision, input.State, stage.Name, detail)
	if decisionErr != nil {
		return PipelineStageRecord{}, decisionErr
	}
	claimsJSON, err := json.Marshal(decision.Claims)
	if err != nil {
		return PipelineStageRecord{}, fmt.Errorf("encode stage claims: %w", err)
	}
	reproducibilityJSON, err := json.Marshal(decision.Reproducibility)
	if err != nil {
		return PipelineStageRecord{}, fmt.Errorf("encode stage reproducibility: %w", err)
	}

	// The column stores the empty string for "no level recorded", matching
	// the schema's CHECK (migration 86) and what domain.ParseEvidenceLevel
	// reads back as EvidenceLevelUnknown -- never the level's own "unknown"
	// display string, which the CHECK deliberately does not admit.
	evidenceLevelColumn := ""
	if level, known := input.EvidenceLevel.Level(); known {
		evidenceLevelColumn = string(level)
	}

	identity := digestOfStage(input.TaskID.String(), input.Attempt, input.Stage)
	_, micros := repositories.timestamp()
	started := micros
	// measured records whether a caller-supplied start was actually accepted,
	// which is the fact ElapsedMeasured exists to carry. It is decided here,
	// once, because this is the only place that knows why started ended up
	// equal to micros: a genuine zero-elapsed stage never reaches this branch.
	measured := false
	if !input.StartedAt.IsZero() {
		if candidate := input.StartedAt.UnixMicro(); candidate >= 0 && candidate <= micros {
			started = candidate
			measured = true
		}
	}
	if _, err := repositories.database.sql.ExecContext(
		ctx,
		`INSERT INTO pipeline_stage_records (
			id, task_id, run_id, attempt, stage_number, stage_name, state,
			gate_redacted, detail_redacted, evidence_json,
			started_at_unix_micros, finished_at_unix_micros, elapsed_measured,
			rationale_code, decision_rationale_redacted, decision_actor,
			candidate_model, verification_method, evidence_source,
			assurance_strength, independence, claims_json,
			reproducibility_json, telemetry_schema_version, evidence_level
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (task_id, attempt, stage_number) DO NOTHING`,
		identity, input.TaskID, nullableRunID(input.RunID), input.Attempt,
		int(input.Stage), stage.Name, string(input.State), stage.Gate,
		detail, string(encoded), started, micros, boolInt(measured),
		decision.RationaleCode, decision.RationaleRedacted, decision.Actor,
		decision.CandidateModel, decision.VerificationMethod,
		decision.EvidenceSource, decision.AssuranceStrength,
		decision.Independence, string(claimsJSON),
		string(reproducibilityJSON), decision.TelemetrySchemaVersion,
		evidenceLevelColumn,
	); err != nil {
		return PipelineStageRecord{}, repositoryWriteError(
			"record pipeline stage", err)
	}
	return PipelineStageRecord{
		TaskID: input.TaskID, Attempt: input.Attempt, Stage: input.Stage,
		Name: stage.Name, State: input.State, Gate: stage.Gate,
		DetailRedacted: detail, EvidenceJSON: string(encoded),
		StartedAt:       time.UnixMicro(started).UTC(),
		FinishedAt:      time.UnixMicro(micros).UTC(),
		ElapsedMeasured: measured,
		Decision:        decision,
		EvidenceLevel:   domain.ParseEvidenceLevel(evidenceLevelColumn),
	}, nil
}

// PipelineStageDetailLimit is the byte bound on a stage row's DetailRedacted
// and RationaleRedacted columns. Exported so the ledger can truncate ONCE at
// its chokepoint and hand the identical string to both the durable write and
// the stage-log emission -- two truncations that could drift are exactly the
// two-sources defect stage_log.go's contract forbids (PIPE-171v4).
const PipelineStageDetailLimit = 4096

// TruncateRedactedText bounds an already-redacted text column without ever
// splitting a rune: a byte-position cut can leave invalid UTF-8, which the
// decision tree then renders as replacement characters mid-word (found live
// on rung 6 by PIPE-171v4). Truncation, not refusal, because these are
// bounded evidence columns and the text is already redacted.
func TruncateRedactedText(text string, maximum int) string {
	if len(text) <= maximum {
		return text
	}
	trimmed := text[:maximum]
	for len(trimmed) > 0 && !utf8.ValidString(trimmed) {
		trimmed = trimmed[:len(trimmed)-1]
	}
	return trimmed
}

func normalizePipelineDecisionTelemetry(
	value PipelineDecisionTelemetry,
	state pipeline.State,
	stageName, detail string,
) (PipelineDecisionTelemetry, error) {
	if value.RationaleCode == "" {
		value.RationaleCode = map[pipeline.State]string{
			pipeline.StateSatisfied: "gate-held", pipeline.StateFailed: "gate-failed",
			pipeline.StateSkipped: "applicability-decline", pipeline.StateBlocked: "upstream-blocked",
			pipeline.StateNotImplemented: "not-implemented",
		}[state]
	}
	if value.RationaleRedacted == "" {
		value.RationaleRedacted = detail
		if value.RationaleRedacted == "" {
			value.RationaleRedacted = "no additional rationale was recorded"
		}
	}
	// A caller-supplied rationale longer than the column's bound must be
	// truncated here, not refused below: refusing rejects the WHOLE durable
	// write, and recordMeasured swallows that rejection by design -- so a
	// stage would lose its row, its stage-log record, and its decision-tree
	// line precisely when a gate had the most to say (PIPE-171v4).
	value.RationaleRedacted = TruncateRedactedText(value.RationaleRedacted, PipelineStageDetailLimit)
	if value.Actor == "" {
		value.Actor = "mechanical"
	}
	if value.VerificationMethod == "" {
		value.VerificationMethod = "unknown"
	}
	if value.EvidenceSource == "" {
		value.EvidenceSource = "mechanical-rule-check"
	}
	if value.AssuranceStrength == "" {
		value.AssuranceStrength = "none"
	}
	if value.Independence == "" {
		value.Independence = "unknown"
	}
	if len(value.Claims) == 0 {
		value.Claims = []string{"stage:" + stageName + ":gate"}
	}
	if value.Reproducibility == nil {
		value.Reproducibility = map[string]any{}
	}
	if value.TelemetrySchemaVersion == 0 {
		value.TelemetrySchemaVersion = 1
	}
	for label, bounded := range map[string]struct {
		value   string
		maximum int
	}{
		"rationale code": {value.RationaleCode, 64}, "decision rationale": {value.RationaleRedacted, 4096},
		"decision actor":      {value.Actor, 32},
		"verification method": {value.VerificationMethod, 64}, "evidence source": {value.EvidenceSource, 64},
		"assurance strength": {value.AssuranceStrength, 32}, "independence": {value.Independence, 32},
	} {
		if len(bounded.value) == 0 || len(bounded.value) > bounded.maximum {
			return PipelineDecisionTelemetry{}, fmt.Errorf("pipeline %s is empty or exceeds %d bytes", label, bounded.maximum)
		}
	}
	if len(value.CandidateModel) > 128 {
		return PipelineDecisionTelemetry{}, errors.New("pipeline candidate model exceeds 128 bytes")
	}
	return value, nil
}

// pipelineStageReadLimit bounds one ledger read.
//
// The true bound is the schema's own CHECK on stage_number (1 to 128 as of
// migration 000082, widened from 64 ahead of PIPE-045's renumber to
// sixty-six stages -- see that migration's header for why 128 rather than
// 66), together with the UNIQUE(task_id, attempt, stage_number) constraint:
// no task attempt can ever accumulate more than 128 rows. This LIMIT is
// defense in depth against that invariant rather than the reason the read is
// bounded, so a client of this repository never has to reason about an
// unbounded scan even if the schema constraint were ever loosened.
const pipelineStageReadLimit = 128

// ListPipelineStages returns one task's flow in order.
func (repositories *Repositories) ListPipelineStages(
	ctx context.Context,
	taskID domain.TaskID,
	attempt uint64,
) ([]PipelineStageRecord, error) {
	if attempt == 0 {
		attempt = 1
	}
	rows, err := repositories.database.sql.QueryContext(
		ctx,
		`SELECT task_id, attempt, stage_number, stage_name, state,
			gate_redacted, detail_redacted, evidence_json,
			started_at_unix_micros, finished_at_unix_micros, elapsed_measured,
			rationale_code, decision_rationale_redacted, decision_actor,
			candidate_model, verification_method, evidence_source,
			assurance_strength, independence, claims_json,
			reproducibility_json, telemetry_schema_version, evidence_level
		 FROM pipeline_stage_records
		 WHERE task_id = ? AND attempt = ?
		 ORDER BY stage_number
		 LIMIT ?`,
		taskID, attempt, pipelineStageReadLimit,
	)
	if err != nil {
		return nil, classify("list pipeline stages", err)
	}
	defer func() { _ = rows.Close() }()
	return scanPipelineStageRows(rows)
}

type pipelineStageScanner interface {
	Next() bool
	Scan(...any) error
	Err() error
}

func scanPipelineStageRows(rows pipelineStageScanner) ([]PipelineStageRecord, error) {
	var records []PipelineStageRecord
	for rows.Next() {
		var record PipelineStageRecord
		var stageNumber int
		var startedMicros, finishedMicros int64
		var measured int
		var claimsJSON, reproducibilityJSON, evidenceLevel string
		if err := rows.Scan(&record.TaskID, &record.Attempt, &stageNumber,
			&record.Name, &record.State, &record.Gate, &record.DetailRedacted,
			&record.EvidenceJSON, &startedMicros, &finishedMicros,
			&measured, &record.Decision.RationaleCode,
			&record.Decision.RationaleRedacted, &record.Decision.Actor,
			&record.Decision.CandidateModel, &record.Decision.VerificationMethod,
			&record.Decision.EvidenceSource, &record.Decision.AssuranceStrength,
			&record.Decision.Independence, &claimsJSON, &reproducibilityJSON,
			&record.Decision.TelemetrySchemaVersion, &evidenceLevel); err != nil {
			return nil, classify("scan pipeline stage", err)
		}
		record.Stage = pipeline.Number(stageNumber)
		record.StartedAt = time.UnixMicro(startedMicros).UTC()
		record.FinishedAt = time.UnixMicro(finishedMicros).UTC()
		record.ElapsedMeasured = measured != 0
		record.EvidenceLevel = domain.ParseEvidenceLevel(evidenceLevel)
		if err := json.Unmarshal([]byte(claimsJSON), &record.Decision.Claims); err != nil {
			return nil, classify("decode pipeline stage claims", err)
		}
		if err := json.Unmarshal([]byte(reproducibilityJSON), &record.Decision.Reproducibility); err != nil {
			return nil, classify("decode pipeline stage reproducibility", err)
		}
		records = append(records, record)
	}
	return records, rows.Err()
}

// ListNewestPipelineStages returns each stage's latest-recorded row across
// every attempt of one task, in stage order. This is the honest "where does
// the flow stand now" read: an attempt that re-judged only some stages
// leaves the others' newest verdicts standing from earlier attempts, and
// reading only MAX(attempt)'s rows renders those stages as never decided —
// the exact misread that showed a live run as hours-stuck (2026-08-24).
func (repositories *Repositories) ListNewestPipelineStages(
	ctx context.Context,
	taskID domain.TaskID,
) ([]PipelineStageRecord, error) {
	rows, err := repositories.database.sql.QueryContext(
		ctx,
		`SELECT r.task_id, r.attempt, r.stage_number, r.stage_name, r.state,
			r.gate_redacted, r.detail_redacted, r.evidence_json,
			r.started_at_unix_micros, r.finished_at_unix_micros, r.elapsed_measured,
			r.rationale_code, r.decision_rationale_redacted, r.decision_actor,
			r.candidate_model, r.verification_method, r.evidence_source,
			r.assurance_strength, r.independence, r.claims_json,
			r.reproducibility_json, r.telemetry_schema_version, r.evidence_level
		 FROM pipeline_stage_records r
		 JOIN (SELECT stage_number, MAX(attempt) AS attempt
			FROM pipeline_stage_records WHERE task_id = ?
			GROUP BY stage_number) newest
		 ON r.stage_number = newest.stage_number AND r.attempt = newest.attempt
		 WHERE r.task_id = ?
		 ORDER BY r.stage_number
		 LIMIT ?`,
		taskID, taskID, pipelineStageReadLimit,
	)
	if err != nil {
		return nil, classify("list newest pipeline stages", err)
	}
	defer func() { _ = rows.Close() }()
	return scanPipelineStageRows(rows)
}

// ListPipelineStagesForRun returns one exact run's flow in stage order. Run
// reports use this surface so a later run for the same task cannot be folded
// into the selected run's evidence.
func (repositories *Repositories) ListPipelineStagesForRun(
	ctx context.Context,
	taskID domain.TaskID,
	runID string,
	attempt uint64,
) ([]PipelineStageRecord, error) {
	if taskID.IsZero() || strings.TrimSpace(runID) == "" || attempt == 0 {
		return nil, errors.New("task, run, and attempt must identify a pipeline stage read")
	}
	rows, err := repositories.database.sql.QueryContext(ctx,
		`SELECT task_id, attempt, stage_number, stage_name, state,
			gate_redacted, detail_redacted, evidence_json,
			started_at_unix_micros, finished_at_unix_micros, elapsed_measured,
			rationale_code, decision_rationale_redacted, decision_actor,
			candidate_model, verification_method, evidence_source,
			assurance_strength, independence, claims_json,
			reproducibility_json, telemetry_schema_version, evidence_level
		 FROM pipeline_stage_records
		 WHERE task_id = ? AND run_id = ? AND attempt = ?
		 ORDER BY stage_number LIMIT ?`, taskID, runID, attempt, pipelineStageReadLimit)
	if err != nil {
		return nil, classify("list run pipeline stages", err)
	}
	defer func() { _ = rows.Close() }()
	return scanPipelineStageRows(rows)
}

// LastPipelineAttemptForRun returns the largest retained attempt owned by one run.
func (repositories *Repositories) LastPipelineAttemptForRun(ctx context.Context, taskID domain.TaskID, runID string) (uint64, error) {
	if taskID.IsZero() || strings.TrimSpace(runID) == "" {
		return 0, errors.New("task and run must identify a pipeline attempt read")
	}
	var highest uint64
	if err := repositories.database.sql.QueryRowContext(ctx,
		`SELECT COALESCE(MAX(attempt), 0) FROM pipeline_stage_records WHERE task_id = ? AND run_id = ?`, taskID, runID).Scan(&highest); err != nil {
		return 0, classify("read the highest run pipeline attempt", err)
	}
	return highest, nil
}

// digestOfStage names one stage record deterministically.
//
// The identity is derived rather than minted so that recording the same stage
// of the same attempt twice collides on its own primary key instead of
// producing a second, contradictory answer to one question.
func digestOfStage(
	taskID string,
	attempt uint64,
	stage pipeline.Number,
) string {
	return fmt.Sprintf("stage:%s:%d:%02d", taskID, attempt, stage)
}

// NextPipelineAttempt returns the attempt number one task's next run should
// record under (PIPE-003).
//
// It is derived from the ledger rather than counted elsewhere, because the
// ledger is where the number is used and the two cannot then disagree. A task
// with no recorded stages is on attempt one.
//
// The read is not transactional with the writes that follow it. Two runs
// starting for one task at the same instant could both compute the same
// attempt, and the stage table's ON CONFLICT would then merge them. That is
// bounded by the coordinator's own rule of at most one active task per
// repository; a stricter guarantee needs the attempt minted inside the
// transaction that creates the run, which is where it should move if that rule
// ever relaxes.
func (repositories *Repositories) NextPipelineAttempt(
	ctx context.Context,
	taskID domain.TaskID,
) (uint64, error) {
	if taskID.IsZero() {
		return 0, errors.New("task ID must not be empty")
	}
	var highest uint64
	if err := repositories.database.sql.QueryRowContext(
		ctx,
		`SELECT COALESCE(MAX(attempt), 0) FROM pipeline_stage_records WHERE task_id = ?`,
		taskID,
	).Scan(&highest); err != nil {
		return 0, classify("read the highest recorded pipeline attempt", err)
	}
	return highest + 1, nil
}
