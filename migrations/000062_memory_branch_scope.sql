-- MEM-050: branch scoping for memory artifacts.
--
-- Runs execute in worktrees on branches, and RevisionBinding
-- (internal/domain/memory.go:486) names COMMITS with no branch concept. So a
-- fact extracted on a feature branch is bound to a commit that may never reach
-- the default branch, and until now it was visible to every run in the project
-- regardless.
--
-- THE RULE: extract at acceptance, scope until merge.
--
-- Acceptance is the human decision and the right capture trigger -- merge may
-- never happen, and waiting for it would mean a rejected-then-abandoned branch
-- teaches nothing even when a person accepted the work. But until the binding
-- commit is an ancestor of the default branch, the fact describes a world only
-- that branch is in.
--
-- WHY A COLUMN RATHER THAN AN ANCESTRY CHECK
--
-- The semantically pure test is "is the binding commit an ancestor of this
-- run's revision", which is a git call on the retrieval path for every
-- candidate. Recording the scope at extraction turns that into an indexed
-- string comparison, and the one event that changes the answer -- a merge -- is
-- something the system already observes.
--
-- Existing rows default to `default` scope. Every artifact in the store was
-- extracted before branch scoping existed and has been visible project-wide
-- since it was minted; narrowing them retroactively would hide memory that runs
-- have already been using, which is a bigger change than this migration should
-- make silently.

ALTER TABLE memory_artifacts ADD COLUMN binding_scope TEXT NOT NULL DEFAULT 'default';
ALTER TABLE memory_artifacts ADD COLUMN binding_branch TEXT;

-- The retrieval predicate reads (project, scope, branch): a run sees
-- default-scoped memory plus whatever its own branch produced.
CREATE INDEX memory_artifacts_by_branch_scope
    ON memory_artifacts(project_id, binding_scope, binding_branch);

-- A branch-scoped artifact names its branch; a default-scoped one must not,
-- because a default-scoped row carrying a branch name is ambiguous about which
-- of the two facts it is asserting.
CREATE TRIGGER memory_artifacts_branch_scope_shape_insert
BEFORE INSERT ON memory_artifacts
WHEN (NEW.binding_scope = 'branch') != (NEW.binding_branch IS NOT NULL)
   OR NEW.binding_scope NOT IN ('branch', 'default')
BEGIN SELECT RAISE(ABORT, 'a branch-scoped memory artifact names its branch and a default-scoped one does not'); END;

CREATE TRIGGER memory_artifacts_branch_scope_shape_update
BEFORE UPDATE ON memory_artifacts
WHEN (NEW.binding_scope = 'branch') != (NEW.binding_branch IS NOT NULL)
   OR NEW.binding_scope NOT IN ('branch', 'default')
BEGIN SELECT RAISE(ABORT, 'a branch-scoped memory artifact names its branch and a default-scoped one does not'); END;

-- Scope widens on merge and never narrows. A fact that reached the default
-- branch describes the world every run is in, and pushing it back to
-- branch-scope would hide it from runs that can legitimately use it -- with no
-- event to justify the change, since nothing un-merges a commit.
CREATE TRIGGER memory_artifacts_branch_scope_widens_only
BEFORE UPDATE OF binding_scope ON memory_artifacts
WHEN OLD.binding_scope = 'default' AND NEW.binding_scope = 'branch'
BEGIN SELECT RAISE(ABORT, 'memory artifact branch scope widens on merge and never narrows'); END;
