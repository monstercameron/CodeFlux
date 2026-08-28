-- Bind every newly produced hostile-review verdict to the exact candidate and
-- deliberately isolated context it saw. Historical rows remain nullable; new
-- coordinator reviews populate the complete group atomically.
ALTER TABLE planning_phase_reviews ADD COLUMN candidate_projection_sha256 TEXT
    CHECK (candidate_projection_sha256 IS NULL OR (
        length(candidate_projection_sha256) = 64 AND candidate_projection_sha256 NOT GLOB '*[^0-9a-f]*'));
ALTER TABLE planning_phase_reviews ADD COLUMN reviewer_context_manifest_sha256 TEXT
    CHECK (reviewer_context_manifest_sha256 IS NULL OR (
        length(reviewer_context_manifest_sha256) = 64 AND reviewer_context_manifest_sha256 NOT GLOB '*[^0-9a-f]*'));
ALTER TABLE planning_phase_reviews ADD COLUMN reviewer_prompt_sha256 TEXT
    CHECK (reviewer_prompt_sha256 IS NULL OR (
        length(reviewer_prompt_sha256) = 64 AND reviewer_prompt_sha256 NOT GLOB '*[^0-9a-f]*'));
ALTER TABLE planning_phase_reviews ADD COLUMN reviewer_schema_sha256 TEXT
    CHECK (reviewer_schema_sha256 IS NULL OR (
        length(reviewer_schema_sha256) = 64 AND reviewer_schema_sha256 NOT GLOB '*[^0-9a-f]*'));
ALTER TABLE planning_phase_reviews ADD COLUMN producer_prompt_sha256 TEXT
    CHECK (producer_prompt_sha256 IS NULL OR (
        length(producer_prompt_sha256) = 64 AND producer_prompt_sha256 NOT GLOB '*[^0-9a-f]*'));
ALTER TABLE planning_phase_reviews ADD COLUMN context_isolation_policy_id TEXT
    CHECK (context_isolation_policy_id IS NULL OR length(context_isolation_policy_id) BETWEEN 1 AND 255);
ALTER TABLE planning_phase_reviews ADD COLUMN reviewer_model_revision TEXT
    CHECK (reviewer_model_revision IS NULL OR length(reviewer_model_revision) BETWEEN 1 AND 255);
