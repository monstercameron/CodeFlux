-- PIPE-169a. Virtual outputs: generated content that lives as a row and is
-- written to the filesystem only when someone asks for it.
--
-- WHY A SIDE TABLE RATHER THAN A NEW artifacts STORAGE CLASS. The obvious
-- move is to extend artifacts.storage_class with a 'virtual-output' value, and
-- it is the wrong one, because storage_class is a RETENTION policy -- its own
-- doc comment says so: "how long one artifact is worth keeping ... evidence
-- for a review outlives scratch output from a failed attempt". Virtualness is
-- a MATERIALIZATION policy, and the two are orthogonal: a run report is
-- permanent-evidence AND virtual, a failed attempt's dump can be
-- bounded-failure AND virtual. Folding one into the other would force every
-- virtual output to give up saying how long it is worth keeping, which is a
-- fact the sweeper needs.
--
-- The second reason is that artifacts cannot express this table's own query.
-- A virtual output is listed BY RUN; artifacts carries project_id, an optional
-- repository_id, and an optional task_id, and no run at all. A task has many
-- runs, so task attribution cannot answer "what did this run produce".
--
-- The precedent is in this same schema: migration 000041 added
-- artifact_task_attributions rather than reshaping artifacts, for exactly this
-- reason -- artifacts dedupes content by (project_id, content_hash), so
-- anything that varies per producer of identical bytes needs its own row.
-- Two runs emitting a byte-identical report share one content row and keep
-- their own virtual_outputs row, which is the same shape and the same reason.
--
-- CONTENT IS NOT DUPLICATED HERE. The bytes live in artifacts.sanitized_content
-- and are reached through artifact_id, so this is a classification and lookup
-- table, not a parallel content store.

CREATE TABLE virtual_outputs (
    -- ref is the handle a caller holds and later materializes. It is derived
    -- from the run, kind, name and content digest rather than minted, so
    -- re-recording the same output is idempotent and a caller that lost its
    -- ref can recompute it from what it already knows.
    ref TEXT PRIMARY KEY CHECK (length(ref) = 64 AND ref NOT GLOB '*[^0-9a-f]*'),
    artifact_id TEXT NOT NULL REFERENCES artifacts(id),
    run_id TEXT NOT NULL REFERENCES runs(id),
    kind TEXT NOT NULL CHECK (length(kind) BETWEEN 1 AND 255),
    name TEXT NOT NULL CHECK (length(name) BETWEEN 1 AND 1024),
    -- Bounded here as well as in Go, because a bound only enforced by the
    -- writer is a bound the next writer can forget. 16 MiB is the registered
    -- per-blob ceiling (VirtualOutputMaximumBytes); the lower bound of 1 is
    -- the empty-content refusal restated in SQL.
    size_bytes INTEGER NOT NULL CHECK (size_bytes BETWEEN 1 AND 16777216),
    created_at_unix_micros INTEGER NOT NULL CHECK (created_at_unix_micros >= 0),
    -- One logical output per (run, kind, name). A producer re-emitting the
    -- same output replaces nothing and conflicts with nothing: the derived ref
    -- makes the second write the same row.
    UNIQUE (run_id, kind, name)
) STRICT;

-- The listing query this table exists for: a run's outputs, optionally of one
-- kind, newest first.
CREATE INDEX virtual_outputs_by_run_kind
    ON virtual_outputs (run_id, kind, created_at_unix_micros DESC);
