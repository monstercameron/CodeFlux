-- Immutable verifier evaluations keyed by every input that can change their
-- answer. The pipeline scheduler does not consume this table yet; this is the
-- storage boundary that makes later reuse safe rather than approximate.
CREATE TABLE pipeline_stage_evaluations (
    id TEXT PRIMARY KEY CHECK (length(id) = 64 AND id NOT GLOB '*[^0-9a-f]*'),
    run_id TEXT NOT NULL REFERENCES runs(id),
    stage_number INTEGER NOT NULL CHECK (stage_number BETWEEN 1 AND 41),
    produced_tree_sha256 TEXT NOT NULL CHECK (length(produced_tree_sha256) = 64 AND produced_tree_sha256 NOT GLOB '*[^0-9a-f]*'),
    verifier_id TEXT NOT NULL CHECK (length(verifier_id) BETWEEN 1 AND 160 AND instr(verifier_id, char(0)) = 0),
    verifier_version TEXT NOT NULL CHECK (length(verifier_version) BETWEEN 1 AND 160 AND instr(verifier_version, char(0)) = 0),
    input_manifest_json TEXT NOT NULL CHECK (json_valid(input_manifest_json) AND json_type(input_manifest_json) = 'object' AND length(input_manifest_json) BETWEEN 2 AND 1048576),
    input_manifest_sha256 TEXT NOT NULL CHECK (length(input_manifest_sha256) = 64 AND input_manifest_sha256 NOT GLOB '*[^0-9a-f]*'),
    dependency_results_json TEXT NOT NULL CHECK (json_valid(dependency_results_json) AND json_type(dependency_results_json) = 'array' AND length(dependency_results_json) BETWEEN 2 AND 1048576),
    dependency_results_sha256 TEXT NOT NULL CHECK (length(dependency_results_sha256) = 64 AND dependency_results_sha256 NOT GLOB '*[^0-9a-f]*'),
    body_json TEXT NOT NULL CHECK (json_valid(body_json) AND json_type(body_json) = 'object' AND length(body_json) BETWEEN 2 AND 1048576),
    body_sha256 TEXT NOT NULL CHECK (length(body_sha256) = 64 AND body_sha256 NOT GLOB '*[^0-9a-f]*'),
    created_at_unix_micros INTEGER NOT NULL CHECK (created_at_unix_micros >= 0),
    UNIQUE (
        run_id, stage_number, produced_tree_sha256, verifier_id,
        verifier_version, input_manifest_sha256, dependency_results_sha256
    )
) STRICT;

CREATE INDEX pipeline_stage_evaluations_by_run_stage
ON pipeline_stage_evaluations(run_id, stage_number, created_at_unix_micros);

CREATE TRIGGER pipeline_stage_evaluations_immutable_update
BEFORE UPDATE ON pipeline_stage_evaluations
BEGIN
    SELECT RAISE(ABORT, 'pipeline stage evaluations are immutable');
END;

CREATE TRIGGER pipeline_stage_evaluations_immutable_delete
BEFORE DELETE ON pipeline_stage_evaluations
BEGIN
    SELECT RAISE(ABORT, 'pipeline stage evaluations are immutable');
END;
