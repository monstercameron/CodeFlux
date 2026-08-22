package storage

import (
	"errors"
	"testing"

	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/pipeline"
)

// TestPIPE144_EvidenceLevelRoundTripsThroughRealStorage proves every one of
// §10's positive levels survives a write and a re-read through real SQLite,
// not just through the in-memory value RecordPipelineStageResult returns.
func TestPIPE144_EvidenceLevelRoundTripsThroughRealStorage(t *testing.T) {
	repositories, task := createTaskFixture(t, 9800)

	stages := []pipeline.Number{
		pipeline.StageInstructions, pipeline.StageClarification,
		pipeline.StageAtomicInstructions, pipeline.StageProgram,
	}
	levels := []domain.AssuranceLevel{
		domain.AssuranceLevelFullyEvaluated, domain.AssuranceLevelModelVerified,
		domain.AssuranceLevelContractChecked, domain.AssuranceLevelRuntimeOnly,
	}
	for index, level := range levels {
		if _, err := repositories.RecordPipelineStageResult(t.Context(),
			RecordPipelineStage{
				TaskID: task.ID, Attempt: 1, Stage: stages[index],
				State: pipeline.StateSatisfied, DetailRedacted: "fixture",
				Evidence:      map[string]any{"fixture": true},
				EvidenceLevel: domain.MustEvidenceLevel(level),
			}); err != nil {
			t.Fatalf("recording stage at %q: %v", level, err)
		}
	}

	recorded, err := repositories.ListPipelineStages(t.Context(), task.ID, 1)
	if err != nil {
		t.Fatalf("listing: %v", err)
	}
	byStage := map[pipeline.Number]PipelineStageRecord{}
	for _, record := range recorded {
		byStage[record.Stage] = record
	}
	for index, level := range levels {
		record, ok := byStage[stages[index]]
		if !ok {
			t.Fatalf("stage %d was not recorded", stages[index])
		}
		got, known := record.EvidenceLevel.Level()
		if !known || got != level {
			t.Errorf("stage %d re-read as %+v (known=%v), want %q",
				stages[index], record.EvidenceLevel, known, level)
		}
	}
}

// TestPIPE144_SatisfiedAtRuntimeOnlyIsDistinguishableFromFullyEvaluated is
// the ticket's own named case, proven through the real ledger table rather
// than the domain type alone.
func TestPIPE144_SatisfiedAtRuntimeOnlyIsDistinguishableFromFullyEvaluated(t *testing.T) {
	repositories, task := createTaskFixture(t, 9810)

	if _, err := repositories.RecordPipelineStageResult(t.Context(),
		RecordPipelineStage{
			TaskID: task.ID, Attempt: 1, Stage: pipeline.StageInstructions,
			State: pipeline.StateSatisfied, DetailRedacted: "observed at runtime only",
			Evidence:      map[string]any{"fixture": true},
			EvidenceLevel: domain.MustEvidenceLevel(domain.AssuranceLevelRuntimeOnly),
		}); err != nil {
		t.Fatal(err)
	}
	if _, err := repositories.RecordPipelineStageResult(t.Context(),
		RecordPipelineStage{
			TaskID: task.ID, Attempt: 1, Stage: pipeline.StageClarification,
			State: pipeline.StateSatisfied, DetailRedacted: "exhaustively checked",
			Evidence:      map[string]any{"fixture": true},
			EvidenceLevel: domain.MustEvidenceLevel(domain.AssuranceLevelFullyEvaluated),
		}); err != nil {
		t.Fatal(err)
	}

	recorded, err := repositories.ListPipelineStages(t.Context(), task.ID, 1)
	if err != nil {
		t.Fatal(err)
	}
	byStage := map[pipeline.Number]PipelineStageRecord{}
	for _, record := range recorded {
		byStage[record.Stage] = record
	}
	runtimeOnly := byStage[pipeline.StageInstructions]
	fullyEvaluated := byStage[pipeline.StageClarification]

	if runtimeOnly.State != pipeline.StateSatisfied || fullyEvaluated.State != pipeline.StateSatisfied {
		t.Fatalf("fixture invariant broken: both rows must read satisfied (%q, %q)",
			runtimeOnly.State, fullyEvaluated.State)
	}
	if runtimeOnly.EvidenceLevel == fullyEvaluated.EvidenceLevel {
		t.Fatal("two stages satisfied at different levels read back identically")
	}
	if err := domain.RequireEvidenceLevel(
		runtimeOnly.EvidenceLevel, domain.AssuranceLevelFullyEvaluated); err == nil {
		t.Error("a runtime-only row satisfied a fully-evaluated policy")
	}
	if err := domain.RequireEvidenceLevel(
		fullyEvaluated.EvidenceLevel, domain.AssuranceLevelFullyEvaluated); err != nil {
		t.Errorf("a fully-evaluated row failed its own policy: %v", err)
	}
}

// TestPIPE144_APolicyAboveWhatWasRecordedIsRefusedReadingFromStorage proves
// the typed-refusal requirement end to end: a level read back from a real
// row, checked against a policy floor it does not meet, is refused with
// domain's typed error rather than a bare bool.
func TestPIPE144_APolicyAboveWhatWasRecordedIsRefusedReadingFromStorage(t *testing.T) {
	repositories, task := createTaskFixture(t, 9820)

	if _, err := repositories.RecordPipelineStageResult(t.Context(),
		RecordPipelineStage{
			TaskID: task.ID, Attempt: 1, Stage: pipeline.StageInstructions,
			State: pipeline.StateSatisfied, DetailRedacted: "contract matched",
			Evidence:      map[string]any{"fixture": true},
			EvidenceLevel: domain.MustEvidenceLevel(domain.AssuranceLevelContractChecked),
		}); err != nil {
		t.Fatal(err)
	}
	recorded, err := repositories.ListPipelineStages(t.Context(), task.ID, 1)
	if err != nil {
		t.Fatal(err)
	}
	err = domain.RequireEvidenceLevel(
		recorded[0].EvidenceLevel, domain.AssuranceLevelFullyEvaluated)
	if err == nil {
		t.Fatal("a fully-evaluated policy accepted a contract-checked row")
	}
	var shortfall *domain.EvidencePolicyShortfallError
	if !errors.As(err, &shortfall) {
		t.Fatalf("refusal is %T, want *domain.EvidencePolicyShortfallError", err)
	}
	if shortfall.Required != domain.AssuranceLevelFullyEvaluated {
		t.Errorf("shortfall.Required = %q, want fully-evaluated", shortfall.Required)
	}
	if level, known := shortfall.Recorded.Level(); !known || level != domain.AssuranceLevelContractChecked {
		t.Errorf("shortfall.Recorded = %+v, want contract-checked", shortfall.Recorded)
	}
}

// TestPIPE144_ALegacyRowWithNoRecordedLevelReadsAsUnknown covers the
// ticket's explicit legacy-row requirement against a real database: a row
// written with no evidence level recorded -- either because the caller left
// RecordPipelineStage.EvidenceLevel unset, or because it was written by raw
// SQL before this feature existed, relying on the column schema's DEFAULT of
// the empty string (migration 86) -- must read back as unknown, never the
// strongest claim.
func TestPIPE144_ALegacyRowWithNoRecordedLevelReadsAsUnknown(t *testing.T) {
	repositories, task := createTaskFixture(t, 9830)

	// Case 1: a caller of the current code that simply never sets the field.
	if _, err := repositories.RecordPipelineStageResult(t.Context(),
		RecordPipelineStage{
			TaskID: task.ID, Attempt: 1, Stage: pipeline.StageInstructions,
			State: pipeline.StateSatisfied, DetailRedacted: "no level given",
			Evidence: map[string]any{"fixture": true},
			// EvidenceLevel deliberately left at its zero value.
		}); err != nil {
		t.Fatal(err)
	}

	// Case 2: a genuinely pre-existing row, inserted directly the way a row
	// written before migration 86 added the column would read: the column
	// takes its schema DEFAULT '' because nothing supplies a value for it.
	if _, err := repositories.database.sql.ExecContext(t.Context(),
		`INSERT INTO pipeline_stage_records (
			id, task_id, attempt, stage_number, stage_name, state,
			gate_redacted, detail_redacted, evidence_json,
			started_at_unix_micros, finished_at_unix_micros, elapsed_measured,
			rationale_code, decision_rationale_redacted, decision_actor,
			candidate_model, verification_method, evidence_source,
			assurance_strength, independence, claims_json,
			reproducibility_json, telemetry_schema_version
		) VALUES (?, ?, ?, ?, ?, 'satisfied', ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		"legacy-row-fixture-9830", task.ID, 1, int(pipeline.StageClarification),
		"clarification", "the gate the legacy row claims to have checked",
		"a pre-migration-86 row", "{}", 1000, 1000, 0,
		"gate-held", "legacy", "mechanical", "", "unknown",
		"mechanical-rule-check", "none", "unknown", "[]", "{}", 1,
	); err != nil {
		t.Fatalf("inserting the pre-migration-86 fixture row: %v", err)
	}

	recorded, err := repositories.ListPipelineStages(t.Context(), task.ID, 1)
	if err != nil {
		t.Fatal(err)
	}
	byStage := map[pipeline.Number]PipelineStageRecord{}
	for _, record := range recorded {
		byStage[record.Stage] = record
	}

	for _, stage := range []pipeline.Number{pipeline.StageInstructions, pipeline.StageClarification} {
		record, ok := byStage[stage]
		if !ok {
			t.Fatalf("stage %d was not recorded", stage)
		}
		if record.EvidenceLevel.IsKnown() {
			t.Errorf("stage %d with no recorded level read as known: %+v",
				stage, record.EvidenceLevel)
		}
		if record.EvidenceLevel != domain.EvidenceLevelUnknown {
			t.Errorf("stage %d did not read as the unknown sentinel: %+v",
				stage, record.EvidenceLevel)
		}
		if level, known := record.EvidenceLevel.Level(); known && level == domain.AssuranceLevelFullyEvaluated {
			t.Errorf("stage %d's unrecorded level was promoted to fully-evaluated", stage)
		}
		if domain.RequireEvidenceLevel(record.EvidenceLevel, domain.AssuranceLevelRuntimeOnly) == nil {
			t.Errorf("stage %d's unknown level satisfied even the weakest policy", stage)
		}
	}
}
