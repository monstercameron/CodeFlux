package coordinator

import (
	"strings"
	"testing"

	"codeflux.dev/codeflux/internal/agent"
	"codeflux.dev/codeflux/internal/executor"
	"codeflux.dev/codeflux/internal/pipeline"
)

func TestLAD020_PatchInstructionNamesTheSingleFileTransaction(t *testing.T) {
	for _, want := range []string{
		"One apply-patch call changes exactly one file",
		"production code and tests",
		"a separate call for each file",
	} {
		if !strings.Contains(neutralStyleDirective, want) {
			t.Errorf("patch instruction does not contain %q", want)
		}
	}
	if strings.Count(styleDirectiveFor(pipeline.StyleFunctional),
		"One apply-patch call changes exactly one file") != 1 {
		t.Fatal("functional runs must inherit one generic transaction rule, not duplicate it")
	}

	var patchToolSummary string
	for _, descriptor := range executor.ToolCatalog() {
		if descriptor.Name == executor.ToolApplyPatch {
			patchToolSummary = descriptor.Summary
			break
		}
	}
	if !strings.Contains(patchToolSummary, "One file per call") ||
		!strings.Contains(patchToolSummary, "separate call for each file") {
		t.Fatalf("live patch tool does not carry the transaction rule:\n%s",
			patchToolSummary)
	}

	steps := adoptDurablePlanSteps([]agent.PlanStep{{
		ID: "local-step", Kind: agent.StepKindPatch,
		SummaryRedacted: "change the implementation",
		CompletionTools: []executor.ToolName{executor.ToolApplyPatch},
	}}, durablePlan{Steps: map[string]string{"local-step": "durable-step"}})
	if len(steps) != 1 ||
		!strings.Contains(steps[0].SummaryRedacted,
			"One apply-patch call changes exactly this one file") ||
		!strings.Contains(steps[0].SummaryRedacted,
			"every other file in its own call") {
		t.Fatalf("live patch step does not carry the transaction rule: %+v", steps)
	}
}
