-- AUDIT-019 (M12-051, M12-052, M12-G04). A durable, immutable record of
-- exactly what recovery action was taken after a provider logical request's
-- retry budget was exhausted, and exactly which provider/model identity it
-- moved from and to.
--
-- Retry-exhaustion pauses a logical request (provider_logical_requests.state
-- = 'retry-exhausted') without recording what happens next: retry, resume
-- from a checkpoint, or an explicit provider/model switch. This table is
-- that next fact. It never mutates provider_logical_requests itself -- a
-- retry or resume starts a fresh logical request, which is planned the
-- ordinary way through PlanProviderLogicalRequest; this row is only the
-- authority trail explaining why.
--
-- The two shape triggers below are the structural half of "no adapter
-- fallback silently changes provider or model": a switch row that carries no
-- decision id, or whose from/to identity does not actually differ, is
-- rejected by the database itself, not merely by application code that a
-- future caller could bypass. Symmetrically, a retry or resume that claims a
-- different to-identity than it started from, or smuggles in a decision id
-- meant only for a switch, is rejected the same way.
CREATE TABLE provider_recovery_decisions (
    id TEXT PRIMARY KEY CHECK (length(id) BETWEEN 1 AND 255),
    request_id TEXT NOT NULL CHECK (length(request_id) BETWEEN 1 AND 255)
        REFERENCES provider_logical_requests(id),
    action TEXT NOT NULL CHECK (action IN ('retry', 'resume', 'switch-provider')),
    -- Only a switch carries a decision id: it is the explicit-authority
    -- record ValidateProviderSwitch requires. Retry and resume are the same
    -- identity continuing, not a new authority decision.
    decision_id TEXT CHECK (decision_id IS NULL OR length(decision_id) BETWEEN 1 AND 255),
    from_provider_id TEXT NOT NULL REFERENCES providers(id),
    from_adapter_name TEXT NOT NULL CHECK (length(from_adapter_name) BETWEEN 1 AND 255),
    from_adapter_version TEXT NOT NULL CHECK (length(from_adapter_version) BETWEEN 1 AND 255),
    from_provider_version TEXT NOT NULL CHECK (length(from_provider_version) BETWEEN 1 AND 255),
    from_model_identifier TEXT NOT NULL CHECK (length(from_model_identifier) BETWEEN 1 AND 255),
    from_model_version TEXT NOT NULL CHECK (length(from_model_version) BETWEEN 1 AND 255),
    to_provider_id TEXT NOT NULL REFERENCES providers(id),
    to_adapter_name TEXT NOT NULL CHECK (length(to_adapter_name) BETWEEN 1 AND 255),
    to_adapter_version TEXT NOT NULL CHECK (length(to_adapter_version) BETWEEN 1 AND 255),
    to_provider_version TEXT NOT NULL CHECK (length(to_provider_version) BETWEEN 1 AND 255),
    to_model_identifier TEXT NOT NULL CHECK (length(to_model_identifier) BETWEEN 1 AND 255),
    to_model_version TEXT NOT NULL CHECK (length(to_model_version) BETWEEN 1 AND 255),
    idempotency_key TEXT NOT NULL CHECK (length(idempotency_key) BETWEEN 1 AND 255),
    created_at_unix_micros INTEGER NOT NULL CHECK (created_at_unix_micros >= 0),
    UNIQUE (request_id, idempotency_key)
) STRICT;

CREATE INDEX provider_recovery_decisions_request_idx
    ON provider_recovery_decisions (request_id, created_at_unix_micros);

CREATE TRIGGER provider_recovery_decisions_switch_shape
BEFORE INSERT ON provider_recovery_decisions
WHEN NEW.action = 'switch-provider' AND (
    NEW.decision_id IS NULL
    OR (
        NEW.from_provider_id = NEW.to_provider_id
        AND NEW.from_adapter_name = NEW.to_adapter_name
        AND NEW.from_adapter_version = NEW.to_adapter_version
        AND NEW.from_provider_version = NEW.to_provider_version
        AND NEW.from_model_identifier = NEW.to_model_identifier
        AND NEW.from_model_version = NEW.to_model_version
    )
)
BEGIN
    SELECT RAISE(ABORT,
        'provider recovery decision switch must carry a decision id and an identity that actually differs');
END;

CREATE TRIGGER provider_recovery_decisions_same_identity_shape
BEFORE INSERT ON provider_recovery_decisions
WHEN NEW.action IN ('retry', 'resume') AND (
    NEW.decision_id IS NOT NULL
    OR NOT (
        NEW.from_provider_id = NEW.to_provider_id
        AND NEW.from_adapter_name = NEW.to_adapter_name
        AND NEW.from_adapter_version = NEW.to_adapter_version
        AND NEW.from_provider_version = NEW.to_provider_version
        AND NEW.from_model_identifier = NEW.to_model_identifier
        AND NEW.from_model_version = NEW.to_model_version
    )
)
BEGIN
    SELECT RAISE(ABORT,
        'provider recovery decision retry/resume must keep the same identity and carry no switch decision id');
END;

-- The decision this row records must describe a request that had actually
-- exhausted its retry budget when the decision was made. This is checked
-- against the request's CURRENT state rather than a captured one, which is
-- deliberate: retry-exhausted is terminal for provider_logical_requests (see
-- providerLogicalTransitionAllowed), so a row can only ever be inserted while
-- the request it names is still sitting in that state, and never again once
-- a later decision or request has moved past it.
CREATE TRIGGER provider_recovery_decisions_request_was_exhausted
BEFORE INSERT ON provider_recovery_decisions
WHEN NOT EXISTS (
    SELECT 1 FROM provider_logical_requests
    WHERE provider_logical_requests.id = NEW.request_id
      AND provider_logical_requests.state = 'retry-exhausted'
)
BEGIN
    SELECT RAISE(ABORT,
        'provider recovery decision request is not retry-exhausted');
END;

CREATE TRIGGER provider_recovery_decisions_immutable_update
BEFORE UPDATE ON provider_recovery_decisions
BEGIN
    SELECT RAISE(ABORT, 'provider recovery decisions are immutable');
END;

CREATE TRIGGER provider_recovery_decisions_immutable_delete
BEFORE DELETE ON provider_recovery_decisions
BEGIN
    SELECT RAISE(ABORT, 'provider recovery decisions are immutable');
END;
