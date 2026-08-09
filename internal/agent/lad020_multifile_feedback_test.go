package agent

import (
	"context"
	"strings"
	"testing"
	"time"

	"codeflux.dev/codeflux/internal/executor"
)

func TestLAD020_MultiFilePatchRefusalNamesTheExactSeparateCalls(t *testing.T) {
	plan := PlanProjection{Steps: []PlanStep{
		{
			ID: "production", Kind: StepKindPatch, State: StepImplemented,
			ExpectedFiles:   []string{"core.go"},
			CompletionTools: []executor.ToolName{executor.ToolApplyPatch},
		},
		{
			ID: "tests", Kind: StepKindPatch, State: StepImplemented,
			ExpectedFiles:   []string{"core_test.go"},
			CompletionTools: []executor.ToolName{executor.ToolApplyPatch},
		},
	}}
	result := executor.ToolResult{
		State: "failed",
		StdoutRedacted: "this patch changes more than one file: core.go and " +
			"core_test.go. Send one apply-patch call per file",
	}
	got := contextualizePatchFailure(
		result, executor.ToolApplyPatch, plan.Steps[0], plan,
	).StdoutRedacted
	for _, wanted := range []string{
		"Nothing was written",
		"plan step production, which owns only core.go",
		"path and sole file header are core.go",
		"tests for core_test.go",
	} {
		if !strings.Contains(got, wanted) {
			t.Errorf("contextual refusal lacks %q:\n%s", wanted, got)
		}
	}
}

func TestLAD020_OtherPatchFailuresAreNotRelabelled(t *testing.T) {
	result := executor.ToolResult{State: "failed", StdoutRedacted: "hunk does not match"}
	step := PlanStep{ID: "production", ExpectedFiles: []string{"core.go"}}
	got := contextualizePatchFailure(
		result, executor.ToolApplyPatch, step, PlanProjection{Steps: []PlanStep{step}},
	)
	if got.StdoutRedacted != result.StdoutRedacted {
		t.Fatalf("ordinary patch failure changed from %q to %q",
			result.StdoutRedacted, got.StdoutRedacted)
	}
}

func TestLAD020_MultiFileCorrectionSurvivesAnInterveningSuccess(t *testing.T) {
	previous := []ToolFeedback{{
		CallID: "source-patch", Tool: string(executor.ToolApplyPatch),
		State: "succeeded", StdoutRedacted: "patched core.go",
	}}
	got := feedbackForObservation(previous, true)
	if len(got) != 2 {
		t.Fatalf("observation has %d result(s), want the success and sticky protocol correction: %+v", len(got), got)
	}
	if got[0].CallID != "source-patch" || got[0].IsError {
		t.Fatalf("ordinary last-round result was not preserved: %+v", got[0])
	}
	for _, wanted := range []string{
		"every remaining apply-patch call",
		"exactly one file",
		"Never combine source and test changes",
	} {
		if !strings.Contains(got[1].StdoutRedacted, wanted) {
			t.Errorf("sticky correction lacks %q:\n%s", wanted, got[1].StdoutRedacted)
		}
	}
}

func TestLAD020_ImmediateMultiFileRefusalIsNotDuplicated(t *testing.T) {
	previous := []ToolFeedback{{
		Tool: string(executor.ToolApplyPatch), State: "failed", IsError: true,
		StdoutRedacted: "this patch changes more than one file: core.go and core_test.go",
	}}
	got := feedbackForObservation(previous, true)
	if len(got) != 1 {
		t.Fatalf("immediate refusal was duplicated: %+v", got)
	}
}

func TestLAD020_OrdinaryRoundsDoNotAcquireProtocolNoise(t *testing.T) {
	previous := []ToolFeedback{{
		CallID: "test-1", Tool: string(executor.ToolTest),
		State: "succeeded", StdoutRedacted: "ok",
	}}
	got := feedbackForObservation(previous, false)
	if len(got) != 1 || got[0].CallID != "test-1" {
		t.Fatalf("ordinary feedback changed: %+v", got)
	}
}

func TestLAD046_DifferentMalformedHunksForOneFileHitTheBound(t *testing.T) {
	var streak patchRepairFailureStreak
	failures := []string{
		"hunk 1 does not match anything in core_test.go",
		"hunk 2 matches 14 places in core_test.go",
		"hunk 3 carries no context",
	}
	for index, failure := range failures {
		stop := streak.observe(
			executor.ToolApplyPatch, "core_test.go",
			executor.ToolResult{State: "failed", StdoutRedacted: failure},
		)
		if stop != (index == len(failures)-1) {
			t.Fatalf("failure %d stop=%t, want %t", index+1, stop, index == len(failures)-1)
		}
	}
}

func TestLAD046_RecoveryDifferentFileAndExecutionFailureResetTheStreak(t *testing.T) {
	shapeFailure := executor.ToolResult{
		State: "failed", StdoutRedacted: "hunk 1 does not match anything in a.go",
	}
	for name, reset := range map[string]struct {
		tool   executor.ToolName
		path   string
		result executor.ToolResult
	}{
		"successful patch": {
			tool: executor.ToolApplyPatch, path: "a.go",
			result: executor.ToolResult{State: "succeeded"},
		},
		"different file": {
			tool: executor.ToolApplyPatch, path: "b.go", result: shapeFailure,
		},
		"ordinary command failure": {
			tool: executor.ToolTest, path: "a.go",
			result: executor.ToolResult{State: "failed", StdoutRedacted: "tests failed"},
		},
		"timed out patch": {
			tool: executor.ToolApplyPatch, path: "a.go",
			result: executor.ToolResult{State: "failed", TimedOut: true, StdoutRedacted: shapeFailure.StdoutRedacted},
		},
	} {
		t.Run(name, func(t *testing.T) {
			var streak patchRepairFailureStreak
			for range 2 {
				if streak.observe(executor.ToolApplyPatch, "a.go", shapeFailure) {
					t.Fatal("streak stopped before its bound")
				}
			}
			if streak.observe(reset.tool, reset.path, reset.result) {
				t.Fatal("reset observation stopped the attempt")
			}
			if streak.observe(executor.ToolApplyPatch, "a.go", shapeFailure) {
				t.Fatal("one failure after reset retained the prior streak")
			}
		})
	}
}

func TestLAD046_ExecutionLoopYieldsAfterThreeDifferentMalformedHunks(t *testing.T) {
	harness := newLoopHarness(t)
	harness.input.Plan.Steps = []PlanStep{{
		ID: "tests", Kind: StepKindPatch, State: StepImplemented,
		SummaryRedacted: "Repair the direct tests",
		MaterialEdit:    true, ValidationRequired: true,
		ExpectedFiles:   []string{"core_test.go"},
		CompletionTools: []executor.ToolName{executor.ToolApplyPatch},
	}}
	var descriptor executor.ToolDescriptor
	for _, candidate := range executor.ToolCatalog() {
		if candidate.Name == executor.ToolApplyPatch {
			descriptor = candidate
			break
		}
	}
	harness.input.ApprovedTools = []ApprovedTool{{
		Descriptor: descriptor,
		Arguments: []ToolArgumentDefinition{
			{Name: "path", Required: true, MaxBytes: 4096},
			{Name: "patch", Required: true, MaxBytes: 32 << 10},
		},
		DefaultTimeout: time.Minute,
		MaterialEdit:   true, CreatesCheckpoint: true,
	}}
	harness.input.RepositoryContext[0].Path = "core_test.go"
	for index := range 3 {
		index := index
		harness.model.steps = append(harness.model.steps,
			func(_ context.Context, _ ModelInput) (ModelTurn, error) {
				arguments := `{"path":"core_test.go","patch":"*** Begin Patch\n*** Update File: core_test.go\n@@\n-old` +
					string(rune('1'+index)) + `\n+new\n*** End Patch"}`
				return successfulToolTurn(
					harness.model.identity, newModelRequestID(t),
					"patch-"+string(rune('1'+index)),
					executor.ToolApplyPatch, arguments, "tests", false,
				), nil
			},
		)
	}
	failures := []string{
		"hunk 1 does not match anything in core_test.go",
		"hunk 2 matches 14 places in core_test.go",
		"hunk 3 carries no context",
	}
	harness.tools.resultFor = func(request executor.ToolRequest) executor.ToolResult {
		index := harness.tools.calls - 1
		return executor.ToolResult{
			RequestID: request.ID, SchemaVersion: executor.ToolSchemaVersion,
			State: "failed", StdoutRedacted: failures[index],
		}
	}

	outcome, err := harness.loop.Run(t.Context(), harness.input)
	if err != nil {
		t.Fatal(err)
	}
	if outcome.Kind != OutcomeLimitReached || outcome.Rounds != 3 ||
		outcome.ToolCalls != 3 ||
		!strings.Contains(outcome.Reason, "patch-shape failures") {
		t.Fatalf("outcome = %+v", outcome)
	}
}
