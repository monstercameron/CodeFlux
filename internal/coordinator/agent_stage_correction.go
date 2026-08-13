package coordinator

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"

	"codeflux.dev/codeflux/internal/pipeline"
	"codeflux.dev/codeflux/internal/storage"
)

// correctUnchangedStructure is the production correction-engine seam used
// when a repair attempt lands no bytes. It evaluates the exact failed root and
// its declared structure-stage dependents against the unchanged tree. Durable
// deterministic evaluations are reused by evaluateStageCorrection; volatile
// prerequisites are deliberately rerun. This function performs no model call.
func (execution *AgentExecution) correctUnchangedStructure(
	ctx context.Context,
	ledger *pipelineLedger,
	scope agentScope,
	root pipeline.Number,
) (stageCorrectionResult, error) {
	plan, err := execution.repositories.GetCurrentPlanRevision(ctx, scope.taskID)
	if err != nil {
		return stageCorrectionResult{}, fmt.Errorf("load correction plan: %w", err)
	}
	tree := producedTreeDigest(scope.worktree)
	manifest := correctionManifest(scope, plan)
	requirements := structureCorrectionRequirements()
	cache := newProducedFunctionCache(scope.worktree)
	attribution := execution.resolveAttribution(ctx, scope)
	obligations := obligationScope{
		Store: execution.repositories, TaskID: scope.taskID,
		Attempt: ledger.currentAttempt(),
	}
	runner := func(runCtx context.Context, stage pipeline.Number) (
		pipeline.Decision, repairFailureClass, error,
	) {
		outcome, known := execution.evaluateStructureStage(
			runCtx, stage, scope, plan, cache, attribution, obligations)
		if !known {
			return pipeline.Decision{}, repairFailureInfrastructure,
				fmt.Errorf("stage %d is outside the structure correction runner", stage)
		}
		state, detail, evidence := outcomeParts(outcome)
		class := repairFailureNone
		switch state {
		case pipeline.StateFailed:
			class = repairFailureCandidateDefect
		case pipeline.StateBlocked:
			class = repairFailureBlocked
		case pipeline.StateSkipped:
			class = repairFailureNotApplicable
		case pipeline.StateNotImplemented:
			class = repairFailureInfrastructure
		}
		return pipeline.Decision{
			Stage: stage, State: state, Detail: detail, Evidence: evidence,
		}, class, nil
	}
	return evaluateStageCorrection(ctx, execution.repositories,
		stageCorrectionRequest{
			Profile: pipeline.ProfileDefault, RunID: ledger.runID, ProducedTreeSHA256: tree,
			InputManifest: manifest, Roots: []pipeline.Number{root},
			Requirements: requirements, CausalRequirements: requirements,
			SeedMissingPrerequisites: true,
		}, runner)
}

func (execution *AgentExecution) evaluateStructureStage(
	ctx context.Context,
	stage pipeline.Number,
	scope agentScope,
	plan storage.PlanRevision,
	cache *producedFunctionCache,
	attribution changeAttribution,
	obligations obligationScope,
) (stageOutcome, bool) {
	worktree := scope.worktree
	switch stage {
	case pipeline.StageInstructions:
		count := len(parseAcceptanceExamples(scope.requirement)) + len(parseNamedTestExamples(scope.requirement))
		if count == 0 {
			return broke(acceptanceDetail(count), nil), true
		}
		return held(acceptanceDetail(count), map[string]any{"total_examples": count}), true
	case pipeline.StageClarification:
		if _, err := storage.AnalyzeTaskRequirement(scope.requirement); err != nil {
			return broke(err.Error(), nil), true
		}
		return held("the immutable requirement is mechanically unambiguous", nil), true
	case pipeline.StageAtomicInstructions:
		if plan.Revision == 0 || len(plan.Plan.Steps) == 0 {
			return broke("the bound durable plan has no implementation steps", nil), true
		}
		return held("the immutable durable plan contains implementation steps", map[string]any{"plan_revision": plan.Revision, "steps": len(plan.Plan.Steps)}), true
	case pipeline.StageDecompositionCover:
		planned := map[string]bool{}
		for _, step := range plan.Plan.Steps {
			for _, path := range step.ExpectedFiles {
				planned[path] = true
			}
		}
		analysis, err := storage.AnalyzeTaskRequirement(scope.requirement)
		if err != nil {
			return broke(err.Error(), nil), true
		}
		for _, path := range analysis.ExplicitFiles {
			if !planned[path] {
				return broke("the bound plan omits explicit path "+path, nil), true
			}
		}
		return held("the immutable durable plan covers every explicit path", map[string]any{"planned_files": len(planned)}), true
	case pipeline.StageAssembly, pipeline.StageProgram:
		assembled := execution.assembleExactTree(ctx, worktree)
		if assembled != nil {
			return broke(assemblyDetail(assembled), nil), true
		}
		if stage == pipeline.StageAssembly {
			return held(assemblyDetail(nil), nil), true
		}
		return held(programDetail(true), nil), true
	case pipeline.StageIntegrationTests:
		passed, detail := revalidateAfterWrite(ctx, worktree)
		if !passed {
			return broke(detail, map[string]any{"command": "go test ./..."}), true
		}
		return held(detail, map[string]any{"command": "go test ./..."}), true
	case pipeline.StageEndToEndTests:
		outcome, _ := execution.checkAcceptance(ctx, worktree, scope.requirement,
			parseAcceptanceExamples(scope.requirement))
		return outcome, true
	case pipeline.StageAtoms:
		return checkAtoms(worktree, cache), true
	case pipeline.StageAtomCaseSynthesis:
		return checkCaseCoverage(worktree), true
	case pipeline.StageAtomExampleTests:
		return checkAtomTests(worktree, cache), true
	case pipeline.StageMolecules:
		return checkMolecules(worktree, cache), true
	case pipeline.StageAntiPatterns:
		return checkAntiPatterns(worktree, attribution), true
	case pipeline.StageContracts:
		return describeContractsWithPlan(worktree, scope.compiledPlan), true
	case pipeline.StageAtomDocumentation:
		return checkAtomDocumentation(worktree, cache), true
	case pipeline.StageAtomPropertyTests:
		return checkPropertyTests(worktree), true
	case pipeline.StageCompositionObligations:
		return composeCompositionObligations(ctx, worktree, obligations), true
	case pipeline.StageMoleculeTests:
		return checkMoleculeTests(worktree), true
	case pipeline.StageControlObligations:
		return composeControlObligations(ctx, worktree, obligations), true
	case pipeline.StageControlTests:
		return checkControlTests(worktree), true
	case pipeline.StageControlFlow:
		return dischargeControlFlow(ctx, worktree, obligations), true
	case pipeline.StageGlobalInvariants:
		return checkGlobalInvariants(worktree,
			execution.settings.ForbiddenCapabilities, scope.requirement), true
	case pipeline.StagePlatformMatrix:
		return checkPlatformMatrix(ctx, worktree, execution.platformTargets()), true
	case pipeline.StageAtomVerification:
		return checkAtomVerification(ctx, worktree), true
	case pipeline.StageMoleculeVerification:
		return dischargeMoleculeVerification(ctx, worktree, obligations), true
	case pipeline.StagePathCoverage:
		return checkFunctionCoverage(ctx, worktree, attribution), true
	case pipeline.StageAtomFuzz:
		return checkFuzzingWithRunner(ctx, worktree,
			execution.mediatedVerificationStageRunner), true
	case pipeline.StageRepetition:
		return checkRepetitionWithRunner(ctx, worktree,
			execution.mediatedVerificationStageRunner), true
	case pipeline.StageAtomMutation:
		return execution.checkMutations(ctx, worktree, attribution), true
	case pipeline.StageAtomOptimization:
		return checkSimplification(worktree, attribution), true
	case pipeline.StageAtomComplexity:
		return checkComplexityWithRunner(ctx, worktree, attribution,
			execution.mediatedVerificationStageRunner), true
	case pipeline.StageNonFunctional:
		return checkNonFunctionalWithRunner(ctx, worktree, nonFunctionalScope{
			Baselines: execution.repositories, ProjectID: scope.projectID,
			RepositoryID: scope.repositoryID, RepositoryRevision: scope.revision,
		}, execution.mediatedVerificationStageRunner), true
	default:
		return stageOutcome{}, false
	}
}

func structureCorrectionRequirements() []pipeline.Requirement {
	allowed := append(
		append([]pipeline.Number{}, examineStructureUnconditionalStages...),
		examineStructureVerifiedGatedStages...,
	)
	// This cache answers only source-verifier correction. The immutable
	// manifest separately binds the reviewed requirement and plan; it must not
	// fabricate phase-A evaluations merely to make a source check executable.
	return pipeline.RestrictToStages(pipeline.Requirements, allowed)
}

func correctionManifest(scope agentScope, plan storage.PlanRevision) map[string]any {
	profileBody, _ := json.Marshal(pipeline.ProfileDefault)
	return map[string]any{
		"requirement_revision":       plan.RequirementRevision,
		"requirement_sha256":         correctionSHA(scope.requirement),
		"bound_plan_sha256":          nonemptyCorrectionSHA(plan.ContentSHA256),
		"run_profile_name":           pipeline.ProfileDefault.Name,
		"run_profile_sha256":         correctionSHA(string(profileBody)),
		"verification_policy_sha256": correctionSHA("structure-correction-v1"),
		"toolchain_sha256":           correctionSHA("go-project-verifiers-v1"),
		"platform_sha256":            correctionSHA(fmt.Sprint(scope.revision)),
		"config_sha256":              correctionSHA(fmt.Sprintf("%+v", scope.riskLevel)),
	}
}

func nonemptyCorrectionSHA(value string) string {
	if len(value) == 64 {
		return strings.ToLower(value)
	}
	return correctionSHA(value)
}

func correctionSHA(value string) string {
	sum := sha256.Sum256([]byte(value))
	return hex.EncodeToString(sum[:])
}

func correctionRootForGate(gate string) (pipeline.Number, bool) {
	stage, found := repairCategoryStages[gate]
	if !found {
		return 0, false
	}
	for _, requirement := range structureCorrectionRequirements() {
		if requirement.Stage == stage {
			return stage, true
		}
	}
	return 0, false
}

func stageCorrectionClearsFrontier(result stageCorrectionResult, root pipeline.Number) bool {
	rootDecision, found := result.Decisions[root]
	if !found || rootDecision.State != pipeline.StateSatisfied {
		return false
	}
	for _, decision := range result.Decisions {
		if decision.State != pipeline.StateSatisfied && decision.State != pipeline.StateSkipped {
			return false
		}
	}
	return true
}
