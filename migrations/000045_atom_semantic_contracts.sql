-- Atom semantic-contract schema v2. The existing schema-v1 documentation
-- remains immutable retrieval material. This table adds the correctness-
-- bearing layer: primitive facts tied to the exact implementation and the
-- composition properties Codeflux deterministically derives from those facts.

CREATE TABLE atom_semantic_contracts (
    documentation_revision_id TEXT PRIMARY KEY
        REFERENCES atom_documentation_revisions(id),
    project_id TEXT NOT NULL REFERENCES projects(id),
    source_artifact_id TEXT NOT NULL REFERENCES artifacts(id),
    implementation_hash TEXT NOT NULL CHECK (
        length(implementation_hash) = 64
        AND implementation_hash NOT GLOB '*[^0-9a-f]*'
    ),
    schema_version INTEGER NOT NULL CHECK (schema_version = 2),
    facts_json TEXT NOT NULL CHECK (json_valid(facts_json)),
    facts_hash TEXT NOT NULL CHECK (
        length(facts_hash) = 64 AND facts_hash NOT GLOB '*[^0-9a-f]*'
    ),
    derived_properties_json TEXT NOT NULL CHECK (json_valid(derived_properties_json)),
    derived_properties_hash TEXT NOT NULL CHECK (
        length(derived_properties_hash) = 64
        AND derived_properties_hash NOT GLOB '*[^0-9a-f]*'
    ),
    derivation_algorithm_version INTEGER NOT NULL CHECK (derivation_algorithm_version >= 1),
    created_at_unix_micros INTEGER NOT NULL CHECK (created_at_unix_micros >= 0)
) STRICT, WITHOUT ROWID;

CREATE INDEX atom_semantic_contracts_by_project
    ON atom_semantic_contracts(project_id, documentation_revision_id);
CREATE INDEX atom_semantic_contracts_by_facts_hash
    ON atom_semantic_contracts(facts_hash);

CREATE TRIGGER atom_semantic_contracts_project_boundary
BEFORE INSERT ON atom_semantic_contracts
WHEN NEW.project_id != (
        SELECT project_id FROM atom_documentation_revisions
         WHERE id = NEW.documentation_revision_id
    )
 OR NEW.project_id != (
        SELECT project_id FROM artifacts WHERE id = NEW.source_artifact_id
    )
BEGIN SELECT RAISE(ABORT, 'atom semantic contract crosses the owning project boundary'); END;

CREATE TRIGGER atom_semantic_contracts_implementation_binding
BEFORE INSERT ON atom_semantic_contracts
WHEN NOT EXISTS (
    SELECT 1 FROM atom_implementations AS implementation
     WHERE implementation.documentation_revision_id = NEW.documentation_revision_id
       AND implementation.source_artifact_id = NEW.source_artifact_id
       AND implementation.implementation_hash = NEW.implementation_hash
)
BEGIN SELECT RAISE(ABORT, 'atom semantic contract is not bound to the persisted implementation'); END;

CREATE TRIGGER atom_semantic_contracts_immutable_update
BEFORE UPDATE ON atom_semantic_contracts
BEGIN SELECT RAISE(ABORT, 'atom semantic contracts are immutable'); END;

CREATE TRIGGER atom_semantic_contracts_immutable_delete
BEFORE DELETE ON atom_semantic_contracts
BEGIN SELECT RAISE(ABORT, 'atom semantic contracts are immutable'); END;
