-- MEM-021: recording §31's Advisory Lesson Failure investigation (Injection
-- Surfaces and Timing; docs/memory-subsystem.md §4.11a).
--
-- Attempt N is the clean arm and attempt N+1 the exposed arm, against the
-- same starting revision and the same rung, at no cost beyond the attempt the
-- run was going to spend anyway. This table is where that pairing becomes a
-- durable fact rather than something re-derived later from scattered stage
-- rows, which is what would let a re-derivation quietly disagree with itself
-- run to run.
--
-- WHY VOIDING IS THE COMMON CASE, NOT THE EDGE CASE. Escalation triggers on
-- the same gate failing repeatedly, which is exactly when an advisory is
-- injected (attempt N failed, so N+1 carries the send-back), so the two
-- mechanisms collide by construction. The run is never delayed to protect the
-- measurement -- escalation proceeds as it would have -- so void_reason is
-- set at write time from the two recorded rungs rather than asserted freely,
-- and a mismatch between the two is refused rather than silently trusted.
--
-- WHY BOTH INHERITED DIGESTS ARE REQUIRED. The two arms are not identical,
-- and the difference is stated rather than assumed because a causal
-- conclusion is drawn from the pairing: attempt N+1 inherits N's edits and
-- N's failure output, so the comparison isolates the advisory only against
-- that shared inheritance. A pair recording one inherited fact without the
-- other has recorded what the arms differ on without recording what they
-- share, which is the half of the comparison that makes it a comparison
-- rather than two unrelated attempts.
CREATE TABLE memory_lesson_arm_pairs (
    episode_id TEXT NOT NULL REFERENCES episodes(id),
    -- gate_name is the send-back gate this pair is indexed under (MEM-018,
    -- MEM-020): the exposed arm's advisory entered only through this gate's
    -- send-back, after it had already failed once, clean.
    gate_name TEXT NOT NULL CHECK (length(gate_name) BETWEEN 1 AND 64),
    clean_attempt_number INTEGER NOT NULL CHECK (clean_attempt_number >= 1),
    clean_rung TEXT NOT NULL CHECK (length(clean_rung) BETWEEN 1 AND 128),
    exposed_attempt_number INTEGER NOT NULL,
    exposed_rung TEXT NOT NULL CHECK (length(exposed_rung) BETWEEN 1 AND 128),
    -- artifact_revision_id is the advisory pattern's revision the exposed
    -- arm's send-back actually carried.
    artifact_revision_id TEXT NOT NULL REFERENCES memory_artifact_revisions(id),
    -- What attempt N+1 inherited from attempt N: a content digest of the
    -- edits on disk at the moment the send-back fired, and a content digest
    -- of N's failure output. Both are digests rather than raw text because
    -- the raw material already lives in the pipeline stage ledger and the
    -- worktree history; this table's job is to prove the pair shares them,
    -- not to duplicate them.
    inherited_edits_digest_sha256 TEXT NOT NULL CHECK (
        length(inherited_edits_digest_sha256) = 64
        AND inherited_edits_digest_sha256 NOT GLOB '*[^0-9a-f]*'
    ),
    inherited_failure_output_digest_sha256 TEXT NOT NULL CHECK (
        length(inherited_failure_output_digest_sha256) = 64
        AND inherited_failure_output_digest_sha256 NOT GLOB '*[^0-9a-f]*'
    ),
    -- void_reason is NULL exactly when the pair is valid. 'rung-changed' is
    -- the only reason this table decides on its own -- the shared vocabulary
    -- storage.MemoryEfficacyVoidReason declares the rest (fingerprint,
    -- artifact revision, base hash, projection version, artifact set), and
    -- those are decided where the pair is measured, not where it is recorded.
    void_reason TEXT CHECK (void_reason IS NULL OR void_reason IN ('rung-changed')),
    recorded_at_unix_micros INTEGER NOT NULL CHECK (recorded_at_unix_micros >= 0),
    idempotency_key TEXT NOT NULL CHECK (length(idempotency_key) BETWEEN 1 AND 255),
    PRIMARY KEY (episode_id, gate_name, clean_attempt_number)
) STRICT, WITHOUT ROWID;

CREATE INDEX memory_lesson_arm_pairs_by_artifact_revision
    ON memory_lesson_arm_pairs(artifact_revision_id, void_reason);

-- The exposed arm is the attempt immediately after the clean one. §31 pairs
-- consecutive attempts on purpose -- attempt N is the clean arm and N+1 the
-- exposed arm -- and a pair spanning a gap would be comparing across
-- intervening attempts the table never recorded anything about.
CREATE TRIGGER memory_lesson_arm_pairs_consecutive_attempts
BEFORE INSERT ON memory_lesson_arm_pairs
WHEN NEW.exposed_attempt_number != NEW.clean_attempt_number + 1
BEGIN SELECT RAISE(ABORT, 'the exposed arm must be the attempt immediately after the clean arm'); END;

-- void_reason is derived, not declared: a caller claiming valid when the two
-- rungs differ, or void when they match, would desynchronise the flag every
-- downstream confirmation count depends on. IS rather than = throughout,
-- because = against NULL is NULL and a NULL WHEN clause never fires, which
-- would let a NULL void_reason paired with differing rungs through silently.
CREATE TRIGGER memory_lesson_arm_pairs_void_reason_matches_rungs
BEFORE INSERT ON memory_lesson_arm_pairs
WHEN (NEW.clean_rung IS NEW.exposed_rung) = (NEW.void_reason IS 'rung-changed')
BEGIN SELECT RAISE(ABORT, 'void_reason must be rung-changed exactly when the two arms ran at different rungs'); END;

-- A pair is a historical fact about what a run actually did. Rewriting one
-- would make the confirmation count this table exists to support editable
-- after the fact, which is the exact failure mode independence checks exist
-- to rule out elsewhere in this subsystem.
CREATE TRIGGER memory_lesson_arm_pairs_immutable_update
BEFORE UPDATE ON memory_lesson_arm_pairs
BEGIN SELECT RAISE(ABORT, 'memory lesson arm pairs are immutable'); END;

CREATE TRIGGER memory_lesson_arm_pairs_immutable_delete
BEFORE DELETE ON memory_lesson_arm_pairs
BEGIN SELECT RAISE(ABORT, 'memory lesson arm pairs are immutable'); END;
