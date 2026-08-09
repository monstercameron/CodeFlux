package openaimodel

import (
	"encoding/json"
	"strings"
	"testing"

	"codeflux.dev/codeflux/internal/agent"
)

func TestLAD051GoverningIdealAndTaskGoalRemainSeparate(t *testing.T) {
	if !strings.Contains(systemInstruction, agent.GoverningIdeal) {
		t.Fatal("the working model never receives docs/plan.md's governing ideal")
	}
	goal := "Create a command that prints exactly ok."
	rendered := observationJSON(agent.ModelInput{
		TaskGoal: goal,
		Plan: agent.PlanProjection{Revision: 7, Steps: []agent.PlanStep{
			{ID: "done", State: agent.StepValidated, SummaryRedacted: "Write the library"},
			{ID: "current", State: agent.StepPending, SummaryRedacted: "Write the command"},
			{ID: "later", State: agent.StepPending, SummaryRedacted: "Run the tests"},
		}},
	})
	var document map[string]any
	if err := json.Unmarshal([]byte(rendered), &document); err != nil {
		t.Fatal(err)
	}
	if document["task_goal"] != goal {
		t.Fatalf("task_goal = %v", document["task_goal"])
	}
	if strings.Contains(goal, agent.GoverningIdeal) {
		t.Fatal("the task goal was replaced by the governing ideal")
	}
	if document["approved_plan_revision"] != float64(7) {
		t.Fatalf("approved_plan_revision = %v", document["approved_plan_revision"])
	}
	now, _ := document["what_to_do_now"].(string)
	if !strings.Contains(now, "current") || strings.Contains(now, "Work on done now") ||
		strings.Contains(now, "Work on later now") {
		t.Fatalf("current-step instruction = %q", now)
	}
	steps, _ := document["plan"].([]any)
	first, _ := steps[0].(map[string]any)
	if first["id"] != "done" || first["state"] != string(agent.StepValidated) {
		t.Fatalf("completed step lost its exact state: %v", first)
	}
}
