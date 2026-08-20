-- MEM-035: the curation audit (Appendix A.7).
--
-- Auto-promotion mints a synthetic validation and moves candidate to validated
-- in one call, so a wrong fact promotes itself. Until now no person could
-- remove it short of editing SQLite -- and the moment a person CAN remove it,
-- the removal itself becomes something that has to be as traceable as the
-- extraction was. A curation nobody recorded is indistinguishable from a fact
-- that was never learned.
--
-- approval_id names the PERSON, never a model. The column is NOT NULL for that
-- reason: a curation with no approver is a mutation nobody authorised, and the
-- schema is where that becomes impossible rather than discouraged.

CREATE TABLE memory_curation_events (
    artifact_id TEXT NOT NULL REFERENCES memory_artifacts(id),
    revision_id TEXT REFERENCES memory_artifact_revisions(id),
    operation TEXT NOT NULL CHECK (operation IN ('correct', 'quarantine', 'retire', 'delete', 'propose')),
    approval_id TEXT NOT NULL CHECK (length(approval_id) BETWEEN 1 AND 255),
    reason_redacted TEXT NOT NULL CHECK (length(reason_redacted) BETWEEN 1 AND 2048),
    -- cascade_set_sha256 is delete-only: the digest of what the PREVIEW showed.
    -- A delete whose computed cascade no longer matches the previewed one is
    -- refused, and this column is what a later reader checks that against.
    cascade_set_sha256 TEXT CHECK (
        cascade_set_sha256 IS NULL
        OR (length(cascade_set_sha256) = 64 AND cascade_set_sha256 NOT GLOB '*[^0-9a-f]*')
    ),
    idempotency_key TEXT NOT NULL CHECK (length(idempotency_key) BETWEEN 1 AND 255),
    recorded_at_unix_micros INTEGER NOT NULL CHECK (recorded_at_unix_micros >= 0),
    PRIMARY KEY (artifact_id, idempotency_key)
) STRICT, WITHOUT ROWID;

CREATE INDEX memory_curation_events_by_artifact
    ON memory_curation_events(artifact_id, recorded_at_unix_micros);

-- Only a delete carries a cascade digest. A quarantine that named one would
-- claim a cascade set was previewed for an operation that previews nothing.
CREATE TRIGGER memory_curation_events_cascade_shape
BEFORE INSERT ON memory_curation_events
WHEN (NEW.operation = 'delete') != (NEW.cascade_set_sha256 IS NOT NULL)
BEGIN SELECT RAISE(ABORT, 'only a delete carries the cascade set it was previewed against'); END;

-- The audit is the thing that makes a wrong curation traceable, so it cannot
-- be edited by the person who performed one.
CREATE TRIGGER memory_curation_events_immutable_update
BEFORE UPDATE ON memory_curation_events
BEGIN SELECT RAISE(ABORT, 'memory curation events are immutable'); END;

CREATE TRIGGER memory_curation_events_immutable_delete
BEFORE DELETE ON memory_curation_events
BEGIN SELECT RAISE(ABORT, 'memory curation events are immutable'); END;
