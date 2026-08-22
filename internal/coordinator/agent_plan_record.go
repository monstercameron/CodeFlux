package coordinator

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	agentloop "codeflux.dev/codeflux/internal/agent"
	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/executor"
	"codeflux.dev/codeflux/internal/storage"
)

// durablePlan is the recorded plan a run's work is attributed to.
//
// Every graph node an operation produces binds to a plan revision, so a run
// that recorded no plan could not draw a single thing it did: the diagram
// refused each operation with a constraint failure and the panel stayed empty.
// This records the plan the run is actually about to carry out.
type durablePlan struct {
	Revision uint64
	Steps    map[string]string
}

func (execution *AgentExecution) approveCompiledDurablePlan(ctx context.Context, taskID domain.TaskID) error {
	return execution.approveCurrentDurablePlan(
		ctx,
		taskID,
		"sealed hostile review approved the compiled adaptive implementation plan",
		"sealed independent hostile review cleared the exact compiled plan",
		"compiled-plan",
	)
}

// approvePipelineTuningDurablePlan records the approval that the paid ladder
// deliberately omits as an operator interaction. It does not weaken or skip a
// storage constraint: the exact current revision still receives a granted
// approval and an immutable binding, so every downstream authority join is
// exercised while pipeline tuning can proceed unattended.
func (execution *AgentExecution) approvePipelineTuningDurablePlan(
	ctx context.Context,
	taskID domain.TaskID,
) error {
	return execution.approveCurrentDurablePlan(
		ctx,
		taskID,
		"paid ladder tuning mode auto-approves the exact generated plan",
		"operator requested approval-free pipeline tuning for paid ladder runs",
		"pipeline-tuning-plan",
	)
}

func (execution *AgentExecution) approveCurrentDurablePlan(
	ctx context.Context,
	taskID domain.TaskID,
	requestReason string,
	resolutionReason string,
	idempotencyPrefix string,
) error {
	current, err := execution.repositories.GetCurrentPlanRevision(ctx, taskID)
	if err != nil || current.ApprovalID != nil {
		return err
	}
	approvalID, err := domain.NewApprovalID()
	if err != nil {
		return err
	}
	approval, err := execution.repositories.CreateApproval(ctx, storage.CreateApproval{ID: approvalID, TaskID: taskID, Scope: storage.PlanApprovalScope(current), RequestReason: requestReason, IdempotencyKey: fmt.Sprintf("%s-approval:%s:%d", idempotencyPrefix, taskID, current.Revision)})
	if err != nil {
		return err
	}
	approval, err = execution.repositories.ResolveApproval(ctx, storage.ResolveApproval{ID: approval.ID, ExpectedRevision: approval.Revision, To: domain.ApprovalRequestStateGranted, ResolutionReason: resolutionReason})
	if err != nil {
		return err
	}
	_, err = execution.repositories.ApprovePlanRevision(ctx, storage.ApprovePlanRevision{TaskID: taskID, PlanRevision: current.Revision, ApprovalID: approval.ID, IdempotencyKey: fmt.Sprintf("%s-binding:%s:%d", idempotencyPrefix, taskID, current.Revision)})
	return err
}

// recordDurablePlan writes the requirement and the plan the run will follow.
//
// It uses the product's own deterministic requirement analysis and plan
// builder rather than inventing a shape: those decide the task type, the
// validation profile, and which completion tool each kind of step allows, and
// a plan assembled by hand here would drift from the one everything else
// validates against.
func (execution *AgentExecution) recordDurablePlan(
	ctx context.Context,
	scope agentScope,
	steps []agentloop.PlanStep,
	attempt uint64,
) (durablePlan, error) {
	current, currentErr := execution.repositories.GetCurrentPlanRevision(ctx, scope.taskID)
	if currentErr == nil {
		if current.ApprovalID == nil {
			if !execution.pipelineTuningAutoApprove {
				return durablePlan{}, errors.New("the current durable plan is not approved")
			}
			if err := execution.approvePipelineTuningDurablePlan(ctx, scope.taskID); err != nil {
				return durablePlan{}, fmt.Errorf("auto-approve the retained tuning plan: %w", err)
			}
		}
		return durablePlan{
			Revision: current.Revision,
			Steps:    pairStepIdentities(steps, current.Plan.Steps),
		}, nil
	}
	if !errors.Is(currentErr, storage.ErrNotFound) {
		return durablePlan{}, fmt.Errorf("read the current plan: %w", currentErr)
	}
	analysis, err := storage.AnalyzeTaskRequirement(scope.requirement)
	if err != nil {
		return durablePlan{}, fmt.Errorf("analyse the requirement: %w", err)
	}
	// The analysis is deliberately not adjusted here. The store re-derives it
	// from the stored message and requires an exact match, because the analysis
	// is defined as a function of what the person actually wrote. Anything that
	// needs the risk to line up has to line it up at intake, where the decision
	// is made and shown, not here where the work is already approved.
	// The requirement is recorded first, and the revision it was given is used
	// from then on. This assumed the answer was always one, and a run whose
	// requirement was refused went on to record a plan against a revision that
	// did not exist — reporting a missing requirement rather than the refusal
	// that caused it, which is two failures away from the real one.
	requirementRevision, err := execution.ensureTaskRequirement(ctx, scope, analysis)
	if err != nil {
		return durablePlan{}, err
	}

	// The scope and expected files are the paths the run will touch. A plan with
	// no scope is refused, and correctly: a plan that does not say what it may
	// change cannot be checked against what it did.
	files := agentPlanFiles(steps)
	draft := storage.AgentPlanDraft{
		Goal:               shortGraphLabel(scope.requirement, "the request"),
		Scope:              files,
		ExpectedFiles:      files,
		ValidationCommands: canonicalTestCommand(),
		CompletionCriteria: []string{"The declared files exist and the tests pass."},
	}
	for _, step := range steps {
		draft.Steps = append(draft.Steps, storage.AgentPlanStepDraft{
			Kind:           durablePlanStepKind(step),
			Title:          shortGraphLabel(step.SummaryRedacted, step.ID),
			DetailRedacted: step.SummaryRedacted,
			ExpectedFiles:  step.ExpectedFiles,
		})
	}
	plan, err := storage.BuildAgentPlan(analysis, draft)
	if err != nil {
		return durablePlan{}, fmt.Errorf("build the plan: %w", err)
	}

	forecast, err := execution.repositories.GetCurrentTaskForecast(ctx, scope.taskID)
	if err != nil {
		return durablePlan{}, fmt.Errorf("read the task forecast: %w", err)
	}
	budget, err := execution.repositories.GetBudgetSnapshot(ctx, scope.taskID)
	if err != nil {
		return durablePlan{}, fmt.Errorf("read the task budget: %w", err)
	}
	// The context the plan was made against is recorded before the plan, because
	// a plan points at it: a plan naming a manifest that does not exist is a
	// plan whose inputs cannot be checked, and the store refuses it.
	manifestID, err := execution.recordPlanContext(ctx, scope, plan, attempt)
	if err != nil {
		return durablePlan{}, err
	}
	recorded, err := execution.repositories.RecordPlanRevision(ctx, storage.RecordPlanRevision{
		TaskID: scope.taskID, RequirementRevision: requirementRevision,
		RepositoryRevision:     scope.revision,
		ContextManifestID:      manifestID,
		PolicyRevision:         forecast.PolicyRevision,
		ForecastRevision:       forecast.ForecastRevision,
		BudgetID:               budget.BudgetID,
		BudgetLimitRevision:    budget.LimitRevision,
		BudgetSnapshotRevision: budget.Revision,
		Plan:                   plan,
		IdempotencyKey:         fmt.Sprintf("agent-plan:%s:%d", scope.taskID, attempt),
	})
	if err != nil {
		return durablePlan{}, fmt.Errorf("record the plan: %w", err)
	}
	if recorded.ApprovalRequired && recorded.ApprovalID == nil && execution.pipelineTuningAutoApprove {
		if err := execution.approvePipelineTuningDurablePlan(ctx, scope.taskID); err != nil {
			return durablePlan{}, fmt.Errorf("auto-approve the tuning plan: %w", err)
		}
	}

	// The loop's step identities and the durable plan's are different
	// vocabularies, so they are paired by position. A run attributing its work
	// to a step the plan does not have would be worse than no attribution.
	//
	// Paired against what the store returned, not against the plan built to
	// send it. Those are the same object on an ordinary write and need not be
	// on an idempotent one, where the store answers with the revision it
	// already had — and the identities the run then adopts would be ones the
	// store never issued. Every later read of such a step is refused with
	// "step does not belong to run plan", which is a true sentence about a
	// situation nothing else reports and which names neither the step nor the
	// cause. See LAD-003.
	durableSteps := recorded.Plan.Steps
	if len(durableSteps) == 0 {
		// A store that does not echo the plan back leaves nothing to pair
		// against; the locally built one is all there is, and using it is what
		// this has always done.
		durableSteps = plan.Steps
	}
	return durablePlan{
		Revision: recorded.Revision,
		Steps:    pairStepIdentities(steps, durableSteps),
	}, nil
}

// ensureTaskRequirement establishes the immutable authority planning consumes.
// It is shared by adaptive planning and durable execution-plan recording so a
// model is never asked to plan against a requirement revision invented later.
func (execution *AgentExecution) ensureTaskRequirement(ctx context.Context, scope agentScope,
	analysis storage.RequirementAnalysis) (uint64, error) {
	revision := uint64(1)
	if scope.requestMessage == nil {
		if _, err := execution.repositories.GetTaskRequirement(ctx, scope.taskID, revision); err != nil {
			return 0, fmt.Errorf("read the recorded requirement: %w", err)
		}
		return revision, nil
	}
	recorded, err := execution.repositories.RecordTaskRequirement(ctx, storage.RecordTaskRequirement{
		TaskID: scope.taskID, MessageID: *scope.requestMessage, Analysis: analysis,
		IdempotencyKey: fmt.Sprintf("agent-requirement:%s", scope.taskID),
	})
	switch {
	case err == nil:
		return recorded.Revision, nil
	case errors.Is(err, storage.ErrConflict):
		existing, readErr := execution.repositories.GetTaskRequirement(ctx, scope.taskID, revision)
		if readErr != nil {
			return 0, fmt.Errorf("read the recorded requirement: %w", readErr)
		}
		return existing.Revision, nil
	default:
		return 0, fmt.Errorf("record the requirement: %w", err)
	}
}

// pairStepIdentities maps each of the run's step identities onto the durable
// one at the same position.
//
// By position, because the two are different vocabularies with nothing in
// common to join on. That is safe only while the two lists describe the same
// steps in the same order, which is true of a plan the store has just written
// and is worth saying out loud when the lengths disagree: a step with no
// durable identity is one every later read is refused for, and the refusal —
// "step does not belong to run plan" — names neither the step nor the reason.
func pairStepIdentities(
	steps []agentloop.PlanStep,
	durable []storage.AgentPlanStep,
) map[string]string {
	if len(durable) != len(steps) {
		tracef("plan", "the recorded plan holds %d step(s) and the run holds "+
			"%d, so %d will have no durable identity",
			len(durable), len(steps), len(steps)-len(durable))
	}
	// Paired by declared file scope first, not by array position.
	//
	// Position is only correct when the run's freshly built steps are the
	// exact list, in the exact order, that produced the durable plan being
	// reused -- true on an ordinary first write (draft.Steps is built from
	// steps in the same call, in the same loop), but not guaranteed on the
	// reuse branch above, which pairs THIS attempt's steps against a plan
	// recorded on an earlier attempt. A requirement whose wording changes
	// what a later attempt plans -- one more or fewer behaviour, a step
	// reordered -- must not be able to silently rebind step N's identity to
	// a durable row that was never about step N (LAD-003): that produces
	// either "step does not belong to run plan" for the steps position could
	// not reach, or worse, a durable identity that resolves but names the
	// wrong work.
	//
	// ExpectedFiles is what LAD-001 made independent of a requirement's
	// prose -- the layout a decomposition names, not the words used to ask
	// for it -- so pairing on it survives exactly the class of wording edit
	// LAD-003 was opened for. A file scope shared by more than one step, or
	// matching none, is not disambiguated by content alone and falls back to
	// position, which is this function's entire prior behaviour and remains
	// correct for the ordinary same-shape case both branches above rely on.
	paired := make(map[string]string, len(steps))
	durableByFiles := map[string][]int{}
	for index, candidate := range durable {
		key := stepFileScopeKey(candidate.ExpectedFiles)
		durableByFiles[key] = append(durableByFiles[key], index)
	}
	claimed := make([]bool, len(durable))
	for _, step := range steps {
		key := stepFileScopeKey(step.ExpectedFiles)
		if key == "" {
			continue
		}
		candidates := durableByFiles[key]
		if len(candidates) != 1 || claimed[candidates[0]] {
			continue
		}
		paired[step.ID] = durable[candidates[0]].ID
		claimed[candidates[0]] = true
	}
	for index, step := range steps {
		if _, done := paired[step.ID]; done {
			continue
		}
		if index < len(durable) && !claimed[index] {
			paired[step.ID] = durable[index].ID
			claimed[index] = true
		}
	}
	return paired
}

// stepFileScopeKey renders a step's declared file scope as a stable,
// order-independent identity for pairStepIdentities. Empty for a step that
// names no file, which content pairing cannot disambiguate any better than
// position already does.
func stepFileScopeKey(files []string) string {
	if len(files) == 0 {
		return ""
	}
	sorted := append([]string(nil), files...)
	sort.Strings(sorted)
	return strings.Join(sorted, "\x00")
}

// durablePlanStepKind maps a loop step onto the plan vocabulary.
//
// The kinds are closed and each one fixes which tool may complete it, so the
// mapping is explicit rather than a string conversion that would silently
// produce an invalid plan.
func durablePlanStepKind(step agentloop.PlanStep) storage.AgentPlanStepKind {
	switch step.Kind {
	case agentloop.StepKindEdit, agentloop.StepKindPatch:
		return storage.StepKindEdit
	case agentloop.StepKindTest:
		return storage.StepKindTest
	case agentloop.StepKindBuild:
		return storage.StepKindBuild
	default:
		return storage.StepKindReadFile
	}
}

// agentPlanFiles is every path the plan's steps declare.
func agentPlanFiles(steps []agentloop.PlanStep) []string {
	seen := map[string]bool{}
	var files []string
	for _, step := range steps {
		for _, file := range step.ExpectedFiles {
			if seen[file] {
				continue
			}
			seen[file] = true
			files = append(files, file)
		}
	}
	return files
}

// canonicalTestCommand renders the project's test command in the exact form a
// plan may carry.
//
// A plan's validation commands are stored canonically rather than as typed
// text, so that "the plan said to run this" and "this is what ran" compare as
// values. A human string is refused, and correctly.
func canonicalTestCommand() []string {
	rendered, err := executor.RenderValidationPlanCommand(executor.ToolRequest{
		SchemaVersion: executor.ToolSchemaVersion,
		Name:          executor.ToolTest,
		Arguments: []executor.ToolArgument{
			{Name: "executable", Value: "go"},
			{Name: "arg1", Value: "test"},
			{Name: "arg2", Value: "./..."},
		},
		Timeout:          4 * time.Minute,
		ClaimedAuthority: executor.AuthorityAutomaticRead,
		ExpectedSideEffects: []executor.SideEffect{
			executor.EffectRepositoryRead, executor.EffectSubprocess,
		},
	})
	if err != nil {
		return nil
	}
	return []string{rendered}
}

// contextManifestIdentity digests the exact context this plan was made against.
//
// It is a hash rather than a label because it identifies content: two plans
// made against the same task, revision, and shape are the same context, and two
// made against different ones must not collide. The store requires a 64
// character lowercase digest for that reason.
func contextManifestIdentity(
	scope agentScope,
	plan storage.AgentPlan,
	attempt uint64,
) string {
	digest := sha256.Sum256(fmt.Appendf(nil, "%s|%s|%d|%s",
		scope.taskID, scope.revision, attempt, strings.Join(plan.ExpectedFiles, ",")))
	return hex.EncodeToString(digest[:])
}

// recordPlanContext records the repository context this plan was made against.
//
// The items are the same ones the model was shown, with their real digests, so
// what the plan was decided from can be checked later against what those files
// actually held.
func (execution *AgentExecution) recordPlanContext(
	ctx context.Context,
	scope agentScope,
	plan storage.AgentPlan,
	attempt uint64,
) (string, error) {
	return recordPlanContextManifest(ctx, execution.repositories, scope, plan, attempt)
}

func recordPlanContextManifest(
	ctx context.Context,
	manifests planContextManifestRecorder,
	scope agentScope,
	plan storage.AgentPlan,
	attempt uint64,
) (string, error) {
	items := worktreeContextItems(scope.worktree)
	manifest := storage.RecordContextManifest{
		ID:                 contextManifestIdentity(scope, plan, attempt),
		RepositoryID:       scope.repositoryID,
		RepositoryRevision: scope.revision,
		// The map revision identifies the symbol map this context was selected
		// against. No map is built yet, so it is the digest of the repository
		// revision: stable, distinct per revision, and honestly derived rather
		// than a constant that would claim two different trees were the same.
		MapRevision:        digestOf(scope.revision),
		RequirementSHA256:  digestOf(scope.requirement),
		SelectionPolicy:    1,
		MaxFiles:           64,
		MaxBytes:           1 << 20,
		MaxEstimatedTokens: 200000,
	}
	for _, item := range items {
		manifest.Items = append(manifest.Items, storage.ContextManifestItem{
			Path: item.Path, Kind: contextItemKind(item.Path),
			// The whole file was shown, so the excerpt is the whole file. Lines
			// are one-based, and a zero start would claim an excerpt nobody read.
			StartLine:       1,
			EndLine:         lineCountOf(item.ContentRedacted),
			ContentRedacted: item.ContentRedacted,
			ContentSHA256:   item.ContentSHA256,
			// A token count nobody measured is estimated at four bytes per token
			// and recorded per item, so the manifest's total is the sum of what
			// it actually holds rather than a number computed beside it.
			EstimatedTokens: len(item.ContentRedacted)/4 + 1,
			Reasons:         []string{"seeded-repository-context"},
			// Repository content is untrusted input: it is whatever happens to be
			// on disk, and a file can say anything. The store accepts one label
			// for exactly that reason.
			Trust: "untrusted-repository-data",
		})
		manifest.UsedBytes += len(item.ContentRedacted)
		manifest.UsedEstimatedTokens += len(item.ContentRedacted)/4 + 1
	}
	manifest.UsedFiles = len(manifest.Items)
	if _, err := manifests.RecordContextManifest(ctx, manifest); err != nil {
		return "", fmt.Errorf("record plan revision context: %w", err)
	}
	return manifest.ID, nil
}

type planContextManifestRecorder interface {
	RecordContextManifest(context.Context, storage.RecordContextManifest) (storage.ContextManifest, error)
}

// digestOf hashes one string.
func digestOf(value string) string {
	digest := sha256.Sum256([]byte(value))
	return hex.EncodeToString(digest[:])
}

// contextItemKind names what one seeded context item is.
//
// The kinds are a closed set, and each one means something to a reader deciding
// whether the context was well chosen. Calling everything a source file would
// erase that distinction.
func contextItemKind(path string) string {
	switch {
	case strings.HasSuffix(path, "_test.go"):
		return "test"
	case strings.HasSuffix(path, "go.mod"), strings.HasSuffix(path, "go.sum"):
		return "module"
	case strings.HasSuffix(path, ".md"):
		return "instruction"
	case strings.HasSuffix(path, ".go"):
		return "source"
	default:
		return "configuration"
	}
}

// lineCountOf counts the lines one excerpt spans, never fewer than one.
func lineCountOf(content string) int {
	if content == "" {
		return 1
	}
	count := strings.Count(content, "\n")
	if !strings.HasSuffix(content, "\n") {
		count++
	}
	if count < 1 {
		return 1
	}
	return count
}
