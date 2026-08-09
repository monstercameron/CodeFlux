-- Persist the repository-relative path a produced artifact was written to
-- (FE-006d).
--
-- RecordArtifact has carried a Path field since artifacts were introduced, and
-- both production callers set it: internal/coordinator/agent_narration.go
-- records the file a run wrote, and internal/coordinator/enrich_verified_work.go
-- records its enriched successor. Neither value was ever stored. The artifacts
-- table declared no path column, so the INSERT in RecordProducedArtifact simply
-- omitted the field and nothing failed -- the bytes were kept and the name of
-- the file they came from was discarded at the boundary.
--
-- The cost is only visible once something tries to read produced work back.
-- An artifact row carries a type, a media type and a content hash, none of
-- which a person can use to tell one generated file from another, so a listing
-- of what a run produced renders N rows reading "generated-source" and cannot
-- answer the question it exists to answer.
--
-- The column is nullable rather than NOT NULL because rows already recorded
-- cannot be repaired. Their path was never durable, so there is nothing to
-- backfill from and no proxy worth inventing: a guessed filename on evidence
-- is worse than an absent one, since a reader cannot tell the two apart. NULL
-- means "recorded before this migration", and a reader is expected to say so
-- rather than render an empty cell.
--
-- Content addressing is deliberately left alone here. RecordProducedArtifact
-- dedupes on (project_id, content_hash), so byte-identical content written to
-- two paths resolves to one row and this column holds the path recorded first.
-- That is a real limitation and it is FE-006e's to resolve, because separating
-- content identity from per-task path attribution needs a join table rather
-- than a column. Adding the column now keeps the path in the RPC contract from
-- the start; it does not claim to have fixed attribution.

ALTER TABLE artifacts
    ADD COLUMN repository_relative_path TEXT
        CHECK (
            repository_relative_path IS NULL OR
            length(repository_relative_path) BETWEEN 1 AND 4096
        );
