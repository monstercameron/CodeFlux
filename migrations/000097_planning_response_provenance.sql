-- PIPE-139dr. A planning phase turn's dispatch routing (model_identifier,
-- producer_provider, turn_source) says which model/provider the coordinator
-- ROUTED a turn to. It says nothing about whether the response actually
-- came from one live provider call or was replayed from a prior capture,
-- what provider request or capture the response is bound to, or which
-- model identity the response itself claimed to be from. This table
-- persists that response provenance separately, so dispatch routing can
-- never be read as a response claim it never made.
CREATE TABLE planning_response_provenance (
    id TEXT PRIMARY KEY CHECK (length(id) BETWEEN 1 AND 255),
    phase_turn_id TEXT NOT NULL UNIQUE CHECK (length(phase_turn_id) BETWEEN 1 AND 255)
        REFERENCES planning_phase_turns(id),
    graph_id TEXT NOT NULL CHECK (length(graph_id) BETWEEN 1 AND 255)
        REFERENCES planning_graphs(id),
    dispatch_kind TEXT NOT NULL CHECK (dispatch_kind IN ('live-provider', 'replay')),
    provider_request_id TEXT CHECK (
        provider_request_id IS NULL OR length(provider_request_id) BETWEEN 1 AND 255
    ),
    capture_of_id TEXT CHECK (
        capture_of_id IS NULL OR length(capture_of_id) BETWEEN 1 AND 255
    ) REFERENCES planning_response_provenance(id),
    response_model_identifier TEXT NOT NULL CHECK (
        length(response_model_identifier) BETWEEN 1 AND 255
    ),
    recorded_at_unix_micros INTEGER NOT NULL CHECK (recorded_at_unix_micros >= 0)
) STRICT;

-- A live-provider row must carry the exact provider request it came from
-- and cite no prior capture; a replay must cite the exact prior capture it
-- replays and carry no fresh provider request of its own -- a replay is by
-- definition not a new call to the provider.
CREATE TRIGGER planning_response_provenance_dispatch_shape
BEFORE INSERT ON planning_response_provenance
WHEN (NEW.dispatch_kind = 'live-provider' AND (
        NEW.provider_request_id IS NULL OR NEW.capture_of_id IS NOT NULL
      ))
  OR (NEW.dispatch_kind = 'replay' AND (
        NEW.capture_of_id IS NULL OR NEW.provider_request_id IS NOT NULL
      ))
BEGIN
    SELECT RAISE(ABORT, 'planning response provenance dispatch shape is invalid for its kind');
END;

-- A replay must claim the same response model identity its captured row
-- actually recorded. A replay that claims a different model responded than
-- what was actually captured is a fabricated provenance chain, not a
-- legitimate replay, and is rejected rather than persisted.
CREATE TRIGGER planning_response_provenance_replay_model_matches_capture
BEFORE INSERT ON planning_response_provenance
WHEN NEW.dispatch_kind = 'replay' AND NEW.capture_of_id IS NOT NULL AND EXISTS (
    SELECT 1 FROM planning_response_provenance AS captured
    WHERE captured.id = NEW.capture_of_id
      AND captured.response_model_identifier <> NEW.response_model_identifier
)
BEGIN
    SELECT RAISE(ABORT, 'planning response provenance replay model identity mismatches its capture');
END;

-- A replay must cite a capture that is itself a live-provider row (chained
-- replays would let a fabricated model claim propagate through captures
-- that were never actually observed from a provider).
CREATE TRIGGER planning_response_provenance_replay_captures_live_only
BEFORE INSERT ON planning_response_provenance
WHEN NEW.dispatch_kind = 'replay' AND NEW.capture_of_id IS NOT NULL AND NOT EXISTS (
    SELECT 1 FROM planning_response_provenance AS captured
    WHERE captured.id = NEW.capture_of_id AND captured.dispatch_kind = 'live-provider'
)
BEGIN
    SELECT RAISE(ABORT, 'planning response provenance replay does not cite a live-provider capture');
END;

-- The provenance row must describe the turn it names: the turn must exist
-- in the same graph this row claims.
CREATE TRIGGER planning_response_provenance_turn_graph_consistency
BEFORE INSERT ON planning_response_provenance
WHEN NOT EXISTS (
    SELECT 1 FROM planning_phase_turns
    WHERE planning_phase_turns.id = NEW.phase_turn_id
      AND planning_phase_turns.graph_id = NEW.graph_id
)
BEGIN
    SELECT RAISE(ABORT, 'planning response provenance graph does not match its turn');
END;

CREATE TRIGGER planning_response_provenance_immutable_update
BEFORE UPDATE ON planning_response_provenance
BEGIN
    SELECT RAISE(ABORT, 'planning response provenance is immutable');
END;

CREATE TRIGGER planning_response_provenance_immutable_delete
BEFORE DELETE ON planning_response_provenance
BEGIN
    SELECT RAISE(ABORT, 'planning response provenance is immutable');
END;
