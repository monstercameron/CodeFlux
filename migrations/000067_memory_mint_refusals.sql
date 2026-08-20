-- MEM-055: every refusal at any step of the mint pipeline writes a row naming
-- its gate (invariant 64).
--
-- Without this table a refusal is invisible: the candidate simply does not
-- appear, and "the run learned nothing" and "the run learned nothing because
-- forty candidates were refused for naming temp paths" look identical. The
-- second is actionable and the first is not.
--
-- The gate vocabulary is closed. A refusal attributed to a gate nobody declared
-- cannot be grouped, counted, or fixed -- and an open vocabulary is how a
-- pipeline ends up with a dozen spellings of the same refusal.

CREATE TABLE memory_mint_refusals (
    id TEXT PRIMARY KEY,
    project_id TEXT NOT NULL REFERENCES projects(id),
    episode_id TEXT REFERENCES episodes(id),
    -- kind is the candidate's artifact kind, so a reader can see WHICH kind of
    -- memory keeps being refused rather than only that something was.
    kind TEXT NOT NULL CHECK (length(kind) BETWEEN 1 AND 64),
    gate TEXT NOT NULL CHECK (gate IN (
        'source-admission',
        'q1-volatile-binding',
        'q3-unrenderable',
        'q5-stale-on-arrival',
        'tombstone-refuses-remint',
        'q6-self-derived',
        'q7-near-duplicate',
        'episode-mint-cap',
        'episode-hypothesis-cap',
        'mint-timeout'
    )),
    detail_redacted TEXT NOT NULL CHECK (length(detail_redacted) BETWEEN 1 AND 2048),
    refused_at_unix_micros INTEGER NOT NULL CHECK (refused_at_unix_micros >= 0)
) STRICT;

CREATE INDEX memory_mint_refusals_by_episode
    ON memory_mint_refusals(episode_id, refused_at_unix_micros);

CREATE INDEX memory_mint_refusals_by_gate
    ON memory_mint_refusals(project_id, gate, refused_at_unix_micros);

-- A refusal is a historical fact about a candidate that was rejected. Rewriting
-- one would make the refusal ledger -- the only evidence that the gates run at
-- all -- unfalsifiable.
CREATE TRIGGER memory_mint_refusals_immutable_update
BEFORE UPDATE ON memory_mint_refusals
BEGIN SELECT RAISE(ABORT, 'memory mint refusals are immutable'); END;

CREATE TRIGGER memory_mint_refusals_immutable_delete
BEFORE DELETE ON memory_mint_refusals
BEGIN SELECT RAISE(ABORT, 'memory mint refusals are immutable'); END;

CREATE TRIGGER memory_mint_refusals_episode_project_boundary
BEFORE INSERT ON memory_mint_refusals
WHEN NEW.episode_id IS NOT NULL
 AND (SELECT project_id FROM episodes WHERE id = NEW.episode_id) IS NOT NEW.project_id
BEGIN SELECT RAISE(ABORT, 'memory mint refusal episode belongs to another project'); END;
