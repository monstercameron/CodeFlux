-- MEM-030: admit `admissibility-domain-not-correctness` to the
-- retrieval-decision reason vocabulary.
--
-- Routing evidence is admissible for spending decisions and inadmissible as
-- evidence a program is right. `EvaluateEligibility` now refuses a candidate
-- whose admissibility domain is `spend` or `navigation`, and
-- internal/retrieval/service.go converts a gate reason straight into this
-- column, so without this value the refusal could not be recorded and the
-- insert would fail the CHECK.
--
-- Distinct from every existing reason on purpose. "This memory is not the kind
-- of thing that can decide correctness" is a claim about the memory's KIND, not
-- about its evidence, its compatibility, or its maturity -- and a reader who
-- cannot tell those apart will try to fix the wrong one. A spend-domain
-- artifact rejected here is not broken and needs no curation; it is being read
-- by the wrong consumer.
--
-- SQLite cannot alter a CHECK constraint, so this is a create-copy-drop-rename
-- rebuild, identical in shape to migration 000056. memory_retrieval_decisions
-- is a leaf -- it references memory_retrieval_candidates and nothing references
-- it -- so no dependent foreign key has to be re-pointed. Both immutability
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
        'admissibility-domain-not-correctness',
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
