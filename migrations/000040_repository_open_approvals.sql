-- AUDIT-016a "Implement WorkspaceService.OpenWorkspace against a durable
-- repository approval": the grant that lets the "repository open" journey
-- complete over the API. Forward-only; adds two tables and touches nothing
-- before them.
--
-- AUDIT-016 found OpenWorkspace refusing every caller, and found the refusal
-- CORRECT rather than lazy: opening a workspace grants a coordinator authority
-- to read and change a directory somebody named, and no durable record existed
-- of anybody granting it. Returning a workspace would have been the coordinator
-- claiming an authority nobody gave. The cost was that docs/plan.md §27's first
-- prototype journey -- install, provider setup, repository open -- could only
-- be completed in-process through EnsureLocalBootstrap, never over the API.
--
-- This is the missing half. The shape follows migration 000032's instruction
-- approvals deliberately, because the two are the same kind of decision: a
-- person admitting something from outside the trust boundary, recorded so it
-- can be audited, replayed against, and withdrawn.
--
-- WHAT MAKES THE GRANT MEAN ANYTHING, since a table alone does not. The grant
-- is created by a human-authority surface on the product API, which a run
-- cannot reach: workers hold task-scoped tool authority and never a product API
-- session, so no agent can manufacture its own permission to open a directory.
-- Recording it durably is what turns "the caller said so" into "a person did,
-- at this time, for exactly this path, and here is the row".
--
-- The grant is bound to, and all of these must still hold at consumption:
--
--   project        -- a grant in one project never applies in another, matching
--                     the project-boundary predicate every other query carries.
--   canonical path -- the exact absolute path approved, canonicalized once at
--                     grant time. Not a prefix and not a pattern: a grant for a
--                     parent directory that admitted its children would be a
--                     grant whose scope nobody read.
--   liveness       -- not revoked, and not already consumed when single-use.
--
-- Immutability follows the repository's rule for historical records. A grant is
-- never edited: revocation stamps a column that only ever goes from NULL to a
-- time, and consumption is a row in its own table rather than a mutation.

CREATE TABLE repository_open_approvals (
    id TEXT PRIMARY KEY CHECK (length(id) BETWEEN 8 AND 64),
    project_id TEXT NOT NULL REFERENCES projects(id),
    -- The absolute path a person approved, already canonicalized. Absolute
    -- deliberately, unlike the instruction approvals' repository-relative
    -- paths: this grant exists precisely to admit a directory that is not yet
    -- any repository, so there is nothing for it to be relative to.
    --
    -- Traversal segments are refused here as well as in Go. A path containing
    -- ".." was not canonicalized, and a grant whose text does not name the
    -- directory it admits cannot be audited by reading it.
    canonical_path TEXT NOT NULL CHECK (
        length(canonical_path) BETWEEN 1 AND 4096
        AND canonical_path NOT LIKE '%..%'
    ),
    -- 'single-use' is consumed by the first open; 'persistent' admits the same
    -- path until revoked. There is no 'any-path' scope and no wildcard: the
    -- whole value of the row is that a reader can see which directory it names.
    scope TEXT NOT NULL CHECK (scope IN ('single-use', 'persistent')),
    -- Who granted it, for the audit trail. A bounded label, never a credential.
    granted_by TEXT NOT NULL CHECK (length(granted_by) BETWEEN 1 AND 128),
    granted_at_unix_micros INTEGER NOT NULL CHECK (granted_at_unix_micros >= 0),
    revoked_at_unix_micros INTEGER CHECK (
        revoked_at_unix_micros IS NULL
        OR revoked_at_unix_micros >= granted_at_unix_micros
    ),
    -- One live grant per (project, path, scope). A second grant for the same
    -- three facts is the same decision restated, not a new one, and duplicates
    -- would make "has this been consumed?" ambiguous.
    UNIQUE (project_id, canonical_path, scope)
) STRICT;

CREATE INDEX repository_open_approvals_by_project_path
    ON repository_open_approvals (project_id, canonical_path);

-- Consumption is recorded rather than counted by mutating the grant, so a
-- replay attempt is visible as a second row that was refused rather than as an
-- absence.
CREATE TABLE repository_open_approval_consumptions (
    id TEXT PRIMARY KEY CHECK (length(id) BETWEEN 8 AND 64),
    approval_id TEXT NOT NULL REFERENCES repository_open_approvals(id),
    -- The repository the open produced, so a repository in this database can be
    -- traced back to the exact grant that admitted its directory.
    repository_id TEXT NOT NULL REFERENCES repositories(id),
    consumed_at_unix_micros INTEGER NOT NULL CHECK (consumed_at_unix_micros >= 0),
    -- Re-opening the same repository through the same grant is one decision
    -- recorded once, so this is idempotent rather than an append-per-attempt.
    --
    -- It is deliberately NOT UNIQUE(approval_id) alone. That would enforce
    -- single-use in the schema but would also break 'persistent', which exists
    -- to admit a path more than once -- a constraint that makes one scope
    -- correct by making the other impossible is the wrong constraint. The
    -- single-use rule is enforced in the consuming transaction instead, which
    -- is sound here because SQLite serializes writers: there is no second
    -- writer to race with, and the check and the insert are in one transaction.
    UNIQUE (approval_id, repository_id)
) STRICT;

CREATE INDEX repository_open_approval_consumptions_by_repository
    ON repository_open_approval_consumptions (repository_id);
