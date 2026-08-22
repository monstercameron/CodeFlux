-- Record §10's guarantee-provenance vocabulary on every pipeline stage row
-- (PIPE-144).
--
-- docs/plan.md §9 gives a database-backed workflow's obligations distinct
-- statuses -- Fully evaluated, Contract checked, Model verified, Runtime
-- observed -- and §22's CI rule fails when "its evidence level drops below
-- policy". Before this column existed, a stage recorded satisfied or not,
-- with nothing distinguishing a property an exhaustive check established
-- from one only ever observed at runtime: a "satisfied" row meant four
-- different things, and no query could tell them apart.
--
-- The column stores one of §10's four positive levels plus 'invalidated'
-- (AssuranceLevel's own five values from internal/domain/policy.go), or the
-- empty string for "no level was recorded". A satisfied stage a build did
-- not yet update to record a level, and every row written before this
-- migration ran, both read back as the empty string -- domain.EvidenceLevel
-- parses that as EvidenceLevelUnknown, never as the strongest claim.
--
-- pipeline_stage_records is append-only (see its own immutable-update
-- trigger in migration 30), so this backfills nothing: every existing row
-- keeps meaning exactly what it always meant, now visibly distinguished from
-- a row a later build can record a real level for.

ALTER TABLE pipeline_stage_records
    ADD COLUMN evidence_level TEXT NOT NULL DEFAULT ''
        CHECK (evidence_level IN (
            '', 'fully-evaluated', 'model-verified', 'contract-checked',
            'runtime-only', 'invalidated'
        ));
