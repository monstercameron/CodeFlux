-- A canonical repair promotion may replace an already-accepted execution
-- frontier after its ordinary phase-acceptance transaction. The semantic
-- frontier remains immutable; its deterministic compiled projection is an
-- independently immutable, one-per-frontier artifact.
CREATE TABLE planning_frontier_compilations (
    graph_id TEXT NOT NULL,
    frontier_revision INTEGER NOT NULL CHECK (frontier_revision >= 1),
    compiled_plan_sha256 TEXT NOT NULL CHECK (
        length(compiled_plan_sha256) = 64
        AND compiled_plan_sha256 NOT GLOB '*[^0-9a-f]*'
    ),
    compiled_plan_redacted_json TEXT NOT NULL CHECK (
        json_valid(compiled_plan_redacted_json)
        AND length(CAST(compiled_plan_redacted_json AS BLOB)) <= 1048576
    ),
    compile_policy_id TEXT NOT NULL CHECK (length(compile_policy_id) BETWEEN 1 AND 255),
    compile_policy_sha256 TEXT NOT NULL CHECK (
        length(compile_policy_sha256) = 64
        AND compile_policy_sha256 NOT GLOB '*[^0-9a-f]*'
    ),
    created_at_unix_micros INTEGER NOT NULL CHECK (created_at_unix_micros >= 0),
    PRIMARY KEY (graph_id, frontier_revision),
    FOREIGN KEY (graph_id, frontier_revision)
        REFERENCES planning_frontier_revisions(graph_id, revision)
) STRICT;

CREATE TRIGGER planning_frontier_compilations_immutable_update
BEFORE UPDATE ON planning_frontier_compilations
BEGIN
    SELECT RAISE(ABORT, 'planning frontier compilations are immutable');
END;

CREATE TRIGGER planning_frontier_compilations_immutable_delete
BEFORE DELETE ON planning_frontier_compilations
BEGIN
    SELECT RAISE(ABORT, 'planning frontier compilations are immutable');
END;
