-- Give a project something worth showing (FE-005).
--
-- projects carried only id, name, timestamps, revision and a deletion
-- column. The name is filepath.Base of the repository path unless a caller
-- passes one (internal/storage/local_bootstrap_repository.go), and every
-- ladder fixture passes the literal name "Engine" -- so a 250-project
-- database renders 250 rows all reading "Engine" against 250 repositories
-- all reading "repo". Nothing in the schema lets a person tell those
-- projects apart, and nothing lets them fix that after the fact: the name
-- is set once at bootstrap and there was no other field to add context.
--
-- Two columns are added, each for a different reason.
--
-- description is free text a person can set after the fact to say what a
-- project actually is, independent of a directory name they may not have
-- chosen. It is nullable rather than NOT NULL DEFAULT '', and that
-- distinction is load-bearing: NULL means nobody has ever set a
-- description, and an empty string means somebody set one and it happens
-- to be empty (typed something, then deleted it, and saved). Collapsing
-- those into one representation would make "never described" and
-- "described as nothing" indistinguishable to a reader, which is exactly
-- the kind of silent information loss this migration exists to stop
-- repeating. The bound (4000 bytes) is generous prose-length -- far above a
-- directory name -- without being unbounded.
--
-- metadata_json is a structured, forward-compatible record rather than a
-- second free-text field, because FE-005 says explicitly what this is
-- eventually for: per-project defaults -- validation profile, correctness
-- policy, budget, provider -- all of which are global settings today. This
-- migration does not build any of that. Adding four speculative columns
-- (or a per-concern child table) now, before a single caller reads or
-- writes them, is exactly the "abstractions with only one speculative
-- consumer" trap AGENTS.md's "smallest sufficient design" rule names --
-- worse, zero consumers. What is added instead is one column that can
-- carry that shape later without another migration to introduce it: a
-- validated JSON object, defaulted to the empty object so every existing
-- and future row has a well-formed value from the moment the column
-- exists, following the configuration_json / attribution_json precedent
-- already used elsewhere in this schema (000002, 000015). json_valid()
-- keeps the column from ever holding a value no reader can parse; nothing
-- here defines what keys are meaningful inside it, because that is the
-- later milestone's decision to make, not this one's to guess at.
--
-- The listing index supports FE-004's bounded, cursor-paged project
-- listing (internal/storage/project_repository.go), which pages newest
-- first the same way ListRepositories and ListTaskArtifactMetadataPage
-- already do. It is a partial index over undeleted rows only, matching the
-- tasks_active / atom_names_by_active_scope_phrase precedent elsewhere in
-- this schema, because a page over deleted projects is never a listing
-- this product serves.
--
-- No index is added for the per-project counts (repositories, threads,
-- tasks, artifacts, registered atoms, memory artifacts) a listing row also
-- carries, because every table that count reads from is already indexed
-- with the owning project (or, for tasks, the owning thread) as the
-- leading column: repositories_by_project, threads_by_project_repository_
-- identity, tasks_by_thread_repository_identity, artifacts_by_project,
-- atom_names_by_active_scope_phrase, and memory_artifacts_by_project all
-- predate this migration. Adding a duplicate index here would drift from
-- those rather than agree with them.

ALTER TABLE projects
    ADD COLUMN description TEXT
        CHECK (description IS NULL OR length(description) <= 4000);

ALTER TABLE projects
    ADD COLUMN metadata_json TEXT NOT NULL DEFAULT '{}'
        CHECK (json_valid(metadata_json) AND length(metadata_json) <= 16384);

CREATE INDEX projects_for_pagination
    ON projects(created_at_unix_micros DESC, id DESC)
    WHERE deleted_at_unix_micros IS NULL;
