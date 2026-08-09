package coordinator

import (
	"strings"
	"testing"

	agentloop "codeflux.dev/codeflux/internal/agent"
	"codeflux.dev/codeflux/internal/executor"
	"codeflux.dev/codeflux/internal/storage"
)

func TestLAD029_ExistingFilePatchMapsToADurableEdit(t *testing.T) {
	if got := durablePlanStepKind(agentloop.PlanStep{Kind: agentloop.StepKindPatch}); got != storage.StepKindEdit {
		t.Fatalf("patch step became %q, want durable edit", got)
	}
}

func TestLAD029_MixedCreateAndPatchFilesHaveEditCoverage(t *testing.T) {
	analysis, err := storage.AnalyzeTaskRequirement(
		"Write a command split across two files in one package.",
	)
	if err != nil {
		t.Fatal(err)
	}
	steps := []agentloop.PlanStep{
		{Kind: agentloop.StepKindPatch, ExpectedFiles: []string{"main.go"}},
		{Kind: agentloop.StepKindEdit, ExpectedFiles: []string{"account.go"}},
	}
	draft := storage.AgentPlanDraft{
		Goal:               "Build the command",
		Scope:              agentPlanFiles(steps),
		ExpectedFiles:      agentPlanFiles(steps),
		ValidationCommands: canonicalTestCommand(),
		CompletionCriteria: []string{
			"The command works.",
		},
	}
	for _, step := range steps {
		draft.Steps = append(draft.Steps, storage.AgentPlanStepDraft{
			Kind:           durablePlanStepKind(step),
			Title:          "Edit " + step.ExpectedFiles[0],
			DetailRedacted: "Implement the requested behavior in " + step.ExpectedFiles[0],
			ExpectedFiles:  step.ExpectedFiles,
		})
	}
	plan, err := storage.BuildAgentPlan(analysis, draft)
	if err != nil {
		t.Fatalf("mixed inferred layout must form a valid durable plan: %v", err)
	}
	if got := plan.Steps[0].CompletionTools; len(got) != 1 || got[0] != string(executor.ToolApplyEdit) {
		t.Fatalf("durable edit advertises %v, want only %s", got, executor.ToolApplyEdit)
	}
	if got := plan.Steps[0].ExpectedFiles; len(got) != 1 || got[0] != "main.go" {
		t.Fatalf("durable patch scope = %v, want only main.go", got)
	}
}

func TestLAD030_AdoptedExistingFileKeepsItsNarrowPatchContract(t *testing.T) {
	steps := []agentloop.PlanStep{{
		ID: "local", Kind: agentloop.StepKindPatch,
		ExpectedFiles: []string{"main.go"},
		CompletionTools: []executor.ToolName{
			executor.ToolApplyPatch,
		},
	}}
	adopted := adoptDurablePlanSteps(steps, durablePlan{
		Revision: 1, Steps: map[string]string{"local": "step-001"},
	})
	if len(adopted) != 1 || adopted[0].Kind != agentloop.StepKindPatch {
		t.Fatalf("adopted step = %+v, want one live patch", adopted)
	}
	if got := adopted[0].ExpectedFiles; len(got) != 1 || got[0] != "main.go" {
		t.Fatalf("adopted scope = %v, want only main.go", got)
	}
	if got := adopted[0].CompletionTools; len(got) != 1 ||
		got[0] != executor.ToolApplyPatch {
		t.Fatalf("adopted completion tools = %v, want only patch", got)
	}
	if !strings.Contains(adopted[0].SummaryRedacted, "apply-edit cannot complete") {
		t.Fatalf("adopted summary does not explain its tool contract: %q", adopted[0].SummaryRedacted)
	}
}
