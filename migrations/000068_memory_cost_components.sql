-- MEM-063: what the memory subsystem cost, by component, per episode.
--
-- MEM-011a asked for extraction as a cost line, which was right when extraction
-- was three functions. The subsystem now spans capture, retrieval, ranking,
-- rendering, traversal, collision detection and a mint pipeline, and nothing
-- stated the total. A subsystem whose price nobody can see is one nobody can
-- decide to keep.
--
-- Tokens rather than currency, deliberately. Currency needs a pricing revision,
-- and the report has to be produceable for a run whose provider had no recorded
-- price; a caller converts through provider_pricing_revisions when it has one.
-- Storing a converted amount here would bake one revision's prices into a
-- historical row that a later reader would read as current.

CREATE TABLE memory_cost_components (
    episode_id TEXT NOT NULL REFERENCES episodes(id),
    component TEXT NOT NULL CHECK (component IN (
        'retrieval', 'rendering', 'descents', 'model-gates', 'capture'
    )),
    tokens INTEGER NOT NULL CHECK (tokens >= 0),
    updated_at_unix_micros INTEGER NOT NULL CHECK (updated_at_unix_micros >= 0),
    PRIMARY KEY (episode_id, component)
) STRICT, WITHOUT ROWID;

-- Accumulated rather than set, so this table is the one place in the memory
-- schema where UPDATE is expected: a run pays retrieval several times and a
-- setter would silently keep only the last one. Deletion is still refused --
-- a cost line that can be erased is a cost line nobody has to answer for.
CREATE TRIGGER memory_cost_components_immutable_delete
BEFORE DELETE ON memory_cost_components
BEGIN SELECT RAISE(ABORT, 'memory cost components are append-only'); END;

-- Costs only ever accumulate. A decreasing total would mean spend was
-- un-spent, which cannot happen, and would let a breach be edited away.
CREATE TRIGGER memory_cost_components_never_decrease
BEFORE UPDATE ON memory_cost_components
WHEN NEW.tokens < OLD.tokens
BEGIN SELECT RAISE(ABORT, 'memory cost components never decrease'); END;
