-- A run may validate more than one immutable produced-tree revision while it
-- converges or recovers. Round and command ordinal describe a pass; they are
-- not the operation identity. The idempotency key already binds the exact
-- validation series/tree and is the correct immutable key.
ALTER TABLE plan_validation_operations RENAME TO plan_validation_operations_v1;

CREATE TABLE plan_validation_operations (
    task_id TEXT NOT NULL REFERENCES tasks(id),
    run_id TEXT NOT NULL REFERENCES run_validation_profiles(run_id),
    plan_revision INTEGER NOT NULL CHECK (plan_revision >= 1),
    profile_digest TEXT NOT NULL CHECK (length(profile_digest) = 64 AND profile_digest NOT GLOB '*[^0-9a-f]*'),
    round INTEGER NOT NULL CHECK (round >= 0),
    ordinal INTEGER NOT NULL CHECK (ordinal >= 1),
    validation_id TEXT NOT NULL UNIQUE REFERENCES validations(id),
    command_id TEXT NOT NULL CHECK (length(command_id) BETWEEN 1 AND 255),
    command_fingerprint TEXT NOT NULL CHECK (length(command_fingerprint) = 64 AND command_fingerprint NOT GLOB '*[^0-9a-f]*'),
    command_execution_id TEXT REFERENCES command_executions(id),
    plan_step_ids_json TEXT NOT NULL CHECK (json_valid(plan_step_ids_json) AND json_type(plan_step_ids_json) = 'array' AND json_array_length(plan_step_ids_json) BETWEEN 1 AND 64),
    validation_passed INTEGER NOT NULL CHECK (validation_passed IN (0, 1)),
    presentation_redacted_json TEXT NOT NULL CHECK (length(presentation_redacted_json) BETWEEN 2 AND 1048576 AND json_valid(presentation_redacted_json)),
    presentation_sha256 TEXT NOT NULL CHECK (length(presentation_sha256) = 64 AND presentation_sha256 NOT GLOB '*[^0-9a-f]*'),
    failure_present INTEGER NOT NULL CHECK (failure_present IN (0, 1)),
    failure_changed_files_json TEXT NOT NULL CHECK (json_valid(failure_changed_files_json) AND json_type(failure_changed_files_json) = 'array'),
    failure_plan_step_ids_json TEXT NOT NULL CHECK (json_valid(failure_plan_step_ids_json) AND json_type(failure_plan_step_ids_json) = 'array'),
    output_truncated INTEGER NOT NULL CHECK (output_truncated IN (0, 1)),
    operation_digest TEXT NOT NULL CHECK (length(operation_digest) = 64 AND operation_digest NOT GLOB '*[^0-9a-f]*'),
    idempotency_key TEXT NOT NULL CHECK (length(idempotency_key) BETWEEN 1 AND 255),
    created_at_unix_micros INTEGER NOT NULL CHECK (created_at_unix_micros >= 0),
    PRIMARY KEY (run_id, idempotency_key),
    FOREIGN KEY (task_id, plan_revision) REFERENCES agent_plan_revisions(task_id, revision)
) STRICT;

INSERT INTO plan_validation_operations SELECT * FROM plan_validation_operations_v1;
DROP TABLE plan_validation_operations_v1;

CREATE INDEX plan_validation_operations_pass
ON plan_validation_operations(run_id, round, ordinal, created_at_unix_micros);

CREATE TRIGGER plan_validation_operations_consistency
BEFORE INSERT ON plan_validation_operations
WHEN NOT EXISTS (
    SELECT 1
    FROM run_validation_profiles AS profile
    JOIN validations AS validation
      ON validation.id = NEW.validation_id
     AND validation.task_id = profile.task_id
     AND validation.run_id = profile.run_id
     AND validation.profile_name = profile.profile_name
    WHERE profile.run_id = NEW.run_id
      AND profile.task_id = NEW.task_id
      AND profile.plan_revision = NEW.plan_revision
      AND profile.profile_digest = NEW.profile_digest
      AND json_extract(profile.commands_json, '$[' || (NEW.ordinal - 1) || '].ordinal') = NEW.ordinal
      AND json_extract(profile.commands_json, '$[' || (NEW.ordinal - 1) || '].command_id') = NEW.command_id
      AND json_extract(profile.commands_json, '$[' || (NEW.ordinal - 1) || '].command_fingerprint') = NEW.command_fingerprint
      AND json(json_extract(profile.commands_json, '$[' || (NEW.ordinal - 1) || '].plan_step_ids')) = json(NEW.plan_step_ids_json)
      AND ((NEW.validation_passed = 1 AND validation.state = 'passed') OR (NEW.validation_passed = 0 AND validation.state != 'passed'))
      AND ((validation.state = 'passed' AND NEW.failure_present = 0 AND json_array_length(NEW.failure_changed_files_json) = 0 AND json_array_length(NEW.failure_plan_step_ids_json) = 0 AND NEW.output_truncated = 0) OR (validation.state IN ('failed', 'cancelled') AND NEW.failure_present = 1))
      AND (NEW.command_execution_id IS NULL OR EXISTS (
          SELECT 1 FROM command_executions AS command
          WHERE command.id = NEW.command_execution_id
            AND command.task_id = NEW.task_id
            AND command.run_id = NEW.run_id
      ))
)
BEGIN
    SELECT RAISE(ABORT, 'validation operation attribution is inconsistent');
END;

CREATE TRIGGER plan_validation_operations_immutable_update
BEFORE UPDATE ON plan_validation_operations
BEGIN
    SELECT RAISE(ABORT, 'validation operations are immutable');
END;

CREATE TRIGGER plan_validation_operations_immutable_delete
BEFORE DELETE ON plan_validation_operations
BEGIN
    SELECT RAISE(ABORT, 'validation operations are immutable');
END;
