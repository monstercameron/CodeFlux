package coordinator

import (
	"context"
	"errors"
	"math"
	"strings"
	"testing"

	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/providers"
	"codeflux.dev/codeflux/internal/storage"
)

func TestAUDIT009e3_ExactBudgetControlsEveryProviderIOBoundary(t *testing.T) {
	for _, boundary := range []string{
		"before-intent",
		"after-intent",
		"after-effect",
		"after-outcome",
	} {
		t.Run(boundary, func(t *testing.T) {
			fixture := newAUDIT009dFixtureWithSettings(t, true)
			budget, err := fixture.repositories.GetBudgetSnapshot(
				t.Context(), fixture.taskID,
			)
			if err != nil {
				t.Fatal(err)
			}
			executor := &audit009eBudgetExecutor{
				repositories: fixture.repositories,
			}
			service, err := newBudgetedProviderExecutionService(
				executor, fixture.repositories,
			)
			if err != nil {
				t.Fatal(err)
			}
			input := audit009eBudgetRequest(t, fixture, budget, boundary)
			switch boundary {
			case "before-intent":
				_, err = service.Execute(t.Context(), input)
				if !errors.Is(err, storage.ErrBudgetExhausted) || executor.calls != 0 {
					t.Fatalf("pre-I/O refusal = calls %d, error %v", executor.calls, err)
				}
				assertAUDIT009eBudgetRows(t, fixture.repositories, 0)
			case "after-intent":
				executor.err = context.Canceled
				result, executeErr := service.Execute(t.Context(), input)
				if !errors.Is(executeErr, context.Canceled) || executor.calls != 1 ||
					result.Provider.Accounting.AttemptCount != 0 ||
					result.Budget.ReservedCost.Numerator != 0 ||
					result.Budget.ReservedTokens != 0 {
					t.Fatalf("cancelled pre-I/O result = %#v, calls %d, error %v", result, executor.calls, executeErr)
				}
				assertAUDIT009eBudgetRows(t, fixture.repositories, 1)
			case "after-effect":
				executor.err = providers.ErrTransport
				executor.result.Accounting.AttemptCount = 1
				result, executeErr := service.Execute(t.Context(), input)
				if !errors.Is(executeErr, providers.ErrTransport) || executor.calls != 1 ||
					!result.Budget.CostAccountingUnknown ||
					!result.Budget.TokenAccountingUnknown ||
					result.Budget.RemainingCost != nil ||
					result.Budget.RemainingTokens != nil {
					t.Fatalf("unknown post-effect result = %#v, calls %d, error %v", result, executor.calls, executeErr)
				}
				blocked := audit009eBudgetRequest(t, fixture, result.Budget, "known-small")
				_, blockedErr := service.Execute(t.Context(), blocked)
				if !errors.Is(blockedErr, storage.ErrBudgetAccountingUnknown) || executor.calls != 1 {
					t.Fatalf("unknown-accounting block = calls %d, error %v", executor.calls, blockedErr)
				}
				assertAUDIT009eBudgetRows(t, fixture.repositories, 1)
			case "after-outcome":
				executor.result.Accounting = storage.ProviderRequestAccountingSummary{
					AttemptCount: 1,
					Cost: &storage.ExactMinorCost{
						Numerator:   budget.HardCost.Numerator,
						Denominator: budget.HardCost.Denominator,
						Currency:    budget.HardCost.Currency,
					},
					Usage: domain.TokenUsage{Known: true, Input: 1},
				}
				result, executeErr := service.Execute(t.Context(), input)
				if executeErr != nil || executor.calls != 1 ||
					result.Budget.ActualKnownCost != *executor.result.Accounting.Cost ||
					result.Budget.ActualTokens != 1 ||
					!result.Budget.HardCapReached {
					t.Fatalf("known settlement = %#v, calls %d, error %v", result, executor.calls, executeErr)
				}
				blocked := audit009eBudgetRequest(t, fixture, result.Budget, "known-small")
				_, blockedErr := service.Execute(t.Context(), blocked)
				if !errors.Is(blockedErr, storage.ErrBudgetExhausted) || executor.calls != 1 {
					t.Fatalf("post-cap block = calls %d, error %v", executor.calls, blockedErr)
				}
				assertAUDIT009eBudgetRows(t, fixture.repositories, 1)
			}
		})
	}
}

type audit009eBudgetExecutor struct {
	repositories *storage.Repositories
	result       ProviderExecutionResult
	err          error
	calls        int
}

func (executor *audit009eBudgetExecutor) maximumPhysicalAttempts() int {
	return 1
}

func (executor *audit009eBudgetExecutor) getProviderLogicalRequest(
	ctx context.Context,
	requestID domain.ModelRequestID,
) (storage.ProviderLogicalRequest, error) {
	return executor.repositories.GetProviderLogicalRequest(ctx, requestID)
}

func (executor *audit009eBudgetExecutor) activateProviderLogicalRequest(
	ctx context.Context,
	logical storage.ProviderLogicalRequest,
) (storage.ProviderLogicalRequest, error) {
	return executor.repositories.TransitionProviderLogicalRequest(
		ctx, storage.TransitionProviderLogicalRequest{
			ID: logical.ID, ExpectedRevision: logical.Revision,
			From:             storage.ProviderLogicalRequestPlanned,
			To:               storage.ProviderLogicalRequestInFlight,
			AccountingStatus: storage.ProviderAccountingUnknown,
		},
	)
}

func (executor *audit009eBudgetExecutor) execute(
	context.Context,
	ExecuteProviderRequest,
) (ProviderExecutionResult, error) {
	executor.calls++
	return executor.result, executor.err
}

func audit009eBudgetRequest(
	t *testing.T,
	fixture audit009dFixture,
	budget storage.BudgetSnapshot,
	boundary string,
) ExecuteBudgetedProviderRequest {
	t.Helper()
	modelRequestID, err := domain.NewModelRequestID()
	if err != nil {
		t.Fatal(err)
	}
	if err := fixture.journal.recordModelRequest(t.Context(), modelRequestID); err != nil {
		t.Fatal(err)
	}
	price := audit009eBudgetPrice(t, budget, boundary)
	identity := providers.RequestIdentity{
		ModelRequestID: modelRequestID,
		Provider:       fixture.journal.model.Provider,
		Model:          fixture.journal.model,
		IdempotencyKey: "audit-009e3-" + modelRequestID.String(),
		RequestHash:    digestOf(modelRequestID.String()),
	}
	usage := providers.Usage{
		Known: true, Source: providers.UsageSourceEstimated, InputTokens: 1,
	}
	return ExecuteBudgetedProviderRequest{
		BudgetID: budget.BudgetID, TaskID: fixture.taskID, RunID: fixture.runID,
		PreflightRevision:       fixture.preflight,
		ExpectedBudgetRevision:  budget.Revision,
		ApprovedUsagePerAttempt: usage,
		Provider: ExecuteProviderRequest{
			Request:        providers.ModelRequest{Identity: identity},
			EstimatedUsage: usage,
			PriceSnapshot: &providers.PriceSnapshot{
				ID:    fixture.journal.provider.PricingRevisionID,
				Model: fixture.journal.model,
				Price: providers.TokenPrice{Input: price},
			},
		},
	}
}

func audit009eBudgetPrice(
	t *testing.T,
	budget storage.BudgetSnapshot,
	boundary string,
) providers.ExactAmount {
	t.Helper()
	numerator, denominator := int64(1), int64(1)
	if boundary == "before-intent" || boundary == "after-outcome" {
		numerator = budget.HardCost.Numerator
		denominator = budget.HardCost.Denominator
		if boundary == "before-intent" {
			if numerator > math.MaxInt64-denominator {
				t.Fatal("hard budget cannot be incremented for refusal test")
			}
			numerator += denominator
		}
		if numerator > math.MaxInt64/1_000_000 {
			t.Fatal("hard budget cannot be scaled to token pricing")
		}
		numerator *= 1_000_000
	}
	price, err := providers.NewExactAmount(
		strings.ToUpper(string(budget.HardCost.Currency)),
		numerator,
		denominator,
	)
	if err != nil {
		t.Fatal(err)
	}
	return price
}

func assertAUDIT009eBudgetRows(
	t *testing.T,
	repositories *storage.Repositories,
	want int,
) {
	t.Helper()
	rows, err := repositories.CountRowsForTest("budget_reservations")
	if err != nil || rows != want {
		t.Fatalf("budget reservation rows = %d, %v; want %d", rows, err, want)
	}
}
