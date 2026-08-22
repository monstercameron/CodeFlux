-- PIPE-098 / PIPE-101. Give the adversarial critic's findings, and their
-- disposition across attempts, a durable and queryable home.
--
-- docs/plan.md §22 says correctness and assurance reports must reflect what a
-- critic found and whether the next attempt fixed it. Before this table, a
-- review's findings existed for exactly as long as one prompt string
-- (adversarialInstruction) and one trace log line (agent_execution.go's
-- tracef("review", ...)): nothing durable recorded that a review ran, what it
-- found, or whether a later attempt made the finding stop recurring. A run
-- that converged after three review rounds and a run whose reviewer never
-- caught anything produced the same downstream record: none.
--
-- Two tables, not one, because "the review ran and found nothing" and "the
-- review never ran" are different facts and must not collapse to the same
-- absence of rows -- exactly the reasoning pipeline_stage_records already
-- applies to whole stages (migration 000001's comment), applied here to one
-- review pass:
--
--   adversarial_review_passes  -- one row per (task, attempt) review that ran,
--                                  always written, so a zero-finding pass is
--                                  recorded as zero rather than as nothing.
--   adversarial_review_findings -- one row per finding that pass raised.
--
-- DISPOSITION, not deletion. A finding a later attempt no longer raises is not
-- forgotten: its row transitions open -> fixed in place (resolved_at_attempt,
-- resolved_at_unix_micros), mirroring proof_obligations' open -> discharged
-- transition (migration 000034) and its "the state and the stage that caused
-- it are recorded together or not at all" CHECK. Rows are never deleted and
-- never rewritten to say something different about the attempt that raised
-- them -- only extended with what became true of them later. Historical
-- attempts keep their own, unmodified rows (UNIQUE (task_id, attempt,
-- finding_id)): a finding raised in attempt 2 and again in attempt 3 is two
-- rows, not one row whose attempt number was overwritten.
--
-- LINEAGE INDEPENDENCE (PIPE-101, plan.md §31 "Influence Lineage"). A finding
-- is only ever durable under review_lineage = 'independent-critic': one that
-- was checked against the specification and the diff, not against criteria
-- the same run's implementer derived. That is enforced twice: the Go layer
-- (internal/storage/adversarial_review_repository.go) refuses to attempt the
-- write at all and returns a typed error before reaching SQL, and this
-- schema's CHECK is the second, independent enforcement -- the same
-- defense-in-depth stance migration 000081 states explicitly for its own
-- column. Nothing here can persist a finding under any other lineage value;
-- there is deliberately no 'author-derived' state to transition out of.
--
-- influenced_by_json (plan.md §31): the finding-level record of which prior
-- advisory pattern, if any, the critic's own review was exposed to and could
-- therefore not independently confirm. Defaulted to the empty JSON array
-- rather than left nullable, matching this schema's general preference for an
-- explicit "known: none" over an absent column a reader could misread as
-- "not recorded".

CREATE TABLE adversarial_review_passes (
    id TEXT PRIMARY KEY CHECK (length(id) BETWEEN 8 AND 128),
    task_id TEXT NOT NULL REFERENCES tasks(id),
    run_id TEXT,
    attempt INTEGER NOT NULL CHECK (attempt >= 1),
    review_lineage TEXT NOT NULL CHECK (review_lineage = 'independent-critic'),
    lineage_root_id TEXT NOT NULL CHECK (length(lineage_root_id) BETWEEN 1 AND 128),
    finding_count INTEGER NOT NULL CHECK (finding_count >= 0),
    recorded_at_unix_micros INTEGER NOT NULL CHECK (recorded_at_unix_micros >= 0),
    UNIQUE (task_id, attempt)
) STRICT;

CREATE INDEX adversarial_review_passes_by_task
    ON adversarial_review_passes (task_id, attempt);

CREATE TABLE adversarial_review_findings (
    id TEXT PRIMARY KEY CHECK (length(id) BETWEEN 8 AND 160),
    task_id TEXT NOT NULL REFERENCES tasks(id),
    run_id TEXT,
    attempt INTEGER NOT NULL CHECK (attempt >= 1),
    -- The finder-derived stable proof-obligation identity (PIPE-096:
    -- findingObligationID), so the same weakness raised again in a later
    -- attempt is recognizably the same finding rather than a fresh one.
    finding_id TEXT NOT NULL CHECK (length(finding_id) BETWEEN 4 AND 128),
    finding_kind TEXT NOT NULL CHECK (finding_kind IN ('defect', 'blind-spot')),
    finder_lineage TEXT NOT NULL CHECK (finder_lineage IN (
        'mutation-survivor', 'swallowed-error', 'boundary-coverage',
        'anti-pattern', 'synthesized-case'
    )),
    evidence_level TEXT NOT NULL CHECK (evidence_level IN (
        'measured', 'mechanical-rule', 'synthesized-case'
    )),
    -- PIPE-101: the reviewer-independence lineage, distinct from
    -- finder_lineage above (finder_lineage says which finder raised it;
    -- review_lineage says whether the review that raised it was independent
    -- of the author's own derived criteria). See the file-level comment.
    review_lineage TEXT NOT NULL CHECK (review_lineage = 'independent-critic'),
    lineage_root_id TEXT NOT NULL CHECK (length(lineage_root_id) BETWEEN 1 AND 128),
    influenced_by_json TEXT NOT NULL DEFAULT '[]',
    where_named TEXT NOT NULL CHECK (length(where_named) BETWEEN 1 AND 256),
    what_redacted TEXT NOT NULL CHECK (length(what_redacted) BETWEEN 1 AND 2048),
    fix_redacted TEXT CHECK (fix_redacted IS NULL OR length(fix_redacted) <= 2048),
    disposition TEXT NOT NULL CHECK (disposition IN ('open', 'fixed')),
    resolved_at_attempt INTEGER CHECK (
        resolved_at_attempt IS NULL OR resolved_at_attempt > attempt
    ),
    resolved_at_unix_micros INTEGER CHECK (
        resolved_at_unix_micros IS NULL
        OR resolved_at_unix_micros >= raised_at_unix_micros
    ),
    raised_at_unix_micros INTEGER NOT NULL CHECK (raised_at_unix_micros >= 0),
    -- A fixed finding names both when it was fixed and by which review pass;
    -- an open one names neither. Recording one without the other would
    -- reproduce exactly what proof_obligations' matching CHECK (migration
    -- 000034) exists to prevent: a state with nothing behind it.
    CHECK (
        (disposition = 'fixed' AND resolved_at_attempt IS NOT NULL
            AND resolved_at_unix_micros IS NOT NULL)
        OR (disposition = 'open' AND resolved_at_attempt IS NULL
            AND resolved_at_unix_micros IS NULL)
    ),
    UNIQUE (task_id, attempt, finding_id)
) STRICT;

CREATE INDEX adversarial_review_findings_by_task_finding
    ON adversarial_review_findings (task_id, finding_id, attempt);

CREATE INDEX adversarial_review_findings_by_task_attempt_disposition
    ON adversarial_review_findings (task_id, attempt, disposition);
