// Package coordinator: turning a requirement into a startable task.
//
// This closes the gap between a user submitting a requirement and the agent
// loop being able to begin. Before this, TaskPreflightService had a complete
// lifecycle (ForecastTask, BindExecution, Prepare, Start, RecordOutcome) with
// no production caller, and TaskForecastInput was constructed only in tests,
// so nothing could actually start work.
//
// DESIGN DECISION worth knowing: the caller DECLARES the task's shape
// (class, risk, required assurance, affected hints, toolchain bindings,
// requested authority) rather than this service inferring it. No requirement
// classifier exists in the repository, and inventing one here would mean
// either a speculative model call or keyword guessing — both of which would
// put an unmeasured guess inside the fingerprint that gates memory retrieval
// and routing. docs/plan.md §5 also treats scope as something the user
// approves, not something the system decides silently. The cost is that a
// caller must supply these; the benefit is that nothing here fabricates a
// fact the system cannot observe.
package coordinator

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/fingerprint"
	"codeflux.dev/codeflux/internal/forecast"
	"codeflux.dev/codeflux/internal/policy"
	"codeflux.dev/codeflux/internal/providers"
	"codeflux.dev/codeflux/internal/storage"
)

// MaximumRequirementBytes bounds a submitted requirement.
const MaximumRequirementBytes = 32 * 1024

// TaskIntakeRequest is everything needed to turn one requirement into a
// prepared, startable task.
//
// Fields with no observable source are declared, never guessed. Where a
// field has a safe conventional default it may be left zero; those defaults
// are documented on each field and applied in applyIntakeDefaults.
type TaskIntakeRequest struct {
	ThreadID         domain.ThreadID
	RequestMessageID *domain.MessageID
	Requirement      string

	// TaskClass, RiskLevel, and RequiredAssurance describe the task's shape
	// and correctness floor. RiskLevel and RequiredAssurance default
	// conservatively (see applyIntakeDefaults); TaskClass is required
	// because no default is honest across documentation, migration, and
	// security work.
	TaskClass         fingerprint.TaskClass
	RiskLevel         domain.RiskLevel
	RequiredAssurance domain.AssuranceLevel

	// PolicyPreset and ReasoningEffort select the fixed routing policy.
	// Both default to the balanced/standard pair.
	PolicyPreset    domain.PolicyPreset
	ReasoningEffort domain.ReasoningEffort

	// RepositoryRevision is the exact revision the task starts from. It is
	// required: a fingerprint bound to an unknown base cannot be compared
	// against prior work.
	RepositoryRevision string

	// Structured scope hints. Optional, but they are what lets project
	// memory find anything: retrieval matches on these, not on the
	// requirement prose.
	AffectedPaths      []string
	AffectedPackages   []string
	AffectedSymbols    []string
	ToolchainBindings  []fingerprint.ToolchainBinding
	RequestedAuthority []fingerprint.AuthorityClass

	RepositorySize forecast.RepositorySize

	// ToolConfigurationVersion and ValidationProfileVersion pin the
	// environment the forecast is made against. Both are required: a
	// forecast compared across different tool or validation configurations
	// is not comparable at all.
	ToolConfigurationVersion string
	ValidationProfileVersion string
	ValidationCommands       []string

	BaselineModelRevision string
	SettingsRevision      uint64
	IdempotencyKey        string

	// ModelOverride, HardBudgetOverride, and ReasoningEffortOverride are
	// explicit, attributable choices a person made in the composer before
	// this task existed (AUDIT-022, M17-082, M17-083, M17-084). Each is
	// nil/zero exactly when no override was requested; IntakeTask never
	// substitutes a default value in an unset override's place, and an
	// override that cannot be resolved (an unregistered provider, an
	// invalid amount) fails the whole intake rather than being silently
	// dropped.
	ModelOverride      *ComposerModelOverride
	HardBudgetOverride *domain.Money
	// ReasoningEffortOverride is deliberately a separate field from the
	// legacy ReasoningEffort above: ReasoningEffort always carries a value
	// (defaulted to standard by applyIntakeDefaults) because it is also the
	// declared task shape read elsewhere, while ReasoningEffortOverride
	// stays empty unless a person actually asked for a different reasoning
	// effort than the fixed baseline's. The persisted evidence of which
	// happened is policy.Snapshot.Source (fixed-baseline vs
	// manual-override), not this field's mere presence on the request.
	ReasoningEffortOverride domain.ReasoningEffort
}

// ComposerModelOverride is the model choice a person can express without
// knowing adapter-internal facts: which provider, which model, which
// revision. TaskPreflightService.resolveManualOverride resolves the adapter
// name/version and provider wire version from the provider's own registered
// configuration (storage.GetLatestProviderConfiguration) before this becomes
// the full providers.ModelIdentity policy.ManualOverride requires -- a
// partial identity is never guessed at.
type ComposerModelOverride struct {
	ProviderID domain.ProviderID
	Model      string
	Revision   string
}

// TaskIntakeResult is the created task and its prepared preflight, ready to
// present for approval and then start.
type TaskIntakeResult struct {
	Task storage.Task
	// Budget is the hard budget the selected fixed policy materialized for
	// this task, not one the caller chose.
	Budget storage.BudgetSnapshot
	// Forecasted is the immutable policy, effort forecast, and budget to
	// PRESENT for approval. It is not an execution binding: binding a
	// preflight requires the task to be Ready, and reaching Ready requires
	// a granted approval, so BindExecution is deliberately a separate step
	// the user's decision gates.
	Forecasted ForecastedTask
}

// IntakeTask creates a task from a requirement and prepares it for
// execution: it resolves the thread's project and repository, records the
// task and its hard budget, builds the real structured fingerprint, and runs
// the fixed-policy preflight — which consults project memory before planning.
//
// It deliberately stops before binding an execution preflight. Binding
// requires the task to be Ready, and a task only reaches Ready through a
// granted approval, so scope, forecast, and budget are presented first and
// the user's decision gates everything after — docs/plan.md §5's approval
// step, enforced by the task state machine rather than by convention.
func (service *TaskPreflightService) IntakeTask(
	ctx context.Context,
	request TaskIntakeRequest,
) (TaskIntakeResult, error) {
	if service == nil || service.store == nil {
		return TaskIntakeResult{}, errors.New("task preflight service is unavailable")
	}
	request = applyIntakeDefaults(request)
	if err := validateTaskIntakeRequest(request); err != nil {
		return TaskIntakeResult{}, err
	}

	thread, err := service.store.GetThread(ctx, request.ThreadID)
	if err != nil {
		return TaskIntakeResult{}, err
	}

	var task storage.Task
	if request.RequestMessageID != nil {
		existing, found, findErr := service.store.GetTaskByRequestMessage(ctx, *request.RequestMessageID)
		if findErr != nil {
			return TaskIntakeResult{}, findErr
		}
		if found {
			if existing.ThreadID != thread.ID || existing.RepositoryID != thread.RepositoryID ||
				existing.State != domain.TaskStateDraft {
				return TaskIntakeResult{}, fmt.Errorf(
					"%w: request message is already bound to an incompatible task",
					storage.ErrConflict)
			}
			task = existing
			request.PolicyPreset = existing.PolicyPreset
			request.ReasoningEffort = existing.ReasoningEffort
			request.RiskLevel = existing.RiskLevel
			request.RequiredAssurance = existing.RequiredAssurance
		}
	}
	if task.ID.IsZero() {
		taskID, newErr := domain.NewTaskID()
		if newErr != nil {
			return TaskIntakeResult{}, newErr
		}
		task, err = service.store.CreateTask(ctx, storage.CreateTask{
			ID: taskID, ThreadID: thread.ID, RepositoryID: thread.RepositoryID,
			RequestMessageID: request.RequestMessageID,
			PolicyPreset:     request.PolicyPreset, ReasoningEffort: request.ReasoningEffort,
			RiskLevel: request.RiskLevel, RequiredAssurance: request.RequiredAssurance,
			SettingsRevision: request.SettingsRevision, IdempotencyKey: request.IdempotencyKey,
		})
		if err != nil {
			return TaskIntakeResult{}, err
		}
	}
	// The decided risk level becomes the task's durable initial
	// classification here, at the decision site. Nothing else writes the
	// initial row: ValidationReviewWorkflow's own recorder has no production
	// caller, so every engine-driven run reached completion with a decided
	// risk level and no classification -- and the final evidence report's
	// risk snapshot then refused to seal over a row that never existed
	// (measured 2026-08-27 on the mounted drive and AUDIT-009f2/f3). No
	// change signals exist yet at intake; the classification is the decided
	// level as an explicit floor, and later evidence can only escalate it.
	if _, riskErr := service.store.GetLatestTaskRiskClassification(ctx, task.ID); riskErr != nil {
		if !errors.Is(riskErr, storage.ErrNotFound) {
			return TaskIntakeResult{}, riskErr
		}
		if _, recordErr := service.store.RecordInitialTaskRiskClassification(
			ctx, task.ID, nil, request.RiskLevel,
		); recordErr != nil {
			return TaskIntakeResult{}, fmt.Errorf(
				"record the intake risk classification: %w", recordErr)
		}
	}

	// The hard budget is NOT supplied by the caller: ForecastTask
	// materializes it from the selected fixed policy's own BudgetDefaults,
	// so the correctness/cost floor comes from policy rather than from
	// whoever submitted the requirement. Intake only mints the identity that
	// budget account will carry.
	budgetID, err := domain.NewBudgetID()
	if err != nil {
		return TaskIntakeResult{}, err
	}

	// Counterfactual eligibility is advisory-only shadow telemetry for a
	// later routing study (docs/plan.md §29 Phases 3-5). Adaptive routing is
	// off through prototype exit, so intake records the honest state --
	// ineligible, with the reason -- rather than silently claiming a task is
	// enrolled in a study that is not running.
	eligibility, err := forecast.NewCounterfactualEligibility(false, []string{
		"adaptive routing is disabled until the fixed-policy evidence gate passes",
	})
	if err != nil {
		return TaskIntakeResult{}, err
	}

	forecastInput := TaskForecastInput{
		TaskID:                task.ID,
		BudgetID:              budgetID,
		BaselineModelRevision: request.BaselineModelRevision,
		RepositoryRevision:    request.RepositoryRevision,
		Fingerprint: fingerprint.ExactFingerprintInput{
			Project:            thread.ProjectID,
			Repository:         thread.RepositoryID,
			BaseRevision:       domain.RevisionBinding{Known: true, ExactRevision: request.RepositoryRevision},
			TaskClass:          request.TaskClass,
			AffectedPaths:      request.AffectedPaths,
			AffectedPackages:   request.AffectedPackages,
			AffectedSymbols:    request.AffectedSymbols,
			Bindings:           request.ToolchainBindings,
			Risk:               request.RiskLevel,
			RequiredAssurance:  request.RequiredAssurance,
			RequestedAuthority: request.RequestedAuthority,
		},
		TaskClass:                forecast.TaskClass(request.TaskClass),
		RepositorySize:           request.RepositorySize,
		ValidationCommands:       request.ValidationCommands,
		ToolConfigurationVersion: request.ToolConfigurationVersion,
		ValidationProfileVersion: request.ValidationProfileVersion,
		Eligibility:              eligibility,
		PolicyIdempotencyKey:     "intake-policy:" + request.IdempotencyKey,
		ForecastIdempotencyKey:   "intake-forecast:" + request.IdempotencyKey,
	}
	// AUDIT-022 (M17-083, M17-084): resolved BEFORE forecasting, so an
	// override that cannot be resolved (an unregistered provider, an
	// invalid identity) fails the intake rather than silently forecasting
	// against the fixed baseline and reporting success.
	manualOverride, err := service.resolveManualOverride(ctx, request)
	if err != nil {
		return TaskIntakeResult{}, fmt.Errorf("resolve manual policy override: %w", err)
	}
	forecastInput.Override = manualOverride
	forecasted, err := service.ForecastTask(ctx, forecastInput)
	if err != nil {
		return TaskIntakeResult{}, err
	}

	// AUDIT-022 (M17-082): the hard budget override replaces only the
	// materialized hard-stop cost; every other budget dimension the
	// selected policy set stays exactly what ForecastTask already recorded.
	if request.HardBudgetOverride != nil {
		requested, err := forecasted.Selected.BudgetDefaults.Materialize(forecasted.Budget.BudgetID)
		if err != nil {
			return TaskIntakeResult{}, fmt.Errorf("materialize budget for hard budget override: %w", err)
		}
		requested.HardStopCost = *request.HardBudgetOverride
		if err := requested.Validate(); err != nil {
			return TaskIntakeResult{}, fmt.Errorf("hard budget override: %w", err)
		}
		_, snapshot, err := service.store.AdjustBudgetBeforeApproval(ctx, storage.AdjustPreApprovalBudget{
			BudgetID:               forecasted.Budget.BudgetID,
			ExpectedBudgetRevision: forecasted.Budget.Revision,
			ExpectedLimitRevision:  forecasted.Budget.LimitRevision,
			Requested:              requested,
			Actor:                  "task-composer",
			AuthorityReference:     request.IdempotencyKey,
			Reason:                 "hard budget override requested via task composer at creation",
			IdempotencyKey:         "intake-budget-override:" + request.IdempotencyKey,
		})
		if err != nil {
			return TaskIntakeResult{}, fmt.Errorf("apply hard budget override: %w", err)
		}
		forecasted.Budget = snapshot
	}

	return TaskIntakeResult{Task: task, Budget: forecasted.Budget, Forecasted: forecasted}, nil
}

// resolveManualOverride turns a composer-level model and/or reasoning-effort
// override into the policy.ManualOverride the fixed-policy engine
// understands, or returns nil when neither was requested.
//
// A reasoning-only override (no model chosen) keeps the fixed baseline
// model identity so only reasoning effort changes; an explicit model
// override is resolved against the provider's own registered configuration
// rather than trusting a caller-supplied adapter/version, because a browser
// inventing those facts is exactly the guess TaskIntakeRequest's own design
// doc comment refuses to make.
func (service *TaskPreflightService) resolveManualOverride(
	ctx context.Context,
	request TaskIntakeRequest,
) (*policy.ManualOverride, error) {
	if request.ModelOverride == nil && request.ReasoningEffortOverride == "" {
		return nil, nil
	}
	reasoning := request.ReasoningEffortOverride
	if reasoning == "" {
		reasoning = policy.FixedBaselineReasoning
	}
	model := providers.ModelIdentity{
		Provider: providers.ProviderIdentity{
			Adapter: policy.FixedBaselineAdapter, AdapterVersion: policy.FixedBaselineAdapterVersion,
			Provider: policy.FixedBaselineProvider, ProviderVersion: policy.FixedBaselineProviderVersion,
		},
		Model: policy.FixedBaselineModel, Revision: request.BaselineModelRevision,
	}
	if request.ModelOverride != nil {
		configuration, err := service.store.GetLatestProviderConfiguration(ctx, request.ModelOverride.ProviderID)
		if err != nil {
			return nil, fmt.Errorf("resolve model override provider configuration: %w", err)
		}
		model = providers.ModelIdentity{
			Provider: providers.ProviderIdentity{
				Adapter: configuration.AdapterName, AdapterVersion: configuration.AdapterVersion,
				Provider: request.ModelOverride.ProviderID.String(), ProviderVersion: configuration.ProviderVersion,
			},
			Model: request.ModelOverride.Model, Revision: request.ModelOverride.Revision,
		}
	}
	return &policy.ManualOverride{
		Model: model, Reasoning: reasoning,
		Actor:              "task-composer",
		AuthorityReference: request.IdempotencyKey,
		Reason:             "requested via task composer at creation",
	}, nil
}

// applyIntakeDefaults fills the fields with a safe conventional default.
// Every default here is conservative: it can only narrow what the task is
// permitted to do, never widen it.
func applyIntakeDefaults(request TaskIntakeRequest) TaskIntakeRequest {
	if request.PolicyPreset == "" {
		request.PolicyPreset = domain.PolicyPresetBalanced
	}
	if request.ReasoningEffort == "" {
		request.ReasoningEffort = domain.ReasoningEffortStandard
	}
	if request.RiskLevel == "" {
		// Routine is the floor, not a claim the work is safe: risk is
		// re-classified from the real diff at review time (§22), and the
		// router may only strengthen a floor, never weaken it.
		//
		// The floor is read from the requirement by the product's own
		// deterministic analysis, which is the same function the store applies
		// to the stored message when a run records what it is doing. Defaulting
		// to routine regardless of the text made the two disagree for any
		// request the analysis reads as heavier — one naming four files, say —
		// and the store then refused the requirement, the plan, and with them
		// every record the run would have left behind.
		request.RiskLevel = domain.RiskLevelRoutine
		if analysis, err := storage.AnalyzeTaskRequirement(
			strings.TrimSpace(request.Requirement),
		); err == nil {
			request.RiskLevel = analysis.RiskLevel
		}
	}
	if request.RequiredAssurance == "" {
		request.RequiredAssurance = domain.AssuranceLevelRuntimeOnly
	}
	if request.IdempotencyKey == "" {
		request.IdempotencyKey = "intake:" + request.ThreadID.String()
	}
	return request
}

// validateTaskIntakeRequest rejects an intake that would put an unobservable
// or unbounded value into the fingerprint or the task record.
func validateTaskIntakeRequest(request TaskIntakeRequest) error {
	if request.ThreadID.IsZero() {
		return errors.New("thread ID must not be empty")
	}
	requirement := strings.TrimSpace(request.Requirement)
	if requirement == "" {
		return errors.New("requirement must not be empty")
	}
	if len(request.Requirement) > MaximumRequirementBytes {
		return fmt.Errorf("requirement exceeds %d bytes", MaximumRequirementBytes)
	}
	if request.TaskClass == "" {
		return errors.New("task class must be declared: no classifier exists, and guessing it would put an unmeasured value inside the retrieval fingerprint")
	}
	if request.RepositoryRevision == "" {
		return errors.New("repository revision must be declared: a fingerprint bound to an unknown base cannot be compared against prior work")
	}
	if strings.TrimSpace(request.ToolConfigurationVersion) == "" {
		return errors.New("tool configuration version must be declared: forecasts made against different tool configurations are not comparable")
	}
	if strings.TrimSpace(request.ValidationProfileVersion) == "" {
		return errors.New("validation profile version must be declared: it pins the correctness floor the forecast assumes")
	}
	if strings.TrimSpace(request.BaselineModelRevision) == "" {
		return errors.New("baseline model revision must be declared: a fixed routing policy cannot be bound to an unknown model, and cost comparisons against it would be meaningless")
	}
	return nil
}
