-- MEM-058: the collision key.
--
-- Two memories can only collide if they are about the same thing. Detecting
-- that needs a key COARSER than the normalised identity used for dedupe --
-- which must be exact -- but fine enough to group claims about one subject:
-- for a reviewed command, (repository, purpose); for a convention, its rule
-- target; for a recipe, its applicability class.
--
-- Declared and versioned, exactly like MEM-022's routing key, and for the same
-- reason: a key whose grouping changed is a different key wearing the same
-- value. `collision_key_version` is what stops a reader from comparing two keys
-- computed under different groupings and concluding they disagree.
--
-- ADD COLUMN rather than a rebuild, following migrations 000060 and 000062. The
-- kind CHECK on this table cannot be widened without a rebuild (see MEM-051's
-- recorded blocker), but adding a column needs none -- and the closed value set
-- for the version is enforced in Go, where the key computation lives, rather
-- than by a CHECK that would pin the schema to one version number.
--
-- Existing rows get an EMPTY key, not a computed one. Computing it here would
-- mean writing the grouping rules twice, in SQL and in Go, and the two would
-- drift; an empty key reads as "not yet computed", which is honest, and
-- CollisionKeyFor backfills on the next write. Detection treats an empty key as
-- "collides with nothing", which is the fail-safe direction: a missed collision
-- costs a contradiction nobody filed, while a spurious one costs a false
-- accusation against a memory that is fine.

ALTER TABLE memory_artifacts ADD COLUMN collision_key TEXT NOT NULL DEFAULT '';
ALTER TABLE memory_artifacts ADD COLUMN collision_key_version INTEGER NOT NULL DEFAULT 0;

-- Mint-time detection is ONE INDEXED LOOKUP: the new candidate against live
-- artifacts sharing its key, inside its own project. There is deliberately no
-- global scan -- all-pairs is O(n^2) in store size, which AGENTS.md forbids and
-- which would grow precisely as memory succeeds.
CREATE INDEX memory_artifacts_by_collision_key
    ON memory_artifacts(project_id, collision_key, collision_key_version)
    WHERE collision_key != '';

-- A key is a property of the claim, and the claim is immutable. Recomputing one
-- in place would silently move an artifact into a different collision group
-- without anything recording that it moved.
CREATE TRIGGER memory_artifacts_collision_key_immutable
BEFORE UPDATE OF collision_key ON memory_artifacts
WHEN OLD.collision_key != '' AND NEW.collision_key != OLD.collision_key
BEGIN SELECT RAISE(ABORT, 'a memory artifact collision key is immutable once computed'); END;

-- The version moves only with the key. A version bumped alone would claim the
-- key was computed under rules it was not.
CREATE TRIGGER memory_artifacts_collision_key_version_tracks_key
BEFORE UPDATE OF collision_key_version ON memory_artifacts
WHEN NEW.collision_key_version != OLD.collision_key_version
 AND NEW.collision_key = OLD.collision_key
 AND OLD.collision_key != ''
BEGIN SELECT RAISE(ABORT, 'a memory artifact collision key version cannot move without its key'); END;
