-- PIPE-139m. Persists the ladder's verified semantic checkpoint AND its
-- complete outstanding frontier so a restarted coordinator can resume
-- certification without repeating planning and synthesis.
--
-- internal/coordinator/verified_checkpoint.go already keeps a durable COPY of
-- the last known-good worktree beside the run's own worktree
-- (`<worktree>.verified`), and internal/coordinator/agent_outstanding.go
-- already computes, in memory, exactly what that verified state still owes --
-- the `outstanding` struct's gate, blocking categories, per-category debt,
-- owed cases, and the instruction the model was last shown. Neither survives
-- a coordinator restart: the checkpoint's own digest identifies which tree was
-- verified, but nothing records what was still outstanding against it, so a
-- restarted coordinator could only re-derive the frontier by re-running every
-- deterministic check (contracts, coverage, mutation, fuzz, adversarial) from
-- scratch -- exactly the repeated planning and synthesis this ticket exists to
-- avoid.
--
-- One row per run, updated as later attempts replace the checkpoint
-- (semanticFrontierRegression in agent_outstanding.go already governs when a
-- candidate may replace the checkpoint; this table persists whatever that
-- decision already produced, it does not re-decide it). requirement_revision
-- and graph identity stay fixed for a run's whole lifetime and are enforced
-- unchanged across updates at the Go layer; tree_digest and the frontier
-- fields change with every capture.
--
-- Completeness is enforced two ways so a truncated or partially-written
-- frontier can never be silently resumed: blocking_category_count must equal
-- the JSON array length of blocking_category_names_json (a CHECK SQLite
-- itself enforces), and the Go read path separately requires every named
-- category to have a debt entry in blocking_category_debt_json -- a
-- consistency the array-length CHECK cannot express and a corrupted or
-- hand-written row can violate without violating it.
CREATE TABLE semantic_checkpoint_frontiers (
    run_id TEXT PRIMARY KEY REFERENCES runs(id),
    task_id TEXT NOT NULL REFERENCES tasks(id),

    -- Binding: what this checkpoint and frontier are verified AGAINST. A
    -- resume that observes a different value for any of the four is refused
    -- rather than reused (PIPE-139m's own requirement).
    requirement_revision INTEGER NOT NULL CHECK (requirement_revision >= 1),
    graph_revision INTEGER NOT NULL CHECK (graph_revision >= 1),
    graph_hash TEXT NOT NULL CHECK (length(graph_hash) BETWEEN 1 AND 255),
    tree_digest TEXT NOT NULL CHECK (length(tree_digest) BETWEEN 1 AND 255),

    -- checkpoint_reason mirrors verified_checkpoint.go's own `reason` field:
    -- what held when this state was captured.
    checkpoint_reason TEXT NOT NULL CHECK (length(checkpoint_reason) BETWEEN 1 AND 2000),

    -- The `outstanding` struct's fields, round-tripped exactly. gate/because/
    -- summary/blocking_summary/instruction/coverage_fingerprint are allowed
    -- to be empty strings: a fully closed frontier (nothing outstanding) is a
    -- real, persistable state, not an absent row.
    gate TEXT NOT NULL,
    because TEXT NOT NULL,
    summary TEXT NOT NULL,
    blocking_summary TEXT NOT NULL,
    instruction TEXT NOT NULL,
    coverage_fingerprint TEXT NOT NULL,
    owed_cases INTEGER NOT NULL CHECK (owed_cases >= 0),

    blocking_category_count INTEGER NOT NULL CHECK (blocking_category_count >= 0),
    blocking_category_names_json TEXT NOT NULL CHECK (
        json_valid(blocking_category_names_json)
        AND json_type(blocking_category_names_json) = 'array'
        AND json_array_length(blocking_category_names_json) = blocking_category_count
    ),
    -- blocking_category_debt_json is a JSON object of category name -> owed
    -- count. Its keys are checked against blocking_category_names_json's
    -- entries by the Go read path, not by a CHECK constraint: SQLite has no
    -- built-in "these two JSON collections have the same key set" predicate.
    blocking_category_debt_json TEXT NOT NULL CHECK (
        json_valid(blocking_category_debt_json)
        AND json_type(blocking_category_debt_json) = 'object'
    ),
    presented_category_names_json TEXT NOT NULL CHECK (
        json_valid(presented_category_names_json)
        AND json_type(presented_category_names_json) = 'array'
    ),

    asked_for_cases INTEGER NOT NULL CHECK (asked_for_cases IN (0, 1)),
    asked_for_documentation INTEGER NOT NULL CHECK (asked_for_documentation IN (0, 1)),
    asked_for_coverage INTEGER NOT NULL CHECK (asked_for_coverage IN (0, 1)),
    asked_for_adversarial INTEGER NOT NULL CHECK (asked_for_adversarial IN (0, 1)),
    asked_for_mutation INTEGER NOT NULL CHECK (asked_for_mutation IN (0, 1)),
    asked_for_fuzz_target INTEGER NOT NULL CHECK (asked_for_fuzz_target IN (0, 1)),
    asked_for_fuzz_repair INTEGER NOT NULL CHECK (asked_for_fuzz_repair IN (0, 1)),
    asked_for_property INTEGER NOT NULL CHECK (asked_for_property IN (0, 1)),

    -- sequence counts how many times this run's checkpoint has been advanced
    -- (starts at 1); revision is the ordinary optimistic-concurrency guard.
    -- Both move together on every genuine advance and neither moves on an
    -- idempotent replay of the same content.
    sequence INTEGER NOT NULL CHECK (sequence >= 1),
    revision INTEGER NOT NULL CHECK (revision >= 0),

    recorded_at_unix_micros INTEGER NOT NULL CHECK (recorded_at_unix_micros >= 0),
    updated_at_unix_micros INTEGER NOT NULL CHECK (updated_at_unix_micros >= 0)
) STRICT;

CREATE INDEX semantic_checkpoint_frontiers_by_task
    ON semantic_checkpoint_frontiers(task_id);
