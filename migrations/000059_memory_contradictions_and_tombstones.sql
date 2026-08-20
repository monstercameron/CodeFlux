-- MEM-047: contradictions and tombstones as real records.
--
-- Both were referenced throughout the memory design and neither existed.
--
-- CONTRADICTIONS are not a log line. A contradiction is an OWNED, RESOLVABLE
-- question the system cannot answer alone, and things are blocked on it: a
-- memory with an open contradiction must never be auto-retired, because
-- auto-retiring a memory whose correctness is under question answers the
-- question by deletion. That needs a state machine, not an append-only note.
--
-- Two of the states earn their place and are easy to leave out:
--
--   resolved-not-a-defect  Two positives whose applicability turned out not to
--                          overlap. A real outcome, not an escape hatch: the
--                          row is the record that the pair was examined.
--   superseded             The subject was re-minted under a new identity before
--                          anyone settled the question. Without this state those
--                          rows stay open forever and the open-count -- which is
--                          the curation queue -- decays into noise.
--
-- Idempotency is not optional here. Collision detection re-runs on EVERY
-- co-retrieval, so without a deterministic key one disagreement would file one
-- row per run and the queue would be unusable within a day.
--
-- TOMBSTONES exist because retirement without memory of retirement is a loop:
-- the same conditions reproduce the memory, it retires again, forever. The
-- table is deliberately narrow -- it must outlive the artifact it describes, so
-- it stores only what answers "have we tried this before, and how did it go?"
-- It is keyed by normalised identity rather than artifact ID for the same
-- reason: the successor of a retired fact is a different artifact making the
-- same claim, and that is exactly the case the check has to catch.

CREATE TABLE memory_contradictions (
    id TEXT PRIMARY KEY,
    project_id TEXT NOT NULL REFERENCES projects(id),
    kind TEXT NOT NULL CHECK (kind IN (
        'falsification', 'collision', 'rejection-pattern', 'staleness'
    )),
    subject_artifact_id TEXT NOT NULL REFERENCES memory_artifacts(id),
    counterpart_artifact_id TEXT REFERENCES memory_artifacts(id),
    evidence_id TEXT REFERENCES evidence(id),
    detail_redacted TEXT NOT NULL CHECK (length(detail_redacted) BETWEEN 1 AND 2048),
    state TEXT NOT NULL CHECK (state IN (
        'open', 'resolved-quarantined', 'resolved-narrowed',
        'resolved-not-a-defect', 'superseded'
    )),
    resolved_by TEXT CHECK (resolved_by IS NULL OR length(resolved_by) BETWEEN 1 AND 255),
    opened_at_unix_micros INTEGER NOT NULL CHECK (opened_at_unix_micros >= 0),
    resolved_at_unix_micros INTEGER CHECK (
        resolved_at_unix_micros IS NULL OR resolved_at_unix_micros >= opened_at_unix_micros
    ),
    idempotency_key TEXT NOT NULL CHECK (length(idempotency_key) BETWEEN 1 AND 255),
    -- An open contradiction has no resolution, and a resolved one has both a
    -- time and a resolver. Neither half is allowed to arrive alone.
    CHECK (
        (state = 'open' AND resolved_by IS NULL AND resolved_at_unix_micros IS NULL)
        OR (state != 'open' AND resolved_by IS NOT NULL AND resolved_at_unix_micros IS NOT NULL)
    ),
    -- A collision names the other party; nothing else does. A falsification
    -- names the evidence that refutes; nothing else does.
    CHECK ((kind = 'collision') = (counterpart_artifact_id IS NOT NULL)),
    CHECK (kind = 'falsification' OR evidence_id IS NULL),
    UNIQUE (subject_artifact_id, idempotency_key)
) STRICT;

CREATE INDEX memory_contradictions_open_by_project
    ON memory_contradictions(project_id, state);
CREATE INDEX memory_contradictions_by_subject
    ON memory_contradictions(subject_artifact_id, state);

-- Deletion is refused outright: a contradiction that was opened is a fact about
-- what the system noticed, and resolving it is a state transition, never a
-- removal. Updates are permitted so a resolution can be recorded, and are
-- narrowed by the trigger below.
CREATE TRIGGER memory_contradictions_immutable_delete
BEFORE DELETE ON memory_contradictions
BEGIN SELECT RAISE(ABORT, 'memory contradictions are resolved, never deleted'); END;

-- Only the resolution fields may change, and only away from open. Reopening by
-- UPDATE would let a resolved question quietly become unresolved with no record
-- of who did it; a genuine reopening is a new contradiction with its own row.
CREATE TRIGGER memory_contradictions_resolution_only
BEFORE UPDATE ON memory_contradictions
WHEN OLD.state != 'open'
  OR NEW.id != OLD.id
  OR NEW.project_id != OLD.project_id
  OR NEW.kind != OLD.kind
  OR NEW.subject_artifact_id != OLD.subject_artifact_id
  OR NEW.opened_at_unix_micros != OLD.opened_at_unix_micros
  OR NEW.idempotency_key != OLD.idempotency_key
BEGIN SELECT RAISE(ABORT, 'only an open memory contradiction may be resolved, and only its resolution fields may change'); END;

CREATE TRIGGER memory_contradictions_project_boundary
BEFORE INSERT ON memory_contradictions
WHEN (SELECT project_id FROM memory_artifacts WHERE id = NEW.subject_artifact_id) != NEW.project_id
   OR (NEW.counterpart_artifact_id IS NOT NULL
       AND (SELECT project_id FROM memory_artifacts WHERE id = NEW.counterpart_artifact_id) != NEW.project_id)
BEGIN SELECT RAISE(ABORT, 'memory contradiction crosses the owning project boundary'); END;

CREATE TABLE memory_tombstones (
    project_id TEXT NOT NULL REFERENCES projects(id),
    normalised_identity TEXT NOT NULL CHECK (length(normalised_identity) BETWEEN 1 AND 2048),
    kind TEXT NOT NULL,
    retired_artifact_id TEXT NOT NULL,
    reason TEXT NOT NULL CHECK (reason IN (
        'never-used', 'never-eligible', 'never-presented',
        'invalidated-with-counterexample', 'expired-hypothesis'
    )),
    counterexample_evidence_id TEXT REFERENCES evidence(id),
    exposures_at_retirement INTEGER NOT NULL CHECK (exposures_at_retirement >= 0),
    retired_at_unix_micros INTEGER NOT NULL CHECK (retired_at_unix_micros >= 0),
    -- The counterexample is what makes a re-mint refusable rather than merely
    -- discouraged, so it is required for exactly the reason that needs it.
    CHECK ((reason = 'invalidated-with-counterexample') = (counterexample_evidence_id IS NOT NULL)),
    PRIMARY KEY (project_id, normalised_identity, retired_at_unix_micros)
) STRICT, WITHOUT ROWID;

-- retired_artifact_id is deliberately NOT a foreign key: a tombstone has to
-- outlive the artifact it describes, and cascading deletion is exactly the
-- event it exists to remember.

CREATE INDEX memory_tombstones_by_identity
    ON memory_tombstones(project_id, normalised_identity, reason);

CREATE TRIGGER memory_tombstones_immutable_update
BEFORE UPDATE ON memory_tombstones
BEGIN SELECT RAISE(ABORT, 'memory tombstones are immutable'); END;
CREATE TRIGGER memory_tombstones_immutable_delete
BEFORE DELETE ON memory_tombstones
BEGIN SELECT RAISE(ABORT, 'memory tombstones are immutable'); END;
