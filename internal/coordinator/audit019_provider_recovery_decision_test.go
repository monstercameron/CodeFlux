package coordinator

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"path/filepath"
	"testing"

	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/providers"
	"codeflux.dev/codeflux/internal/storage"
)

// mustOpenAudit019Repositories opens a real, temporary, file-backed SQLite
// database with every migration applied, matching the pattern
// mustOpenEpisodeLifecycleRepositories and mustOpenRetrievalRepositories
// already use elsewhere in this package.
func mustOpenAudit019Repositories(t *testing.T) *storage.Repositories {
	t.Helper()
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "audit019-provider-recovery.sqlite")
	database, err := storage.Open(ctx, storage.OpenOptions{Path: path})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := database.Close(context.Background()); err != nil {
			t.Errorf("close audit019 fixture database: %v", err)
		}
	})
	if _, err := database.Migrate(ctx, storage.MigrationOptions{
		ApplicationVersion: "audit019-provider-recovery-test",
		BackupDirectory:    filepath.Join(t.TempDir(), "backups"),
	}); err != nil {
		t.Fatal(err)
	}
	repositories, err := storage.NewRepositories(database, nil)
	if err != nil {
		t.Fatal(err)
	}
	return repositories
}

// mustRegisterAudit019Provider registers a real provider, configuration, and
// price the same way production does (EnsureProviderRegistration), so the
// fixture exercises the same path a real boot would.
func mustRegisterAudit019Provider(
	t *testing.T, repositories *storage.Repositories, name string,
) (storage.RegisteredProvider, providers.ModelIdentity) {
	t.Helper()
	model := providers.ModelIdentity{Provider: providers.ProviderIdentity{
		Adapter: name + "-adapter", AdapterVersion: "1",
		Provider: name, ProviderVersion: "1",
	}, Model: name + "-model", Revision: "1"}
	registered, err := repositories.EnsureProviderRegistration(t.Context(), storage.EnsureProviderRegistration{
		DisplayName: "AUDIT-019 " + name, ProviderType: "fixture",
		AdapterName: model.Provider.Adapter, AdapterVersion: model.Provider.AdapterVersion,
		ProviderVersion:  model.Provider.ProviderVersion,
		EndpointRedacted: "https://" + name + ".example.invalid",
		CapabilitiesJSON: `{"tools":true}`,
		ModelIdentifier:  model.Model, ModelVersion: model.Revision,
	})
	if err != nil {
		t.Fatal(err)
	}
	return registered, model
}

// mustPlanExhaustedAudit019Request plans, starts, and then durably exhausts a
// provider logical request for a real task, mirroring what
// providerExecutionService.execute actually records when
// providers.ErrRetryBudgetExhausted is the terminal outcome
// (providerLogicalTerminalState in provider_execution.go).
func mustPlanExhaustedAudit019Request(
	t *testing.T,
	repositories *storage.Repositories,
	taskID domain.TaskID,
	registered storage.RegisteredProvider,
	model providers.ModelIdentity,
	idempotencyKey string,
) storage.ProviderLogicalRequest {
	t.Helper()
	requestID, err := domain.NewModelRequestID()
	if err != nil {
		t.Fatal(err)
	}
	pricing := registered.PricingRevisionID
	request, err := repositories.PlanProviderLogicalRequest(t.Context(), storage.PlanProviderLogicalRequest{
		ID: requestID, TaskID: taskID, ProviderID: registered.ProviderID,
		ProviderConfigurationRevisionID: registered.ConfigurationRevisionID,
		AdapterName:                     model.Provider.Adapter, AdapterVersion: model.Provider.AdapterVersion,
		ProviderVersion: model.Provider.ProviderVersion,
		ModelIdentifier: model.Model, ModelVersion: model.Revision,
		PricingRevisionID: &pricing, RequestSHA256: hashAudit019Fixture(idempotencyKey),
		IdempotencyKey: idempotencyKey,
	})
	if err != nil {
		t.Fatal(err)
	}
	request, err = repositories.TransitionProviderLogicalRequest(t.Context(), storage.TransitionProviderLogicalRequest{
		ID: request.ID, ExpectedRevision: request.Revision,
		From: storage.ProviderLogicalRequestPlanned, To: storage.ProviderLogicalRequestInFlight,
		AccountingStatus: storage.ProviderAccountingUnknown,
	})
	if err != nil {
		t.Fatal(err)
	}
	request, err = repositories.TransitionProviderLogicalRequest(t.Context(), storage.TransitionProviderLogicalRequest{
		ID: request.ID, ExpectedRevision: request.Revision,
		From: storage.ProviderLogicalRequestInFlight, To: storage.ProviderLogicalRequestRetryExhausted,
		AccountingStatus: storage.ProviderAccountingUnknown,
	})
	if err != nil {
		t.Fatal(err)
	}
	return request
}

func hashAudit019Fixture(seed string) string {
	sum := sha256.Sum256([]byte(seed))
	return hex.EncodeToString(sum[:])
}

// TestAUDIT019_OfferRecoveryPausesAndOffersChoices proves the "wire provider
// recovery into exhausted execution" half of the ticket end to end against
// real SQLite: an in-flight request that has actually run out of retries is
// durably paused (retry-exhausted) and the choices offered match
// providers.RetryExhaustedChoices exactly.
func TestAUDIT019_OfferRecoveryPausesAndOffersChoices(t *testing.T) {
	repositories := mustOpenAudit019Repositories(t)
	projectID, repositoryID := mustCreateForecastFixtureProjectAndRepository(t, repositories)
	taskID, err := domain.NewTaskID()
	if err != nil {
		t.Fatal(err)
	}
	mustCreateForecastFixtureTask(t, repositories, projectID, repositoryID, taskID)
	registered, model := mustRegisterAudit019Provider(t, repositories, "audit019offer")

	requestID, err := domain.NewModelRequestID()
	if err != nil {
		t.Fatal(err)
	}
	pricing := registered.PricingRevisionID
	request, err := repositories.PlanProviderLogicalRequest(t.Context(), storage.PlanProviderLogicalRequest{
		ID: requestID, TaskID: taskID, ProviderID: registered.ProviderID,
		ProviderConfigurationRevisionID: registered.ConfigurationRevisionID,
		AdapterName:                     model.Provider.Adapter, AdapterVersion: model.Provider.AdapterVersion,
		ProviderVersion: model.Provider.ProviderVersion,
		ModelIdentifier: model.Model, ModelVersion: model.Revision,
		PricingRevisionID: &pricing, RequestSHA256: hashAudit019Fixture("offer"),
		IdempotencyKey: "audit019-offer-key",
	})
	if err != nil {
		t.Fatal(err)
	}
	request, err = repositories.TransitionProviderLogicalRequest(t.Context(), storage.TransitionProviderLogicalRequest{
		ID: request.ID, ExpectedRevision: request.Revision,
		From: storage.ProviderLogicalRequestPlanned, To: storage.ProviderLogicalRequestInFlight,
		AccountingStatus: storage.ProviderAccountingUnknown,
	})
	if err != nil {
		t.Fatal(err)
	}

	service, err := NewProviderRecoveryDecisionService(repositories)
	if err != nil {
		t.Fatal(err)
	}
	choices, err := service.OfferRecovery(t.Context(), request.ID, true)
	if err != nil {
		t.Fatal(err)
	}
	if len(choices) != 3 ||
		choices[0].Action != providers.RecoveryRetrySameIdentity ||
		choices[1].Action != providers.RecoveryResumeCheckpoint ||
		choices[2].Action != providers.RecoverySwitchProvider ||
		!choices[2].RequiresExplicitAuthority {
		t.Fatalf("offered choices = %#v", choices)
	}
	paused, err := repositories.GetProviderLogicalRequest(t.Context(), request.ID)
	if err != nil {
		t.Fatal(err)
	}
	if paused.State != storage.ProviderLogicalRequestRetryExhausted {
		t.Fatalf("request state after OfferRecovery = %q, want retry-exhausted", paused.State)
	}
}

// TestAUDIT019_RetryResumeSwitchAreDistinguishable proves the three recovery
// commands are each expressible and produce distinguishable durable records
// against real SQLite, and that a switch's persisted row names the exact
// from/to identity while retry/resume keep the identical one.
func TestAUDIT019_RetryResumeSwitchAreDistinguishable(t *testing.T) {
	repositories := mustOpenAudit019Repositories(t)
	projectID, repositoryID := mustCreateForecastFixtureProjectAndRepository(t, repositories)
	taskID, err := domain.NewTaskID()
	if err != nil {
		t.Fatal(err)
	}
	mustCreateForecastFixtureTask(t, repositories, projectID, repositoryID, taskID)
	fromRegistered, fromModel := mustRegisterAudit019Provider(t, repositories, "audit019from")
	toRegistered, toModel := mustRegisterAudit019Provider(t, repositories, "audit019to")

	service, err := NewProviderRecoveryDecisionService(repositories)
	if err != nil {
		t.Fatal(err)
	}

	retryRequest := mustPlanExhaustedAudit019Request(
		t, repositories, taskID, fromRegistered, fromModel, "audit019-retry-source",
	)
	retryDecision, err := service.Retry(t.Context(), retryRequest.ID, "audit019-retry-choice")
	if err != nil {
		t.Fatal(err)
	}
	if retryDecision.Action != storage.ProviderRecoveryActionRetry ||
		retryDecision.From != retryDecision.To || retryDecision.DecisionID != nil {
		t.Fatalf("retry decision = %#v", retryDecision)
	}

	resumeRequest := mustPlanExhaustedAudit019Request(
		t, repositories, taskID, fromRegistered, fromModel, "audit019-resume-source",
	)
	resumeDecision, err := service.Resume(t.Context(), resumeRequest.ID, true, "audit019-resume-choice")
	if err != nil {
		t.Fatal(err)
	}
	if resumeDecision.Action != storage.ProviderRecoveryActionResume ||
		resumeDecision.From != resumeDecision.To || resumeDecision.DecisionID != nil {
		t.Fatalf("resume decision = %#v", resumeDecision)
	}

	switchRequest := mustPlanExhaustedAudit019Request(
		t, repositories, taskID, fromRegistered, fromModel, "audit019-switch-source",
	)
	target := storage.ProviderIdentitySnapshot{
		ProviderID: toRegistered.ProviderID, AdapterName: toModel.Provider.Adapter,
		AdapterVersion: toModel.Provider.AdapterVersion, ProviderVersion: toModel.Provider.ProviderVersion,
		ModelIdentifier: toModel.Model, ModelVersion: toModel.Revision,
	}
	currentIdentity := identitySnapshotToModelIdentity(storage.ProviderIdentitySnapshot{
		ProviderID: fromRegistered.ProviderID, AdapterName: fromModel.Provider.Adapter,
		AdapterVersion: fromModel.Provider.AdapterVersion, ProviderVersion: fromModel.Provider.ProviderVersion,
		ModelIdentifier: fromModel.Model, ModelVersion: fromModel.Revision,
	})
	targetIdentity := identitySnapshotToModelIdentity(target)
	authority := providers.ProviderSwitchAuthority{
		DecisionID: "audit019-switch-authority-1", Approved: true,
		From: currentIdentity, To: targetIdentity,
	}
	switchDecision, err := service.SwitchProvider(
		t.Context(), switchRequest.ID, target, authority, "audit019-switch-choice",
	)
	if err != nil {
		t.Fatal(err)
	}
	if switchDecision.Action != storage.ProviderRecoveryActionSwitchProvider ||
		switchDecision.From == switchDecision.To ||
		switchDecision.DecisionID == nil || *switchDecision.DecisionID != authority.DecisionID ||
		switchDecision.To != target {
		t.Fatalf("switch decision = %#v, want to=%#v", switchDecision, target)
	}
	if switchDecision.From.ProviderID != fromRegistered.ProviderID {
		t.Fatalf("switch decision from-provider = %v, want %v",
			switchDecision.From.ProviderID, fromRegistered.ProviderID)
	}

	// The three actions are visibly distinct, not merely internally tagged
	// differently: three different requests, three different persisted
	// actions.
	actions := map[storage.ProviderRecoveryAction]bool{
		retryDecision.Action: true, resumeDecision.Action: true, switchDecision.Action: true,
	}
	if len(actions) != 3 {
		t.Fatalf("retry/resume/switch actions were not all distinct: %#v", actions)
	}
}

// TestAUDIT019_SilentProviderOrModelSwapIsRefusedNeverRecorded is the fixture
// that would catch a silent swap. It exercises SwitchProvider three ways a
// caller could try to make an unauthorized identity change look legitimate,
// and asserts BOTH that the call is refused AND that nothing was persisted --
// a refused switch and a silently-applied one must never be indistinguishable
// from what is left in the database afterward.
func TestAUDIT019_SilentProviderOrModelSwapIsRefusedNeverRecorded(t *testing.T) {
	repositories := mustOpenAudit019Repositories(t)
	projectID, repositoryID := mustCreateForecastFixtureProjectAndRepository(t, repositories)
	taskID, err := domain.NewTaskID()
	if err != nil {
		t.Fatal(err)
	}
	mustCreateForecastFixtureTask(t, repositories, projectID, repositoryID, taskID)
	fromRegistered, fromModel := mustRegisterAudit019Provider(t, repositories, "audit019silentfrom")
	toRegistered, toModel := mustRegisterAudit019Provider(t, repositories, "audit019silentto")

	service, err := NewProviderRecoveryDecisionService(repositories)
	if err != nil {
		t.Fatal(err)
	}
	target := storage.ProviderIdentitySnapshot{
		ProviderID: toRegistered.ProviderID, AdapterName: toModel.Provider.Adapter,
		AdapterVersion: toModel.Provider.AdapterVersion, ProviderVersion: toModel.Provider.ProviderVersion,
		ModelIdentifier: toModel.Model, ModelVersion: toModel.Revision,
	}
	currentIdentity := identitySnapshotToModelIdentity(storage.ProviderIdentitySnapshot{
		ProviderID: fromRegistered.ProviderID, AdapterName: fromModel.Provider.Adapter,
		AdapterVersion: fromModel.Provider.AdapterVersion, ProviderVersion: fromModel.Provider.ProviderVersion,
		ModelIdentifier: fromModel.Model, ModelVersion: fromModel.Revision,
	})
	targetIdentity := identitySnapshotToModelIdentity(target)

	cases := []struct {
		name      string
		authority providers.ProviderSwitchAuthority
	}{
		{
			name: "unapproved authority",
			authority: providers.ProviderSwitchAuthority{
				DecisionID: "audit019-unapproved", Approved: false,
				From: currentIdentity, To: targetIdentity,
			},
		},
		{
			name: "authority naming the wrong from-identity",
			authority: providers.ProviderSwitchAuthority{
				DecisionID: "audit019-wrong-from", Approved: true,
				From: targetIdentity, To: targetIdentity,
			},
		},
		{
			name: "authority naming the wrong to-identity",
			authority: providers.ProviderSwitchAuthority{
				DecisionID: "audit019-wrong-to", Approved: true,
				From: currentIdentity, To: currentIdentity,
			},
		},
		{
			name:      "empty authority entirely",
			authority: providers.ProviderSwitchAuthority{},
		},
	}

	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			request := mustPlanExhaustedAudit019Request(
				t, repositories, taskID, fromRegistered, fromModel,
				"audit019-silent-"+testCase.name,
			)
			_, err := service.SwitchProvider(
				t.Context(), request.ID, target, testCase.authority,
				"audit019-silent-choice-"+testCase.name,
			)
			if err == nil {
				t.Fatalf("switch with %s was NOT refused", testCase.name)
			}
			if !errors.Is(err, providers.ErrProviderSwitchAuthorityRequired) {
				t.Fatalf("refusal error = %v, want ErrProviderSwitchAuthorityRequired", err)
			}
			decisions, listErr := repositories.ListProviderRecoveryDecisions(t.Context(), request.ID)
			if listErr != nil {
				t.Fatal(listErr)
			}
			if len(decisions) != 0 {
				t.Fatalf("a refused switch (%s) was recorded anyway: %#v", testCase.name, decisions)
			}
		})
	}
}

// TestAUDIT019_ResumeWithoutCheckpointIsRefused proves resume is unavailable
// -- and records nothing -- exactly when providers.RetryExhaustedChoices
// says it should be.
func TestAUDIT019_ResumeWithoutCheckpointIsRefused(t *testing.T) {
	repositories := mustOpenAudit019Repositories(t)
	projectID, repositoryID := mustCreateForecastFixtureProjectAndRepository(t, repositories)
	taskID, err := domain.NewTaskID()
	if err != nil {
		t.Fatal(err)
	}
	mustCreateForecastFixtureTask(t, repositories, projectID, repositoryID, taskID)
	registered, model := mustRegisterAudit019Provider(t, repositories, "audit019noresume")
	request := mustPlanExhaustedAudit019Request(
		t, repositories, taskID, registered, model, "audit019-no-resume-source",
	)
	service, err := NewProviderRecoveryDecisionService(repositories)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := service.Resume(t.Context(), request.ID, false, "audit019-no-resume-choice"); err == nil {
		t.Fatal("resume without a checkpoint was not refused")
	}
	decisions, err := repositories.ListProviderRecoveryDecisions(t.Context(), request.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(decisions) != 0 {
		t.Fatalf("a refused resume was recorded anyway: %#v", decisions)
	}
}
