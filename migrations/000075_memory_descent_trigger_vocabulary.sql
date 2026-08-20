-- MEM-068. Two more descent trigger reasons: `contradiction` and
-- `underspecified` (docs/memory-subsystem.md §4.8, §4.19).
--
-- `reason_code` is a closed CHECK on a STRICT table, so this is a rebuild --
-- the same wall MEM-051 went through, using the same recipe and a great deal
-- less of it, because `memory_descent_events` is a LEAF: nothing references it
-- by foreign key and no trigger anywhere else names it. The only things that go
-- with the table are its own one index and four triggers.
--
-- `PRAGMA defer_foreign_keys` is still set even though nothing here needs the
-- deferral, because the table's own children-free status is a fact about today
-- and the pragma costs nothing. What this migration genuinely relies on is the
-- ordering: build under a temporary name, drop, rename into place last.
--
-- WHY THE VOCABULARY GROWS BY EXACTLY TWO. A descent is expensive, so the
-- reasons for granting one are a closed list on purpose. These two are the
-- cases where the PROJECTION is the problem rather than the memory:
--   contradiction   -- the artifact has an open contradiction, so the compressed
--                      form asserts something under active question. Descending
--                      to the base lets the run see the claim and its dispute
--                      instead of a summary that shows neither.
--   underspecified  -- the request does not carry the fields the artifact's
--                      applicability predicate needs, so the projection cannot
--                      be known to apply. Descending is how the run finds out
--                      rather than assuming.
--
-- Neither threshold is FITTED. MEM-068 records that the shape of these triggers
-- needs the descent record distribution to justify it, and that distribution
-- needs runs. The vocabulary is what can be settled without data; the rates at
-- which they should fire are not, and `MemoryDescentDistribution` in
-- internal/storage/memory_descent_triggers.go is what will answer that.

PRAGMA defer_foreign_keys = ON;

CREATE TABLE memory_descent_events_rebuild (
    episode_id TEXT NOT NULL REFERENCES episodes(id),
    attempt_number INTEGER NOT NULL CHECK (attempt_number >= 1),
    gate_name TEXT NOT NULL CHECK (length(gate_name) BETWEEN 1 AND 64),
    artifact_revision_id TEXT NOT NULL REFERENCES memory_artifact_revisions(id),
    from_level INTEGER NOT NULL CHECK (from_level >= 1),
    to_level INTEGER NOT NULL CHECK (to_level >= 1),
    reason_code TEXT NOT NULL CHECK (reason_code IN (
        'gate-failure', 'agent-request', 'staleness',
        'contradiction', 'underspecified'
    )),
    granted INTEGER NOT NULL CHECK (granted IN (0, 1)),
    stop_reason TEXT CHECK (stop_reason IS NULL OR stop_reason IN (
        'already-at-floor', 'budget-cost', 'budget-count',
        'already-descended', 'not-presented'
    )),
    cost_micros INTEGER NOT NULL CHECK (cost_micros >= 0),
    routing_key TEXT NOT NULL CHECK (length(routing_key) BETWEEN 1 AND 128),
    projection_version TEXT NOT NULL CHECK (length(projection_version) BETWEEN 1 AND 64),
    recorded_at_unix_micros INTEGER NOT NULL CHECK (recorded_at_unix_micros >= 0),
    PRIMARY KEY (episode_id, attempt_number, artifact_revision_id, from_level)
) STRICT, WITHOUT ROWID;

INSERT INTO memory_descent_events_rebuild (
    episode_id, attempt_number, gate_name, artifact_revision_id, from_level,
    to_level, reason_code, granted, stop_reason, cost_micros, routing_key,
    projection_version, recorded_at_unix_micros
)
SELECT
    episode_id, attempt_number, gate_name, artifact_revision_id, from_level,
    to_level, reason_code, granted, stop_reason, cost_micros, routing_key,
    projection_version, recorded_at_unix_micros
FROM memory_descent_events;

DROP TABLE memory_descent_events;
ALTER TABLE memory_descent_events_rebuild RENAME TO memory_descent_events;

CREATE INDEX memory_descent_events_by_routing_key
    ON memory_descent_events(routing_key, projection_version);

-- A second index the distribution reader needs, and it is new here rather than
-- retrofitted later because the reader is the only thing that will ever ask
-- this question: how often did each trigger fire, and how often was it refused.
CREATE INDEX memory_descent_events_by_reason
    ON memory_descent_events(reason_code, granted);

CREATE TRIGGER memory_descent_events_stop_reason_shape
BEFORE INSERT ON memory_descent_events
WHEN (NEW.granted = 1) = (NEW.stop_reason IS NOT NULL)
BEGIN SELECT RAISE(ABORT, 'a granted descent carries no stop reason and a refused one must'); END;

CREATE TRIGGER memory_descent_events_descend_only
BEFORE INSERT ON memory_descent_events
WHEN NEW.granted = 1 AND NEW.to_level >= NEW.from_level
BEGIN SELECT RAISE(ABORT, 'a granted descent moves toward the evidence, never away from it'); END;

CREATE TRIGGER memory_descent_events_immutable_update
BEFORE UPDATE ON memory_descent_events
BEGIN SELECT RAISE(ABORT, 'memory descent events are immutable'); END;

CREATE TRIGGER memory_descent_events_immutable_delete
BEFORE DELETE ON memory_descent_events
BEGIN SELECT RAISE(ABORT, 'memory descent events are immutable'); END;
