-- PIPE-139ct. Persist and replay every planning profile, phase artifact,
-- graph edge, obligation frontier entry, obligation disposition, and
-- expansion decision as ONE append-only, content-addressed ledger.
--
-- WHY THIS TABLE EXISTS ALONGSIDE planning_frontier_revisions. That table
-- (migration 000049 lineage, owned by the live planning-graph session) is a
-- SNAPSHOT store: one row per revision holding the whole redacted graph
-- JSON. Loading a revision means trusting that one blob. This table is the
-- complementary EVENT-SOURCED form: one row per individual mutation record,
-- in the exact order it was produced, so a caller can reconstruct the same
-- frontier by replaying records instead of trusting a snapshot -- and so a
-- reader can prove replay is deterministic even when two records were
-- recorded in the same microsecond (sequence_no is the tie-break; see
-- internal/planning/replay.go's ReplayFrontier, which sorts by
-- (recorded_at_unix_micros, sequence_no) and never by insertion order).
--
-- record_kind is closed and never guessed: a row's kind is exactly one of
-- the six typed record kinds internal/planning.Graph's own fields cover
-- (planning-profile, phase-artifact, graph-edge, obligation-frontier,
-- obligation-disposition, expansion-decision). "Phase route", "exact
-- redacted prompt/schema/reply", and "hostile-review disposition" -- the
-- other three things PIPE-139ct's ticket text names -- already have their
-- own durable, non-duplicated homes: phase route selection lives in
-- planning_phase_turns.route_basis_redacted (excluded, owned by the live
-- planning-graph session), the exact redacted prompt/schema/reply triple
-- lives in prompt_audit_boundaries (migration 000095, PIPE-139cl/cm), and
-- the hostile-review disposition lives in
-- prompt_audit_boundary_review_findings.outcome (same migration) and in the
-- excluded session's planning_phase_reviews. This table does not re-persist
-- any of those; it is the missing piece, not a fourth copy.
--
-- IMMUTABLE. A planning record is an observation about what a run's
-- frontier actually contained at the moment it was produced. Correcting it
-- means recording a NEW record (a later disposition, a superseding
-- obligation), never rewriting this one -- exactly the append-only shape
-- every other evidence table in this schema uses.
CREATE TABLE planning_frontier_records (
    project_id TEXT NOT NULL REFERENCES projects(id),
    task_id TEXT NOT NULL REFERENCES tasks(id),
    run_id TEXT NOT NULL REFERENCES runs(id),
    graph_id TEXT NOT NULL CHECK (length(graph_id) BETWEEN 1 AND 255),
    sequence_no INTEGER NOT NULL CHECK (sequence_no >= 1),
    record_kind TEXT NOT NULL CHECK (record_kind IN (
        'planning-profile', 'phase-artifact', 'graph-edge',
        'obligation-frontier', 'obligation-disposition', 'expansion-decision'
    )),
    payload_json TEXT NOT NULL CHECK (
        json_valid(payload_json) AND length(CAST(payload_json AS BLOB)) <= 65536
    ),
    payload_sha256 TEXT NOT NULL CHECK (
        length(payload_sha256) = 64 AND payload_sha256 NOT GLOB '*[^0-9a-f]*'
    ),
    recorded_at_unix_micros INTEGER NOT NULL CHECK (recorded_at_unix_micros >= 0),
    PRIMARY KEY (graph_id, sequence_no)
) STRICT, WITHOUT ROWID;

-- The replay read path: every record for one graph, oldest first, with
-- sequence_no as the deterministic tie-break for equal timestamps.
CREATE INDEX planning_frontier_records_by_graph_order
    ON planning_frontier_records (graph_id, recorded_at_unix_micros, sequence_no);

CREATE INDEX planning_frontier_records_by_run
    ON planning_frontier_records (run_id, graph_id);

-- Content-addressed dedup: a retried write of the exact same record for the
-- same graph and kind is recognized as the same fact, not a second one.
CREATE UNIQUE INDEX planning_frontier_records_content_addressed
    ON planning_frontier_records (graph_id, record_kind, payload_sha256);

CREATE TRIGGER planning_frontier_records_immutable_update
BEFORE UPDATE ON planning_frontier_records
BEGIN SELECT RAISE(ABORT, 'planning frontier records are immutable'); END;

CREATE TRIGGER planning_frontier_records_immutable_delete
BEFORE DELETE ON planning_frontier_records
BEGIN SELECT RAISE(ABORT, 'planning frontier records are immutable'); END;
