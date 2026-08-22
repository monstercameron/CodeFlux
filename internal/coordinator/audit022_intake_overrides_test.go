package coordinator

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	codefluxv1 "codeflux.dev/codeflux/api/gen/codeflux/v1"
	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/fingerprint"
	"codeflux.dev/codeflux/internal/forecast"
	"codeflux.dev/codeflux/internal/policy"
	"codeflux.dev/codeflux/internal/providers"
	"codeflux.dev/codeflux/internal/retrieval"
	"codeflux.dev/codeflux/internal/storage"
)

// TestAUDIT022_UnsetOverridesAreRecordedAsUnsetNotDefaultedSilently proves the
// negative half of AUDIT-022: a task created with NO composer overrides
// records the fixed baseline as the fixed baseline, not as a manual override
// with the baseline's own values smuggled in. The distinction matters because
// policy.Snapshot.Source is the durable, independently readable fact a later
// reader relies on to tell "nobody asked for anything different" apart from
// "somebody asked for exactly the baseline."
func TestAUDIT022_UnsetOverridesAreRecordedAsUnsetNotDefaultedSilently(t *testing.T) {
	ctx := context.Background()
	repositories, retrievalService := mustOpenRetrievalRepositories(t)
	service, err := NewTaskPreflightService(repositories, retrievalService)
	if err != nil {
		t.Fatal(err)
	}
	thread := mustIntakeFixtureThread(t, repositories)

	result, err := service.IntakeTask(ctx, TaskIntakeRequest{
		ThreadID:                 thread.ID,
		Requirement:              "Add a health endpoint that returns 200 with a JSON body.",
		TaskClass:                fingerprint.TaskClassFeature,
		RepositoryRevision:       strings.Repeat("a", 40),
		BaselineModelRevision:    "fixture-model-2026-08-01",
		ToolConfigurationVersion: "tools-v1",
		ValidationProfileVersion: "profile-v1",
		RepositorySize:           forecast.RepositorySize{Files: 10, Bytes: 1_000},
		IdempotencyKey:           "audit022-unset",
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.Forecasted.Selected.Source != policy.SelectionSourceFixedBaseline ||
		result.Forecasted.Selected.ManualOverride != nil {
		t.Fatalf("unset overrides produced source=%s manual=%#v, want fixed-baseline and nil",
			result.Forecasted.Selected.Source, result.Forecasted.Selected.ManualOverride)
	}
	if result.Forecasted.Selected.Reasoning != policy.FixedBaselineReasoning {
		t.Fatalf("unset reasoning override changed the selected reasoning to %s", result.Forecasted.Selected.Reasoning)
	}

	// Independently re-read the durable row -- not just the in-memory return
	// value -- to prove the fact was actually persisted this way.
	persisted, err := repositories.GetTaskExecutionPolicy(ctx, result.Task.ID, result.Forecasted.Policy.Revision)
	if err != nil {
		t.Fatal(err)
	}
	if persisted.SelectionSource != policy.SelectionSourceFixedBaseline {
		t.Fatalf("persisted selection source = %s, want fixed-baseline", persisted.SelectionSource)
	}
}

// TestAUDIT022_FourOverridesSurviveRequestToTaskToPreflight is the positive
// end-to-end proof: policy, exact hard budget, model override, and
// reasoning-effort override -- each supplied the way a generated
// CreateTaskRequest would carry them -- survive into the authoritative task
// row, the persisted execution policy revision, the budget snapshot, and a
// bound execution preflight.
func TestAUDIT022_FourOverridesSurviveRequestToTaskToPreflight(t *testing.T) {
	ctx := context.Background()
	repositories, retrievalService := mustOpenRetrievalRepositories(t)
	service, err := NewTaskPreflightService(repositories, retrievalService)
	if err != nil {
		t.Fatal(err)
	}
	thread := mustIntakeFixtureThread(t, repositories)
	registered, model := mustRegisterAudit019Provider(t, repositories, "audit022model")

	usd, err := domain.ParseCurrencyCode("USD")
	if err != nil {
		t.Fatal(err)
	}
	hardBudget, err := domain.NewMoney(usd, 12_345)
	if err != nil {
		t.Fatal(err)
	}

	request := TaskIntakeRequest{
		ThreadID:                 thread.ID,
		Requirement:              "Add a health endpoint that returns 200 with a JSON body.",
		TaskClass:                fingerprint.TaskClassFeature,
		RepositoryRevision:       strings.Repeat("c", 40),
		BaselineModelRevision:    "fixture-model-2026-08-01",
		ToolConfigurationVersion: "tools-v1",
		ValidationProfileVersion: "profile-v1",
		RepositorySize:           forecast.RepositorySize{Files: 10, Bytes: 1_000},
		IdempotencyKey:           "audit022-four-overrides",

		PolicyPreset: domain.PolicyPresetFast,
		ModelOverride: &ComposerModelOverride{
			ProviderID: registered.ProviderID, Model: model.Model, Revision: model.Revision,
		},
		HardBudgetOverride:      &hardBudget,
		ReasoningEffortOverride: domain.ReasoningEffortMinimal,
	}
	result, err := service.IntakeTask(ctx, request)
	if err != nil {
		t.Fatal(err)
	}

	// 1. Policy preset survives onto the authoritative task row.
	if result.Task.PolicyPreset != domain.PolicyPresetFast {
		t.Fatalf("task policy preset = %s, want fast", result.Task.PolicyPreset)
	}
	rereadTask, err := repositories.GetTask(ctx, result.Task.ID)
	if err != nil {
		t.Fatal(err)
	}
	if rereadTask.PolicyPreset != domain.PolicyPresetFast {
		t.Fatalf("independently re-read task policy preset = %s, want fast", rereadTask.PolicyPreset)
	}

	// 2. Model override and reasoning-effort override survive into the
	// persisted, independently re-readable execution policy revision.
	if result.Forecasted.Selected.Source != policy.SelectionSourceManualOverride {
		t.Fatalf("selection source = %s, want manual-override", result.Forecasted.Selected.Source)
	}
	wantModel := providerModelIdentityFor(registered, model)
	if result.Forecasted.Selected.Model != wantModel {
		t.Fatalf("selected model = %#v, want %#v", result.Forecasted.Selected.Model, wantModel)
	}
	if result.Forecasted.Selected.Reasoning != domain.ReasoningEffortMinimal {
		t.Fatalf("selected reasoning = %s, want minimal", result.Forecasted.Selected.Reasoning)
	}
	persistedPolicy, err := repositories.GetTaskExecutionPolicy(ctx, result.Task.ID, result.Forecasted.Policy.Revision)
	if err != nil {
		t.Fatal(err)
	}
	if persistedPolicy.SelectionSource != policy.SelectionSourceManualOverride {
		t.Fatalf("persisted selection source = %s, want manual-override", persistedPolicy.SelectionSource)
	}
	var persistedSnapshot policy.Snapshot
	if err := json.Unmarshal([]byte(persistedPolicy.CanonicalJSON), &persistedSnapshot); err != nil {
		t.Fatal(err)
	}
	if persistedSnapshot.Model != wantModel || persistedSnapshot.Reasoning != domain.ReasoningEffortMinimal {
		t.Fatalf("persisted canonical snapshot = %#v, want model=%#v reasoning=minimal",
			persistedSnapshot, wantModel)
	}

	// 3. The exact hard budget override survives into the budget snapshot,
	// as an exact integer -- never a float, never rounded.
	if result.Budget.HardCost.Numerator != 12_345 || result.Budget.HardCost.Denominator != 1 ||
		result.Budget.HardCost.Currency != usd {
		t.Fatalf("budget hard cost = %#v, want exact 12345/1 USD", result.Budget.HardCost)
	}
	rereadBudget, err := repositories.GetBudgetSnapshot(ctx, result.Task.ID)
	if err != nil {
		t.Fatal(err)
	}
	if rereadBudget.HardCost.Numerator != 12_345 || rereadBudget.HardCost.Denominator != 1 {
		t.Fatalf("independently re-read budget hard cost = %#v, want exact 12345/1", rereadBudget.HardCost)
	}

	// 4. result.Forecasted IS the preflight presentation surface
	// (TaskIntakeResult's own doc comment: "the immutable policy, forecast,
	// and budget to PRESENT for approval"). BindExecution additionally
	// requires the task to already be at Ready, which only a granted
	// approval produces -- outside IntakeTask's own contract and this
	// ticket's scope -- so it is deliberately not exercised here.
	if result.Forecasted.Policy.Revision == 0 || result.Forecasted.Forecast.Revision == 0 {
		t.Fatalf("forecasted presentation is missing an immutable revision: %#v", result.Forecasted)
	}
}

// TestAUDIT022_UnregisteredModelOverrideProviderIsRefusedNeverSilentlyDropped
// is the fixture that would catch a dropped override: naming a provider that
// was never registered must fail the whole intake rather than silently
// forecasting against the fixed baseline as though no override had been
// requested.
func TestAUDIT022_UnregisteredModelOverrideProviderIsRefusedNeverSilentlyDropped(t *testing.T) {
	ctx := context.Background()
	repositories, retrievalService, path := mustOpenAudit022Repositories(t)
	service, err := NewTaskPreflightService(repositories, retrievalService)
	if err != nil {
		t.Fatal(err)
	}
	thread := mustIntakeFixtureThread(t, repositories)

	unregisteredProviderID, err := domain.NewProviderID()
	if err != nil {
		t.Fatal(err)
	}

	idempotencyKey := "audit022-unregistered-provider"
	result, err := service.IntakeTask(ctx, TaskIntakeRequest{
		ThreadID:                 thread.ID,
		Requirement:              "Add a health endpoint that returns 200 with a JSON body.",
		TaskClass:                fingerprint.TaskClassFeature,
		RepositoryRevision:       strings.Repeat("d", 40),
		BaselineModelRevision:    "fixture-model-2026-08-01",
		ToolConfigurationVersion: "tools-v1",
		ValidationProfileVersion: "profile-v1",
		RepositorySize:           forecast.RepositorySize{Files: 10, Bytes: 1_000},
		IdempotencyKey:           idempotencyKey,
		ModelOverride: &ComposerModelOverride{
			ProviderID: unregisteredProviderID, Model: "ghost-model", Revision: "1",
		},
	})
	// The whole intake fails honestly -- result is the zero value -- rather
	// than partially succeeding with the override quietly dropped and the
	// task left forecasted against the fixed baseline as though nobody had
	// asked for anything different.
	if err == nil {
		t.Fatal("an override naming an unregistered provider must be refused")
	}
	if !errors.Is(err, storage.ErrProviderNotConfigured) {
		t.Fatalf("refusal error = %v, want ErrProviderNotConfigured", err)
	}
	if !result.Task.ID.IsZero() {
		t.Fatalf("a refused intake must not return a usable task result, got %#v", result)
	}

	// The task row CreateTask minted before the override was resolved is
	// real (IntakeTask creates it before forecasting, matching every other
	// forecast-time validation failure in this file), but it durably has NO
	// execution policy revision -- so even that partial row cannot be
	// mistaken for one whose override was silently applied or dropped.
	// Independently locate it by its idempotency key, the same key
	// GetTaskByRequestMessage-style lookups use, via a raw read against the
	// same on-disk database this test's own repositories opened.
	taskID := mustFindTaskIDByIdempotencyKey(t, path, idempotencyKey)
	if _, err := repositories.GetTaskExecutionPolicy(ctx, taskID, 1); !errors.Is(err, storage.ErrNotFound) {
		t.Fatalf("execution policy lookup after a refused override = %v, want not-found", err)
	}
}

// mustOpenAudit022Repositories mirrors mustOpenRetrievalRepositories
// (task_preflight_test.go) but additionally returns the database's own file
// path, which mustFindTaskIDByIdempotencyKey needs to open a second raw
// connection -- the same pattern episode_lifecycle_test.go's
// mustOpenEpisodeLifecycleRepositories documents, needed here because
// *storage.Repositories keeps its *sql.DB unexported.
func mustOpenAudit022Repositories(t *testing.T) (*storage.Repositories, *retrieval.Service, string) {
	t.Helper()
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "audit022-intake-overrides.sqlite")
	database, err := storage.Open(ctx, storage.OpenOptions{Path: path})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := database.Close(context.Background()); err != nil {
			t.Errorf("close audit022 fixture database: %v", err)
		}
	})
	if _, err := database.Migrate(ctx, storage.MigrationOptions{
		ApplicationVersion: "audit022-intake-overrides-test",
		BackupDirectory:    filepath.Join(t.TempDir(), "backups"),
	}); err != nil {
		t.Fatal(err)
	}
	repositories, err := storage.NewRepositories(database, nil)
	if err != nil {
		t.Fatal(err)
	}
	retrievalService, err := retrieval.NewService(repositories)
	if err != nil {
		t.Fatal(err)
	}
	return repositories, retrievalService, path
}

// mustFindTaskIDByIdempotencyKey reads the task minted for idempotencyKey
// directly, the same "raw SQL fixture setup" pattern internal/storage's own
// tests use (and internal/coordinator's episode_lifecycle_test.go documents)
// to reach a fact no exported repository method surfaces on its own --
// tasks are found by thread or by request message, never by idempotency key.
func mustFindTaskIDByIdempotencyKey(
	t *testing.T, path string, idempotencyKey string,
) domain.TaskID {
	t.Helper()
	raw, err := sql.Open("sqlite", "file:"+filepath.ToSlash(path)+"?_pragma=busy_timeout(5000)")
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := raw.Close(); err != nil {
			t.Errorf("close raw task lookup connection: %v", err)
		}
	}()
	var value string
	if err := raw.QueryRowContext(
		context.Background(),
		`SELECT id FROM tasks WHERE idempotency_key = ?`, idempotencyKey,
	).Scan(&value); err != nil {
		t.Fatalf("find task by idempotency key: %v", err)
	}
	taskID, err := domain.ParseTaskID(value)
	if err != nil {
		t.Fatal(err)
	}
	return taskID
}

// TestAUDIT022_HardBudgetOverrideIsExactIntegerMinorUnitsStructurally is the
// structural assertion SHARED2 asks for: no float32/float64 anywhere in the
// hard-budget-override code path, and both the domain and wire Money types
// carry minor units as a plain integer.
func TestAUDIT022_HardBudgetOverrideIsExactIntegerMinorUnitsStructurally(t *testing.T) {
	domainField, ok := reflect.TypeOf(domain.Money{}).FieldByName("MinorUnits")
	if !ok || domainField.Type.Kind() != reflect.Int64 {
		t.Fatalf("domain.Money.MinorUnits kind = %v, want int64", domainField.Type.Kind())
	}
	wireField, ok := reflect.TypeOf(codefluxv1.Money{}).FieldByName("MinorUnits")
	if !ok || wireField.Type.Kind() != reflect.Int64 {
		t.Fatalf("codefluxv1.Money.MinorUnits kind = %v, want int64", wireField.Type.Kind())
	}
	storageField, ok := reflect.TypeOf(storage.ExactMinorCost{}).FieldByName("Numerator")
	if !ok || storageField.Type.Kind() != reflect.Int64 {
		t.Fatalf("storage.ExactMinorCost.Numerator kind = %v, want int64", storageField.Type.Kind())
	}

	source := readCoordinatorSource(t, "task_intake.go")
	fileSet := token.NewFileSet()
	file, err := parser.ParseFile(fileSet, "task_intake.go", source, 0)
	if err != nil {
		t.Fatal(err)
	}
	ast.Inspect(file, func(node ast.Node) bool {
		identifier, ok := node.(*ast.Ident)
		if !ok {
			return true
		}
		if identifier.Name == "float32" || identifier.Name == "float64" {
			t.Fatalf("task_intake.go names %s; the hard budget path must stay exact-integer, never floating point",
				identifier.Name)
		}
		return true
	})
}

// providerModelIdentityFor builds the exact providers.ModelIdentity
// resolveManualOverride should have produced for an explicit model override
// against a provider registered by mustRegisterAudit019Provider: the same
// adapter name, adapter version, and provider version that registration
// itself recorded (GetLatestProviderConfiguration reads them back), the
// provider's own stable identity string, and the override's own model and
// revision.
func providerModelIdentityFor(
	registered storage.RegisteredProvider,
	model providers.ModelIdentity,
) providers.ModelIdentity {
	return providers.ModelIdentity{
		Provider: providers.ProviderIdentity{
			Adapter: model.Provider.Adapter, AdapterVersion: model.Provider.AdapterVersion,
			Provider: registered.ProviderID.String(), ProviderVersion: model.Provider.ProviderVersion,
		},
		Model: model.Model, Revision: model.Revision,
	}
}
