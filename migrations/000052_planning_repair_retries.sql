-- A hostile review may require several bounded provider attempts. Rejected
-- attempts remain immutable evidence; only one repair may be live or accepted.
DROP INDEX planning_phase_turn_single_repair;

CREATE UNIQUE INDEX planning_phase_turn_single_live_repair
    ON planning_phase_turns(repair_review_id)
    WHERE repair_review_id IS NOT NULL AND state IN ('dispatched', 'responded');

CREATE UNIQUE INDEX planning_phase_turn_single_accepted_repair
    ON planning_phase_turns(repair_review_id)
    WHERE repair_review_id IS NOT NULL AND state = 'accepted';
