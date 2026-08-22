-- Give every gate failure a stable, durable identity (PIPE-143).
--
-- Before this table existed, a gate failure was a stage row's
-- detail_redacted string: prose written for a person, regenerated fresh by
-- every attempt. Two attempts hitting the same underlying defect produced
-- two different sentences (a changed line number, a changed count), and
-- nothing said they were the same failure; two different defects that
-- happened to render the same sentence looked identical. Neither is
-- trackable, which is what docs/plan.md §22's rule about "a required
-- obligation disappears" needs: something has to still be there, under a
-- name that does not change, for its absence to be detectable at all.
--
-- The identity (see internal/storage/gate_failure_obligation_repository.go's
-- NewGateFailureIdentity) is derived from the task, the stage, and a cause
-- code -- deliberately never from the attempt and never from the free-text
-- detail. The same underlying failure recurring in a later attempt raises
-- the same identity; a different cause, even one that happens to render an
-- identical detail string, raises a different one.
--
-- Rows are scoped per attempt, like proof_obligations (migration 34): a
-- failure raised on attempt 3 is a fact about attempt 3, and whether it also
-- held on attempts 1 and 2 is answered by whether those attempts raised the
-- same identity, not by one row migrating between them. What is required
-- reading is present. What is required and stops being either open or
-- discharged has disappeared, and that comparison is exactly what §22 needs
-- something to detect with.

CREATE TABLE gate_failure_obligations (
    id TEXT PRIMARY KEY CHECK (length(id) BETWEEN 8 AND 200),
    task_id TEXT NOT NULL REFERENCES tasks(id),
    attempt INTEGER NOT NULL CHECK (attempt >= 1),
    -- The stable, attempt-independent identity. Part of the primary key's
    -- uniqueness rather than the whole of it: the same identity recurs, one
    -- row per attempt it recurs in, which is what lets a reader compare
    -- attempt N against attempt N+1 for this exact identity.
    identity TEXT NOT NULL CHECK (length(identity) BETWEEN 8 AND 128),
    stage INTEGER NOT NULL CHECK (stage BETWEEN 1 AND 64),
    -- What kind of failure this is, distinct from the prose in
    -- detail_redacted. Part of what the identity is derived from; two
    -- failures in the same stage with different causes are different
    -- obligations even if their detail text happens to match.
    cause TEXT NOT NULL CHECK (length(cause) BETWEEN 1 AND 256),
    detail_redacted TEXT NOT NULL CHECK (
        length(detail_redacted) BETWEEN 0 AND 4096
    ),
    -- open: the gate failed and nothing has since established it holds.
    -- discharged: a later attempt's stage held, resolving it.
    state TEXT NOT NULL CHECK (state IN ('open', 'discharged')),
    discharged_detail_redacted TEXT CHECK (
        discharged_detail_redacted IS NULL
        OR length(discharged_detail_redacted) <= 2048
    ),
    raised_at_unix_micros INTEGER NOT NULL CHECK (raised_at_unix_micros >= 0),
    settled_at_unix_micros INTEGER CHECK (
        settled_at_unix_micros IS NULL
        OR settled_at_unix_micros >= raised_at_unix_micros
    ),
    CHECK (
        (state = 'discharged') = (settled_at_unix_micros IS NOT NULL)
    ),
    UNIQUE (task_id, attempt, identity)
) STRICT;

CREATE INDEX gate_failure_obligations_by_identity
    ON gate_failure_obligations (task_id, identity, attempt);

CREATE INDEX gate_failure_obligations_by_task_attempt
    ON gate_failure_obligations (task_id, attempt, state);
