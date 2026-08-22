-- PIPE-147s. Restore the STRICT convention to the only two application tables
-- that lack it.
--
-- Every other table in the schema is STRICT. These two were authored without
-- it -- 000044 and 000047 -- and nothing since could add it, because SQLite
-- cannot ALTER a table into STRICT. A convention that holds for seventy-odd
-- tables and silently does not hold for two is worse than no convention: it
-- reads as enforced, so nobody checks, and the two exceptions accept whatever
-- type a writer hands them. Both tables store content-addressed identity and
-- immutable history, which is precisely where a silently coerced value does
-- the most damage.
--
-- This migration changes no column, constraint, index, or trigger behaviour.
-- It rebuilds both tables with the same definitions plus STRICT, and restores
-- every row.
--
-- THE REBUILD PROCEDURE IS THE ONE 000074 ESTABLISHED, for the same reasons
-- measured there. Migrations run inside BeginTx on a pool connection carrying
-- foreign_keys(1), and `PRAGMA foreign_keys` is a NO-OP inside a transaction,
-- so the documented table-rebuild procedure -- which begins by turning foreign
-- keys off -- cannot be performed by this engine. `PRAGMA defer_foreign_keys`
-- is settable inside a transaction, defers enforcement to COMMIT, and resets
-- itself at the end of the transaction, so it cannot leak into the pool.
--
-- The ordering rules 000074 paid for, applied here:
--   0. Rows are carried aside BEFORE the drop and restored AFTER the rename.
--      DROP TABLE performs an implicit DELETE, and under deferred foreign keys
--      each deleted parent row increments a violation counter for every child
--      row referencing it. Only re-inserting under the referenced name
--      decrements it. project_lesson_key_observations is its own child through
--      supersedes_observation_id, so this rule applies to it directly.
--   1. The replacement is created under a temporary name and renamed into the
--      final name LAST. Renaming the OLD table aside instead makes SQLite
--      rewrite every reference to point at the aside copy, which is then
--      dropped -- a silently dangling schema. The self-reference inside
--      project_lesson_key_observations is declared against the temporary name
--      so that ALTER TABLE ... RENAME rewrites it into the final name, which
--      is the same mechanism, used deliberately rather than suffered.
--   2. A trigger on ANOTHER table that NAMES a table being rebuilt must be
--      absent while that table does not exist, because ALTER TABLE ... RENAME
--      re-parses the whole schema. The 000045 trigger
--      atom_semantic_contracts_implementation_binding names
--      atom_implementations, so it is dropped up front and recreated verbatim.
--   3. A table's own indexes and triggers go with it when it is dropped, so
--      they are recreated too, reproduced exactly as 000044 and 000047 left
--      them.
--
-- One tightening is unavoidable and intended. In a legacy rowid table a TEXT
-- PRIMARY KEY column may hold NULL; under STRICT it may not. Both tables
-- already CHECK a length on that column, and length(NULL) is NULL, which a
-- CHECK admits -- so a NULL identity was technically representable and is not
-- any more. If a database somehow holds one, this migration fails loudly at
-- the restore rather than dropping the row.

PRAGMA defer_foreign_keys = ON;

-- ---------------------------------------------------------------------------
-- 1. Triggers on other tables that name a table being rebuilt.
-- ---------------------------------------------------------------------------

DROP TRIGGER atom_semantic_contracts_implementation_binding;

-- ---------------------------------------------------------------------------
-- 2. Carry every row aside.
-- ---------------------------------------------------------------------------

CREATE TABLE atom_implementations_pipe147s_carried AS
    SELECT * FROM atom_implementations;
CREATE TABLE project_lesson_key_observations_pipe147s_carried AS
    SELECT * FROM project_lesson_key_observations;

-- ---------------------------------------------------------------------------
-- 3. Drop the lax tables. Their own indexes and triggers go with them.
-- ---------------------------------------------------------------------------

DROP TABLE atom_implementations;
DROP TABLE project_lesson_key_observations;

-- ---------------------------------------------------------------------------
-- 4. Recreate both under temporary names, STRICT, otherwise unchanged.
-- ---------------------------------------------------------------------------

CREATE TABLE atom_implementations_pipe147s_strict (
    id TEXT NOT NULL PRIMARY KEY
        CHECK (id GLOB 'aim_[0-9a-f]*' AND length(id) = 68),
    project_id TEXT NOT NULL REFERENCES projects(id),
    documentation_revision_id TEXT NOT NULL UNIQUE
        REFERENCES atom_documentation_revisions(id),
    atom_id TEXT NOT NULL,
    atom_version_number INTEGER NOT NULL CHECK (atom_version_number >= 1),
    source_artifact_id TEXT NOT NULL REFERENCES artifacts(id),
    declaration_name TEXT NOT NULL CHECK (
        length(trim(declaration_name)) BETWEEN 1 AND 255
    ),
    language TEXT NOT NULL CHECK (language IN ('go')),
    implementation_hash TEXT NOT NULL CHECK (
        implementation_hash GLOB '[0-9a-f]*' AND length(implementation_hash) = 64
    ),
    implementation_text TEXT NOT NULL CHECK (
        length(implementation_text) BETWEEN 1 AND 1048576
    ),
    created_at_unix_micros INTEGER NOT NULL CHECK (created_at_unix_micros >= 0)
) STRICT;

CREATE TABLE project_lesson_key_observations_pipe147s_strict (
    id TEXT NOT NULL PRIMARY KEY CHECK (length(id) BETWEEN 1 AND 255),
    project_id TEXT NOT NULL REFERENCES projects(id),
    lesson_key TEXT NOT NULL CHECK (length(lesson_key) BETWEEN 1 AND 255),
    memory_revision_id TEXT NOT NULL REFERENCES memory_artifact_revisions(id),
    classifier_version TEXT NOT NULL CHECK (length(classifier_version) BETWEEN 1 AND 64),
    statement_hash TEXT NOT NULL CHECK (
        length(statement_hash) = 64 AND statement_hash NOT GLOB '*[^0-9a-f]*'
    ),
    task_id TEXT NOT NULL REFERENCES tasks(id),
    action TEXT NOT NULL CHECK (action IN ('created','reconfirmed','reformulated')),
    ordinal INTEGER NOT NULL CHECK (ordinal >= 1),
    supersedes_observation_id TEXT
        REFERENCES project_lesson_key_observations_pipe147s_strict(id),
    created_at_unix_micros INTEGER NOT NULL CHECK (created_at_unix_micros >= 0),
    UNIQUE (project_id, lesson_key, ordinal),
    UNIQUE (supersedes_observation_id),
    CHECK ((ordinal = 1) = (supersedes_observation_id IS NULL))
) STRICT;

-- ---------------------------------------------------------------------------
-- 5. Restore every carried row, naming columns so the mapping is explicit.
-- ---------------------------------------------------------------------------

INSERT INTO atom_implementations_pipe147s_strict (
    id, project_id, documentation_revision_id, atom_id, atom_version_number,
    source_artifact_id, declaration_name, language, implementation_hash,
    implementation_text, created_at_unix_micros
)
SELECT
    id, project_id, documentation_revision_id, atom_id, atom_version_number,
    source_artifact_id, declaration_name, language, implementation_hash,
    implementation_text, created_at_unix_micros
FROM atom_implementations_pipe147s_carried;

INSERT INTO project_lesson_key_observations_pipe147s_strict (
    id, project_id, lesson_key, memory_revision_id, classifier_version,
    statement_hash, task_id, action, ordinal, supersedes_observation_id,
    created_at_unix_micros
)
SELECT
    id, project_id, lesson_key, memory_revision_id, classifier_version,
    statement_hash, task_id, action, ordinal, supersedes_observation_id,
    created_at_unix_micros
FROM project_lesson_key_observations_pipe147s_carried;

DROP TABLE atom_implementations_pipe147s_carried;
DROP TABLE project_lesson_key_observations_pipe147s_carried;

-- ---------------------------------------------------------------------------
-- 6. Rename into the final names LAST.
-- ---------------------------------------------------------------------------

ALTER TABLE atom_implementations_pipe147s_strict
    RENAME TO atom_implementations;
ALTER TABLE project_lesson_key_observations_pipe147s_strict
    RENAME TO project_lesson_key_observations;

-- ---------------------------------------------------------------------------
-- 7. Recreate the indexes and triggers that went with the dropped tables,
--    verbatim from 000044 and 000047.
-- ---------------------------------------------------------------------------

CREATE INDEX atom_implementations_by_atom
    ON atom_implementations(atom_id, atom_version_number);
CREATE INDEX atom_implementations_by_artifact
    ON atom_implementations(source_artifact_id);

CREATE TRIGGER atom_implementations_documentation_identity
BEFORE INSERT ON atom_implementations
WHEN NEW.atom_id != (
        SELECT atom_id FROM atom_documentation_revisions
        WHERE id = NEW.documentation_revision_id
    )
 OR NEW.atom_version_number != (
        SELECT atom_version_number FROM atom_documentation_revisions
        WHERE id = NEW.documentation_revision_id
    )
BEGIN
    SELECT RAISE(ABORT, 'atom implementation must match its documentation atom version');
END;

CREATE TRIGGER atom_implementations_project_boundary
BEFORE INSERT ON atom_implementations
WHEN NEW.project_id != (
        SELECT project_id FROM atom_documentation_revisions
        WHERE id = NEW.documentation_revision_id
    )
 OR NEW.project_id != (
        SELECT project_id FROM artifacts WHERE id = NEW.source_artifact_id
    )
BEGIN
    SELECT RAISE(ABORT, 'atom implementation crosses a project boundary');
END;

CREATE TRIGGER atom_implementations_immutable_update
BEFORE UPDATE ON atom_implementations
BEGIN
    SELECT RAISE(ABORT, 'atom implementations are immutable');
END;

CREATE TRIGGER atom_implementations_immutable_delete
BEFORE DELETE ON atom_implementations
BEGIN
    SELECT RAISE(ABORT, 'atom implementations are immutable');
END;

CREATE INDEX project_lesson_key_observations_latest
    ON project_lesson_key_observations(project_id, lesson_key, ordinal DESC);

CREATE TRIGGER project_lesson_key_observations_immutable
BEFORE UPDATE ON project_lesson_key_observations
BEGIN
    SELECT RAISE(ABORT, 'project lesson key observations are immutable');
END;

-- ---------------------------------------------------------------------------
-- 8. Recreate the trigger dropped in step 1, verbatim from 000045.
-- ---------------------------------------------------------------------------

CREATE TRIGGER atom_semantic_contracts_implementation_binding
BEFORE INSERT ON atom_semantic_contracts
WHEN NOT EXISTS (
    SELECT 1 FROM atom_implementations AS implementation
     WHERE implementation.documentation_revision_id = NEW.documentation_revision_id
       AND implementation.source_artifact_id = NEW.source_artifact_id
       AND implementation.implementation_hash = NEW.implementation_hash
)
BEGIN SELECT RAISE(ABORT, 'atom semantic contract is not bound to the persisted implementation'); END;
