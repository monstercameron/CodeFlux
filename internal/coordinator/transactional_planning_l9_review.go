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
)

var canonicalPlanningReviewDimensions = []string{
	"must-and-requirement-completeness",
	"phase-schema-expressibility",
	"cross-phase-consistency",
	"committed-good-preservation",
	"regression-and-counterexample",
	"preferred-architecture-compatibility",
}

type canonicalPlanningReviewResult struct {
	Answer                    planningReviewAnswer
	ResponseHash              string
	DimensionsHash            string
	FindingsHash              string
	ReviewerConfigurationHash string
	ProvenanceHash            string
}

type canonicalPlanningDimensionResult struct {
	Dimension string `json:"dimension"`
	Screened  bool   `json:"screened"`
}

type canonicalPlanningReviewAnswer struct {
	Verdict    string                             `json:"verdict"`
	Report     string                             `json:"report"`
	Findings   []planningReviewFinding            `json:"findings"`
	Dimensions []canonicalPlanningDimensionResult `json:"dimensions"`
}

func canonicalPlanningReviewSchema() *providers.StructuredOutputRequirement {
	dimensions, _ := json.Marshal(canonicalPlanningReviewDimensions)
	return &providers.StructuredOutputRequirement{Name: "codeflux_canonical_planning_l9", Strict: true, Description: "fresh integrated repair review", Schema: json.RawMessage(`{"type":"object","properties":{"verdict":{"type":"string","enum":["cleared","blocked"]},"report":{"type":"string","maxLength":8000},"findings":{"type":"array","maxItems":16,"items":{"type":"object","properties":{"id":{"type":"string","maxLength":100},"affected_artifact_ids":{"type":"array","minItems":1,"maxItems":64,"items":{"type":"string","minLength":1,"maxLength":120}},"severity":{"type":"string","enum":["blocker","high","medium","low"]},"artifact_span":{"type":"string","maxLength":2000},"invariant":{"type":"string","maxLength":2000},"counterexample":{"type":"string","maxLength":4000},"regression":{"type":"string","maxLength":2000},"disposition":{"type":"string","enum":["confirmed","duplicate","unsupported","accepted-limitation"]}},"required":["id","affected_artifact_ids","severity","artifact_span","invariant","counterexample","regression","disposition"],"additionalProperties":false}},"dimensions":{"type":"array","minItems":6,"maxItems":6,"items":{"type":"object","properties":{"dimension":{"type":"string","enum":` + string(dimensions) + `},"screened":{"type":"boolean"}},"required":["dimension","screened"],"additionalProperties":false}}},"required":["verdict","report","findings","dimensions"],"additionalProperties":false}`)}
}

// reviewCanonicalPlanningCandidate is the fresh, non-short-circuit L9 pass.
// It sees the integrated candidate and current authority snapshot, not any
// individual patch response. MEMORY remains absent to preserve reviewer
// independence; MUST/GOOD/PREF and the phase schema are explicit.
func (execution *AgentExecution) reviewCanonicalPlanningCandidate(
	ctx context.Context,
	scope agentScope,
	prepared preparedPlanningRepairCandidate,
	phase planning.PhaseKind,
	phaseSchema string,
) (canonicalPlanningReviewResult, error) {
	if execution.escalate == nil {
		return canonicalPlanningReviewResult{}, fmt.Errorf("canonical planning L9 has no reviewer model")
	}
	// Floor the recompute at the graph profile's own risk floor. The repair
	// producers were dispatched at that floor (or above it, per attempt), so a
	// floor-1 recompute on a trivially-shaped requirement selects a reviewer
	// BELOW the producers it judges -- the same derivation defect that made the
	// in-run frontier review's seal conflict; see planningFrontierReviewerRoute.
	route, producerRank, err := adaptivePlanningRoute(execution.settings, scope.requirement, prepared.Graph.Profile.RouteRiskFloor)
	if err != nil {
		return canonicalPlanningReviewResult{}, err
	}
	reviewerRung, reviewerRank := reviewerRungAbove(execution.settings.ModelLadder, execution.settings.PlanningRung, route.Rung, producerRank)
	reviewer, err := execution.escalate(reviewerRung)
	if err != nil {
		return canonicalPlanningReviewResult{}, err
	}
	dimensionsJSON, _ := json.Marshal(canonicalPlanningReviewDimensions)
	currentAuthority, err := execution.repositories.GetCurrentAuthorityManifest(ctx, scope.projectID)
	if err != nil || currentAuthority.Manifest.AuthorityHash != prepared.Epoch.Authority.AuthorityHash {
		return canonicalPlanningReviewResult{}, domain.ErrStaleAuthority
	}
	manifestItems := make(map[domain.AuthorityItemID]bool, len(currentAuthority.Items))
	for _, item := range currentAuthority.Items {
		manifestItems[item.AuthorityItemID] = true
	}
	typedAuthority := []planningRepairAuthorityItemProjection{}
	for _, kind := range []domain.AuthorityKind{domain.AuthorityKindMust, domain.AuthorityKindGood, domain.AuthorityKindPreference} {
		items, loadErr := execution.repositories.ListAuthorityItems(ctx, scope.projectID, kind)
		if loadErr != nil {
			return canonicalPlanningReviewResult{}, loadErr
		}
		for _, item := range items {
			if !manifestItems[item.ID] {
				continue
			}
			oracle := ""
			if item.OracleHash != nil {
				oracle = item.OracleHash.String()
			}
			typedAuthority = append(typedAuthority, planningRepairAuthorityItemProjection{
				ID: item.ID.String(), Kind: string(item.Kind), InvariantID: item.InvariantID.String(),
				AuthoritySHA256: item.AuthorityHash.String(), OracleSHA256: oracle,
				AffectedSurfaces: append([]string(nil), item.AffectedSurfaces...), Status: string(item.Status),
			})
		}
	}
	typedAuthorityJSON, _ := json.Marshal(typedAuthority)
	brief := planningReviewInstruction(phase, phaseSchema) + "\n\n" +
		"This is the fresh L9 review of the integrated repair candidate, after every patch group completed and L0-L8 passed. " +
		"Review every dimension in this exact list before deciding: " + string(dimensionsJSON) + ". Continue after finding a blocker and return the full list in one pass. " +
		canonicalPlanningL9PhaseBoundary(phase) + " " +
		"MUST and committed GOOD are correctness authority; preferred architecture is subordinate and may guide a repair only when it does not conflict. " +
		"Authority manifest SHA256: " + prepared.Epoch.Authority.AuthorityHash.String() + ". GOOD manifest SHA256: " + prepared.Epoch.Authority.GoodHash.String() +
		". Oracle manifest SHA256: " + prepared.Epoch.Authority.OracleHash.String() + ". Candidate SHA256: " + prepared.CandidateHash.String() + "."
	reviewSchema, err := planningReviewSchemaForCandidate(canonicalPlanningReviewSchema(), prepared.Graph)
	if err != nil {
		return canonicalPlanningReviewResult{}, err
	}
	candidateProjection, err := planningReviewCandidateProjection(prepared.Graph, phase)
	if err != nil {
		return canonicalPlanningReviewResult{}, fmt.Errorf("project canonical planning L9 candidate: %w", err)
	}
	input := agentloop.ModelInput{
		TaskGoal: strings.TrimSpace(scope.requirement),
		RepositoryContext: []agentloop.RepositoryContextItem{
			agentContextItem("review/canonical-l9-brief", brief),
			agentContextItem("review/typed-must-good-preferred-authority.json", string(typedAuthorityJSON)),
			agentContextItem("review/integrated-candidate.json", string(candidateProjection)),
		},
		StructuredOutput: reviewSchema,
	}
	var turn agentloop.ModelTurn
	for attempt := 1; attempt <= 2; attempt++ {
		turn, err = reviewer.ObserveThink(ctx, input)
		if err == nil {
			break
		}
		if attempt == 2 || ctx.Err() != nil || !canonicalPlanningReviewRetryable(err) {
			return canonicalPlanningReviewResult{}, err
		}
	}
	rawAnswer, answer, err := decodeCanonicalPlanningReviewAnswer(turn.MessageRedacted)
	if err != nil {
		return canonicalPlanningReviewResult{}, err
	}
	response, _ := json.Marshal(answer)
	findings, _ := json.Marshal(answer.Findings)
	dimensionsJSON, _ = json.Marshal(rawAnswer.Dimensions)
	identity := reviewer.Identity()
	configuration, _ := json.Marshal(struct {
		Rung, Model, Revision, Provider, BriefHash, SchemaHash, AuthorityItemsHash string
		Rank                                                                       uint8
	}{reviewerRung, identity.Model, identity.Revision, identity.Provider.Provider, textSHA(brief), textSHA(phaseSchema), textSHA(string(typedAuthorityJSON)), reviewerRank})
	return canonicalPlanningReviewResult{
		Answer: answer, ResponseHash: textSHA(string(response)), DimensionsHash: textSHA(string(dimensionsJSON)),
		FindingsHash: textSHA(string(findings)), ReviewerConfigurationHash: textSHA(string(configuration)),
		ProvenanceHash: textSHA("canonical-planning-L9\x00" + prepared.CandidateHash.String() + "\x00" + textSHA(turn.MessageRedacted)),
	}, nil
}

// canonicalPlanningL9PhaseBoundary prevents the whole-program L9 pass from
// manufacturing an impossible repair batch against a phase that has no
// vocabulary for the requested change. The complete MUST manifest remains in
// context; requirements assigned to a future phase are deferred, not dropped,
// and become blocking once that phase has produced a candidate.
func canonicalPlanningL9PhaseBoundary(phase planning.PhaseKind) string {
	if phase == planning.PhaseExecution {
		return "This execution candidate is the last planning phase: judge every applicable MUST now, including file/package layout, imports, persistence technology, migrations, schemas, tools, and test ownership."
	}
	return "Completeness is cumulative only through the current " + string(phase) + " phase. Confirm a blocking finding only when its repair is expressible by this phase's supplied schema; do not demand files, package layout, imports, database drivers, migrations, generated source, manifests, or other execution-unit decisions before an execution candidate exists. Keep those MUST requirements in authority and defer their judgment to the final execution review rather than routing them onto an unrelated current artifact."
}

func canonicalPlanningReviewRetryable(err error) bool {
	return errors.Is(err, context.DeadlineExceeded) || errors.Is(err, providers.ErrTransport)
}

func decodeCanonicalPlanningReviewAnswer(raw string) (canonicalPlanningReviewAnswer, planningReviewAnswer, error) {
	var rawAnswer canonicalPlanningReviewAnswer
	if err := json.Unmarshal([]byte(raw), &rawAnswer); err != nil {
		return canonicalPlanningReviewAnswer{}, planningReviewAnswer{}, err
	}
	seen := map[string]bool{}
	for _, dimension := range rawAnswer.Dimensions {
		if !dimension.Screened || !slices.Contains(canonicalPlanningReviewDimensions, dimension.Dimension) || seen[dimension.Dimension] {
			return canonicalPlanningReviewAnswer{}, planningReviewAnswer{}, fmt.Errorf("canonical planning L9 omitted or duplicated dimension %q", dimension.Dimension)
		}
		seen[dimension.Dimension] = true
	}
	if len(seen) != len(canonicalPlanningReviewDimensions) {
		return canonicalPlanningReviewAnswer{}, planningReviewAnswer{}, fmt.Errorf("canonical planning L9 screened %d of %d dimensions", len(seen), len(canonicalPlanningReviewDimensions))
	}
	legacy, _ := json.Marshal(planningReviewAnswer{Verdict: rawAnswer.Verdict, Report: rawAnswer.Report, Findings: rawAnswer.Findings})
	answer, err := decodePlanningReviewAnswer(string(legacy))
	if err != nil {
		return canonicalPlanningReviewAnswer{}, planningReviewAnswer{}, err
	}
	return rawAnswer, answer, nil
}
