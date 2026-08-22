package storage

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"codeflux.dev/codeflux/internal/domain"
)

// ErrProviderNotConfigured means a caller named a provider identity with no
// registered configuration to resolve an explicit model override against
// (AUDIT-022, M17-083). A model override supplying only a provider id, model
// name, and revision is deliberately incomplete on its own -- it says
// nothing about which adapter or provider wire version actually serves that
// provider -- and this is refused rather than guessed.
var ErrProviderNotConfigured = errors.New("provider has no registered configuration")

// GetLatestProviderConfiguration returns the highest-revision configuration
// registered for providerID, which is what resolves an explicit model
// override (provider id + model + model revision, as a person can express it
// in a composer) into the full adapter/provider/model identity
// providers.ModelIdentity and policy.ManualOverride require. Returns
// ErrProviderNotConfigured when the provider has never been registered
// (EnsureProviderRegistration), rather than fabricating one.
func (repositories *Repositories) GetLatestProviderConfiguration(
	ctx context.Context,
	providerID domain.ProviderID,
) (ProviderConfigurationRevision, error) {
	if repositories == nil || repositories.database == nil {
		return ProviderConfigurationRevision{}, errors.New("repositories are unavailable")
	}
	if providerID.IsZero() {
		return ProviderConfigurationRevision{}, errors.New("provider id is required")
	}
	var row ProviderConfigurationRevision
	var created int64
	var approval sql.NullString
	err := repositories.database.sql.QueryRowContext(
		ctx,
		`SELECT id, provider_id, revision, adapter_name, adapter_version,
		        provider_version, endpoint_redacted, capabilities_json, content_sha256,
		        approval_reference, idempotency_key, created_at_unix_micros
		 FROM provider_configuration_revisions
		 WHERE provider_id = ?
		 ORDER BY revision DESC
		 LIMIT 1`,
		providerID,
	).Scan(
		&row.ID, &row.ProviderID, &row.Revision, &row.AdapterName,
		&row.AdapterVersion, &row.ProviderVersion,
		&row.EndpointRedacted, &row.CapabilitiesJSON,
		&row.ContentSHA256, &approval, &row.IdempotencyKey, &created,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return ProviderConfigurationRevision{}, typedError(
			ErrNotFound, "get latest provider configuration", ErrProviderNotConfigured,
		)
	}
	if err != nil {
		return ProviderConfigurationRevision{}, classify("get latest provider configuration", err)
	}
	if approval.Valid {
		value := approval.String
		row.ApprovalReference = &value
	}
	row.CreatedAt = time.UnixMicro(created).UTC()
	return row, nil
}
