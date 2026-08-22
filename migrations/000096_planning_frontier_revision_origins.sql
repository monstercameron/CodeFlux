-- PIPE-139dq. Every adaptive planning frontier revision needs an immutable
-- typed origin: which kind of mutation produced it, which actor/authority
-- performed it, and the exact source turn/review/evidence identity behind
-- it. A revision with no matching row here is never guessed at by diffing
-- graph JSON -- it reads back as unrecorded, exactly like a legacy revision
-- that predates this table.
CREATE TABLE planning_frontier_revision_origins (
    graph_id TEXT NOT NULL CHECK (length(graph_id) BETWEEN 1 AND 255),
    revision INTEGER NOT NULL CHECK (revision >= 1),
    mutation_kind TEXT NOT NULL CHECK (mutation_kind IN (
        'seed', 'phase-acceptance', 'trusted-screening', 'review-seal',
        'verification-promotion', 'compilation'
    )),
    actor_identifier TEXT NOT NULL CHECK (length(actor_identifier) BETWEEN 1 AND 255),
    actor_authority TEXT NOT NULL CHECK (actor_authority IN (
        'user', 'repository', 'coordinator', 'model-proposal'
    )),
    source_turn_id TEXT CHECK (
        source_turn_id IS NULL OR length(source_turn_id) BETWEEN 1 AND 255
    ),
    source_review_id TEXT CHECK (
        source_review_id IS NULL OR length(source_review_id) BETWEEN 1 AND 255
    ),
    source_evidence_redacted TEXT CHECK (
        source_evidence_redacted IS NULL
        OR length(source_evidence_redacted) BETWEEN 1 AND 8192
    ),
    recorded_at_unix_micros INTEGER NOT NULL CHECK (recorded_at_unix_micros >= 0),
    PRIMARY KEY (graph_id, revision),
    FOREIGN KEY (graph_id, revision) REFERENCES planning_frontier_revisions(graph_id, revision),
    FOREIGN KEY (source_turn_id) REFERENCES planning_phase_turns(id),
    FOREIGN KEY (source_review_id) REFERENCES planning_phase_reviews(id)
) STRICT;

-- Each mutation kind carries a fixed evidentiary shape. A seed cites no
-- prior turn or review because nothing preceded it; a phase acceptance must
-- name the exact accepted turn; trusted screening is a coordinator-derived
-- mutation with no model turn behind it but must carry its evidence; a
-- review seal must name both the review and the turn it reviewed; a
-- verification promotion must carry its evidence identity; a compilation
-- must name the exact clearing review. Any row outside its kind's shape is
-- refused rather than silently accepted with a hole in its provenance.
CREATE TRIGGER planning_frontier_revision_origin_mutation_shape
BEFORE INSERT ON planning_frontier_revision_origins
WHEN (NEW.mutation_kind = 'seed' AND (
        NEW.source_turn_id IS NOT NULL OR NEW.source_review_id IS NOT NULL
        OR NEW.source_evidence_redacted IS NULL
      ))
  OR (NEW.mutation_kind = 'phase-acceptance' AND NEW.source_turn_id IS NULL)
  OR (NEW.mutation_kind = 'trusted-screening' AND (
        NEW.source_turn_id IS NOT NULL OR NEW.source_evidence_redacted IS NULL
      ))
  OR (NEW.mutation_kind = 'review-seal' AND (
        NEW.source_review_id IS NULL OR NEW.source_turn_id IS NULL
      ))
  OR (NEW.mutation_kind = 'verification-promotion' AND NEW.source_evidence_redacted IS NULL)
  OR (NEW.mutation_kind = 'compilation' AND NEW.source_review_id IS NULL)
BEGIN
    SELECT RAISE(ABORT, 'planning frontier revision origin mutation shape is invalid for its kind');
END;

CREATE TRIGGER planning_frontier_revision_origin_immutable_update
BEFORE UPDATE ON planning_frontier_revision_origins
BEGIN
    SELECT RAISE(ABORT, 'planning frontier revision origins are immutable');
END;

CREATE TRIGGER planning_frontier_revision_origin_immutable_delete
BEFORE DELETE ON planning_frontier_revision_origins
BEGIN
    SELECT RAISE(ABORT, 'planning frontier revision origins are immutable');
END;
