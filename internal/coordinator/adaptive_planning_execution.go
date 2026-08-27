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
}

type executionChoiceAnswer struct {
	UnresolvedID     string `json:"unresolved_id"`
	Decision         string `json:"decision"`
	ProductionUnitID string `json:"production_unit_id"`
	TestUnitID       string `json:"test_unit_id"`
}

func executionPhaseSchema() *providers.StructuredOutputRequirement {
	return &providers.StructuredOutputRequirement{
		Name:        "codeflux_execution_decomposition",
		Strict:      true,
		Description: "atomic file-level implementation and test dependency DAG",
		Schema:      json.RawMessage(`{"type":"object","properties":{"units":{"type":"array","minItems":2,"maxItems":64,"items":{"type":"object","properties":{"id":{"type":"string","pattern":"^unit-[a-z0-9-]+$","maxLength":100},"path":{"type":"string","minLength":1,"maxLength":240},"role":{"type":"string","enum":["production-source","test-source","configuration","migration","generated-source","documentation","fixture","manifest"]},"obligation_ids":{"type":"array","maxItems":128,"items":{"type":"string","minLength":1,"maxLength":160}},"dependency_unit_ids":{"type":"array","maxItems":32,"items":{"type":"string","pattern":"^unit-[a-z0-9-]+$","maxLength":100}},"required_tests":{"type":"array","maxItems":64,"items":{"type":"string","minLength":1,"maxLength":300}}},"required":["id","path","role","obligation_ids","dependency_unit_ids","required_tests"],"additionalProperties":false}},"implementation_choices":{"type":"array","maxItems":128,"items":{"type":"object","properties":{"unresolved_id":{"type":"string","minLength":1,"maxLength":160},"decision":{"type":"string","minLength":1,"maxLength":1000},"production_unit_id":{"type":"string","pattern":"^unit-[a-z0-9-]+$","maxLength":100},"test_unit_id":{"type":"string","pattern":"^unit-[a-z0-9-]+$","maxLength":100}},"required":["unresolved_id","decision","production_unit_id","test_unit_id"],"additionalProperties":false}}},"required":["units","implementation_choices"],"additionalProperties":false}`),
	}
}

func executionPhaseInstruction() string {
	return `Decompose the reviewed program into the smallest complete file-level implementation DAG. The LLM chooses the implementation shape; the host authenticates authority and validates it.

This repository's toolchain is Go: every production-source and test-source unit path MUST be a repository-relative .go file (for example main.go and main_test.go), never another language's source file. Module scaffolding (go.mod, go.sum) is host-owned; do not plan it as a unit.

Each unit is exactly one repository-relative slash-separated path. Order units topologically: every dependency_unit_id must name an earlier unit. Use production-source for ordinary implementation, test-source for executable tests, migration for startup schema migrations, configuration or manifest only when the task requires them. Do not collapse an explicitly multi-package program into main.go. Represent required packages, database schema/migrations, drivers, manifests, and tests as their own paths when the requirement calls for them.

Assign every supplied active obligation to exactly one non-test unit and no other unit. Test units own no obligations. Every test unit must list concrete required_tests that observe behavior or structure; include package/import, database-schema, migration, parameterization, uniqueness, foreign-key, and integration checks when required. Do not invent obligation IDs.

Return every supplied implementation choice exactly once. Choose the decision from the task and reviewed frontier, then name one production unit that implements it and one test unit that verifies it. Do not return verification IDs, tools, routes, graph nodes, or host edges: the host binds those from sealed authority. Preserve all reviewed interfaces, semantics, architecture, behavior, verification, MUST, and committed GOOD.

Decisions and tests must stay inside the requirement's authority. Choose the narrowest decision retained evidence supports: bind output formatting to the retained acceptance expectation instead of decreeing general policy, and do not introduce capabilities or dependencies (for example arbitrary-precision arithmetic) that retained evidence does not require. Every required test must be executable as a black-box assertion naming concrete input (exact argv or stdin) and the exact expected stdout, stderr, and exit status; never emit structural inspect-the-source tests.`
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
			if !executionChoiceAggregateAuthorized(frontier, options.RepairBinding.AuthorizedArtifactIDs) {
				answer = preserveExecutionChoiceDecisions(frontier, answer)
			}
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
	if err := execution.repositories.RecordPlanningPhaseResponse(ctx, storage.RecordPlanningPhaseResponse{ID: turnID, ReplySHA256: textSHA(turn.PromptEvidence.ReplyRedacted), ReplyRedacted: turn.PromptEvidence.ReplyRedacted, EventSHA256: textSHA(eventBody), EventRedacted: eventBody, UsageRedactedJSON: string(usage), DecodeAccepted: decodeAccepted, SemanticAccepted: semanticAccepted}); err != nil {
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
			RequiredTests: append([]string(nil), node.Execution.RequiredTests...)})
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

func preserveExecutionChoiceDecisions(frontier planning.Graph, answer executionPhaseAnswer) executionPhaseAnswer {
	retained := map[string]string{}
	for _, node := range frontier.Nodes {
		if node.Phase != planning.PhaseExecution || node.State != planning.NodeAccepted || node.Verification == nil ||
			!strings.Contains(node.Verification.Strategy, "implementation-choice") {
			continue
		}
		for _, assertion := range node.Verification.ChoiceAssertions {
			retained[assertion.UnresolvedID] = assertion.Decision
		}
	}
	for index := range answer.ImplementationChoices {
		if decision, ok := retained[answer.ImplementationChoices[index].UnresolvedID]; ok {
			answer.ImplementationChoices[index].Decision = decision
		}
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
		for index := range result.Nodes {
			if result.Nodes[index].Phase == planning.PhaseExecution && result.Nodes[index].State == planning.NodeAccepted {
				result.Nodes[index].State = planning.NodeInvalidated
			}
		}
		result.InterfaceResolutions = nil
	}
	result.Revision++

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

	unitByID := map[string]executionUnitAnswer{}
	nodeIDByUnit := map[string]string{}
	pathSeen := map[string]bool{}
	owned := map[string]bool{}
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
			// PIPE-149v. Two different defects, two different diagnostics.
			//
			// One message covered both halves of this rule, so a response that
			// had assigned obligations to a test unit and a response that had
			// simply omitted its required tests were told exactly the same
			// thing, and neither was told which half to change. Rung 151's
			// 2026-08-22 pass 17 rejected `unit-main-test` four times running
			// on this line with a byte-identical message. The rule is unchanged
			// and still refuses both; only what it says has moved, which is the
			// same repair Repairman59 and Repairman60 needed on the unresolved
			// and output-enum loops.
			if len(unit.ObligationIDs) != 0 {
				return planning.Graph{}, fmt.Errorf(
					"test unit %q owns implementation obligation(s) %v; a test unit carries none, "+
						"so move each one to the production unit that implements it and leave "+
						"obligation_ids empty here", unit.ID, unit.ObligationIDs)
			}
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
		}
		for _, obligationID := range unit.ObligationIDs {
			if _, ok := active[obligationID]; !ok || owned[obligationID] {
				return planning.Graph{}, fmt.Errorf("execution unit %q names unavailable or duplicate obligation %q", unit.ID, obligationID)
			}
			owned[obligationID] = true
		}
		pathSeen[strings.ToLower(unit.Path)] = true
		unitByID[unit.ID] = unit
		nodeIDByUnit[unit.ID] = fmt.Sprintf("execution-%s-r%d", strings.TrimPrefix(unit.ID, "unit-"), result.Revision)
		answer.Units[index] = unit
	}
	if !hasProduction || !hasTest || len(owned) != len(active) {
		return planning.Graph{}, fmt.Errorf("execution decomposition does not exactly own all active obligations: owned=%d active=%d", len(owned), len(active))
	}

	choiceByID := map[string]planning.InterfaceUnresolved{}
	for _, node := range result.Nodes {
		if node.State != planning.NodeAccepted || node.Interface == nil {
			continue
		}
		for _, surface := range node.Interface.Surfaces {
			for _, choice := range surface.Unresolved {
				if choice.Class == planning.ResolutionImplementationChoice {
					choiceByID[choice.ID] = choice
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
		if _, ok := choiceByID[choice.UnresolvedID]; !ok || choiceAnswers[choice.UnresolvedID].UnresolvedID != "" || strings.TrimSpace(choice.Decision) == "" {
			droppedChoices = append(droppedChoices, choice.UnresolvedID+" (unknown, duplicate, or empty)")
			continue
		}
		production, productionOK := unitByID[choice.ProductionUnitID]
		test, testOK := unitByID[choice.TestUnitID]
		if !productionOK || production.Role == planning.FileTestSource || !testOK || test.Role != planning.FileTestSource {
			droppedChoices = append(droppedChoices, choice.UnresolvedID+" (invalid production/test ownership)")
			continue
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
				}
			}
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
		choiceVerificationID = fmt.Sprintf("verification-interface-choices-r%d", result.Revision)
		assertions := make([]planning.VerificationChoiceAssertion, 0, len(choiceAnswers))
		ids := make([]string, 0, len(choiceAnswers))
		for id := range choiceAnswers {
			ids = append(ids, id)
		}
		slices.Sort(ids)
		for _, id := range ids {
			choice, selected := choiceByID[id], choiceAnswers[id]
			assertions = append(assertions, planning.VerificationChoiceAssertion{ID: "assertion-" + id, UnresolvedID: id, PolicyKind: choice.PolicyKind, ScopeID: choice.ScopeID, Decision: strings.TrimSpace(selected.Decision), Constraint: choice.Constraint})
		}
		result.Nodes = append(result.Nodes, planning.Node{ID: choiceVerificationID, Kind: planning.NodeVerification, Phase: planning.PhaseExecution, State: planning.NodeAccepted, Authority: planning.AuthorityCoordinator, Claim: planning.ClaimVerification, Subject: executionChoiceSubject(len(choiceAnswers), len(choiceByID), droppedChoices), RepositoryRevision: frontier.RepositoryRevision, Verification: &planning.VerificationSpecification{SchemaVersion: 5, OracleClass: planning.OracleImplementationCandidate, EvidenceID: fmt.Sprintf("execution-choice-proposal-r%d", result.Revision), Positive: true, Strategy: "implementation-choice-review-candidate", ChoiceAssertions: assertions}})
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
		node := planning.Node{ID: nodeID, Kind: planning.NodeExecution, Phase: planning.PhaseExecution, State: planning.NodeAccepted, Authority: planning.AuthorityModel, Claim: planning.ClaimExecution, Subject: "implement reviewed unit " + unit.Path, RepositoryRevision: frontier.RepositoryRevision, InputObligationIDs: append([]string(nil), unit.ObligationIDs...), Execution: &planning.ExecutionSpecification{ID: unit.ID, Order: uint32(index + 1), Path: unit.Path, Role: unit.Role, VerificationNodeIDs: verificationIDs, DependencyNodeIDs: dependencies, Tools: []string{"apply-patch"}, RouteFloor: ladder[floorIndex], RequiredTests: append([]string(nil), unit.RequiredTests...)}}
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
			result.Dispositions = append(result.Dispositions, planning.Disposition{PhaseNodeID: nodeID, InputObligationID: obligationID, Kind: planning.DispositionPreserved, OutputObligationIDs: []string{obligationID}, Evidence: "model execution unit bound to sealed obligation"})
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
		result.InterfaceResolutions = append(result.InterfaceResolutions, planning.InterfaceChoiceResolution{ID: "resolution-" + id, UnresolvedID: id, ExecutionNodeID: nodeIDByUnit[choice.ProductionUnitID], VerificationNodeID: choiceVerificationID, Decision: strings.TrimSpace(choice.Decision)})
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
