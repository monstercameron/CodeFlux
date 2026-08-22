-- PIPE-139ds. planning_phase_reviews and planning_hostile_reviews each carry
-- their own graph_id alongside a phase_turn_id (and, for hostile reviews, a
-- phase_review_id) that reference OTHER tables' rows independently. Nothing
-- before this migration checked that those independent references actually
-- agree with each other -- a row could name graph B while pointing at graph
-- A's turn and review, and every existing FOREIGN KEY would still be
-- satisfied, because each one only checks that its own target row exists,
-- not that every reference on the row names the same graph. That is exactly
-- the corrupt cross-graph reference this migration closes at the schema
-- layer, extending the pattern migration 000080 already established for
-- planning_gate_annotations to these two older tables.
CREATE TRIGGER planning_phase_review_turn_graph_consistency
BEFORE INSERT ON planning_phase_reviews
WHEN NOT EXISTS (
    SELECT 1 FROM planning_phase_turns
    WHERE planning_phase_turns.id = NEW.phase_turn_id
      AND planning_phase_turns.graph_id = NEW.graph_id
)
BEGIN
    SELECT RAISE(ABORT, 'planning phase review graph does not match its turn');
END;

CREATE TRIGGER planning_hostile_review_graph_consistency
BEFORE INSERT ON planning_hostile_reviews
WHEN NOT EXISTS (
    SELECT 1 FROM planning_phase_turns
    WHERE planning_phase_turns.id = NEW.phase_turn_id
      AND planning_phase_turns.graph_id = NEW.graph_id
) OR NOT EXISTS (
    SELECT 1 FROM planning_phase_reviews
    WHERE planning_phase_reviews.id = NEW.phase_review_id
      AND planning_phase_reviews.graph_id = NEW.graph_id
)
BEGIN
    SELECT RAISE(ABORT, 'planning hostile review graph does not match its turn or review');
END;
