-- R36-SPINE-011. A provider adapter's general capability revision
-- (provider_configuration_revisions.capabilities_json) says what the
-- adapter is capable of in general. It does not say what ONE specific
-- invocation actually had: a structured planning call may run over the same
-- adapter as an ordinary tool-bearing turn while carrying no tools at all,
-- and today nothing records that distinction per invocation. This table adds
-- exactly that: one immutable row per provider_logical_requests row, stating
-- whether tools were actually approved for that one invocation and, when
-- they were, the exact approved tool set -- never the adapter's general
-- capability standing in for what this call actually had.
--
-- A LEAF table: nothing references it by foreign key. It is 1:1 with
-- provider_logical_requests (PRIMARY KEY doubles as the foreign key), so an
-- ordinary forward migration is enough; no CHECK-rebuild recipe is needed.
CREATE TABLE provider_invocation_capabilities (
    logical_request_id TEXT PRIMARY KEY
        REFERENCES provider_logical_requests(id),
    tools_approved INTEGER NOT NULL CHECK (tools_approved IN (0, 1)),
    approved_tool_names_json TEXT CHECK (
        approved_tool_names_json IS NULL
        OR (
            length(approved_tool_names_json) BETWEEN 2 AND 16384
            AND json_valid(approved_tool_names_json)
        )
    ),
    recorded_at_unix_micros INTEGER NOT NULL CHECK (
        recorded_at_unix_micros >= 0
    ),
    -- A structured planning call recording tools=false must never carry an
    -- approved-tool list, and a tool-bearing call recording tools=true must
    -- always name the exact set it actually had -- never a blank standing in
    -- for "we did not look" in either direction.
    CHECK (
        (tools_approved = 0 AND approved_tool_names_json IS NULL)
        OR
        (tools_approved = 1 AND approved_tool_names_json IS NOT NULL)
    )
) STRICT, WITHOUT ROWID;

CREATE TRIGGER provider_invocation_capabilities_immutable_update
BEFORE UPDATE ON provider_invocation_capabilities
BEGIN
    SELECT RAISE(ABORT, 'provider invocation capabilities are immutable');
END;

CREATE TRIGGER provider_invocation_capabilities_immutable_delete
BEFORE DELETE ON provider_invocation_capabilities
BEGIN
    SELECT RAISE(ABORT, 'provider invocation capabilities are immutable');
END;
