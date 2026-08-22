-- R38-DECOMP-001/002: the one authoritative semantic-unit graph and its
-- obligation-generation completeness measurement.
--
-- internal/coordinator.BuildSemanticUnitGraph classifies every produced
-- declaration this run examined into exactly one of six kinds -- atom,
-- molecule, composition, control, registration, reuse -- reusing
-- atom_identity.go's single classifyDeclaration as the only atom/molecule
-- definition rather than re-deciding it. Nothing before this migration
-- persisted that graph at all: the six notions lived in five separate
-- in-memory structures (producedFunction, registrationRecord,
-- recallDecision, and two ad-hoc stage-evidence maps) that no later reader
-- could load back as one structure. These two tables are that durable
-- record, one row per unit and one row per explicit fusion.
--
-- Immutable, like every other evidence table here: a run's semantic-unit
-- graph is an observation about a run that already happened, not a live
-- structure later writes correct in place. A corrected read requires a new
-- run_id, exactly as every other per-run evidence table in this schema
-- does.

CREATE TABLE semantic_unit_graph_units (
    project_id TEXT NOT NULL REFERENCES projects(id),
    task_id TEXT NOT NULL REFERENCES tasks(id),
    run_id TEXT NOT NULL REFERENCES runs(id),
    unit_id TEXT NOT NULL CHECK (length(unit_id) BETWEEN 1 AND 600),
    kind TEXT NOT NULL CHECK (kind IN
        ('atom', 'molecule', 'composition', 'control', 'registration', 'reuse')),
    name TEXT NOT NULL CHECK (length(name) BETWEEN 1 AND 512),
    -- depends_on_json is a canonical JSON array of this unit's own unit_id
    -- strings, sorted and deduplicated by the caller before persistence.
    depends_on_json TEXT NOT NULL CHECK (json_valid(depends_on_json) AND json_type(depends_on_json) = 'array'),
    -- planned_unit_ids_json is a canonical JSON array of the
    -- //codeflux:behavior-unit marker IDs bound to this declaration. Empty
    -- for every kind except atom and molecule, where more than one entry is
    -- exactly the fusion condition recorded in semantic_unit_graph_fusions.
    planned_unit_ids_json TEXT NOT NULL CHECK (json_valid(planned_unit_ids_json) AND json_type(planned_unit_ids_json) = 'array'),
    recorded_at_unix_micros INTEGER NOT NULL CHECK (recorded_at_unix_micros >= 0),
    PRIMARY KEY (run_id, unit_id)
) STRICT, WITHOUT ROWID;

CREATE INDEX semantic_unit_graph_units_by_run_kind
    ON semantic_unit_graph_units(run_id, kind);

CREATE TRIGGER semantic_unit_graph_units_immutable_update
BEFORE UPDATE ON semantic_unit_graph_units
BEGIN SELECT RAISE(ABORT, 'semantic unit graph units are immutable'); END;
CREATE TRIGGER semantic_unit_graph_units_immutable_delete
BEFORE DELETE ON semantic_unit_graph_units
BEGIN SELECT RAISE(ABORT, 'semantic unit graph units are immutable'); END;

-- One row per implementation declaration that realizes more than one
-- planned unit. Its absence for a given (run_id, declaration_name) is the
-- honest claim "this declaration was not fused"; it is never inferred from
-- the units table alone so a reader does not have to re-derive the len()>1
-- rule from JSON to trust the count.
CREATE TABLE semantic_unit_graph_fusions (
    project_id TEXT NOT NULL REFERENCES projects(id),
    task_id TEXT NOT NULL REFERENCES tasks(id),
    run_id TEXT NOT NULL REFERENCES runs(id),
    declaration_name TEXT NOT NULL CHECK (length(declaration_name) BETWEEN 1 AND 512),
    unit_id TEXT NOT NULL CHECK (length(unit_id) BETWEEN 1 AND 600),
    -- planned_unit_ids_json holds at least two entries by construction: a
    -- fusion row that could not name a second planned unit is not a fusion.
    planned_unit_ids_json TEXT NOT NULL CHECK (json_valid(planned_unit_ids_json) AND json_type(planned_unit_ids_json) = 'array'),
    recorded_at_unix_micros INTEGER NOT NULL CHECK (recorded_at_unix_micros >= 0),
    PRIMARY KEY (run_id, declaration_name)
) STRICT, WITHOUT ROWID;

CREATE INDEX semantic_unit_graph_fusions_by_project
    ON semantic_unit_graph_fusions(project_id);

CREATE TRIGGER semantic_unit_graph_fusions_immutable_update
BEFORE UPDATE ON semantic_unit_graph_fusions
BEGIN SELECT RAISE(ABORT, 'semantic unit graph fusions are immutable'); END;
CREATE TRIGGER semantic_unit_graph_fusions_immutable_delete
BEFORE DELETE ON semantic_unit_graph_fusions
BEGIN SELECT RAISE(ABORT, 'semantic unit graph fusions are immutable'); END;
