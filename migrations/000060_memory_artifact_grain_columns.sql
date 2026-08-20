-- MEM-044: the artifact-grained columns, and their backfill.
--
-- level, polarity, and admissibility_domain are properties of the FACT, not of
-- one wording of it, so they belong on memory_artifacts rather than on
-- memory_artifact_revisions. The placement is not a style choice: the
-- derived_from edge that defines level is keyed artifact-to-artifact
-- (migrations/000025:322), so a revision-grained level could disagree with the
-- edge that defines it.
--
-- WHY THIS IS NOT A TABLE REBUILD
-- ------------------------------
-- The stronger form -- rebuild with CHECK constraints -- was written first and
-- abandoned deliberately. TEN triggers on OTHER tables reference
-- memory_artifacts in their bodies, and SQLite's ALTER TABLE ... RENAME
-- validates every existing trigger, so a rebuild must drop and recreate all ten
-- VERBATIM. Seven are project-boundary triggers. One typo while hand-copying
-- one of those is a silent cross-project memory leak that no Go-side check
-- would catch, and that risk is worse than what a CHECK constraint buys here.
--
-- So: NOT NULL comes from the schema (SQLite can add a NOT NULL column when a
-- constant default is supplied), and the closed value sets come from the Go
-- types in internal/storage, which already validate every enum they write.
-- Recorded rather than left implicit, because "why is this one not a CHECK when
-- everything else is" is a fair question to ask of this file.
--
-- THE DEFAULTS ARE FAIL-SAFE
-- --------------------------
-- Each default is the least-claiming value of its column, so a future insert
-- that forgets to supply one produces a memory with LESS authority rather than
-- more: level 1 (closest to evidence), polarity descriptive (asserts no
-- direction), domain navigation (may inform nothing), admitted_under gated
-- (a new write is assumed to have passed the real gates, which is the honest
-- reading once they exist).

ALTER TABLE memory_artifacts ADD COLUMN level INTEGER NOT NULL DEFAULT 1;
ALTER TABLE memory_artifacts ADD COLUMN polarity TEXT NOT NULL DEFAULT 'descriptive';
ALTER TABLE memory_artifacts ADD COLUMN admissibility_domain TEXT NOT NULL DEFAULT 'navigation';
ALTER TABLE memory_artifacts ADD COLUMN admitted_under TEXT NOT NULL DEFAULT 'gated';

-- BACKFILL, and the judgement inside it.
--
-- polarity is derived from kind, using the mapping docs/memory-subsystem.md
-- §X.2 specifies and internal/transport/memory_rendering.go already implements,
-- so the schema and the renderer cannot disagree:
--
--   positive     repository-fact, reviewed-command, file-to-test-mapping,
--                execution-recipe -- prescriptive, "this works"
--   constraint   repository-convention, accepted-regression-case -- invariants;
--                violating one is a defect, not a missed optimisation
--   descriptive  executable-atom-reference (a pointer), observation-hypothesis
--                (a claim nothing yet supports)
--
-- Nothing backfills to `negative`, and that is correct: negatives are minted by
-- gate-failure capture, which does not exist yet, and a value nothing can
-- produce should not appear in the data on day one.
--
-- level is 1 for every existing row: every artifact in the store came from
-- deterministic extraction over evidence, and no projection layer has been built.
--
-- admitted_under is `pre-gates` for every EXISTING row. Those artifacts were
-- validated by the auto-promotion path that mints its own synthetic validation,
-- with no independence check and no quality gates. Grandfathering them silently
-- would blend two incomparable populations into every efficacy number;
-- demoting them all to candidate would destroy the only memory the system has
-- while LAD-002 is still open. Naming the cohort is what makes it possible to
-- retire it gradually, as the falsification watch contradicts them one by one.

UPDATE memory_artifacts SET
    level = 1,
    admitted_under = 'pre-gates',
    polarity = CASE kind
        WHEN 'repository-fact' THEN 'positive'
        WHEN 'reviewed-command' THEN 'positive'
        WHEN 'file-to-test-mapping' THEN 'positive'
        WHEN 'execution-recipe' THEN 'positive'
        WHEN 'repository-convention' THEN 'constraint'
        WHEN 'accepted-regression-case' THEN 'constraint'
        ELSE 'descriptive'
    END,
    admissibility_domain = CASE kind
        WHEN 'observation-hypothesis' THEN 'navigation'
        ELSE 'correctness'
    END;

-- The composite the ranked retrieval filter reads (docs/memory-subsystem.md
-- Appendix A.1). memory_artifacts_by_project already exists and is untouched.
CREATE INDEX memory_artifacts_by_retrieval_shape
    ON memory_artifacts(project_id, kind, level, admissibility_domain);

-- The one invariant worth a trigger rather than a Go check, because it is the
-- one a future writer is most likely to violate by accident: a negative cannot
-- climb. A counterexample compressed is a counterexample destroyed, so the
-- claim stops being checkable above L2.
--
-- Triggers rather than a CHECK because adding a CHECK needs the rebuild this
-- file exists to avoid; INSERT and UPDATE together cover both ways a row can
-- reach an illegal state.
CREATE TRIGGER memory_artifacts_negative_level_ceiling_insert
BEFORE INSERT ON memory_artifacts
WHEN NEW.polarity = 'negative' AND NEW.level > 2
BEGIN SELECT RAISE(ABORT, 'a negative memory artifact cannot exceed level 2'); END;

CREATE TRIGGER memory_artifacts_negative_level_ceiling_update
BEFORE UPDATE ON memory_artifacts
WHEN NEW.polarity = 'negative' AND NEW.level > 2
BEGIN SELECT RAISE(ABORT, 'a negative memory artifact cannot exceed level 2'); END;

-- admitted_under moves in one direction only: a pre-gates artifact may become
-- gated when it is re-admitted through the real gates, never the reverse.
-- Relabelling a gated artifact pre-gates would move it back into the cohort the
-- efficacy analysis excludes, which is a way to hide a result.
CREATE TRIGGER memory_artifacts_admitted_under_forward_only
BEFORE UPDATE OF admitted_under ON memory_artifacts
WHEN OLD.admitted_under = 'gated' AND NEW.admitted_under = 'pre-gates'
BEGIN SELECT RAISE(ABORT, 'a gated memory artifact cannot be relabelled pre-gates'); END;
