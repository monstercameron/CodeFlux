-- PIPE-072. A throttled run is not a stalled one: it needs its own explicit,
-- validated state, distinct from the run's own lifecycle state, so the run
-- timeline can show "waiting on provider" instead of collapsing that wait
-- into "working" (the run looks stalled) or "blocked" (a different fact --
-- something upstream did not happen). See
-- internal/domain.RunProviderWaitState and internal/domain.ValidateRunProviderWaitTransition.
--
-- A LEAF table: nothing references `run_provider_waits` by foreign key, so
-- this is an ordinary forward migration and not the CHECK-rebuild recipe
-- 000074/000075 needed. It references `runs` and `tasks`, not the reverse.
--
-- At most one OPEN wait (state = 'waiting-on-provider') exists per run at a
-- time. `run_provider_waits_one_open_per_run` is a partial unique index
-- enforcing that at the database boundary in addition to the application
-- validating it (defence in depth, the same posture the rest of this schema
-- takes): a run already waiting cannot be recorded waiting again without
-- first being resolved or abandoned.
CREATE TABLE run_provider_waits (
    id TEXT PRIMARY KEY,
    run_id TEXT NOT NULL REFERENCES runs(id),
    task_id TEXT NOT NULL REFERENCES tasks(id),
    state TEXT NOT NULL CHECK (state IN (
        'waiting-on-provider', 'resumed', 'abandoned'
    )),
    reason TEXT NOT NULL CHECK (length(reason) BETWEEN 1 AND 255),
    idempotency_key TEXT NOT NULL CHECK (length(idempotency_key) BETWEEN 1 AND 255),
    started_at_unix_micros INTEGER NOT NULL CHECK (started_at_unix_micros >= 0),
    resolved_at_unix_micros INTEGER CHECK (resolved_at_unix_micros >= started_at_unix_micros),
    revision INTEGER NOT NULL DEFAULT 0 CHECK (revision >= 0),
    UNIQUE (task_id, idempotency_key),
    CHECK ((state = 'waiting-on-provider') = (resolved_at_unix_micros IS NULL))
) STRICT;

CREATE UNIQUE INDEX run_provider_waits_one_open_per_run
    ON run_provider_waits(run_id) WHERE state = 'waiting-on-provider';

CREATE INDEX run_provider_waits_by_run
    ON run_provider_waits(run_id, started_at_unix_micros);

CREATE TRIGGER run_provider_waits_immutable_identity
BEFORE UPDATE ON run_provider_waits
WHEN NEW.id != OLD.id OR NEW.run_id != OLD.run_id OR NEW.task_id != OLD.task_id
  OR NEW.reason != OLD.reason OR NEW.idempotency_key != OLD.idempotency_key
  OR NEW.started_at_unix_micros != OLD.started_at_unix_micros
BEGIN SELECT RAISE(ABORT, 'run provider wait identity is immutable'); END;

-- Only an open wait may change: once resolved or abandoned it is a closed
-- historical record, mirroring RunProviderWaitState.IsTerminal().
CREATE TRIGGER run_provider_waits_no_reopen
BEFORE UPDATE ON run_provider_waits
WHEN OLD.state != 'waiting-on-provider'
BEGIN SELECT RAISE(ABORT, 'a resolved run provider wait cannot change again'); END;

CREATE TRIGGER run_provider_waits_reject_delete
BEFORE DELETE ON run_provider_waits
BEGIN SELECT RAISE(ABORT, 'run provider waits are immutable history and are never deleted'); END;
