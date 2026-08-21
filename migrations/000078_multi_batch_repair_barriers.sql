-- A repair epoch may contain several hostile-review batches. Each completed
-- batch seals its own integrated candidate before fresh L9 review; only the
-- final cleared candidate is promoted. The original epoch-unique barrier
-- constraint encoded the obsolete one-batch assumption.
DROP TRIGGER repair_barrier_no_update;
DROP TRIGGER repair_barrier_no_delete;

ALTER TABLE repair_candidate_barriers RENAME TO repair_candidate_barriers_v77;

CREATE TABLE repair_candidate_barriers (
    id TEXT PRIMARY KEY CHECK(length(id) BETWEEN 1 AND 255),
    epoch_id TEXT NOT NULL REFERENCES repair_epochs(id),
    final_revision_id TEXT NOT NULL REFERENCES repair_staged_revisions(id),
    candidate_sha256 TEXT NOT NULL CHECK(length(candidate_sha256)=64),
    authority_manifest_sha256 TEXT NOT NULL CHECK(length(authority_manifest_sha256)=64),
    oracle_manifest_sha256 TEXT NOT NULL CHECK(length(oracle_manifest_sha256)=64),
    validation_environment_sha256 TEXT NOT NULL CHECK(length(validation_environment_sha256)=64),
    level7_gate_id TEXT NOT NULL REFERENCES repair_gate_results(id),
    level8_gate_id TEXT NOT NULL REFERENCES repair_gate_results(id),
    sealed_at_unix_micros INTEGER NOT NULL CHECK(sealed_at_unix_micros>=0),
    UNIQUE(epoch_id,final_revision_id),
    UNIQUE(epoch_id,candidate_sha256)
) STRICT;

INSERT INTO repair_candidate_barriers(
    id,epoch_id,final_revision_id,candidate_sha256,authority_manifest_sha256,
    oracle_manifest_sha256,validation_environment_sha256,level7_gate_id,
    level8_gate_id,sealed_at_unix_micros
)
SELECT
    id,epoch_id,final_revision_id,candidate_sha256,authority_manifest_sha256,
    oracle_manifest_sha256,validation_environment_sha256,level7_gate_id,
    level8_gate_id,sealed_at_unix_micros
FROM repair_candidate_barriers_v77;

DROP TABLE repair_candidate_barriers_v77;

CREATE TRIGGER repair_barrier_no_update
BEFORE UPDATE ON repair_candidate_barriers
BEGIN SELECT RAISE(ABORT,'repair candidate barriers are immutable'); END;

CREATE TRIGGER repair_barrier_no_delete
BEFORE DELETE ON repair_candidate_barriers
BEGIN SELECT RAISE(ABORT,'repair candidate barriers are immutable'); END;
