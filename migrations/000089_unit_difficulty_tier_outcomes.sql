-- PIPE-090. Records, per decomposition unit, the difficulty tier PIPE-086's
-- rubric named it (a named tier from the closed set docs/plan.md §33 "The
-- Rating" declares: direct, conditional, structural, algorithmic) against
-- what actually happened building it, so the calibration question can be
-- answered directly: of the units rated structural, how many did the
-- cheapest rung handle unaided?
--
-- tier is nullable on purpose. A unit whose tier was never recorded -- because
-- the rating stage has not run, or a caller predates it -- must read back as
-- unknown, never silently as whichever tier happens to be most common; a
-- NULL is the only value that cannot be mistaken for a rating. cheapest_rung
-- is stamped from the run's own configured ladder at write time (the same
-- freeze-at-write-time posture MEM-022's routing-key projection takes),
-- rather than resolved later against settings that may since have changed,
-- so "did the cheapest rung handle it" always answers against the ladder
-- that was actually in force.
--
-- A LEAF table: nothing references it by foreign key. It references `runs`
-- and `tasks`, not the reverse. unit_id is free text naming the decomposition
-- unit (the planning graph's own component identity, PIPE-018a) rather than
-- a foreign key, because that identity is not exposed as a queryable primary
-- key this table can safely bind to.
CREATE TABLE unit_difficulty_tier_outcomes (
    id TEXT PRIMARY KEY,
    run_id TEXT NOT NULL REFERENCES runs(id),
    task_id TEXT NOT NULL REFERENCES tasks(id),
    unit_id TEXT NOT NULL CHECK (length(unit_id) BETWEEN 1 AND 255),
    tier TEXT CHECK (
        tier IS NULL OR tier IN ('direct', 'conditional', 'structural', 'algorithmic')
    ),
    starting_rung TEXT NOT NULL CHECK (length(starting_rung) BETWEEN 1 AND 255),
    finishing_rung TEXT NOT NULL CHECK (length(finishing_rung) BETWEEN 1 AND 255),
    cheapest_rung TEXT NOT NULL CHECK (length(cheapest_rung) BETWEEN 1 AND 255),
    outcome TEXT NOT NULL CHECK (outcome IN ('succeeded', 'failed')),
    recorded_at_unix_micros INTEGER NOT NULL CHECK (recorded_at_unix_micros >= 0),
    UNIQUE (run_id, unit_id)
) STRICT;

CREATE INDEX unit_difficulty_tier_outcomes_by_tier
    ON unit_difficulty_tier_outcomes(tier);

CREATE INDEX unit_difficulty_tier_outcomes_by_task
    ON unit_difficulty_tier_outcomes(task_id, recorded_at_unix_micros);

-- Historical record of what a unit's build actually did; immutable for the
-- same reason run_rung_ladder_progressions is (migration 000088).
CREATE TRIGGER unit_difficulty_tier_outcomes_immutable
BEFORE UPDATE ON unit_difficulty_tier_outcomes
BEGIN SELECT RAISE(ABORT, 'a unit difficulty tier outcome is immutable once recorded'); END;

CREATE TRIGGER unit_difficulty_tier_outcomes_reject_delete
BEFORE DELETE ON unit_difficulty_tier_outcomes
BEGIN SELECT RAISE(ABORT, 'unit difficulty tier outcomes are immutable history and are never deleted'); END;
