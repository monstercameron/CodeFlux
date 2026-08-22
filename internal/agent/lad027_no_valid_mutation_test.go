package agent

import (
	"context"
	"testing"

	"codeflux.dev/codeflux/internal/executor"
)

// TestLAD027_AllRejectedMaterialWritesReportNoValidMutationThenRepairSucceeds
// reproduces the clean replay generically: a first attempt whose every
// material write is transactionally rejected must reach OutcomeLimitReached
// with an unchanged worktree and report NoValidMutationAttempt, and a second
// attempt that corrects the write must succeed. Neither a rung nor a
// generated path is named anywhere in this fixture.
func TestLAD027_AllRejectedMaterialWritesReportNoValidMutationThenRepairSucceeds(
	t *testing.T,
) {
	harness := newLoopHarness(t)
	// Two rounds, two invalid writes, nothing left over for the tool-call or
	// identical-failure limits to fire on first -- the loop must run out of
	// rounds, not be cut off some other way, for this to be the LAD-027 case.
	harness.input.Limits.MaximumRounds = 2
	harness.input.Limits.MaximumToolCalls = 2
	harness.input.Limits.MaximumIdenticalFailures = 10
	invalidContent := []string{
		`{"path":"main.go","content":"func("}`,
		`{"path":"main.go","content":"func( still broken"}`,
	}
	harness.tools.resultFor = func(
		request executor.ToolRequest,
	) executor.ToolResult {
		return executor.ToolResult{
			RequestID: request.ID, SchemaVersion: executor.ToolSchemaVersion,
			State: "failed", ExitCode: 1,
			Summary:        "the write was rejected",
			StdoutRedacted: "syntax error: unexpected EOF, nothing was written",
		}
	}
	harness.model.steps = []modelStep{
		func(_ context.Context, _ ModelInput) (ModelTurn, error) {
			return successfulToolTurn(
				harness.model.identity, newModelRequestID(t),
				"edit-1", executor.ToolApplyEdit,
				invalidContent[0], "implementation", false,
			), nil
		},
		func(_ context.Context, input ModelInput) (ModelTurn, error) {
			if len(input.PreviousResults) != 1 || !input.PreviousResults[0].IsError {
				t.Fatalf("second round did not see the first rejection: %#v",
					input.PreviousResults)
			}
			return successfulToolTurn(
				harness.model.identity, newModelRequestID(t),
				"edit-2", executor.ToolApplyEdit,
				invalidContent[1], "implementation", false,
			), nil
		},
	}

	outcome, err := harness.loop.Run(context.Background(), harness.input)
	if err != nil {
		t.Fatal(err)
	}
	if outcome.Kind != OutcomeLimitReached {
		t.Fatalf("outcome kind = %v, want %v", outcome.Kind, OutcomeLimitReached)
	}
	if outcome.MaterialWriteAttempts != 2 || outcome.MaterialWriteSuccesses != 0 {
		t.Fatalf("material write accounting = attempts=%d successes=%d, want 2/0",
			outcome.MaterialWriteAttempts, outcome.MaterialWriteSuccesses)
	}
	if outcome.Plan.Steps[0].State != StepInProgress {
		t.Fatalf(
			"a step whose only calls were rejected must not be marked "+
				"implemented, got %v",
			outcome.Plan.Steps[0].State,
		)
	}
	if !NoValidMutationAttempt(outcome) {
		t.Fatal("an attempt whose every material write was rejected did not " +
			"report NoValidMutationAttempt")
	}

	// The repair: a fresh attempt against the same input, this time landing a
	// valid write. harness.input.Plan is never mutated by Run (it clones the
	// plan internally), so the step starts pending again exactly as a
	// coordinator's next attempt would see it.
	harness.tools.resultFor = nil
	harness.tools.result = executor.ToolResult{
		RequestID: "", SchemaVersion: executor.ToolSchemaVersion,
		State: "succeeded", ExitCode: 0, Summary: "edit applied",
	}
	harness.model.calls = 0
	harness.model.steps = []modelStep{
		func(_ context.Context, input ModelInput) (ModelTurn, error) {
			if len(input.PreviousResults) != 0 {
				t.Fatalf(
					"a fresh attempt must not carry the previous attempt's "+
						"feedback inside the loop itself: %#v",
					input.PreviousResults,
				)
			}
			return successfulToolTurn(
				harness.model.identity, newModelRequestID(t),
				"edit-repair", executor.ToolApplyEdit,
				`{"path":"main.go","content":"package main"}`,
				"implementation", false,
			), nil
		},
		func(_ context.Context, _ ModelInput) (ModelTurn, error) {
			return completionTurn(
				harness.model.identity, newModelRequestID(t),
				CompletionImplementationComplete,
			), nil
		},
	}

	repaired, err := harness.loop.Run(context.Background(), harness.input)
	if err != nil {
		t.Fatal(err)
	}
	if repaired.Kind != OutcomeImplementationComplete {
		t.Fatalf("repaired outcome kind = %v, want %v",
			repaired.Kind, OutcomeImplementationComplete)
	}
	if repaired.MaterialWriteAttempts != 1 || repaired.MaterialWriteSuccesses != 1 {
		t.Fatalf(
			"repaired material write accounting = attempts=%d successes=%d, want 1/1",
			repaired.MaterialWriteAttempts, repaired.MaterialWriteSuccesses,
		)
	}
	if NoValidMutationAttempt(repaired) {
		t.Fatal("a repaired attempt that landed its write was reported as " +
			"NoValidMutationAttempt")
	}
}

// TestLAD027_NoMaterialWriteAttemptDoesNotReportNoValidMutation is the sharp
// contrast the design calls for: an attempt that reaches the round limit
// having never attempted a material write at all -- a run that legitimately
// had nothing to write, not one whose writes were rejected -- must not be
// mistaken for the rejected-write case. There is no rejection to feed back,
// so retrying it the same way would not be retrying with anything new.
func TestLAD027_NoMaterialWriteAttemptDoesNotReportNoValidMutation(t *testing.T) {
	harness := newLoopHarness(t)
	harness.input.Plan.Steps[0].Kind = StepKindInspectDiff
	harness.input.Plan.Steps[0].MaterialEdit = false
	harness.input.Plan.Steps[0].ValidationRequired = false
	harness.input.Plan.Steps[0].ExpectedFiles = nil
	harness.input.Plan.Steps[0].CompletionTools = []executor.ToolName{
		executor.ToolInspectDiff,
	}
	harness.input.ApprovedTools = []ApprovedTool{approvedInspectDiffTool(t)}
	harness.input.Limits.MaximumRounds = 2
	harness.input.Limits.MaximumToolCalls = 2
	harness.input.Limits.MaximumIdenticalFailures = 10
	// The read-only tool fails too: a read that succeeds completes its step
	// on the spot (nothing else is pending), which would end the attempt on
	// OutcomeValidationComplete rather than exercise the round limit this
	// fixture needs. What must be proved is that a round-limited attempt
	// that never touched a material-edit tool is not mistaken for one whose
	// material writes were rejected, and that holds however the read-only
	// calls came out.
	harness.tools.resultFor = func(request executor.ToolRequest) executor.ToolResult {
		return executor.ToolResult{
			RequestID: request.ID, SchemaVersion: executor.ToolSchemaVersion,
			State: "failed", ExitCode: 1, Summary: "diff unavailable",
		}
	}
	look := func(_ context.Context, _ ModelInput) (ModelTurn, error) {
		return successfulToolTurn(
			harness.model.identity, newModelRequestID(t),
			"look-"+newModelRequestID(t).String(), executor.ToolInspectDiff,
			`{}`, "implementation", false,
		), nil
	}
	harness.model.steps = []modelStep{look, look}

	outcome, err := harness.loop.Run(context.Background(), harness.input)
	if err != nil {
		t.Fatal(err)
	}
	if outcome.Kind != OutcomeLimitReached {
		t.Fatalf("outcome kind = %v, want %v", outcome.Kind, OutcomeLimitReached)
	}
	if outcome.MaterialWriteAttempts != 0 {
		t.Fatalf("material write attempts = %d, want 0 for a read-only attempt",
			outcome.MaterialWriteAttempts)
	}
	if NoValidMutationAttempt(outcome) {
		t.Fatal("an attempt that never tried a material write was reported " +
			"as NoValidMutationAttempt; it has no rejection to retry with")
	}
	if retry, recorded := NoValidMutationRetryDecision(outcome, 0, 0); retry ||
		recorded != "" {
		t.Fatalf("a legitimately-nothing-attempted outcome asked to retry: "+
			"retry=%v recorded=%q", retry, recorded)
	}
}

// TestLAD027_RetryCeilingIsBoundedAndRecorded proves the retry has an
// explicit ceiling, per AGENTS.md's ban on unbounded retries, and that
// reaching it is recorded rather than silent.
func TestLAD027_RetryCeilingIsBoundedAndRecorded(t *testing.T) {
	rejected := LoopOutcome{
		Kind:                  OutcomeLimitReached,
		MaterialWriteAttempts: 1, MaterialWriteSuccesses: 0,
	}
	const ceiling = 3
	for consecutive := uint32(0); consecutive < ceiling; consecutive++ {
		retry, recorded := NoValidMutationRetryDecision(rejected, consecutive, ceiling)
		if !retry {
			t.Fatalf("attempt %d of %d refused to retry before the ceiling",
				consecutive+1, ceiling)
		}
		if recorded == "" {
			t.Fatalf("attempt %d recorded no reason for its retry", consecutive+1)
		}
	}
	retry, recorded := NoValidMutationRetryDecision(rejected, ceiling, ceiling)
	if retry {
		t.Fatal("the retry continued past its configured ceiling")
	}
	if recorded == "" {
		t.Fatal("reaching the ceiling was not recorded")
	}
}

// TestLAD027_ZeroCeilingTakesTheDocumentedDefault proves the documented
// fallback rather than silently allowing a zero-value caller to retry
// forever.
func TestLAD027_ZeroCeilingTakesTheDocumentedDefault(t *testing.T) {
	rejected := LoopOutcome{
		Kind:                  OutcomeLimitReached,
		MaterialWriteAttempts: 1, MaterialWriteSuccesses: 0,
	}
	if retry, _ := NoValidMutationRetryDecision(
		rejected, DefaultNoValidMutationRetryCeiling, 0,
	); retry {
		t.Fatal("a zero ceiling did not fall back to the documented default")
	}
}
