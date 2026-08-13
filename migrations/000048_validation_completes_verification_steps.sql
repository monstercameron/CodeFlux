-- A selected validation command can be the first operation that executes a
-- test/build/static-analysis plan step. Its passed validation is both the
-- implementation evidence and the validation evidence for that verification
-- step. The original transition schema admitted validation attribution only
-- for implemented -> validated, which left such a step pending even after the
-- exact plan-bound command ran and passed.

DROP TRIGGER agent_plan_step_transitions_consistency;
DROP TRIGGER agent_plan_step_transitions_immutable_update;
DROP TRIGGER agent_plan_step_transitions_immutable_delete;
DROP INDEX agent_plan_step_transitions_by_run_step;

ALTER TABLE agent_plan_step_transitions
    RENAME TO agent_plan_step_transitions_before_verification_completion;

CREATE TABLE agent_plan_step_transitions (
    id TEXT PRIMARY KEY CHECK (length(id) BETWEEN 1 AND 255),
    task_id TEXT NOT NULL REFERENCES tasks(id),
    run_id TEXT NOT NULL REFERENCES run_plan_bindings(run_id),
    plan_revision INTEGER NOT NULL CHECK (plan_revision >= 1),
    plan_step_id TEXT NOT NULL,
    sequence INTEGER NOT NULL CHECK (sequence >= 1),
    from_state TEXT NOT NULL CHECK (from_state IN (
        'pending', 'in-progress', 'implemented', 'validated', 'failed',
        'skipped'
    )),
    to_state TEXT NOT NULL CHECK (to_state IN (
        'pending', 'in-progress', 'implemented', 'validated', 'failed',
        'skipped'
    )),
    reason_redacted TEXT NOT NULL CHECK (
        length(reason_redacted) BETWEEN 1 AND 2048
    ),
    model_request_id TEXT REFERENCES provider_logical_requests(id),
    validation_id TEXT REFERENCES validations(id),
    tool_request_id TEXT REFERENCES agent_tool_requests(id),
    idempotency_key TEXT NOT NULL CHECK (
        length(idempotency_key) BETWEEN 1 AND 255
    ),
    created_at_unix_micros INTEGER NOT NULL CHECK (
        created_at_unix_micros >= 0
    ),
    UNIQUE (run_id, idempotency_key),
    UNIQUE (run_id, plan_step_id, sequence),
    FOREIGN KEY (task_id, plan_revision, plan_step_id)
        REFERENCES agent_plan_steps(task_id, plan_revision, step_id),
    CHECK (from_state != to_state),
    CHECK (
        (model_request_id IS NOT NULL AND validation_id IS NULL)
        OR (model_request_id IS NULL AND validation_id IS NOT NULL)
    ),
    CHECK (
        validation_id IS NULL
        OR (
            from_state IN ('pending', 'implemented')
            AND to_state = 'validated'
            AND tool_request_id IS NULL
        )
    )
) STRICT;

INSERT INTO agent_plan_step_transitions (
    id, task_id, run_id, plan_revision, plan_step_id, sequence,
    from_state, to_state, reason_redacted, model_request_id,
    validation_id, tool_request_id, idempotency_key,
    created_at_unix_micros
)
SELECT
    id, task_id, run_id, plan_revision, plan_step_id, sequence,
    from_state, to_state, reason_redacted, model_request_id,
    validation_id, tool_request_id, idempotency_key,
    created_at_unix_micros
FROM agent_plan_step_transitions_before_verification_completion;

DROP TABLE agent_plan_step_transitions_before_verification_completion;

CREATE TRIGGER agent_plan_step_transitions_consistency
BEFORE INSERT ON agent_plan_step_transitions
WHEN NOT EXISTS (
    SELECT 1
    FROM run_plan_bindings AS binding
    WHERE binding.run_id = NEW.run_id
      AND binding.task_id = NEW.task_id
      AND binding.plan_revision = NEW.plan_revision
      AND (
          (
              NEW.model_request_id IS NOT NULL
              AND EXISTS (
                  SELECT 1
                  FROM provider_logical_requests AS request
                  WHERE request.id = NEW.model_request_id
                    AND request.task_id = binding.task_id
                    AND request.run_id = binding.run_id
              )
          )
          OR (
              NEW.validation_id IS NOT NULL
              AND EXISTS (
                  SELECT 1
                  FROM validations AS validation
                  WHERE validation.id = NEW.validation_id
                    AND validation.task_id = binding.task_id
                    AND validation.run_id = binding.run_id
                    AND validation.state = 'passed'
              )
          )
      )
      AND (
          NEW.tool_request_id IS NULL
          OR EXISTS (
              SELECT 1
              FROM agent_tool_requests AS tool
              WHERE tool.id = NEW.tool_request_id
                AND tool.task_id = NEW.task_id
                AND tool.run_id = NEW.run_id
                AND tool.plan_revision = NEW.plan_revision
                AND tool.plan_step_id = NEW.plan_step_id
                AND tool.model_request_id = NEW.model_request_id
          )
      )
      AND (
          NEW.validation_id IS NULL
          OR NEW.from_state = 'implemented'
          OR (
              NEW.from_state = 'pending'
              AND EXISTS (
                  SELECT 1
                  FROM agent_plan_steps AS step
                  WHERE step.task_id = NEW.task_id
                    AND step.plan_revision = NEW.plan_revision
                    AND step.step_id = NEW.plan_step_id
                    AND step.step_kind IN (
                        'test', 'build', 'static-analysis'
                    )
              )
          )
      )
)
BEGIN
    SELECT RAISE(ABORT, 'plan step transition attribution is inconsistent');
END;

CREATE TRIGGER agent_plan_step_transitions_immutable_update
BEFORE UPDATE ON agent_plan_step_transitions
BEGIN
    SELECT RAISE(ABORT, 'plan step transitions are immutable');
END;

CREATE TRIGGER agent_plan_step_transitions_immutable_delete
BEFORE DELETE ON agent_plan_step_transitions
BEGIN
    SELECT RAISE(ABORT, 'plan step transitions are immutable');
END;

CREATE INDEX agent_plan_step_transitions_by_run_step
    ON agent_plan_step_transitions(
        run_id, plan_step_id, created_at_unix_micros
    );
