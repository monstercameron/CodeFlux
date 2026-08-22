-- Widen the pipeline stage ledger's stage_number bound again, ahead of
-- PIPE-045's renumber to sixty-six stages (PIPE-045a).
--
-- Migration 000031 already rebuilt this table once, from a 32-stage bound to
-- a 64-stage one, and reasoned that the bound should outlive the flow's
-- current length rather than track it exactly: "a bound that has to be
-- migrated every time the flow gains a step is a bound that will be worked
-- around instead of raised." That reasoning held until PIPE-045's own
-- renumber, which needs sixty-six -- past the 64 ceiling 000031 left. Rather
-- than raise it to exactly 66 and repeat the same mistake at the next
-- insertion, it is raised to 128, matching pipeline_stage_repository.go's
-- own pipelineStageReadLimit: the two numbers describing "how many stages
-- could this table ever legitimately hold" should agree, and this migration
-- makes them agree again.
--
-- This migration does not renumber anything. No stage's persisted
-- stage_number or stage_name changes here, and no row's classification is
-- recomputed: it only widens the column the eventual renumber will need room
-- in. PIPE-045a's actual rekey -- ClassifyDecline reading a row's stage_name
-- rather than its stage_number, so a row written under today's numbering
-- keeps reading correctly once the flow's numbers move -- is a Go-level
-- change (internal/pipeline/decline.go), not a data migration; nothing here
-- depends on it or duplicates it.
--
-- SQLite cannot alter a CHECK constraint in place, so the table is rebuilt
-- the same way 000031 rebuilt it: a new table is created with the wider
-- bound, every row is copied across with an ordinary INSERT ... SELECT, the
-- old table is dropped, and the new one is renamed into its place. This is
-- deliberately NOT an UPDATE against the existing rows -- pipeline_stage_
-- records_immutable_update aborts every UPDATE against this table by design,
-- and defeating that guard (dropping the trigger before rewriting rows in
-- place, then recreating it) would be rewriting evidence rather than
-- reshaping its container. A copy-and-swap changes what the table looks
-- like without ever issuing an UPDATE against one of its rows, so the
-- immutability guard is respected throughout: it is dropped only alongside
-- the table it guards, never left in place while rows underneath it change.
--
-- Every column and check this table has accumulated since 000030 -- PIPE-006b's
-- elapsed_measured (000036) and the verification/decision telemetry columns
-- and pipeline_verification_coverage view (000046, 000055) -- is carried
-- forward unchanged; only stage_number's bound moves.

CREATE TABLE pipeline_stage_records_rebuilt (
    id TEXT PRIMARY KEY,
    task_id TEXT NOT NULL REFERENCES tasks(id),
    run_id TEXT REFERENCES runs(id),
    attempt INTEGER NOT NULL CHECK (attempt >= 1),
    -- Widened from 64 to 128 (see header). Still bounded, so a typo still
    -- cannot invent a stage; the bound is just no longer sized to the exact
    -- flow length it happened to fit when it was last touched.
    stage_number INTEGER NOT NULL CHECK (stage_number BETWEEN 1 AND 128),
    stage_name TEXT NOT NULL CHECK (length(stage_name) BETWEEN 1 AND 64),
    state TEXT NOT NULL CHECK (state IN (
        'satisfied', 'failed', 'skipped', 'blocked', 'not-implemented'
    )),
    gate_redacted TEXT NOT NULL CHECK (
        length(gate_redacted) BETWEEN 1 AND 512
    ),
    detail_redacted TEXT NOT NULL CHECK (
        length(detail_redacted) BETWEEN 0 AND 4096
    ),
    evidence_json TEXT NOT NULL CHECK (json_valid(evidence_json)),
    started_at_unix_micros INTEGER NOT NULL CHECK (
        started_at_unix_micros >= 0
    ),
    finished_at_unix_micros INTEGER NOT NULL CHECK (
        finished_at_unix_micros >= started_at_unix_micros
    ),
    elapsed_measured INTEGER NOT NULL DEFAULT 0
        CHECK (elapsed_measured IN (0, 1)),
    rationale_code TEXT NOT NULL DEFAULT 'historical-unknown'
        CHECK (length(rationale_code) BETWEEN 1 AND 64),
    decision_rationale_redacted TEXT NOT NULL
        DEFAULT 'historical record: decision rationale was not captured'
        CHECK (length(decision_rationale_redacted) BETWEEN 1 AND 4096),
    decision_actor TEXT NOT NULL DEFAULT 'unknown'
        CHECK (decision_actor IN ('unknown','mechanical','model','external','human')),
    candidate_model TEXT NOT NULL DEFAULT ''
        CHECK (length(candidate_model) <= 128),
    verification_method TEXT NOT NULL DEFAULT 'unknown'
        CHECK (verification_method IN (
            'unknown','not-applicable','static-analysis','contract-analysis','test-structure','unit-test',
            'property-test','fuzz','mutation','metamorphic','differential',
            'oracle-discrimination','build','execution',
            'benchmark','repetition','composite','manual'
        )),
    evidence_source TEXT NOT NULL DEFAULT 'unknown'
        CHECK (evidence_source IN (
            'unknown','agent-self-report','automated-validation-run','user-approval',
            'independent-replay-comparison','mechanical-rule-check','regression-oracle-run'
        )),
    assurance_strength TEXT NOT NULL DEFAULT 'none'
        CHECK (assurance_strength IN ('none','closure','supporting','strong')),
    independence TEXT NOT NULL DEFAULT 'unknown'
        CHECK (independence IN (
            'unknown','same-source','mechanically-derived','independent'
        )),
    claims_json TEXT NOT NULL DEFAULT '[]'
        CHECK (json_valid(claims_json) AND json_type(claims_json) = 'array'),
    reproducibility_json TEXT NOT NULL DEFAULT '{}'
        CHECK (json_valid(reproducibility_json) AND json_type(reproducibility_json) = 'object'),
    telemetry_schema_version INTEGER NOT NULL DEFAULT 0
        CHECK (telemetry_schema_version BETWEEN 0 AND 16),
    UNIQUE (task_id, attempt, stage_number)
) STRICT;

INSERT INTO pipeline_stage_records_rebuilt (
    id, task_id, run_id, attempt, stage_number, stage_name, state,
    gate_redacted, detail_redacted, evidence_json,
    started_at_unix_micros, finished_at_unix_micros, elapsed_measured,
    rationale_code, decision_rationale_redacted, decision_actor,
    candidate_model, verification_method, evidence_source,
    assurance_strength, independence, claims_json,
    reproducibility_json, telemetry_schema_version
)
SELECT
    id, task_id, run_id, attempt, stage_number, stage_name, state,
    gate_redacted, detail_redacted, evidence_json,
    started_at_unix_micros, finished_at_unix_micros, elapsed_measured,
    rationale_code, decision_rationale_redacted, decision_actor,
    candidate_model, verification_method, evidence_source,
    assurance_strength, independence, claims_json,
    reproducibility_json, telemetry_schema_version
FROM pipeline_stage_records;

-- The view is textual and resolves pipeline_stage_records by name at query
-- time, but it is dropped and recreated explicitly anyway, in the same
-- dependency order it would need if SQLite ever started enforcing it, rather
-- than relying on the absence of enforcement today.
DROP VIEW pipeline_verification_coverage;

DROP TRIGGER pipeline_stage_records_immutable_update;
DROP TRIGGER pipeline_stage_records_immutable_delete;
DROP TRIGGER pipeline_stage_records_satisfied_needs_evidence;
DROP TRIGGER pipeline_stage_records_unimplemented_claims_nothing;
DROP INDEX pipeline_stage_records_by_task;
DROP INDEX pipeline_stage_records_by_state;
DROP TABLE pipeline_stage_records;

ALTER TABLE pipeline_stage_records_rebuilt
    RENAME TO pipeline_stage_records;

CREATE INDEX pipeline_stage_records_by_task
    ON pipeline_stage_records (task_id, attempt, stage_number);

CREATE INDEX pipeline_stage_records_by_state
    ON pipeline_stage_records (state, stage_number);

CREATE TRIGGER pipeline_stage_records_immutable_update
BEFORE UPDATE ON pipeline_stage_records
BEGIN
    SELECT RAISE(ABORT, 'pipeline stage records are immutable');
END;

CREATE TRIGGER pipeline_stage_records_immutable_delete
BEFORE DELETE ON pipeline_stage_records
BEGIN
    SELECT RAISE(ABORT, 'pipeline stage records are immutable');
END;

CREATE TRIGGER pipeline_stage_records_satisfied_needs_evidence
BEFORE INSERT ON pipeline_stage_records
WHEN NEW.state = 'satisfied'
    AND json_type(NEW.evidence_json) NOT IN ('object', 'array')
BEGIN
    SELECT RAISE(
        ABORT,
        'a satisfied pipeline stage must record structured evidence'
    );
END;

CREATE TRIGGER pipeline_stage_records_unimplemented_claims_nothing
BEFORE INSERT ON pipeline_stage_records
WHEN NEW.state = 'not-implemented'
    AND json_type(NEW.evidence_json) = 'object'
    AND (SELECT count(*) FROM json_each(NEW.evidence_json)) > 0
BEGIN
    SELECT RAISE(
        ABORT,
        'a stage that is not implemented cannot record what it produced'
    );
END;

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
