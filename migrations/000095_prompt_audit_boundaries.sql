-- PIPE-139cl / PIPE-139cm. Rung 33's prompt-audit lane advances a run by
-- actual model prompt boundaries -- structured planning, initial
-- implementation, and each distinct repair-category projection -- never by
-- every deterministic pipeline stage. PIPE-139cf (migration 000049) already
-- retains a bounded, byte-counted redacted PROJECTION of each round's model
-- input; it does not retain the exact prompt, schema, and reply together as
-- ONE typed boundary, does not distinguish which of the three boundary kinds
-- a turn was, and carries no decision at all. These two tables add that
-- typed layer:
--
--   prompt_audit_boundaries         -- one row per retained boundary: its
--                                       kind, its exact redacted
--                                       prompt/schema/reply triple, and the
--                                       one-shot decision PIPE-139cm's
--                                       hostile review reaches for it.
--   prompt_audit_boundary_review_findings -- one row per axis PIPE-139cm's
--                                       review actually raised against one
--                                       boundary revision.
--
-- PARTIAL BEFORE DECIDED. A boundary is inserted with decision_state =
-- 'pending' -- retained, but not yet reviewed. Findings accumulate against it
-- one axis at a time (the "partial database report" PIPE-139cl's ticket text
-- asks for: a boundary can carry some findings without yet carrying a
-- decision), and decision_state moves to 'passed' or 'refused' exactly once,
-- mirroring the open -> {fixed} single transition adversarial_review_findings
-- (migration 000083) already uses for a related but distinct kind of
-- finding. The prompt_audit_boundaries_immutable_content trigger below still
-- lets that one decision UPDATE through while refusing any attempt to change
-- the retained content it was decided about -- the same "disposition
-- changes, the evidence does not" split migration 000083's own comment
-- documents for its findings table.
--
-- SEQUENCING IS NOT ENFORCED IN SQL. "No later prompt boundary may run until
-- the current boundary survives independent hostile review" is enforced by
-- the Go repository (internal/storage/prompt_boundary_repository.go), which
-- reads the run's current maximum sequence_index and its decision before
-- inserting the next one inside the same transaction, using
-- domain.ValidatePromptBoundarySequenceEntry. The UNIQUE(run_id,
-- sequence_index) constraint below is the schema's own defense-in-depth
-- against two boundaries ever claiming the same slot, not a substitute for
-- that check.
--
-- REVISIONS. A boundary that hostile review refuses is not edited in place
-- -- the retained content is exactly what the provider actually saw and
-- must stay that way. A repaired retry of the same (run, kind,
-- repair_category) is a NEW row at revision + 1, so a refused revision's
-- findings stay exactly as raised: the regression, the repair, and the
-- clean re-review are three distinct, queryable rows, never one row
-- silently rewritten to say something different about what happened.
CREATE TABLE prompt_audit_boundaries (
    id TEXT PRIMARY KEY CHECK (length(id) BETWEEN 8 AND 128),
    task_id TEXT NOT NULL REFERENCES tasks(id),
    run_id TEXT NOT NULL REFERENCES runs(id),
    boundary_kind TEXT NOT NULL CHECK (boundary_kind IN (
        'structured-planning', 'initial-implementation', 'repair-category-projection'
    )),
    -- Empty for every kind except repair-category-projection, where each
    -- distinct name is its OWN boundary (PIPE-139cl: "each distinct
    -- repair-category projection").
    repair_category TEXT NOT NULL DEFAULT '' CHECK (length(repair_category) <= 64),
    revision INTEGER NOT NULL DEFAULT 1 CHECK (revision >= 1),
    sequence_index INTEGER NOT NULL CHECK (sequence_index >= 1),
    prompt_envelope_redacted_json TEXT NOT NULL CHECK (
        json_valid(prompt_envelope_redacted_json)
        AND length(CAST(prompt_envelope_redacted_json AS BLOB)) <= 32768
    ),
    prompt_sha256 TEXT NOT NULL CHECK (
        length(prompt_sha256) = 64 AND prompt_sha256 NOT GLOB '*[^0-9a-f]*'
    ),
    schema_redacted_json TEXT NOT NULL CHECK (
        json_valid(schema_redacted_json)
        AND length(CAST(schema_redacted_json AS BLOB)) <= 16384
    ),
    schema_sha256 TEXT NOT NULL CHECK (
        length(schema_sha256) = 64 AND schema_sha256 NOT GLOB '*[^0-9a-f]*'
    ),
    reply_redacted_json TEXT NOT NULL CHECK (
        json_valid(reply_redacted_json)
        AND length(CAST(reply_redacted_json AS BLOB)) <= 32768
    ),
    reply_sha256 TEXT NOT NULL CHECK (
        length(reply_sha256) = 64 AND reply_sha256 NOT GLOB '*[^0-9a-f]*'
    ),
    decision_state TEXT NOT NULL DEFAULT 'pending' CHECK (
        decision_state IN ('pending', 'passed', 'refused')
    ),
    decision_summary_redacted_json TEXT CHECK (
        decision_summary_redacted_json IS NULL
        OR (
            json_valid(decision_summary_redacted_json)
            AND length(decision_summary_redacted_json) <= 4096
        )
    ),
    decided_at_unix_micros INTEGER CHECK (
        decided_at_unix_micros IS NULL OR decided_at_unix_micros >= 0
    ),
    created_at_unix_micros INTEGER NOT NULL CHECK (created_at_unix_micros >= 0),
    UNIQUE (run_id, boundary_kind, repair_category, revision),
    UNIQUE (run_id, sequence_index),
    -- Empty repair_category for every kind except repair-category-projection,
    -- where each distinct name is its OWN boundary (PIPE-139cl: "each
    -- distinct repair-category projection").
    CHECK (
        (boundary_kind = 'repair-category-projection' AND repair_category <> '')
        OR (boundary_kind <> 'repair-category-projection' AND repair_category = '')
    ),
    -- A decided boundary always names when it was decided and what the
    -- review concluded; a pending one names neither -- the same "state and
    -- the evidence for it travel together or not at all" shape migration
    -- 000083 already uses for adversarial_review_findings.disposition.
    CHECK (
        (decision_state = 'pending'
            AND decision_summary_redacted_json IS NULL AND decided_at_unix_micros IS NULL)
        OR (decision_state IN ('passed', 'refused')
            AND decision_summary_redacted_json IS NOT NULL AND decided_at_unix_micros IS NOT NULL)
    )
) STRICT;

CREATE INDEX prompt_audit_boundaries_by_run
    ON prompt_audit_boundaries (run_id, sequence_index);

CREATE INDEX prompt_audit_boundaries_by_task
    ON prompt_audit_boundaries (task_id, created_at_unix_micros, id);

-- The retained prompt/schema/reply triple, its identity, and its sequencing
-- can never change once written -- only decision_state and the two decision
-- columns that must travel with it may move, and only forward out of
-- 'pending' (the Go layer additionally enforces the exact pending -> {passed,
-- refused} transition via domain.ValidatePromptBoundaryDecisionTransition).
CREATE TRIGGER prompt_audit_boundaries_immutable_content
BEFORE UPDATE OF
    task_id, run_id, boundary_kind, repair_category, revision, sequence_index,
    prompt_envelope_redacted_json, prompt_sha256, schema_redacted_json,
    schema_sha256, reply_redacted_json, reply_sha256, created_at_unix_micros
ON prompt_audit_boundaries
WHEN
    NEW.task_id IS NOT OLD.task_id OR NEW.run_id IS NOT OLD.run_id
    OR NEW.boundary_kind IS NOT OLD.boundary_kind
    OR NEW.repair_category IS NOT OLD.repair_category
    OR NEW.revision IS NOT OLD.revision
    OR NEW.sequence_index IS NOT OLD.sequence_index
    OR NEW.prompt_envelope_redacted_json IS NOT OLD.prompt_envelope_redacted_json
    OR NEW.prompt_sha256 IS NOT OLD.prompt_sha256
    OR NEW.schema_redacted_json IS NOT OLD.schema_redacted_json
    OR NEW.schema_sha256 IS NOT OLD.schema_sha256
    OR NEW.reply_redacted_json IS NOT OLD.reply_redacted_json
    OR NEW.reply_sha256 IS NOT OLD.reply_sha256
    OR NEW.created_at_unix_micros IS NOT OLD.created_at_unix_micros
BEGIN
    SELECT RAISE(ABORT, 'prompt audit boundary retained content is immutable');
END;

CREATE TRIGGER prompt_audit_boundaries_decision_forward_only
BEFORE UPDATE OF decision_state ON prompt_audit_boundaries
WHEN OLD.decision_state <> 'pending'
BEGIN
    SELECT RAISE(ABORT, 'prompt audit boundary decision is already final');
END;

CREATE TRIGGER prompt_audit_boundaries_immutable_delete
BEFORE DELETE ON prompt_audit_boundaries
BEGIN
    SELECT RAISE(ABORT, 'prompt audit boundaries are immutable');
END;

CREATE TABLE prompt_audit_boundary_review_findings (
    id TEXT PRIMARY KEY CHECK (length(id) BETWEEN 8 AND 128),
    boundary_id TEXT NOT NULL REFERENCES prompt_audit_boundaries(id),
    axis TEXT NOT NULL CHECK (axis IN (
        'task-completeness', 'usable-repository-context', 'plan-tool-compatibility',
        'patch-test-affordances', 'contradictory-instructions',
        'impossible-verification-demands', 'routing-model-floor',
        'monotonic-frontier-reduction'
    )),
    outcome TEXT NOT NULL CHECK (outcome IN ('passed', 'refused', 'obligation-recorded')),
    rationale_redacted TEXT NOT NULL CHECK (length(rationale_redacted) BETWEEN 1 AND 2048),
    recorded_at_unix_micros INTEGER NOT NULL CHECK (recorded_at_unix_micros >= 0),
    UNIQUE (boundary_id, axis)
) STRICT;

CREATE INDEX prompt_audit_boundary_review_findings_by_boundary
    ON prompt_audit_boundary_review_findings (boundary_id, axis);

-- A finding, once raised, is never rewritten or withdrawn -- "so later work
-- cannot repeat it" (PIPE-139cm). A repaired boundary is a new revision with
-- its own fresh findings (see the file-level comment), not an edit here.
CREATE TRIGGER prompt_audit_boundary_review_findings_immutable_update
BEFORE UPDATE ON prompt_audit_boundary_review_findings
BEGIN
    SELECT RAISE(ABORT, 'prompt audit boundary review findings are immutable');
END;

CREATE TRIGGER prompt_audit_boundary_review_findings_immutable_delete
BEFORE DELETE ON prompt_audit_boundary_review_findings
BEGIN
    SELECT RAISE(ABORT, 'prompt audit boundary review findings are immutable');
END;
