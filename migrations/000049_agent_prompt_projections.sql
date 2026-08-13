CREATE TABLE agent_prompt_projections (
    id TEXT PRIMARY KEY CHECK (length(id) BETWEEN 1 AND 255),
    task_id TEXT NOT NULL REFERENCES tasks(id),
    run_id TEXT NOT NULL REFERENCES runs(id),
    round INTEGER NOT NULL CHECK (round >= 1),
    provider_adapter TEXT NOT NULL CHECK (
        length(provider_adapter) BETWEEN 1 AND 255
    ),
    provider_adapter_version TEXT NOT NULL CHECK (
        length(provider_adapter_version) BETWEEN 1 AND 255
    ),
    model_identifier TEXT NOT NULL CHECK (
        length(model_identifier) BETWEEN 1 AND 255
    ),
    model_revision TEXT NOT NULL CHECK (
        length(model_revision) BETWEEN 1 AND 255
    ),
    task_goal_bytes INTEGER NOT NULL CHECK (task_goal_bytes >= 0),
    repository_context_bytes INTEGER NOT NULL CHECK (
        repository_context_bytes >= 0
    ),
    plan_bytes INTEGER NOT NULL CHECK (plan_bytes >= 0),
    factual_events_bytes INTEGER NOT NULL CHECK (factual_events_bytes >= 0),
    tool_schemas_bytes INTEGER NOT NULL CHECK (tool_schemas_bytes >= 0),
    previous_results_bytes INTEGER NOT NULL CHECK (previous_results_bytes >= 0),
    total_projection_bytes INTEGER NOT NULL CHECK (total_projection_bytes >= 0),
    projection_sha256 TEXT NOT NULL CHECK (
        length(projection_sha256) = 64
        AND projection_sha256 NOT GLOB '*[^0-9a-f]*'
    ),
    projection_redacted_json TEXT NOT NULL CHECK (
        json_valid(projection_redacted_json)
        AND length(CAST(projection_redacted_json AS BLOB)) <= 32768
    ),
    created_at_unix_micros INTEGER NOT NULL CHECK (
        created_at_unix_micros >= 0
    )
) STRICT;

CREATE INDEX agent_prompt_projections_for_run
    ON agent_prompt_projections(run_id, created_at_unix_micros, id);

CREATE TRIGGER agent_prompt_projections_consistency
BEFORE INSERT ON agent_prompt_projections
WHEN NOT EXISTS (
    SELECT 1 FROM runs AS run
    WHERE run.id = NEW.run_id AND run.task_id = NEW.task_id
)
BEGIN
    SELECT RAISE(ABORT, 'prompt projection task/run binding is inconsistent');
END;

CREATE TRIGGER agent_prompt_projections_immutable_update
BEFORE UPDATE ON agent_prompt_projections
BEGIN
    SELECT RAISE(ABORT, 'prompt projections are immutable');
END;

CREATE TRIGGER agent_prompt_projections_immutable_delete
BEFORE DELETE ON agent_prompt_projections
BEGIN
    SELECT RAISE(ABORT, 'prompt projections are immutable');
END;
