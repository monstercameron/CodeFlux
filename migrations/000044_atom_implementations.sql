-- Atom implementation storage.
--
-- Documentation describes a contract; it is not the executable atom. Keep the
-- exact sanitized declaration source as an immutable, content-addressed row,
-- bound one-to-one to the documentation revision that admitted it and to the
-- produced-source artifact from which it was extracted.

CREATE TABLE atom_implementations (
    id TEXT PRIMARY KEY NOT NULL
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
);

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
