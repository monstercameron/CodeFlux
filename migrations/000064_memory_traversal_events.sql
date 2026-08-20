-- MEM-048: make traversal loggable.
--
-- `memory_retrieval_queries.query_kind` is a closed three-value CHECK
-- (`migrations/000025:513`) with no reason-code column, so no traversal could
-- be recorded against it and traversal was therefore unmeasurable.
--
-- A SEPARATE TABLE rather than a widened enum. A retrieval answers "what is
-- eligible for this task" and a traversal answers "show me the neighbourhood of
-- this node". They have different keys, different budgets, and different
-- consumers, and folding one into the other would make every query over either
-- one start by filtering out the other.
--
-- This is also NOT memory_descent_events (Appendix A.4, not yet built), which
-- records a budgeted descent DECISION -- trigger, grant or refuse, gate,
-- routing key. This records the traversal a granted decision then performs.
-- Merging them would give "a descent was refused" and "a descent was performed"
-- the same row shape, which is exactly the distinction the drill-through metric
-- depends on.
--
-- task_id and episode_id are both nullable: a person traversing in the
-- inspector belongs to no run, and refusing to record that traversal would hide
-- the one consumer most likely to use the feature.

CREATE TABLE memory_traversal_events (
    id TEXT PRIMARY KEY,
    project_id TEXT NOT NULL REFERENCES projects(id),
    task_id TEXT REFERENCES tasks(id),
    episode_id TEXT REFERENCES episodes(id),
    -- from_address is the typed address the traversal started from, in the
    -- §4.15 space: evidence: / episode: / artifact: / revision: / statement:.
    -- Stored as text rather than as a foreign key precisely because the space
    -- spans five tables; the address grammar is validated in Go, where the
    -- vocabulary lives.
    from_address TEXT NOT NULL CHECK (length(from_address) BETWEEN 1 AND 512),
    operation TEXT NOT NULL CHECK (operation IN ('descend', 'ascend', 'lateral', 'cite')),
    include_influenced_by INTEGER NOT NULL CHECK (include_influenced_by IN (0, 1)),
    result_count INTEGER NOT NULL CHECK (result_count >= 0),
    -- stop_reason is NULL when nothing bound the traversal. Null rather than
    -- an empty string or a 'none' value: "no bound fired" is the absence of a
    -- reason, and giving it a spelling invites a reader to treat it as one.
    stop_reason TEXT CHECK (stop_reason IS NULL OR stop_reason IN (
        'already-at-floor', 'not-applicable-for-this-address',
        'fan-out-limit', 'budget-cost', 'budget-count',
        'base-quarantined', 'cross-project-refused'
    )),
    cost_micros INTEGER NOT NULL CHECK (cost_micros >= 0),
    requested_at_unix_micros INTEGER NOT NULL CHECK (requested_at_unix_micros >= 0)
) STRICT;

CREATE INDEX memory_traversal_events_by_project
    ON memory_traversal_events(project_id, requested_at_unix_micros);

CREATE INDEX memory_traversal_events_by_episode
    ON memory_traversal_events(episode_id, requested_at_unix_micros);

-- A traversal is a historical fact about a read that happened. Rewriting one
-- would make the measurement it exists for unfalsifiable.
CREATE TRIGGER memory_traversal_events_immutable_update
BEFORE UPDATE ON memory_traversal_events
BEGIN SELECT RAISE(ABORT, 'memory traversal events are immutable'); END;

CREATE TRIGGER memory_traversal_events_immutable_delete
BEFORE DELETE ON memory_traversal_events
BEGIN SELECT RAISE(ABORT, 'memory traversal events are immutable'); END;

-- Project boundary, following migrations/000027:230: a traversal recorded
-- against one project's task or episode must not be filed under another's.
CREATE TRIGGER memory_traversal_events_task_project_boundary
BEFORE INSERT ON memory_traversal_events
WHEN NEW.task_id IS NOT NULL
 AND (SELECT repositories.project_id
        FROM tasks JOIN repositories ON repositories.id = tasks.repository_id
       WHERE tasks.id = NEW.task_id) IS NOT NEW.project_id
BEGIN SELECT RAISE(ABORT, 'memory traversal event task belongs to another project'); END;

CREATE TRIGGER memory_traversal_events_episode_project_boundary
BEFORE INSERT ON memory_traversal_events
WHEN NEW.episode_id IS NOT NULL
 AND (SELECT project_id FROM episodes WHERE id = NEW.episode_id) IS NOT NEW.project_id
BEGIN SELECT RAISE(ABORT, 'memory traversal event episode belongs to another project'); END;
