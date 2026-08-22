-- PIPE-145al: bind an existing episode-scoped memory-influence record
-- (episode_memory_influence_events, migration 000035) to the repair epoch,
-- staged candidate, and finding group it was actually exercised against.
--
-- This is deliberately a LINKAGE over the existing influence path, not a
-- second one: the action (used/adapted/rejected), the justification, and
-- the idempotency key all still live on episode_memory_influence_events,
-- written exactly as they are today by
-- (*storage.Repositories).RecordEpisodeMemoryInfluence (MEM-004a), reused
-- unmodified by PIPE-145ak/al's repair-context callers. This table adds
-- only what that generic table cannot know: which repair epoch and staged
-- candidate the influence was exercised against.
--
-- The "final promoted outcome" PIPE-145al's ticket text asks for is
-- deliberately NOT a column here. repair_staged_revisions.status is itself
-- append-only history (migration 000077's
-- repair_staged_revision_status_history), so a candidate's promoted state
-- is always answerable at read time by joining staged_candidate_sha256
-- against it; storing a second, potentially stale copy of that fact here
-- would violate "preserve immutable historical records; represent later
-- correction through revisions or invalidation overlays" the moment a
-- candidate that was 'candidate' at link time later became 'promoted'.

CREATE TABLE repair_memory_influence_links (
    influence_event_id TEXT PRIMARY KEY REFERENCES episode_memory_influence_events(id),
    epoch_id TEXT NOT NULL REFERENCES repair_epochs(id),
    staged_candidate_sha256 TEXT NOT NULL CHECK (
        length(staged_candidate_sha256) = 64
        AND staged_candidate_sha256 NOT GLOB '*[^0-9a-f]*'
    ),
    finding_group_id TEXT REFERENCES repair_groups(id),
    provenance_sha256 TEXT NOT NULL CHECK (
        length(provenance_sha256) = 64
        AND provenance_sha256 NOT GLOB '*[^0-9a-f]*'
    ),
    created_at_unix_micros INTEGER NOT NULL CHECK (created_at_unix_micros >= 0)
) STRICT;

CREATE INDEX repair_memory_influence_links_by_epoch
    ON repair_memory_influence_links(epoch_id);
CREATE INDEX repair_memory_influence_links_by_candidate
    ON repair_memory_influence_links(epoch_id, staged_candidate_sha256);

-- Immutable, append-only history, matching every other repair_* ledger
-- table in migration 000077.
CREATE TRIGGER repair_memory_influence_links_immutable_update
BEFORE UPDATE ON repair_memory_influence_links
BEGIN SELECT RAISE(ABORT, 'repair memory influence links are immutable'); END;
CREATE TRIGGER repair_memory_influence_links_immutable_delete
BEFORE DELETE ON repair_memory_influence_links
BEGIN SELECT RAISE(ABORT, 'repair memory influence links are immutable'); END;

-- The staged candidate this influence is linked to must actually exist in
-- the named epoch -- never an epoch/candidate pair invented at link time
-- (AGENTS.md's Storage rule: "Add explicit project-boundary predicates to
-- memory, graph, vector, and retrieval queries").
CREATE TRIGGER repair_memory_influence_links_candidate_exists
BEFORE INSERT ON repair_memory_influence_links
WHEN NOT EXISTS (
    SELECT 1 FROM repair_staged_revisions
    WHERE epoch_id = NEW.epoch_id AND content_sha256 = NEW.staged_candidate_sha256
)
BEGIN SELECT RAISE(ABORT, 'repair memory influence linked to a staged candidate absent from that epoch'); END;

-- A named finding group must belong to the same epoch as the link.
CREATE TRIGGER repair_memory_influence_links_group_scope
BEFORE INSERT ON repair_memory_influence_links
WHEN NEW.finding_group_id IS NOT NULL AND NOT EXISTS (
    SELECT 1 FROM repair_groups WHERE id = NEW.finding_group_id AND epoch_id = NEW.epoch_id
)
BEGIN SELECT RAISE(ABORT, 'repair memory influence group does not belong to the linked epoch'); END;
