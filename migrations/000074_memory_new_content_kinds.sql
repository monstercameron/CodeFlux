-- MEM-051. The three missing content kinds: mechanical-rule, routing-evidence,
-- and advisory-pattern (docs/memory-subsystem.md §4.5, Appendix A.10).
--
-- WHY THIS IS A REBUILD AND WHY THE REBUILD WAS THOUGHT IMPOSSIBLE.
-- `kind` is a closed CHECK on two STRICT tables, and SQLite cannot alter a
-- CHECK. Every migration here runs inside BeginTx (internal/storage/migrate.go)
-- on a pool connection carrying foreign_keys(1), and `PRAGMA foreign_keys` is a
-- NO-OP inside a transaction -- so the documented table-rebuild procedure, which
-- begins by turning foreign keys off, cannot be performed by this engine.
-- Measured, not assumed: with child rows present, DROP TABLE on the renamed
-- parent fails with FOREIGN KEY constraint failed (787), and
-- `PRAGMA legacy_alter_table = ON` does NOT stop this build rewriting child FK
-- references -- a rename-aside ordering commits children pointing at a table
-- that no longer exists, which foreign_key_check does not even report.
--
-- `PRAGMA defer_foreign_keys` is the way through, and it is the one pragma in
-- this family that IS settable inside a transaction: it defers enforcement to
-- COMMIT and resets itself at the end of the transaction, so it changes nothing
-- about the connection afterwards and cannot leak into the pool. The DROP is
-- then legal, and the deferred check at COMMIT is the same guarantee the
-- immediate check would have given.
--
-- Four ordering rules, each of which was a failure before it was a rule:
--   0. THE PARENT ROWS ARE CARRIED ASIDE AND RE-INSERTED AFTER THE RENAME, and
--      this is the rule that empty test databases cannot teach. `DROP TABLE` on
--      a parent performs an implicit DELETE, and with deferred foreign keys each
--      deleted parent row INCREMENTS a violation counter for every child row
--      referencing it. A rename does not decrement that counter -- only
--      inserting parent rows back under the referenced name does. So the
--      copy-then-drop-then-rename ordering commits cleanly against a database
--      with no rows and fails with FOREIGN KEY constraint failed (787) against
--      one with 22 artifacts and 22 revisions. Measured both ways on a copy of
--      a real retained ladder database.
--   1. The replacement table is created under a TEMPORARY name and renamed into
--      the final name LAST. The reverse (rename the old table aside) makes
--      SQLite rewrite every child's `REFERENCES memory_artifacts` to point at
--      the aside copy, which is then dropped -- a silently dangling schema.
--   2. Every trigger that NAMES a table being rebuilt must be absent while that
--      table does not exist, because ALTER TABLE ... RENAME re-parses the whole
--      schema. Otherwise the rename fails with "error in trigger
--      memory_artifact_revisions_kind_matches_artifact: no such table:
--      main.memory_artifacts". They are dropped up front and recreated verbatim.
--   3. A table's own indexes and triggers go with it when it is dropped, so they
--      are recreated too. They are reproduced here exactly as 000025..000070
--      left them; this migration changes the `kind` vocabulary and nothing else
--      about their behaviour.
--
-- ONE DEBT IS PAID WHILE THE TABLES ARE OPEN. 000060 added level, polarity,
-- admissibility_domain and admitted_under by ADD COLUMN and recorded that their
-- closed vocabularies could not be CHECKs "because adding a CHECK needs the
-- rebuild this file exists to avoid". This is that rebuild, and it is the only
-- place those CHECKs can ever be added, so they are added. Every value they
-- admit is one the Go writers already enforce; nothing that round-trips today
-- stops round-tripping.

PRAGMA defer_foreign_keys = ON;

-- ---------------------------------------------------------------------------
-- 1. Triggers on OTHER tables that name either table being rebuilt.
-- ---------------------------------------------------------------------------

-- Three of these sit on memory_artifact_revisions itself, which is NOT dropped
-- until step 3 -- so they are live, and they name memory_artifacts, during the
-- step-2 rename. They are recreated in step 3 with the rebuilt table.
DROP TRIGGER memory_artifact_revisions_kind_matches_artifact;
DROP TRIGGER memory_artifact_revisions_content_repository_project_boundary;
DROP TRIGGER memory_artifact_revisions_scope_repository_project_boundary;

DROP TRIGGER memory_artifact_derived_from_project_boundary;
DROP TRIGGER memory_artifact_embeddings_project_boundary;
DROP TRIGGER memory_artifact_influenced_by_project_boundary;
DROP TRIGGER memory_artifact_maturity_transitions_counterexample_project_boundary;
DROP TRIGGER memory_artifact_maturity_transitions_current_state_matches;
DROP TRIGGER memory_artifact_statement_citations_project_boundary;
DROP TRIGGER memory_artifact_supporting_episode_project_boundary;
DROP TRIGGER memory_artifact_supporting_evidence_project_boundary;
DROP TRIGGER memory_contradictions_project_boundary;
DROP TRIGGER memory_hypothesis_promotion_attempts_project_boundary;
DROP TRIGGER memory_negative_suspensions_artifact_project_boundary;
DROP TRIGGER memory_retrieval_candidates_project_boundary;

-- ---------------------------------------------------------------------------
-- 2. memory_artifacts.
-- ---------------------------------------------------------------------------

-- Carried aside first: the rows must outlive the DROP so they can be put back
-- under the referenced name inside the same transaction.
CREATE TABLE memory_artifacts_carry AS SELECT * FROM memory_artifacts;

CREATE TABLE memory_artifacts_rebuild (
    id TEXT PRIMARY KEY,
    kind TEXT NOT NULL CHECK (kind IN (
        'repository-fact', 'reviewed-command', 'file-to-test-mapping',
        'repository-convention', 'accepted-regression-case',
        'execution-recipe', 'executable-atom-reference',
        'observation-hypothesis',
        'mechanical-rule', 'routing-evidence', 'advisory-pattern'
    )),
    project_id TEXT NOT NULL REFERENCES projects(id),
    created_at_unix_micros INTEGER NOT NULL CHECK (created_at_unix_micros >= 0),
    deleted_at_unix_micros INTEGER CHECK (deleted_at_unix_micros >= created_at_unix_micros),
    deletion_reason_redacted TEXT CHECK (
        deletion_reason_redacted IS NULL OR length(deletion_reason_redacted) BETWEEN 1 AND 2048
    ),
    level INTEGER NOT NULL DEFAULT 1 CHECK (level BETWEEN 1 AND 4),
    polarity TEXT NOT NULL DEFAULT 'descriptive' CHECK (polarity IN (
        'positive', 'negative', 'constraint', 'descriptive'
    )),
    admissibility_domain TEXT NOT NULL DEFAULT 'navigation' CHECK (admissibility_domain IN (
        'correctness', 'spend', 'navigation'
    )),
    admitted_under TEXT NOT NULL DEFAULT 'gated' CHECK (admitted_under IN (
        'gated', 'pre-gates'
    )),
    binding_scope TEXT NOT NULL DEFAULT 'default' CHECK (binding_scope IN (
        'branch', 'default'
    )),
    binding_branch TEXT,
    collision_key TEXT NOT NULL DEFAULT '',
    collision_key_version INTEGER NOT NULL DEFAULT 0 CHECK (collision_key_version >= 0),
    CHECK ((deleted_at_unix_micros IS NULL) = (deletion_reason_redacted IS NULL))
) STRICT;

DROP TABLE memory_artifacts;
ALTER TABLE memory_artifacts_rebuild RENAME TO memory_artifacts;

-- The rows go back in AFTER the rename, which is what clears the deferred
-- foreign-key counter the DROP incremented (see rule 0). Before the triggers
-- are created, so a bulk restore of rows that were already valid does not pay
-- for re-validating itself.
INSERT INTO memory_artifacts (
    id, kind, project_id, created_at_unix_micros, deleted_at_unix_micros,
    deletion_reason_redacted, level, polarity, admissibility_domain,
    admitted_under, binding_scope, binding_branch, collision_key,
    collision_key_version
)
SELECT
    id, kind, project_id, created_at_unix_micros, deleted_at_unix_micros,
    deletion_reason_redacted, level, polarity, admissibility_domain,
    admitted_under, binding_scope, binding_branch, collision_key,
    collision_key_version
FROM memory_artifacts_carry;

DROP TABLE memory_artifacts_carry;

CREATE INDEX memory_artifacts_by_project
    ON memory_artifacts(project_id, kind, deleted_at_unix_micros);
CREATE INDEX memory_artifacts_by_retrieval_shape
    ON memory_artifacts(project_id, kind, level, admissibility_domain);
CREATE INDEX memory_artifacts_by_branch_scope
    ON memory_artifacts(project_id, binding_scope, binding_branch);
CREATE INDEX memory_artifacts_by_collision_key
    ON memory_artifacts(project_id, collision_key, collision_key_version)
    WHERE collision_key != '';

CREATE TRIGGER memory_artifacts_immutable_identity
BEFORE UPDATE ON memory_artifacts
WHEN NEW.id != OLD.id OR NEW.kind != OLD.kind OR NEW.project_id != OLD.project_id
  OR NEW.created_at_unix_micros != OLD.created_at_unix_micros
BEGIN SELECT RAISE(ABORT, 'memory artifact identity is immutable'); END;

CREATE TRIGGER memory_artifacts_reject_delete
BEFORE DELETE ON memory_artifacts
BEGIN SELECT RAISE(ABORT, 'memory artifacts are logically deleted, never removed'); END;

CREATE TRIGGER memory_artifacts_negative_level_ceiling_insert
BEFORE INSERT ON memory_artifacts
WHEN NEW.polarity = 'negative' AND NEW.level > 2
BEGIN SELECT RAISE(ABORT, 'a negative memory artifact cannot exceed level 2'); END;

CREATE TRIGGER memory_artifacts_negative_level_ceiling_update
BEFORE UPDATE ON memory_artifacts
WHEN NEW.polarity = 'negative' AND NEW.level > 2
BEGIN SELECT RAISE(ABORT, 'a negative memory artifact cannot exceed level 2'); END;

CREATE TRIGGER memory_artifacts_admitted_under_forward_only
BEFORE UPDATE OF admitted_under ON memory_artifacts
WHEN OLD.admitted_under = 'gated' AND NEW.admitted_under = 'pre-gates'
BEGIN SELECT RAISE(ABORT, 'a gated memory artifact cannot be relabelled pre-gates'); END;

CREATE TRIGGER memory_artifacts_branch_scope_shape_insert
BEFORE INSERT ON memory_artifacts
WHEN (NEW.binding_scope = 'branch') != (NEW.binding_branch IS NOT NULL)
   OR NEW.binding_scope NOT IN ('branch', 'default')
BEGIN SELECT RAISE(ABORT, 'a branch-scoped memory artifact names its branch and a default-scoped one does not'); END;

CREATE TRIGGER memory_artifacts_branch_scope_shape_update
BEFORE UPDATE ON memory_artifacts
WHEN (NEW.binding_scope = 'branch') != (NEW.binding_branch IS NOT NULL)
   OR NEW.binding_scope NOT IN ('branch', 'default')
BEGIN SELECT RAISE(ABORT, 'a branch-scoped memory artifact names its branch and a default-scoped one does not'); END;

CREATE TRIGGER memory_artifacts_branch_scope_widens_only
BEFORE UPDATE OF binding_scope ON memory_artifacts
WHEN OLD.binding_scope = 'default' AND NEW.binding_scope = 'branch'
BEGIN SELECT RAISE(ABORT, 'memory artifact branch scope widens on merge and never narrows'); END;

CREATE TRIGGER memory_artifacts_collision_key_immutable
BEFORE UPDATE OF collision_key ON memory_artifacts
WHEN OLD.collision_key != '' AND NEW.collision_key != OLD.collision_key
BEGIN SELECT RAISE(ABORT, 'a memory artifact collision key is immutable once computed'); END;

CREATE TRIGGER memory_artifacts_collision_key_version_tracks_key
BEFORE UPDATE OF collision_key_version ON memory_artifacts
WHEN NEW.collision_key_version != OLD.collision_key_version
 AND NEW.collision_key = OLD.collision_key
 AND OLD.collision_key != ''
BEGIN SELECT RAISE(ABORT, 'a memory artifact collision key version cannot move without its key'); END;

-- ---------------------------------------------------------------------------
-- 3. memory_artifact_revisions.
--
-- The binding-exemption CHECK grows by two kinds and the reason is the same one
-- execution-recipe and observation-hypothesis already carry: a claim that is not
-- ABOUT a revision cannot honestly name one.
--   routing-evidence  -- a cost observation about a routing key, not about code
--   advisory-pattern  -- a pattern indexed against a GATE, promoted from an
--                        unbound hypothesis; requiring a binding would force
--                        every caller to invent one
-- mechanical-rule is NOT exempt: it replays against accepted revisions and
-- carries the count, so a revision is exactly what it is anchored to.
-- ---------------------------------------------------------------------------

CREATE TABLE memory_artifact_revisions_carry AS SELECT * FROM memory_artifact_revisions;

CREATE TABLE memory_artifact_revisions_rebuild (
    id TEXT PRIMARY KEY,
    artifact_id TEXT NOT NULL REFERENCES memory_artifacts(id),
    revision_number INTEGER NOT NULL CHECK (revision_number >= 1),
    kind TEXT NOT NULL CHECK (kind IN (
        'repository-fact', 'reviewed-command', 'file-to-test-mapping',
        'repository-convention', 'accepted-regression-case',
        'execution-recipe', 'executable-atom-reference',
        'observation-hypothesis',
        'mechanical-rule', 'routing-evidence', 'advisory-pattern'
    )),
    scope_repository_id TEXT REFERENCES repositories(id),
    content_repository_id TEXT NOT NULL REFERENCES repositories(id),
    content_json TEXT NOT NULL CHECK (json_valid(content_json)),
    content_sha256 TEXT NOT NULL CHECK (length(content_sha256) = 64 AND content_sha256 NOT GLOB '*[^0-9a-f]*'),
    binding_known INTEGER CHECK (binding_known IN (0, 1)),
    binding_exact_revision TEXT CHECK (binding_exact_revision IS NULL OR length(binding_exact_revision) BETWEEN 1 AND 255),
    binding_valid_from_revision TEXT CHECK (binding_valid_from_revision IS NULL OR length(binding_valid_from_revision) BETWEEN 1 AND 255),
    binding_valid_until_revision TEXT CHECK (binding_valid_until_revision IS NULL OR length(binding_valid_until_revision) BETWEEN 1 AND 255),
    binding_unknown_reason TEXT CHECK (binding_unknown_reason IS NULL OR length(binding_unknown_reason) BETWEEN 1 AND 2048),
    maturity TEXT NOT NULL DEFAULT 'candidate' CHECK (maturity IN (
        'candidate', 'validated', 'preferred-for-experiment',
        'quarantined', 'invalidated', 'retired'
    )),
    supersedes_revision_id TEXT REFERENCES memory_artifact_revisions(id),
    created_from_correction INTEGER NOT NULL CHECK (created_from_correction IN (0, 1)),
    idempotency_key TEXT NOT NULL CHECK (length(idempotency_key) BETWEEN 1 AND 255),
    created_at_unix_micros INTEGER NOT NULL CHECK (created_at_unix_micros >= 0),
    revision_origin TEXT NOT NULL DEFAULT 'extraction' CHECK (revision_origin IN (
        'extraction', 'user-correction', 'narrowing'
    )),
    UNIQUE (artifact_id, revision_number),
    UNIQUE (artifact_id, idempotency_key),
    CHECK (
        (kind IN ('execution-recipe', 'observation-hypothesis',
                  'routing-evidence', 'advisory-pattern')
            AND binding_known IS NULL AND binding_exact_revision IS NULL
            AND binding_valid_from_revision IS NULL AND binding_valid_until_revision IS NULL
            AND binding_unknown_reason IS NULL)
        OR
        (kind NOT IN ('execution-recipe', 'observation-hypothesis',
                      'routing-evidence', 'advisory-pattern')
            AND binding_known IS NOT NULL)
    ),
    CHECK (
        binding_known IS NULL
        OR (binding_known = 0 AND binding_exact_revision IS NULL AND binding_valid_from_revision IS NULL
            AND binding_valid_until_revision IS NULL AND binding_unknown_reason IS NOT NULL)
        OR (binding_known = 1 AND binding_unknown_reason IS NULL
            AND (binding_exact_revision IS NOT NULL OR binding_valid_from_revision IS NOT NULL))
    ),
    CHECK (
        (supersedes_revision_id IS NULL AND revision_number = 1 AND created_from_correction = 0)
        OR (supersedes_revision_id IS NOT NULL AND revision_number > 1 AND created_from_correction = 1)
    )
) STRICT;

DROP TABLE memory_artifact_revisions;
ALTER TABLE memory_artifact_revisions_rebuild RENAME TO memory_artifact_revisions;

-- Same as above, and this table needs it more: five tables reference it, so the
-- counter the DROP increments is five families deep.
INSERT INTO memory_artifact_revisions (
    id, artifact_id, revision_number, kind, scope_repository_id,
    content_repository_id, content_json, content_sha256, binding_known,
    binding_exact_revision, binding_valid_from_revision,
    binding_valid_until_revision, binding_unknown_reason, maturity,
    supersedes_revision_id, created_from_correction, idempotency_key,
    created_at_unix_micros, revision_origin
)
SELECT
    id, artifact_id, revision_number, kind, scope_repository_id,
    content_repository_id, content_json, content_sha256, binding_known,
    binding_exact_revision, binding_valid_from_revision,
    binding_valid_until_revision, binding_unknown_reason, maturity,
    supersedes_revision_id, created_from_correction, idempotency_key,
    created_at_unix_micros, revision_origin
FROM memory_artifact_revisions_carry;

DROP TABLE memory_artifact_revisions_carry;

CREATE INDEX memory_artifact_revisions_by_artifact
    ON memory_artifact_revisions(artifact_id, revision_number DESC);
CREATE INDEX memory_artifact_revisions_by_maturity
    ON memory_artifact_revisions(maturity, content_repository_id);

CREATE TRIGGER memory_artifact_revisions_kind_matches_artifact
BEFORE INSERT ON memory_artifact_revisions
WHEN NOT EXISTS (
    SELECT 1 FROM memory_artifacts
    WHERE id = NEW.artifact_id AND kind = NEW.kind AND deleted_at_unix_micros IS NULL
)
BEGIN SELECT RAISE(ABORT, 'memory artifact revision kind does not match its artifact'); END;

CREATE TRIGGER memory_artifact_revisions_content_repository_project_boundary
BEFORE INSERT ON memory_artifact_revisions
WHEN (SELECT project_id FROM repositories WHERE id = NEW.content_repository_id)
     != (SELECT project_id FROM memory_artifacts WHERE id = NEW.artifact_id)
BEGIN SELECT RAISE(ABORT, 'memory artifact content repository crosses the owning project boundary'); END;

CREATE TRIGGER memory_artifact_revisions_scope_repository_project_boundary
BEFORE INSERT ON memory_artifact_revisions
WHEN NEW.scope_repository_id IS NOT NULL
 AND (SELECT project_id FROM repositories WHERE id = NEW.scope_repository_id)
     != (SELECT project_id FROM memory_artifacts WHERE id = NEW.artifact_id)
BEGIN SELECT RAISE(ABORT, 'memory artifact scope repository crosses the owning project boundary'); END;

CREATE TRIGGER memory_artifact_revisions_supersedes_same_artifact
BEFORE INSERT ON memory_artifact_revisions
WHEN NEW.supersedes_revision_id IS NOT NULL
 AND NOT EXISTS (
     SELECT 1 FROM memory_artifact_revisions
     WHERE id = NEW.supersedes_revision_id AND artifact_id = NEW.artifact_id
       AND revision_number = NEW.revision_number - 1
 )
BEGIN SELECT RAISE(ABORT, 'memory artifact revision does not immediately supersede its prior revision'); END;

CREATE TRIGGER memory_artifact_revisions_origin_declared
BEFORE INSERT ON memory_artifact_revisions
WHEN NEW.revision_origin NOT IN ('extraction', 'user-correction', 'narrowing')
BEGIN SELECT RAISE(ABORT, 'a memory artifact revision origin is not declared'); END;

CREATE TRIGGER memory_artifact_revisions_origin_immutable
BEFORE UPDATE OF revision_origin ON memory_artifact_revisions
WHEN NEW.revision_origin != OLD.revision_origin
BEGIN SELECT RAISE(ABORT, 'a memory artifact revision origin is immutable'); END;

CREATE TRIGGER memory_artifact_revisions_immutable_content
BEFORE UPDATE ON memory_artifact_revisions
WHEN NEW.artifact_id != OLD.artifact_id
  OR NEW.revision_number != OLD.revision_number
  OR NEW.kind != OLD.kind
  OR NEW.scope_repository_id IS NOT OLD.scope_repository_id
  OR NEW.content_repository_id != OLD.content_repository_id
  OR NEW.content_json != OLD.content_json
  OR NEW.content_sha256 != OLD.content_sha256
  OR NEW.binding_known IS NOT OLD.binding_known
  OR NEW.binding_exact_revision IS NOT OLD.binding_exact_revision
  OR NEW.binding_valid_from_revision IS NOT OLD.binding_valid_from_revision
  OR NEW.binding_valid_until_revision IS NOT OLD.binding_valid_until_revision
  OR NEW.binding_unknown_reason IS NOT OLD.binding_unknown_reason
  OR NEW.supersedes_revision_id IS NOT OLD.supersedes_revision_id
  OR NEW.created_from_correction != OLD.created_from_correction
  OR NEW.idempotency_key != OLD.idempotency_key
  OR NEW.created_at_unix_micros != OLD.created_at_unix_micros
BEGIN SELECT RAISE(ABORT, 'memory artifact revision content is immutable'); END;

CREATE TRIGGER memory_artifact_revisions_reject_delete
BEFORE DELETE ON memory_artifact_revisions
BEGIN SELECT RAISE(ABORT, 'memory artifact revisions are immutable'); END;

CREATE TRIGGER memory_artifact_revisions_maturity_requires_logged_transition
BEFORE UPDATE ON memory_artifact_revisions
WHEN NEW.maturity != OLD.maturity
 AND NOT EXISTS (
     SELECT 1 FROM memory_artifact_maturity_transitions
     WHERE revision_id = NEW.id AND from_state = OLD.maturity AND to_state = NEW.maturity
 )
BEGIN SELECT RAISE(ABORT, 'memory artifact maturity change has no matching logged transition'); END;

-- ---------------------------------------------------------------------------
-- 4. The cross-table triggers, recreated verbatim.
-- ---------------------------------------------------------------------------

CREATE TRIGGER memory_artifact_derived_from_project_boundary
BEFORE INSERT ON memory_artifact_derived_from
WHEN (SELECT project_id FROM memory_artifacts WHERE id = NEW.artifact_id)
     != (SELECT project_id FROM memory_artifacts WHERE id = NEW.ancestor_artifact_id)
BEGIN SELECT RAISE(ABORT, 'derived_from lineage crosses the owning project boundary'); END;

CREATE TRIGGER memory_artifact_embeddings_project_boundary
BEFORE INSERT ON memory_artifact_embeddings
WHEN (SELECT project_id FROM memory_embedding_spaces WHERE id = NEW.embedding_space_id)
     != (SELECT project_id FROM memory_artifacts
          WHERE id = (SELECT artifact_id FROM memory_artifact_revisions WHERE id = NEW.revision_id))
BEGIN SELECT RAISE(ABORT, 'memory artifact embedding crosses the owning project boundary'); END;

CREATE TRIGGER memory_artifact_influenced_by_project_boundary
BEFORE INSERT ON memory_artifact_influenced_by
WHEN (SELECT project_id FROM memory_artifacts WHERE id = NEW.artifact_id)
     != (SELECT project_id FROM memory_artifacts WHERE id = NEW.ancestor_artifact_id)
BEGIN SELECT RAISE(ABORT, 'influenced_by lineage crosses the owning project boundary'); END;

CREATE TRIGGER memory_artifact_maturity_transitions_counterexample_project_boundary
BEFORE INSERT ON memory_artifact_maturity_transitions
WHEN NEW.counterexample_evidence_id IS NOT NULL
 AND (
     SELECT thread.project_id FROM evidence
     JOIN tasks AS task ON task.id = evidence.task_id
     JOIN threads AS thread ON thread.id = task.thread_id
     WHERE evidence.id = NEW.counterexample_evidence_id
 ) != (
     SELECT memory_artifacts.project_id
     FROM memory_artifact_revisions
     JOIN memory_artifacts ON memory_artifacts.id = memory_artifact_revisions.artifact_id
     WHERE memory_artifact_revisions.id = NEW.revision_id
 )
BEGIN SELECT RAISE(ABORT, 'memory artifact maturity transition counterexample evidence crosses the owning project boundary'); END;

CREATE TRIGGER memory_artifact_maturity_transitions_current_state_matches
BEFORE INSERT ON memory_artifact_maturity_transitions
WHEN NOT EXISTS (
    SELECT 1 FROM memory_artifact_revisions WHERE id = NEW.revision_id AND maturity = NEW.from_state
)
BEGIN SELECT RAISE(ABORT, 'memory artifact maturity transition does not match the current recorded maturity'); END;

CREATE TRIGGER memory_artifact_statement_citations_project_boundary
BEFORE INSERT ON memory_artifact_statement_citations
WHEN (SELECT project_id FROM memory_artifacts
      WHERE id = (SELECT artifact_id FROM memory_artifact_revisions WHERE id = NEW.revision_id))
     != (SELECT project_id FROM memory_artifacts WHERE id = NEW.cited_artifact_id)
BEGIN SELECT RAISE(ABORT, 'memory artifact statement citation crosses the owning project boundary'); END;

CREATE TRIGGER memory_artifact_supporting_episode_project_boundary
BEFORE INSERT ON memory_artifact_supporting_episode
WHEN (SELECT project_id FROM memory_artifacts WHERE id = NEW.artifact_id)
     != (SELECT project_id FROM episodes WHERE id = NEW.episode_id)
BEGIN SELECT RAISE(ABORT, 'memory artifact supporting episode crosses the owning project boundary'); END;

CREATE TRIGGER memory_artifact_supporting_evidence_project_boundary
BEFORE INSERT ON memory_artifact_supporting_evidence
WHEN (
    SELECT thread.project_id FROM evidence
    JOIN tasks AS task ON task.id = evidence.task_id
    JOIN threads AS thread ON thread.id = task.thread_id
    WHERE evidence.id = NEW.evidence_id
) != (
    SELECT memory_artifacts.project_id
    FROM memory_artifact_revisions
    JOIN memory_artifacts ON memory_artifacts.id = memory_artifact_revisions.artifact_id
    WHERE memory_artifact_revisions.id = NEW.revision_id
)
BEGIN SELECT RAISE(ABORT, 'memory artifact supporting evidence crosses the owning project boundary'); END;

CREATE TRIGGER memory_contradictions_project_boundary
BEFORE INSERT ON memory_contradictions
WHEN (SELECT project_id FROM memory_artifacts WHERE id = NEW.subject_artifact_id) != NEW.project_id
   OR (NEW.counterpart_artifact_id IS NOT NULL
       AND (SELECT project_id FROM memory_artifacts WHERE id = NEW.counterpart_artifact_id) != NEW.project_id)
BEGIN SELECT RAISE(ABORT, 'memory contradiction crosses the owning project boundary'); END;

CREATE TRIGGER memory_hypothesis_promotion_attempts_project_boundary
BEFORE INSERT ON memory_hypothesis_promotion_attempts
WHEN NEW.promoted_to_artifact_id IS NOT NULL
 AND (SELECT project_id FROM memory_artifacts WHERE id = NEW.promoted_to_artifact_id)
     IS NOT (SELECT project_id FROM memory_artifacts WHERE id = NEW.artifact_id)
BEGIN SELECT RAISE(ABORT, 'a hypothesis promotion crosses the owning project boundary'); END;

CREATE TRIGGER memory_negative_suspensions_artifact_project_boundary
BEFORE INSERT ON memory_negative_suspensions
WHEN (SELECT project_id FROM memory_artifacts WHERE id = NEW.artifact_id) IS NOT NEW.project_id
BEGIN SELECT RAISE(ABORT, 'memory negative suspension artifact belongs to another project'); END;

CREATE TRIGGER memory_retrieval_candidates_project_boundary
BEFORE INSERT ON memory_retrieval_candidates
WHEN (SELECT project_id FROM memory_retrieval_queries WHERE id = NEW.query_id)
     != (SELECT project_id FROM memory_artifacts
          WHERE id = (SELECT artifact_id FROM memory_artifact_revisions WHERE id = NEW.revision_id))
BEGIN SELECT RAISE(ABORT, 'memory retrieval candidate crosses the query project boundary'); END;
