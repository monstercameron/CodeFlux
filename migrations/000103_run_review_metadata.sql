-- Run review metadata (operator directive 2026-08-23): every retained
-- ladder root's database describes its own run for later review -- a
-- friendly name, the exact prompt, the operator's identity, the harness
-- revision, and the launch configuration. Key/value so review needs no
-- schema change per new fact; values are redacted-safe text.
CREATE TABLE run_review_metadata (
    key TEXT PRIMARY KEY CHECK (length(key) BETWEEN 1 AND 120),
    value_redacted TEXT NOT NULL CHECK (length(CAST(value_redacted AS BLOB)) <= 16384),
    created_at_unix_micros INTEGER NOT NULL CHECK (created_at_unix_micros >= 0)
) STRICT;
