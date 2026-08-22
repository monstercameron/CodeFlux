package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"sort"
	"strings"
	"time"

	"codeflux.dev/codeflux/internal/domain"
)

// ProviderInvocationCapabilities is what ONE specific provider invocation
// actually had, as distinct from what the adapter or model is generally
// capable of (R36-SPINE-011). A structured planning call that received no
// tools records ToolsApproved=false even though the same adapter carries
// tools on an ordinary turn; a tool-bearing call records the exact set it
// was actually approved to use, never the adapter's general capability
// standing in for it.
type ProviderInvocationCapabilities struct {
	LogicalRequestID  domain.ModelRequestID
	ToolsApproved     bool
	ApprovedToolNames []string
	RecordedAt        time.Time
}

// RecordProviderInvocationCapabilities declares intent to durably attach one
// invocation's actual capability facts to its logical request.
type RecordProviderInvocationCapabilities struct {
	LogicalRequestID  domain.ModelRequestID
	ToolsApproved     bool
	ApprovedToolNames []string
}

// RecordProviderInvocationCapabilities durably records what one provider
// invocation actually had, bound to its already-planned logical request.
//
// Idempotent by logical request: a retry carrying identical capability facts
// returns the already-recorded row rather than writing or erroring again.
// A retry carrying DIFFERENT facts for the same logical request is refused
// as ErrConflict -- the record is immutable history, not a value that can be
// silently overwritten by whichever call happened to run last, which would
// hide the exact defect this ticket exists to catch (a capability the
// invocation did not actually have recorded as present).
func (repositories *Repositories) RecordProviderInvocationCapabilities(
	ctx context.Context,
	input RecordProviderInvocationCapabilities,
) (ProviderInvocationCapabilities, error) {
	normalized, err := normalizeInvocationCapabilities(input)
	if err != nil {
		return ProviderInvocationCapabilities{}, err
	}
	_, micros := repositories.timestamp()
	var result ProviderInvocationCapabilities
	err = repositories.database.RunInTransaction(ctx, func(transaction *Transaction) error {
		var exists int
		if scanErr := transaction.sql.QueryRowContext(
			ctx, `SELECT 1 FROM provider_logical_requests WHERE id = ?`,
			normalized.LogicalRequestID,
		).Scan(&exists); errors.Is(scanErr, sql.ErrNoRows) {
			return typedError(
				ErrNotFound, "record provider invocation capabilities",
				errors.New("logical request does not exist"),
			)
		} else if scanErr != nil {
			return classify("load logical request for invocation capabilities", scanErr)
		}

		existing, found, findErr := findProviderInvocationCapabilities(
			ctx, transaction.sql, normalized.LogicalRequestID,
		)
		if findErr != nil {
			return findErr
		}
		if found {
			if !invocationCapabilitiesEqual(existing, normalized) {
				return typedError(
					ErrConflict, "record provider invocation capabilities",
					errors.New("recorded capabilities differ from this call's facts"),
				)
			}
			result = existing
			return nil
		}

		var toolNamesJSON *string
		if normalized.ToolsApproved {
			encoded, marshalErr := json.Marshal(normalized.ApprovedToolNames)
			if marshalErr != nil {
				return marshalErr
			}
			value := string(encoded)
			toolNamesJSON = &value
		}
		toolsApprovedColumn := 0
		if normalized.ToolsApproved {
			toolsApprovedColumn = 1
		}
		if _, execErr := transaction.sql.ExecContext(
			ctx,
			`INSERT INTO provider_invocation_capabilities (
				logical_request_id, tools_approved, approved_tool_names_json,
				recorded_at_unix_micros
			) VALUES (?, ?, ?, ?)`,
			normalized.LogicalRequestID, toolsApprovedColumn, toolNamesJSON, micros,
		); execErr != nil {
			return repositoryWriteError("record provider invocation capabilities", execErr)
		}
		result = ProviderInvocationCapabilities{
			LogicalRequestID: normalized.LogicalRequestID,
			ToolsApproved:    normalized.ToolsApproved,
			ApprovedToolNames: append(
				[]string(nil), normalized.ApprovedToolNames...,
			),
			RecordedAt: repositoryTime(micros),
		}
		return nil
	})
	if err != nil {
		return ProviderInvocationCapabilities{}, err
	}
	return result, nil
}

// GetProviderInvocationCapabilities reads back one invocation's recorded
// capability facts. A logical request recorded before this feature existed
// -- or one whose adapter never wired this call -- has no row at all and
// reads back as (zero value, false, nil): no error, so a caller can render
// "not recorded" distinctly from either capability value.
func (repositories *Repositories) GetProviderInvocationCapabilities(
	ctx context.Context,
	logicalRequestID domain.ModelRequestID,
) (ProviderInvocationCapabilities, bool, error) {
	if logicalRequestID.IsZero() {
		return ProviderInvocationCapabilities{}, false, errors.New("logical request ID must not be empty")
	}
	value, found, err := findProviderInvocationCapabilities(
		ctx, repositories.database.sql, logicalRequestID,
	)
	if err != nil {
		return ProviderInvocationCapabilities{}, false, classify("load provider invocation capabilities", err)
	}
	return value, found, nil
}

func normalizeInvocationCapabilities(
	input RecordProviderInvocationCapabilities,
) (RecordProviderInvocationCapabilities, error) {
	if input.LogicalRequestID.IsZero() {
		return input, errors.New("provider invocation capabilities require a logical request ID")
	}
	if !input.ToolsApproved {
		if len(input.ApprovedToolNames) != 0 {
			return input, errors.New(
				"a call with tools not approved must not carry an approved tool name",
			)
		}
		input.ApprovedToolNames = nil
		return input, nil
	}
	if len(input.ApprovedToolNames) == 0 {
		return input, errors.New(
			"a call with tools approved must name at least one approved tool",
		)
	}
	if len(input.ApprovedToolNames) > 256 {
		return input, errors.New("approved tool set exceeds the maximum of 256 names")
	}
	seen := make(map[string]struct{}, len(input.ApprovedToolNames))
	names := make([]string, 0, len(input.ApprovedToolNames))
	for _, name := range input.ApprovedToolNames {
		trimmed := strings.TrimSpace(name)
		if trimmed == "" || trimmed != name || len(trimmed) > 255 {
			return input, errors.New(
				"approved tool name must be non-empty, trimmed, and at most 255 bytes",
			)
		}
		if _, duplicate := seen[trimmed]; duplicate {
			return input, errors.New("approved tool set names the same tool twice")
		}
		seen[trimmed] = struct{}{}
		names = append(names, trimmed)
	}
	sort.Strings(names)
	input.ApprovedToolNames = names
	return input, nil
}

func invocationCapabilitiesEqual(
	existing ProviderInvocationCapabilities,
	input RecordProviderInvocationCapabilities,
) bool {
	if existing.ToolsApproved != input.ToolsApproved {
		return false
	}
	if len(existing.ApprovedToolNames) != len(input.ApprovedToolNames) {
		return false
	}
	for index, name := range existing.ApprovedToolNames {
		if input.ApprovedToolNames[index] != name {
			return false
		}
	}
	return true
}

func findProviderInvocationCapabilities(
	ctx context.Context,
	queryer providerQueryer,
	logicalRequestID domain.ModelRequestID,
) (ProviderInvocationCapabilities, bool, error) {
	var toolsApprovedColumn int
	var toolNamesJSON sql.NullString
	var recordedMicros int64
	err := queryer.QueryRowContext(
		ctx,
		`SELECT tools_approved, approved_tool_names_json, recorded_at_unix_micros
		 FROM provider_invocation_capabilities
		 WHERE logical_request_id = ?`,
		logicalRequestID,
	).Scan(&toolsApprovedColumn, &toolNamesJSON, &recordedMicros)
	if errors.Is(err, sql.ErrNoRows) {
		return ProviderInvocationCapabilities{}, false, nil
	}
	if err != nil {
		return ProviderInvocationCapabilities{}, false, err
	}
	value := ProviderInvocationCapabilities{
		LogicalRequestID: logicalRequestID,
		ToolsApproved:    toolsApprovedColumn == 1,
		RecordedAt:       repositoryTime(recordedMicros),
	}
	if toolNamesJSON.Valid {
		if unmarshalErr := json.Unmarshal([]byte(toolNamesJSON.String), &value.ApprovedToolNames); unmarshalErr != nil {
			return ProviderInvocationCapabilities{}, false, unmarshalErr
		}
	}
	return value, true, nil
}
