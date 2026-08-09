-- Durable, episode-scoped disposition of an admitted atom that pre-work
-- recall actually presented. Presentation is not influence: a row exists only
-- when the implementation completion turn explicitly reports used, adapted,
-- or rejected. The exact immutable documentation revision is the target, so a
-- later invalidation can find every episode that depended on it.
CREATE TABLE atom_reuse_influence_events (
    id TEXT PRIMARY KEY,
    episode_id TEXT NOT NULL REFERENCES episodes(id),
    atom_documentation_revision_id TEXT NOT NULL REFERENCES atom_documentation_revisions(id),
    action TEXT NOT NULL CHECK (action IN ('used', 'adapted', 'rejected')),
    justification_redacted TEXT NOT NULL CHECK (length(justification_redacted) BETWEEN 1 AND 2048),
    idempotency_key TEXT NOT NULL CHECK (length(idempotency_key) BETWEEN 1 AND 255),
    recorded_at_unix_micros INTEGER NOT NULL CHECK (recorded_at_unix_micros >= 0),
    UNIQUE (episode_id, atom_documentation_revision_id),
    UNIQUE (episode_id, idempotency_key)
) STRICT;

CREATE INDEX atom_reuse_influence_events_by_episode
    ON atom_reuse_influence_events(episode_id);
CREATE INDEX atom_reuse_influence_events_by_revision
    ON atom_reuse_influence_events(atom_documentation_revision_id);

CREATE TRIGGER atom_reuse_influence_events_project_boundary
BEFORE INSERT ON atom_reuse_influence_events
WHEN (SELECT project_id FROM episodes WHERE id = NEW.episode_id)
     != (SELECT project_id FROM atom_documentation_revisions
          WHERE id = NEW.atom_documentation_revision_id)
BEGIN SELECT RAISE(ABORT, 'atom reuse influence crosses the episode project boundary'); END;

CREATE TRIGGER atom_reuse_influence_events_immutable_update
BEFORE UPDATE ON atom_reuse_influence_events
BEGIN SELECT RAISE(ABORT, 'atom reuse influence events are immutable'); END;

CREATE TRIGGER atom_reuse_influence_events_immutable_delete
BEFORE DELETE ON atom_reuse_influence_events
BEGIN SELECT RAISE(ABORT, 'atom reuse influence events are immutable'); END;
