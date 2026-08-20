-- MEM-059: the neg-neg deadlock, and the only sanctioned way out of one.
--
-- If every available action is prohibited by some applicable negative, the run
-- has no legal move and precedence cannot help: ordering prohibitions does not
-- make one of them permit anything.
--
-- The response is a SUSPENSION, and the reason it is a durable row rather than
-- an in-memory skip is the failure it exists to prevent: a safety memory that
-- quietly stops applying while nobody notices. Every suspension names which
-- prohibition stopped applying, to which run, and why -- so "the run proceeded"
-- and "the run proceeded because a prohibition was lifted" are different facts
-- in the record.
--
-- SCOPED TO ONE EPISODE, which is what makes it expire. An episode is one
-- attempt; the next attempt opens its own and inherits nothing. There is no
-- expiry column and no sweep, because a suspension that could outlive its run
-- is a prohibition that could be lifted permanently by accident.

CREATE TABLE memory_negative_suspensions (
    id TEXT PRIMARY KEY,
    project_id TEXT NOT NULL REFERENCES projects(id),
    episode_id TEXT NOT NULL REFERENCES episodes(id),
    artifact_id TEXT NOT NULL REFERENCES memory_artifacts(id),
    -- collision_key names the subject the deadlock was on, so a reader can see
    -- WHICH question had no legal answer rather than only that one did.
    collision_key TEXT NOT NULL CHECK (length(collision_key) BETWEEN 1 AND 128),
    -- trigger is the mechanical proxy that detected it. Closed vocabulary: an
    -- unnamed trigger would let a future caller suspend a prohibition for a
    -- reason nobody declared.
    trigger TEXT NOT NULL CHECK (trigger IN ('consecutive-distinct-rejections', 'agent-reported-exhaustion')),
    reason_redacted TEXT NOT NULL CHECK (length(reason_redacted) BETWEEN 1 AND 2048),
    recorded_at_unix_micros INTEGER NOT NULL CHECK (recorded_at_unix_micros >= 0),
    -- One suspension per prohibition per episode. A second attempt to suspend
    -- the same one is the same fact, not a new one.
    UNIQUE (episode_id, artifact_id)
) STRICT;

CREATE INDEX memory_negative_suspensions_by_episode
    ON memory_negative_suspensions(episode_id);

-- A suspension is a historical fact about a run that happened. Rewriting one
-- would make the record of which prohibitions were lifted unfalsifiable, which
-- is exactly the state this table exists to prevent.
CREATE TRIGGER memory_negative_suspensions_immutable_update
BEFORE UPDATE ON memory_negative_suspensions
BEGIN SELECT RAISE(ABORT, 'memory negative suspensions are immutable'); END;

CREATE TRIGGER memory_negative_suspensions_immutable_delete
BEFORE DELETE ON memory_negative_suspensions
BEGIN SELECT RAISE(ABORT, 'memory negative suspensions are immutable'); END;

CREATE TRIGGER memory_negative_suspensions_episode_project_boundary
BEFORE INSERT ON memory_negative_suspensions
WHEN (SELECT project_id FROM episodes WHERE id = NEW.episode_id) IS NOT NEW.project_id
BEGIN SELECT RAISE(ABORT, 'memory negative suspension episode belongs to another project'); END;

CREATE TRIGGER memory_negative_suspensions_artifact_project_boundary
BEFORE INSERT ON memory_negative_suspensions
WHEN (SELECT project_id FROM memory_artifacts WHERE id = NEW.artifact_id) IS NOT NEW.project_id
BEGIN SELECT RAISE(ABORT, 'memory negative suspension artifact belongs to another project'); END;
