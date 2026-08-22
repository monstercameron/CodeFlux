package storage

import (
	"context"
	"database/sql"
	"errors"
	"strings"

	"codeflux.dev/codeflux/internal/domain"
)

// ProviderRecoveryAction is the decision made after a provider logical
// request's retry budget is exhausted (AUDIT-019, M12-051, M12-052,
// M12-G04). It mirrors internal/providers.RecoveryAction's three values by
// name rather than by importing that package -- storage stays below
// providers in the dependency order the rest of the codebase already keeps.
type ProviderRecoveryAction string

const (
	ProviderRecoveryActionRetry          ProviderRecoveryAction = "retry"
	ProviderRecoveryActionResume         ProviderRecoveryAction = "resume"
	ProviderRecoveryActionSwitchProvider ProviderRecoveryAction = "switch-provider"
)

// ProviderIdentitySnapshot is the exact provider/adapter/model identity a
// provider recovery decision names, on either side of the decision.
type ProviderIdentitySnapshot struct {
	ProviderID      domain.ProviderID
	AdapterName     string
	AdapterVersion  string
	ProviderVersion string
	ModelIdentifier string
	ModelVersion    string
}

// RecordProviderRecoveryDecision declares intent to durably record one
// recovery decision against a retry-exhausted logical request.
type RecordProviderRecoveryDecision struct {
	ID             string
	RequestID      domain.ModelRequestID
	Action         ProviderRecoveryAction
	DecisionID     *string
	From           ProviderIdentitySnapshot
	To             ProviderIdentitySnapshot
	IdempotencyKey string
}

// ProviderRecoveryDecision is the durable record RecordProviderRecoveryDecision
// produced.
type ProviderRecoveryDecision struct {
	ID             string
	RequestID      domain.ModelRequestID
	Action         ProviderRecoveryAction
	DecisionID     *string
	From           ProviderIdentitySnapshot
	To             ProviderIdentitySnapshot
	IdempotencyKey string
	CreatedAt      int64
}

// RecordProviderRecoveryDecision persists exactly which recovery action was
// taken after a provider logical request exhausted its retry budget, and the
// exact from/to provider and model identity the decision names.
//
// It is insert-only and idempotent on (request_id, idempotency_key): calling
// it again with the same key returns the row already recorded rather than
// erroring or creating a second row, matching every other accounting-grade
// Create* in this package. Calling it again with the SAME key but a
// DIFFERENT decision is refused -- an authority record that could be
// silently overwritten with a different one would not be an authority
// record.
//
// The database itself enforces the two structural halves of "no silent
// provider or model change" that this repository cannot get wrong even if a
// future caller tries: a switch-provider row must carry a decision id and an
// identity that actually differs (provider_recovery_decisions_switch_shape),
// and a retry or resume must keep the identical identity and no decision id
// (provider_recovery_decisions_same_identity_shape). A third trigger refuses
// the insert outright unless the named request is, right now, sitting in
// retry-exhausted state.
func (repositories *Repositories) RecordProviderRecoveryDecision(
	ctx context.Context,
	input RecordProviderRecoveryDecision,
) (ProviderRecoveryDecision, error) {
	if err := validateRecordProviderRecoveryDecision(input); err != nil {
		return ProviderRecoveryDecision{}, err
	}
	var decision ProviderRecoveryDecision
	err := repositories.database.RunInTransaction(ctx, func(transaction *Transaction) error {
		existing, found, err := findProviderRecoveryDecisionByIdempotency(
			ctx, transaction.sql, input.RequestID, input.IdempotencyKey,
		)
		if err != nil {
			return err
		}
		if found {
			if !providerRecoveryDecisionMatches(existing, input) {
				return typedError(ErrConflict, "record provider recovery decision",
					errors.New("idempotency key was reused with a different decision"))
			}
			decision = existing
			return nil
		}
		_, micros := repositories.timestamp()
		if _, err := transaction.sql.ExecContext(
			ctx,
			`INSERT INTO provider_recovery_decisions (
				id, request_id, action, decision_id,
				from_provider_id, from_adapter_name, from_adapter_version,
				from_provider_version, from_model_identifier, from_model_version,
				to_provider_id, to_adapter_name, to_adapter_version,
				to_provider_version, to_model_identifier, to_model_version,
				idempotency_key, created_at_unix_micros
			) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			input.ID, input.RequestID, input.Action, nullableString(input.DecisionID),
			input.From.ProviderID, input.From.AdapterName, input.From.AdapterVersion,
			input.From.ProviderVersion, input.From.ModelIdentifier, input.From.ModelVersion,
			input.To.ProviderID, input.To.AdapterName, input.To.AdapterVersion,
			input.To.ProviderVersion, input.To.ModelIdentifier, input.To.ModelVersion,
			input.IdempotencyKey, micros,
		); err != nil {
			return repositoryWriteError("record provider recovery decision", err)
		}
		decision = ProviderRecoveryDecision{
			ID: input.ID, RequestID: input.RequestID, Action: input.Action,
			DecisionID: cloneString(input.DecisionID),
			From:       input.From, To: input.To,
			IdempotencyKey: input.IdempotencyKey, CreatedAt: micros,
		}
		return nil
	})
	return decision, err
}

// ListProviderRecoveryDecisions returns every recovery decision recorded
// against requestID, oldest first, so retry/resume/switch-provider decisions
// against the same exhausted request are independently visible and never
// conflated.
func (repositories *Repositories) ListProviderRecoveryDecisions(
	ctx context.Context,
	requestID domain.ModelRequestID,
) ([]ProviderRecoveryDecision, error) {
	rows, err := repositories.database.sql.QueryContext(
		ctx,
		`SELECT id, request_id, action, decision_id,
		        from_provider_id, from_adapter_name, from_adapter_version,
		        from_provider_version, from_model_identifier, from_model_version,
		        to_provider_id, to_adapter_name, to_adapter_version,
		        to_provider_version, to_model_identifier, to_model_version,
		        idempotency_key, created_at_unix_micros
		 FROM provider_recovery_decisions
		 WHERE request_id = ?
		 ORDER BY created_at_unix_micros ASC, id ASC`,
		requestID,
	)
	if err != nil {
		return nil, classify("list provider recovery decisions", err)
	}
	defer rows.Close()
	var decisions []ProviderRecoveryDecision
	for rows.Next() {
		var decision ProviderRecoveryDecision
		var decisionID sql.NullString
		if err := rows.Scan(
			&decision.ID, &decision.RequestID, &decision.Action, &decisionID,
			&decision.From.ProviderID, &decision.From.AdapterName, &decision.From.AdapterVersion,
			&decision.From.ProviderVersion, &decision.From.ModelIdentifier, &decision.From.ModelVersion,
			&decision.To.ProviderID, &decision.To.AdapterName, &decision.To.AdapterVersion,
			&decision.To.ProviderVersion, &decision.To.ModelIdentifier, &decision.To.ModelVersion,
			&decision.IdempotencyKey, &decision.CreatedAt,
		); err != nil {
			return nil, classify("scan provider recovery decision", err)
		}
		if decisionID.Valid {
			value := decisionID.String
			decision.DecisionID = &value
		}
		decisions = append(decisions, decision)
	}
	if err := rows.Err(); err != nil {
		return nil, classify("iterate provider recovery decisions", err)
	}
	return decisions, nil
}

func findProviderRecoveryDecisionByIdempotency(
	ctx context.Context,
	queries queryRower,
	requestID domain.ModelRequestID,
	idempotencyKey string,
) (ProviderRecoveryDecision, bool, error) {
	var decision ProviderRecoveryDecision
	var decisionID sql.NullString
	err := queries.QueryRowContext(
		ctx,
		`SELECT id, request_id, action, decision_id,
		        from_provider_id, from_adapter_name, from_adapter_version,
		        from_provider_version, from_model_identifier, from_model_version,
		        to_provider_id, to_adapter_name, to_adapter_version,
		        to_provider_version, to_model_identifier, to_model_version,
		        idempotency_key, created_at_unix_micros
		 FROM provider_recovery_decisions
		 WHERE request_id = ? AND idempotency_key = ?`,
		requestID, idempotencyKey,
	).Scan(
		&decision.ID, &decision.RequestID, &decision.Action, &decisionID,
		&decision.From.ProviderID, &decision.From.AdapterName, &decision.From.AdapterVersion,
		&decision.From.ProviderVersion, &decision.From.ModelIdentifier, &decision.From.ModelVersion,
		&decision.To.ProviderID, &decision.To.AdapterName, &decision.To.AdapterVersion,
		&decision.To.ProviderVersion, &decision.To.ModelIdentifier, &decision.To.ModelVersion,
		&decision.IdempotencyKey, &decision.CreatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return ProviderRecoveryDecision{}, false, nil
	}
	if err != nil {
		return ProviderRecoveryDecision{}, false, classify("find provider recovery decision", err)
	}
	if decisionID.Valid {
		value := decisionID.String
		decision.DecisionID = &value
	}
	return decision, true, nil
}

func providerRecoveryDecisionMatches(
	existing ProviderRecoveryDecision,
	input RecordProviderRecoveryDecision,
) bool {
	return existing.ID == input.ID &&
		existing.Action == input.Action &&
		equalOptionalString(existing.DecisionID, input.DecisionID) &&
		existing.From == input.From &&
		existing.To == input.To
}

func validateRecordProviderRecoveryDecision(input RecordProviderRecoveryDecision) error {
	if strings.TrimSpace(input.ID) == "" {
		return errors.New("provider recovery decision id is required")
	}
	if input.RequestID.IsZero() {
		return errors.New("provider recovery decision request id is required")
	}
	switch input.Action {
	case ProviderRecoveryActionRetry, ProviderRecoveryActionResume,
		ProviderRecoveryActionSwitchProvider:
	default:
		return errors.New("provider recovery decision action is invalid")
	}
	if err := validateProviderIdentitySnapshot(input.From); err != nil {
		return errors.New("provider recovery decision from-identity: " + err.Error())
	}
	if err := validateProviderIdentitySnapshot(input.To); err != nil {
		return errors.New("provider recovery decision to-identity: " + err.Error())
	}
	if strings.TrimSpace(input.IdempotencyKey) == "" {
		return errors.New("provider recovery decision idempotency key is required")
	}
	return nil
}

func validateProviderIdentitySnapshot(identity ProviderIdentitySnapshot) error {
	if identity.ProviderID.IsZero() {
		return errors.New("provider id is required")
	}
	if strings.TrimSpace(identity.AdapterName) == "" ||
		strings.TrimSpace(identity.AdapterVersion) == "" ||
		strings.TrimSpace(identity.ProviderVersion) == "" ||
		strings.TrimSpace(identity.ModelIdentifier) == "" ||
		strings.TrimSpace(identity.ModelVersion) == "" {
		return errors.New("adapter, provider version, and model identity are all required")
	}
	return nil
}
