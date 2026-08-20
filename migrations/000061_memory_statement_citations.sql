-- MEM-046: statement citations, the written primitive behind every derived
-- layer.
--
-- A projection is only safe if every statement in it resolves DOWN to the row
-- it came from. EXT-014 extracted exactly this requirement when it deferred the
-- layering proposal: "a summary layer is navigational only, with every
-- statement resolving downward to the evidence beneath it and none of it
-- carrying authority."
--
-- WHY CITATIONS RATHER THAN JUST derived_from
-- -------------------------------------------
-- The citation set is finer-grained than the lineage edge and fully determines
-- it: the distinct artifacts a revision's statements cite ARE that artifact's
-- derived_from set. Storing both independently creates two writers for one
-- truth, which is how they drift. So citations are written and derived_from is
-- appended from them in the same transaction.
--
-- Statement-grained also buys the drill-down the design needs: a reader who
-- disagrees with ONE line follows that line to its row, rather than to
-- everything the summary was built from.
--
-- cited_field_sha256 is what makes a citation auditable after the fact. It
-- records what the checker compared and matched, so a later reader can tell
-- whether the cited row still hashes to what was verified WITHOUT re-running
-- the checker -- and it is a finer staleness signal than the revision-level
-- base hash, letting one statement be repaired rather than a whole projection
-- quarantined.

CREATE TABLE memory_artifact_statement_citations (
    revision_id TEXT NOT NULL REFERENCES memory_artifact_revisions(id),
    statement_ordinal INTEGER NOT NULL CHECK (statement_ordinal >= 0),
    cited_artifact_id TEXT NOT NULL REFERENCES memory_artifacts(id),
    cited_revision_id TEXT NOT NULL REFERENCES memory_artifact_revisions(id),
    cited_field_sha256 TEXT NOT NULL CHECK (
        length(cited_field_sha256) = 64 AND cited_field_sha256 NOT GLOB '*[^0-9a-f]*'
    ),
    recorded_at_unix_micros INTEGER NOT NULL CHECK (recorded_at_unix_micros >= 0),
    PRIMARY KEY (revision_id, statement_ordinal)
) STRICT, WITHOUT ROWID;

CREATE INDEX memory_artifact_statement_citations_by_cited
    ON memory_artifact_statement_citations(cited_artifact_id);

-- A citation is a record of what was verified at the moment of derivation.
-- Editing one would silently change what a projection claims to rest on.
CREATE TRIGGER memory_artifact_statement_citations_immutable_update
BEFORE UPDATE ON memory_artifact_statement_citations
BEGIN SELECT RAISE(ABORT, 'memory artifact statement citations are immutable'); END;
CREATE TRIGGER memory_artifact_statement_citations_immutable_delete
BEFORE DELETE ON memory_artifact_statement_citations
BEGIN SELECT RAISE(ABORT, 'memory artifact statement citations are immutable'); END;

-- The project boundary is checked here as well as on the lineage edge that gets
-- materialised from it. A citation is the earlier write, so a cross-project
-- citation caught only at the edge would already have been recorded.
CREATE TRIGGER memory_artifact_statement_citations_project_boundary
BEFORE INSERT ON memory_artifact_statement_citations
WHEN (SELECT project_id FROM memory_artifacts
      WHERE id = (SELECT artifact_id FROM memory_artifact_revisions WHERE id = NEW.revision_id))
     != (SELECT project_id FROM memory_artifacts WHERE id = NEW.cited_artifact_id)
BEGIN SELECT RAISE(ABORT, 'memory artifact statement citation crosses the owning project boundary'); END;

-- A statement cannot cite its own revision. A projection resting on itself is
-- not navigational, it is circular, and the level invariant that normally makes
-- derived_from acyclic cannot see a self-citation before the edge is written.
CREATE TRIGGER memory_artifact_statement_citations_reject_self
BEFORE INSERT ON memory_artifact_statement_citations
WHEN NEW.cited_revision_id = NEW.revision_id
BEGIN SELECT RAISE(ABORT, 'a statement cannot cite its own revision'); END;
