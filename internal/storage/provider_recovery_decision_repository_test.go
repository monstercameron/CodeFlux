package storage

import (
	"errors"
	"testing"
)

// TestAUDIT019_RetryExhaustedRequestRecordsExactFromToAuthority proves the
// core AUDIT-019 claim: a provider logical request that has actually
// exhausted its retry budget can have a recovery decision recorded against
// it, and the persisted row names the EXACT from/to provider and model
// identity -- not a summary, not a name, the full adapter/provider/model
// tuple on both sides.
func TestAUDIT019_RetryExhaustedRequestRecordsExactFromToAuthority(t *testing.T) {
	repositories, task := createTaskFixture(t, 9010)
	fromProviderID, fromConfiguration, fromPricing := seedProviderRequestDependencies(
		t, repositories, 9011,
	)
	toProviderID, toConfiguration, toPricing := seedProviderRequestDependencies(
		t, repositories, 9012,
	)
	request := planAndStartProviderRequest(
		t, repositories, task.ID, fromProviderID, fromConfiguration, fromPricing, 9013,
	)
	exhausted, err := repositories.TransitionProviderLogicalRequest(
		t.Context(),
		TransitionProviderLogicalRequest{
			ID: request.ID, ExpectedRevision: request.Revision,
			From: ProviderLogicalRequestInFlight, To: ProviderLogicalRequestRetryExhausted,
			AccountingStatus: ProviderAccountingUnknown,
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	from := ProviderIdentitySnapshot{
		ProviderID: fromProviderID, AdapterName: fromConfiguration.AdapterName,
		AdapterVersion: fromConfiguration.AdapterVersion, ProviderVersion: fromConfiguration.ProviderVersion,
		ModelIdentifier: fromPricing.ModelIdentifier, ModelVersion: fromPricing.ModelVersion,
	}
	to := ProviderIdentitySnapshot{
		ProviderID: toProviderID, AdapterName: toConfiguration.AdapterName,
		AdapterVersion: toConfiguration.AdapterVersion, ProviderVersion: toConfiguration.ProviderVersion,
		ModelIdentifier: toPricing.ModelIdentifier, ModelVersion: toPricing.ModelVersion,
	}
	decisionID := "audit019-decision-1"
	recorded, err := repositories.RecordProviderRecoveryDecision(
		t.Context(),
		RecordProviderRecoveryDecision{
			ID: "audit019-recovery-1", RequestID: exhausted.ID,
			Action: ProviderRecoveryActionSwitchProvider, DecisionID: &decisionID,
			From: from, To: to, IdempotencyKey: "audit019-switch-key-1",
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	if recorded.From != from || recorded.To != to ||
		recorded.DecisionID == nil || *recorded.DecisionID != decisionID {
		t.Fatalf("recorded recovery decision = %#v, want from=%#v to=%#v", recorded, from, to)
	}

	// Idempotent replay with the exact same decision returns the same row.
	replayed, err := repositories.RecordProviderRecoveryDecision(
		t.Context(),
		RecordProviderRecoveryDecision{
			ID: "audit019-recovery-1", RequestID: exhausted.ID,
			Action: ProviderRecoveryActionSwitchProvider, DecisionID: &decisionID,
			From: from, To: to, IdempotencyKey: "audit019-switch-key-1",
		},
	)
	if err != nil || replayed.ID != recorded.ID {
		t.Fatalf("idempotent replay = %#v, %v", replayed, err)
	}

	// The same idempotency key with a DIFFERENT decision is refused, not
	// silently overwritten -- an authority record that could be silently
	// replaced would not be an authority record.
	otherDecisionID := "audit019-decision-2"
	if _, err := repositories.RecordProviderRecoveryDecision(
		t.Context(),
		RecordProviderRecoveryDecision{
			ID: "audit019-recovery-1", RequestID: exhausted.ID,
			Action: ProviderRecoveryActionSwitchProvider, DecisionID: &otherDecisionID,
			From: from, To: to, IdempotencyKey: "audit019-switch-key-1",
		},
	); !errors.Is(err, ErrConflict) {
		t.Fatalf("reused key with a different decision error = %v, want conflict", err)
	}

	listed, err := repositories.ListProviderRecoveryDecisions(t.Context(), exhausted.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(listed) != 1 || listed[0].ID != recorded.ID {
		t.Fatalf("listed recovery decisions = %#v", listed)
	}
}

// TestAUDIT019_RetryAndResumeMustKeepTheSameIdentity is the structural half
// of "no adapter fallback silently changes provider or model": the database
// itself, not merely application code, refuses a retry or resume row whose
// to-identity differs from its from-identity, and refuses one that smuggles
// in a switch-only decision id.
func TestAUDIT019_RetryAndResumeMustKeepTheSameIdentity(t *testing.T) {
	repositories, task := createTaskFixture(t, 9020)
	providerID, configuration, pricing := seedProviderRequestDependencies(t, repositories, 9021)
	otherProviderID, otherConfiguration, otherPricing := seedProviderRequestDependencies(
		t, repositories, 9022,
	)
	request := planAndStartProviderRequest(
		t, repositories, task.ID, providerID, configuration, pricing, 9023,
	)
	exhausted, err := repositories.TransitionProviderLogicalRequest(
		t.Context(),
		TransitionProviderLogicalRequest{
			ID: request.ID, ExpectedRevision: request.Revision,
			From: ProviderLogicalRequestInFlight, To: ProviderLogicalRequestRetryExhausted,
			AccountingStatus: ProviderAccountingUnknown,
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	identity := ProviderIdentitySnapshot{
		ProviderID: providerID, AdapterName: configuration.AdapterName,
		AdapterVersion: configuration.AdapterVersion, ProviderVersion: configuration.ProviderVersion,
		ModelIdentifier: pricing.ModelIdentifier, ModelVersion: pricing.ModelVersion,
	}
	differentIdentity := ProviderIdentitySnapshot{
		ProviderID: otherProviderID, AdapterName: otherConfiguration.AdapterName,
		AdapterVersion: otherConfiguration.AdapterVersion, ProviderVersion: otherConfiguration.ProviderVersion,
		ModelIdentifier: otherPricing.ModelIdentifier, ModelVersion: otherPricing.ModelVersion,
	}

	// A retry claiming a DIFFERENT to-identity is a fallback masquerading as
	// a retry, and is refused by the database trigger.
	if _, err := repositories.RecordProviderRecoveryDecision(
		t.Context(),
		RecordProviderRecoveryDecision{
			ID: "audit019-bad-retry", RequestID: exhausted.ID,
			Action: ProviderRecoveryActionRetry,
			From:   identity, To: differentIdentity, IdempotencyKey: "audit019-bad-retry-key",
		},
	); !errors.Is(err, ErrConstraint) {
		t.Fatalf("retry with a changed identity error = %v, want constraint", err)
	}

	// A resume carrying a switch-only decision id is refused too.
	decisionID := "should-not-be-on-a-resume"
	if _, err := repositories.RecordProviderRecoveryDecision(
		t.Context(),
		RecordProviderRecoveryDecision{
			ID: "audit019-bad-resume", RequestID: exhausted.ID,
			Action: ProviderRecoveryActionResume, DecisionID: &decisionID,
			From: identity, To: identity, IdempotencyKey: "audit019-bad-resume-key",
		},
	); !errors.Is(err, ErrConstraint) {
		t.Fatalf("resume with a decision id error = %v, want constraint", err)
	}

	// A well-formed retry (same identity, no decision id) is accepted.
	retried, err := repositories.RecordProviderRecoveryDecision(
		t.Context(),
		RecordProviderRecoveryDecision{
			ID: "audit019-good-retry", RequestID: exhausted.ID,
			Action: ProviderRecoveryActionRetry,
			From:   identity, To: identity, IdempotencyKey: "audit019-good-retry-key",
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	if retried.Action != ProviderRecoveryActionRetry || retried.DecisionID != nil {
		t.Fatalf("well-formed retry = %#v", retried)
	}

	// A switch-provider row claiming an IDENTICAL from/to identity is
	// refused too: a switch that switches nothing is not a switch.
	sameDecisionID := "audit019-noop-switch"
	if _, err := repositories.RecordProviderRecoveryDecision(
		t.Context(),
		RecordProviderRecoveryDecision{
			ID: "audit019-noop-switch-row", RequestID: exhausted.ID,
			Action: ProviderRecoveryActionSwitchProvider, DecisionID: &sameDecisionID,
			From: identity, To: identity, IdempotencyKey: "audit019-noop-switch-key",
		},
	); !errors.Is(err, ErrConstraint) {
		t.Fatalf("no-op switch error = %v, want constraint", err)
	}

	// A switch-provider row carrying no decision id at all is refused.
	if _, err := repositories.RecordProviderRecoveryDecision(
		t.Context(),
		RecordProviderRecoveryDecision{
			ID: "audit019-undeclared-switch", RequestID: exhausted.ID,
			Action: ProviderRecoveryActionSwitchProvider,
			From:   identity, To: differentIdentity, IdempotencyKey: "audit019-undeclared-switch-key",
		},
	); !errors.Is(err, ErrConstraint) {
		t.Fatalf("switch without a decision id error = %v, want constraint", err)
	}
}

// TestAUDIT019_DecisionRefusedUnlessRequestIsActuallyRetryExhausted proves a
// recovery decision cannot be recorded against a request that never
// exhausted its retry budget -- planned or in-flight requests refuse the
// insert outright, at the database layer, matching the ticket's requirement
// that recovery choices only ever follow genuine exhaustion.
func TestAUDIT019_DecisionRefusedUnlessRequestIsActuallyRetryExhausted(t *testing.T) {
	repositories, task := createTaskFixture(t, 9030)
	providerID, configuration, pricing := seedProviderRequestDependencies(t, repositories, 9031)
	inFlight := planAndStartProviderRequest(
		t, repositories, task.ID, providerID, configuration, pricing, 9032,
	)
	identity := ProviderIdentitySnapshot{
		ProviderID: providerID, AdapterName: configuration.AdapterName,
		AdapterVersion: configuration.AdapterVersion, ProviderVersion: configuration.ProviderVersion,
		ModelIdentifier: pricing.ModelIdentifier, ModelVersion: pricing.ModelVersion,
	}
	if _, err := repositories.RecordProviderRecoveryDecision(
		t.Context(),
		RecordProviderRecoveryDecision{
			ID: "audit019-too-early", RequestID: inFlight.ID,
			Action: ProviderRecoveryActionRetry,
			From:   identity, To: identity, IdempotencyKey: "audit019-too-early-key",
		},
	); !errors.Is(err, ErrConstraint) {
		t.Fatalf("decision against an in-flight request error = %v, want constraint", err)
	}
}

// TestAUDIT019_RecoveryDecisionsAreImmutable pins the same tamper-evidence
// property every other accounting-grade table in this package has: a
// recorded recovery decision can never be rewritten or deleted after the
// fact.
func TestAUDIT019_RecoveryDecisionsAreImmutable(t *testing.T) {
	repositories, task := createTaskFixture(t, 9040)
	providerID, configuration, pricing := seedProviderRequestDependencies(t, repositories, 9041)
	request := planAndStartProviderRequest(
		t, repositories, task.ID, providerID, configuration, pricing, 9042,
	)
	exhausted, err := repositories.TransitionProviderLogicalRequest(
		t.Context(),
		TransitionProviderLogicalRequest{
			ID: request.ID, ExpectedRevision: request.Revision,
			From: ProviderLogicalRequestInFlight, To: ProviderLogicalRequestRetryExhausted,
			AccountingStatus: ProviderAccountingUnknown,
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	identity := ProviderIdentitySnapshot{
		ProviderID: providerID, AdapterName: configuration.AdapterName,
		AdapterVersion: configuration.AdapterVersion, ProviderVersion: configuration.ProviderVersion,
		ModelIdentifier: pricing.ModelIdentifier, ModelVersion: pricing.ModelVersion,
	}
	recorded, err := repositories.RecordProviderRecoveryDecision(
		t.Context(),
		RecordProviderRecoveryDecision{
			ID: "audit019-immutable", RequestID: exhausted.ID,
			Action: ProviderRecoveryActionRetry,
			From:   identity, To: identity, IdempotencyKey: "audit019-immutable-key",
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := repositories.database.sql.ExecContext(
		t.Context(),
		`UPDATE provider_recovery_decisions SET action = 'resume' WHERE id = ?`,
		recorded.ID,
	); !errors.Is(classify("rewrite provider recovery decision", err), ErrConstraint) {
		t.Fatalf("recovery decision immutability error = %v, want constraint", err)
	}
	if _, err := repositories.database.sql.ExecContext(
		t.Context(),
		`DELETE FROM provider_recovery_decisions WHERE id = ?`,
		recorded.ID,
	); !errors.Is(classify("delete provider recovery decision", err), ErrConstraint) {
		t.Fatalf("recovery decision delete-immutability error = %v, want constraint", err)
	}
}
