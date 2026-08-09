-- AUDIT-005b: explicit tombstone-then-purge authority for project and thread
-- lineages. This record deliberately has no foreign key to its target: the
-- authorization and outcome must remain after successful erasure.

CREATE TABLE user_data_deletions (
    id TEXT PRIMARY KEY CHECK (length(id) BETWEEN 1 AND 255),
    target_kind TEXT NOT NULL CHECK (target_kind IN ('project', 'thread')),
    target_id TEXT NOT NULL CHECK (length(target_id) BETWEEN 1 AND 255),
    confirmation_sha256 TEXT NOT NULL CHECK (
        length(confirmation_sha256) = 64 AND
        confirmation_sha256 NOT GLOB '*[^0-9a-f]*'
    ),
    reason_redacted TEXT NOT NULL CHECK (length(reason_redacted) BETWEEN 1 AND 2048),
    requested_at_unix_micros INTEGER NOT NULL CHECK (requested_at_unix_micros >= 0),
    tombstoned_at_unix_micros INTEGER NOT NULL CHECK (
        tombstoned_at_unix_micros >= requested_at_unix_micros
    ),
    purged_at_unix_micros INTEGER CHECK (
        purged_at_unix_micros IS NULL OR
        purged_at_unix_micros >= tombstoned_at_unix_micros
    ),
    UNIQUE (target_kind, target_id)
) STRICT;

CREATE TRIGGER user_data_deletions_identity_immutable
BEFORE UPDATE ON user_data_deletions
WHEN NEW.id != OLD.id
  OR NEW.target_kind != OLD.target_kind
  OR NEW.target_id != OLD.target_id
  OR NEW.confirmation_sha256 != OLD.confirmation_sha256
  OR NEW.reason_redacted != OLD.reason_redacted
  OR NEW.requested_at_unix_micros != OLD.requested_at_unix_micros
  OR NEW.tombstoned_at_unix_micros != OLD.tombstoned_at_unix_micros
  OR OLD.purged_at_unix_micros IS NOT NULL
BEGIN
    SELECT RAISE(ABORT, 'user-data deletion authority is immutable');
END;

CREATE TRIGGER user_data_deletions_reject_delete
BEFORE DELETE ON user_data_deletions
BEGIN
    SELECT RAISE(ABORT, 'user-data deletion evidence is immutable');
END;
