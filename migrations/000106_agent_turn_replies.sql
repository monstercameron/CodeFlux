-- PIPE-168c. The coding-turn reply, durably and redacted.
--
-- WHAT WAS MISSING. Planning turns have carried their full redacted prompt,
-- schema and reply since 000058 (planning_phase_turns). Coding turns carried
-- a prompt PROJECTION (000049) and, for the reply, a summary line plus a
-- content hash in provider_attempt_evidence. So a run could prove WHAT its
-- coding replies hashed to and never show what they said. Rung 6 is the
-- demonstration: 380 coding rounds, 310 evidence rows, and not one recoverable
-- reply body. Every fine-tuning pair a coding loop could offer was
-- prompt -> summary, which trains nothing.
--
-- WHY A SIBLING TABLE RATHER THAN A NEW provider_attempt_evidence KIND. Two
-- reasons, both about what the existing columns already mean.
--
--   provider_attempt_evidence.summary_redacted is bounded at 4096 and is a
--   SUMMARY by contract -- "redacted terminal model response observed" is a
--   representative value. Widening it to hold reply bodies would silently
--   change what that column means for every reader already treating it as a
--   summary, and a 4096 bound cannot hold a reply anyway.
--
--   That table is keyed by attempt_id: the PROVIDER attempt. A reply belongs
--   to a model TURN. One provider attempt can carry retries, and the retry is
--   not the unit anybody wants to fine-tune on.
--
-- WHY NOT KEYED BY (task, run, round). Because round is not unique. The round
-- counter restarts within a run: rung 6 has round 1 appearing 213 times, once
-- per attempt, and agent_prompt_projections carries no attempt column to
-- separate them. model_request_id IS unique per turn -- the agent loop refuses
-- a turn whose model request identity was reused -- so it is the key here, and
-- carrying it also gives a reader the join to provider_request_attempts that
-- the projections table cannot offer.
--
-- REDACTION. reply_redacted holds bytes that crossed redact.Pipeline at
-- BoundaryPromptPersistence before being handed here, for the reason
-- internal/planning/authority_firewall.go already states about prompts: a
-- model's own output is untrusted data, and it can contain a credential-shaped
-- string the model typed into a field it should not have. reply_sha256 is over
-- those redacted bytes, not over the raw reply, so the hash attests exactly
-- what this row holds.
--
-- BACKFILL IS IMPOSSIBLE. Every run that finished before this migration has no
-- reply body and can never have one: the bytes were never written down. Rows
-- are absent for those runs rather than synthesized, and any reader that
-- reports on them must say "not captured", never "empty".
CREATE TABLE agent_turn_replies (
    id TEXT PRIMARY KEY CHECK (length(id) BETWEEN 1 AND 255),
    task_id TEXT NOT NULL REFERENCES tasks(id),
    run_id TEXT NOT NULL REFERENCES runs(id),
    -- Kept for ordering and for pairing with agent_prompt_projections, which
    -- is keyed the same way. Not unique, for the reason in the header.
    round INTEGER NOT NULL CHECK (round >= 1),
    model_request_id TEXT NOT NULL CHECK (
        length(model_request_id) BETWEEN 1 AND 255
    ),
    model_identifier TEXT NOT NULL CHECK (
        length(model_identifier) BETWEEN 1 AND 255
    ),
    -- Over the redacted bytes as they were produced, BEFORE any truncation to
    -- fit the column bound. A truncated row therefore still attests the whole
    -- redacted reply, and reply_bytes says how much of it is here.
    reply_sha256 TEXT NOT NULL CHECK (
        length(reply_sha256) = 64
        AND reply_sha256 NOT GLOB '*[^0-9a-f]*'
    ),
    reply_bytes INTEGER NOT NULL CHECK (reply_bytes >= 0),
    -- 64 KiB. The largest coding-turn reply observed across rung 6's 310
    -- recorded turns is 13,051 bytes and the mean is 2,466, so this holds the
    -- worst case five times over while capping what one pathological turn can
    -- contribute to a run's database.
    reply_redacted TEXT NOT NULL CHECK (
        length(CAST(reply_redacted AS BLOB)) <= 65536
    ),
    -- Set when the redacted reply was longer than the bound. The row then
    -- holds a prefix, and says so, rather than appearing to be a whole reply.
    truncated INTEGER NOT NULL CHECK (truncated IN (0, 1)),
    created_at_unix_micros INTEGER NOT NULL CHECK (
        created_at_unix_micros >= 0
    ),
    -- Both directions, so a row cannot misdescribe itself either way: a
    -- truncated row must hold less than the whole it names, and an
    -- untruncated row's byte count must be exactly what it holds. Without the
    -- second, a future writer could store a prefix with truncated = 0 and the
    -- schema would accept a row that silently under-reports what the model
    -- said, which is the failure this whole table exists to end.
    CHECK (truncated = 0 OR reply_bytes > length(CAST(reply_redacted AS BLOB))),
    CHECK (truncated = 1 OR reply_bytes = length(CAST(reply_redacted AS BLOB))),
    UNIQUE (model_request_id)
) STRICT;

CREATE INDEX agent_turn_replies_by_run
    ON agent_turn_replies (task_id, run_id, round, id);
