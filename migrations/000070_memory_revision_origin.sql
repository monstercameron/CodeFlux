-- MEM-060: what produced a revision, as distinct from whether it is the first.
--
-- `created_from_correction` is a boolean the CHECK constraint ties to
-- `supersedes_revision_id`: every revision after the first must carry 1. So it
-- does not actually mean "a person corrected this" -- it means "this is not
-- revision 1" -- and the inspector renders it as "A person's correction",
-- which is true today only because a correction is the sole way a second
-- revision has ever been created.
--
-- Narrowing needs a second way. A narrowed memory is the same claim with a
-- predicate it was missing, and it must re-earn authority: a new revision
-- starts at `candidate` by construction, which is exactly the demotion the
-- ticket asks for, and it does not require an edge back into `candidate` that
-- the maturity lattice deliberately lacks.
--
-- ADD COLUMN rather than widening the CHECK, which would need the rebuild
-- MEM-051 is blocked on. Existing rows are backfilled FROM the boolean, so no
-- correction loses its label.

ALTER TABLE memory_artifact_revisions
    ADD COLUMN revision_origin TEXT NOT NULL DEFAULT 'extraction';

UPDATE memory_artifact_revisions
   SET revision_origin = 'user-correction'
 WHERE created_from_correction = 1;

-- The origin is a property of an immutable revision.
CREATE TRIGGER memory_artifact_revisions_origin_immutable
BEFORE UPDATE OF revision_origin ON memory_artifact_revisions
WHEN NEW.revision_origin != OLD.revision_origin
BEGIN SELECT RAISE(ABORT, 'a memory artifact revision origin is immutable'); END;

-- The closed value set is enforced here rather than by a CHECK, matching
-- migration 000060's reasoning: adding a CHECK to this table needs a rebuild,
-- and the Go type is the only thing standing between a typo and a row the
-- inspector reads. The trigger below is the half a raw INSERT cannot bypass.
CREATE TRIGGER memory_artifact_revisions_origin_declared
BEFORE INSERT ON memory_artifact_revisions
WHEN NEW.revision_origin NOT IN ('extraction', 'user-correction', 'narrowing')
BEGIN SELECT RAISE(ABORT, 'a memory artifact revision origin is not declared'); END;
