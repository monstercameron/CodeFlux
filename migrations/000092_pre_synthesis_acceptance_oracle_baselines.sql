-- R36-SPINE-008. Persists PIPE-119/PIPE-120's base-side acceptance-oracle
-- evidence exactly once, before synthesis begins, so a later recovery reads
-- it back rather than re-deriving it.
--
-- internal/coordinator/pipe136_base_revision_suite.go (PIPE-136) already
-- knows how to CAPTURE this value -- CaptureBaseRevisionSuiteResult shells
-- out to git and `go build`/`go test` and returns a
-- pipeline.PreChangeSuiteResult -- but nothing durably records it. Before
-- this table, the only way to answer "what did the pre-change suite look
-- like" after a crash was to re-run capture against the CURRENT worktree
-- (BaseRevisionResultStillBoundTo), which is exactly backwards for recovery:
-- the worktree may have moved since the crash, a compiled plan only
-- describes intent, and neither is evidence of what was true before
-- synthesis started. This table is that evidence, written once.
--
-- tree_digest is pipeline.PreChangeSuiteResult.Revision: "the exact commit
-- this result was observed at" in that type's own words, so it is not
-- duplicated under a second name here -- it IS the tree digest. The suite's
-- own internal-consistency rule (a build-failed result cannot also carry
-- named failing tests) is enforced at the Go layer by
-- PreChangeSuiteResult.Validate before this table is ever written; failing_
-- tests_json is a JSON array of "package.Test" strings, '[]' when none.
--
-- A LEAF table: nothing references it by foreign key.
CREATE TABLE pre_synthesis_acceptance_oracle_baselines (
    run_id TEXT PRIMARY KEY REFERENCES runs(id),
    task_id TEXT NOT NULL REFERENCES tasks(id),
    requirement_revision INTEGER NOT NULL CHECK (requirement_revision >= 1),
    tree_digest TEXT NOT NULL CHECK (length(tree_digest) BETWEEN 1 AND 255),
    build_failed INTEGER NOT NULL CHECK (build_failed IN (0, 1)),
    failing_tests_json TEXT NOT NULL CHECK (length(failing_tests_json) >= 2),
    recorded_at_unix_micros INTEGER NOT NULL CHECK (recorded_at_unix_micros >= 0)
) STRICT, WITHOUT ROWID;

CREATE INDEX pre_synthesis_acceptance_oracle_baselines_by_task
    ON pre_synthesis_acceptance_oracle_baselines(task_id);

-- Written exactly once per run: the whole point is that recovery reuses the
-- pre-synthesis observation rather than a later attempt overwriting it with
-- something re-derived from a worktree synthesis has since mutated.
CREATE TRIGGER pre_synthesis_acceptance_oracle_baselines_immutable
BEFORE UPDATE ON pre_synthesis_acceptance_oracle_baselines
BEGIN SELECT RAISE(ABORT, 'a pre-synthesis acceptance-oracle baseline is immutable once recorded'); END;

CREATE TRIGGER pre_synthesis_acceptance_oracle_baselines_reject_delete
BEFORE DELETE ON pre_synthesis_acceptance_oracle_baselines
BEGIN SELECT RAISE(ABORT, 'a pre-synthesis acceptance-oracle baseline is never deleted'); END;
