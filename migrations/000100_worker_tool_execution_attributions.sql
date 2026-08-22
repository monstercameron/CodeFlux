-- AUDIT-013 / AUDIT-015. A durable record binding one mediated command to
-- the exact worker OS process and lease that ran it, and to the exact
-- durable grant whose authority it consumed.
--
-- WHY THIS EXISTS. Reconciling M10-027 and M10-026/M10-042/M10-G01/M10-G02
-- found that the production agent tool-execution path never wrote a
-- permission_decisions row for its own automatic/task-scoped decisions and
-- never called UseOncePermissionDecision at all -- the consumption half of
-- the durable grant model had zero production callers, so an allow-once
-- grant could be replayed without limit despite the read-side machinery
-- (permission_grant_uses, the Used flag) already existing to prevent it.
-- Tool execution itself ran in the coordinator's own process
-- (agent_tooling.go's WorktreeToolExecutor), never inside the worker
-- subprocess internal/worker already launches, so no durable fact tied a
-- command to a worker's PID or lease at all.
--
-- This table is the seam that closes both gaps together, deliberately in one
-- row: worker_process_id and lease_id make attribution durable, and
-- permission_decision_id together with the denial_reason shape trigger below
-- make grant consumption and the attribution record commit or refuse as one
-- transaction (internal/storage/worker_tool_execution_repository.go's
-- ConsumeGrantForAttributedExecution) -- a grant consumed with no attributed
-- execution, or an attributed execution with no matching consumption, are
-- both defects this shape refuses to represent silently.
--
-- lease_id references worker_leases(id) rather than duplicating a lease
-- fact this database already tracks durably; worker_process_id is still
-- stored directly (denormalized from worker_leases.process_id at the moment
-- of attribution) so a row stays self-describing even if a caller queries it
-- without joining, and so the PID a security review reads here is the exact
-- one this row was attributed against, not whatever the lease says now.
CREATE TABLE worker_tool_execution_attributions (
    id TEXT PRIMARY KEY CHECK (length(id) BETWEEN 1 AND 255),
    task_id TEXT NOT NULL REFERENCES tasks(id),
    lease_id TEXT NOT NULL REFERENCES worker_leases(id),
    worker_process_id INTEGER NOT NULL CHECK (worker_process_id > 0),
    tool_name TEXT NOT NULL CHECK (length(tool_name) BETWEEN 1 AND 255),
    action_sha256 TEXT NOT NULL CHECK (
        length(action_sha256) = 64 AND action_sha256 NOT GLOB '*[^0-9a-f]*'
    ),
    -- NULL only for a tool this run's policy classified as needing no grant
    -- at all (an automatic, read-only action). Anything that did need one
    -- names the exact decision consumed -- or, for a denied row, the exact
    -- decision that almost but did not match, so a denial for substitution
    -- is forensically distinguishable from a denial for no grant existing.
    permission_decision_id TEXT REFERENCES permission_decisions(id),
    outcome TEXT NOT NULL CHECK (outcome IN ('attributed', 'denied')),
    denial_reason TEXT CHECK (
        denial_reason IS NULL
        OR (
            length(denial_reason) BETWEEN 1 AND 64
            AND denial_reason IN ('ungranted', 'substituted', 'replayed', 'expired')
        )
    ),
    -- The subprocess outcome is a second, later fact: it cannot be known
    -- until the mediated command this row authorized has actually finished,
    -- which is necessarily after the transaction that consumed the grant and
    -- wrote this row committed. exit_recorded separates "no outcome has
    -- arrived yet" from "the outcome was a failure" -- the same distinction
    -- FinishWorkerLease's ExitCode pointer preserves for a lease.
    exit_recorded INTEGER NOT NULL DEFAULT 0 CHECK (exit_recorded IN (0, 1)),
    exit_succeeded INTEGER CHECK (exit_succeeded IS NULL OR exit_succeeded IN (0, 1)),
    exit_summary TEXT CHECK (exit_summary IS NULL OR length(exit_summary) <= 2000),
    idempotency_key TEXT NOT NULL CHECK (length(idempotency_key) BETWEEN 1 AND 255),
    created_at_unix_micros INTEGER NOT NULL CHECK (created_at_unix_micros >= 0),
    completed_at_unix_micros INTEGER CHECK (
        completed_at_unix_micros IS NULL
        OR completed_at_unix_micros >= created_at_unix_micros
    ),
    UNIQUE (task_id, idempotency_key)
) STRICT;

CREATE INDEX worker_tool_execution_attributions_lease_idx
    ON worker_tool_execution_attributions (lease_id, created_at_unix_micros);

CREATE INDEX worker_tool_execution_attributions_decision_idx
    ON worker_tool_execution_attributions (permission_decision_id);

CREATE INDEX worker_tool_execution_attributions_task_idx
    ON worker_tool_execution_attributions (task_id, created_at_unix_micros);

-- A denied row must say why; an attributed row must not carry a denial
-- reason it never had. The database enforces this shape itself rather than
-- relying on every future caller to keep the two columns in step by hand.
CREATE TRIGGER worker_tool_execution_attributions_outcome_shape
BEFORE INSERT ON worker_tool_execution_attributions
WHEN (NEW.outcome = 'denied' AND NEW.denial_reason IS NULL)
    OR (NEW.outcome = 'attributed' AND NEW.denial_reason IS NOT NULL)
BEGIN
    SELECT RAISE(ABORT,
        'worker tool execution attribution outcome and denial reason disagree');
END;

-- The exit outcome may be attached exactly once, exactly after creation --
-- never as part of the row that consumed the grant (the subprocess has not
-- run yet at that point) and never a second time once it has arrived.
CREATE TRIGGER worker_tool_execution_attributions_exit_once
BEFORE UPDATE ON worker_tool_execution_attributions
WHEN OLD.exit_recorded = 1
BEGIN
    SELECT RAISE(ABORT,
        'worker tool execution outcome was already recorded');
END;

CREATE TRIGGER worker_tool_execution_attributions_immutable_delete
BEFORE DELETE ON worker_tool_execution_attributions
BEGIN
    SELECT RAISE(ABORT, 'worker tool execution attributions are immutable');
END;
