-- MEM-036: make the reuse-regret distribution readable across runs.
--
-- classifyReuseRegret (internal/coordinator/agent_stage_recall.go) already
-- classifies every produced declaration that was WRITTEN rather than reused:
--
--   recall-miss   the atom registry held a matching contract hash and recall's
--                 own artifact-based search did not find it. The SEARCH SURFACE
--                 is the defect.
--   registry-gap  the registry did not hold it at all. CAPTURE is the defect.
--
-- That distinction is the direct empirical answer to LAD-002 -- "no run has
-- ever recalled an atom another run wrote" -- and it decides which fix is real.
-- Until now it was written only into a per-run stage-evidence JSON blob, so the
-- distribution across runs could not be read at all, and the two fixes it
-- chooses between are very different pieces of work.
--
-- One row per (run, declaration). Immutable, like every other evidence record
-- here: a regret is an observation about a run that already happened.
--
-- No UNIQUE beyond the primary key: a declaration name is unique within a run
-- by construction (classifyReuseRegret is keyed by it), and the primary key
-- says so.

CREATE TABLE memory_reuse_regrets (
    project_id TEXT NOT NULL REFERENCES projects(id),
    task_id TEXT NOT NULL REFERENCES tasks(id),
    run_id TEXT NOT NULL REFERENCES runs(id),
    declaration_name TEXT NOT NULL CHECK (length(declaration_name) BETWEEN 1 AND 512),
    classification TEXT NOT NULL CHECK (classification IN ('recall-miss', 'registry-gap')),
    recorded_at_unix_micros INTEGER NOT NULL CHECK (recorded_at_unix_micros >= 0),
    PRIMARY KEY (run_id, declaration_name)
) STRICT, WITHOUT ROWID;

CREATE INDEX memory_reuse_regrets_by_project
    ON memory_reuse_regrets(project_id, classification);

CREATE TRIGGER memory_reuse_regrets_immutable_update
BEFORE UPDATE ON memory_reuse_regrets
BEGIN SELECT RAISE(ABORT, 'memory reuse regrets are immutable'); END;
CREATE TRIGGER memory_reuse_regrets_immutable_delete
BEFORE DELETE ON memory_reuse_regrets
BEGIN SELECT RAISE(ABORT, 'memory reuse regrets are immutable'); END;
