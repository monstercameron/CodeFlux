package coordinator

import (
	"testing"

	agentloop "codeflux.dev/codeflux/internal/agent"
	"codeflux.dev/codeflux/internal/executor"
)

func TestLAD035_InitialExistingFileGetsOneBoundedEdit(t *testing.T) {
	steps := initialTaskPlanSteps([]agentloop.PlanStep{{
		ID: "main", Kind: agentloop.StepKindPatch,
		ExpectedFiles:   []string{"main.go"},
		CompletionTools: []executor.ToolName{executor.ToolApplyPatch},
	}})
	if len(steps) != 1 || steps[0].Kind != agentloop.StepKindEdit {
		t.Fatalf("initial steps = %+v, want one edit", steps)
	}
	if got := steps[0].ExpectedFiles; len(got) != 1 || got[0] != "main.go" {
		t.Fatalf("initial scope = %v, want only main.go", got)
	}
	if got := steps[0].CompletionTools; len(got) != 2 ||
		got[0] != executor.ToolApplyEdit || got[1] != executor.ToolApplyPatch {
		t.Fatalf("initial tools = %v, want edit then patch", got)
	}
}

func TestLAD035_LaterExistingFileRemainsPatchOnly(t *testing.T) {
	worktree := worktreeWithFiles(t, []string{"main.go"})
	steps := agentPlanStepsForFiles(worktree, "Write a program.", []string{"main.go"})
	if steps[0].Kind != agentloop.StepKindPatch ||
		len(steps[0].CompletionTools) != 1 ||
		steps[0].CompletionTools[0] != executor.ToolApplyPatch {
		t.Fatalf("refinement step = %+v, want patch-only", steps[0])
	}
}
