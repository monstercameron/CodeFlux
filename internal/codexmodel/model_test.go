package codexmodel

import (
	"context"
	"encoding/json"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"codeflux.dev/codeflux/internal/agent"
	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/executor"
	"codeflux.dev/codeflux/internal/providers"
)

func TestWorkingSchemaRestrictsToolsToCodeFluxDeclarations(t *testing.T) {
	schema, structured, err := outputSchema(agent.ModelInput{
		ApprovedTools: []providers.ToolDeclaration{{
			Name:        "apply-patch",
			InputSchema: json.RawMessage(`{"type":"object","additionalProperties":false,"properties":{"path":{"type":"string"}},"required":["path"]}`),
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if structured || !json.Valid(schema) {
		t.Fatalf("working schema structured=%v schema=%s", structured, schema)
	}
	if !strings.Contains(string(schema), `"const":"apply-patch"`) ||
		!strings.Contains(string(schema), `"arguments":{"additionalProperties":false`) ||
		!strings.Contains(string(schema), `"additionalProperties":false`) {
		t.Fatalf("working schema does not close the tool decision: %s", schema)
	}
}

func TestStructuredOutputPassesThroughWithoutInventingAnotherContract(t *testing.T) {
	wanted := json.RawMessage(`{"type":"object","additionalProperties":false,"properties":{"answer":{"type":"string"}},"required":["answer"]}`)
	schema, structured, err := outputSchema(agent.ModelInput{
		StructuredOutput: &providers.StructuredOutputRequirement{Schema: wanted},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !structured || string(schema) != string(wanted) {
		t.Fatalf("structured=%v schema=%s", structured, schema)
	}
}

func TestWorkingDecisionBindsAPathScopedToolToItsPlanStep(t *testing.T) {
	model := &Model{identity: providers.ModelIdentity{Model: "test"}}
	requestID, err := domain.NewModelRequestID()
	if err != nil {
		t.Fatal(err)
	}
	input := agent.ModelInput{Plan: agent.PlanProjection{Steps: []agent.PlanStep{{
		ID: "source-step", State: agent.StepPending,
		ExpectedFiles:   []string{"main.go"},
		CompletionTools: []executor.ToolName{executor.ToolApplyPatch},
	}}}}
	// Even a non-schema reply that attempts to claim another step cannot
	// override CodeFlux's deterministic path/tool binding.
	reply := []byte(`{"message_redacted":"patch it","tool_calls":[{"name":"apply-patch","arguments":{"path":"main.go","patch":"x"},"plan_step_id":"wrong-step"}]}`)
	turn, err := model.decodeWorkingTurn(requestID, input, reply, providers.Usage{})
	if err != nil {
		t.Fatal(err)
	}
	if len(turn.ToolCalls) != 1 || turn.ToolCalls[0].PlanStepID != "source-step" {
		t.Fatalf("tool calls = %+v", turn.ToolCalls)
	}
	if got := string(turn.ToolCalls[0].Call.Arguments); !strings.Contains(got, `"main.go"`) {
		t.Fatalf("arguments = %s", got)
	}
}

func TestUsageComesFromCompletedCodexEvent(t *testing.T) {
	usage, completed := usageFromJSONL([]byte(strings.Join([]string{
		`{"type":"turn.started"}`,
		`{"type":"turn.completed","usage":{"input_tokens":120,"cached_input_tokens":80,"output_tokens":14}}`,
	}, "\n")))
	if !completed || !usage.Known || usage.Source != providers.UsageSourceProvider ||
		usage.InputTokens != 120 || usage.CachedInputTokens != 80 || usage.OutputTokens != 14 {
		t.Fatalf("completed=%v usage=%+v", completed, usage)
	}
}

func TestChildEnvironmentCannotFallBackToAPIKeyAuthentication(t *testing.T) {
	filtered := environmentWithoutAPIKeys([]string{
		"PATH=kept", "OPENAI_API_KEY=removed", "OpenAI_Key=removed",
		"CODEX_API_KEY=removed", "CODEX_HOME=kept",
	})
	if !slices.Equal(filtered, []string{"PATH=kept", "CODEX_HOME=kept"}) {
		t.Fatalf("filtered environment = %#v", filtered)
	}
}

func TestCodexLoginTransportLive(t *testing.T) {
	if os.Getenv("CODEFLUX_CODEX_LIVE") != "1" {
		t.Skip("set CODEFLUX_CODEX_LIVE=1 to exercise the signed-in Codex CLI")
	}
	model, err := New(Options{
		Model: "gpt-5.6-luna", Effort: "low", Timeout: 2 * time.Minute,
	})
	if err != nil {
		t.Fatal(err)
	}
	turn, err := model.ObserveThink(context.Background(), agent.ModelInput{
		TaskGoal: "No repository changes are needed. Say CODEFLUX_CODEX_AUTH_OK and finish.",
	})
	if err != nil {
		t.Fatal(err)
	}
	if turn.Completion != agent.CompletionImplementationComplete ||
		!strings.Contains(turn.MessageRedacted, "CODEFLUX_CODEX_AUTH_OK") ||
		!turn.Usage.Known || !turn.Cost.Known || turn.Cost.Numerator != 0 {
		t.Fatalf("live Codex turn = %+v", turn)
	}
}

func TestCodexLoginTransportLiveToolCall(t *testing.T) {
	if os.Getenv("CODEFLUX_CODEX_LIVE") != "1" {
		t.Skip("set CODEFLUX_CODEX_LIVE=1 to exercise a schema-typed tool decision")
	}
	model, err := New(Options{
		Model: "gpt-5.6-luna", Effort: "low", Timeout: 2 * time.Minute,
	})
	if err != nil {
		t.Fatal(err)
	}
	turn, err := model.ObserveThink(context.Background(), agent.ModelInput{
		TaskGoal: "Propose the approved read-file tool for main.go now.",
		Plan: agent.PlanProjection{Steps: []agent.PlanStep{{
			ID: "read-main", State: agent.StepPending,
			ExpectedFiles:   []string{"main.go"},
			CompletionTools: []executor.ToolName{executor.ToolReadFile},
		}}},
		ApprovedTools: []providers.ToolDeclaration{{
			Name:        string(executor.ToolReadFile),
			InputSchema: json.RawMessage(`{"type":"object","additionalProperties":false,"properties":{"path":{"type":"string"}},"required":["path"]}`),
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(turn.ToolCalls) != 1 || turn.ToolCalls[0].Call.Name != "read-file" ||
		turn.ToolCalls[0].PlanStepID != "read-main" ||
		string(turn.ToolCalls[0].Call.Arguments) != `{"path":"main.go"}` {
		t.Fatalf("live Codex tool decision = %+v", turn)
	}
}
