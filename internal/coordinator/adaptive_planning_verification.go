package coordinator

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"

	agentloop "codeflux.dev/codeflux/internal/agent"
	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/planning"
	"codeflux.dev/codeflux/internal/providers"
	"codeflux.dev/codeflux/internal/storage"
)

type verificationPhaseAnswer struct {
	ContractAssertions []verificationContractAssertionAnswer `json:"contract_assertions"`
}

type verificationContractAssertionAnswer struct {
	ID            string   `json:"id"`
	Kind          string   `json:"kind"`
	Statement     string   `json:"statement"`
	TestMethod    string   `json:"test_method"`
	ObligationIDs []string `json:"obligation_ids"`
	ArtifactIDs   []string `json:"artifact_ids"`
}

func verificationPhaseSchema() *providers.StructuredOutputRequirement {
	return &providers.StructuredOutputRequirement{
		Name: "codeflux_verification_plan", Strict: true,
		Description: "authority-layered contract and architecture implementation verification assertions",
		Schema:      json.RawMessage(`{"type":"object","properties":{"contract_assertions":{"type":"array","minItems":1,"maxItems":64,"items":{"type":"object","properties":{"id":{"type":"string","pattern":"^verify-[a-z0-9-]+$","maxLength":120},"kind":{"type":"string","enum":["package-boundary","dependency","persistence","migration","query-safety","schema-constraint","runtime-configuration","integration","other"]},"statement":{"type":"string","minLength":1,"maxLength":1200},"test_method":{"type":"string","minLength":1,"maxLength":1200},"obligation_ids":{"type":"array","minItems":1,"maxItems":32,"items":{"type":"string","minLength":1,"maxLength":160}},"artifact_ids":{"type":"array","minItems":1,"maxItems":32,"items":{"type":"string","minLength":1,"maxLength":160}}},"required":["id","kind","statement","test_method","obligation_ids","artifact_ids"],"additionalProperties":false}}},"required":["contract_assertions"],"additionalProperties":false}`),
	}
}

func verificationPhaseInstruction() string {
	return `Design the implementation verification plan. The host already derives exact transcript oracles and typed semantic relation assertions; do not repeat them. The LLM must author the checks that prove every supplied active non-acceptance obligation and mandatory architecture constraint. Requirement-semantic checks and architecture-conformance checks are different authority layers: do not describe a selected component partition as though the user required that exact implementation shape. The host types each returned assertion from its obligation authority.

Each assertion must bind only exact obligation_ids and artifact_ids present in the sealed input. Split independently testable properties into separate assertions. Cover package purity and import boundaries, required package placement, dependency/driver selection, persistent storage, startup migration, parameterized queries, database uniqueness, foreign keys/cascade/configuration, integration topology, and any other explicit MUST when applicable. test_method must state a concrete observable test or static inspection capable of rejecting a superficially transcript-compatible implementation. Do not claim that a runtime transcript proves package, SQL, schema, migration, or dependency structure.

Return the complete current contract_assertions list. During repair, preserve every existing assertion byte-for-byte unless its exact ID or one of its bound artifacts appears in active_group.scheduled_surfaces. Add only checks needed by the active confirmed findings. Never delete GOOD checks merely to simplify the plan. The host owns exact acceptance bindings, semantic coverage, graph lifecycle, authority, and promotion.`
}

type verificationRunOptions struct {
	Attempt            uint32
	RepairReviewID     string
	ReviewProjection   string
	RejectedProjection string
	Prework            []agentloop.RepositoryContextItem
	RepairBinding      *planningRepairDispatchBinding
}

func (execution *AgentExecution) runAdaptivePlanningVerificationPhaseWith(ctx context.Context, scope agentScope, graphID string, frontier planning.Graph, options verificationRunOptions) (string, error) {
	if options.Attempt == 0 {
		options.Attempt = 1
	}
	if options.RepairReviewID == "" {
		phase, _, ok := frontier.NextRequiredWork()
		if !ok || phase != planning.PhaseVerification {
			return "", fmt.Errorf("expected verification work, got %q", phase)
		}
	}
	if execution.escalate == nil {
		return "", errors.New("no planning model is configured, so verification planning cannot run")
	}
	route, rank, err := adaptivePlanningRoute(execution.settings, scope.requirement, planningRungFloorForAttempt(execution.settings, frontier.Profile.RouteRiskFloor, options.Attempt))
	if err != nil {
		return "", err
	}
	route, rank = planningPhaseSynthesisRoute(execution.settings, route, rank, planning.PhaseVerification, options.Attempt)
	planner, err := execution.escalate(route.Rung)
	if err != nil {
		return "", err
	}
	projection, err := verificationPlanningProjection(frontier)
	if err != nil {
		return "", err
	}
	contextItems := []agentloop.RepositoryContextItem{
		agentContextItem("planning/verification-contract", verificationPhaseInstruction()),
		agentContextItem("planning/sealed-verification-input.json", string(projection)),
	}
	if options.ReviewProjection != "" {
		contextItems = append(contextItems, agentContextItem("planning/blocked-verification-review", options.ReviewProjection))
	}
	if options.RejectedProjection != "" {
		contextItems = append(contextItems, agentContextItem("planning/rejected-verification-attempt", options.RejectedProjection))
	}
	contextItems = append(contextItems, planningPromptPrework(options.Prework, options.RepairBinding != nil)...)
	structured := verificationPhaseSchema()
	input := agentloop.ModelInput{TaskGoal: strings.TrimSpace(scope.requirement), RepositoryContext: contextItems, StructuredOutput: structured}
	preparer, ok := planner.(agentloop.ModelPromptPreparer)
	if !ok {
		return "", errors.New("adaptive verification planner cannot expose exact dispatch evidence")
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
		return "", errors.New("adaptive verification planner omitted provider identity")
	}
	lineage := identity.Revision
	if lineage == "" {
		lineage = identity.Model
	}
	suffix := fmt.Sprintf("-a%d", options.Attempt)
	if options.RepairReviewID != "" {
		suffix = canonicalPlanningRepairDispatchSuffix(options.RepairReviewID, options.Attempt, options.RepairBinding)
	}
	turnID := graphID + "-verification-r" + fmt.Sprint(frontier.Revision) + suffix
	dispatchKey := "verification-at-frontier-" + fmt.Sprint(frontier.Revision) + suffix
	dispatchPredecessor := frontier.Revision
	if options.RepairBinding != nil {
		dispatchPredecessor = options.RepairBinding.FrontierRevision
	}
	repairEpochID, repairGroupID, repairAttemptID := canonicalPlanningRepairDispatchIDs(options.RepairBinding)
	if err := execution.repositories.RecordPlanningPhaseDispatch(ctx, storage.RecordPlanningPhaseDispatch{ID: turnID, GraphID: graphID, PredecessorRevision: dispatchPredecessor, Phase: planning.PhaseVerification, Subject: "model-authored requirement verification plan", DispatchKey: dispatchKey, RepairReviewID: options.RepairReviewID, RepairEpochID: repairEpochID, RepairGroupID: repairGroupID, RepairAttemptID: repairAttemptID, ModelIdentifier: providerRung.Model, ProducerProvider: provider, ProducerLineage: lineage, ProducerRank: rank, ModelEffort: providerRung.Effort, RouteBasisRedacted: route.Basis, ProviderPromptSHA256: textSHA(prepared.ProviderPromptRedacted), ProviderPromptRedacted: prepared.ProviderPromptRedacted, ReplayPromptSHA256: textSHA(prepared.ReplayPromptRedacted), ReplayPromptRedacted: prepared.ReplayPromptRedacted, SchemaSHA256: textSHA(prepared.SchemaRedactedJSON), SchemaRedactedJSON: prepared.SchemaRedactedJSON}); err != nil {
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
	answer, decodeErr := decodeVerificationPhaseAnswer(turn.PromptEvidence.ReplyRedacted)
	var proposed planning.Graph
	var semanticErr error
	var gateAnnotations []interfaceGateAnnotation
	if decodeErr == nil {
		// PIPE-149d: an assertion naming an ID the sealed input does not
		// contain is pruned to what exists rather than refusing the whole
		// plan. Repairs are excluded for the same reason the interface
		// corrections exclude them: a repair holds a lease on named artifacts.
		if options.RepairBinding == nil {
			obligations, artifacts := planning.VerificationScopeUniverse(frontier)
			answer, gateAnnotations = normalizeVerificationAssertions(answer, obligations, artifacts)
			var authorityAnnotations []interfaceGateAnnotation
			answer, authorityAnnotations = normalizeVerificationAssertionAuthority(frontier, answer)
			gateAnnotations = append(gateAnnotations, authorityAnnotations...)
		}
		proposed, semanticErr = applyModelVerificationPhase(frontier, answer, options.RepairBinding)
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
		reason := "verification response rejected"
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
		return "", &adaptivePlanningRetryError{report: fmt.Sprintf("Adaptive planning verification attempt %d was rejected and retained for a bounded retry: %s", options.Attempt, reason)}
	}
	if options.RepairBinding != nil {
		return execution.finishCanonicalPlanningRepairTurn(ctx, scope, *options.RepairBinding, turnID, planning.PhaseVerification, prepared.SchemaRedactedJSON, textSHA(turn.PromptEvidence.ReplyRedacted), proposed)
	}
	// PIPE-149d: under-coverage no longer refuses, so it has to be recorded.
	// The shortfall is computed against the graph that was actually accepted,
	// not against the answer, because pruning can remove the assertion that
	// was carrying an obligation's only coverage.
	for _, node := range proposed.Nodes {
		if node.Phase != planning.PhaseVerification || node.Verification == nil ||
			node.Verification.Strategy != "property-feasibility-optimality" {
			continue
		}
		gateAnnotations = append(gateAnnotations, annotateVerificationCoverageShortfall(
			node.ID, node.Verification.ContractAssertions, node.InputObligationIDs)...)
	}
	if err := execution.repositories.AcceptPlanningPhaseWithAnnotations(
		ctx, turnID, frontier.Revision, proposed, nil,
		durablePlanningGateAnnotations(turnID, string(planning.PhaseVerification), gateAnnotations),
	); err != nil {
		return "", err
	}
	report := fmt.Sprintf("model-authored verification revision %d with %d authority-layered contract assertion(s) awaiting hostile review", proposed.Revision, len(answer.ContractAssertions))
	if summary := summarizeInterfaceGateAnnotations(gateAnnotations); summary != "" {
		report += " " + summary
	}
	return report, nil
}

func decodeVerificationPhaseAnswer(raw string) (verificationPhaseAnswer, error) {
	decoder := json.NewDecoder(strings.NewReader(raw))
	decoder.DisallowUnknownFields()
	var answer verificationPhaseAnswer
	if err := decoder.Decode(&answer); err != nil {
		return answer, err
	}
	if len(answer.ContractAssertions) == 0 || len(answer.ContractAssertions) > 64 {
		return answer, errors.New("verification plan requires 1..64 contract assertions")
	}
	return answer, nil
}

func verificationPlanningProjection(graph planning.Graph) ([]byte, error) {
	frontier, err := planningReviewCandidateProjection(graph, planning.PhaseBehavior)
	if err != nil {
		return nil, err
	}
	current := []planning.VerificationContractAssertion{}
	propertyObligations := []planning.Obligation{}
	for _, obligation := range graph.Obligations {
		if obligation.State == planning.ObligationActive && obligation.Authority != planning.AuthorityUser {
			propertyObligations = append(propertyObligations, obligation)
		}
	}
	slices.SortFunc(propertyObligations, func(a, b planning.Obligation) int { return strings.Compare(a.ID, b.ID) })
	artifactIDs := []string{}
	for _, surface := range canonicalPlanningRepairSurfaces(graph) {
		artifactIDs = append(artifactIDs, surface.Name)
	}
	slices.Sort(artifactIDs)
	artifactIDs = slices.Compact(artifactIDs)
	for _, node := range graph.Nodes {
		if node.State == planning.NodeAccepted && node.Phase == planning.PhaseVerification && node.Verification != nil && node.Verification.Strategy == "property-feasibility-optimality" {
			current = append([]planning.VerificationContractAssertion(nil), node.Verification.ContractAssertions...)
		}
	}
	return json.Marshal(struct {
		Frontier              json.RawMessage                          `json:"accepted_frontier_through_behavior"`
		PropertyObligations   []planning.Obligation                    `json:"required_property_obligations"`
		ArtifactIDs           []string                                 `json:"allowed_artifact_ids"`
		CurrentContractChecks []planning.VerificationContractAssertion `json:"current_contract_assertions"`
	}{Frontier: json.RawMessage(frontier), PropertyObligations: propertyObligations, ArtifactIDs: artifactIDs, CurrentContractChecks: current})
}

func applyModelVerificationPhase(frontier planning.Graph, answer verificationPhaseAnswer, binding *planningRepairDispatchBinding) (planning.Graph, error) {
	obligationByID := map[string]planning.Obligation{}
	for _, obligation := range frontier.Obligations {
		obligationByID[obligation.ID] = obligation
	}
	assertions := make([]planning.VerificationContractAssertion, 0, len(answer.ContractAssertions))
	seen := map[string]bool{}
	for _, source := range answer.ContractAssertions {
		assertion := planning.VerificationContractAssertion{ID: strings.TrimSpace(source.ID), Kind: strings.TrimSpace(source.Kind), Statement: strings.TrimSpace(source.Statement), TestMethod: strings.TrimSpace(source.TestMethod), ObligationIDs: append([]string(nil), source.ObligationIDs...), ArtifactIDs: append([]string(nil), source.ArtifactIDs...)}
		slices.Sort(assertion.ObligationIDs)
		assertion.ObligationIDs = slices.Compact(assertion.ObligationIDs)
		slices.Sort(assertion.ArtifactIDs)
		assertion.ArtifactIDs = slices.Compact(assertion.ArtifactIDs)
		var authorityErr error
		assertion.VerificationLayer, assertion.Provenance, authorityErr = verificationAssertionAuthority(assertion.ObligationIDs, obligationByID)
		if authorityErr != nil {
			return planning.Graph{}, fmt.Errorf("verification assertion %q: %w", assertion.ID, authorityErr)
		}
		if assertion.ID == "" || seen[assertion.ID] {
			return planning.Graph{}, fmt.Errorf("verification assertion ID %q is empty or duplicated", assertion.ID)
		}
		seen[assertion.ID] = true
		assertions = append(assertions, assertion)
	}
	slices.SortFunc(assertions, func(a, b planning.VerificationContractAssertion) int { return strings.Compare(a.ID, b.ID) })

	// A Graph value copy still aliases the Nodes backing array. Repair invalidates
	// the reviewed verification predecessor before deriving its successor, so a
	// shallow copy would also invalidate binding.BaseGraph. The transaction's
	// later scope comparison would then see every retained sibling assertion as
	// newly added and falsely report an out-of-lease write. Copy the node envelope
	// before changing lifecycle state; nested specifications remain immutable.
	base := frontier
	base.Nodes = append([]planning.Node(nil), frontier.Nodes...)
	prior := map[string]planning.VerificationContractAssertion{}
	priorPropertyID := ""
	for index := range base.Nodes {
		if base.Nodes[index].Phase == planning.PhaseVerification && base.Nodes[index].State == planning.NodeAccepted {
			if base.Nodes[index].Verification != nil && base.Nodes[index].Verification.Strategy == "property-feasibility-optimality" {
				priorPropertyID = base.Nodes[index].ID
				for _, assertion := range base.Nodes[index].Verification.ContractAssertions {
					prior[assertion.ID] = assertion
				}
			}
			if binding != nil {
				base.Nodes[index].State = planning.NodeInvalidated
			}
		}
	}
	if binding != nil {
		allowed := map[string]bool{}
		for _, surface := range binding.ScheduledSurfaces {
			allowed[surface.Name] = true
		}
		for _, artifactID := range binding.AuthorizedArtifactIDs {
			allowed[artifactID] = true
		}
		next := map[string]planning.VerificationContractAssertion{}
		for index, assertion := range assertions {
			previous, exists := prior[assertion.ID]
			if exists && !reflect.DeepEqual(previous, assertion) && !allowed[assertion.ID] && !assertionBoundToScheduledSurface(assertion, allowed) {
				// Repair responses still use the full verification schema. Interpret
				// them as atomic patches: the model may choose the authorized delta,
				// while every unrelated GOOD assertion is retained byte-for-byte.
				// This prevents collateral rewrites without deterministically choosing
				// the semantic repair on the model's behalf.
				assertions[index] = previous
				assertion = previous
			}
			if !exists && !allowed[priorPropertyID] && !assertionBoundToScheduledSurface(assertion, allowed) {
				return planning.Graph{}, fmt.Errorf("verification repair added assertion %q outside scheduled authority", assertion.ID)
			}
			next[assertion.ID] = assertion
		}
		for id, previous := range prior {
			if _, retained := next[id]; !retained {
				assertions = append(assertions, previous)
			}
		}
		slices.SortFunc(assertions, func(a, b planning.VerificationContractAssertion) int { return strings.Compare(a.ID, b.ID) })
	}

	result, err := applyDeterministicVerificationPhase(base)
	if err != nil {
		return planning.Graph{}, err
	}
	updated := false
	obligationSources := map[string]string{}
	for _, obligation := range result.Obligations {
		obligationSources[obligation.ID] = obligation.SourceNodeID
	}
	for index := range result.Nodes {
		node := &result.Nodes[index]
		if node.Phase == planning.PhaseVerification && node.State == planning.NodeAccepted && node.Verification != nil && node.Verification.Strategy == "property-feasibility-optimality" && !slices.ContainsFunc(frontier.Nodes, func(old planning.Node) bool { return old.ID == node.ID }) {
			node.Authority = planning.AuthorityModel
			node.Verification.SchemaVersion = 6
			node.Verification.ContractAssertions = assertions
			grounding := map[string]bool{}
			for _, obligationID := range node.InputObligationIDs {
				sourceID, sourceErr := executionGroundingSource(result, obligationSources[obligationID])
				if sourceErr != nil {
					return planning.Graph{}, sourceErr
				}
				grounding[sourceID] = true
			}
			for sourceID := range grounding {
				result.Edges = append(result.Edges, planning.Edge{From: sourceID, To: node.ID, Kind: planning.EdgeGroundedIn})
			}
			updated = true
		}
	}
	if !updated {
		return planning.Graph{}, errors.New("verification plan did not create a property candidate")
	}
	if err := planning.ValidateTransition(base, result, planning.PhaseVerification); err != nil {
		return planning.Graph{}, err
	}
	return result, nil
}

func verificationAssertionAuthority(obligationIDs []string, obligations map[string]planning.Obligation) (string, planning.ClaimProvenanceClass, error) {
	requirementSemantic, architectureConformance, behaviorConformance := false, false, false
	for _, id := range obligationIDs {
		obligation := obligations[id]
		if obligation.Authority == planning.AuthorityUser || obligation.Claim == planning.ClaimIntent || strings.HasPrefix(id, "semantics-obligation-") {
			requirementSemantic = true
		}
		if obligation.Claim == planning.ClaimArchitecture {
			architectureConformance = true
		}
		if strings.HasPrefix(id, "behavior-obligation-") {
			behaviorConformance = true
		}
	}
	if requirementSemantic && (architectureConformance || behaviorConformance) {
		return "", "", errors.New("mixes requirement-semantic and architecture-conformance obligations; split them into separate assertions")
	}
	if architectureConformance {
		return "architecture-conformance", planning.ClaimReviewedPlanContract, nil
	}
	if behaviorConformance {
		return "behavior-contract-conformance", planning.ClaimDerivedBehavior, nil
	}
	if requirementSemantic {
		return "requirement-semantic", planning.ClaimRequirementFact, nil
	}
	return "derived-contract-conformance", planning.ClaimDerivedConsequence, nil
}

func assertionBoundToScheduledSurface(assertion planning.VerificationContractAssertion, allowed map[string]bool) bool {
	for _, artifactID := range assertion.ArtifactIDs {
		if allowed[artifactID] {
			return true
		}
	}
	for _, obligationID := range assertion.ObligationIDs {
		if allowed[obligationID] {
			return true
		}
	}
	return false
}

func (execution *AgentExecution) recoverAdaptivePlanningVerificationResponse(ctx context.Context, frontier planning.Graph, turn storage.PlanningPhaseTurn) (string, error) {
	if err := authenticatePlanningTurnEvidence(turn); err != nil {
		return "", err
	}
	answer, err := decodeVerificationPhaseAnswer(turn.ReplyRedacted)
	if err != nil {
		return "", err
	}
	proposed, err := applyModelVerificationPhase(frontier, answer, nil)
	if err != nil {
		return "", err
	}
	if err := execution.repositories.AcceptPlanningPhase(ctx, turn.ID, frontier.Revision, proposed, nil); err != nil {
		return "", err
	}
	return fmt.Sprintf("recovered model-authored verification revision %d awaiting hostile review", proposed.Revision), nil
}
