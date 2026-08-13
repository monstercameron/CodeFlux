package coordinator

import (
	"fmt"
	"strings"
	"testing"

	"codeflux.dev/codeflux/internal/pipeline"
	"codeflux.dev/codeflux/internal/storage"
)

func TestEvidenceBundleRejectsCrossStageControlContradiction(t *testing.T) {
	records := []storage.PipelineStageRecord{
		{
			Stage:        pipeline.StageControlObligations,
			EvidenceJSON: `{"branching_functions":0,"decision_points":0}`,
		},
		{
			Stage:          pipeline.StageControlFlow,
			DetailRedacted: "the program takes 39 decision(s) and 14 test(s) examine them",
			EvidenceJSON:   `{"branches":39,"tests":14}`,
		},
	}
	findings := pipelineEvidenceContradictions(records)
	joined := strings.Join(findings, "\n")
	if !strings.Contains(joined,
		"control-obligations records 0 decision point(s), but control-flow records 39") ||
		!strings.Contains(joined,
			"zero branching functions while control-flow records decisions") {
		t.Fatalf("contradictions = %#v", findings)
	}
}

func TestEvidenceBundleAcceptsConsistentControlAndCoverageArithmetic(t *testing.T) {
	records := []storage.PipelineStageRecord{
		{
			Stage:        pipeline.StageControlObligations,
			EvidenceJSON: `{"branching_functions":3,"decision_points":39}`,
		},
		{
			Stage:        pipeline.StageControlFlow,
			EvidenceJSON: `{"branches":39,"tests":14}`,
		},
		{
			Stage:        pipeline.StagePathCoverage,
			EvidenceJSON: `{"changed_coverable_lines":41,"changed_covered_lines":39,"uncovered_changed_lines":["main.go:16","main.go:17"]}`,
		},
	}
	if findings := pipelineEvidenceContradictions(records); len(findings) != 0 {
		t.Fatalf("consistent evidence rejected: %#v", findings)
	}
}

func TestEvidenceBundleRejectsImpossibleCoverageArithmetic(t *testing.T) {
	records := []storage.PipelineStageRecord{{
		Stage:        pipeline.StagePathCoverage,
		EvidenceJSON: `{"changed_coverable_lines":40,"changed_covered_lines":39,"uncovered_changed_lines":[]}`,
	}}
	findings := pipelineEvidenceContradictions(records)
	if len(findings) != 1 || !strings.Contains(findings[0], "39 covered + 0 uncovered != 40 coverable") {
		t.Fatalf("coverage contradictions = %#v", findings)
	}
}

func TestEvidenceBundleDoesNotCallBlockedHardGateClean(t *testing.T) {
	if !hardGateUnavailable(storage.PipelineStageRecord{
		Stage: pipeline.StageControlFlow, State: pipeline.StateBlocked,
	}) {
		t.Fatal("blocked control-flow gate was eligible for a clean bundle")
	}
	if hardGateUnavailable(storage.PipelineStageRecord{
		Stage: pipeline.StageAtomDocumentation,
		State: pipeline.StateNotImplemented,
	}) {
		t.Fatal("explicitly advisory documentation gap became a hard failure")
	}
	if !hardGateUnavailable(storage.PipelineStageRecord{
		Stage: pipeline.StageControlFlow, State: pipeline.StateSkipped,
	}) {
		t.Fatal("unversioned hard-stage skip escaped certification")
	}
	descriptor, _ := pipeline.DescriptorFor(pipeline.StageAdversarial)
	if hardGateUnavailable(storage.PipelineStageRecord{
		Stage: pipeline.StageAdversarial, State: pipeline.StateSkipped,
		EvidenceJSON: fmt.Sprintf(`{"skip_authority":"declared-run-profile","profile":"library","reason":"no runnable command exists for hostile input to reach","applicability_policy_version":%q}`,
			descriptor.ApplicabilityPolicyVersion),
	}) {
		t.Fatal("exact versioned profile decline became a hard failure")
	}
}
