CREATE TABLE planning_graphs (
    id TEXT PRIMARY KEY CHECK (length(id) BETWEEN 1 AND 255),
    task_id TEXT NOT NULL REFERENCES tasks(id),
    run_id TEXT NOT NULL REFERENCES runs(id),
    schema_version INTEGER NOT NULL CHECK (schema_version >= 1),
    repository_revision TEXT NOT NULL CHECK (
        length(repository_revision) BETWEEN 1 AND 255
    ),
    requirement_revision INTEGER NOT NULL CHECK (requirement_revision >= 1),
    max_phase_nodes INTEGER NOT NULL CHECK (max_phase_nodes BETWEEN 1 AND 256),
    current_revision INTEGER NOT NULL DEFAULT 0 CHECK (current_revision >= 0),
    state TEXT NOT NULL DEFAULT 'planning' CHECK (
        state IN ('planning', 'awaiting-final-review', 'compiled', 'blocked')
    ),
    created_at_unix_micros INTEGER NOT NULL CHECK (created_at_unix_micros >= 0),
    updated_at_unix_micros INTEGER NOT NULL CHECK (updated_at_unix_micros >= 0)
) STRICT;

CREATE TABLE planning_frontier_revisions (
    graph_id TEXT NOT NULL REFERENCES planning_graphs(id),
    revision INTEGER NOT NULL CHECK (revision >= 1),
    predecessor_revision INTEGER NOT NULL CHECK (
        predecessor_revision >= 0 AND predecessor_revision < revision
    ),
    graph_sha256 TEXT NOT NULL CHECK (
        length(graph_sha256) = 64 AND graph_sha256 NOT GLOB '*[^0-9a-f]*'
    ),
    graph_redacted_json TEXT NOT NULL CHECK (
        json_valid(graph_redacted_json)
        AND length(CAST(graph_redacted_json AS BLOB)) <= 1048576
    ),
    compiled_plan_sha256 TEXT CHECK (
        compiled_plan_sha256 IS NULL OR (
            length(compiled_plan_sha256) = 64
            AND compiled_plan_sha256 NOT GLOB '*[^0-9a-f]*'
        )
    ),
    compiled_plan_redacted_json TEXT CHECK (
        compiled_plan_redacted_json IS NULL OR (
            json_valid(compiled_plan_redacted_json)
            AND length(CAST(compiled_plan_redacted_json AS BLOB)) <= 1048576
        )
    ),
    compile_policy_id TEXT CHECK (
        compile_policy_id IS NULL OR length(compile_policy_id) BETWEEN 1 AND 255
    ),
    compile_policy_sha256 TEXT CHECK (
        compile_policy_sha256 IS NULL OR (
            length(compile_policy_sha256) = 64
            AND compile_policy_sha256 NOT GLOB '*[^0-9a-f]*'
        )
    ),
    created_at_unix_micros INTEGER NOT NULL CHECK (created_at_unix_micros >= 0),
    PRIMARY KEY (graph_id, revision)
) STRICT;

CREATE TABLE planning_phase_turns (
    id TEXT PRIMARY KEY CHECK (length(id) BETWEEN 1 AND 255),
    graph_id TEXT NOT NULL REFERENCES planning_graphs(id),
    predecessor_revision INTEGER NOT NULL CHECK (predecessor_revision >= 0),
    phase TEXT NOT NULL CHECK (phase IN (
        'depth', 'intent', 'interface', 'semantics', 'architecture',
        'behavior', 'verification', 'execution'
    )),
    subject TEXT NOT NULL CHECK (length(subject) BETWEEN 1 AND 1024),
    state TEXT NOT NULL CHECK (
        state IN ('dispatched', 'responded', 'accepted', 'rejected')
    ),
    dispatch_key TEXT NOT NULL CHECK (length(dispatch_key) BETWEEN 1 AND 255),
    repair_review_id TEXT CHECK (
        repair_review_id IS NULL OR length(repair_review_id) BETWEEN 1 AND 255
    ),
    model_identifier TEXT NOT NULL CHECK (length(model_identifier) BETWEEN 1 AND 255),
    producer_provider TEXT NOT NULL CHECK (length(producer_provider) BETWEEN 1 AND 255),
    producer_lineage TEXT NOT NULL CHECK (length(producer_lineage) BETWEEN 1 AND 255),
    producer_rank INTEGER NOT NULL CHECK (producer_rank BETWEEN 1 AND 255),
    model_effort TEXT NOT NULL CHECK (length(model_effort) BETWEEN 1 AND 64),
    route_basis_redacted TEXT NOT NULL CHECK (length(route_basis_redacted) BETWEEN 1 AND 4096),
    provider_prompt_sha256 TEXT NOT NULL CHECK (
        length(provider_prompt_sha256) = 64
        AND provider_prompt_sha256 NOT GLOB '*[^0-9a-f]*'
    ),
    provider_prompt_redacted TEXT NOT NULL CHECK (
        length(CAST(provider_prompt_redacted AS BLOB)) BETWEEN 1 AND 262144
    ),
    replay_prompt_sha256 TEXT NOT NULL CHECK (
        length(replay_prompt_sha256) = 64
        AND replay_prompt_sha256 NOT GLOB '*[^0-9a-f]*'
    ),
    replay_prompt_redacted TEXT NOT NULL CHECK (
        length(CAST(replay_prompt_redacted AS BLOB)) BETWEEN 1 AND 262144
    ),
    schema_sha256 TEXT NOT NULL CHECK (
        length(schema_sha256) = 64 AND schema_sha256 NOT GLOB '*[^0-9a-f]*'
    ),
    schema_redacted_json TEXT NOT NULL CHECK (
        json_valid(schema_redacted_json)
        AND length(CAST(schema_redacted_json AS BLOB)) BETWEEN 2 AND 262144
    ),
    reply_sha256 TEXT CHECK (
        reply_sha256 IS NULL OR (
            length(reply_sha256) = 64 AND reply_sha256 NOT GLOB '*[^0-9a-f]*'
        )
    ),
    reply_redacted TEXT CHECK (
        reply_redacted IS NULL OR
        length(CAST(reply_redacted AS BLOB)) BETWEEN 1 AND 262144
    ),
    event_sha256 TEXT CHECK (
        event_sha256 IS NULL OR (
            length(event_sha256) = 64 AND event_sha256 NOT GLOB '*[^0-9a-f]*'
        )
    ),
    event_redacted TEXT CHECK (
        event_redacted IS NULL OR
        length(CAST(event_redacted AS BLOB)) BETWEEN 1 AND 262144
    ),
    usage_redacted_json TEXT CHECK (
        usage_redacted_json IS NULL OR json_valid(usage_redacted_json)
    ),
    decode_result TEXT CHECK (
        decode_result IS NULL OR decode_result IN ('accepted', 'rejected')
    ),
    semantic_result TEXT CHECK (
        semantic_result IS NULL OR semantic_result IN ('accepted', 'rejected')
    ),
    accepted_revision INTEGER CHECK (accepted_revision IS NULL OR accepted_revision >= 1),
    rejection_redacted TEXT CHECK (
        rejection_redacted IS NULL OR length(rejection_redacted) BETWEEN 1 AND 8192
    ),
    created_at_unix_micros INTEGER NOT NULL CHECK (created_at_unix_micros >= 0),
    updated_at_unix_micros INTEGER NOT NULL CHECK (updated_at_unix_micros >= 0),
    UNIQUE (graph_id, dispatch_key)
) STRICT;

CREATE UNIQUE INDEX planning_phase_turn_single_repair
    ON planning_phase_turns(repair_review_id)
    WHERE repair_review_id IS NOT NULL;

CREATE UNIQUE INDEX planning_phase_turn_single_live_frontier
    ON planning_phase_turns(graph_id, predecessor_revision, phase)
    WHERE state IN ('dispatched', 'responded');

CREATE TABLE planning_phase_reviews (
    id TEXT PRIMARY KEY CHECK (length(id) BETWEEN 1 AND 255),
    graph_id TEXT NOT NULL REFERENCES planning_graphs(id),
    frontier_revision INTEGER NOT NULL CHECK (frontier_revision >= 1),
    phase_turn_id TEXT NOT NULL REFERENCES planning_phase_turns(id),
    reviewer_identifier TEXT NOT NULL CHECK (
        length(reviewer_identifier) BETWEEN 1 AND 255
    ),
    reviewer_provider TEXT NOT NULL CHECK (length(reviewer_provider) BETWEEN 1 AND 255),
    reviewer_lineage TEXT NOT NULL CHECK (length(reviewer_lineage) BETWEEN 1 AND 255),
    reviewer_rank INTEGER NOT NULL CHECK (reviewer_rank BETWEEN 1 AND 255),
    status TEXT NOT NULL CHECK (status IN ('cleared', 'blocked')),
    report_sha256 TEXT NOT NULL CHECK (
        length(report_sha256) = 64 AND report_sha256 NOT GLOB '*[^0-9a-f]*'
    ),
    report_redacted TEXT NOT NULL CHECK (
        length(CAST(report_redacted AS BLOB)) BETWEEN 1 AND 262144
    ),
    created_at_unix_micros INTEGER NOT NULL CHECK (created_at_unix_micros >= 0),
    UNIQUE (graph_id, frontier_revision),
    UNIQUE (phase_turn_id)
) STRICT;

CREATE TABLE planning_hostile_reviews (
    id TEXT PRIMARY KEY CHECK (length(id) BETWEEN 1 AND 255),
    graph_id TEXT NOT NULL REFERENCES planning_graphs(id),
    frontier_revision INTEGER NOT NULL CHECK (frontier_revision >= 1),
    phase_turn_id TEXT NOT NULL REFERENCES planning_phase_turns(id),
    phase_review_id TEXT NOT NULL REFERENCES planning_phase_reviews(id),
    finding_id TEXT NOT NULL CHECK (length(finding_id) BETWEEN 1 AND 255),
    severity TEXT NOT NULL CHECK (severity IN ('blocker', 'high', 'medium', 'low')),
    artifact_span_redacted TEXT NOT NULL CHECK (length(artifact_span_redacted) BETWEEN 1 AND 8192),
    invariant_redacted TEXT NOT NULL CHECK (length(invariant_redacted) BETWEEN 1 AND 8192),
    counterexample_redacted TEXT NOT NULL CHECK (length(counterexample_redacted) BETWEEN 1 AND 8192),
    regression_redacted TEXT NOT NULL CHECK (length(regression_redacted) BETWEEN 1 AND 8192),
    disposition TEXT NOT NULL CHECK (
        disposition IN ('confirmed', 'duplicate', 'unsupported', 'accepted-limitation')
    ),
    blocks_successors INTEGER NOT NULL CHECK (blocks_successors IN (0, 1)),
    created_at_unix_micros INTEGER NOT NULL CHECK (created_at_unix_micros >= 0),
    UNIQUE (graph_id, frontier_revision, finding_id)
) STRICT;

CREATE TABLE planning_hostile_review_resolutions (
    review_id TEXT PRIMARY KEY REFERENCES planning_hostile_reviews(id),
    resolver_turn_id TEXT NOT NULL REFERENCES planning_phase_turns(id),
    resolved_frontier_revision INTEGER NOT NULL CHECK (
        resolved_frontier_revision >= 1
    ),
    evidence_redacted TEXT NOT NULL CHECK (
        length(evidence_redacted) BETWEEN 1 AND 8192
    ),
    created_at_unix_micros INTEGER NOT NULL CHECK (
        created_at_unix_micros >= 0
    )
) STRICT;

CREATE TRIGGER planning_hostile_review_resolution_immutable_update
BEFORE UPDATE ON planning_hostile_review_resolutions
BEGIN
    SELECT RAISE(ABORT, 'planning hostile review resolutions are immutable');
END;

CREATE TRIGGER planning_hostile_review_resolution_immutable_delete
BEFORE DELETE ON planning_hostile_review_resolutions
BEGIN
    SELECT RAISE(ABORT, 'planning hostile review resolutions are immutable');
END;

CREATE TRIGGER planning_graph_task_run_consistency
BEFORE INSERT ON planning_graphs
WHEN NOT EXISTS (
    SELECT 1 FROM runs WHERE runs.id = NEW.run_id AND runs.task_id = NEW.task_id
)
BEGIN
    SELECT RAISE(ABORT, 'planning graph task/run binding is inconsistent');
END;

CREATE TRIGGER planning_frontier_immutable_update
BEFORE UPDATE ON planning_frontier_revisions
BEGIN
    SELECT RAISE(ABORT, 'planning frontier revisions are immutable');
END;

CREATE TRIGGER planning_frontier_immutable_delete
BEFORE DELETE ON planning_frontier_revisions
BEGIN
    SELECT RAISE(ABORT, 'planning frontier revisions are immutable');
END;

CREATE TRIGGER planning_hostile_review_immutable_update
BEFORE UPDATE ON planning_hostile_reviews
BEGIN
    SELECT RAISE(ABORT, 'planning hostile reviews are immutable');
END;

CREATE TRIGGER planning_phase_review_immutable_update
BEFORE UPDATE ON planning_phase_reviews
BEGIN
    SELECT RAISE(ABORT, 'planning phase reviews are immutable');
END;

CREATE TRIGGER planning_phase_review_immutable_delete
BEFORE DELETE ON planning_phase_reviews
BEGIN
    SELECT RAISE(ABORT, 'planning phase reviews are immutable');
END;

CREATE TRIGGER planning_hostile_review_immutable_delete
BEFORE DELETE ON planning_hostile_reviews
BEGIN
    SELECT RAISE(ABORT, 'planning hostile reviews are immutable');
END;
