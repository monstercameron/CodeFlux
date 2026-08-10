package openaimodel

import (
	"encoding/json"
	"testing"

	"codeflux.dev/codeflux/internal/agent"
	"codeflux.dev/codeflux/internal/executor"
)

func TestExactPathCanReuseAClaimedStepInOneTurn(t *testing.T) {
	input := agent.ModelInput{Plan: agent.PlanProjection{Steps: []agent.PlanStep{{
		ID: "lru-source", State: agent.StepImplemented,
		CompletionTools: []executor.ToolName{executor.ToolApplyPatch},
		ExpectedFiles:   []string{"internal/lru/lru.go"},
	}}}}
	claimed := map[string]bool{"lru-source": true}
	if got := planStepFor(input, "apply-patch",
		json.RawMessage(`{"path":"internal/lru/lru.go"}`), claimed); got != "lru-source" {
		t.Fatalf("second exact-path patch bound to %q", got)
	}
	if got := planStepFor(input, "apply-patch", json.RawMessage(`{}`), claimed); got != "" {
		t.Fatalf("pathless call reused claimed step %q", got)
	}
}
