package coordinator

import (
	"context"
	"encoding/json"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/pipeline"
	"codeflux.dev/codeflux/internal/planning"
	"codeflux.dev/codeflux/internal/storage"
)

// describeContracts states what each produced function promises, and —
// PIPE-137/PIPE-140 — checks that promise against what the function actually
// does.
//
// A contract used to be read off the finished implementation: "effects" and
// "pure" were computed by re-walking the same function body checkAtoms would
// later re-walk to decide the very thing the contract claimed. Two facts
// computed from one source by the same method cannot disagree, so the
// contract could not fail to describe its own implementation — it was
// unfalsifiable by construction, whatever the code actually was.
//
// The declared half of a contract now comes from somewhere else entirely:
// declaredContracts reads the //codeflux:atom doc comment AGENTS.md's "Atom
// Documentation Style" already requires, which is text the atom's author
// wrote, independent of the AST walk that decides what the body observably
// does. Preconditions, postconditions, and declared effects come from there.
// Signature, parameter/result types, and whether a function returns an error
// are left as objective facts read from the type signature — those were
// never the vacuous half; a function's own declared parameter types cannot
// disagree with its parameter types.
//
// A function with no admitted directive, or an unparsable one, has no
// declared contract and is recorded as such rather than having one invented
// for it from its body — inventing one is exactly the defect being removed.
// When nothing produced carries a declared contract, this stage cannot yet
// establish the gate and records skipped, not satisfied, matching the
// vacuity guard PIPE-010 and PIPE-011 established. When a declared contract
// disagrees with what was observed — a function that declares no effects but
// reaches outside its own arguments — that is a real, checkable
// contradiction and the stage fails, naming it (PIPE-140): this is what
// makes the declared-effects half of an atom's contract worth anything,
// where before nothing ever compared it against reality.
func describeContracts(worktree string) stageOutcome {
	return describeContractsWithPlan(worktree, nil)
}

// Interface (PIPE-163l).
//
// Population: every produced non-test declaration, scoped by
// registration-identity-v3 for which of them OWE a //codeflux:atom contract.
// Upstream facts: readProducedFunctions, declaredContracts (the atom comments
// in the produced source), and the compiled plan when one is bound.
// Outputs: broke on a planning-binding problem, on a declared effect its body
// contradicts, or on a required contract nobody declared; a typed
// empty-population skip when no function owes one; otherwise held.
// Evidence: contracts (per function: signature, inputs, outputs, errors,
// calls, branches, complexity, observed effects and purity, and for declared
// entries the declared effects, purity, preconditions and postconditions),
// declared_count, undeclared, required_undeclared, planning_semantic_binding,
// contract_scope_policy.
//
// WHAT THE HELD VERDICT CLAIMS, exactly: every contract declared in source
// agrees with the body this check just read. It does NOT claim the contract
// matches the task's intent, and it does NOT claim the declared set is
// complete -- task_intent_consistency and semantic_completeness are recorded
// not-checked, the detail says so in words, and agent_decision_telemetry
// demotes this stage's evidence strength to closure on those two keys. That
// is the baseline 151bi's verdict split has to start from, pinned in
// pipe163d_planning_gates_test.go.
//
// Known divergence (151ax): the failure semantics declared here live in
// source comments, while stage 53 builds its failure-path obligations from
// the registered semantic contracts in SQLite. Two sources, one question, and
// rung 6 recorded both answers at once. Each stage now names the source it
// read; reconciling them is the authoritative-interface work.
func describeContractsWithPlan(worktree string, plan *planning.CompiledPlan) stageOutcome {
	functions, err := readProducedFunctions(worktree)
	if err != nil {
		return broke("the produced source could not be parsed: "+err.Error(), nil)
	}
	files, err := producedGoFiles(worktree)
	if err != nil {
		return broke("the produced source could not be read: "+err.Error(), nil)
	}
	declared, err := declaredContracts(worktree, files)
	if err != nil {
		return broke("the declared atom documentation could not be read: "+
			err.Error(), nil)
	}

	contracts := map[string]any{}
	var undeclared []string
	var requiredUndeclared []string
	var privateImplementationUndeclared []string
	var disagreements []string
	declaredCount := 0
	for _, function := range functions {
		if isTestScaffolding(function) {
			continue
		}
		entry := map[string]any{
			"file":             function.File,
			"signature":        function.Signature,
			"inputs":           function.Parameters,
			"outputs":          function.Results,
			"errors":           function.ReturnsError,
			"exported":         function.Exported,
			"calls":            function.Calls,
			"branches":         function.Branches,
			"complexity":       function.TimeComplexity,
			"complexity_basis": function.ComplexityBasis,
			// The observed half: what the body was actually seen to do,
			// independent of anything declared about it.
			"observed_effects":           function.Effects,
			"observed_pure":              function.Pure,
			"planning_behavior_unit_ids": function.PlanningBehaviorUnitIDs,
		}
		document, hasDeclaration := declared[function.Name]
		if !hasDeclaration {
			entry["declared"] = false
			contracts[function.Name] = entry
			undeclared = append(undeclared, function.Name)
			if needsRegistrableSemanticContract(function) {
				requiredUndeclared = append(requiredUndeclared, function.Name)
			} else if function.Name != "main" && function.Name != "init" {
				privateImplementationUndeclared = append(privateImplementationUndeclared, function.Name)
			}
			continue
		}
		declaredCount++
		declaredPure := declaredPurity(document)
		entry["declared"] = true
		entry["declared_effects"] = declaredEffectNames(document)
		entry["declared_pure"] = declaredPure
		entry["preconditions"] = document.Preconditions.Items
		entry["postconditions"] = document.Postconditions.Items
		contracts[function.Name] = entry
		if declaredPure && !function.Pure {
			disagreements = append(disagreements, fmt.Sprintf(
				"%s declares \"Effects: None: pure atom\" but its body reaches "+
					"outside its arguments: %s",
				function.Name, strings.Join(function.Effects, ", ")))
		}
	}
	sort.Strings(undeclared)
	sort.Strings(requiredUndeclared)
	sort.Strings(privateImplementationUndeclared)
	sort.Strings(disagreements)
	planningBinding, bindingProblems := planningDeclarationBinding(
		functions, typeBehaviorUnitBindings(worktree, files), plan)
	evidence := map[string]any{
		"contracts":                        contracts,
		"implementation_agreement_checked": true,
		"task_intent_consistency":          "not-checked",
		"semantic_completeness":            "not-checked",
		"planning_semantic_binding":        planningBinding,
		// PIPE-151g: how many host-compiled unit contracts the reviewed plan
		// carries. Zero with a bound plan means the graph predates contract
		// compilation; absent plan keeps reading unbound above.
		"planning_unit_contracts": plannedUnitContractCount(plan),
		// false now for the entries this can vouch for: a declared entry's
		// effects field is text the author wrote before this check ever ran,
		// not a re-derivation of what the check itself just observed.
		"derived_after":                     false,
		"declared_count":                    declaredCount,
		"undeclared_count":                  len(undeclared),
		"undeclared":                        undeclared,
		"required_undeclared":               requiredUndeclared,
		"private_implementation_undeclared": privateImplementationUndeclared,
		"contract_scope_policy":             "registration-identity-v3",
	}
	if len(bindingProblems) > 0 {
		evidence["planning_binding_problems"] = bindingProblems
		return broke("reviewed behavior-unit identities are not bound exactly once to produced declarations: "+strings.Join(bindingProblems, "; "), evidence)
	}
	if len(contracts) == 0 {
		// Typed: this stage is a hard gate, and hardGateUnavailable (below in
		// this file) fails a bundle closed on a bare prose skip. A run that
		// produced no function has an examined-and-empty population, which is
		// exactly the shape mechanicallyEmptyPopulationSkip accepts.
		return skippedEnvelope("the run produced no function to describe",
			pipeline.StageEvidence{
				Skip: &pipeline.StageSkip{
					Authority:     pipeline.SkipAuthorityEmptyPopulation,
					Population:    "produced non-test function declarations",
					EstablishedBy: "go/ast parse of every file this run wrote",
				},
				Extra: evidence,
			})
	}
	if len(disagreements) > 0 {
		evidence["disagreements"] = disagreements
		return broke(fmt.Sprintf(
			"%d unit(s) declare effects their implementation contradicts: %s",
			len(disagreements), strings.Join(disagreements, "; ")), evidence)
	}
	if len(requiredUndeclared) > 0 {
		return broke(fmt.Sprintf(
			"%d produced non-entrypoint function(s) have no source-declared semantic contract: %s",
			len(requiredUndeclared), strings.Join(requiredUndeclared, ", ")), evidence)
	}
	if declaredCount == 0 {
		// Reached only when requiredUndeclared is empty too: no produced
		// function OWES a contract under the registration-identity scope
		// policy, so the agreement-check population is mechanically empty.
		// A function that owes one and lacks it takes the broke path above.
		evidence["skip_authority"] = "mechanically-established-empty-population"
		evidence["population"] = "produced functions required to carry a //codeflux:atom contract"
		evidence["established_by"] = "the registration-identity-v3 contract scope policy over the parsed produced source"
		return skippedWith(fmt.Sprintf(
			"%d function(s) produced, none carries a //codeflux:atom declared "+
				"contract to check agreement against yet", len(contracts)),
			evidence)
	}
	return held(fmt.Sprintf(
		"implementation-agreement closure: %d of %d function contract(s) are "+
			"declared in source and every declared one agrees with its body; "+
			"task-intent consistency and semantic completeness remain unproved",
		declaredCount, len(contracts)), evidence)
}

// typeDeclarationBinding is one named-type declaration in a production file
// carrying behavior-unit markers. Types are eligible owners for the same
// reason atomdoc admits them for //codeflux:atom: a reviewed component like a
// domain record IS a type, and demanding a function owner forced the model to
// hang a domain identity on whichever function stood nearest — rung 144 saw
// fifteen explicit instructions to do exactly that and, reasonably, declined.
type typeDeclarationBinding struct {
	File string
	Name string
	IDs  []string
}

// typeBehaviorUnitBindings collects behavior-unit markers from named-type
// declarations in produced non-test files, reading the same doc-comment
// groups atomdoc reads (TypeSpec doc first, the enclosing GenDecl's doc for
// the ordinary single-spec `type X struct` shape).
func typeBehaviorUnitBindings(worktree string, files []string) []typeDeclarationBinding {
	var bindings []typeDeclarationBinding
	for _, file := range files {
		if strings.HasSuffix(file, "_test.go") {
			continue
		}
		parsed, err := parser.ParseFile(
			token.NewFileSet(), file,
			mustReadProduced(worktree, file), parser.ParseComments)
		if err != nil {
			continue
		}
		for _, declaration := range parsed.Decls {
			generic, isGeneric := declaration.(*ast.GenDecl)
			if !isGeneric {
				continue
			}
			for _, specification := range generic.Specs {
				typeSpec, isType := specification.(*ast.TypeSpec)
				if !isType {
					continue
				}
				doc := typeSpec.Doc
				if doc == nil && len(generic.Specs) == 1 {
					doc = generic.Doc
				}
				if ids := planningBehaviorUnitMarkers(doc); len(ids) > 0 {
					bindings = append(bindings, typeDeclarationBinding{
						File: file, Name: typeSpec.Name.Name, IDs: ids,
					})
				}
			}
		}
	}
	return bindings
}

func mustReadProduced(worktree, file string) []byte {
	body, err := os.ReadFile(filepath.Join(worktree, file))
	if err != nil {
		return nil
	}
	return body
}

func planningDeclarationBinding(functions []producedFunction, types []typeDeclarationBinding, plan *planning.CompiledPlan) (string, []string) {
	if plan == nil {
		return "unbound", nil
	}
	expected := map[string]bool{}
	productionPaths := map[string]bool{}
	for _, unit := range plan.Implementation.BehaviorUnits {
		expected[unit.ID] = true
	}
	for _, unit := range plan.Units {
		if unit.Role == planning.FileProductionSource {
			productionPaths[unit.Path] = true
		}
	}
	if len(expected) == 0 {
		return "unbound-no-reviewed-behavior-units", nil
	}
	owners := map[string][]string{}
	var problems []string
	for _, function := range functions {
		for _, id := range function.PlanningBehaviorUnitIDs {
			if isTestScaffolding(function) || !productionPaths[function.File] {
				problems = append(problems, "ineligible owner "+function.File+":"+function.Name+" for "+id)
				continue
			}
			if !expected[id] {
				problems = append(problems, "unknown "+id+" on "+function.Name)
				continue
			}
			owners[id] = append(owners[id], function.File+":"+function.Name)
		}
	}
	for _, named := range types {
		for _, id := range named.IDs {
			if !productionPaths[named.File] {
				problems = append(problems, "ineligible owner "+named.File+":"+named.Name+" for "+id)
				continue
			}
			if !expected[id] {
				problems = append(problems, "unknown "+id+" on "+named.Name)
				continue
			}
			owners[id] = append(owners[id], named.File+":"+named.Name)
		}
	}
	for id := range expected {
		switch len(owners[id]) {
		case 0:
			// The repair has to be in the message: a bare "missing" sent
			// rung 144 back to re-verify markers that were already present.
			problems = append(problems, "missing "+id+
				" (place //codeflux:behavior-unit "+id+" in the doc comment of "+
				"exactly one production function or named-type declaration)")
		case 1:
		default:
			problems = append(problems, "duplicate "+id+" on "+strings.Join(owners[id], ","))
		}
	}
	sort.Strings(problems)
	if len(problems) > 0 {
		return "invalid-reviewed-behavior-unit-declaration-binding/v1", problems
	}
	return "reviewed-behavior-unit-production-declaration-binding/v1", nil
}

// recallKnownAtoms moved to agent_stage_recall.go (PIPE-050/PIPE-051): the
// recall stage is now bound rather than advisory, and it belongs beside the
// keys it matches on.

// assembleEvidence gathers everything the run can show for itself.
//
// The bundle is not a summary. It states what held, what did not, and — the
// part that makes it worth reading — what was never examined at all, because a
// reader deciding whether to trust this work needs the third list more than
// the first two.
func (execution *AgentExecution) assembleEvidence(
	ctx context.Context,
	taskID domain.TaskID,
	attempt uint64,
) (stageOutcome, bool) {
	// The attempt is passed in rather than assumed to be one (PIPE-003). A
	// bundle assembled from attempt one while the run wrote attempt two
	// describes the previous run and says nothing about this one.
	recorded, err := execution.repositories.ListPipelineStages(ctx, taskID, attempt)
	if err != nil {
		return broke("the run's own record could not be read: "+err.Error(), nil), false
	}
	counts := map[pipeline.State]int{}
	var failed, advisory, unexamined, unavailableHard []string
	for _, record := range recorded {
		counts[record.State]++
		switch record.State {
		case pipeline.StateFailed:
			if stageIsAdvisory(record.Stage) {
				advisory = append(advisory, record.Name)
				continue
			}
			failed = append(failed, record.Name)
		case pipeline.StateNotImplemented, pipeline.StateBlocked,
			pipeline.StateSkipped:
			unexamined = append(unexamined, record.Name)
			if hardGateUnavailable(record) {
				unavailableHard = append(unavailableHard, record.Name)
			}
		}
	}
	evidence := map[string]any{
		"stages_total":          len(recorded),
		"satisfied":             counts[pipeline.StateSatisfied],
		"failed":                failed,
		"advisory":              advisory,
		"not_examined":          unexamined,
		"hard_gate_unavailable": unavailableHard,
		"artifacts_stored":      countArtifacts(ctx, execution.repositories, taskID),
	}
	// PIPE-151bb. How much of the protected profile exists, as a number a
	// reader can compare across runs — rung 155's 24 missing protected
	// stages lived only in prose. Recorded for every run; the reader filters
	// by the task's risk, printed at the top of every report.
	evidence["protected_assurance"] = protectedAssuranceCoverage(recorded)
	contradictions := pipelineEvidenceContradictions(recorded)
	evidence["cross_stage_consistency"] = map[string]any{
		"checked": true, "contradictions": contradictions,
		// Scope, so an empty list cannot be read as a clean ledger: what was
		// compared is these stages on these counts, not every claim every
		// stage made (PIPE-163g).
		"compared_stages": pipelineEvidenceComparedStages(),
		"comparison_kind": "arithmetic reconciliation of decision-point and branching-function counts; semantic agreement between stages is not searched",
	}
	// The bundle is complete whether or not the news is good. Refusing to
	// assemble it on a failing run would remove the evidence exactly when
	// somebody most needs to read it.
	// The bundle is assembled before the delivery stages are recorded, so it
	// counts what came before it and says so. Both numbers are derived from
	// len(pipeline.Flow) rather than written out: claiming a total the flow no
	// longer has would be the bundle's first inaccuracy, in the one artifact
	// whose whole purpose is to be accurate (PIPE-007).
	evidence["stages_not_yet_recorded"] = len(pipeline.Flow) - len(recorded)
	if len(contradictions) > 0 {
		return broke(fmt.Sprintf(
			"the evidence bundle contains %d cross-stage contradiction(s): %s",
			len(contradictions), strings.Join(contradictions, "; ")), evidence), false
	}
	if len(unavailableHard) > 0 {
		return broke(fmt.Sprintf(
			"%d hard gate(s) were blocked or not implemented: %s",
			len(unavailableHard), strings.Join(unavailableHard, ", ")), evidence), false
	}
	return held(fmt.Sprintf(
		"of the %d stage(s) recorded before this one: %d satisfied, %d failed, "+
			"%d failed advisorily, %d never examined; the %d delivery stage(s) "+
			"after it are recorded separately",
		len(recorded), counts[pipeline.StateSatisfied], len(failed),
		len(advisory), len(unexamined), len(pipeline.Flow)-len(recorded)),
		evidence), len(failed) == 0 && len(unavailableHard) == 0
}

func hardGateUnavailable(record storage.PipelineStageRecord) bool {
	if stageIsAdvisory(record.Stage) {
		return false
	}
	// A person's decision (MaySatisfy false: specification-review,
	// human-acceptance, deliver) blocked means "awaiting a person", which is
	// the only state the run is ALLOWED to leave it in — counting that as a
	// gap would make every honest run's bundle fail over a stage nothing
	// autonomous may ever satisfy. The acceptance flow, not the bundle,
	// governs those.
	if check, found := pipeline.CheckFor(record.Stage); found && !check.MaySatisfy {
		return false
	}
	switch record.State {
	case pipeline.StateBlocked, pipeline.StateNotImplemented:
		return true
	case pipeline.StateSkipped:
		// PIPE-163l: one predicate for "an acceptable skip", shared with the
		// skip audit so the two adjudicators of a skipped row cannot drift.
		return !skipCarriesAcceptedAuthority(record)
	default:
		return false
	}
}

// mechanicallyEmptyPopulationSkip accepts a skip whose stage quantifies over
// a population the run itself established to be empty — zero molecules, zero
// declared resources, a zero-unit concurrency model — by parsing or scanning
// the produced tree, and whose evidence says so in a typed field rather than
// prose. This is narrower than "nothing to do": the stage must record what
// was scanned and what mechanism established the emptiness, so a reader can
// re-run the same scan and get the same empty set. A universally quantified
// gate over a mechanically empty population holds vacuously; recording that
// as a gap would make the bundle fail every run whose task simply has no
// member of that population, which is most small programs for most of the
// molecule, control, concurrency, and resource stages.
func mechanicallyEmptyPopulationSkip(record storage.PipelineStageRecord) bool {
	var evidence struct {
		Authority  string `json:"skip_authority"`
		Population string `json:"population"`
		Mechanism  string `json:"established_by"`
	}
	if json.Unmarshal([]byte(record.EvidenceJSON), &evidence) != nil {
		return false
	}
	return evidence.Authority == "mechanically-established-empty-population" &&
		strings.TrimSpace(evidence.Population) != "" &&
		strings.TrimSpace(evidence.Mechanism) != ""
}

// authorizedProfileSkip accepts only the exact, versioned applicability
// decision made before a run starts. A runtime "nothing to do" skip is not
// evidence that a hard gate was inapplicable and therefore fails closed.
func authorizedProfileSkip(record storage.PipelineStageRecord) bool {
	var evidence struct {
		Authority string `json:"skip_authority"`
		Profile   string `json:"profile"`
		Reason    string `json:"reason"`
		Version   string `json:"applicability_policy_version"`
	}
	if json.Unmarshal([]byte(record.EvidenceJSON), &evidence) != nil ||
		evidence.Authority != "declared-run-profile" {
		return false
	}
	profile, found := pipeline.ProfileFor(evidence.Profile)
	if !found {
		return false
	}
	reason, declined := profile.DeclinedReason(record.Stage)
	descriptor, described := pipeline.DescriptorFor(record.Stage)
	return declined && described && reason == evidence.Reason &&
		evidence.Version == descriptor.ApplicabilityPolicyVersion
}

// countArtifacts reports how much of the work survives the worktree.
func countArtifacts(
	ctx context.Context,
	repositories *storage.Repositories,
	taskID domain.TaskID,
) int {
	stored, err := repositories.ListTaskArtifacts(ctx, taskID)
	if err != nil {
		return 0
	}
	return len(stored)
}

// effectsOf names what a function does beyond returning a value.
//
// It returns producedFunction.Effects directly: the named, per-call list
// observedEffects resolves (PIPE-139), rather than the single placeholder
// string "reaches outside its arguments" this used to substitute for any
// impurity at all. Callers outside this ticket's scope
// (agent_stage_recall.go) keep the same []string shape and now see which
// specific import and name a function reached for.
func effectsOf(function producedFunction) []string {
	return function.Effects
}

// advisoryStages are the ones whose failure is worth saying and is not worth
// withholding the work for.
//
// The line is the completion floor: it builds, its tests pass, it does what was
// asked. A coverage percentage below a threshold and an atom without a registry
// row are both real and neither makes the program wrong. Rung 3 crossed the
// floor with twenty-nine stages satisfied and was held back by these three,
// which then left the task running because nothing downstream knew how to
// finish a run that had not passed everything.
//
// Deliberately a short, explicit list rather than a rule. "Anything after stage
// N" would sweep in whatever gets added next, and the decision that a gate is
// advisory is a judgement about that gate, made once, in writing.
var advisoryStages = map[pipeline.Number]bool{
	// A wall-clock measurement on a developer machine, where a background
	// build moves the number more than most changes do.
	pipeline.StageNonFunctional: true,
	// Registry metadata. Useful, and not a property of whether the program is
	// correct.
	pipeline.StageAtomDocumentation:    true,
	pipeline.StageAtomRegistration:     true,
	pipeline.StageMoleculeRegistration: true,
}

// essentialDeferredStages are the quality stages essential-only refinement
// defers (PIPE-149aa carried into certification, closing the gap rung 151
// pass 38 measured). Under CODEFLUX_REFINEMENT=essential the coding loop
// deliberately stops asking the model for contracts, per-atom tests, fuzz
// targets and their kin — so the certification stages that require exactly
// those artifacts fail or block BY CONSTRUCTION, and pass 38 ended paused
// with a program the harness itself verified byte-exact and adversarially
// robust. Every stage here still RUNS and its verdict is still RECORDED —
// demotion is to advisory, never to silence (the Cluster A rule) — and the
// correctness spine stays hard: assembly, program, integration-tests,
// end-to-end-tests, global-invariants, adversarial, repetition,
// platform-matrix, the evidence bundle itself, and the delivery stages. The
// strict path is untouched: an unconfigured run defers nothing.
var essentialDeferredStages = map[pipeline.Number]bool{
	pipeline.StageContracts:              true,
	pipeline.StageAtomCaseSynthesis:      true,
	pipeline.StageAtomExampleTests:       true,
	pipeline.StageAtomPropertyTests:      true,
	pipeline.StageAtoms:                  true,
	pipeline.StageAtomVerification:       true,
	pipeline.StageAtomFuzz:               true,
	pipeline.StageAtomMutation:           true,
	pipeline.StageAntiPatterns:           true,
	pipeline.StageAtomOptimization:       true,
	pipeline.StageAtomComplexity:         true,
	pipeline.StageCompositionObligations: true,
	pipeline.StageMoleculeTests:          true,
	pipeline.StageMolecules:              true,
	pipeline.StageMoleculeVerification:   true,
	pipeline.StageControlObligations:     true,
	pipeline.StageControlTests:           true,
	pipeline.StageControlFlow:            true,
	pipeline.StagePathCoverage:           true,
}

// stageIsAdvisory is the one severity decision every consumer reads: the
// always-advisory set, widened by the deferred quality set only while
// essential-only refinement is configured.
func stageIsAdvisory(stage pipeline.Number) bool {
	if advisoryStages[stage] {
		return true
	}
	return refinementEssentialOnly() && essentialDeferredStages[stage]
}

// severityOf names a stage's severity for the trace.
//
// Printed beside every decision, because a reader watching a run go past
// cannot otherwise tell a failure that will stop the work from one that will
// be carried as a note, and the two look identical in a log.
func severityOf(stage pipeline.Number) string {
	if stageIsAdvisory(stage) {
		return "advisory"
	}
	return "hard"
}
