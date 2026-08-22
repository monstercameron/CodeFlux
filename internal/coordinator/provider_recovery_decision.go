package coordinator

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strings"

	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/providers"
	"codeflux.dev/codeflux/internal/storage"
)

// providerRecoveryDecisionStore is the storage seam
// ProviderRecoveryDecisionService needs: read the exhausted request's own
// durable identity, then record what recovery action was taken against it.
type providerRecoveryDecisionStore interface {
	GetProviderLogicalRequest(
		context.Context, domain.ModelRequestID,
	) (storage.ProviderLogicalRequest, error)
	RecordProviderRecoveryDecision(
		context.Context, storage.RecordProviderRecoveryDecision,
	) (storage.ProviderRecoveryDecision, error)
}

// providerRecoveryDecisionFullStore is providerRecoveryDecisionStore plus
// providerRecoveryStore's TransitionProviderLogicalRequest, so one store
// (in production, *storage.Repositories) backs both the pause/offer step and
// the decision-recording step without two separate constructions.
type providerRecoveryDecisionFullStore interface {
	providerRecoveryDecisionStore
	TransitionProviderLogicalRequest(
		context.Context, storage.TransitionProviderLogicalRequest,
	) (storage.ProviderLogicalRequest, error)
}

// ProviderRecoveryDecisionService exposes the retry, resume, and explicit
// provider-switch commands AUDIT-019 (M12-051, M12-052) requires be offered
// after a provider logical request's retry budget is exhausted, and
// persists the exact from/to authority for each (M12-G04).
//
// It composes the two pieces AUDIT-019's own investigation found already
// built but never joined: providers.RetryExhaustedChoices (which choices are
// even offered) and providers.ValidateProviderSwitch (whether a switch is
// backed by explicit authority), plus the new
// storage.RecordProviderRecoveryDecision this ticket adds to durably persist
// the answer.
//
// The "from" identity for every decision is read from the retry-exhausted
// request's OWN durable record, never taken from caller input. That is what
// makes ValidateProviderSwitch's authority check mean something here: a
// caller cannot claim a from-identity the request did not actually have and
// have it validate trivially against itself.
//
// This service is deliberately not called from agent_execution.go's live
// attempt loop -- that file is reserved for a single wiring packet outside
// this ticket's scope. See TestAUDIT019_LiveExhaustionPathDoesNotYetCallRecoveryDecisions
// in provider_switch_authority_test.go for the pinned, honest statement of
// that remaining gap.
type ProviderRecoveryDecisionService struct {
	store    providerRecoveryDecisionStore
	recovery *ProviderRecoveryService
}

// NewProviderRecoveryDecisionService constructs the service. store must be
// non-nil. It constructs and owns a *ProviderRecoveryService against the
// same store for the pause/offer step (OfferRecovery), so that path -- the
// one AUDIT-019's investigation found had zero production callers -- is
// exercised by this service rather than duplicated.
func NewProviderRecoveryDecisionService(
	store providerRecoveryDecisionFullStore,
) (*ProviderRecoveryDecisionService, error) {
	if store == nil {
		return nil, errors.New("provider recovery decision store is required")
	}
	recovery, err := NewProviderRecoveryService(store)
	if err != nil {
		return nil, err
	}
	return &ProviderRecoveryDecisionService{store: store, recovery: recovery}, nil
}

// OfferRecovery durably pauses requestID (if it is still in flight) and
// returns the recovery choices actually available for it -- retry always,
// resume only when checkpointAvailable, and an explicit switch always
// offered but always requiring authority. This is the wiring point between
// an exhausted execution and the retry/resume/switch commands below: call
// this first, then call whichever of Retry, Resume, or SwitchProvider the
// caller (a human, through whatever surface presents these choices) actually
// chose.
func (service *ProviderRecoveryDecisionService) OfferRecovery(
	ctx context.Context,
	requestID domain.ModelRequestID,
	checkpointAvailable bool,
) ([]providers.RecoveryChoice, error) {
	return service.recovery.PauseAfterRetryExhaustion(ctx, requestID, checkpointAvailable)
}

// Retry re-attempts the identical provider/model identity that just
// exhausted its retry budget. The persisted decision's from and to
// identities are equal by construction: a retry never changes what was
// asked for.
func (service *ProviderRecoveryDecisionService) Retry(
	ctx context.Context,
	requestID domain.ModelRequestID,
	idempotencyKey string,
) (storage.ProviderRecoveryDecision, error) {
	return service.recordSameIdentity(
		ctx, requestID, providers.RecoveryRetrySameIdentity, idempotencyKey,
	)
}

// Resume continues from an available checkpoint at the identical
// provider/model identity. It is refused -- and nothing is recorded -- when
// no checkpoint is available, matching providers.RetryExhaustedChoices,
// which never offers resume in that case.
func (service *ProviderRecoveryDecisionService) Resume(
	ctx context.Context,
	requestID domain.ModelRequestID,
	checkpointAvailable bool,
	idempotencyKey string,
) (storage.ProviderRecoveryDecision, error) {
	if !checkpointAvailable {
		return storage.ProviderRecoveryDecision{}, errors.New(
			"resume is not offered: no checkpoint is available for this request")
	}
	return service.recordSameIdentity(
		ctx, requestID, providers.RecoveryResumeCheckpoint, idempotencyKey,
	)
}

// SwitchProvider validates and, only on success, durably records an explicit
// provider/model switch away from the exhausted request's actual identity.
//
// A switch that is refused by providers.ValidateProviderSwitch -- whether
// because the target is identical to the current identity, or because the
// authority is missing, unapproved, or names a from/to pair that does not
// match what actually happened -- records NOTHING. That is the structural
// guarantee this method exists to provide: a rejected switch and a silent
// one are indistinguishable from the outside unless refusal is guaranteed to
// leave no row behind, so the store is never called on the refusal path.
func (service *ProviderRecoveryDecisionService) SwitchProvider(
	ctx context.Context,
	requestID domain.ModelRequestID,
	target storage.ProviderIdentitySnapshot,
	authority providers.ProviderSwitchAuthority,
	idempotencyKey string,
) (storage.ProviderRecoveryDecision, error) {
	current, err := service.store.GetProviderLogicalRequest(ctx, requestID)
	if err != nil {
		return storage.ProviderRecoveryDecision{}, err
	}
	from := logicalRequestIdentitySnapshot(current)
	currentIdentity := identitySnapshotToModelIdentity(from)
	targetIdentity := identitySnapshotToModelIdentity(target)
	if err := providers.ValidateProviderSwitch(
		currentIdentity, targetIdentity, authority,
	); err != nil {
		// Refused. Nothing is persisted -- see the doc comment above.
		return storage.ProviderRecoveryDecision{}, err
	}
	decisionID := strings.TrimSpace(authority.DecisionID)
	if decisionID == "" {
		// ValidateProviderSwitch already refused an empty decision id above;
		// this is unreachable defense in depth, not a new rule.
		return storage.ProviderRecoveryDecision{}, providers.ErrProviderSwitchAuthorityRequired
	}
	id := providerRecoveryDecisionID(
		requestID, providers.RecoverySwitchProvider, idempotencyKey,
	)
	return service.store.RecordProviderRecoveryDecision(
		ctx,
		storage.RecordProviderRecoveryDecision{
			ID: id, RequestID: requestID,
			Action: storage.ProviderRecoveryActionSwitchProvider, DecisionID: &decisionID,
			From: from, To: target, IdempotencyKey: idempotencyKey,
		},
	)
}

func (service *ProviderRecoveryDecisionService) recordSameIdentity(
	ctx context.Context,
	requestID domain.ModelRequestID,
	action providers.RecoveryAction,
	idempotencyKey string,
) (storage.ProviderRecoveryDecision, error) {
	current, err := service.store.GetProviderLogicalRequest(ctx, requestID)
	if err != nil {
		return storage.ProviderRecoveryDecision{}, err
	}
	identity := logicalRequestIdentitySnapshot(current)
	storageAction, err := providerRecoveryActionFor(action)
	if err != nil {
		return storage.ProviderRecoveryDecision{}, err
	}
	id := providerRecoveryDecisionID(requestID, action, idempotencyKey)
	return service.store.RecordProviderRecoveryDecision(
		ctx,
		storage.RecordProviderRecoveryDecision{
			ID: id, RequestID: requestID, Action: storageAction,
			From: identity, To: identity, IdempotencyKey: idempotencyKey,
		},
	)
}

func providerRecoveryActionFor(action providers.RecoveryAction) (storage.ProviderRecoveryAction, error) {
	switch action {
	case providers.RecoveryRetrySameIdentity:
		return storage.ProviderRecoveryActionRetry, nil
	case providers.RecoveryResumeCheckpoint:
		return storage.ProviderRecoveryActionResume, nil
	case providers.RecoverySwitchProvider:
		return storage.ProviderRecoveryActionSwitchProvider, nil
	default:
		return "", errors.New("unknown provider recovery action")
	}
}

// logicalRequestIdentitySnapshot reads the exact provider/adapter/model
// identity a retry-exhausted request actually had, from its own durable
// record rather than from any caller-supplied value.
func logicalRequestIdentitySnapshot(
	request storage.ProviderLogicalRequest,
) storage.ProviderIdentitySnapshot {
	return storage.ProviderIdentitySnapshot{
		ProviderID: request.ProviderID, AdapterName: request.AdapterName,
		AdapterVersion: request.AdapterVersion, ProviderVersion: request.ProviderVersion,
		ModelIdentifier: request.ModelIdentifier, ModelVersion: request.ModelVersion,
	}
}

// identitySnapshotToModelIdentity converts a durable storage identity into
// the providers.ModelIdentity shape providers.ValidateProviderSwitch
// compares. A ProviderSwitchAuthority's From/To must be built through this
// same conversion for the authority to bind to the exact request it names --
// that is the contract SwitchProvider relies on.
func identitySnapshotToModelIdentity(
	snapshot storage.ProviderIdentitySnapshot,
) providers.ModelIdentity {
	return providers.ModelIdentity{
		Provider: providers.ProviderIdentity{
			Adapter: snapshot.AdapterName, AdapterVersion: snapshot.AdapterVersion,
			Provider: snapshot.ProviderID.String(), ProviderVersion: snapshot.ProviderVersion,
		},
		Model: snapshot.ModelIdentifier, Revision: snapshot.ModelVersion,
	}
}

// providerRecoveryDecisionID is deterministic on (request, action,
// idempotency key), matching how EnsureProviderRegistration derives its own
// content-addressed identities (internal/storage/provider_registration_repository.go),
// so a retried call names the same row rather than minting a new one.
func providerRecoveryDecisionID(
	requestID domain.ModelRequestID,
	action providers.RecoveryAction,
	idempotencyKey string,
) string {
	hash := sha256.New()
	for _, value := range []string{requestID.String(), string(action), idempotencyKey} {
		_, _ = hash.Write([]byte(value))
		_, _ = hash.Write([]byte{0})
	}
	return "recovery-decision-" + hex.EncodeToString(hash.Sum(nil))[:32]
}
