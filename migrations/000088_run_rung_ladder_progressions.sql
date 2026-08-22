-- PIPE-084. Records, once per run, the three rungs the ladder's own settings
-- need to be calibrated against: the rung the difficulty rating (§33 "The
-- Rating") predicted, the rung MEM-024/MEM-026/MEM-028's seeding actually
-- started the run on, and the rung the run finished on -- whether it never
-- climbed, climbed several rungs, or failed before reaching a verdict.
--
-- All three are recorded together, at the point the run's outcome is known,
-- rather than updated across the run's lifetime: a row that could still be
-- edited after the fact could quietly "correct" a finishing rung to match the
-- seed, which is exactly the dishonesty the ticket forbids. finishing_rung is
-- therefore NOT NULL like the other two -- a run that failed before finishing
-- still names the last rung it was actually on, never a blank or a silent
-- default back to seeded_rung.
--
-- routing_key_projection_version and seeding_disposition carry MEM-022's
-- projection version and MEM-028's seeded/exploring flag. Both are nullable:
-- neither MEM-022 nor MEM-028 exists yet, so a caller that cannot supply them
-- honestly records NULL rather than a fabricated value. Once they land, their
-- writers pass real values through the same columns; nothing here forecloses
-- that.
--
-- A LEAF table: nothing references it by foreign key. It references `runs`
-- and `tasks`, not the reverse.
CREATE TABLE run_rung_ladder_progressions (
    id TEXT PRIMARY KEY,
    run_id TEXT NOT NULL UNIQUE REFERENCES runs(id),
    task_id TEXT NOT NULL REFERENCES tasks(id),
    predicted_rung TEXT NOT NULL CHECK (length(predicted_rung) BETWEEN 1 AND 255),
    seeded_rung TEXT NOT NULL CHECK (length(seeded_rung) BETWEEN 1 AND 255),
    finishing_rung TEXT NOT NULL CHECK (length(finishing_rung) BETWEEN 1 AND 255),
    outcome TEXT NOT NULL CHECK (outcome IN ('succeeded', 'failed')),
    routing_key_projection_version TEXT CHECK (
        routing_key_projection_version IS NULL
        OR length(routing_key_projection_version) BETWEEN 1 AND 255
    ),
    seeding_disposition TEXT NOT NULL DEFAULT 'unknown' CHECK (
        seeding_disposition IN ('seeded', 'exploring', 'unknown')
    ),
    recorded_at_unix_micros INTEGER NOT NULL CHECK (recorded_at_unix_micros >= 0)
) STRICT;

CREATE INDEX run_rung_ladder_progressions_by_task
    ON run_rung_ladder_progressions(task_id, recorded_at_unix_micros);

CREATE INDEX run_rung_ladder_progressions_by_finishing_rung
    ON run_rung_ladder_progressions(finishing_rung);

-- The row is a historical record of what a run actually did. Nothing about a
-- finished run's rungs or outcome should change after the fact, which is the
-- same posture run_provider_waits and other immutable ledgers in this schema
-- take (see migration 000085).
CREATE TRIGGER run_rung_ladder_progressions_immutable
BEFORE UPDATE ON run_rung_ladder_progressions
BEGIN SELECT RAISE(ABORT, 'a run rung ladder progression is immutable once recorded'); END;

CREATE TRIGGER run_rung_ladder_progressions_reject_delete
BEFORE DELETE ON run_rung_ladder_progressions
BEGIN SELECT RAISE(ABORT, 'run rung ladder progressions are immutable history and are never deleted'); END;
