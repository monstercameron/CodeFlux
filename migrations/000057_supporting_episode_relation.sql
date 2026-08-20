-- MEM-033: separate "this episode PRODUCED the fact" from "this episode was
-- EXPOSED to it".
--
-- memory_artifact_supporting_episode has carried both meanings in one row
-- shape, and they are not the same relation:
--
--   * internal/domain/memory.go's MemoryArtifactLineage documents
--     SupportingEpisodes as "every episode that EXPOSED this artifact
--     revision", and ConfirmsMemoryArtifactIndependently reads it that way --
--     an episode that saw an artifact cannot independently confirm it (§31,
--     "Descendants of a pattern do not independently confirm their ancestor").
--   * UpsertExtractedMemoryFact writes a row here to record the episode that
--     OBSERVED the fact being extracted, which is production, not exposure.
--
-- Conflating them makes the independence check unusable: extraction records the
-- producing episode moments before promotion, so every candidate would look
-- exposed to its own promoting episode and no artifact could ever be promoted.
-- Separating them is what lets the check be added at all.
--
-- relation joins the primary key rather than replacing a column: one episode
-- can legitimately both produce a fact and later be shown it, and those are two
-- facts about that pair, not one row to overwrite.
--
-- Existing rows are backfilled as 'produced'. Every writer of this table today
-- is an extraction path, and nothing has ever recorded injection exposure --
-- that writer arrives with this change.
--
-- SQLite cannot alter a primary key or add a CHECK, so this is a
-- create-copy-drop-rename. All four triggers and the index are recreated
-- afterwards, because dropping a table drops both.

CREATE TABLE memory_artifact_supporting_episode_rebuilt (
    artifact_id TEXT NOT NULL REFERENCES memory_artifacts(id),
    episode_id TEXT NOT NULL REFERENCES episodes(id),
    relation TEXT NOT NULL CHECK (relation IN ('produced', 'exposed')),
    recorded_at_unix_micros INTEGER NOT NULL CHECK (recorded_at_unix_micros >= 0),
    PRIMARY KEY (artifact_id, episode_id, relation)
) STRICT, WITHOUT ROWID;

INSERT INTO memory_artifact_supporting_episode_rebuilt (
    artifact_id, episode_id, relation, recorded_at_unix_micros
)
SELECT artifact_id, episode_id, 'produced', recorded_at_unix_micros
FROM memory_artifact_supporting_episode;

DROP TABLE memory_artifact_supporting_episode;

ALTER TABLE memory_artifact_supporting_episode_rebuilt RENAME TO memory_artifact_supporting_episode;

CREATE INDEX memory_artifact_supporting_episode_by_episode
    ON memory_artifact_supporting_episode(episode_id);

CREATE INDEX memory_artifact_supporting_episode_by_relation
    ON memory_artifact_supporting_episode(artifact_id, relation);

CREATE TRIGGER memory_artifact_supporting_episode_project_boundary
BEFORE INSERT ON memory_artifact_supporting_episode
WHEN (SELECT project_id FROM memory_artifacts WHERE id = NEW.artifact_id)
     != (SELECT project_id FROM episodes WHERE id = NEW.episode_id)
BEGIN SELECT RAISE(ABORT, 'memory artifact supporting episode crosses the owning project boundary'); END;

CREATE TRIGGER memory_artifact_supporting_episode_immutable_update
BEFORE UPDATE ON memory_artifact_supporting_episode
BEGIN SELECT RAISE(ABORT, 'memory artifact supporting episode links are immutable'); END;
CREATE TRIGGER memory_artifact_supporting_episode_immutable_delete
BEFORE DELETE ON memory_artifact_supporting_episode
BEGIN SELECT RAISE(ABORT, 'memory artifact supporting episode links are immutable'); END;
