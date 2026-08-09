-- EXT-015 "Persist the repository symbol map as a revision-bound store so a
-- type-checked map becomes affordable". Forward-only.
--
-- EXT-008 measured what makes this necessary. Whole-repository type-checking of
-- this repository's own internal packages took 86 seconds cold and 2 seconds
-- warm. A map derived once per repository revision is affordable at either
-- number; a map derived on the interactive path, every time somebody opens a
-- repository, is affordable at neither. The difference between those two is a
-- place to put the result.
--
-- These tables are a CACHE, and saying so is load-bearing rather than modest.
-- They hold nothing that is evidence for a claim: every row is derivable from
-- the repository at the revision it names, so a row may be dropped and rebuilt
-- without losing anything, and none of it may support an assurance decision.
-- docs/plan.md §31's rule that discovery never confers eligibility applies here
-- exactly as it does to vectors -- a symbol map says what the code contains,
-- never what a run is permitted to do with it.
--
-- STALENESS IS STRUCTURALLY IMPOSSIBLE, which is why there is no invalidation
-- rule to get wrong. The lookup key includes the repository revision, so a map
-- derived at one revision cannot be returned for another: a moved revision is a
-- miss, not a stale hit. Nothing needs to notice that the code changed, and no
-- background job needs to expire anything. Old rows are harmless and may be
-- reclaimed on a schedule nobody has to get right for correctness.
--
-- extraction_kind is here from the start because it is the whole point of the
-- ticket. A syntax-derived map and a type-checked one answer the same question
-- with different precision -- EXT-008 measured 22.0% of this repository's
-- declared names as ambiguous to the syntax-only resolver -- and a consumer that
-- cannot tell which kind it received would have to treat the precise one as
-- though it were the imprecise one.

CREATE TABLE repository_symbol_maps (
    id TEXT PRIMARY KEY CHECK (length(id) BETWEEN 8 AND 128),
    repository_id TEXT NOT NULL REFERENCES repositories(id),
    -- The Git revision the map was derived at. Part of the lookup key: this is
    -- what makes a stale hit unrepresentable rather than merely unlikely.
    repository_revision TEXT NOT NULL CHECK (length(repository_revision) BETWEEN 1 AND 512),
    -- The map's own content digest, from BuildRepositoryMap. Two derivations at
    -- the same revision must agree, so this is how a non-deterministic extractor
    -- is caught rather than silently tolerated.
    map_revision TEXT NOT NULL CHECK (length(map_revision) BETWEEN 1 AND 128),
    -- How the map was derived. Closed set: an unknown kind is a consumer that
    -- cannot know what precision it is holding.
    --   syntax -- go/ast only. References resolve only for globally unique
    --             names; implementation edges compare signatures but cannot
    --             resolve cross-package identity.
    --   types  -- type-checked. Not yet produced by anything; the column exists
    --             so the first producer does not need a migration to say what it
    --             did, and so a consumer can refuse a precision it cannot use.
    extraction_kind TEXT NOT NULL CHECK (extraction_kind IN ('syntax', 'types')),
    symbol_count INTEGER NOT NULL CHECK (symbol_count >= 0),
    reference_count INTEGER NOT NULL CHECK (reference_count >= 0),
    implementation_count INTEGER NOT NULL CHECK (implementation_count >= 0),
    -- What the derivation cost, so the decision to adopt a more precise
    -- extractor is made against measured numbers rather than against EXT-008's
    -- single reading of one repository.
    derivation_millis INTEGER NOT NULL CHECK (derivation_millis >= 0),
    created_at_unix_micros INTEGER NOT NULL CHECK (created_at_unix_micros >= 0),
    -- One map per repository, revision, and precision. Re-deriving is an
    -- idempotent hit rather than a second row, which is what lets a caller
    -- record unconditionally without first asking whether it already exists.
    UNIQUE (repository_id, repository_revision, extraction_kind)
) STRICT;

CREATE INDEX repository_symbol_maps_by_revision
    ON repository_symbol_maps(repository_id, repository_revision);

-- The rows are owned by their map and have no meaning apart from it, so they
-- cascade. This is the one place in the schema where cascading delete is right:
-- everywhere else a child outliving its parent is history worth keeping, and
-- here it is a fragment of a cache nobody can interpret.
CREATE TABLE repository_symbol_map_symbols (
    map_id TEXT NOT NULL REFERENCES repository_symbol_maps(id) ON DELETE CASCADE,
    name TEXT NOT NULL CHECK (length(name) BETWEEN 1 AND 512),
    kind TEXT NOT NULL CHECK (kind IN ('function', 'method', 'type', 'interface')),
    receiver TEXT NOT NULL,
    path TEXT NOT NULL CHECK (length(path) BETWEEN 1 AND 4096),
    line INTEGER NOT NULL CHECK (line >= 0),
    exported INTEGER NOT NULL CHECK (exported IN (0, 1)),
    PRIMARY KEY (map_id, path, line, name)
) STRICT;

CREATE INDEX repository_symbol_map_symbols_by_name
    ON repository_symbol_map_symbols(map_id, name);

CREATE TABLE repository_symbol_map_references (
    map_id TEXT NOT NULL REFERENCES repository_symbol_maps(id) ON DELETE CASCADE,
    name TEXT NOT NULL CHECK (length(name) BETWEEN 1 AND 512),
    path TEXT NOT NULL CHECK (length(path) BETWEEN 1 AND 4096),
    line INTEGER NOT NULL CHECK (line >= 0),
    -- Empty when the extractor could not resolve it. Recorded as empty rather
    -- than omitted: an unresolved reference is a fact about the extractor's
    -- reach, and dropping it would make a syntax map look as complete as a
    -- type-checked one.
    resolved_symbol TEXT NOT NULL,
    PRIMARY KEY (map_id, path, line, name)
) STRICT;

CREATE TABLE repository_symbol_map_implementations (
    map_id TEXT NOT NULL REFERENCES repository_symbol_maps(id) ON DELETE CASCADE,
    interface_name TEXT NOT NULL CHECK (length(interface_name) BETWEEN 1 AND 512),
    concrete_name TEXT NOT NULL CHECK (length(concrete_name) BETWEEN 1 AND 512),
    PRIMARY KEY (map_id, interface_name, concrete_name)
) STRICT;
