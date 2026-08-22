package agent

import (
	"context"
	"errors"
	"testing"
	"time"

	"codeflux.dev/codeflux/internal/executor"
)

func approvedApplyPatchTool(t *testing.T) ApprovedTool {
	t.Helper()
	var descriptor executor.ToolDescriptor
	for _, candidate := range executor.ToolCatalog() {
		if candidate.Name == executor.ToolApplyPatch {
			descriptor = candidate
			break
		}
	}
	if descriptor.Name == "" {
		t.Fatal("apply-patch descriptor is unavailable")
	}
	return ApprovedTool{
		Descriptor: descriptor,
		Arguments: []ToolArgumentDefinition{
			{Name: "path", Required: true, MaxBytes: 4096},
			{Name: "patch", Required: true, Sensitive: true, MaxBytes: 32 << 10},
		},
		DefaultTimeout: time.Minute,
		MaterialEdit:   true, CreatesCheckpoint: true,
	}
}

// TestLAD034_ValidPatchSurvivesLaterRedundantEditAndAttemptContinues is the
// full-loop reproduction behind LAD-034: the model correctly patches
// account.go, a later round sends an incompatible apply-edit call
// attributed to that already-completed step, and the attempt must not be
// discarded over it. The valid patch stays on disk, the redundant call is
// refused on its own with feedback pointing at the next pending step, and
// the attempt reaches completion.
func TestLAD034_ValidPatchSurvivesLaterRedundantEditAndAttemptContinues(
	t *testing.T,
) {
	harness := newLoopHarness(t)
	harness.input.Plan.Steps = []PlanStep{{
		ID:              "account",
		Kind:            StepKindPatch,
		SummaryRedacted: "Patch the account balance validation",
		State:           StepPending, MaterialEdit: true,
		ValidationRequired: true,
		ExpectedFiles:      []string{"account.go"},
		CompletionTools:    []executor.ToolName{executor.ToolApplyPatch},
	}}
	harness.input.ApprovedTools = []ApprovedTool{
		approvedApplyPatchTool(t), approvedApplyEditTool(t),
	}
	harness.tools.resultFor = func(request executor.ToolRequest) executor.ToolResult {
		return executor.ToolResult{
			RequestID: request.ID, SchemaVersion: executor.ToolSchemaVersion,
			State: "succeeded", ExitCode: 0, Summary: "patch applied",
		}
	}
	patchArguments := `{"path":"account.go","patch":"*** Update File: account.go\n` +
		`@@\n-func Balance() int { return 0 }\n+func Balance() int { return balance }\n"}`
	harness.model.steps = []modelStep{
		// Round 1: the correct call. The step is completed.
		func(_ context.Context, _ ModelInput) (ModelTurn, error) {
			return successfulToolTurn(
				harness.model.identity, newModelRequestID(t),
				"patch-account", executor.ToolApplyPatch,
				patchArguments, "account", false,
			), nil
		},
		// Round 2: a later, redundant call for the same now-complete step,
		// using an incompatible tool. This must be refused on its own --
		// nothing executes -- without discarding round 1's accepted patch.
		func(_ context.Context, input ModelInput) (ModelTurn, error) {
			if input.Plan.Steps[0].State != StepImplemented {
				t.Fatalf(
					"the completed patch was not retained into round 2: %#v",
					input.Plan.Steps[0],
				)
			}
			return successfulToolTurn(
				harness.model.identity, newModelRequestID(t),
				"redundant-edit", executor.ToolApplyEdit,
				`{"path":"account.go","content":"package account"}`,
				"account", false,
			), nil
		},
		// Round 3: the model reads the bounded feedback and moves on.
		func(_ context.Context, input ModelInput) (ModelTurn, error) {
			if len(input.PreviousResults) != 1 ||
				!input.PreviousResults[0].IsError ||
				input.PreviousResults[0].CallID != "redundant-edit" {
				t.Fatalf(
					"the redundant call was not fed back as its own refusal: %#v",
					input.PreviousResults,
				)
			}
			return completionTurn(
				harness.model.identity, newModelRequestID(t),
				CompletionImplementationComplete,
			), nil
		},
	}

	outcome, err := harness.loop.Run(context.Background(), harness.input)
	if err != nil {
		t.Fatalf("the redundant incompatible call discarded the attempt: %v", err)
	}
	if outcome.Kind != OutcomeImplementationComplete {
		t.Fatalf("outcome kind = %v, want %v", outcome.Kind, OutcomeImplementationComplete)
	}
	if outcome.Plan.Steps[0].State != StepImplemented {
		t.Fatalf(
			"the accepted patch did not survive to the final outcome: %v",
			outcome.Plan.Steps[0].State,
		)
	}
	// Only the valid patch call ever reached the executor. The redundant
	// edit was refused before authority, checkpointing, or execution.
	if harness.tools.calls != 1 {
		t.Fatalf("tool executions = %d, want 1 (the redundant call must not "+
			"execute)", harness.tools.calls)
	}
	if len(harness.journal.results) != 1 {
		t.Fatalf("journalled results = %d, want 1", len(harness.journal.results))
	}
	if len(harness.plan.transitions) == 0 ||
		harness.plan.transitions[len(harness.plan.transitions)-1].To != StepImplemented {
		t.Fatalf("plan transitions = %#v", harness.plan.transitions)
	}
}

// TestLAD034_IncompatibleEditAgainstPendingPatchStepStaysFatal is LAD-034's
// other half: without an earlier accepted call for the step, the same
// incompatible tool is not softened. Somewhere has to still refuse a model
// that never completed the step and simply sent the wrong tool.
func TestLAD034_IncompatibleEditAgainstPendingPatchStepStaysFatal(t *testing.T) {
	harness := newLoopHarness(t)
	harness.input.Plan.Steps = []PlanStep{{
		ID:              "account",
		Kind:            StepKindPatch,
		SummaryRedacted: "Patch the account balance validation",
		State:           StepPending, MaterialEdit: true,
		ValidationRequired: true,
		ExpectedFiles:      []string{"account.go"},
		CompletionTools:    []executor.ToolName{executor.ToolApplyPatch},
	}}
	harness.input.ApprovedTools = []ApprovedTool{
		approvedApplyPatchTool(t), approvedApplyEditTool(t),
	}
	harness.model.steps = []modelStep{
		func(_ context.Context, _ ModelInput) (ModelTurn, error) {
			return successfulToolTurn(
				harness.model.identity, newModelRequestID(t),
				"premature-edit", executor.ToolApplyEdit,
				`{"path":"account.go","content":"package account"}`,
				"account", false,
			), nil
		},
	}

	_, err := harness.loop.Run(context.Background(), harness.input)
	if !errors.Is(err, ErrMalformedModelTurn) {
		t.Fatalf(
			"an incompatible call against a step nothing had completed did "+
				"not stay fatal: err=%v", err,
		)
	}
	if harness.tools.calls != 0 {
		t.Fatalf("tool executions = %d, want 0", harness.tools.calls)
	}
}
