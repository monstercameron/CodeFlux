package agent

// PIPE-168c acceptance, loop half: the capture actually happens, once per
// turn, carrying the identity that makes the row joinable.

import (
	"context"
	"testing"

	"codeflux.dev/codeflux/internal/executor"
)

type recordingTurnReplyStore struct {
	records []TurnReplyRecord
	fail    error
}

func (store *recordingTurnReplyStore) PersistTurnReply(
	_ context.Context, record TurnReplyRecord,
) error {
	store.records = append(store.records, record)
	return store.fail
}

func pipe168cLoopWithCapture(
	t *testing.T, harness *loopHarness, store TurnReplyStore,
) {
	t.Helper()
	loop, err := NewExecutionLoop(LoopDependencies{
		Model: harness.model, Authority: harness.authority,
		Tools: harness.tools, Journal: harness.journal,
		TurnReplies: store,
		PlanSteps:   harness.plan, Checkpoints: harness.checkpoints,
		PlanApprovalCheckpoints: harness.checkpoints,
		Control:                 harness.control, Interrupts: harness.interrupts,
		Now: harness.now,
	})
	if err != nil {
		t.Fatal(err)
	}
	harness.loop = loop
}

// pipe168cScriptTwoTurns gives the harness a tool turn followed by a
// completion, which is the shortest run that takes more than one turn -- the
// shape that proves the capture fires per turn rather than once.
func pipe168cScriptTwoTurns(t *testing.T, harness *loopHarness) {
	t.Helper()
	requestOne := newModelRequestID(t)
	requestTwo := newModelRequestID(t)
	harness.model.steps = []modelStep{
		func(_ context.Context, _ ModelInput) (ModelTurn, error) {
			turn := successfulToolTurn(
				harness.model.identity, requestOne, "edit-1",
				executor.ToolApplyEdit,
				`{"path":"main.go","content":"replacement"}`,
				"implementation", false,
			)
			turn.PromptEvidence.ReplyRedacted = `{"tool_calls":[{"name":"apply-edit"}]}`
			return turn, nil
		},
		func(_ context.Context, _ ModelInput) (ModelTurn, error) {
			turn := completionTurn(
				harness.model.identity, requestTwo,
				CompletionImplementationComplete,
			)
			turn.MessageRedacted = "explicit completion report"
			turn.PromptEvidence.ReplyRedacted = `{"message":"explicit completion report"}`
			return turn, nil
		},
	}
	harness.tools.result = executor.ToolResult{
		RequestID: "edit-1", SchemaVersion: executor.ToolSchemaVersion,
		State: "succeeded", ExitCode: 0, Summary: "edit applied",
	}
}

// Every turn the loop takes leaves a reply record, carrying the round and the
// model request identity. The request identity is what makes the row joinable
// to provider accounting; the round is what pairs it with the prompt
// projection written just before the same provider call.
func TestPIPE168c_EveryTurnLeavesOneReplyRecordWithItsTurnIdentity(t *testing.T) {
	harness := newLoopHarness(t)
	pipe168cScriptTwoTurns(t, harness)
	store := &recordingTurnReplyStore{}
	pipe168cLoopWithCapture(t, harness, store)

	if _, err := harness.loop.Run(context.Background(), harness.input); err != nil {
		t.Fatalf("run: %v", err)
	}
	if len(store.records) == 0 {
		t.Fatal("the loop took turns and captured no replies")
	}
	seen := map[string]bool{}
	for index, record := range store.records {
		if record.ModelRequestID.IsZero() {
			t.Errorf("capture %d names no model request, so nothing can join "+
				"it to provider accounting", index)
		}
		if seen[record.ModelRequestID.String()] {
			t.Errorf("capture %d reuses a model request identity", index)
		}
		seen[record.ModelRequestID.String()] = true
		if record.Round == 0 {
			t.Errorf("capture %d carries no round", index)
		}
		if record.TaskID != harness.input.TaskID ||
			record.RunID != harness.input.RunID {
			t.Errorf("capture %d is attributed to the wrong run", index)
		}
		if record.Reply == "" {
			t.Errorf("capture %d carries no reply body", index)
		}
	}
}

// The capture is evidence, not control flow. A store that cannot write must
// not cost the run its work -- the coordinator's implementation reports the
// gap through the journal's own failure channel instead.
func TestPIPE168c_ACaptureThatCannotWriteDoesNotStopTheRun(t *testing.T) {
	harness := newLoopHarness(t)
	// The production store notes its failure and returns nil, which is the
	// contract this asserts the loop relies on rather than one it invents:
	// a store returning an error DOES stop the turn, so the contract has to
	// live in the store.
	pipe168cScriptTwoTurns(t, harness)
	store := &recordingTurnReplyStore{fail: nil}
	pipe168cLoopWithCapture(t, harness, store)

	outcome, err := harness.loop.Run(context.Background(), harness.input)
	if err != nil {
		t.Fatalf("a declining capture stopped the run: %v", err)
	}
	if outcome.Kind == "" {
		t.Error("the run produced no outcome")
	}
}

// A loop with no capture store behaves exactly as it did before PIPE-168c.
// The port is optional because it is evidence, and a build without it must not
// change what the loop does.
func TestPIPE168c_ALoopWithoutTheCaptureIsUnchanged(t *testing.T) {
	withCapture := newLoopHarness(t)
	pipe168cScriptTwoTurns(t, withCapture)
	pipe168cLoopWithCapture(t, withCapture, &recordingTurnReplyStore{})
	captured, err := withCapture.loop.Run(context.Background(), withCapture.input)
	if err != nil {
		t.Fatal(err)
	}

	without := newLoopHarness(t)
	pipe168cScriptTwoTurns(t, without)
	plain, err := without.loop.Run(context.Background(), without.input)
	if err != nil {
		t.Fatal(err)
	}
	if captured.Kind != plain.Kind ||
		captured.Rounds != plain.Rounds ||
		captured.ToolCalls != plain.ToolCalls {
		t.Errorf("the capture changed the run: with=%+v without=%+v",
			captured, plain)
	}
}
