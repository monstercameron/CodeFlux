-- Separate content identity from per-task attribution (FE-006e).
--
-- RecordProducedArtifact dedupes on (project_id, content_hash) and returns the
-- existing row unchanged, so the row keeps the task_id of whichever task
-- recorded those bytes first. A later task that produces byte-identical
-- content gets no row of its own, and a task-scoped listing built on
-- artifacts.task_id therefore omits a file that task genuinely wrote. On a
-- project where many similar programs are produced across tasks -- the ladder
-- fixture named throughout FE-006 -- that is the common case, not the edge
-- case.
--
-- The fix already named in FE-006e's own filing is a join table: one immutable
-- content row in `artifacts`, unchanged, and one per-task record of which
-- content that task produced at which path. `artifact_task_attributions` is
-- that record. It carries its own repository_relative_path because a second
-- task recording identical bytes at a different path is exactly the case the
-- shared content row cannot represent -- the path is per-task, the bytes are
-- not.
--
-- `artifacts.task_id` and `artifacts.repository_relative_path` are left in
-- place rather than dropped. They still answer "which task recorded this
-- content first" and "what was the first path recorded for it", which is what
-- ListProjectSourceArtifactsExcludingTask and the task-independent
-- GetArtifactContent read need and continue to read unchanged. Task-scoped
-- reads (ListTaskArtifacts, ListTaskArtifactMetadataPage,
-- GetTaskArtifactContent) move to the join table so they answer for the task
-- that produced the content, not only the task that produced it first.
--
-- The backfill is additive, not a rewrite: every artifacts row already
-- carrying a task_id gets exactly one attribution row copied from its own
-- columns, so existing single-task data reads identically through the new
-- join as it did through the old direct query. Rows with no task_id (an
-- artifact recorded outside any task) get no attribution row, matching that
-- they were never visible to a task-scoped read before this migration either.
--
-- What this migration does not and cannot do: repair attribution for bytes a
-- second task produced before this migration existed. If task B recorded
-- content identical to task A's before this schema existed, only task A's
-- attribution survived in artifacts.task_id, and nothing recorded that task B
-- ever produced that content -- the fact was never captured, so there is
-- nothing to backfill it from. A task-scoped listing for task B, for an
-- artifact recorded before this migration, can still be incomplete for that
-- reason. Every artifact recorded from this migration forward gets its own
-- task's attribution regardless of whether the content was already stored.
CREATE TABLE artifact_task_attributions (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    artifact_id TEXT NOT NULL REFERENCES artifacts(id),
    task_id TEXT NOT NULL REFERENCES tasks(id),
    repository_relative_path TEXT
        CHECK (
            repository_relative_path IS NULL OR
            length(repository_relative_path) BETWEEN 1 AND 4096
        ),
    created_at_unix_micros INTEGER NOT NULL CHECK (created_at_unix_micros >= 0),
    UNIQUE (task_id, artifact_id)
) STRICT;

CREATE INDEX artifact_task_attributions_by_task
    ON artifact_task_attributions (task_id, created_at_unix_micros DESC, artifact_id DESC);

CREATE INDEX artifact_task_attributions_by_artifact
    ON artifact_task_attributions (artifact_id);

INSERT INTO artifact_task_attributions (
    artifact_id, task_id, repository_relative_path, created_at_unix_micros
)
SELECT id, task_id, repository_relative_path, created_at_unix_micros
FROM artifacts
WHERE task_id IS NOT NULL;
