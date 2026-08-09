-- Retain the primitive facts behind pipeline verdicts and repair routing.
-- Historical rows keep explicit unknown values; the migration does not infer
-- provenance, independence, or strength that the old records never carried.

ALTER TABLE pipeline_stage_records ADD COLUMN rationale_code TEXT NOT NULL
    DEFAULT 'historical-unknown' CHECK (length(rationale_code) BETWEEN 1 AND 64);
ALTER TABLE pipeline_stage_records ADD COLUMN decision_rationale_redacted TEXT NOT NULL
    DEFAULT 'historical record: decision rationale was not captured'
    CHECK (length(decision_rationale_redacted) BETWEEN 1 AND 4096);
ALTER TABLE pipeline_stage_records ADD COLUMN decision_actor TEXT NOT NULL
    DEFAULT 'unknown' CHECK (decision_actor IN ('unknown','mechanical','model','external','human'));
ALTER TABLE pipeline_stage_records ADD COLUMN candidate_model TEXT NOT NULL DEFAULT ''
    CHECK (length(candidate_model) <= 128);
ALTER TABLE pipeline_stage_records ADD COLUMN verification_method TEXT NOT NULL
    DEFAULT 'unknown' CHECK (verification_method IN (
        'unknown','not-applicable','static-analysis','contract-analysis','test-structure','unit-test',
        'property-test','fuzz','mutation','metamorphic','differential',
        'oracle-discrimination','build','execution',
        'benchmark','repetition','composite','manual'
    ));
ALTER TABLE pipeline_stage_records ADD COLUMN evidence_source TEXT NOT NULL
    DEFAULT 'unknown' CHECK (evidence_source IN (
        'unknown','agent-self-report','automated-validation-run','user-approval',
        'independent-replay-comparison','mechanical-rule-check','regression-oracle-run'
    ));
ALTER TABLE pipeline_stage_records ADD COLUMN assurance_strength TEXT NOT NULL
    DEFAULT 'none' CHECK (assurance_strength IN ('none','closure','supporting','strong'));
ALTER TABLE pipeline_stage_records ADD COLUMN independence TEXT NOT NULL
    DEFAULT 'unknown' CHECK (independence IN (
        'unknown','same-source','mechanically-derived','independent'
    ));
ALTER TABLE pipeline_stage_records ADD COLUMN claims_json TEXT NOT NULL DEFAULT '[]'
    CHECK (json_valid(claims_json) AND json_type(claims_json) = 'array');
ALTER TABLE pipeline_stage_records ADD COLUMN reproducibility_json TEXT NOT NULL DEFAULT '{}'
    CHECK (json_valid(reproducibility_json) AND json_type(reproducibility_json) = 'object');
ALTER TABLE pipeline_stage_records ADD COLUMN telemetry_schema_version INTEGER NOT NULL DEFAULT 0
    CHECK (telemetry_schema_version BETWEEN 0 AND 16);

-- This view is the verification-coverage matrix: one semantic claim per row,
-- joined to the method, provenance, strength, independence, and exact stage
-- outcome supporting it. It is derived from immutable stage facts.
CREATE VIEW pipeline_verification_coverage AS
SELECT
    record.task_id,
    record.attempt,
    record.stage_number,
    record.stage_name,
    claim.value AS claim_id,
    record.state,
    record.verification_method,
    record.evidence_source,
    record.assurance_strength,
    record.independence,
    record.candidate_model,
    record.rationale_code,
    record.decision_rationale_redacted,
    record.started_at_unix_micros,
    record.finished_at_unix_micros,
    record.elapsed_measured,
    CASE WHEN record.elapsed_measured = 1
        THEN record.finished_at_unix_micros - record.started_at_unix_micros
        ELSE NULL END AS duration_micros,
    record.evidence_json,
    record.reproducibility_json
FROM pipeline_stage_records AS record, json_each(record.claims_json) AS claim;

ALTER TABLE episode_attempt_transitions ADD COLUMN routing_rationale_redacted TEXT NOT NULL
    DEFAULT 'historical record: routing rationale was not captured'
    CHECK (length(routing_rationale_redacted) BETWEEN 1 AND 4096);
ALTER TABLE episode_attempt_transitions ADD COLUMN routing_actor TEXT NOT NULL
    DEFAULT 'unknown' CHECK (routing_actor IN ('unknown','mechanical','model','external','human'));
ALTER TABLE episode_attempt_transitions ADD COLUMN next_rung TEXT NOT NULL DEFAULT ''
    CHECK (length(next_rung) <= 64);
ALTER TABLE episode_attempt_transitions ADD COLUMN progress_vector_json TEXT NOT NULL DEFAULT '{}'
    CHECK (json_valid(progress_vector_json) AND json_type(progress_vector_json) = 'object');
ALTER TABLE episode_attempt_transitions ADD COLUMN telemetry_schema_version INTEGER NOT NULL DEFAULT 0
    CHECK (telemetry_schema_version BETWEEN 0 AND 16);
