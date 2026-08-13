package coordinator

import (
	"fmt"
	"runtime"
	"strings"

	"codeflux.dev/codeflux/internal/buildinfo"
	"codeflux.dev/codeflux/internal/pipeline"
	"codeflux.dev/codeflux/internal/storage"
)

// stageDecisionTelemetry classifies the primitive basis of a stage verdict.
// It deliberately grades line/build closure below semantic, property,
// mutation, and independent-oracle evidence; a green process exit is not
// promoted into proof of the contract it happened to execute.
func stageDecisionTelemetry(
	stage pipeline.Number,
	state pipeline.State,
	detail string,
	evidence map[string]any,
	candidateModel string,
) storage.PipelineDecisionTelemetry {
	method, strength, independence := "static-analysis", "closure", "mechanically-derived"
	source := "mechanical-rule-check"
	actor := "mechanical"
	switch stage {
	case pipeline.StageAtomicInstructions:
		// The model authored the decomposition. JSON-schema and path checks
		// establish shape, not semantic coverage of the user's request.
		method, strength, independence, source, actor = "static-analysis", "none", "same-source", "agent-self-report", "model"
		if evidence["semantic_completeness"] == "checked" &&
			evidence["task_intent_consistency"] == "checked" {
			strength = "supporting"
		}
	case pipeline.StageContracts, pipeline.StageCompositionObligations,
		pipeline.StageControlObligations, pipeline.StageControlFlow,
		pipeline.StageMoleculeVerification:
		method, strength, independence = "contract-analysis", "supporting", "same-source"
		// Agreement with generated contracts and discharge of generated
		// obligations are useful closure facts, but they are not evidence that
		// the generated semantic set completely captures user intent.
		if stage == pipeline.StageContracts &&
			(evidence["task_intent_consistency"] != "checked" ||
				evidence["semantic_completeness"] != "checked") {
			strength = "closure"
		}
		if evidence["obligation_generation_completeness"] == "unknown-not-measured" {
			strength = "closure"
		}
	case pipeline.StageAtomExampleTests, pipeline.StageAtomVerification,
		pipeline.StageMoleculeTests, pipeline.StageControlTests,
		pipeline.StageIntegrationTests:
		method, strength, independence, source = "unit-test", "supporting", "same-source", "automated-validation-run"
	case pipeline.StageAtomPropertyTests:
		// This gate recognizes table-driven test structure. It does not run a
		// generated property, so its name must not inflate the retained claim.
		method, strength, independence, source = "test-structure", "closure", "same-source", "automated-validation-run"
	case pipeline.StageGlobalInvariants:
		method, strength, independence, source = "static-analysis", "supporting", "mechanically-derived", "mechanical-rule-check"
	case pipeline.StageAtomFuzz:
		method, strength, independence, source = "fuzz", "supporting", "same-source", "automated-validation-run"
	case pipeline.StageAtomMutation:
		method, strength, independence, source = "mutation", "supporting", "mechanically-derived", "automated-validation-run"
		if (numericEvidence(evidence, "score_percent") >= 80 ||
			numericEvidence(evidence, "whole_plan_lower_bound_percent") >= 80) &&
			positiveEvidenceCount(evidence, "mutations_viable") >= 6 &&
			mapEvidenceCount(evidence, "operator_counts") >= 2 &&
			positiveEvidenceCount(evidence, "mutations_unrun") == 0 &&
			sliceEvidenceCount(evidence, "survivors") == 0 {
			strength = "strong"
		}
	case pipeline.StageAssembly, pipeline.StageProgram, pipeline.StagePlatformMatrix:
		method, strength, source = "build", "closure", "automated-validation-run"
	case pipeline.StageEndToEndTests, pipeline.StageAdversarial:
		method, strength, source = "execution", "supporting", "automated-validation-run"
	case pipeline.StageAcceptanceOracle:
		// The acceptance oracle proves that the acceptance suite can reject a
		// deliberately broken program. That is useful independent evidence, but
		// it is not differential testing against a semantic reference model.
		method, strength, independence, source = "oracle-discrimination", "supporting", "independent", "regression-oracle-run"
	case pipeline.StageRepetition:
		method, strength, source = "repetition", "closure", "automated-validation-run"
	case pipeline.StageAtomComplexity, pipeline.StageNonFunctional:
		method, strength, source = "benchmark", "supporting", "automated-validation-run"
	case pipeline.StageEvidenceBundle, pipeline.StageSkipAudit:
		method, strength = "composite", "supporting"
	case pipeline.StageHumanAcceptance, pipeline.StageDeliver:
		method, strength, independence, source = "manual", "none", "independent", "user-approval"
	}
	if state == pipeline.StateSkipped || state == pipeline.StateBlocked ||
		state == pipeline.StateNotImplemented {
		method, strength = "not-applicable", "none"
	}
	// A green exit with no retained primitive facts is only an outcome, not
	// supporting evidence. Keep it visible without inflating its assurance.
	if state == pipeline.StateSatisfied && len(evidence) == 0 {
		strength = "none"
	}
	// Promote methods only when a stage retained the facts proving that the
	// stronger check actually ran. Stage names alone never imply these.
	if positiveEvidenceCount(evidence, "differential_cases") > 0 {
		method, strength, independence = "differential", "strong", "independent"
	}
	if positiveEvidenceCount(evidence, "metamorphic_cases") > 0 {
		method, strength = "metamorphic", "strong"
	}
	if model, ok := evidence["planning_rung"].(string); ok && strings.TrimSpace(model) != "" {
		candidateModel = model
	}
	rationaleCode := map[pipeline.State]string{
		pipeline.StateSatisfied: "gate-held", pipeline.StateFailed: "gate-failed",
		pipeline.StateSkipped: "applicability-decline", pipeline.StateBlocked: "upstream-blocked",
		pipeline.StateNotImplemented: "not-implemented",
	}[state]
	if state == pipeline.StateSkipped {
		rationaleCode = skipRationaleCode(detail, evidence)
	}
	if state == pipeline.StateSatisfied && len(evidence) == 0 {
		rationaleCode = "gate-held-no-structured-facts"
	}
	build := buildinfo.Current()
	return storage.PipelineDecisionTelemetry{
		RationaleCode: rationaleCode, RationaleRedacted: detail,
		Actor: actor, CandidateModel: candidateModel,
		VerificationMethod: method, EvidenceSource: source,
		AssuranceStrength: strength, Independence: independence,
		Claims: claimsForStage(stage, evidence),
		Reproducibility: map[string]any{
			"go_version": runtime.Version(), "goos": runtime.GOOS,
			"goarch": runtime.GOARCH, "pipeline_flow_length": len(pipeline.Flow),
			"telemetry_policy":        "verification-decision-v1",
			"verifier_id":             "pipeline-stage:" + pipelineStageName(stage),
			"verifier_policy_version": "stage-verdict-v1",
			"evidence_breadth":        evidenceBreadth(stage, evidence),
			"codeflux_version":        build.Version, "codeflux_commit": build.Commit,
			"schema_version":         build.SchemaVersion,
			"dependency_lock_digest": "unknown-not-captured",
			"network_policy":         "unknown-not-captured",
			"memory_ceiling":         "unknown-not-captured",
			"process_limit":          "unknown-not-captured",
		},
		TelemetrySchemaVersion: 1,
	}
}

func skipRationaleCode(detail string, evidence map[string]any) string {
	if _, ok := evidence["discharged_by"]; ok {
		return "discharged-by-stronger-evidence"
	}
	normalized := strings.ToLower(detail)
	if strings.Contains(normalized, "no rewrite is performed") ||
		strings.Contains(normalized, "no input-size growth series") ||
		strings.Contains(normalized, "no growth measurement") ||
		strings.Contains(normalized, "no durable obligation store") {
		return "verification-capability-unavailable"
	}
	if strings.Contains(normalized, "nothing to compare") {
		return "baseline-unavailable"
	}
	return "inapplicable"
}

func evidenceBreadth(stage pipeline.Number, evidence map[string]any) map[string]any {
	breadth := map[string]any{"structured_fact_count": len(evidence)}
	switch stage {
	case pipeline.StageAtomMutation:
		breadth["viable_mutants"] = positiveEvidenceCount(evidence, "mutations_viable")
		breadth["operator_classes"] = mapEvidenceCount(evidence, "operator_counts")
		breadth["unrun_mutants"] = positiveEvidenceCount(evidence, "mutations_unrun")
		breadth["surviving_mutants"] = sliceEvidenceCount(evidence, "survivors")
		breadth["domain_aware"] = false
	case pipeline.StageAcceptanceOracle:
		breadth["example_count"] = positiveEvidenceCount(evidence, "acceptance_examples")
		breadth["reference_implementation"] = false
	case pipeline.StagePlatformMatrix:
		breadth["runtime_equivalence"] = false
	case pipeline.StageAtomOptimization:
		breadth["hotspot_count"] = positiveEvidenceCount(evidence, "hotspot_count")
		breadth["decision"] = evidence["decision"]
	case pipeline.StageAtomComplexity:
		breadth["benchmark_samples"] = positiveEvidenceCount(evidence, "benchmark_samples")
		breadth["scalable_atoms"] = positiveEvidenceCount(evidence, "scalable_atoms")
		breadth["growth_measured"] = evidence["growth_measured"]
		breadth["measurement_count"] = mapEvidenceCount(evidence, "measurements")
		breadth["complexity_bases"] = evidence["complexity_bases"]
	case pipeline.StageContracts:
		breadth["declared_contracts"] = positiveEvidenceCount(evidence, "declared_count")
		breadth["undeclared_contracts"] = positiveEvidenceCount(evidence, "undeclared_count")
		breadth["task_intent_consistency"] = evidence["task_intent_consistency"]
		breadth["semantic_completeness"] = evidence["semantic_completeness"]
	case pipeline.StageCompositionObligations, pipeline.StageControlObligations,
		pipeline.StageControlFlow, pipeline.StageMoleculeVerification:
		breadth["obligation_generation_completeness"] = evidence["obligation_generation_completeness"]
	case pipeline.StageAdversarial:
		breadth["hostile_classes"] = sliceEvidenceCount(evidence, "hostile_classes")
		breadth["commands_probed"] = positiveEvidenceCount(evidence, "commands_probed")
	}
	return breadth
}

func sliceEvidenceCount(evidence map[string]any, key string) int {
	switch values := evidence[key].(type) {
	case []string:
		return len(values)
	case []any:
		return len(values)
	default:
		return 0
	}
}

func mapEvidenceCount(evidence map[string]any, key string) int {
	switch values := evidence[key].(type) {
	case map[string]int:
		return len(values)
	case map[string]int64:
		return len(values)
	case map[string]float64:
		return len(values)
	case map[string]any:
		return len(values)
	default:
		return 0
	}
}

func positiveEvidenceCount(evidence map[string]any, key string) int {
	value, ok := evidence[key]
	if !ok {
		return 0
	}
	switch count := value.(type) {
	case int:
		return count
	case int64:
		return int(count)
	case float64:
		return int(count)
	default:
		return 0
	}
}

func numericEvidence(evidence map[string]any, key string) float64 {
	switch value := evidence[key].(type) {
	case int:
		return float64(value)
	case int64:
		return float64(value)
	case float64:
		return value
	default:
		return 0
	}
}

func claimsForStage(stage pipeline.Number, evidence map[string]any) []string {
	gateClaim := "stage:" + pipelineStageName(stage) + ":gate"
	switch stage {
	case pipeline.StageContracts:
		gateClaim = "stage:contracts:implementation-agreement"
	case pipeline.StageCompositionObligations, pipeline.StageControlObligations,
		pipeline.StageControlFlow, pipeline.StageMoleculeVerification:
		gateClaim = "stage:" + pipelineStageName(stage) + ":generated-obligations-only"
	}
	claims := []string{gateClaim}
	for _, key := range []string{"obligations", "raised", "discharged", "left_open", "properties", "invariants", "postconditions"} {
		switch values := evidence[key].(type) {
		case []string:
			for _, value := range values {
				if value = strings.TrimSpace(value); value != "" {
					claims = append(claims, key+":"+value)
				}
			}
		case []any:
			for _, item := range values {
				if value, ok := item.(string); ok {
					if value = strings.TrimSpace(value); value != "" {
						claims = append(claims, key+":"+value)
					}
				}
			}
		}
	}
	if contracts, ok := evidence["contracts"].(map[string]any); ok {
		for function, raw := range contracts {
			contract, ok := raw.(map[string]any)
			if !ok {
				continue
			}
			for _, kind := range []string{"preconditions", "postconditions"} {
				if predicates, ok := contract[kind].([]string); ok {
					for _, predicate := range predicates {
						if predicate = strings.TrimSpace(predicate); predicate != "" {
							claims = append(claims, "atom:"+function+":"+kind+":"+predicate)
						}
					}
				}
			}
		}
	}
	return claims
}

func pipelineStageName(number pipeline.Number) string {
	stage, ok := pipeline.StageByNumber(number)
	if !ok {
		return fmt.Sprintf("unknown-%d", number)
	}
	return stage.Name
}
