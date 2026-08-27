-- PIPE-148z follow-up (2026-08-27): a routine-risk plan requires no operator
-- approval by design -- agent_plan_repository derives approval_required from
-- the risk level (migrations/000014, risk_level = 'routine' pairs with
-- approval_required = 0) -- yet final_evidence_reports demanded a
-- plan_approval_id on every row. The consequence was measured on the mounted
-- drive: every fast-path routine run said "The final evidence report was not
-- sealed for this run: plan_approval_id is not available" and reached review
-- with no report, which then breaks the acceptance path that reads the
-- sealed report back (AUDIT-009f2/f3). The report now records the
-- requirement itself: plan_approval_required states whether the accepted
-- plan revision demanded approval, plan_approval_id becomes nullable, and a
-- pair of rules keep it honest -- an id may be absent only when no approval
-- was required, and the recorded requirement must agree with the accepted
-- plan revision's own approval_required. The authority a routine plan
-- proceeded under is the risk classification the report already carries.
--
-- Rebuilt (CREATE + copy + drop + rename) because SQLite cannot drop NOT
-- NULL in place. Unlike migrations/000035's rebuild, the children here
-- (final_evidence_report_* and the acceptance tables) may hold rows in any
-- database that ever sealed a report, so the rebuild runs under
-- defer_foreign_keys: the checks move to commit, by which point the renamed
-- replacement holds the same ids. The four triggers on OTHER tables whose
-- bodies name final_evidence_reports are dropped before the rename and
-- recreated verbatim after it, because ALTER TABLE RENAME re-parses every
-- trigger body left in the schema (the 000035 lesson).

PRAGMA defer_foreign_keys = ON;

CREATE TABLE final_evidence_reports_v107 (
    id TEXT PRIMARY KEY CHECK (length(id) = 64 AND id NOT GLOB '*[^0-9a-f]*'),
    schema_version INTEGER NOT NULL CHECK (schema_version = 1),
    task_id TEXT NOT NULL REFERENCES tasks(id),
    requirement_revision INTEGER NOT NULL CHECK (requirement_revision >= 1),
    accepted_plan_revision INTEGER NOT NULL CHECK (accepted_plan_revision >= 1),
    plan_approval_required INTEGER NOT NULL CHECK (plan_approval_required IN (0, 1)),
    plan_approval_id TEXT REFERENCES approvals(id),
    base_revision TEXT NOT NULL CHECK (
        length(base_revision) IN (40, 64) AND base_revision NOT GLOB '*[^0-9a-f]*'
    ),
    diff_identity TEXT NOT NULL CHECK (
        length(diff_identity) = 64 AND diff_identity NOT GLOB '*[^0-9a-f]*'
    ),
    risk_classification_revision INTEGER NOT NULL CHECK (risk_classification_revision >= 1),
    risk_level TEXT NOT NULL CHECK (risk_level IN ('routine', 'elevated', 'protected')),
    risk_explanation TEXT NOT NULL CHECK (length(risk_explanation) BETWEEN 1 AND 8192),
    graph_revision_id TEXT NOT NULL REFERENCES graph_revisions(id),
    forecast_duration_known INTEGER NOT NULL CHECK (forecast_duration_known IN (0, 1)),
    forecast_p50_nanos INTEGER,
    forecast_p90_nanos INTEGER,
    forecast_duration_unknown_reason TEXT,
    forecast_tokens_known INTEGER NOT NULL CHECK (forecast_tokens_known IN (0, 1)),
    forecast_tokens_p50 INTEGER,
    forecast_tokens_p90 INTEGER,
    forecast_tokens_unknown_reason TEXT,
    forecast_cost_known INTEGER NOT NULL CHECK (forecast_cost_known IN (0, 1)),
    forecast_cost_p50_minor INTEGER,
    forecast_cost_p90_minor INTEGER,
    forecast_currency TEXT,
    forecast_cost_unknown_reason TEXT,
    actual_duration_known INTEGER NOT NULL CHECK (actual_duration_known IN (0, 1)),
    actual_duration_nanos INTEGER,
    actual_duration_unknown_reason TEXT,
    actual_tokens_known INTEGER NOT NULL CHECK (actual_tokens_known IN (0, 1)),
    actual_input_tokens INTEGER,
    actual_cached_input_tokens INTEGER,
    actual_cache_write_tokens INTEGER,
    actual_output_tokens INTEGER,
    actual_reasoning_tokens INTEGER,
    actual_tokens_unknown_reason TEXT,
    actual_cost_known INTEGER NOT NULL CHECK (actual_cost_known IN (0, 1)),
    actual_cost_minor INTEGER,
    actual_currency TEXT,
    actual_cost_unknown_reason TEXT,
    idempotency_key TEXT NOT NULL CHECK (length(idempotency_key) BETWEEN 1 AND 255),
    created_at_unix_micros INTEGER NOT NULL CHECK (created_at_unix_micros >= 0),
    UNIQUE (task_id, idempotency_key),
    FOREIGN KEY (task_id, requirement_revision)
        REFERENCES task_requirement_revisions(task_id, revision),
    FOREIGN KEY (task_id, accepted_plan_revision)
        REFERENCES agent_plan_revisions(task_id, revision),
    FOREIGN KEY (task_id, risk_classification_revision)
        REFERENCES task_risk_classifications(task_id, revision),
    CHECK (plan_approval_id IS NOT NULL OR plan_approval_required = 0),
    CHECK ((forecast_duration_known = 0 AND forecast_p50_nanos IS NULL AND forecast_p90_nanos IS NULL
            AND forecast_duration_unknown_reason IS NOT NULL AND length(forecast_duration_unknown_reason) BETWEEN 1 AND 8192)
        OR (forecast_duration_known = 1 AND forecast_p50_nanos >= 0 AND forecast_p90_nanos >= forecast_p50_nanos
            AND forecast_duration_unknown_reason IS NULL)),
    CHECK ((forecast_tokens_known = 0 AND forecast_tokens_p50 IS NULL AND forecast_tokens_p90 IS NULL
            AND forecast_tokens_unknown_reason IS NOT NULL AND length(forecast_tokens_unknown_reason) BETWEEN 1 AND 8192)
        OR (forecast_tokens_known = 1 AND forecast_tokens_p50 >= 0 AND forecast_tokens_p90 >= forecast_tokens_p50
            AND forecast_tokens_unknown_reason IS NULL)),
    CHECK ((forecast_cost_known = 0 AND forecast_cost_p50_minor IS NULL AND forecast_cost_p90_minor IS NULL AND forecast_currency IS NULL
            AND forecast_cost_unknown_reason IS NOT NULL AND length(forecast_cost_unknown_reason) BETWEEN 1 AND 8192)
        OR (forecast_cost_known = 1 AND forecast_cost_p50_minor >= 0 AND forecast_cost_p90_minor >= forecast_cost_p50_minor
            AND length(forecast_currency) = 3 AND forecast_currency GLOB '[A-Z][A-Z][A-Z]'
            AND forecast_cost_unknown_reason IS NULL)),
    CHECK ((actual_duration_known = 0 AND actual_duration_nanos IS NULL
            AND actual_duration_unknown_reason IS NOT NULL AND length(actual_duration_unknown_reason) BETWEEN 1 AND 8192)
        OR (actual_duration_known = 1 AND actual_duration_nanos >= 0 AND actual_duration_unknown_reason IS NULL)),
    CHECK ((actual_tokens_known = 0 AND actual_input_tokens IS NULL AND actual_cached_input_tokens IS NULL
            AND actual_cache_write_tokens IS NULL AND actual_output_tokens IS NULL AND actual_reasoning_tokens IS NULL
            AND actual_tokens_unknown_reason IS NOT NULL AND length(actual_tokens_unknown_reason) BETWEEN 1 AND 8192)
        OR (actual_tokens_known = 1 AND actual_input_tokens >= 0 AND actual_cached_input_tokens >= 0
            AND actual_cache_write_tokens >= 0 AND actual_output_tokens >= 0 AND actual_reasoning_tokens >= 0
            AND actual_tokens_unknown_reason IS NULL)),
    CHECK ((actual_cost_known = 0 AND actual_cost_minor IS NULL AND actual_currency IS NULL
            AND actual_cost_unknown_reason IS NOT NULL AND length(actual_cost_unknown_reason) BETWEEN 1 AND 8192)
        OR (actual_cost_known = 1 AND actual_cost_minor >= 0
            AND length(actual_currency) = 3 AND actual_currency GLOB '[A-Z][A-Z][A-Z]'
            AND actual_cost_unknown_reason IS NULL))
) STRICT;

-- Every existing sealed report was written under the old rule, so each one
-- factually required and carried an approval.
INSERT INTO final_evidence_reports_v107 (
    id, schema_version, task_id, requirement_revision, accepted_plan_revision,
    plan_approval_required, plan_approval_id, base_revision, diff_identity,
    risk_classification_revision, risk_level, risk_explanation, graph_revision_id,
    forecast_duration_known, forecast_p50_nanos, forecast_p90_nanos, forecast_duration_unknown_reason,
    forecast_tokens_known, forecast_tokens_p50, forecast_tokens_p90, forecast_tokens_unknown_reason,
    forecast_cost_known, forecast_cost_p50_minor, forecast_cost_p90_minor, forecast_currency, forecast_cost_unknown_reason,
    actual_duration_known, actual_duration_nanos, actual_duration_unknown_reason,
    actual_tokens_known, actual_input_tokens, actual_cached_input_tokens, actual_cache_write_tokens,
    actual_output_tokens, actual_reasoning_tokens, actual_tokens_unknown_reason,
    actual_cost_known, actual_cost_minor, actual_currency, actual_cost_unknown_reason,
    idempotency_key, created_at_unix_micros
)
SELECT
    id, schema_version, task_id, requirement_revision, accepted_plan_revision,
    1, plan_approval_id, base_revision, diff_identity,
    risk_classification_revision, risk_level, risk_explanation, graph_revision_id,
    forecast_duration_known, forecast_p50_nanos, forecast_p90_nanos, forecast_duration_unknown_reason,
    forecast_tokens_known, forecast_tokens_p50, forecast_tokens_p90, forecast_tokens_unknown_reason,
    forecast_cost_known, forecast_cost_p50_minor, forecast_cost_p90_minor, forecast_currency, forecast_cost_unknown_reason,
    actual_duration_known, actual_duration_nanos, actual_duration_unknown_reason,
    actual_tokens_known, actual_input_tokens, actual_cached_input_tokens, actual_cache_write_tokens,
    actual_output_tokens, actual_reasoning_tokens, actual_tokens_unknown_reason,
    actual_cost_known, actual_cost_minor, actual_currency, actual_cost_unknown_reason,
    idempotency_key, created_at_unix_micros
FROM final_evidence_reports;

-- The four triggers on OTHER tables whose bodies name final_evidence_reports:
-- dropped so the rename's schema re-parse has nothing mid-rename to trip on,
-- recreated verbatim below.
DROP TRIGGER final_evidence_report_approvals_snapshot;
DROP TRIGGER final_evidence_report_claim_evidence_task_scope;
DROP TRIGGER final_evidence_report_claim_graph_scope;
DROP TRIGGER acceptance_reviews_report_binding;

DROP TABLE final_evidence_reports;
ALTER TABLE final_evidence_reports_v107 RENAME TO final_evidence_reports;

CREATE INDEX final_evidence_reports_by_task
    ON final_evidence_reports(task_id, created_at_unix_micros DESC);

-- The plan-approval binding rule now applies exactly when an approval is
-- cited; the requirement rule below is what refuses a report that OMITS one
-- it owed.
CREATE TRIGGER final_evidence_reports_plan_approval
BEFORE INSERT ON final_evidence_reports
WHEN NEW.plan_approval_id IS NOT NULL AND NOT EXISTS (
    SELECT 1 FROM agent_plan_approval_bindings
    WHERE task_id = NEW.task_id AND plan_revision = NEW.accepted_plan_revision
      AND approval_id = NEW.plan_approval_id
)
BEGIN SELECT RAISE(ABORT, 'final evidence report plan approval is inconsistent'); END;

-- The recorded requirement must agree with the accepted plan revision's own
-- approval_required: a report may neither invent an exemption for a plan
-- that demanded approval nor claim a demand the plan never made. Agreement
-- only: the plan revision's EXISTENCE is the foreign key's and the binding
-- trigger's job, and this rule stays silent about a row those already refuse.
CREATE TRIGGER final_evidence_reports_approval_requirement
BEFORE INSERT ON final_evidence_reports
WHEN EXISTS (
    SELECT 1 FROM agent_plan_revisions
    WHERE task_id = NEW.task_id AND revision = NEW.accepted_plan_revision
      AND approval_required <> NEW.plan_approval_required
)
BEGIN SELECT RAISE(ABORT, 'final evidence report approval requirement contradicts the accepted plan revision'); END;

CREATE TRIGGER final_evidence_reports_graph_scope
BEFORE INSERT ON final_evidence_reports
WHEN NOT EXISTS (
    SELECT 1 FROM graph_task_bindings AS binding
    JOIN graph_revisions AS revision ON revision.graph_id = binding.graph_id
    JOIN graph_revision_seals AS seal ON seal.graph_revision_id = revision.id
    WHERE binding.task_id = NEW.task_id AND revision.id = NEW.graph_revision_id
)
BEGIN SELECT RAISE(ABORT, 'final evidence report graph revision is not a sealed task graph'); END;

CREATE TRIGGER final_evidence_reports_risk_snapshot
BEFORE INSERT ON final_evidence_reports
WHEN NOT EXISTS (
    SELECT 1 FROM task_risk_classifications
    WHERE task_id = NEW.task_id AND revision = NEW.risk_classification_revision
      AND selected_risk = NEW.risk_level AND explanation = NEW.risk_explanation
)
BEGIN SELECT RAISE(ABORT, 'final evidence report risk snapshot is inconsistent'); END;

CREATE TRIGGER final_evidence_reports_immutable_update BEFORE UPDATE ON final_evidence_reports
BEGIN SELECT RAISE(ABORT, 'final evidence reports are immutable'); END;
CREATE TRIGGER final_evidence_reports_immutable_delete BEFORE DELETE ON final_evidence_reports
BEGIN SELECT RAISE(ABORT, 'final evidence reports are immutable'); END;

-- Recreated verbatim from migrations/000023 and 000024.
CREATE TRIGGER final_evidence_report_approvals_snapshot
BEFORE INSERT ON final_evidence_report_approvals
WHEN NOT EXISTS (
    SELECT 1 FROM approvals AS approval
    JOIN final_evidence_reports AS report ON report.id = NEW.report_id
    WHERE approval.id = NEW.approval_id AND approval.task_id = report.task_id
      AND approval.state = NEW.state AND approval.scope = NEW.scope
)
BEGIN SELECT RAISE(ABORT, 'final evidence report approval snapshot is inconsistent'); END;

CREATE TRIGGER final_evidence_report_claim_evidence_task_scope
BEFORE INSERT ON final_evidence_report_claim_evidence
WHEN NOT EXISTS (
    SELECT 1 FROM final_evidence_reports AS report
    JOIN evidence AS item ON item.id = NEW.evidence_id AND item.task_id = report.task_id
    WHERE report.id = NEW.report_id
)
BEGIN SELECT RAISE(ABORT, 'claim evidence belongs to another task'); END;

CREATE TRIGGER final_evidence_report_claim_graph_scope
BEFORE INSERT ON final_evidence_report_claim_graph_nodes
WHEN NOT EXISTS (
    SELECT 1 FROM final_evidence_reports
    WHERE id = NEW.report_id AND graph_revision_id = NEW.graph_revision_id
)
BEGIN SELECT RAISE(ABORT, 'claim graph node belongs to another report revision'); END;

CREATE TRIGGER acceptance_reviews_report_binding
BEFORE INSERT ON acceptance_reviews
WHEN NOT EXISTS (
    SELECT 1 FROM final_evidence_reports AS report
    JOIN final_evidence_report_seals AS seal ON seal.report_id = report.id
    WHERE report.id = NEW.report_id AND report.task_id = NEW.task_id
      AND report.diff_identity = NEW.diff_identity
      AND report.accepted_plan_revision = NEW.plan_revision
)
BEGIN SELECT RAISE(ABORT, 'acceptance review report binding is inconsistent'); END;
