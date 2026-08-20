-- MEM-031: admit `maturity-not-authority-bearing` to the retrieval-decision
-- reason vocabulary.
--
-- EvaluateEligibility gained a seventh gate that rejects a candidate whose
-- maturity never earned authority (`candidate`) or can never regain it
-- (`retired`). internal/retrieval/service.go converts a gate reason straight
-- into this column, so without this value the gate's own rejection could not
-- be recorded and the insert would fail the CHECK.
--
-- The reason is deliberately distinct from `invalidated-evidence`, which names
-- the two states that LOST authority. A reader of the ledger must be able to
-- tell "this was quarantined for cause" from "this was never promoted",
-- because the two call for opposite next moves.
--
-- SQLite cannot alter a CHECK constraint, so this is a create-copy-drop-rename
-- rebuild. The table is referenced by nothing (memory_retrieval_decisions is a
-- leaf: it references memory_retrieval_candidates, and no table references it),
-- so no dependent foreign key has to be re-pointed. The two immutability
-- triggers are recreated afterwards, because dropping a table drops its
-- triggers.

CREATE TABLE memory_retrieval_decisions_rebuilt (
    id TEXT PRIMARY KEY,
    candidate_id TEXT NOT NULL UNIQUE REFERENCES memory_retrieval_candidates(id),
    decision TEXT NOT NULL CHECK (decision IN ('accepted', 'rejected')),
    reason_kind TEXT NOT NULL CHECK (reason_kind IN (
        'project-boundary-mismatch', 'toolchain-mismatch', 'dependency-mismatch',
        'invalidated-evidence', 'assurance-below-requirement',
        'applicability-predicate-failed', 'maturity-not-authority-bearing',
        'eligible-and-used', 'eligible-and-adapted',
        'eligible-and-rejected-by-agent', 'no-eligible-item'
    )),
    reason_detail_redacted TEXT CHECK (reason_detail_redacted IS NULL OR length(reason_detail_redacted) BETWEEN 1 AND 2048),
    decided_at_unix_micros INTEGER NOT NULL CHECK (decided_at_unix_micros >= 0),
    CHECK (
        (decision = 'accepted' AND reason_kind IN ('eligible-and-used', 'eligible-and-adapted'))
        OR (decision = 'rejected' AND reason_kind NOT IN ('eligible-and-used', 'eligible-and-adapted'))
    )
) STRICT;

INSERT INTO memory_retrieval_decisions_rebuilt (
    id, candidate_id, decision, reason_kind, reason_detail_redacted, decided_at_unix_micros
)
SELECT id, candidate_id, decision, reason_kind, reason_detail_redacted, decided_at_unix_micros
FROM memory_retrieval_decisions;

DROP TABLE memory_retrieval_decisions;

ALTER TABLE memory_retrieval_decisions_rebuilt RENAME TO memory_retrieval_decisions;

CREATE TRIGGER memory_retrieval_decisions_immutable_update BEFORE UPDATE ON memory_retrieval_decisions
BEGIN SELECT RAISE(ABORT, 'memory retrieval decisions are immutable'); END;

CREATE TRIGGER memory_retrieval_decisions_immutable_delete BEFORE DELETE ON memory_retrieval_decisions
BEGIN SELECT RAISE(ABORT, 'memory retrieval decisions are immutable'); END;
