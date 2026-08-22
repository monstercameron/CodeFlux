-- PIPE-147b and PIPE-147c. Durable storage for the annotations a demoted or
-- auto-corrected planning gate leaves behind.
--
-- The epoch's premise is that shape-enforcing validators were spending the
-- run's budget refusing compliant answers, and that the enforcement which
-- actually finds defects is hostile review. Acting on that means two gates stop
-- refusing: one whose diagnostic names the exact corrected value is applied
-- host-side, and one that enforces prose shape is demoted to advice. Both are
-- improvements only if what they used to say survives. A gate that silently
-- stops refusing is not a demotion, it is a deletion, and the run report would
-- read as though the candidate had been clean all along.
--
-- So every demotion and every host-side correction writes a row here, and the
-- row is written INSIDE the transaction that accepts the candidate. Acceptance
-- and its evidence commit together or not at all; there is no ordering in which
-- an accepted planning revision exists without the record of what the host
-- changed to get it there.
--
-- The composite foreign key binds each annotation to the exact frontier
-- revision the annotated candidate became, not merely to its graph. That is the
-- ticket's requirement and it is also the only binding that survives a repair:
-- a later revision of the same graph is a different artifact, and an annotation
-- that floated free of the revision would be read as applying to it.
--
-- class holds only the two values that can produce a row. A semantic-block gate
-- refuses; it never annotates, and admitting that value here would let a
-- refusal be recorded as though it had been waved through.

CREATE TABLE planning_gate_annotations (
    id TEXT NOT NULL PRIMARY KEY CHECK (length(id) BETWEEN 1 AND 255),
    graph_id TEXT NOT NULL REFERENCES planning_graphs(id),
    revision INTEGER NOT NULL CHECK (revision >= 1),
    turn_id TEXT NOT NULL REFERENCES planning_phase_turns(id),
    ordinal INTEGER NOT NULL CHECK (ordinal >= 0),
    phase TEXT NOT NULL CHECK (length(phase) BETWEEN 1 AND 64),
    gate TEXT NOT NULL CHECK (length(gate) BETWEEN 1 AND 120),
    class TEXT NOT NULL CHECK (
        class IN ('mechanical-correctable', 'advisory-annotate')
    ),
    target_id TEXT NOT NULL CHECK (length(target_id) <= 200),
    field TEXT NOT NULL CHECK (length(field) BETWEEN 1 AND 120),
    before_value TEXT NOT NULL CHECK (length(before_value) <= 4096),
    after_value TEXT NOT NULL CHECK (length(after_value) <= 4096),
    note_redacted TEXT NOT NULL CHECK (length(note_redacted) BETWEEN 1 AND 2048),
    created_at_unix_micros INTEGER NOT NULL CHECK (created_at_unix_micros >= 0),
    UNIQUE (turn_id, ordinal),
    FOREIGN KEY (graph_id, revision)
        REFERENCES planning_frontier_revisions(graph_id, revision)
) STRICT;

CREATE INDEX planning_gate_annotations_by_revision
    ON planning_gate_annotations(graph_id, revision, ordinal);
CREATE INDEX planning_gate_annotations_by_gate
    ON planning_gate_annotations(gate, class);

-- A mechanical correction must actually change something, or it is an advisory
-- note wearing the wrong label -- and the distinction is the whole point of the
-- classification: one class costs a provider turn to avoid, the other hands
-- enforcement to review.
CREATE TRIGGER planning_gate_annotations_mechanical_changes_something
BEFORE INSERT ON planning_gate_annotations
WHEN NEW.class = 'mechanical-correctable' AND NEW.before_value = NEW.after_value
BEGIN
    SELECT RAISE(ABORT, 'a mechanical correction must change the value it names');
END;

-- The annotation belongs to the turn whose acceptance produced the revision.
-- Without this an annotation could be attached to a revision some other turn
-- accepted, which would misattribute a host correction to a model that never
-- made the answer being corrected.
CREATE TRIGGER planning_gate_annotations_turn_owns_revision
BEFORE INSERT ON planning_gate_annotations
WHEN NOT EXISTS (
    SELECT 1 FROM planning_phase_turns AS turn
     WHERE turn.id = NEW.turn_id
       AND turn.graph_id = NEW.graph_id
       AND turn.accepted_revision = NEW.revision
)
BEGIN
    SELECT RAISE(ABORT, 'planning gate annotation does not belong to the turn that accepted its revision');
END;

CREATE TRIGGER planning_gate_annotations_immutable_update
BEFORE UPDATE ON planning_gate_annotations
BEGIN
    SELECT RAISE(ABORT, 'planning gate annotations are immutable');
END;

CREATE TRIGGER planning_gate_annotations_immutable_delete
BEFORE DELETE ON planning_gate_annotations
BEGIN
    SELECT RAISE(ABORT, 'planning gate annotations are immutable');
END;
