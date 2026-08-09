-- Bind preventive knowledge to a stable classifier key independently of the
-- current sentence used to express it. The history is append-only: repeated
-- observations reconfirm one memory revision, while a revised formulation
-- points the next ordinal at a new revision and explicitly supersedes the old
-- key observation.

CREATE TABLE project_lesson_key_observations (
    id TEXT PRIMARY KEY CHECK (length(id) BETWEEN 1 AND 255),
    project_id TEXT NOT NULL REFERENCES projects(id),
    lesson_key TEXT NOT NULL CHECK (length(lesson_key) BETWEEN 1 AND 255),
    memory_revision_id TEXT NOT NULL REFERENCES memory_artifact_revisions(id),
    classifier_version TEXT NOT NULL CHECK (length(classifier_version) BETWEEN 1 AND 64),
    statement_hash TEXT NOT NULL CHECK (
        length(statement_hash) = 64 AND statement_hash NOT GLOB '*[^0-9a-f]*'
    ),
    task_id TEXT NOT NULL REFERENCES tasks(id),
    action TEXT NOT NULL CHECK (action IN ('created','reconfirmed','reformulated')),
    ordinal INTEGER NOT NULL CHECK (ordinal >= 1),
    supersedes_observation_id TEXT REFERENCES project_lesson_key_observations(id),
    created_at_unix_micros INTEGER NOT NULL CHECK (created_at_unix_micros >= 0),
    UNIQUE (project_id, lesson_key, ordinal),
    UNIQUE (supersedes_observation_id),
    CHECK ((ordinal = 1) = (supersedes_observation_id IS NULL))
);

CREATE INDEX project_lesson_key_observations_latest
    ON project_lesson_key_observations(project_id, lesson_key, ordinal DESC);

CREATE TRIGGER project_lesson_key_observations_immutable
BEFORE UPDATE ON project_lesson_key_observations
BEGIN
    SELECT RAISE(ABORT, 'project lesson key observations are immutable');
END;
