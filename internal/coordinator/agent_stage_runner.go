package coordinator

import (
	"context"
	"encoding/json"
	"fmt"

	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/pipeline"
	"codeflux.dev/codeflux/internal/storage"
)

// reusableStageRunner consults the immutable stage-evaluation store before a
// deterministic tree-local verifier runs, and records the verdicts it had to
// compute, so a later pass over the exact same produced tree reuses the
// answer instead of re-deriving it (R39-CACHE-002).
//
// Only satisfied and skipped verdicts are recorded or reused. A failed
// verdict is what a repair round exists to change, and re-running it against
// an unchanged tree is cheap next to the risk the cache carries in the other
// direction: a transient infrastructure failure persisted under the reusable
// identity would poison that identity forever (the store refuses body drift
// as ErrConflict by design). Volatile stages never reach the store — their
// descriptors say so, and the adapter passes them straight through.
//
// The identity deliberately reuses the correction path's manifest and body
// conventions but carries an empty dependency-result set: inside one
// scheduler wave the dependencies are being decided concurrently, so their
// results cannot be part of the key. The two paths therefore keep separate,
// internally consistent identities rather than aliasing each other.
func (execution *AgentExecution) reusableStageRunner(
	runID domain.RunID,
	tree string,
	manifest json.RawMessage,
	run pipeline.Runner,
) pipeline.Runner {
	if execution == nil || execution.repositories == nil ||
		runID.IsZero() || tree == "" || len(manifest) == 0 {
		return run
	}
	return func(runCtx context.Context, stage pipeline.Number) (pipeline.State, string, map[string]any) {
		descriptor, described := pipeline.DescriptorFor(stage)
		if !described || descriptor.CachePolicy != pipeline.CacheDeterministicTreeLocal {
			return run(runCtx, stage)
		}
		lookup := storage.RecordPipelineStageEvaluation{
			RunID: runID, Stage: stage, ProducedTreeSHA256: tree,
			VerifierID: descriptor.VerifierID, VerifierVersion: descriptor.VerifierVersion,
			InputManifestJSON:     manifest,
			DependencyResultsJSON: json.RawMessage(`[]`),
		}
		if cached, findErr := execution.repositories.FindPipelineStageEvaluation(runCtx, lookup); findErr == nil {
			if body, decodeErr := decodeStageEvaluation(cached); decodeErr == nil &&
				(body.State == pipeline.StateSatisfied || body.State == pipeline.StateSkipped) {
				if body.Evidence == nil {
					body.Evidence = map[string]any{}
				}
				body.Evidence["stage_evaluation_reused"] = cached.ID
				return body.State, body.Detail, body.Evidence
			}
		}
		state, detail, evidence := run(runCtx, stage)
		class := repairFailureClass("")
		switch state {
		case pipeline.StateSatisfied:
			class = repairFailureNone
		case pipeline.StateSkipped:
			class = repairFailureNotApplicable
		}
		if class != "" {
			if evidence == nil {
				evidence = map[string]any{}
			}
			if body, marshalErr := json.Marshal(stageEvaluationBody{
				State: state, Detail: detail, Evidence: evidence, FailureClass: class,
			}); marshalErr == nil {
				record := lookup
				record.BodyJSON = body
				// Best effort: a conflict means an evidence detail drifted
				// under the same identity, and the freshly computed verdict is
				// simply used without being reused later.
				_, _ = execution.repositories.RecordPipelineStageEvaluation(runCtx, record)
			}
		}
		return state, detail, evidence
	}
}

// examineStructureUnconditionalStages is decided regardless of whether the
// module's suite passes, restricted against pipeline.Requirements to compute
// the concurrent schedule examineStructure actually runs (PIPE-058a).
//
// Declared at package level, rather than as a literal inside
// examineStructure, so a test can schedule against the exact list production
// uses instead of a hand-copied duplicate that could silently drift from it
// (TestPIPE017_OptimizationIsDecidedAfterMutation does exactly this for
// examineStructureVerifiedGatedStages below).
var examineStructureUnconditionalStages = []pipeline.Number{
	pipeline.StageContracts, pipeline.StageAtomCaseSynthesis,
	pipeline.StageAtomExampleTests, pipeline.StageAtomPropertyTests,
	pipeline.StageAtoms, pipeline.StageAtomVerification,
	pipeline.StageAntiPatterns,
	pipeline.StageAtomDocumentation, pipeline.StageCompositionObligations,
	pipeline.StageMoleculeTests, pipeline.StageMolecules,
	pipeline.StageMoleculeVerification, pipeline.StageControlObligations,
	pipeline.StageControlTests, pipeline.StageControlFlow,
	pipeline.StagePathCoverage, pipeline.StageGlobalInvariants,
	pipeline.StagePlatformMatrix,
}

// examineStructureVerifiedGatedStages is decided only once the module's
// suite is known to pass, restricted against pipeline.Requirements the same
// way examineStructureUnconditionalStages is (PIPE-058a).
//
// atom-mutation is the flow's one exclusive-mutating stage (PIPE-059), so
// the scheduler always gives it a wave of its own; atom-optimization is the
// one stage in this set whose real Requirements edge (atom-mutation)
// survives RestrictToStages, so it never becomes ready until mutation's
// wave finishes, which is the ordering
// TestAnAtomIsOptimisedOnlyOnceItsTestsCanCatchAMistake and PIPE-017 require
// (see TestPIPE017_OptimizationIsDecidedAfterMutation).
var examineStructureVerifiedGatedStages = []pipeline.Number{
	pipeline.StageAtomFuzz, pipeline.StageAtomMutation,
	pipeline.StageRepetition, pipeline.StageNonFunctional,
	pipeline.StageAtomOptimization, pipeline.StageAtomComplexity,
}

// examineStructure performs every stage that can be decided from what the run
// actually produced, under the run's declared profile.
//
// task intake still carries no field a profile could be read from, so the
// profile is resolved by declaredRunProfileFor (PIPE-046a, this package's
// pipe046a_declared_profile.go), which recomputes the same deterministic
// selection PIPE-147f's selectPlanningProfile already derives from this run's
// own requirement elsewhere, gated behind the same
// planningFastPathRoutingEnabled toggle that gates ACTING on that selection
// at all — see that function's own doc comment for why an unconditional
// wiring would be unsafe. With the toggle at its default (off), this resolves
// to exactly pipeline.ProfileDefault, which ValidateProfiles requires to
// decline nothing, so this method's behavior is unchanged from before
// PIPE-046a landed unless the toggle is set.
func (execution *AgentExecution) examineStructure(
	ctx context.Context,
	ledger *pipelineLedger,
	scope agentScope,
	compiles bool,
	verified bool,
) {
	execution.examineStructureWithCorrection(
		ctx, ledger, scope, compiles, verified,
		declaredRunProfileFor(scope), nil, nil)
}

// examineStructureWithProfile is examineStructure, extended with the run's
// declared profile (PIPE-046a): a stage the profile declines is recorded
// skipped, with the profile's own reason, before the wave that would
// otherwise have scheduled it, and is never handed to
// pipeline.RestrictToStages/RunConcurrently at all -- the same "never
// invoked" guarantee PIPE-046's TestPIPE046_AProfileSelectsADifferentStageSetFromTheSchedulerItself
// proved against the scheduler directly, now proved through this production
// call site.
//
// They are grouped here rather than scattered through the run because they
// share one precondition — there is something that builds — and because the
// order they are recorded in is the order of the flow, which is the order a
// person reads the ledger in.
//
// A stage that cannot be decided is recorded as blocked rather than passed
// over. Every one of these used to be absent, which made a run that examined
// nothing indistinguishable from a run that examined everything and found it
// good.
func (execution *AgentExecution) examineStructureWithProfile(
	ctx context.Context,
	ledger *pipelineLedger,
	scope agentScope,
	compiles bool,
	verified bool,
	profile pipeline.RunProfile,
) {
	execution.examineStructureWithCorrection(ctx, ledger, scope, compiles, verified, profile, nil, nil)
}

// examineStructureWithCorrection executes only stages in the digest-bound
// correction frontier. A nil frontier is the ordinary full pass. Successful
// unrelated stages are not invoked again; their immutable prior decisions are
// carried by the caller's ledger.
func (execution *AgentExecution) examineStructureWithCorrection(
	ctx context.Context,
	ledger *pipelineLedger,
	scope agentScope,
	compiles bool,
	verified bool,
	profile pipeline.RunProfile,
	correction map[pipeline.Number]bool,
	prerequisiteResults map[pipeline.Number]pipeline.Decision,
) {
	worktree := scope.worktree
	if !compiles {
		// Every stage that examines what was produced is blocked, derived from
		// the flow rather than hand-listed. The list used to be written out
		// here and fell nine short: those nine reached the closing sweep and
		// were recorded as not-implemented, which had been true when nothing
		// performed them and became a lie the moment they were built. A ledger
		// that misreports its own coverage is worse than no ledger.
		// The set is named in internal/pipeline rather than expressed as a
		// numeric range (PIPE-005). A range is correct only while the flow's
		// numbering happens to hold: inserting a stage inside it silently
		// enrols the new stage, and moving one out silently drops it.
		for _, stage := range pipeline.ExaminesProducedSource {
			ledger.blocked(ctx, stage,
				"the module does not build, so nothing about it can be examined")
		}
		return
	}

	// STRUCTURED FIRST (operator directive 2026-08-24): missing doc comments
	// are authored as schema-validated JSON and PLACED by the host before
	// the read-only sweep begins — the shared function cache's lifetime rule
	// forbids worktree writes once it exists, and rung 4's short-circuited
	// resume ("all plan steps validated; final build and test only") never
	// reached the outstanding-work hook at all, so stage 17 re-failed on a
	// comment no model turn was ever asked for. Placement here also means
	// the tree digest below identifies the DOCUMENTED tree.
	if undocumented, _, err := undocumentedProducedFunctions(
		newProducedFunctionCache(worktree)); err == nil && len(undocumented) > 0 {
		names := make([]string, 0, len(undocumented))
		for _, function := range undocumented {
			names = append(names, function.Name)
		}
		execution.authorDocCommentsStructured(ctx, scope, names)
	}

	// Derived once, from the base revision the worktree was created at
	// (PIPE-111/PIPE-111a), and threaded into every stage below that has been
	// re-scoped to answer only for what this run actually changed rather than
	// for everything a real repository's pre-existing code happens to expose.
	// Every re-scoped stage below takes the raw changed-line attribution and
	// derives its own declaration-level scope internally where it needs one,
	// so each stage enumerates files from attribution's own set rather than
	// from producedGoFiles' git-status view, which goes blind the moment a
	// run commits to its own worktree. Attribution fails toward including
	// everything when it could not be established, so a run whose base
	// revision is unknown is held to the old, whole-worktree standard rather
	// than a silently narrowed one.
	attribution := execution.resolveAttribution(ctx, scope)

	// The reuse identity for this pass (R39-CACHE-002): one tree digest, one
	// manifest, shared by both scheduler waves below. A fixture without a
	// bound plan simply runs uncached — reuse is an economy, never a gate.
	reuseTree := producedTreeDigest(worktree)
	var reuseManifest json.RawMessage
	if plan, planErr := execution.repositories.GetCurrentPlanRevision(ctx, scope.taskID); planErr == nil {
		if encoded, encodeErr := json.Marshal(correctionManifest(scope, plan)); encodeErr == nil {
			reuseManifest = encoded
		}
	}
	withReuse := func(run pipeline.Runner) pipeline.Runner {
		return execution.reusableStageRunner(ledger.runID, reuseTree, reuseManifest, run)
	}

	// Shared across every check below that parses what producedGoFiles' own
	// git-status view names, so checkAtoms, checkAtomTests, checkMolecules,
	// and checkAtomDocumentation shell out to `git status` and parse the
	// produced source once between them rather than once each (PIPE-057).
	// Safe because nothing in this pass writes to the worktree — see
	// producedFunctionCache's own doc for the lifetime rule that makes it
	// unsafe anywhere else, and for how it stays safe now that several of
	// its callers can run concurrently (PIPE-058a).
	cache := newProducedFunctionCache(worktree)

	// Obligations are raised durably so a later stage can discharge them by
	// name, rather than being stated in prose and reported satisfied for
	// having been stated (PIPE-016).
	obligations := obligationScope{
		Store:   execution.repositories,
		TaskID:  scope.taskID,
		Attempt: ledger.currentAttempt(),
	}

	// Structure, from the source itself. These hold whether or not the tests
	// pass, because they are statements about what was written rather than
	// about what it does.
	//
	// They used to be a straight line of ledger.decide calls in flow order.
	// PIPE-058a runs them instead through pipeline.RunConcurrently, restricted
	// to exactly this set (PIPE-058's Requirements table, minus every edge
	// that points at a stage outside it — StageAtomDocumentation's real
	// entry, for one, also names atom-fuzz and atom-mutation, which belong to
	// the suite-gated set below and are treated as already resolved outside
	// this call). None of these checks reads another one's ledger verdict —
	// each is a pure function of the worktree, the shared cache, attribution,
	// and (for the two obligation-discharging stages) the obligation store —
	// so restricting the real graph to this set and running its waves
	// concurrently reports the same verdicts a serial pass would, in less
	// wall-clock time (PIPE-064 proves the scheduler underneath this has that
	// property; TestPIPE057_ExamineStructureSharesOneCacheAcrossItsChecks and
	// the mutation-guarded cache above are what keep the shared state itself
	// safe to reach from more than one goroutine).
	unconditionalRun := func(
		runCtx context.Context, stage pipeline.Number,
	) (pipeline.State, string, map[string]any) {
		switch stage {
		case pipeline.StageAtoms:
			return outcomeParts(checkAtoms(worktree, cache))
		case pipeline.StageAtomCaseSynthesis:
			return outcomeParts(checkCaseCoverage(worktree))
		case pipeline.StageAtomExampleTests:
			return outcomeParts(checkAtomTests(worktree, cache))
		case pipeline.StageMolecules:
			return outcomeParts(checkMolecules(worktree, cache))
		case pipeline.StageAntiPatterns:
			return outcomeParts(checkAntiPatterns(worktree, attribution))
		case pipeline.StageContracts:
			return outcomeParts(describeContractsWithPlan(worktree, scope.compiledPlan))
		case pipeline.StageAtomDocumentation:
			return outcomeParts(checkAtomDocumentation(worktree, cache))
		case pipeline.StageAtomPropertyTests:
			return outcomeParts(checkPropertyTests(worktree))
		case pipeline.StageCompositionObligations:
			return outcomeParts(composeCompositionObligations(runCtx, worktree, obligations))
		case pipeline.StageMoleculeTests:
			return outcomeParts(checkMoleculeTests(worktree))
		case pipeline.StageControlObligations:
			return outcomeParts(composeControlObligations(runCtx, worktree, obligations))
		case pipeline.StageControlTests:
			return outcomeParts(checkControlTests(worktree))
		case pipeline.StageControlFlow:
			return outcomeParts(dischargeControlFlow(runCtx, worktree, obligations))
		case pipeline.StageGlobalInvariants:
			return outcomeParts(checkGlobalInvariants(
				worktree, execution.settings.ForbiddenCapabilities,
				scope.requirement))
		case pipeline.StagePlatformMatrix:
			return outcomeParts(checkPlatformMatrix(
				runCtx, worktree, execution.platformTargets(),
				execution.mediatedVerificationStageRunner))
		case pipeline.StageAtomVerification:
			// PIPE-060: shared with molecule-verification and path-coverage
			// below, and with agent_stage_correction.go's structure-correction
			// recheck of an unchanged tree, rather than each spawning its own
			// whole-module `go test` pass -- see
			// pipe060_shared_instrumented_run.go's file doc comment for why
			// non-functional stays unmerged.
			// PIPE-131 follow-up: this pass over the worktree builds and runs
			// the produced tree's own `go test` binary -- a TestMain, a
			// package init, or any produced test is arbitrary model-authored
			// code, not the coordinator's own fixed-argument tooling -- so
			// it is routed through the mediated boundary exactly like every
			// other stage that runs produced code.
			run := instrumentedSuiteShared(runCtx, worktree, attribution, execution.mediatedVerificationStageRunner)
			return outcomeParts(checkAtomVerificationFromRun(worktree, run))
		case pipeline.StageMoleculeVerification:
			run := instrumentedSuiteShared(runCtx, worktree, attribution, execution.mediatedVerificationStageRunner)
			return outcomeParts(dischargeMoleculeVerificationFromRun(runCtx, worktree, obligations, run))
		case pipeline.StagePathCoverage:
			run := instrumentedSuiteShared(runCtx, worktree, attribution, execution.mediatedVerificationStageRunner)
			return outcomeParts(checkFunctionCoverageFromRun(worktree, attribution, run))
		default:
			return pipeline.StateFailed, fmt.Sprintf(
				"stage %d has no check wired into examineStructure's "+
					"unconditional wave", stage), nil
		}
	}
	unconditionalCandidates := pipeline.IntersectStages(examineStructureUnconditionalStages, correction)
	unconditionalApplicable, unconditionalDeclines :=
		declineProfiledStages(unconditionalCandidates, profile)
	recordProfileDeclines(ctx, ledger, profile, unconditionalDeclines)
	unconditionalRequirements := pipeline.RestrictToStages(pipeline.Requirements, unconditionalApplicable)
	unconditionalOptions := pipeline.ScheduleOptions{}
	if correction != nil {
		unconditionalRequirements = pipeline.RequirementsForStages(pipeline.Requirements, unconditionalApplicable)
		unconditionalOptions.PrerequisiteResults = prerequisiteResults
	}
	for _, decision := range pipeline.RunConcurrently(
		ctx, unconditionalRequirements,
		pipeline.ResourceClassMap(), withReuse(unconditionalRun), unconditionalOptions,
	) {
		ledger.recordDecision(ctx, decision)
	}

	// The profile's decision is made before the run starts, so it takes
	// priority over "blocked because the suite failed": a stage the profile
	// already declined was never going to run regardless of what the suite
	// did, and recording it blocked would misattribute the reason.
	verifiedCandidates := pipeline.IntersectStages(examineStructureVerifiedGatedStages, correction)
	verifiedApplicable, verifiedDeclines :=
		declineProfiledStages(verifiedCandidates, profile)
	recordProfileDeclines(ctx, ledger, profile, verifiedDeclines)

	if !verified {
		// What is left genuinely does need a passing suite: a mutation score
		// against a failing suite measures nothing, a timing against one
		// measures how long failure takes, and a repetition of it repeats a
		// failure.
		// atom-optimization joins these because it now runs after mutation
		// (PIPE-017): deciding what is worth rewriting without a mutation
		// score is deciding it under tests nobody has shown can detect a
		// fault, which is the thing the ordering exists to prevent.
		for _, stage := range verifiedApplicable {
			ledger.blocked(ctx, stage,
				"the suite does not pass, so nothing measured from running it "+
					"would mean anything")
		}
		return
	}

	// These five run through the same scheduler, restricted to this smaller
	// set. atom-mutation is the flow's one exclusive-mutating stage
	// (PIPE-059): it writes and restores a produced source file in place, so
	// RunConcurrently gives it a wave of its own before anything else in this
	// set is allowed to start, and atom-optimization — the ordering
	// TestAnAtomIsOptimisedOnlyOnceItsTestsCanCatchAMistake exists to enforce
	// (PIPE-017) — only becomes ready once that wave finishes, because it is
	// the one stage here whose real Requirements edge (atom-mutation) survives
	// RestrictToStages. Rewriting code is only as safe as the tests guarding
	// it, so deciding what is worth simplifying before the mutation score is
	// known would be deciding it under tests nobody has shown can detect a
	// fault. It is inert today because no rewrite is performed (PIPE-010),
	// which is exactly why the ordering is worth keeping correct now: the day
	// a rewrite lands, the sequence is already right rather than being
	// discovered to be wrong. Non-functional depends on every other check in
	// this verified subset and therefore runs in the final wave alone: timing a
	// suite beside fuzz/repetition measures scheduler contention rather than the
	// produced program against its quiet historical baseline.
	verifiedGatedRun := func(
		runCtx context.Context, stage pipeline.Number,
	) (pipeline.State, string, map[string]any) {
		switch stage {
		case pipeline.StageAtomFuzz:
			return outcomeParts(checkFuzzingWithRunner(
				runCtx, worktree, execution.mediatedVerificationStageRunner))
		case pipeline.StageRepetition:
			return outcomeParts(checkRepetitionWithRunner(
				runCtx, worktree, execution.mediatedVerificationStageRunner))
		case pipeline.StageNonFunctional:
			return outcomeParts(checkNonFunctionalWithRunner(runCtx, worktree, nonFunctionalScope{
				Baselines:          execution.repositories,
				ProjectID:          scope.projectID,
				RepositoryID:       scope.repositoryID,
				RepositoryRevision: scope.revision,
			}, execution.mediatedVerificationStageRunner))
		case pipeline.StageAtomMutation:
			// PIPE-107: shared with the critic's blind-spot finder
			// (agent_adversarial_review.go's findUnkilledMutants) rather than
			// calling checkMutations directly, so the two do not each pay
			// for an independent whole-suite mutation pass over the
			// identical tree.
			sharedOutcome, _ := execution.checkMutationsShared(
				runCtx, worktree, attribution, mutationResultConsumerLedger)
			return outcomeParts(sharedOutcome)
		case pipeline.StageAtomOptimization:
			return outcomeParts(checkSimplification(worktree, attribution))
		case pipeline.StageAtomComplexity:
			return outcomeParts(checkComplexityWithRunner(
				runCtx, worktree, attribution, execution.mediatedVerificationStageRunner))
		default:
			return pipeline.StateFailed, fmt.Sprintf(
				"stage %d has no check wired into examineStructure's "+
					"suite-verified wave", stage), nil
		}
	}
	verifiedRequirements := pipeline.RestrictToStages(pipeline.Requirements, verifiedApplicable)
	verifiedOptions := pipeline.ScheduleOptions{}
	if correction != nil {
		verifiedRequirements = pipeline.RequirementsForStages(pipeline.Requirements, verifiedApplicable)
		verifiedOptions.PrerequisiteResults = prerequisiteResults
	}
	for _, decision := range pipeline.RunConcurrently(
		ctx, verifiedRequirements,
		pipeline.ResourceClassMap(), withReuse(verifiedGatedRun), verifiedOptions,
	) {
		ledger.recordDecision(ctx, decision)
	}
}

// declineProfiledStages splits a candidate stage list into what the profile
// still asks examineStructureWithProfile to decide and what it has already
// decided, preserving the caller's order in both (PIPE-046a).
//
// This is deliberately checked before pipeline.RestrictToStages ever sees the
// list: a declined stage must never reach the scheduler at all, matching the
// guarantee TestPIPE046_AProfileSelectsADifferentStageSetFromTheSchedulerItself
// proved for RunConcurrently directly -- a stage the profile declines gets no
// Runner call, not a Runner call that happens to return skipped.
func declineProfiledStages(
	stages []pipeline.Number, profile pipeline.RunProfile,
) (applicable []pipeline.Number, declined []pipeline.ProfileDecline) {
	for _, stage := range stages {
		if reason, ok := profile.DeclinedReason(stage); ok {
			declined = append(declined, pipeline.ProfileDecline{Stage: stage, Reason: reason})
			continue
		}
		applicable = append(applicable, stage)
	}
	return applicable, declined
}

// recordProfileDeclines writes one skipped ledger row per stage the profile
// declined, before the wave that would otherwise have scheduled it
// (docs/plan.md's own integration note for PIPE-046a). The detail names both
// the profile and its stated reason, so a reader of the ledger sees a
// decision made before the run started rather than an unexplained skip.
func recordProfileDeclines(
	ctx context.Context,
	ledger *pipelineLedger,
	profile pipeline.RunProfile,
	declines []pipeline.ProfileDecline,
) {
	for _, decline := range declines {
		descriptor, described := pipeline.DescriptorFor(decline.Stage)
		if !described {
			// Descriptor coverage is a startup invariant. Failing closed here
			// prevents an unversioned skip from becoming certification evidence
			// if that invariant is ever bypassed.
			ledger.record(ctx, decline.Stage, pipeline.StateFailed,
				"the run profile declined a stage with no verifier descriptor", nil)
			continue
		}
		ledger.record(ctx, decline.Stage, pipeline.StateSkipped,
			fmt.Sprintf("declined in advance by run profile %q: %s", profile.Name, decline.Reason),
			map[string]any{
				"skip_authority":               "declared-run-profile",
				"profile":                      profile.Name,
				"reason":                       decline.Reason,
				"applicability_policy_version": descriptor.ApplicabilityPolicyVersion,
			})
	}
}

// outcomeParts renders a stageOutcome in pipeline.RunConcurrently's Runner
// vocabulary, following exactly the state mapping pipelineLedger.decide
// already uses — skipped stays skipped, held becomes satisfied, anything
// else becomes failed — so routing a check through the concurrent scheduler
// instead of straight into ledger.decide records the same state it always
// did.
func outcomeParts(outcome stageOutcome) (pipeline.State, string, map[string]any) {
	switch {
	case outcome.Skipped:
		return pipeline.StateSkipped, outcome.Detail, outcome.Evidence
	case outcome.Held:
		return pipeline.StateSatisfied, outcome.Detail, outcome.Evidence
	default:
		return pipeline.StateFailed, outcome.Detail, outcome.Evidence
	}
}
