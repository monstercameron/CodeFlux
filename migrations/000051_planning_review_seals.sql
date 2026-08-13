-- Adaptive planning reviews authorize work only after their complete finding
-- set is atomically sealed. Existing migration-50 reviews remain explicitly
-- unsealed and therefore cannot silently authorize a successor.
CREATE TABLE planning_phase_review_seals (
    review_id TEXT PRIMARY KEY REFERENCES planning_phase_reviews(id),
    finding_count INTEGER NOT NULL CHECK (finding_count >= 0),
    findings_sha256 TEXT NOT NULL CHECK (
        length(findings_sha256) = 64
        AND findings_sha256 NOT GLOB '*[^0-9a-f]*'
    ),
    created_at_unix_micros INTEGER NOT NULL CHECK (created_at_unix_micros >= 0)
) STRICT;

CREATE TRIGGER planning_phase_review_seal_immutable_update
BEFORE UPDATE ON planning_phase_review_seals
BEGIN
    SELECT RAISE(ABORT, 'planning phase review seals are immutable');
END;

CREATE TRIGGER planning_phase_review_seal_immutable_delete
BEFORE DELETE ON planning_phase_review_seals
BEGIN
    SELECT RAISE(ABORT, 'planning phase review seals are immutable');
END;
