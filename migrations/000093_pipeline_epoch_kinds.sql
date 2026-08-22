-- R36-SPINE-010. Persists the TYPED kind of a pipeline epoch or attempt at
-- creation -- planning boundary, coding model, validation, repair, or
-- recovery -- so a later reader never has to guess what a row was FOR.
--
-- Five heterogeneous mechanisms already mint their own record of one
-- pipeline epoch or attempt, each in its own identity space (a run, a repair
-- epoch, a planning graph, a validation run, a recovery assessment). This
-- table does not replace or migrate any of them; it is the seam a creation
-- call site records into, once, alongside whichever of those it just wrote.
-- subject_kind + subject_id together name the exact row this kind describes,
-- in whichever of those five identity spaces it belongs to.
--
-- subject_kind is closed, not the free-text kind of a generic tag table:
-- exactly the five subjects that mint pipeline epochs/attempts today. Adding
-- a sixth requires a migration, which is the point -- an unrecognised
-- subject is a schema change, not a string nobody validated.
--
-- Legacy rows -- and a subject nobody has migrated to record for yet -- have
-- no row here at all, which is exactly how they must read: absence is
-- "unknown", not a value this table can be tricked into guessing. No CHECK
-- or default constant supplies a fallback kind; the application layer's read
-- path (GetPipelineEpochKind) is the only place "unknown" is ever produced,
-- and only from a miss.
--
-- A LEAF table, immutable once written: a pipeline epoch/attempt's kind is
-- fixed at the moment it is created and never reclassified afterward.
CREATE TABLE pipeline_epoch_kinds (
    subject_kind TEXT NOT NULL CHECK (subject_kind IN (
        'run', 'repair-epoch', 'planning-graph', 'validation-run', 'recovery-assessment'
    )),
    subject_id TEXT NOT NULL CHECK (length(subject_id) BETWEEN 1 AND 255),
    task_id TEXT NOT NULL REFERENCES tasks(id),
    kind TEXT NOT NULL CHECK (kind IN (
        'planning-boundary', 'coding-model', 'validation', 'repair', 'recovery'
    )),
    recorded_at_unix_micros INTEGER NOT NULL CHECK (recorded_at_unix_micros >= 0),
    PRIMARY KEY (subject_kind, subject_id)
) STRICT, WITHOUT ROWID;

CREATE INDEX pipeline_epoch_kinds_by_task
    ON pipeline_epoch_kinds(task_id);

CREATE TRIGGER pipeline_epoch_kinds_immutable
BEFORE UPDATE ON pipeline_epoch_kinds
BEGIN SELECT RAISE(ABORT, 'a pipeline epoch/attempt kind is immutable once recorded'); END;

CREATE TRIGGER pipeline_epoch_kinds_reject_delete
BEFORE DELETE ON pipeline_epoch_kinds
BEGIN SELECT RAISE(ABORT, 'a pipeline epoch/attempt kind is never deleted'); END;
