package coordinator

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	agentloop "codeflux.dev/codeflux/internal/agent"
	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/planning"
	"codeflux.dev/codeflux/internal/providers"
	"codeflux.dev/codeflux/internal/storage"
)

type executionPhaseAnswer struct {
	Units                 []executionUnitAnswer   `json:"units"`
	ImplementationChoices []executionChoiceAnswer `json:"implementation_choices"`
}

type executionUnitAnswer struct {
	ID                string            `json:"id"`
	Path              string            `json:"path"`
	Role              planning.FileRole `json:"role"`
	ObligationIDs     []string          `json:"obligation_ids"`
	DependencyUnitIDs []string          `json:"dependency_unit_ids"`
	RequiredTests     []string          `json:"required_tests"`
	BehaviorUnitIDs   []string          `json:"behavior_unit_ids"`
}

type executionChoiceAnswer struct {
	UnresolvedID     string                        `json:"unresolved_id"`
	Decision         string                        `json:"decision"`
	ProductionUnitID string                        `json:"production_unit_id"`
	TestUnitID       string                        `json:"test_unit_id"`
	Provenance       planning.ClaimProvenanceClass `json:"claim_authority"`
	NumericContract  *planning.NumericContract     `json:"numeric_contract"`
}

func executionPhaseSchema() *providers.StructuredOutputRequirement {
	return &providers.StructuredOutputRequirement{
		Name:        "codeflux_execution_decomposition",
		Strict:      true,
		Description: "atomic file-level implementation and test dependency DAG",
		Schema: json.RawMessage(`{
  "type":"object",
  "properties":{
    "units":{"type":"array","minItems":2,"maxItems":64,"items":{"type":"object","properties":{"id":{"type":"string","pattern":"^unit-[a-z0-9-]+$","maxLength":100},"path":{"type":"string","minLength":1,"maxLength":240},"role":{"type":"string","enum":["production-source","test-source","configuration","migration","generated-source","documentation","fixture","manifest"]},"obligation_ids":{"type":"array","maxItems":128,"items":{"type":"string","minLength":1,"maxLength":160}},"dependency_unit_ids":{"type":"array","maxItems":32,"items":{"type":"string","pattern":"^unit-[a-z0-9-]+$","maxLength":100}},"required_tests":{"type":"array","maxItems":64,"items":{"type":"string","minLength":1,"maxLength":300}},"behavior_unit_ids":{"type":"array","maxItems":64,"items":{"type":"string","minLength":1,"maxLength":160}}},"required":["id","path","role","obligation_ids","dependency_unit_ids","required_tests","behavior_unit_ids"],"additionalProperties":false}},
    "implementation_choices":{"type":"array","maxItems":128,"items":{"type":"object","properties":{
      "unresolved_id":{"type":"string","minLength":1,"maxLength":160},
      "decision":{"type":"string","minLength":1,"maxLength":1000},
      "production_unit_id":{"type":"string","pattern":"^unit-[a-z0-9-]+$","maxLength":100},
      "test_unit_id":{"type":"string","pattern":"^unit-[a-z0-9-]+$","maxLength":100},
      "claim_authority":{"type":"string","const":"implementation-choice"},
      "numeric_contract":{"anyOf":[{"type":"object","properties":{"id":{"type":"string","pattern":"^[a-z0-9-]+$","maxLength":100},"domain":{"type":"string","const":"signed-integer"},"bits":{"type":"integer","enum":[8,16,32,64]},"overflow":{"type":"string","const":"reject"},"division_rounding":{"type":"string","const":"toward-zero"},"operators":{"type":"array","minItems":1,"maxItems":5,"items":{"type":"string","enum":["parse","+","-","*","/"]}}},"required":["id","domain","bits","overflow","division_rounding","operators"],"additionalProperties":false},{"type":"null"}]}
    },"required":["unresolved_id","decision","production_unit_id","test_unit_id","claim_authority","numeric_contract"],"additionalProperties":false}}
  },
  "required":["units","implementation_choices"],
  "additionalProperties":false
}`),
	}
}

func executionPhaseInstruction() string {
	return `Decompose the reviewed program into the smallest complete file-level implementation DAG. The LLM chooses the implementation shape; the host authenticates authority and validates it.

This repository's toolchain is Go: every production-source and test-source unit path MUST be a repository-relative .go file (for example main.go and main_test.go), never another language's source file. Module scaffolding (go.mod, go.sum) is host-owned; do not plan it as a unit. The requirement phrase "the module <path>" is satisfied by that host-owned scaffolding and creates no unit; the architecture obligation belongs to a production .go unit, never to module scaffolding.

Each unit is exactly one repository-relative slash-separated path. Order units topologically: every dependency_unit_id must name an earlier unit. Use production-source for ordinary implementation, test-source for executable tests, migration for startup schema migrations, configuration or manifest only when the task requires them. Do not collapse an explicitly multi-package program into main.go. Represent required packages, database schema/migrations, drivers, manifests, and tests as their own paths when the requirement calls for them.

Assign every supplied active obligation to exactly one non-test unit and no other production unit. Also partition every reviewed BehaviorUnitID exactly once across production units in behavior_unit_ids; test units carry none. This becomes the exact declaration-marker and contract binding used by source assurance and registry/reuse. Return an empty obligation_ids list for tests; the host attaches the complete verified obligation closure to each test unit without making it a second implementation owner. Every test unit must list concrete required_tests that observe behavior or structure; include package/import, database-schema, migration, parameterization, uniqueness, foreign-key, and integration checks when required. Do not invent obligation or behavior-unit IDs.

Return every supplied implementation choice exactly once. Set claim_authority to implementation-choice: this records the decision's semantic authority and does not upgrade it to a user requirement. Keep each decision orthogonal: integer-domain selects only signedness and width; overflow, division rounding, zero-divisor behavior, diagnostics, and process status each belong to their own leaves. Prefer conventional fail-closed CLI handling when authority leaves failure behavior open: no success stdout, a concise optional stderr diagnostic, nonzero status, and rejection of trailing data. For matching tasks, independently select position units, empty-pattern admission, duplicate identity, lexical comparator, finite resource bounds, and occurrence-order strategy; do not hide any of those in another choice. Choose the decision from the task and reviewed frontier, then name one production unit that implements it and one test unit that verifies it. Return numeric_contract only on the standalone integer-domain choice; every other numeric policy returns null and is linked by the host to that canonical contract. The host compiles one generated table/property suite from the contract rather than expanding its Cartesian boundary matrix into prompt prose. Do not return verification IDs, tools, routes, graph nodes, or host edges: the host binds those from sealed authority. Preserve all reviewed interfaces, semantics, architecture, behavior, verification, MUST, and committed GOOD.

Decisions and tests must stay inside the requirement's authority. Choose the narrowest decision retained evidence supports: bind output formatting to the retained acceptance expectation instead of decreeing general policy, and do not introduce capabilities or dependencies (for example arbitrary-precision arithmetic) that retained evidence does not require. Every required test must be executable as a black-box assertion naming concrete input (exact argv or stdin) and the exact expected stdout, stderr, and exit status; never emit structural inspect-the-source tests.

A choice that selects between OBSERVABLY DIFFERENT alternatives -- rounding direction, associativity, ordering, tie-breaks -- must carry a required test whose input DISTINGUISHES the alternatives: integer division rounding toward zero is pinned by a negative operand case (print -7 / 2 expecting -3), not by division-by-zero error paths; left-associativity is pinned by a same-precedence chain (10 - 4 - 3). An error-path test never pins a direction choice.

Decisions must be JOINTLY satisfiable at every degenerate boundary, not merely defensible one at a time. Before returning, take each boundary value the decisions admit (an admitted count of zero, an admitted empty collection or empty record, an admitted minimum or maximum) and confirm some concrete input realizes it under ALL the decisions together. A count decided as nonnegative while every member field is decided as 1..count and blank records are decided as rejected admits count=0 on paper while no zero-count input can exist -- that conjunction is a defect: either narrow the count to the range the other decisions can realize, or explicitly decide the degenerate form (an empty member record, an empty set) that makes the boundary real. Name the realizing input for the tightest boundary in that decision's required test.`
}

type executionRunOptions struct {
	Attempt            uint32
	RepairReviewID     string
	ReviewProjection   string
	RejectedProjection string
	Prework            []agentloop.RepositoryContextItem
	RepairBinding      *planningRepairDispatchBinding
}

func (execution *AgentExecution) runAdaptivePlanningExecutionPhaseWith(ctx context.Context, scope agentScope, graphID string, frontier planning.Graph, options executionRunOptions) (string, error) {
	if options.Attempt == 0 {
		options.Attempt = 1
	}
	if options.RepairReviewID == "" {
		phase, _, ok := frontier.NextRequiredWork()
		if !ok || phase != planning.PhaseExecution {
			return "", fmt.Errorf("expected execution work, got %q", phase)
		}
		// PIPE-174m. The plan compiler refuses outright while an accepted
		// interface surface carries a blocking-ambiguity or requires-user
		// entry, so the rejection is answer-independent: no execution reply
		// can compile, and retrying the execution phase against it is a
		// category error. Rung 6 paid three identical ~100s turns for one
		// (2026-08-27) and abandoned its cascade one step from the seal.
		// Refuse before dispatch, name the owning phase, and degrade the
		// same way an exhausted retry budget does.
		if surface, blocked, found := compileBlockingInterfaceUnresolved(frontier); found {
			return "", &adaptivePlanningRetryExhaustedError{report: fmt.Sprintf(
				"Adaptive planning execution was not dispatched: interface surface %q carries %s unresolved field %q, which no execution answer can compile away; the defect belongs to the interface phase, so no provider call was made.",
				surface.ID, blocked.Class, blocked.Field)}
		}
	}
	if execution.escalate == nil {
		return "", errors.New("no planning model is configured, so execution decomposition cannot run")
	}
	route, rank, err := adaptivePlanningRoute(execution.settings, scope.requirement,
		planningRungFloorForAttempt(execution.settings, frontier.Profile.RouteRiskFloor, options.Attempt))
	if err != nil {
		return "", err
	}
	route, rank = planningPhaseSynthesisRoute(execution.settings, route, rank, planning.PhaseExecution, options.Attempt)
	planner, err := execution.escalate(route.Rung)
	if err != nil {
		return "", err
	}
	projection, err := executionPlanningProjection(frontier)
	if err != nil {
		return "", err
	}
	contextItems := []agentloop.RepositoryContextItem{
		agentContextItem("planning/execution-contract", executionPhaseInstruction()),
		agentContextItem("planning/sealed-execution-input.json", string(projection)),
	}
	// PIPE-174n. Settled negative knowledge travels with the dispatch: a
	// finding a hostile review blocked and a repair removed is a ruling,
	// and a phase that never sees it can reintroduce exactly what the
	// reviewer rejected (rung 6 reasserted the r7 LF-terminator
	// generalization at execution and the final review blocked the sealed
	// plan for the same defect, 2026-08-27).
	rulings, err := execution.repositories.ListBlockedPlanningReviewReports(ctx, graphID)
	if err != nil {
		return "", err
	}
	if len(rulings) > 0 {
		contextItems = append(contextItems, agentContextItem("planning/retained-review-rulings",
			"Findings a hostile review already blocked and a repair already removed. They are settled rulings: do not reintroduce any claim, policy, decision, or test shape a ruling below rejected.\n- "+
				strings.Join(rulings, "\n- ")))
	}
	if options.ReviewProjection != "" {
		contextItems = append(contextItems, agentContextItem("planning/blocked-execution-review", "Repair the active hostile-review group by returning a complete execution DAG against the exact retained base. Preserve every unit, dependency, choice, test, and path outside active_group.scheduled_surfaces; the host will reject collateral changes.\n"+options.ReviewProjection))
	}
	if options.RejectedProjection != "" {
		contextItems = append(contextItems, agentContextItem("planning/rejected-execution-attempt", "The previous execution DAG was rejected and is negative evidence only. Correct the diagnosed ownership, path, dependency, choice, or test defect without copying rejected structure.\n"+options.RejectedProjection))
	}
	contextItems = append(contextItems, planningPromptPrework(options.Prework, options.RepairBinding != nil)...)
	structured := executionPhaseSchema()
	input := agentloop.ModelInput{TaskGoal: strings.TrimSpace(scope.requirement), RepositoryContext: contextItems, StructuredOutput: structured}
	preparer, ok := planner.(agentloop.ModelPromptPreparer)
	if !ok {
		return "", errors.New("adaptive execution planner cannot expose exact dispatch evidence")
	}
	prepared, err := preparer.PreparePrompt(input)
	if err != nil {
		return "", err
	}
	identity := planner.Identity()
	providerRung, err := planningProviderDispatch(route, identity)
	if err != nil {
		return "", err
	}
	provider := identity.Provider.Provider
	if provider == "" {
		provider = identity.Provider.Adapter
	}
	if provider == "" {
		return "", errors.New("adaptive execution planner omitted provider identity")
	}
	lineage := identity.Revision
	if lineage == "" {
		lineage = identity.Model
	}
	suffix := fmt.Sprintf("-a%d", options.Attempt)
	if options.RepairReviewID != "" {
		suffix = canonicalPlanningRepairDispatchSuffix(options.RepairReviewID, options.Attempt, options.RepairBinding)
	}
	turnID := graphID + "-execution-r" + fmt.Sprint(frontier.Revision) + suffix
	dispatchKey := "execution-at-frontier-" + fmt.Sprint(frontier.Revision) + suffix
	dispatchPredecessor := frontier.Revision
	if options.RepairBinding != nil {
		dispatchPredecessor = options.RepairBinding.FrontierRevision
	}
	repairEpochID, repairGroupID, repairAttemptID := canonicalPlanningRepairDispatchIDs(options.RepairBinding)
	if err := execution.repositories.RecordPlanningPhaseDispatch(ctx, storage.RecordPlanningPhaseDispatch{ID: turnID, GraphID: graphID, PredecessorRevision: dispatchPredecessor, Phase: planning.PhaseExecution, Subject: "atomic execution-unit DAG", DispatchKey: dispatchKey, RepairReviewID: options.RepairReviewID, RepairEpochID: repairEpochID, RepairGroupID: repairGroupID, RepairAttemptID: repairAttemptID, ModelIdentifier: providerRung.Model, ProducerProvider: provider, ProducerLineage: lineage, ProducerRank: rank, ModelEffort: providerRung.Effort, RouteBasisRedacted: route.Basis, ProviderPromptSHA256: textSHA(prepared.ProviderPromptRedacted), ProviderPromptRedacted: prepared.ProviderPromptRedacted, ReplayPromptSHA256: textSHA(prepared.ReplayPromptRedacted), ReplayPromptRedacted: prepared.ReplayPromptRedacted, SchemaSHA256: textSHA(prepared.SchemaRedactedJSON), SchemaRedactedJSON: prepared.SchemaRedactedJSON}); err != nil {
		return "", err
	}
	if err := execution.bindCanonicalPlanningRepairTurn(ctx, scope, options.RepairBinding, turnID); err != nil {
		return "", err
	}
	turn, err := planner.ObserveThink(ctx, input)
	if err != nil {
		classification := canonicalPlanningProviderFailureClass(err)
		if failErr := execution.failCanonicalPlanningRepairAttempt(ctx, scope, options.RepairBinding, classification, err); failErr != nil {
			return "", failErr
		}
		return "", err
	}
	if err := authenticatePlanningProviderTurn(turn, prepared, identity, providerRung); err != nil {
		return "", err
	}
	answer, decodeErr := decodeExecutionPhaseAnswer(turn.PromptEvidence.ReplyRedacted)
	var proposed planning.Graph
	var semanticErr error
	if decodeErr == nil {
		if options.RepairBinding != nil {
			if !executionUnitAggregateAuthorized(frontier, options.RepairBinding.AuthorizedArtifactIDs) {
				answer.Units = retainedExecutionUnits(frontier)
			}
			answer = preserveUnauthorizedExecutionChoiceDecisions(frontier, answer, options.RepairBinding.AuthorizedArtifactIDs)
		}
		proposed, semanticErr = applyModelExecutionPhase(frontier, answer, execution.settings.ModelLadder, options.RepairBinding != nil)
	}
	decodeAccepted := decodeErr == nil
	semanticAccepted := decodeAccepted && semanticErr == nil
	eventBody := turn.PromptEvidence.ProviderEventRedacted
	if eventBody == "" {
		return "", errors.New("response omitted provider events")
	}
	usage, _ := json.Marshal(turn.Usage)
	if err := execution.repositories.RecordPlanningPhaseResponse(ctx, storage.RecordPlanningPhaseResponse{ID: turnID, ReplySHA256: textSHA(turn.PromptEvidence.ReplyRedacted), ReplyRedacted: turn.PromptEvidence.ReplyRedacted, EventSHA256: textSHA(eventBody), EventRedacted: eventBody, UsageRedactedJSON: string(usage), DecodeAccepted: decodeAccepted, SemanticAccepted: semanticAccepted, ResponseProvenance: planningLiveResponseProvenance(turnID, graphID, turn)}); err != nil {
		return "", err
	}
	if !semanticAccepted {
		reason := "execution response rejected"
		if decodeErr != nil {
			reason += ": " + decodeErr.Error()
		} else {
			reason += ": " + semanticErr.Error()
		}
		if err := execution.repositories.RejectPlanningPhase(ctx, storage.RejectPlanningPhase{ID: turnID, ReasonRedacted: reason}); err != nil {
			return "", err
		}
		classification := domain.RepairFailureSemantic
		if decodeErr != nil {
			classification = domain.RepairFailureDecode
		}
		if err := execution.failCanonicalPlanningRepairAttempt(ctx, scope, options.RepairBinding, classification, errors.New(reason)); err != nil {
			return "", err
		}
		return "", &adaptivePlanningRetryError{report: fmt.Sprintf("Adaptive planning execution attempt %d was rejected and retained for a bounded retry: %s", options.Attempt, reason)}
	}
	compileOptions, err := execution.adaptivePlanningExecutionCompileOptions(frontier)
	if err != nil {
		return "", err
	}
	if options.RepairBinding != nil {
		return execution.finishCanonicalPlanningRepairTurn(ctx, scope, *options.RepairBinding, turnID, planning.PhaseExecution, prepared.SchemaRedactedJSON, textSHA(turn.PromptEvidence.ReplyRedacted), proposed)
	}
	if err := execution.repositories.AcceptPlanningPhase(ctx, turnID, frontier.Revision, proposed, &compileOptions); err != nil {
		return "", err
	}
	return fmt.Sprintf("model-authored execution plan revision %d with %d atomic unit(s) awaiting final hostile review", proposed.Revision, len(answer.Units)), nil
}

// compileBlockingInterfaceUnresolved reports the first unresolved entry on an
// accepted interface surface whose class the plan compiler refuses outright
// (blocking-ambiguity and requires-user; internal/planning/compiler.go). While
// one exists, execution compilation fails identically no matter what the
// provider answers.
func compileBlockingInterfaceUnresolved(frontier planning.Graph) (planning.InterfaceSurface, planning.InterfaceUnresolved, bool) {
	for _, node := range frontier.Nodes {
		if node.State != planning.NodeAccepted || node.Interface == nil {
			continue
		}
		for _, surface := range node.Interface.Surfaces {
			for _, unresolved := range surface.Unresolved {
				if unresolved.Class == planning.ResolutionBlockingAmbiguity || unresolved.Class == planning.ResolutionRequiresUser {
					return surface, unresolved, true
				}
			}
		}
	}
	return planning.InterfaceSurface{}, planning.InterfaceUnresolved{}, false
}

func executionChoiceAggregateAuthorized(frontier planning.Graph, artifactIDs []string) bool {
	authorized := map[string]bool{}
	for _, id := range artifactIDs {
		authorized[strings.TrimSpace(id)] = true
	}
	for _, node := range frontier.Nodes {
		if node.Phase == planning.PhaseExecution && node.Verification != nil &&
			strings.Contains(node.Verification.Strategy, "implementation-choice") && authorized[node.ID] {
			return true
		}
	}
	return false
}

func executionUnitAggregateAuthorized(frontier planning.Graph, artifactIDs []string) bool {
	authorized := map[string]bool{}
	for _, id := range artifactIDs {
		authorized[strings.TrimSpace(id)] = true
	}
	for _, node := range frontier.Nodes {
		if node.Phase == planning.PhaseExecution && node.Execution != nil && (authorized[node.ID] || authorized[node.Execution.ID]) {
			return true
		}
	}
	return false
}

func retainedExecutionUnits(frontier planning.Graph) []executionUnitAnswer {
	nodeToUnit := map[string]string{}
	for _, node := range frontier.Nodes {
		if node.Phase == planning.PhaseExecution && node.State == planning.NodeAccepted && node.Execution != nil {
			nodeToUnit[node.ID] = node.Execution.ID
		}
	}
	units := []executionUnitAnswer{}
	for _, node := range frontier.Nodes {
		if node.Phase != planning.PhaseExecution || node.State != planning.NodeAccepted || node.Execution == nil {
			continue
		}
		dependencies := make([]string, 0, len(node.Execution.DependencyNodeIDs))
		for _, nodeID := range node.Execution.DependencyNodeIDs {
			if unitID := nodeToUnit[nodeID]; unitID != "" {
				dependencies = append(dependencies, unitID)
			}
		}
		units = append(units, executionUnitAnswer{ID: node.Execution.ID, Path: node.Execution.Path, Role: node.Execution.Role,
			ObligationIDs: append([]string(nil), node.InputObligationIDs...), DependencyUnitIDs: dependencies,
			RequiredTests:   append([]string(nil), node.Execution.RequiredTests...),
			BehaviorUnitIDs: append([]string(nil), node.Execution.BehaviorUnitIDs...)})
	}
	slices.SortFunc(units, func(a, b executionUnitAnswer) int {
		var ao, bo uint32
		for _, node := range frontier.Nodes {
			if node.Execution != nil && node.Execution.ID == a.ID {
				ao = node.Execution.Order
			}
			if node.Execution != nil && node.Execution.ID == b.ID {
				bo = node.Execution.Order
			}
		}
		if ao < bo {
			return -1
		}
		if ao > bo {
			return 1
		}
		return strings.Compare(a.ID, b.ID)
	})
	return units
}

// executionRepairPromptCandidate projects only the complete model-authored
// execution answer. The retained planning.Graph is already authenticated by
// BaseCandidateHash and supplied separately to the deterministic merger; a
// second full graph in model context is redundant and pushed realistic Rung 50
// repair dispatches past the durable 256 KiB evidence bound.
func executionRepairPromptCandidate(frontier planning.Graph) (json.RawMessage, error) {
	answer := executionPhaseAnswer{Units: retainedExecutionUnits(frontier), ImplementationChoices: []executionChoiceAnswer{}}
	if len(answer.Units) < 2 {
		return nil, errors.New("execution repair prompt has no complete accepted unit DAG")
	}
	nodes := make(map[string]planning.Node, len(frontier.Nodes))
	unitByNode := make(map[string]string, len(frontier.Nodes))
	for _, node := range frontier.Nodes {
		nodes[node.ID] = node
		if node.State == planning.NodeAccepted && node.Phase == planning.PhaseExecution && node.Execution != nil {
			unitByNode[node.ID] = node.Execution.ID
		}
	}
	for _, resolution := range frontier.InterfaceResolutions {
		productionUnitID := unitByNode[resolution.ExecutionNodeID]
		testUnitID := ""
		testMethod := ""
		if verification := nodes[resolution.VerificationNodeID]; verification.Verification != nil {
			for _, assertion := range verification.Verification.ChoiceAssertions {
				if assertion.UnresolvedID == resolution.UnresolvedID {
					testMethod = assertion.TestMethod
					break
				}
			}
		}
		for _, node := range frontier.Nodes {
			if node.State != planning.NodeAccepted || node.Phase != planning.PhaseExecution || node.Execution == nil ||
				node.Execution.Role != planning.FileTestSource || !slices.Contains(node.Execution.VerificationNodeIDs, resolution.VerificationNodeID) ||
				(testMethod != "" && !slices.Contains(node.Execution.RequiredTests, testMethod)) {
				continue
			}
			if testUnitID != "" {
				return nil, fmt.Errorf("execution repair prompt choice %q has ambiguous test-unit bindings", resolution.UnresolvedID)
			}
			testUnitID = node.Execution.ID
		}
		if productionUnitID == "" || testUnitID == "" {
			return nil, fmt.Errorf("execution repair prompt choice %q has incomplete unit bindings", resolution.UnresolvedID)
		}
		answer.ImplementationChoices = append(answer.ImplementationChoices, executionChoiceAnswer{
			UnresolvedID: resolution.UnresolvedID, Decision: resolution.Decision,
			ProductionUnitID: productionUnitID, TestUnitID: testUnitID,
			Provenance: resolution.Provenance, NumericContract: resolution.NumericContract,
		})
	}
	slices.SortFunc(answer.ImplementationChoices, func(a, b executionChoiceAnswer) int {
		return strings.Compare(a.UnresolvedID, b.UnresolvedID)
	})
	return json.Marshal(answer)
}

func preserveUnauthorizedExecutionChoiceDecisions(frontier planning.Graph, answer executionPhaseAnswer, authorizedIDs []string) executionPhaseAnswer {
	authorized := make(map[string]bool, len(authorizedIDs))
	for _, id := range authorizedIDs {
		authorized[strings.TrimSpace(id)] = true
	}
	type retainedChoice struct {
		resolution planning.InterfaceChoiceResolution
		authorized bool
	}
	retained := make(map[string]retainedChoice, len(frontier.InterfaceResolutions))
	nodes := make(map[string]planning.Node, len(frontier.Nodes))
	for _, node := range frontier.Nodes {
		nodes[node.ID] = node
	}
	for _, resolution := range frontier.InterfaceResolutions {
		choiceAuthorized := authorized[resolution.ID] || authorized[resolution.UnresolvedID]
		if resolution.NumericContract != nil {
			choiceAuthorized = choiceAuthorized || authorized[resolution.NumericContract.ID]
		}
		if verification := nodes[resolution.VerificationNodeID]; verification.Verification != nil {
			for _, assertion := range verification.Verification.ChoiceAssertions {
				if assertion.UnresolvedID != resolution.UnresolvedID {
					continue
				}
				choiceAuthorized = choiceAuthorized || authorized[assertion.ID]
				if assertion.NumericContract != nil {
					choiceAuthorized = choiceAuthorized || authorized[assertion.NumericContract.ID]
				}
			}
		}
		retained[resolution.UnresolvedID] = retainedChoice{resolution: resolution, authorized: choiceAuthorized}
	}
	for index := range answer.ImplementationChoices {
		prior, ok := retained[answer.ImplementationChoices[index].UnresolvedID]
		if !ok || prior.authorized {
			continue
		}
		// The shared verification node and bound execution units are aggregate
		// containers, not write authority over every semantic decision they
		// contain. Preserve each un-routed field independently, including its
		// structured numeric contract, so one error-channel finding cannot rename
		// an unrelated numeric contract and trip the transaction scope gate.
		answer.ImplementationChoices[index].Decision = prior.resolution.Decision
		answer.ImplementationChoices[index].Provenance = prior.resolution.Provenance
		answer.ImplementationChoices[index].NumericContract = prior.resolution.NumericContract
	}
	return answer
}

func (execution *AgentExecution) adaptivePlanningExecutionCompileOptions(frontier planning.Graph) (planning.CompileOptions, error) {
	ranks := map[string]uint8{}
	for index, rung := range execution.settings.ModelLadder {
		ranks[rung] = uint8(index + 1)
	}
	floorIndex := int(frontier.Profile.RouteRiskFloor) - 1
	if floorIndex < 0 {
		floorIndex = 0
	}
	if floorIndex >= len(execution.settings.ModelLadder) {
		return planning.CompileOptions{}, errors.New("execution route floor exceeds ladder")
	}
	return planning.CompileOptions{RepositoryRevision: frontier.RepositoryRevision, AvailableTools: []string{"apply-patch"}, RouteRanks: ranks, RoutePolicyID: "adaptive-execution-v2", MinimumRouteFloor: execution.settings.ModelLadder[floorIndex]}, nil
}

func (execution *AgentExecution) recoverAdaptivePlanningExecutionResponse(ctx context.Context, frontier planning.Graph, turn storage.PlanningPhaseTurn) (string, error) {
	if err := authenticatePlanningTurnEvidence(turn); err != nil {
		return "", err
	}
	answer, err := decodeExecutionPhaseAnswer(turn.ReplyRedacted)
	if err != nil {
		return "", err
	}
	proposed, err := applyModelExecutionPhase(frontier, answer, execution.settings.ModelLadder, false)
	if err != nil {
		return "", err
	}
	options, err := execution.adaptivePlanningExecutionCompileOptions(frontier)
	if err != nil {
		return "", err
	}
	if err := execution.repositories.AcceptPlanningPhase(ctx, turn.ID, frontier.Revision, proposed, &options); err != nil {
		return "", err
	}
	return fmt.Sprintf("recovered model-authored execution plan revision %d with %d atomic unit(s) awaiting final hostile review", proposed.Revision, len(answer.Units)), nil
}

func decodeExecutionPhaseAnswer(raw string) (executionPhaseAnswer, error) {
	decoder := json.NewDecoder(strings.NewReader(raw))
	decoder.DisallowUnknownFields()
	var answer executionPhaseAnswer
	if err := decoder.Decode(&answer); err != nil {
		return answer, err
	}
	if len(answer.Units) < 2 || len(answer.Units) > 64 || len(answer.ImplementationChoices) > 128 {
		return answer, errors.New("execution decomposition exceeds its bounded shape")
	}
	// Module scaffolding is host-owned and the contract says so, but rung 100
	// r11's resume still planned unit-module-manifest and paid a compile
	// refusal for it. The host knows the exact corrected value -- the unit
	// simply does not exist -- so it is stripped, with references scrubbed,
	// rather than bought back one provider turn at a time.
	kept := answer.Units[:0]
	removed := map[string]bool{}
	strandedObligationIDs := []string{}
	for _, unit := range answer.Units {
		path := strings.ToLower(strings.TrimSpace(unit.Path))
		if path == "go.mod" || path == "go.sum" {
			// Stripping silently DESTROYED obligation assignments on rung 100
			// r13: the model owned architecture-obligation-program through a
			// go.mod unit, the strip deleted both, and the ownership
			// diagnostic reported the obligation unowned while the model's
			// reply plainly assigned it -- an unwinnable contradiction of the
			// host's own making. A bare scaffolding unit is still stripped;
			// one carrying obligations or behavior units is refused with the
			// move spelled out.
			if len(unit.BehaviorUnitIDs) > 0 {
				return answer, fmt.Errorf(
					"unit %q plans host-owned module scaffolding (%s) and carries behavior_unit_ids; go.mod and go.sum are host-owned -- bind behavior to a real production-source unit and omit the scaffolding unit entirely",
					unit.ID, unit.Path)
			}
			if len(unit.ObligationIDs) > 0 {
				// The refusal was tried and the model would not take it: two
				// resumes and forty minutes of "assign them to a real unit"
				// while codex kept reading "the module codeflux.test/workspace"
				// as a go.mod deliverable owning the architecture obligation.
				// The obligation is PRESERVED, not eaten (the r13 lesson):
				// it moves to the production-source unit carrying the most
				// behavior units, where downstream ownership, review, and
				// compile checks judge it like any other assignment.
				strandedObligationIDs = append(strandedObligationIDs, unit.ObligationIDs...)
			}
			removed[unit.ID] = true
			continue
		}
		kept = append(kept, unit)
	}
	if len(removed) > 0 {
		answer.Units = kept
		for index := range answer.Units {
			dependencies := answer.Units[index].DependencyUnitIDs[:0]
			for _, dependencyID := range answer.Units[index].DependencyUnitIDs {
				if !removed[dependencyID] {
					dependencies = append(dependencies, dependencyID)
				}
			}
			answer.Units[index].DependencyUnitIDs = dependencies
		}
		if len(answer.Units) < 2 {
			return answer, errors.New("execution decomposition exceeds its bounded shape")
		}
	}
	if len(strandedObligationIDs) > 0 {
		// A stranded scaffolding obligation (the semantics umbrella carried by
		// the stripped go.mod unit) binds the WHOLE program, so it attaches to
		// every production-source unit. Relocating it to a single unit left
		// "did unit X honor its semantics obligation" unanswerable for every
		// other unit — rung 100 r18's compiled plan wired the umbrella to
		// unit-lexer alone (adversarial critique #1, P2-8).
		attached := false
		for index := range answer.Units {
			if answer.Units[index].Role == planning.FileTestSource {
				continue
			}
			attached = true
			for _, obligationID := range strandedObligationIDs {
				if !slices.Contains(answer.Units[index].ObligationIDs, obligationID) {
					answer.Units[index].ObligationIDs = append(answer.Units[index].ObligationIDs, obligationID)
				}
			}
			slices.Sort(answer.Units[index].ObligationIDs)
		}
		if !attached {
			return answer, errors.New("stranded scaffolding obligations have no production-source unit to move to")
		}
	}
	return answer, nil
}

func executionPlanningProjection(graph planning.Graph) ([]byte, error) {
	frontier, err := planningReviewCandidateProjection(graph, planning.PhaseVerification)
	if err != nil {
		return nil, err
	}
	var document map[string]any
	if err := json.Unmarshal(frontier, &document); err != nil {
		return nil, err
	}
	active := make([]planning.Obligation, 0)
	for _, obligation := range graph.Obligations {
		if obligation.State == planning.ObligationActive {
			active = append(active, obligation)
		}
	}
	slices.SortFunc(active, func(a, b planning.Obligation) int { return strings.Compare(a.ID, b.ID) })
	choices := make([]planning.InterfaceUnresolved, 0)
	for _, node := range graph.Nodes {
		if node.State != planning.NodeAccepted || node.Interface == nil {
			continue
		}
		for _, surface := range node.Interface.Surfaces {
			for _, choice := range surface.Unresolved {
				if choice.Class == planning.ResolutionImplementationChoice {
					choices = append(choices, choice)
				}
			}
		}
	}
	slices.SortFunc(choices, func(a, b planning.InterfaceUnresolved) int { return strings.Compare(a.ID, b.ID) })
	document["active_obligations"] = active
	document["implementation_choices"] = choices
	return json.Marshal(document)
}

func applyModelExecutionPhase(frontier planning.Graph, answer executionPhaseAnswer, ladder []string, repair bool) (planning.Graph, error) {
	if len(ladder) == 0 {
		return planning.Graph{}, errors.New("execution route ladder is empty")
	}
	if !repair {
		phase, _, ok := frontier.NextRequiredWork()
		if !ok || phase != planning.PhaseExecution {
			return planning.Graph{}, fmt.Errorf("expected execution work, got %q", phase)
		}
	}
	result := frontier
	result.Nodes = append([]planning.Node(nil), frontier.Nodes...)
	result.Edges = append([]planning.Edge(nil), frontier.Edges...)
	result.Dispositions = append([]planning.Disposition(nil), frontier.Dispositions...)
	result.InterfaceResolutions = append([]planning.InterfaceChoiceResolution(nil), frontier.InterfaceResolutions...)
	if repair {
		// A repair delta is edited against the accepted decomposition, and
		// the model reliably omits the bookkeeping it is not changing: r13's
		// resume #6 burned its window on "owned=0 active=5" because every
		// repair answer left obligation_ids empty and this apply rebuilt from
		// the answer alone, losing the base's assignments. The semantics
		// repair contract already promises omission-is-preservation; the
		// execution repair inherits by the same doctrine -- a unit matching
		// an accepted base unit by ID or path keeps the base's obligations
		// and behavior bindings when the repair leaves them empty. A repair
		// that explicitly reassigns still wins.
		baseObligations := map[string][]string{}
		baseBehavior := map[string][]string{}
		for _, node := range result.Nodes {
			if node.Phase != planning.PhaseExecution || node.State != planning.NodeAccepted || node.Execution == nil {
				continue
			}
			for _, key := range []string{node.Execution.ID, strings.ToLower(node.Execution.Path)} {
				baseObligations[key] = append([]string(nil), node.Execution.VerifiedObligationIDs...)
				baseBehavior[key] = append([]string(nil), node.Execution.BehaviorUnitIDs...)
			}
		}
		for index := range answer.Units {
			unit := &answer.Units[index]
			for _, key := range []string{unit.ID, strings.ToLower(strings.TrimSpace(unit.Path))} {
				if len(unit.ObligationIDs) == 0 && len(baseObligations[key]) > 0 {
					unit.ObligationIDs = append([]string(nil), baseObligations[key]...)
				}
				if len(unit.BehaviorUnitIDs) == 0 && len(baseBehavior[key]) > 0 {
					unit.BehaviorUnitIDs = append([]string(nil), baseBehavior[key]...)
				}
			}
		}
		for index := range result.Nodes {
			if result.Nodes[index].Phase == planning.PhaseExecution && result.Nodes[index].State == planning.NodeAccepted {
				result.Nodes[index].State = planning.NodeInvalidated
			}
		}
		result.InterfaceResolutions = nil
	}
	result.Revision++
	answer.Units = injectHostConformanceRequiredTests(frontier, answer.Units)

	floorIndex := int(frontier.Profile.RouteRiskFloor) - 1
	if floorIndex < 0 {
		floorIndex = 0
	}
	if floorIndex >= len(ladder) {
		return planning.Graph{}, errors.New("execution route floor exceeds ladder")
	}

	active := map[string]planning.Obligation{}
	oracles := map[string]planning.Node{}
	for _, node := range result.Nodes {
		if node.State == planning.NodeAccepted && node.Kind == planning.NodeVerification && node.Verification != nil && node.Verification.OracleClass != planning.OracleImplementationCandidate {
			oracles[node.ID] = node
		}
	}
	for _, obligation := range result.Obligations {
		if obligation.State == planning.ObligationActive {
			if _, ok := oracles[obligation.OracleProvenanceID]; !ok {
				return planning.Graph{}, fmt.Errorf("active obligation %q lacks a sealed execution oracle", obligation.ID)
			}
			active[obligation.ID] = obligation
		}
	}
	if len(active) == 0 {
		return planning.Graph{}, errors.New("execution decomposition has no active obligations")
	}
	behaviorUniverse := map[string]bool{}
	for _, node := range result.Nodes {
		if node.State == planning.NodeAccepted && node.Behavior != nil {
			for _, behaviorUnit := range node.Behavior.Units {
				behaviorUniverse[behaviorUnit.ID] = true
			}
		}
	}

	unitByID := map[string]executionUnitAnswer{}
	takenExecutionNodeIDs := planningNodeIDsTaken(result.Nodes)
	nodeIDByUnit := map[string]string{}
	pathSeen := map[string]bool{}
	owned := map[string]bool{}
	ownedBehavior := map[string]bool{}
	productionUnitIDs := []string{}
	hasProduction, hasTest := false, false
	for index, unit := range answer.Units {
		unit.ID, unit.Path = strings.TrimSpace(unit.ID), strings.TrimSpace(unit.Path)
		if unit.ID == "" || unit.Path == "" || pathSeen[strings.ToLower(unit.Path)] {
			return planning.Graph{}, fmt.Errorf("execution unit %q has an empty or duplicate path", unit.ID)
		}
		if _, duplicate := unitByID[unit.ID]; duplicate {
			return planning.Graph{}, fmt.Errorf("execution unit %q is duplicated", unit.ID)
		}
		for _, dependencyID := range unit.DependencyUnitIDs {
			if _, ready := unitByID[dependencyID]; !ready {
				return planning.Graph{}, fmt.Errorf("execution unit %q has unready dependency %q", unit.ID, dependencyID)
			}
		}
		if unit.Role == planning.FileTestSource {
			hasTest = true
			unit.ObligationIDs = nil
			unit.BehaviorUnitIDs = nil
			if len(unit.RequiredTests) == 0 {
				// PIPE-151bv: the required tests are host-derivable from the
				// frontier's acceptance vectors — the deterministic execution
				// path computes them with executionRequiredTests. Run 9 of
				// the rung-157 loop was rejected identically three times for
				// omitting them and the breaker abandoned the cascade over a
				// list the host held. Definitional content is filled, not
				// demanded.
				unit.RequiredTests = executionRequiredTests(frontier)
			}
			if len(unit.RequiredTests) == 0 {
				return planning.Graph{}, fmt.Errorf(
					"test unit %q lists no required_tests and none are derivable from the frontier; "+
						"name the test(s) it must contain, or give this unit a production role instead",
					unit.ID)
			}
		} else {
			hasProduction = true
			productionUnitIDs = append(productionUnitIDs, unit.ID)
		}
		for _, behaviorID := range unit.BehaviorUnitIDs {
			if !behaviorUniverse[behaviorID] || ownedBehavior[behaviorID] {
				return planning.Graph{}, fmt.Errorf("execution unit %q names unavailable or duplicate behavior unit %q", unit.ID, behaviorID)
			}
			ownedBehavior[behaviorID] = true
		}
		for _, obligationID := range unit.ObligationIDs {
			if _, ok := active[obligationID]; !ok || owned[obligationID] {
				return planning.Graph{}, fmt.Errorf("execution unit %q names unavailable or duplicate obligation %q", unit.ID, obligationID)
			}
			owned[obligationID] = true
		}
		pathSeen[strings.ToLower(unit.Path)] = true
		unitByID[unit.ID] = unit
		nodeIDByUnit[unit.ID] = collisionFreeNodeID(takenExecutionNodeIDs, fmt.Sprintf("execution-%s-r%d", strings.TrimPrefix(unit.ID, "unit-"), result.Revision))
		answer.Units[index] = unit
	}
	if len(productionUnitIDs) == 1 && len(ownedBehavior) == 0 {
		ids := sortedBoolKeys(behaviorUniverse)
		for index := range answer.Units {
			if answer.Units[index].ID == productionUnitIDs[0] {
				answer.Units[index].BehaviorUnitIDs = append([]string(nil), ids...)
				unitByID[productionUnitIDs[0]] = answer.Units[index]
				break
			}
		}
		for _, id := range ids {
			ownedBehavior[id] = true
		}
	}
	if hasProduction && len(owned) != len(active) {
		// COORDINATOR OBLIGATIONS GET COORDINATOR COMPLETION. The r13 resumes
		// played whack-a-mole: relocate the architecture carry obligation and
		// the model drops the behavior one instead. These "carried to
		// execution" markers are coordinator-authored bookkeeping with one
		// natural realization -- the production unit implementing the
		// partition -- so when the ONLY unowned obligations carry coordinator
		// authority, the coordinator places them itself, on the
		// production-source unit with the most behavior units, and the model
		// keeps full authority over every user and model obligation.
		unownedCoordinator := []string{}
		blocked := false
		for id, obligation := range active {
			if owned[id] {
				continue
			}
			if obligation.Authority != planning.AuthorityCoordinator {
				blocked = true
				break
			}
			unownedCoordinator = append(unownedCoordinator, id)
		}
		if !blocked && len(unownedCoordinator) > 0 {
			target := -1
			for index, unit := range answer.Units {
				if unit.Role != planning.FileTestSource &&
					(target < 0 || len(unit.BehaviorUnitIDs) > len(answer.Units[target].BehaviorUnitIDs) ||
						(len(unit.BehaviorUnitIDs) == len(answer.Units[target].BehaviorUnitIDs) && unit.ID < answer.Units[target].ID)) {
					target = index
				}
			}
			if target >= 0 {
				slices.Sort(unownedCoordinator)
				for _, obligationID := range unownedCoordinator {
					if !slices.Contains(answer.Units[target].ObligationIDs, obligationID) {
						answer.Units[target].ObligationIDs = append(answer.Units[target].ObligationIDs, obligationID)
					}
					owned[obligationID] = true
				}
				slices.Sort(answer.Units[target].ObligationIDs)
				unitByID[answer.Units[target].ID] = answer.Units[target]
			}
		}
	}
	if !hasProduction || !hasTest || len(owned) != len(active) {
		// The counts alone are a dare, not a diagnosis (rung 100 r11 resume:
		// three identical owned=4 active=5 rejections, cascade abandoned).
		// Name exactly what is missing or invented so the retry is a
		// transcription.
		missing, invented := []string{}, []string{}
		for id := range active {
			if !owned[id] {
				missing = append(missing, fmt.Sprintf("%q", id))
			}
		}
		for id := range owned {
			if _, ok := active[id]; !ok {
				invented = append(invented, fmt.Sprintf("%q", id))
			}
		}
		slices.Sort(missing)
		slices.Sort(invented)
		if len(missing) == 0 {
			missing = append(missing, "none")
		}
		if len(invented) == 0 {
			invented = append(invented, "none")
		}
		return planning.Graph{}, fmt.Errorf(
			"execution decomposition does not exactly own all active obligations: owned=%d active=%d; unowned active obligation(s): %s; owned but not active: %s; every unowned obligation must appear in exactly one non-test unit's obligation_ids",
			len(owned), len(active), strings.Join(missing, ", "), strings.Join(invented, ", "))
	}
	// EVERY PRODUCTION EXECUTION UNIT TRACES TO REVIEWED BEHAVIOR. Rung
	// 100's first compiled plan carried seven production modules of which
	// six bound zero behavior units -- execution invented a decomposition
	// the reviewed behavior IR never represented, and six modules had no
	// identity chain (operator review, 2026-08-29). The invariant is
	// enforced where it is satisfiable: on fresh decompositions whose
	// reviewed behavior IR carries several units (the architecture
	// over-compression gate upstream guarantees that for multi-surface
	// interfaces), every production-source unit must realize at least one.
	// Migrations, configurations and manifests carry none by nature, and a
	// retained single-atom graph under repair is history, not a new
	// promotion.
	if !repair && len(behaviorUniverse) >= 2 {
		unbound := []string{}
		for _, unitID := range productionUnitIDs {
			unit := unitByID[unitID]
			if unit.Role == planning.FileProductionSource && len(unit.BehaviorUnitIDs) == 0 {
				unbound = append(unbound, fmt.Sprintf("%q", unitID))
			}
		}
		if len(unbound) > 0 && len(productionUnitIDs) > 1 {
			slices.Sort(unbound)
			return planning.Graph{}, fmt.Errorf(
				"production unit(s) %s bind no reviewed behavior unit; every production-source execution unit must trace to at least one behavior_unit_id from the reviewed partition",
				strings.Join(unbound, ", "))
		}
	}
	if len(ownedBehavior) != len(behaviorUniverse) {
		return planning.Graph{}, fmt.Errorf("execution decomposition does not exactly bind behavior units to source: bound=%d behavior=%d", len(ownedBehavior), len(behaviorUniverse))
	}

	choiceByID := map[string]planning.InterfaceUnresolved{}
	numericChoiceByID := map[string]bool{}
	for _, node := range result.Nodes {
		if node.State != planning.NodeAccepted || node.Interface == nil {
			continue
		}
		for _, surface := range node.Interface.Surfaces {
			hasIntegerInterface := slices.ContainsFunc(surface.Inputs, func(input planning.InterfaceInput) bool { return input.Domain == planning.DomainInteger }) ||
				slices.ContainsFunc(surface.Outputs, func(output planning.InterfaceOutput) bool { return output.Domain == planning.DomainInteger })
			for _, choice := range surface.Unresolved {
				if choice.Class == planning.ResolutionImplementationChoice {
					choiceByID[choice.ID] = choice
					numericChoiceByID[choice.ID] = choice.PolicyKind == "integer-domain" && hasIntegerInterface
				}
			}
		}
	}
	// PIPE-149n. An implementation choice that cannot be admitted is DROPPED,
	// and partial coverage of the choice set is accepted.
	//
	// These two refusals used to throw away a whole execution decomposition --
	// every unit, path, obligation binding and dependency edge in it. Rung
	// 151's 2026-08-22 pass 7 is the measurement: it cleared all six cascade
	// phases with zero rejections and promoted a repair epoch, then lost its
	// execution repair to "execution decomposition covers 4 of 50
	// implementation choices" and to two `invalid production/test ownership`
	// refusals.
	//
	// Fifty is the point. The choice set is derived from the interface phase's
	// `unresolved` list, so its size is whatever the model happened to
	// enumerate, and demanding that ONE response resolve every one of them --
	// each with a valid production/test unit pair -- is a combinatorial
	// requirement that grows with how thorough the interface phase was. A
	// thorough interface phase should not make the execution phase
	// unsatisfiable.
	//
	// An unresolved implementation choice is, by its own definition, a decision
	// an implementation may make freely without changing requested or accepted
	// behavior; `class` is exactly `implementation-choice`. Leaving one
	// unanswered leaves it where it already was. What is NOT weakened: a choice
	// that IS answered still binds a real production unit and a real test unit
	// with the right roles, and an answer that cannot satisfy that is dropped
	// rather than admitted.
	choiceAnswers := map[string]executionChoiceAnswer{}
	droppedChoices := []string{}
	for _, choice := range answer.ImplementationChoices {
		if _, ok := choiceByID[choice.UnresolvedID]; !ok || choiceAnswers[choice.UnresolvedID].UnresolvedID != "" || strings.TrimSpace(choice.Decision) == "" || choice.Provenance != planning.ClaimImplementationChoice {
			droppedChoices = append(droppedChoices, choice.UnresolvedID+" (unknown, duplicate, or empty)")
			continue
		}
		if err := validateChoiceDecisionOrthogonality(choiceByID[choice.UnresolvedID], choice.Decision); err != nil {
			droppedChoices = append(droppedChoices, choice.UnresolvedID+" ("+err.Error()+")")
			continue
		}
		production, productionOK := unitByID[choice.ProductionUnitID]
		test, testOK := unitByID[choice.TestUnitID]
		if !productionOK || production.Role == planning.FileTestSource || !testOK || test.Role != planning.FileTestSource {
			droppedChoices = append(droppedChoices, choice.UnresolvedID+" (invalid production/test ownership)")
			continue
		}
		if numericChoiceByID[choice.UnresolvedID] && choice.NumericContract == nil {
			// The standalone integer-domain leaf owns the domain selection. The
			// host compiles its structured contract instead of asking overflow,
			// malformed-input, and division leaves to restate the same domain.
			choice.NumericContract = &planning.NumericContract{ID: "numeric-domain-signed-int64",
				Domain: planning.NumericSignedInteger, Bits: 64, Overflow: planning.NumericOverflowReject,
				DivisionRounding: planning.NumericDivisionTowardZero, Operators: []string{"parse", "+", "-", "*", "/"}}
		}
		if choice.NumericContract != nil {
			if contractErr := planning.ValidateNumericContract(*choice.NumericContract); contractErr != nil {
				droppedChoices = append(droppedChoices, choice.UnresolvedID+" (invalid numeric contract: "+contractErr.Error()+")")
				continue
			}
		}
		choiceAnswers[choice.UnresolvedID] = choice
	}
	// PIPE-151bu: PRESERVED RESOLUTIONS ARE THE HOST'S TO CARRY. The
	// transition rule forbids dropping a previously resolved choice, and the
	// repair path wipes InterfaceResolutions and rebuilds them from the
	// model's answer alone — so a repair that answered a SUBSET was rejected
	// once per omitted choice. Run 8 of the rung-157 loop paid seven
	// provider turns re-listing, one at a time, decisions the graph already
	// held. Every prior resolution the model did not re-answer is carried
	// forward with its recorded decision, bound to the model's first
	// production/test unit pair.
	if len(frontier.InterfaceResolutions) > 0 {
		var carryProduction, carryTest string
		unitIDs := make([]string, 0, len(unitByID))
		for id := range unitByID {
			unitIDs = append(unitIDs, id)
		}
		slices.Sort(unitIDs)
		for _, id := range unitIDs {
			if carryProduction == "" && unitByID[id].Role != planning.FileTestSource {
				carryProduction = id
			}
			if carryTest == "" && unitByID[id].Role == planning.FileTestSource {
				carryTest = id
			}
		}
		if carryProduction != "" && carryTest != "" {
			for _, prior := range frontier.InterfaceResolutions {
				if choiceAnswers[prior.UnresolvedID].UnresolvedID != "" ||
					strings.TrimSpace(prior.Decision) == "" {
					continue
				}
				if _, known := choiceByID[prior.UnresolvedID]; !known {
					continue
				}
				choiceAnswers[prior.UnresolvedID] = executionChoiceAnswer{
					UnresolvedID:     prior.UnresolvedID,
					Decision:         prior.Decision,
					ProductionUnitID: carryProduction,
					TestUnitID:       carryTest,
					Provenance:       prior.Provenance,
					NumericContract:  prior.NumericContract,
				}
			}
		}
	}
	// Every remaining implementation choice has a deterministic host default.
	// Leaving one unresolved until final hostile review made r13 pay a complete
	// proposal/review/repair cycle for a structural fact already present in the
	// interface frontier. Fill only absent choices; model-authored admissible
	// decisions remain untouched.
	carryProduction, carryTest := "", ""
	unitIDs := make([]string, 0, len(unitByID))
	for id := range unitByID {
		unitIDs = append(unitIDs, id)
	}
	slices.Sort(unitIDs)
	for _, id := range unitIDs {
		if carryProduction == "" && unitByID[id].Role != planning.FileTestSource {
			carryProduction = id
		}
		if carryTest == "" && unitByID[id].Role == planning.FileTestSource {
			carryTest = id
		}
	}
	for id, choice := range choiceByID {
		if choiceAnswers[id].UnresolvedID != "" {
			continue
		}
		decision := implementationChoiceDecision(result, choice)
		if err := validateChoiceDecisionOrthogonality(choice, decision); err != nil {
			return planning.Graph{}, fmt.Errorf("host decision for %q is not orthogonal: %w", id, err)
		}
		selected := executionChoiceAnswer{UnresolvedID: id, Decision: decision,
			ProductionUnitID: carryProduction, TestUnitID: carryTest, Provenance: planning.ClaimImplementationChoice}
		if numericChoiceByID[id] {
			selected.NumericContract = &planning.NumericContract{ID: "numeric-domain-signed-int64",
				Domain: planning.NumericSignedInteger, Bits: 64, Overflow: planning.NumericOverflowReject,
				DivisionRounding: planning.NumericDivisionTowardZero, Operators: []string{"parse", "+", "-", "*", "/"}}
		}
		choiceAnswers[id] = selected
	}
	if err := canonicalizeExecutionChoiceContracts(choiceAnswers, numericChoiceByID, answer.Units, unitByID); err != nil {
		return planning.Graph{}, err
	}
	canonicalNumericID := ""
	for _, selected := range choiceAnswers {
		if selected.NumericContract != nil {
			canonicalNumericID = selected.NumericContract.ID
			break
		}
	}
	numericPolicy := func(kind string) bool {
		return slices.Contains([]string{"integer-domain", "arithmetic-overflow", "division-rounding", "division-by-zero"}, kind)
	}
	choiceTestMethods := map[string]string{}
	for id, selected := range choiceAnswers {
		choice := choiceByID[id]
		method := implementationChoiceTestMethod(choice, selected.Decision)
		choiceTestMethods[id] = method
		for index := range answer.Units {
			if answer.Units[index].ID != selected.TestUnitID {
				continue
			}
			answer.Units[index].RequiredTests = append(answer.Units[index].RequiredTests, method)
			slices.Sort(answer.Units[index].RequiredTests)
			answer.Units[index].RequiredTests = slices.Compact(answer.Units[index].RequiredTests)
			unitByID[selected.TestUnitID] = answer.Units[index]
			break
		}
	}
	slices.Sort(droppedChoices)

	choiceVerificationID := ""
	// PIPE-149n: only ANSWERED choices become assertions. An assertion with an
	// empty Decision is refused by validVerificationSpecification, so emitting
	// one for an unanswered choice would move the refusal rather than remove
	// it; and a node with no assertions at all is equally invalid, so the node
	// appears only when at least one choice was answered.
	if len(choiceAnswers) != 0 {
		choiceVerificationID = collisionFreeNodeID(takenExecutionNodeIDs, fmt.Sprintf("verification-interface-choices-r%d", result.Revision))
		assertions := make([]planning.VerificationChoiceAssertion, 0, len(choiceAnswers))
		ids := make([]string, 0, len(choiceAnswers))
		for id := range choiceAnswers {
			ids = append(ids, id)
		}
		slices.Sort(ids)
		for _, id := range ids {
			choice, selected := choiceByID[id], choiceAnswers[id]
			units, relations, sources := implementationChoiceOwnership(result, choice)
			numericContractID := ""
			if numericPolicy(choice.PolicyKind) {
				numericContractID = canonicalNumericID
			}
			assertions = append(assertions, planning.VerificationChoiceAssertion{ID: "assertion-" + id, UnresolvedID: id, PolicyKind: choice.PolicyKind, ScopeID: choice.ScopeID, Decision: strings.TrimSpace(selected.Decision), Constraint: choice.Constraint, Provenance: selected.Provenance, NumericContract: selected.NumericContract, NumericContractID: numericContractID, BehaviorUnitIDs: units, SemanticRelationIDs: relations, SourceIDs: sources, TestObligationID: "test-obligation-" + id, TestMethod: choiceTestMethods[id]})
		}
		behaviorUnits, semanticRelations, semanticSources := choiceAssertionScope(assertions)
		result.Nodes = append(result.Nodes, planning.Node{ID: choiceVerificationID, Kind: planning.NodeVerification, Phase: planning.PhaseExecution, State: planning.NodeAccepted, Authority: planning.AuthorityCoordinator, Claim: planning.ClaimVerification, Subject: executionChoiceSubject(len(choiceAnswers), len(choiceByID), droppedChoices), RepositoryRevision: frontier.RepositoryRevision, Verification: &planning.VerificationSpecification{SchemaVersion: 5, OracleClass: planning.OracleImplementationCandidate, EvidenceID: fmt.Sprintf("execution-choice-proposal-r%d", result.Revision), Positive: true, Strategy: "implementation-choice-review-candidate", BehaviorUnitIDs: behaviorUnits, SemanticRelationIDs: semanticRelations, SourceIDs: semanticSources, ChoiceAssertions: assertions}})
	}

	allOracleIDs := make([]string, 0, len(oracles))
	for id := range oracles {
		allOracleIDs = append(allOracleIDs, id)
	}
	slices.Sort(allOracleIDs)
	for index, unit := range answer.Units {
		nodeID := nodeIDByUnit[unit.ID]
		verificationSet := map[string]bool{}
		for _, obligationID := range unit.ObligationIDs {
			verificationSet[active[obligationID].OracleProvenanceID] = true
		}
		if unit.Role == planning.FileTestSource {
			for _, oracleID := range allOracleIDs {
				verificationSet[oracleID] = true
			}
		}
		if len(unit.ObligationIDs) == 0 {
			for _, oracleID := range allOracleIDs {
				verificationSet[oracleID] = true
			}
		}
		for _, choice := range choiceAnswers {
			if choice.ProductionUnitID == unit.ID || choice.TestUnitID == unit.ID {
				verificationSet[choiceVerificationID] = true
			}
		}
		verificationIDs := make([]string, 0, len(verificationSet))
		for id := range verificationSet {
			verificationIDs = append(verificationIDs, id)
		}
		slices.Sort(verificationIDs)
		dependencies := make([]string, 0, len(unit.DependencyUnitIDs))
		for _, dependencyID := range unit.DependencyUnitIDs {
			dependencies = append(dependencies, nodeIDByUnit[dependencyID])
		}
		verifiedObligations := []string{}
		if unit.Role == planning.FileTestSource {
			for id := range active {
				verifiedObligations = append(verifiedObligations, id)
			}
			slices.Sort(verifiedObligations)
		}
		node := planning.Node{ID: nodeID, Kind: planning.NodeExecution, Phase: planning.PhaseExecution, State: planning.NodeAccepted, Authority: planning.AuthorityModel, Claim: planning.ClaimExecution, Subject: "implement reviewed unit " + unit.Path, RepositoryRevision: frontier.RepositoryRevision, InputObligationIDs: append([]string(nil), unit.ObligationIDs...), Execution: &planning.ExecutionSpecification{ID: unit.ID, Order: uint32(index + 1), Path: unit.Path, Role: unit.Role, VerificationNodeIDs: verificationIDs, DependencyNodeIDs: dependencies, Tools: []string{"apply-patch"}, RouteFloor: ladder[floorIndex], RequiredTests: append([]string(nil), unit.RequiredTests...), VerifiedObligationIDs: verifiedObligations, BehaviorUnitIDs: append([]string(nil), unit.BehaviorUnitIDs...)}}
		result.Nodes = append(result.Nodes, node)
		grounded := false
		groundedSources := map[string]bool{}
		for _, obligationID := range unit.ObligationIDs {
			obligation := active[obligationID]
			groundingSource, groundingErr := executionGroundingSource(result, obligation.SourceNodeID)
			if groundingErr != nil {
				return planning.Graph{}, fmt.Errorf("execution unit %q cannot ground obligation %q: %w", unit.ID, obligationID, groundingErr)
			}
			if !groundedSources[groundingSource] {
				result.Edges = append(result.Edges, planning.Edge{From: groundingSource, To: nodeID, Kind: planning.EdgeGroundedIn})
				groundedSources[groundingSource] = true
			}
			result.Dispositions = append(result.Dispositions, planning.DerivedDisposition(nodeID, obligationID,
				planning.DispositionPreserved, []string{obligationID}, "model execution unit bound to sealed obligation",
				[]string{nodeID, obligationID}, "bind-reviewed-execution-unit-v1"))
			grounded = true
		}
		if !grounded {
			result.Edges = append(result.Edges, planning.Edge{From: allOracleIDs[0], To: nodeID, Kind: planning.EdgeGroundedIn})
		}
		for _, verificationID := range verificationIDs {
			result.Edges = append(result.Edges, planning.Edge{From: verificationID, To: nodeID, Kind: planning.EdgeCompiledTo})
		}
	}
	for id, choice := range choiceAnswers {
		numericContractID := ""
		if numericPolicy(choiceByID[id].PolicyKind) {
			numericContractID = canonicalNumericID
		}
		result.InterfaceResolutions = append(result.InterfaceResolutions, planning.InterfaceChoiceResolution{ID: "resolution-" + id, UnresolvedID: id, ExecutionNodeID: nodeIDByUnit[choice.ProductionUnitID], VerificationNodeID: choiceVerificationID, Decision: strings.TrimSpace(choice.Decision), Provenance: choice.Provenance, NumericContract: choice.NumericContract, NumericContractID: numericContractID, ExpectedPriorSHA256: interfaceChoiceExpectedPriorSHA256(frontier, id)})
	}
	slices.SortFunc(result.InterfaceResolutions, func(a, b planning.InterfaceChoiceResolution) int { return strings.Compare(a.ID, b.ID) })
	if err := planning.ValidateTransition(frontier, result, planning.PhaseExecution); err != nil {
		return planning.Graph{}, err
	}
	ranks := make(map[string]uint8, len(ladder))
	for index, rung := range ladder {
		ranks[rung] = uint8(index + 1)
	}
	if _, err := planning.Compile(result, planning.CompileOptions{RepositoryRevision: frontier.RepositoryRevision, AvailableTools: []string{"apply-patch"}, RouteRanks: ranks, RoutePolicyID: "model-execution-admission-v1", MinimumRouteFloor: ladder[floorIndex]}); err != nil {
		return planning.Graph{}, err
	}
	return result, nil
}

func interfaceChoiceExpectedPriorSHA256(frontier planning.Graph, unresolvedID string) string {
	for index := range frontier.InterfaceResolutions {
		if frontier.InterfaceResolutions[index].UnresolvedID == unresolvedID {
			return planning.InterfaceChoiceResolutionStateSHA256(&frontier.InterfaceResolutions[index])
		}
	}
	return planning.InterfaceChoiceResolutionStateSHA256(nil)
}

func validateChoiceDecisionOrthogonality(choice planning.InterfaceUnresolved, decision string) error {
	lower := strings.ToLower(choice.ID + " " + choice.Field + " " + choice.PolicyKind)
	value := strings.ToLower(decision)
	containsAny := func(haystack string, needles ...string) bool {
		return slices.ContainsFunc(needles, func(needle string) bool { return strings.Contains(haystack, needle) })
	}
	diagnosticWrite := containsAny(value, "stderr", "diagnostic", "message text", "message wording", "error channel", "failure channel", "report an error", "write an error", "error output")
	statusWrite := containsAny(value, "exit", "nonzero", "status code", "process status", "terminate unsuccessfully", "unsuccessful termination", "terminate successfully")
	outputWrite := containsAny(value, "stdout", "success output")
	numericWrite := containsAny(value, "int64", "64-bit", "signed integer", "integer domain", "overflow", "rounding", "division")
	switch {
	case containsAny(lower, "error-channel", "diagnostic", "failure-channel"):
		if statusWrite || numericWrite {
			return errors.New("diagnostic policy also writes numeric or process-status policy")
		}
	case containsAny(lower, "exit-status", "process-status"):
		if diagnosticWrite || outputWrite || numericWrite {
			return errors.New("process-status policy also writes diagnostic, output, or numeric policy")
		}
	case choice.PolicyKind == "output-terminator" || choice.PolicyKind == "final-terminator":
		if diagnosticWrite || statusWrite || numericWrite {
			return errors.New("output-format policy also writes diagnostic, process-status, or numeric policy")
		}
	case choice.PolicyKind == "integer-domain":
		if containsAny(value, "overflow", "rounding", "division by zero", "zero divisor") {
			return errors.New("integer-domain policy also writes overflow or division policy")
		}
	case choice.PolicyKind == "range":
		// Generic non-RPN interfaces may retain a field-local range leaf. It
		// owns numeric representation/range but never diagnostics, output, or
		// process status. RPN is normalized to the standalone integer-domain
		// leaf above, where arithmetic policies remain separate.
		if diagnosticWrite || statusWrite || outputWrite {
			return errors.New("range policy also writes diagnostic, output, or process-status policy")
		}
	case choice.PolicyKind == "arithmetic-overflow":
		if diagnosticWrite || statusWrite || containsAny(value, "rounding", "division by zero", "zero divisor", "64-bit", "int64") {
			return errors.New("overflow policy also writes domain, division, diagnostic, or status policy")
		}
	case choice.PolicyKind == "division-rounding":
		if diagnosticWrite || statusWrite || containsAny(value, "overflow", "division by zero", "zero divisor", "64-bit", "int64") {
			return errors.New("division-rounding policy also writes domain, zero-divisor, diagnostic, or status policy")
		}
	case choice.PolicyKind == "division-by-zero":
		if diagnosticWrite || statusWrite || containsAny(value, "overflow", "rounding", "64-bit", "int64") {
			return errors.New("zero-divisor policy also writes domain, overflow, rounding, diagnostic, or status policy")
		}
	default:
		// Every other leaf owns only its own semantic field. In particular,
		// missing/malformed and numeric choices may select rejection semantics,
		// but the diagnostic destination, success-output suppression, and process
		// status are owned by the dedicated error-channel and exit-status leaves.
		if diagnosticWrite || statusWrite || outputWrite || numericWrite {
			return errors.New("implementation choice also writes numeric, diagnostic, output, or process-status policy")
		}
	}
	return nil
}

func canonicalizeExecutionChoiceContracts(choiceAnswers map[string]executionChoiceAnswer, numeric map[string]bool, _ []executionUnitAnswer, _ map[string]executionUnitAnswer) error {
	ids := make([]string, 0, len(choiceAnswers))
	for id := range choiceAnswers {
		if numeric[id] {
			ids = append(ids, id)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	slices.Sort(ids)
	var canonical *planning.NumericContract
	operators := map[string]bool{}
	for _, id := range ids {
		selected := choiceAnswers[id]
		if selected.NumericContract == nil {
			return fmt.Errorf("numeric implementation choice %q has no canonical numeric-domain contract", id)
		}
		contract := *selected.NumericContract
		if canonical == nil {
			canonical = &contract
		} else if canonical.Domain != contract.Domain || canonical.Bits != contract.Bits ||
			canonical.Overflow != contract.Overflow || canonical.DivisionRounding != contract.DivisionRounding {
			return fmt.Errorf("numeric implementation choice %q conflicts with the canonical numeric-domain contract", id)
		}
		for _, operator := range contract.Operators {
			operators[operator] = true
		}
	}
	canonical.ID = fmt.Sprintf("numeric-domain-signed-int%d", canonical.Bits)
	canonical.Operators = canonical.Operators[:0]
	for operator := range operators {
		canonical.Operators = append(canonical.Operators, operator)
	}
	slices.Sort(canonical.Operators)
	if err := planning.ValidateNumericContract(*canonical); err != nil {
		return fmt.Errorf("canonical numeric-domain contract: %w", err)
	}
	for _, id := range ids {
		selected := choiceAnswers[id]
		copy := *canonical
		selected.NumericContract = &copy
		choiceAnswers[id] = selected
	}
	return nil
}

func implementationChoiceTestMethod(choice planning.InterfaceUnresolved, decision string) string {
	switch choice.PolicyKind {
	case "position-domain":
		return fmt.Sprintf("choice %s must test ASCII and multibyte UTF-8 text and assert the selected byte/codepoint position domain %q", choice.ID, strings.TrimSpace(decision))
	case "empty-pattern":
		return fmt.Sprintf("choice %s must test an empty pattern and assert its exact admission/occurrence policy %q", choice.ID, strings.TrimSpace(decision))
	case "duplicate-pattern":
		return fmt.Sprintf("choice %s must test duplicate input records matching the same location and assert identity/multiplicity %q", choice.ID, strings.TrimSpace(decision))
	case "ordering-comparator":
		return fmt.Sprintf("choice %s must test tied positions, multibyte patterns, and identical duplicates under comparator %q", choice.ID, strings.TrimSpace(decision))
	case "resource-limits":
		return fmt.Sprintf("choice %s must test each finite boundary, overflow-safe conversion, pre-allocation rejection, and one-past-limit behavior %q", choice.ID, strings.TrimSpace(decision))
	case "occurrence-order-strategy":
		return fmt.Sprintf("choice %s must prove one text pass and output-sensitive ordering without an unjustified global sort under %q", choice.ID, strings.TrimSpace(decision))
	case "rate-limit-scope", "rate-limit-window":
		return fmt.Sprintf("choice %s must test boundary timestamps, independent scopes, shared scopes, and the selected rate-limit rule %q", choice.ID, strings.TrimSpace(decision))
	}
	return fmt.Sprintf("choice %s on %s must be exercised and assert selected policy %q", choice.ID, choice.ScopeID, strings.TrimSpace(decision))
}

func implementationChoiceOwnership(graph planning.Graph, choice planning.InterfaceUnresolved) ([]string, []string, []string) {
	sources := map[string]planning.SemanticSource{}
	selectedSources := map[string]bool{}
	relations := map[string]planning.SemanticRelation{}
	units := map[string]planning.BehaviorUnit{}
	for _, node := range graph.Nodes {
		if node.State != planning.NodeAccepted {
			continue
		}
		if node.Interface != nil {
			for id, source := range planning.InterfaceSemanticCatalog(node.ID, *node.Interface) {
				sources[id] = source
				if source.OriginalID == choice.ScopeID || source.OriginalID == choice.ID || source.SurfaceID == choice.ScopeID {
					selectedSources[id] = true
				}
			}
		}
		if node.Semantics != nil {
			for _, relation := range node.Semantics.Relations {
				relations[relation.ID] = relation
			}
		}
		if node.Behavior != nil {
			for _, unit := range node.Behavior.Units {
				units[unit.ID] = unit
			}
		}
	}
	selectedRelations := map[string]bool{}
	domainLocal := slices.Contains([]string{"integer-domain", "arithmetic-overflow", "division-rounding", "division-by-zero", "final-stack-cardinality", "position-domain", "empty-pattern", "duplicate-pattern", "ordering-comparator", "resource-limits", "occurrence-order-strategy", "malformed", "missing"}, choice.PolicyKind)
	interactionLocal := slices.Contains([]string{"output-terminator", "error-channel", "exit-status", "rate-limit-scope", "rate-limit-window"}, choice.PolicyKind)
	for id, relation := range relations {
		touches := selectedSources[relation.SubjectSourceID] || slices.ContainsFunc(relation.SourceIDs, func(sourceID string) bool { return selectedSources[sourceID] })
		selected := false
		switch {
		case domainLocal:
			selected = touches && slices.Contains([]string{"constraint", "supported-operators", "state-flow"}, relation.Kind)
		case interactionLocal:
			selected = slices.Contains([]string{"output-binding", "acceptance-oracle"}, relation.Kind) &&
				(touches || choice.ScopeID != "")
		default:
			selected = touches
		}
		if selected {
			selectedRelations[id] = true
		}
	}
	// A leaf-local admission choice can be owned by a coupled-record relation
	// without any domain constraint of its own. The previous kind filter then
	// returned an empty relation/unit closure, and the coordinator generated an
	// invalid typed assertion no model answer could repair. Fall back only to
	// relations that directly touch the exact selected source; this preserves a
	// narrow lease instead of widening the choice to the whole semantic graph.
	if len(selectedRelations) == 0 && len(selectedSources) != 0 {
		for id, relation := range relations {
			if selectedSources[relation.SubjectSourceID] || slices.ContainsFunc(relation.SourceIDs, func(sourceID string) bool { return selectedSources[sourceID] }) {
				selectedRelations[id] = true
			}
		}
	}
	selectedUnits := map[string]bool{}
	for id, unit := range units {
		if slices.ContainsFunc(unit.SemanticRelationIDs, func(relationID string) bool { return selectedRelations[relationID] }) {
			selectedUnits[id] = true
		}
	}
	if len(selectedRelations) == 0 && !domainLocal && !interactionLocal {
		for id := range relations {
			selectedRelations[id] = true
		}
	}
	if len(selectedUnits) == 0 && !domainLocal && !interactionLocal {
		for id := range units {
			selectedUnits[id] = true
		}
	}
	if len(selectedSources) == 0 && !domainLocal && !interactionLocal {
		for id := range sources {
			selectedSources[id] = true
		}
	}
	return sortedBoolKeys(selectedUnits), sortedBoolKeys(selectedRelations), sortedBoolKeys(selectedSources)
}

func choiceAssertionScope(assertions []planning.VerificationChoiceAssertion) ([]string, []string, []string) {
	units, relations, sources := map[string]bool{}, map[string]bool{}, map[string]bool{}
	for _, assertion := range assertions {
		for _, id := range assertion.BehaviorUnitIDs {
			units[id] = true
		}
		for _, id := range assertion.SemanticRelationIDs {
			relations[id] = true
		}
		for _, id := range assertion.SourceIDs {
			sources[id] = true
		}
	}
	return sortedBoolKeys(units), sortedBoolKeys(relations), sortedBoolKeys(sources)
}

func sortedBoolKeys(values map[string]bool) []string {
	result := make([]string, 0, len(values))
	for value := range values {
		result = append(result, value)
	}
	slices.Sort(result)
	return result
}

func executionGroundingSource(graph planning.Graph, sourceID string) (string, error) {
	nodes := make(map[string]planning.Node, len(graph.Nodes))
	for _, node := range graph.Nodes {
		nodes[node.ID] = node
	}
	queue := []string{sourceID}
	seen := map[string]bool{}
	for len(queue) != 0 {
		candidateID := queue[0]
		queue = queue[1:]
		if seen[candidateID] {
			continue
		}
		seen[candidateID] = true
		candidate, ok := nodes[candidateID]
		if ok && candidate.State == planning.NodeAccepted && candidate.Authority != planning.AuthorityModel {
			return candidateID, nil
		}
		predecessors := []string{}
		for _, edge := range graph.Edges {
			if edge.To == candidateID && slices.Contains([]planning.EdgeKind{planning.EdgeRefines, planning.EdgeDerives, planning.EdgeReconciles, planning.EdgeGroundedIn}, edge.Kind) {
				predecessors = append(predecessors, edge.From)
			}
		}
		slices.Sort(predecessors)
		queue = append(queue, predecessors...)
	}
	return "", errors.New("no accepted non-model grounding ancestor")
}

// executionChoiceSubject states how much of the implementation-choice set this
// decomposition actually resolved (PIPE-149n).
//
// PIPE-149n stopped refusing partial coverage, so the shortfall has to be said
// somewhere or the demotion trades a stall for a silence -- and a silence is
// worse, because an under-resolved decomposition would read exactly like a
// complete one. It goes in the node's Subject because that is the field a
// reader of the graph already looks at to find out what the node is, and
// because it is durable without plumbing an annotation channel through three
// call sites.
func executionChoiceSubject(answered, total int, dropped []string) string {
	subject := fmt.Sprintf(
		"model-selected implementation choices awaiting final hostile judgment; %d of %d resolved",
		answered, total)
	if answered < total {
		subject += fmt.Sprintf(", %d left open as implementation-choice", total-answered)
	}
	if len(dropped) != 0 {
		listed := dropped
		if len(listed) > 3 {
			listed = listed[:3]
		}
		subject += "; host dropped " + fmt.Sprint(len(dropped)) + " inadmissible answer(s): " + strings.Join(listed, ", ")
		if len(dropped) > 3 {
			subject += ", ..."
		}
	}
	return subject
}

// injectHostConformanceRequiredTests compiles the requirement's structural
// constraints into mechanical test obligations. Rung 100 r18's compiled plan
// carried import-direction and purity as deferred prose attested only by
// blanket review bundles, so an implementation could import downstream
// packages or do I/O in a pure stage and no test would fail (adversarial
// critique #1, P0-1). When the accepted interface carries deferred facts of
// those classes, the test-source unit gains a static conformance test for
// each; a model answer that already covers the class keeps its own wording.
func injectHostConformanceRequiredTests(frontier planning.Graph, units []executionUnitAnswer) []executionUnitAnswer {
	importDirection, purity := false, false
	for _, source := range semanticCatalogOfAcceptedInterfaces(frontier) {
		if source.Role != "deferred" {
			continue
		}
		text := strings.ToLower(source.Text)
		if strings.Contains(text, "import") {
			importDirection = true
		}
		if strings.Contains(text, "pure") {
			purity = true
		}
	}
	if !importDirection && !purity {
		return units
	}
	covered := func(needle string) bool {
		for _, unit := range units {
			for _, test := range unit.RequiredTests {
				if strings.Contains(strings.ToLower(test), needle) {
					return true
				}
			}
		}
		return false
	}
	target := -1
	for index, unit := range units {
		if unit.Role == planning.FileTestSource {
			target = index
			break
		}
	}
	if target < 0 {
		return units
	}
	if importDirection && !covered("import") {
		units[target].RequiredTests = append(units[target].RequiredTests,
			"conformance-import-direction: statically read every planned package's import list and assert no package imports a package declared later in the required order; the test enumerates each package's imports and fails on any forbidden edge")
	}
	if purity && !covered("pur") {
		units[target].RequiredTests = append(units[target].RequiredTests,
			"conformance-purity: assert every package declared pure imports no I/O, OS, process, network, time, or unsafe packages and declares no mutable package-level state; the test statically reads each pure package's imports and top-level declarations")
	}
	slices.Sort(units[target].RequiredTests)
	return units
}
