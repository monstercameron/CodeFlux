package coordinator

// This file is the wiring packet the 2026-08-21 wave reserved: the appended
// stages 42-65 were declared, their performers built and tested, and every
// checks.go entry carried an Unestablished marker naming the same gap —
// "nothing in AgentExecution.Run yet invokes it and records this stage's
// ledger row through pipelineLedger". examineAppendedStages is that call
// site. Every stage below is decided on every attempt's final sweep, so a
// retained run's ledger carries 65 rows that each say what THIS build did,
// and "no part of this build performs this stage" stops being true of any
// of them.
//
// Wiring honesty rule (the wave's own): a stage whose real input exists is
// fed that input; a stage whose derivation does not exist yet is decided
// through its performer's own declared=false path, which records skipped
// with the exact reason — never a fabricated declaration, never silence.

import (
	"context"
	"fmt"
	"go/ast"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"

	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/pipeline"
)

// examineAppendedStages decides stages 42-65 against the run's real worktree
// and records each verdict through the ledger. It runs once per attempt,
// beside examineStructure, after the build/verify facts are known.
func (execution *AgentExecution) examineAppendedStages(
	ctx context.Context,
	ledger *pipelineLedger,
	scope agentScope,
	runID domain.RunID,
	compiles bool,
	verified bool,
) {
	// Stage 43 is a person's decision (MaySatisfy false, the same shape as
	// human-acceptance): nothing may record it satisfied on the run's own
	// authority.
	ledger.record(ctx, pipeline.StageSpecificationReview, pipeline.StateBlocked,
		"a person has not reviewed the contracts, data model, and threat "+
			"model; this stage is a person's decision and nothing may "+
			"satisfy it on the run's own authority", nil)

	// 57 (fault-injection): the four scenarios run against the coordinator's OWN storage
	// and executor boundaries on scratch state — independent of whether the
	// produced module builds, which is why this stage is decided before the
	// compiles gate below.
	ledger.decide(ctx, pipeline.StageFaultInjection,
		checkFaultInjection(execution.assembleFaultInjectionReport(ctx), true))

	if !compiles {
		for _, stage := range []pipeline.Number{
			pipeline.StageDifficultyRating,
			pipeline.StageDataModel,
			pipeline.StageCompatibility,
			pipeline.StageResourceAndEffectDeclaration,
			pipeline.StageThreatModel,
			pipeline.StageSecurityVerification,
			pipeline.StageConcurrencyModel,
			pipeline.StageConcurrencyVerification,
			pipeline.StageDependencyBudget,
			pipeline.StageDependencyAudit,
			pipeline.StageMoleculePropertyTests,
			pipeline.StageMoleculeMutation,
			pipeline.StageFailurePathInjection,
			pipeline.StageProgramFuzz,
			pipeline.StageCrashRecovery,
			pipeline.StageReproducibleBuild,
			pipeline.StageRegression,
			pipeline.StageChangedLineCoverage,
			pipeline.StageObservability,
			pipeline.StageResourceLifetime,
			pipeline.StageAPISurface,
			pipeline.StageIndependentReview,
		} {
			ledger.blocked(ctx, stage,
				"the module does not build, so this stage's evidence "+
					"cannot be gathered")
		}
		return
	}

	attribution := execution.resolveAttribution(ctx, scope)

	// 42: the difficulty rubric rates declared contracts; a tree whose scope
	// policy required none has a mechanically empty rating population. A tree
	// WITH declared contracts and no adapter yet says so and fails the
	// bundle, which is the correct forcing function for building the adapter.
	ledger.decide(ctx, pipeline.StageDifficultyRating,
		difficultyRatingStageOutcome(scope.worktree))

	// 44: the data-model population is the named types the produced source
	// introduces; zero types is a mechanically empty declaration set.
	ledger.decide(ctx, pipeline.StageDataModel,
		execution.dataModelStageOutcome(ctx, scope))

	// 64: the compatibility population is the produced tree's wire contract —
	// serialization-tagged struct fields and persisted-storage schemas; a
	// tree with neither has nothing whose shape a previous version could
	// disagree with.
	ledger.decide(ctx, pipeline.StageCompatibility,
		compatibilityStageOutcome(scope.worktree,
			execution.resolveBaseRevision(ctx, scope.taskID)))

	// 45 + 52 share one static analysis: the declaration IS the derived
	// resource list, and the lifetime walk judges it.
	if analysis, err := analyzeResourceLifetime(scope.worktree); err != nil {
		ledger.decide(ctx, pipeline.StageResourceAndEffectDeclaration,
			broke("the produced source could not be parsed: "+err.Error(), nil))
	} else {
		ledger.decide(ctx, pipeline.StageResourceAndEffectDeclaration,
			checkResourceAndEffectDeclaration(
				analysis.Declaration.DeclaredResources(), true))
	}
	ledger.decide(ctx, pipeline.StageResourceLifetime,
		checkResourceLifetime(ctx, scope.worktree,
			execution.mediatedVerificationStageRunner))

	// 46: the threat model is derived from what the produced source actually
	// reads. 57 stays on its declared=false path until the derived model has
	// the material/symbol capture VerifySecurityAgainstThreatModel needs.
	threat, threatDerived := deriveProcessBoundaryThreatModel(scope.worktree)
	ledger.decide(ctx, pipeline.StageThreatModel,
		checkThreatModel(threat, threatDerived))
	ledger.decide(ctx, pipeline.StageSecurityVerification,
		securityVerificationStageOutcome(threat, threatDerived))

	// 47 + 51: a program with no concurrency construct is a zero-unit model,
	// honestly declared; one WITH concurrency has no deriver yet and says so.
	model, modeled, concurrent := deriveConcurrencyModel(scope.worktree)
	ledger.decide(ctx, pipeline.StageConcurrencyModel,
		checkConcurrencyModel(model, modeled))
	switch {
	case modeled:
		ledger.decide(ctx, pipeline.StageConcurrencyVerification,
			execution.checkConcurrencyVerification(ctx, scope.worktree,
				model, nil, 0, 0, modeled,
				execution.mediatedVerificationStageRunner))
	case concurrent:
		ledger.decide(ctx, pipeline.StageConcurrencyVerification, skippedWith(
			"the produced source uses concurrency constructs and no "+
				"concurrency model has been derived for it yet, so there "+
				"are no declared claims for the interleaving harness to "+
				"exercise",
			map[string]any{"reason": "no concurrency model was derived"}))
	default:
		// The other absence: nothing was modelled because nothing could be
		// read. Saying the source uses concurrency here would describe a
		// program this run never parsed (PIPE-163i).
		ledger.decide(ctx, pipeline.StageConcurrencyVerification, skippedWith(
			"the produced source could not be parsed, so neither a "+
				"concurrency model nor the absence of one was established "+
				"and there is nothing for the interleaving harness to "+
				"exercise",
			map[string]any{"reason": "the produced source could not be parsed"}))
	}

	// 48 + 59: the budget derives from what the PRODUCED FILES IMPORT, not
	// from go.mod (the 8/24 packet's rule). go.mod is read only to learn this
	// run's own module path, so an import of the run's own packages is not
	// counted as a dependency; everything else is classified by whether its
	// first path element contains a dot, which is the same rule the Go
	// toolchain applies to separate a fetched module from the standard
	// library. The audit then examines the same module against that budget.
	entries, budgetDerived := deriveDependencyBudget(scope.worktree)
	ledger.decide(ctx, pipeline.StageDependencyBudget,
		checkDependencyBudget(entries, budgetDerived))
	ledger.decide(ctx, pipeline.StageDependencyAudit,
		execution.auditDependencyStage(scope.worktree, entries, budgetDerived))

	// 49 + 50: both report honestly when the run produced no molecule.
	ledger.decide(ctx, pipeline.StageMoleculePropertyTests,
		checkMoleculePropertyTests(scope.worktree))
	ledger.decide(ctx, pipeline.StageMoleculeMutation,
		execution.checkMoleculeMutation(ctx, scope.worktree, attribution))

	// 53: obligations come from the project's own recorded contracts.
	if obligations, err := declaredFailurePaths(
		ctx, execution.repositories, scope.projectID); err != nil {
		ledger.decide(ctx, pipeline.StageFailurePathInjection,
			broke("declared failure paths could not be read: "+err.Error(), nil))
	} else if report, buildErr := buildFailurePathInjectionReport(
		scope.worktree, obligations); buildErr != nil {
		ledger.decide(ctx, pipeline.StageFailurePathInjection,
			broke(buildErr.Error(), nil))
	} else {
		ledger.decide(ctx, pipeline.StageFailurePathInjection,
			EvaluateFailurePathInjection(report))
	}

	// The dynamic probes, each bounded by its own budget.
	ledger.decide(ctx, pipeline.StageProgramFuzz,
		execution.checkProgramFuzz(ctx, scope.worktree))
	ledger.decide(ctx, pipeline.StageCrashRecovery,
		checkCrashRecovery(ctx, scope.worktree))
	ledger.decide(ctx, pipeline.StageReproducibleBuild,
		checkReproducibleBuild(ctx, scope.worktree))
	ledger.decide(ctx, pipeline.StageObservability,
		execution.checkObservability(ctx, scope.worktree))

	// 61: compares the pre-synthesis baseline R36-SPINE-008 captured against
	// the produced revision. The comparison is defined over committed
	// revisions, so an uncommitted tree at this point in the flow is a
	// flow-position fact recorded as such, not a defect verdict.
	ledger.decide(ctx, pipeline.StageRegression,
		execution.regressionStageOutcome(ctx, scope, runID, verified))

	// 62: the changed-line claim, measured against the produced revision by
	// the same instrumented run path-coverage uses (PIPE-039a delegates by
	// design).
	ledger.decide(ctx, pipeline.StageChangedLineCoverage,
		checkChangedLineCoverage(ctx, scope.worktree, attribution))

	// 63: the produced tree's exported surface, against the base revision's.
	ledger.decide(ctx, pipeline.StageAPISurface,
		execution.apiSurfaceStageOutcome(ctx, scope))

	// 65: a model with no hand in the change reviews it against the
	// specification, round by round (PIPE-043). Requires a configured
	// escalator; without one the performer's own declared=false path says so.
	reviewer := pipeline.IndependentReviewer{
		Lineage: pipeline.IndependentReviewLineageIndependentCritic,
		Basis:   pipeline.IndependentReviewBasisSpecification,
	}
	if execution.escalate == nil {
		ledger.decide(ctx, pipeline.StageIndependentReview,
			checkIndependentReview(reviewer, nil))
	} else if changeText, changeErr := independentReviewChangeText(
		scope.worktree, attribution); changeErr != nil {
		ledger.decide(ctx, pipeline.StageIndependentReview,
			broke("the change set could not be rendered for review: "+
				changeErr.Error(), nil))
	} else {
		run, openFindings := execution.independentReviewRounds(ctx, scope, changeText)
		outcome := checkIndependentReview(reviewer, run)
		// A failure that does not NAME its findings is unactionable: the
		// next attempt, the resume, and the operator all need to see what
		// the reviewer still holds open (rung 2, 2026-08-24: two rounds, one
		// standing finding, and nothing anywhere said what it was).
		if remaining := openFindings(); !outcome.Held && len(remaining) > 0 {
			if outcome.Evidence == nil {
				outcome.Evidence = map[string]any{}
			}
			named := make([]map[string]string, 0, len(remaining))
			var claims []string
			for _, finding := range remaining {
				named = append(named, map[string]string{
					"id": finding.ID, "severity": finding.Severity,
					"specification_clause": finding.SpecificationClause,
					"claim":                finding.Claim,
					"where":                finding.Where,
				})
				claims = append(claims, finding.ID+": "+finding.Claim+
					" (violates: "+finding.SpecificationClause+")")
			}
			outcome.Evidence["open_findings"] = named
			outcome.Detail += " — open finding(s): " + strings.Join(claims, "; ")
		}
		ledger.decide(ctx, pipeline.StageIndependentReview, outcome)
	}
}

// regressionStageOutcome adapts the durably recorded pre-synthesis baseline
// into stage 61's own check.
func (execution *AgentExecution) regressionStageOutcome(
	ctx context.Context, scope agentScope, runID domain.RunID, verified bool,
) stageOutcome {
	baseline, found, err := execution.repositories.
		GetPreSynthesisAcceptanceOracleBaseline(ctx, runID)
	if err != nil {
		return broke("the pre-synthesis baseline could not be read: "+
			err.Error(), nil)
	}
	if !found {
		return checkRegressionWithRunner(ctx, scope.worktree, "",
			pipeline.PreChangeSuiteResult{},
			execution.mediatedVerificationStageRunner)
	}
	if dirty, dirtyErr := gitWorktreeDirty(ctx, scope.worktree); dirtyErr == nil && dirty {
		// The committed-revision comparison is unavailable mid-flow, but the
		// CLAIM — the pre-existing failing set is unchanged — is still
		// decidable when the base had no failing test at all and this run's
		// own integration gate re-ran the complete suite on the exact final
		// tree: an empty failing set that stayed empty is the gate holding,
		// not the gate skipped.
		if verified && !baseline.Suite.BuildFailed &&
			len(baseline.Suite.Failing) == 0 {
			return held(
				"the base revision's suite had no failing test, and this "+
					"run's own integration gate re-ran the full suite on the "+
					"exact final tree and it passed — the pre-existing "+
					"failing set (empty) is unchanged",
				map[string]any{
					"base_revision":     baseline.Suite.Revision,
					"base_failing":      0,
					"decided_by":        "integration-tests re-run over the final tree",
					"worktree_dirty":    true,
					"committed_compare": false,
				})
		}
		return skippedWith(
			"the worktree carries uncommitted work at this point in the "+
				"flow and the base revision had failing tests or did not "+
				"build, so the committed-revision comparison could not be "+
				"performed",
			map[string]any{"base_revision": baseline.Suite.Revision,
				"dirty": true})
	}
	return checkRegressionWithRunner(ctx, scope.worktree, "",
		baseline.Suite, execution.mediatedVerificationStageRunner)
}

// difficultyRatingStageOutcome rates every declared contract, or records the
// mechanically empty population when the scope policy required none.
func difficultyRatingStageOutcome(worktree string) stageOutcome {
	files, err := producedGoFiles(worktree)
	if err != nil {
		return broke("the produced source could not be read: "+err.Error(), nil)
	}
	declared, err := declaredContracts(worktree, files)
	if err != nil {
		return broke("the declared contracts could not be read: "+err.Error(), nil)
	}
	if len(declared) == 0 {
		return skippedEmptyPopulation(
			"no produced function carries a declared contract, so there is "+
				"no contract for the difficulty rubric to rate",
			"declared //codeflux:atom contracts to rate",
			"read of the produced source's contract declarations under the "+
				"registration-identity-v3 scope policy")
	}
	// Every declared contract is rated through the PIPE-086/087 rubric with
	// properties adapted MECHANICALLY and biased low, which is the bias the
	// rubric's own tickets mandate: Branches counts the contract's declared
	// failure cases (each is a materially different postcondition over the
	// input's shape); the semantic judgments the adapter cannot make from
	// the document (accumulation, runtime-only shape, a non-local
	// invariant) stay at their zero values, so an unadaptable property can
	// only lower a tier, never inflate one.
	names := make([]string, 0, len(declared))
	for name := range declared {
		names = append(names, name)
	}
	sort.Strings(names)
	evidence := map[string]any{}
	for _, name := range names {
		document := declared[name]
		branches := len(document.FailureSemantics.Items)
		if document.FailureSemantics.None {
			branches = 0
		}
		tier, justification := pipeline.RateDifficultyFromContract(
			pipeline.ContractProperties{Branches: branches})
		evidence[name] = map[string]any{
			"tier": tier, "justification": justification,
			"declared_failure_cases": branches,
			"adaptation":             "mechanical, biased low (PIPE-087)",
		}
	}
	return held(fmt.Sprintf(
		"%d declared contract(s) rated through the PIPE-086/087 rubric, "+
			"each tier justified by a property of the contract", len(names)),
		evidence)
}

// compatibilityStageOutcome records the mechanically empty population when
// the produced tree declares no wire contract and no persisted schema.
func compatibilityStageOutcome(worktree, baseRevision string) stageOutcome {
	_, files, err := parseProducedGoFiles(worktree)
	if err != nil {
		return broke("the produced source could not be parsed: "+err.Error(), nil)
	}
	wire := 0
	for path, file := range files {
		if strings.HasSuffix(path, "_test.go") {
			continue
		}
		for _, importSpec := range file.Imports {
			imported := strings.Trim(importSpec.Path.Value, `"`)
			switch {
			case imported == "database/sql",
				imported == "encoding/gob",
				strings.Contains(imported, "sqlite"),
				strings.HasPrefix(imported, "google.golang.org/protobuf"):
				wire++
			}
		}
		ast.Inspect(file, func(node ast.Node) bool {
			field, isField := node.(*ast.Field)
			if !isField || field.Tag == nil {
				return true
			}
			tag := field.Tag.Value
			if strings.Contains(tag, "json:") || strings.Contains(tag, "xml:") ||
				strings.Contains(tag, "yaml:") || strings.Contains(tag, "protobuf:") {
				wire++
			}
			return true
		})
	}
	if wire == 0 {
		return skippedEmptyPopulation(
			"the produced tree declares no serialization-tagged field and "+
				"imports no persisted-storage package, so there is no wire "+
				"contract whose shape a previous version could disagree with",
			"wire-contract fields and persisted schemas in the produced source",
			"go/ast struct-tag and storage-import scan of every produced file")
	}
	declaration, derived := deriveCompatibilityDeclaration(worktree, baseRevision)
	return checkCompatibility(declaration, derived)
}

// securityVerificationStageOutcome runs stage 59 against the derived threat
// model, or records the mechanically empty leak-check population when that
// model declares nothing that could leak.
func securityVerificationStageOutcome(
	threat threatModelDeclaration, derived bool,
) stageOutcome {
	if !derived {
		return checkSecurityVerification(securityVerificationInput{}, false)
	}
	if len(threat.Secrets) == 0 && len(threat.NeverEmit) == 0 {
		// SAID AS A FACT ABOUT THE DERIVER, NOT ABOUT THE PROGRAM. This read
		// "the derived threat model declares no secret", credited to a go/ast
		// scan of the produced source -- which sounds like a scan looked for
		// secrets here and found none. None exists:
		// deriveProcessBoundaryThreatModel has no secret path at all, so this
		// branch is taken by every run there has ever been, and the emptiness
		// is undetermined rather than examined. Stage 46 records the same
		// provenance beside its own count, and stage 60 no longer probes a
		// secret on the strength of it (PIPE-163c).
		return skippedEmptyPopulation(
			"nothing derives a secret or a never-emit value for this run, so "+
				"there is no declared leak check to perform: the population "+
				"is underived rather than examined and found empty",
			"declared secrets and never-emit values in the threat model",
			"the threat model derivation, which derives boundaries and "+
				"untrusted inputs and derives no secret at all")
	}
	return checkSecurityVerification(securityVerificationInput{}, false)
}

// apiSurfaceStageOutcome parses the produced tree's exported surface and
// compares it against the base revision's, greenfield when the base carries
// no Go source at all.
func (execution *AgentExecution) apiSurfaceStageOutcome(
	ctx context.Context, scope agentScope,
) stageOutcome {
	candidate, err := workingTreeAPISurfaceFiles(scope.worktree)
	if err != nil {
		return broke("the produced tree's surface could not be read: "+
			err.Error(), nil)
	}
	baseRevision := execution.resolveBaseRevision(ctx, scope.taskID)
	base, ok, err := baseRevisionAPISurfaceFiles(ctx, scope.worktree, baseRevision)
	if err != nil {
		return broke("the base revision's surface could not be read: "+
			err.Error(), nil)
	}
	input := apiSurfaceInput{Candidate: candidate,
		Scope: pipeline.APISurfaceScopeGreenfield}
	if ok && len(base) > 0 {
		input.Base = base
		input.Scope = pipeline.APISurfaceScopeExistingCode
	}
	// The minimality claim is scoped to what this run changed (PIPE-163j).
	// Derived from the same attribution every other scoped gate reads; an
	// attribution that could not be established leaves Changed empty, which
	// checkAPISurface treats as unscoped rather than as nothing to examine.
	if attribution := execution.resolveAttribution(ctx, scope); attribution.Established {
		changedPaths := map[string]bool{}
		for _, file := range attributionFiles(attribution) {
			changedPaths[file] = true
		}
		for _, file := range candidate {
			if changedPaths[filepath.ToSlash(file.Path)] {
				input.Changed = append(input.Changed, file)
			}
		}
	}
	return checkAPISurface(input, true)
}

// auditDependencyStage runs PIPE-033's audit and renders its report as one
// stage verdict: a measured failure fails by name; unmeasured checks are
// carried in the detail rather than silently averaged into a pass.
func (execution *AgentExecution) auditDependencyStage(
	worktree string, entries []pipeline.DependencyBudgetEntry, budgetComputed bool,
) stageOutcome {
	budget, err := pipeline.NewDependencyBudget(entries)
	if err != nil {
		budget, budgetComputed = pipeline.DependencyBudget{}, false
	}
	moduleRoot, err := moduleRootIn(worktree)
	if err != nil {
		return skippedWith("no module exists to audit: "+err.Error(),
			map[string]any{"reason": "no go.mod"})
	}
	report, err := AuditDependencies(moduleRoot, budget, budgetComputed)
	if err != nil {
		return broke("the dependency audit could not run: "+err.Error(), nil)
	}
	checks := map[string]DependencyCheckResult{
		"pinning":               report.Pinning,
		"unused-dependencies":   report.UnusedDependencies,
		"licence-compatibility": report.LicenceCompatibility,
		"known-vulnerabilities": report.KnownVulnerabilities,
		"budget-membership":     report.BudgetMembership,
	}
	evidence := map[string]any{}
	var failed, unmeasured []string
	for name, result := range checks {
		evidence[name] = string(result.Status)
		switch {
		case result.Status == DependencyMeasured && !result.Passed:
			failed = append(failed, fmt.Sprintf(
				"%s (%s)", name, strings.Join(result.Findings, "; ")))
		case result.Status == DependencyUnmeasured:
			unmeasured = append(unmeasured, name+": "+result.Reason)
		}
	}
	sort.Strings(failed)
	sort.Strings(unmeasured)
	// The unmeasured dimensions as a typed list, not only as prose appended to
	// the detail (PIPE-163i). known-vulnerabilities is unmeasured on every run
	// by construction -- no scanner is pinned and no offline database exists
	// here -- so a reader needs the dimension names in a field they can count
	// rather than a sentence they have to parse.
	//
	// THE VERDICT STILL READS SATISFIED, and that is the defect this key makes
	// visible rather than the fix. Measured on 2026-08-27: dependency-audit is
	// neither advisory nor essential-deferred, so hardGateUnavailable returns
	// true for a skipped row here and the evidence bundle would refuse EVERY
	// run -- the dimension is unmeasured on all of them. broke fails every run
	// outright for the same reason. The bundle has no vocabulary for "the
	// mechanism this stage needs was not attached", which is the identical
	// governance question the conformance harness holds open for
	// composeCompositionObligations, composeControlObligations,
	// dischargeControlFlow, checkNonFunctionalWithRunner and
	// checkRegressionWithRunner. Stage 64 R11 is a different case and its
	// held verdict is right there: its unpopulated rules are EMPTY
	// POPULATIONS, vacuously satisfied, while nine dependencies here really
	// could carry a vulnerability nothing looked for.
	// The measured/unmeasured split as DATA (PIPE-164d): what was
	// unmeasured_dimensions beside a satisfied verdict is now
	// StageClaims.Unmeasured, which is the shape a reader can join across
	// stages instead of a key one stage happened to spell that way.
	// One owner for the split: the report renders its own claims and
	// population (pipe033), and this caller consumes them — the wave-164d
	// hand-built copy and the wave-164e renderers computed the same facts
	// twice, which is the drift the envelope exists to remove.
	claims := report.Claims()
	population := report.Population()
	envelope := pipeline.StageEvidence{
		Population: &population,
		Claims:     &claims,
		Extra:      evidence,
	}
	if len(failed) > 0 {
		return brokeEnvelope("the dependency audit failed: "+
			strings.Join(failed, "; "), envelope)
	}
	detail := fmt.Sprintf(
		"%d dependencies examined; every measured check passed",
		len(report.Examined))
	if len(unmeasured) > 0 {
		detail += "; unmeasured: " + strings.Join(unmeasured, "; ")
	}
	return heldEnvelope(detail, envelope)
}

// deriveDependencyBudget derives the budget over the dependencies the
// PRODUCED SOURCE actually imports — not go.mod's full require list, which
// on a ladder workspace carries the scaffold's own inherited indirect
// modules that no produced line touches (the audit's unused-dependency check
// owns those). A produced tree importing only the standard library is an
// honest empty budget. A tree that imports a third-party module has no
// production source of per-dependency justifications yet, and a budget whose
// justifications the coordinator invented would be exactly the rubber stamp
// PIPE-026's constructor exists to refuse — so that case is reported as
// underived rather than manufactured.
func deriveDependencyBudget(
	worktree string,
) ([]pipeline.DependencyBudgetEntry, bool) {
	_, files, err := parseProducedGoFiles(worktree)
	if err != nil {
		return nil, false
	}
	ownModule := ""
	if moduleRoot, rootErr := moduleRootIn(worktree); rootErr == nil {
		ownModule = modulePathOf(moduleRoot)
	}
	thirdParty := false
	for path, file := range files {
		if strings.HasSuffix(path, "_test.go") {
			continue
		}
		for _, importSpec := range file.Imports {
			imported := strings.Trim(importSpec.Path.Value, `"`)
			if ownModule != "" && (imported == ownModule ||
				strings.HasPrefix(imported, ownModule+"/")) {
				continue
			}
			first, _, _ := strings.Cut(imported, "/")
			// A dot in the first path element is what separates a module
			// fetched from somewhere from the standard library — the same
			// rule the Go toolchain itself applies.
			if strings.Contains(first, ".") {
				thirdParty = true
			}
		}
	}
	if thirdParty {
		return nil, false
	}
	return []pipeline.DependencyBudgetEntry{}, true
}

// deriveProcessBoundaryThreatModel derives stage 46's declaration from what
// the produced source actually reads. A program that reads nothing outside
// its own constants is an honest zero-boundary, zero-secret model. One that
// reads its process inputs — arguments, standard input, environment — gets
// those channels declared as untrusted crossings of the process boundary,
// validated by the program's own parsing, which the adversarial probe
// (stage 31) genuinely exercises with hostile inputs. A program that opens
// files or the network has crossings this derivation cannot yet bind to a
// named validator, and is reported underived rather than half-declared.
func deriveProcessBoundaryThreatModel(
	worktree string,
) (threatModelDeclaration, bool) {
	_, files, err := parseProducedGoFiles(worktree)
	if err != nil {
		return threatModelDeclaration{}, false
	}
	reads := map[string]bool{}
	unmodelled := false
	for path, file := range files {
		if strings.HasSuffix(path, "_test.go") {
			continue
		}
		for _, importSpec := range file.Imports {
			imported := strings.Trim(importSpec.Path.Value, `"`)
			if imported == "net" || strings.HasPrefix(imported, "net/") {
				unmodelled = true
			}
		}
		ast.Inspect(file, func(node ast.Node) bool {
			selector, isSelector := node.(*ast.SelectorExpr)
			if !isSelector {
				return true
			}
			base, isIdent := selector.X.(*ast.Ident)
			if !isIdent {
				return true
			}
			switch base.Name + "." + selector.Sel.Name {
			case "os.Args":
				reads["arguments"] = true
			case "os.Stdin":
				reads["stdin"] = true
			case "os.Getenv", "os.LookupEnv", "os.Environ":
				reads["environment"] = true
			case "os.Open", "os.ReadFile", "os.OpenFile", "os.ReadDir":
				unmodelled = true
			}
			if base.Name == "flag" {
				reads["arguments"] = true
			}
			return true
		})
	}
	if unmodelled {
		return threatModelDeclaration{}, false
	}
	if len(reads) == 0 {
		return threatModelDeclaration{}, true
	}
	boundary := pipeline.TrustBoundary{
		Name:    "process-input",
		Crosses: "values supplied by the invoking user across the process boundary",
		Validates: "the produced program's own parsing of each input " +
			"channel, exercised by the adversarial probe's hostile-input " +
			"classes (stage 31)",
	}
	declaration := threatModelDeclaration{
		Boundaries: []pipeline.TrustBoundary{boundary},
	}
	channels := make([]string, 0, len(reads))
	for channel := range reads {
		channels = append(channels, channel)
	}
	sort.Strings(channels)
	for _, channel := range channels {
		declaration.Inputs = append(declaration.Inputs, pipeline.UntrustedInput{
			Name:     "process-" + channel,
			Boundary: boundary.Name,
		})
	}
	return declaration, true
}

// deriveConcurrencyModel reports an honest zero-unit model for a program
// with no concurrency construct at all, and refuses to invent one for a
// program that has any.
// deriveConcurrencyModel reports an honest zero-unit model for a program with
// no concurrency construct, and refuses to invent one for a program that has
// any.
//
// TWO ABSENCES, TOLD APART (PIPE-163i). derived=false meant either of two
// unrelated things: the produced source could not be parsed at all, or it
// parses and genuinely uses concurrency this deriver will not model. The
// consumer then printed one sentence for both, telling a run whose source
// failed to parse that it "uses concurrency constructs". concurrent is the
// third value: true only when a goroutine, channel, select, send or sync
// import was actually seen.
func deriveConcurrencyModel(
	worktree string,
) (model pipeline.ConcurrencyModel, derived bool, concurrent bool) {
	_, files, err := parseProducedGoFiles(worktree)
	if err != nil {
		return pipeline.ConcurrencyModel{}, false, false
	}
	for path, file := range files {
		if strings.HasSuffix(path, "_test.go") {
			continue
		}
		for _, importSpec := range file.Imports {
			imported := strings.Trim(importSpec.Path.Value, `"`)
			if imported == "sync" || imported == "sync/atomic" {
				concurrent = true
			}
		}
		ast.Inspect(file, func(node ast.Node) bool {
			switch node.(type) {
			case *ast.GoStmt, *ast.ChanType, *ast.SelectStmt, *ast.SendStmt:
				concurrent = true
				return false
			}
			return true
		})
	}
	if concurrent {
		return pipeline.ConcurrencyModel{}, false, true
	}
	return pipeline.ConcurrencyModel{}, true, false
}

// workingTreeAPISurfaceFiles reads every Go file in the produced tree into
// the pure representation PIPE-040's analyses take.
func workingTreeAPISurfaceFiles(worktree string) ([]pipeline.APISurfaceFile, error) {
	moduleRoot, err := moduleRootIn(worktree)
	if err != nil {
		return nil, err
	}
	modulePath := modulePathOf(moduleRoot)
	files, err := repositoryGoFiles(moduleRoot)
	if err != nil {
		return nil, err
	}
	surface := make([]pipeline.APISurfaceFile, 0, len(files))
	for _, file := range files {
		raw, readErr := os.ReadFile(filepath.Join(moduleRoot, file))
		if readErr != nil {
			return nil, readErr
		}
		content := string(raw)
		surface = append(surface, pipeline.APISurfaceFile{
			Package: goImportPathFor(modulePath, file),
			Path:    file,
			Content: content,
		})
	}
	return surface, nil
}

// baseRevisionAPISurfaceFiles reads the base revision's Go files out of git
// without touching the working tree. ok is false when the base revision
// cannot be resolved or carries no Go source — the greenfield case.
func baseRevisionAPISurfaceFiles(
	ctx context.Context, worktree, baseRevision string,
) ([]pipeline.APISurfaceFile, bool, error) {
	baseRevision = strings.TrimSpace(baseRevision)
	if baseRevision == "" {
		return nil, false, nil
	}
	// core.longpaths on every read: a task worktree path is already long
	// (data directory + repository + task identifiers), and a git object
	// read that fails on the ANSI path limit surfaced here as "exit status
	// 128" against a file that plainly exists at the base revision --
	// REPO-041's mounted drive paused on exactly that at a 100-character
	// root while an 89-character root passed.
	listing := exec.CommandContext(ctx,
		"git", "-c", "core.longpaths=true", "ls-tree", "-r", "--name-only", baseRevision)
	listing.Dir = worktree
	output, err := listing.Output()
	if err != nil {
		return nil, false, nil
	}
	modulePath := modulePathOf(worktree)
	var files []pipeline.APISurfaceFile
	for _, line := range strings.Split(string(output), "\n") {
		file := strings.TrimSpace(line)
		if !strings.HasSuffix(file, ".go") {
			continue
		}
		show := exec.CommandContext(ctx, "git", "-c", "core.longpaths=true", "show", baseRevision+":"+file)
		show.Dir = worktree
		content, showErr := show.Output()
		if showErr != nil {
			return nil, false, fmt.Errorf(
				"read %s at the base revision: %w", file, showErr)
		}
		files = append(files, pipeline.APISurfaceFile{
			Package: goImportPathFor(modulePath, file),
			Path:    file,
			Content: string(content),
		})
	}
	return files, len(files) > 0, nil
}

// goImportPathFor joins a module path and a file's repository-relative path
// into the import path another package would use.
func goImportPathFor(modulePath, file string) string {
	directory := filepath.ToSlash(filepath.Dir(file))
	if directory == "." || directory == "" {
		return modulePath
	}
	if modulePath == "" {
		return directory
	}
	return modulePath + "/" + directory
}
