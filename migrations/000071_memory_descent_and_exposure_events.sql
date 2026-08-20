-- MEM-072: the two tables the mid-run half of retrieval needs (Appendix A.3
-- and A.4).
--
-- THEY ARE SEPARATE, AND KEEPING THEM SO IS THE POINT. A descent record says a
-- descent DECISION was made -- granted or refused, with its trigger and gate.
-- An exposure record says an artifact reached a prompt. Folding them together
-- would give "a descent was refused" and "a descent was performed" the same row
-- shape, and the drill-through metric is exactly the ratio between those two.
--
-- memory_descent_events is the calibration data for entry depth AND the
-- drill-through term inside it, which makes it the highest-value table in the
-- design: without it, MEM-065's drill-through term reads an absent rate forever
-- and the ratchet's brake never has anything to brake against.

-- A.3: per-injection exposure.
--
-- episodes.advisory_exposure stays exactly as it is. It is a write-once boolean
-- and the exit checks that read it are unchanged; it cannot carry a vector, and
-- widening it would change what those checks mean.
CREATE TABLE memory_injection_exposure_events (
    episode_id TEXT NOT NULL REFERENCES episodes(id),
    attempt_number INTEGER NOT NULL CHECK (attempt_number >= 1),
    surface TEXT NOT NULL CHECK (length(surface) BETWEEN 1 AND 64),
    artifact_revision_id TEXT NOT NULL REFERENCES memory_artifact_revisions(id),
    level INTEGER NOT NULL CHECK (level >= 1),
    polarity TEXT NOT NULL CHECK (polarity IN ('positive', 'negative', 'constraint', 'descriptive')),
    -- artifact_set_sha256 identifies the WHOLE set this item was shown with. An
    -- experiment keys on it: two runs shown the same items in the same order
    -- received the same treatment, and one shown a superset did not.
    artifact_set_sha256 TEXT NOT NULL CHECK (
        length(artifact_set_sha256) = 64 AND artifact_set_sha256 NOT GLOB '*[^0-9a-f]*'
    ),
    projection_version TEXT NOT NULL CHECK (length(projection_version) BETWEEN 1 AND 64),
    recorded_at_unix_micros INTEGER NOT NULL CHECK (recorded_at_unix_micros >= 0),
    PRIMARY KEY (episode_id, attempt_number, surface, artifact_revision_id)
) STRICT, WITHOUT ROWID;

CREATE INDEX memory_injection_exposure_events_by_revision
    ON memory_injection_exposure_events(artifact_revision_id);

-- An exposure is a fact about what a model was shown. Rewriting one would make
-- the contamination record -- the thing independence checks read -- editable
-- after the fact.
CREATE TRIGGER memory_injection_exposure_events_immutable_update
BEFORE UPDATE ON memory_injection_exposure_events
BEGIN SELECT RAISE(ABORT, 'memory injection exposure events are immutable'); END;

CREATE TRIGGER memory_injection_exposure_events_immutable_delete
BEFORE DELETE ON memory_injection_exposure_events
BEGIN SELECT RAISE(ABORT, 'memory injection exposure events are immutable'); END;

-- A.4: descent records.
CREATE TABLE memory_descent_events (
    episode_id TEXT NOT NULL REFERENCES episodes(id),
    attempt_number INTEGER NOT NULL CHECK (attempt_number >= 1),
    gate_name TEXT NOT NULL CHECK (length(gate_name) BETWEEN 1 AND 64),
    artifact_revision_id TEXT NOT NULL REFERENCES memory_artifact_revisions(id),
    from_level INTEGER NOT NULL CHECK (from_level >= 1),
    to_level INTEGER NOT NULL CHECK (to_level >= 1),
    reason_code TEXT NOT NULL CHECK (reason_code IN (
        'gate-failure', 'agent-request', 'staleness'
    )),
    granted INTEGER NOT NULL CHECK (granted IN (0, 1)),
    -- stop_reason is NULL exactly when the descent was granted. A refusal that
    -- named no reason would be a decision nobody could act on.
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

CREATE INDEX memory_descent_events_by_routing_key
    ON memory_descent_events(routing_key, projection_version);

-- Granted and refused are structurally distinguishable, which is what keeps the
-- drill-through metric from silently counting refusals as descents.
CREATE TRIGGER memory_descent_events_stop_reason_shape
BEFORE INSERT ON memory_descent_events
WHEN (NEW.granted = 1) = (NEW.stop_reason IS NOT NULL)
BEGIN SELECT RAISE(ABORT, 'a granted descent carries no stop reason and a refused one must'); END;

-- Descent is toward the evidence: a lower level is more explicit. A descent
-- that raised the level would be a compression wearing a descent's name.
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
