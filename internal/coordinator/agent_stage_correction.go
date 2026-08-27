package coordinator

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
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
		blocks := acceptanceBlocksPresent(scope.requirement)
		if count == 0 {
			return broke(acceptanceDetail(count, blocks), nil), true
		}
		return held(acceptanceDetail(count, blocks), map[string]any{
			"total_examples": count, "acceptance_blocks_present": blocks,
		}), true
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
		passed, detail := execution.revalidateAfterWrite(ctx, worktree)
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
		return checkPlatformMatrix(ctx, worktree, execution.platformTargets(),
			execution.mediatedVerificationStageRunner), true
	case pipeline.StageAtomVerification:
		// PIPE-060: shared with the two cases below and with
		// agent_stage_runner.go's own unconditional wave, so a correction
		// recheck of an unchanged tree reuses that pass instead of paying for
		// its own -- see pipe060_shared_instrumented_run.go.
		//
		// PIPE-131 follow-up: routed through the mediated boundary, not a
		// direct exec.Command, because this run builds and executes the
		// produced tree's own `go test` binary -- a TestMain, a package
		// init, or any produced test is arbitrary model-authored code.
		run := instrumentedSuiteShared(ctx, worktree, attribution, execution.mediatedVerificationStageRunner)
		return checkAtomVerificationFromRun(worktree, run), true
	case pipeline.StageMoleculeVerification:
		run := instrumentedSuiteShared(ctx, worktree, attribution, execution.mediatedVerificationStageRunner)
		return dischargeMoleculeVerificationFromRun(ctx, worktree, obligations, run), true
	case pipeline.StagePathCoverage:
		run := instrumentedSuiteShared(ctx, worktree, attribution, execution.mediatedVerificationStageRunner)
		return checkFunctionCoverageFromRun(worktree, attribution, run), true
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
	// PIPE-065: the same three facts that must invalidate a stage verdict
	// recalled into a later run -- revision, toolchain, dependency versions --
	// are folded into this within-run manifest too, rather than kept as a
	// separate identity, so evaluateStageCorrection's one manifest hash is
	// already sufficient to carry cross-run binding forward (composing with
	// PIPE-065a's substrate instead of adding a second one). toolchain_sha256
	// used to be a fixed string ("go-project-verifiers-v1") that could never
	// invalidate anything; it now carries the real binding.
	binding := computeStageEvaluationBinding(scope.worktree, scope.revision)
	return map[string]any{
		"requirement_revision":       plan.RequirementRevision,
		"requirement_sha256":         correctionSHA(scope.requirement),
		"bound_plan_sha256":          nonemptyCorrectionSHA(plan.ContentSHA256),
		"run_profile_name":           pipeline.ProfileDefault.Name,
		"run_profile_sha256":         correctionSHA(string(profileBody)),
		"verification_policy_sha256": correctionSHA("structure-correction-v1"),
		"toolchain_sha256":           binding.ToolchainSHA256,
		"platform_sha256":            correctionSHA(fmt.Sprint(scope.revision)),
		"config_sha256":              correctionSHA(fmt.Sprintf("%+v", scope.riskLevel)),
		"revision_sha256":            binding.RevisionSHA256,
		"dependency_versions_sha256": binding.DependencyVersionsSHA256,
	}
}

// stageEvaluationBinding is the PIPE-065 cross-run identity: the three facts
// a cached stage verdict must be bound to before it can be recalled into a
// later run. A cached verdict is a claim about a specific program; "the
// program nobody checked" is exactly what a run gets if the toolchain or
// dependency set moved underneath an unchanged tree digest and the verdict
// were carried forward anyway. Any one of the three moving invalidates
// reuse -- see reuseRecalledStageEvaluation.
type stageEvaluationBinding struct {
	RevisionSHA256           string
	ToolchainSHA256          string
	DependencyVersionsSHA256 string
}

// validate requires every field to be a well-formed lowercase SHA-256 hex
// digest, the same shape every other identity component in this package is
// held to (see stage_correction_scheduler.go's manifest hash checks).
func (binding stageEvaluationBinding) validate() error {
	for name, value := range map[string]string{
		"revision": binding.RevisionSHA256, "toolchain": binding.ToolchainSHA256,
		"dependency versions": binding.DependencyVersionsSHA256,
	} {
		if len(value) != 64 {
			return fmt.Errorf("stage evaluation binding %s hash must be 64 lowercase hex characters", name)
		}
		for _, character := range value {
			if !((character >= '0' && character <= '9') || (character >= 'a' && character <= 'f')) {
				return fmt.Errorf("stage evaluation binding %s hash must be lowercase hex", name)
			}
		}
	}
	return nil
}

func (binding stageEvaluationBinding) equal(other stageEvaluationBinding) bool {
	return binding.RevisionSHA256 == other.RevisionSHA256 &&
		binding.ToolchainSHA256 == other.ToolchainSHA256 &&
		binding.DependencyVersionsSHA256 == other.DependencyVersionsSHA256
}

// computeStageEvaluationBinding derives the current run's PIPE-065 binding:
// the repository revision the worktree was produced from, the Go toolchain
// that will build/vet/test it, and the dependency versions declared by the
// module (go.sum, falling back to go.mod when go.sum is absent). An
// unreadable dependency manifest does not fail binding computation -- it
// only fails to distinguish a dependency change from no change, the same
// "reuse is an economy, never a gate" posture producedTreeDigest already
// takes for an unreadable worktree.
func computeStageEvaluationBinding(worktree, revision string) stageEvaluationBinding {
	return stageEvaluationBinding{
		RevisionSHA256:           correctionSHA(revision),
		ToolchainSHA256:          correctionSHA(runtime.Version()),
		DependencyVersionsSHA256: correctionSHA(dependencyManifestContent(worktree)),
	}
}

// dependencyManifestContent reads the worktree's dependency manifest.
// go.sum is preferred because it pins exact transitive versions; go.mod is
// the fallback for a worktree that declares dependencies but has not (yet)
// resolved a sum file. The file name is folded into the hashed content so a
// go.sum and a same-content go.mod are never mistaken for one another.
func dependencyManifestContent(worktree string) string {
	for _, name := range []string{"go.sum", "go.mod"} {
		content, err := os.ReadFile(filepath.Join(worktree, name))
		if err == nil {
			return name + ":" + string(content)
		}
	}
	return "no-dependency-manifest"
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
