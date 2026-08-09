package agent

import (
	"testing"

	"codeflux.dev/codeflux/internal/executor"
)

func TestLAD034_PendingPatchStillRejectsEdit(t *testing.T) {
	step := PlanStep{
		ID: "patch", Kind: StepKindPatch, MaterialEdit: true,
		CompletionTools: []executor.ToolName{executor.ToolApplyPatch},
	}
	tool := ApprovedTool{
		Descriptor:   executor.ToolDescriptor{Name: executor.ToolApplyEdit},
		MaterialEdit: true, CreatesCheckpoint: true,
	}
	if err := validateToolStepCompatibility(step, tool); err == nil {
		t.Fatal("a pending patch accepted an incompatible whole-file edit")
	}
}

func TestLAD034_CompletedStepStateRemainsExecutableForValidRefinement(t *testing.T) {
	if !StepMayAcceptAnotherCall(StepImplemented) {
		t.Fatal("a completed step no longer accepts a later compatible refinement")
	}
}

func TestLAD034_OnlyAnEarlierSuccessInTheSameTurnSoftensTheMismatch(t *testing.T) {
	completed := map[string]bool{"patched": true}
	if !completedStepIncompatibleCallIsFeedback(completed, "patched") {
		t.Fatal("a redundant incompatible call after a successful patch stayed fatal")
	}
	if completedStepIncompatibleCallIsFeedback(completed, "pending") {
		t.Fatal("an incompatible call against a pending step was softened")
	}
}
