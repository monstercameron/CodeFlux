package storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

// Dispatch kinds a planning response provenance row may declare
// (PIPE-139dr). A phase turn's dispatch ROUTING (model_identifier,
// producer_provider, turn_source) says which model/provider the coordinator
// routed the turn to; it says nothing about whether the actual response
// came from a fresh live provider call or was replayed from a prior
// capture. This is that separate, response-side axis.
const (
	PlanningResponseDispatchLiveProvider = "live-provider"
	PlanningResponseDispatchReplay       = "replay"
)

// PlanningResponseProvenance is one planning phase turn's typed response
// provenance: whether the response came from a live provider call or a
// replay, the exact provider request or capture identity it is bound to,
// and the response model identity the provider (or the capture being
// replayed) actually reported.
type PlanningResponseProvenance struct {
	ID                      string
	PhaseTurnID             string
	GraphID                 string
	DispatchKind            string
	ProviderRequestID       string
	CaptureOfID             string
	ResponseModelIdentifier string
	RecordedAt              time.Time
}

// RecordPlanningResponseProvenance declares one immutable typed response
// provenance row for an already-dispatched planning phase turn.
type RecordPlanningResponseProvenance struct {
	ID                      string
	PhaseTurnID             string
	GraphID                 string
	DispatchKind            string
	ProviderRequestID       string
	CaptureOfID             string
	ResponseModelIdentifier string
}

func validPlanningResponseDispatchKind(kind string) bool {
	return kind == PlanningResponseDispatchLiveProvider || kind == PlanningResponseDispatchReplay
}

func validatePlanningResponseProvenance(input RecordPlanningResponseProvenance) error {
	if strings.TrimSpace(input.ID) == "" || len(input.ID) > 255 {
		return errors.New("planning response provenance ID is invalid")
	}
	if strings.TrimSpace(input.PhaseTurnID) == "" || len(input.PhaseTurnID) > 255 {
		return errors.New("planning response provenance phase turn ID is invalid")
	}
	if strings.TrimSpace(input.GraphID) == "" || len(input.GraphID) > 255 {
		return errors.New("planning response provenance graph ID is invalid")
	}
	if !validPlanningResponseDispatchKind(input.DispatchKind) {
		return fmt.Errorf("planning response provenance dispatch kind %q is not declared", input.DispatchKind)
	}
	if strings.TrimSpace(input.ResponseModelIdentifier) == "" || len(input.ResponseModelIdentifier) > 255 {
		return errors.New("planning response provenance response model identifier is invalid")
	}
	// The dispatch-shape trigger is the schema's authority for this; mirror
	// it so a caller gets a typed Go error rather than a bare SQLite
	// constraint failure on the common misuse.
	switch input.DispatchKind {
	case PlanningResponseDispatchLiveProvider:
		if input.ProviderRequestID == "" || input.CaptureOfID != "" {
			return errors.New("a live-provider response must name its provider request and cite no capture")
		}
	case PlanningResponseDispatchReplay:
		if input.CaptureOfID == "" || input.ProviderRequestID != "" {
			return errors.New("a replay response must cite the capture it replays and carry no fresh provider request")
		}
	}
	return nil
}

func nullablePlanningProvenanceText(value string) any {
	if value == "" {
		return nil
	}
	return value
}

// recordPlanningResponseProvenanceTx inserts one response provenance row
// inside an already-open transaction, so a caller that dispatches or
// accepts a planning phase turn can persist its response provenance in the
// SAME transaction as that mutation. Until that call site is wired in (see
// RecordPlanningResponseProvenance below), no production path calls this.
func recordPlanningResponseProvenanceTx(
	ctx context.Context,
	transaction *Transaction,
	input RecordPlanningResponseProvenance,
	micros int64,
) error {
	if err := validatePlanningResponseProvenance(input); err != nil {
		return err
	}
	if _, err := transaction.sql.ExecContext(ctx,
		`INSERT INTO planning_response_provenance (
			id, phase_turn_id, graph_id, dispatch_kind, provider_request_id,
			capture_of_id, response_model_identifier, recorded_at_unix_micros
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		input.ID, input.PhaseTurnID, input.GraphID, input.DispatchKind,
		nullablePlanningProvenanceText(input.ProviderRequestID),
		nullablePlanningProvenanceText(input.CaptureOfID),
		input.ResponseModelIdentifier, micros,
	); err != nil {
		return repositoryWriteError("record planning response provenance", err)
	}
	return nil
}

// RecordPlanningResponseProvenance persists one immutable typed response
// provenance row in its own transaction.
//
// Wiring a call to recordPlanningResponseProvenanceTx into the SAME
// transaction as RecordPlanningPhaseDispatch/RecordPlanningPhaseResponse in
// internal/storage/planning_graph_repository.go is out of scope for this
// change (that file is excluded); this type and its table are the seam that
// integration is meant to use.
func (repositories *Repositories) RecordPlanningResponseProvenance(
	ctx context.Context,
	input RecordPlanningResponseProvenance,
) error {
	if err := validatePlanningResponseProvenance(input); err != nil {
		return err
	}
	_, micros := repositories.timestamp()
	return repositories.database.RunInTransaction(ctx, func(transaction *Transaction) error {
		return recordPlanningResponseProvenanceTx(ctx, transaction, input, micros)
	})
}

// PlanningResponseProvenanceByTurn returns the recorded response provenance
// for one planning phase turn. A turn with no matching row -- a legacy turn
// that predates this table, or one whose dispatch/response call site has
// not yet been wired to record into it -- returns (zero value, false, nil):
// no error, and specifically no attempt to parse the turn's usage or event
// bodies to invent a provenance claim. A caller MUST render that as
// "unrecorded", never as a provider claim: a row that says "we do not know"
// is honest, and a row that silently claims a provider produced it is a
// fabricated evidence trail.
func (repositories *Repositories) PlanningResponseProvenanceByTurn(
	ctx context.Context,
	phaseTurnID string,
) (PlanningResponseProvenance, bool, error) {
	if strings.TrimSpace(phaseTurnID) == "" {
		return PlanningResponseProvenance{}, false, errors.New("planning response provenance lookup requires a phase turn ID")
	}
	row := repositories.database.sql.QueryRowContext(ctx,
		`SELECT id, graph_id, dispatch_kind, provider_request_id, capture_of_id,
		        response_model_identifier, recorded_at_unix_micros
		 FROM planning_response_provenance WHERE phase_turn_id = ?`,
		phaseTurnID)
	var provenance PlanningResponseProvenance
	var providerRequest, captureOf sql.NullString
	var micros int64
	err := row.Scan(&provenance.ID, &provenance.GraphID, &provenance.DispatchKind,
		&providerRequest, &captureOf, &provenance.ResponseModelIdentifier, &micros)
	if errors.Is(err, sql.ErrNoRows) {
		return PlanningResponseProvenance{}, false, nil
	}
	if err != nil {
		return PlanningResponseProvenance{}, false, classify("get planning response provenance", err)
	}
	provenance.PhaseTurnID = phaseTurnID
	provenance.ProviderRequestID, provenance.CaptureOfID = providerRequest.String, captureOf.String
	provenance.RecordedAt = repositoryTime(micros)
	return provenance, true, nil
}
