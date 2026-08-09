package coordinator

import (
	"testing"
	"time"

	agentloop "codeflux.dev/codeflux/internal/agent"
	"codeflux.dev/codeflux/internal/executor"
)

func TestLAD040_TestToolUsesTheRunSuiteBudget(t *testing.T) {
	const budget = 17 * time.Second
	tool, present := approvedToolNamed(
		agentApprovedTools(true, budget), executor.ToolTest)
	if !present {
		t.Fatal("a changed round was not offered the test tool")
	}
	if tool.DefaultTimeout != budget {
		t.Fatalf("test timeout = %s, want suite budget %s",
			tool.DefaultTimeout, budget)
	}
}

func TestLAD040_UnchangedRoundStillWithholdsTheTestTool(t *testing.T) {
	if _, present := approvedToolNamed(
		agentApprovedTools(false, 17*time.Second), executor.ToolTest,
	); present {
		t.Fatal("an unchanged round was offered the test tool")
	}
}

func approvedToolNamed(
	tools []agentloop.ApprovedTool, name executor.ToolName,
) (agentloop.ApprovedTool, bool) {
	for _, tool := range tools {
		if tool.Descriptor.Name == name {
			return tool, true
		}
	}
	return agentloop.ApprovedTool{}, false
}
