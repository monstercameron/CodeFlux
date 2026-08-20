-- MEM-056: what the promotion ladder tried, and what came of it (Appendix
-- A.11).
--
-- Without this table route ⑤ -- expiry -- cannot tell "expired after four
-- honest attempts" from "nobody ever ran the ladder". Those are opposite
-- findings: the first says the hypothesis had its chance, and the second says
-- the ladder is not wired up. A hypothesis quietly expiring in a system where
-- nothing ever tried to promote it is the failure this table exists to make
-- visible.

CREATE TABLE memory_hypothesis_promotion_attempts (
    artifact_id TEXT NOT NULL REFERENCES memory_artifacts(id),
    route TEXT NOT NULL CHECK (route IN ('mechanise', 'reproduce', 'corroborate', 'experiment')),
    attempted_at_unix_micros INTEGER NOT NULL CHECK (attempted_at_unix_micros >= 0),
    outcome TEXT NOT NULL CHECK (outcome IN ('promoted', 'refused', 'inconclusive', 'not-applicable')),
    reason_redacted TEXT NOT NULL CHECK (length(reason_redacted) BETWEEN 1 AND 2048),
    promoted_to_artifact_id TEXT REFERENCES memory_artifacts(id),
    -- exposure_count_at_attempt is what makes expiry auditable: a hypothesis
    -- retired at N exposures with four not-applicable rows is a different fact
    -- from one retired at N exposures with no rows at all, and only the second
    -- is a bug in the ladder.
    exposure_count_at_attempt INTEGER NOT NULL CHECK (exposure_count_at_attempt >= 0),
    idempotency_key TEXT NOT NULL CHECK (length(idempotency_key) BETWEEN 1 AND 255),
    UNIQUE (artifact_id, idempotency_key)
) STRICT;

CREATE INDEX memory_hypothesis_promotion_attempts_by_artifact
    ON memory_hypothesis_promotion_attempts(artifact_id, attempted_at_unix_micros);

-- Only a promotion names what it produced. A refusal that named a successor
-- would claim the hypothesis both failed and was promoted.
CREATE TRIGGER memory_hypothesis_promotion_attempts_successor_shape
BEFORE INSERT ON memory_hypothesis_promotion_attempts
WHEN (NEW.outcome = 'promoted') != (NEW.promoted_to_artifact_id IS NOT NULL)
BEGIN SELECT RAISE(ABORT, 'only a promoted attempt names the artifact it produced'); END;

-- An attempt is a historical fact about what was tried. Rewriting one would
-- make the audit this table exists for unfalsifiable.
CREATE TRIGGER memory_hypothesis_promotion_attempts_immutable_update
BEFORE UPDATE ON memory_hypothesis_promotion_attempts
BEGIN SELECT RAISE(ABORT, 'memory hypothesis promotion attempts are immutable'); END;

CREATE TRIGGER memory_hypothesis_promotion_attempts_immutable_delete
BEFORE DELETE ON memory_hypothesis_promotion_attempts
BEGIN SELECT RAISE(ABORT, 'memory hypothesis promotion attempts are immutable'); END;

-- The successor is a memory of the same project. A promotion that crossed a
-- project boundary would launder one project's hypothesis into another's fact.
CREATE TRIGGER memory_hypothesis_promotion_attempts_project_boundary
BEFORE INSERT ON memory_hypothesis_promotion_attempts
WHEN NEW.promoted_to_artifact_id IS NOT NULL
 AND (SELECT project_id FROM memory_artifacts WHERE id = NEW.promoted_to_artifact_id)
     IS NOT (SELECT project_id FROM memory_artifacts WHERE id = NEW.artifact_id)
BEGIN SELECT RAISE(ABORT, 'a hypothesis promotion crosses the owning project boundary'); END;
