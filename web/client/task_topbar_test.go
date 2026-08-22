package main

import (
	"testing"

	"codeflux.dev/codeflux/internal/domain"
	frontendstate "codeflux.dev/codeflux/web/frontend/state"
	"codeflux.dev/codeflux/web/frontend/taskcontrols"
)

func TestTaskControlsTopBarPreservesAuthoritativeKnownAndUnknownFacts(t *testing.T) {
	p50, _ := domain.NewMoney("USD", 25)
	p90, _ := domain.NewMoney("USD", 40)
	actual, _ := domain.NewMoney("USD", 18)
	hard, _ := domain.NewMoney("USD", 100)
	remaining, _ := domain.NewMoney("USD", 82)
	warning, _ := domain.NewMoney("USD", 75)
	controls := taskcontrols.Props{
		TaskState: domain.TaskStatePaused,
		Selection: taskcontrols.SelectionView{Provider: "openai", Model: "gpt-5.6-sol", Effort: "high"},
		Forecast:  taskcontrols.ForecastView{Range: domain.ForecastRange{CostKnown: true, CostP50: p50, CostP90: p90}},
		Usage: taskcontrols.UsageView{
			Tokens: domain.TokenUsage{Known: true, Input: 100, Output: 50},
			Cost:   taskcontrols.ActualCostView{Known: true, Value: actual, PricingSnapshot: "price-17"},
		},
		Budget: taskcontrols.BudgetView{
			HardLimitKnown: true, HardLimit: hard, RemainingKnown: true, Remaining: remaining,
			WarningThresholdKnown: true, WarningThreshold: warning, WarningReached: true,
		},
		OnResume: func() {}, OnStop: func() {},
	}
	got := taskControlsTopBar(frontendstate.TopBarView{}, controls)
	for name, value := range map[string]string{
		"provider": got.Provider, "model": got.Model, "effort": got.Effort,
		"forecast": got.ForecastCost, "tokens": got.ActualTokens, "cost": got.ActualCost,
		"pricing": got.PricingSnapshot, "hard": got.HardBudget,
		"remaining": got.RemainingBudget, "warning": got.BudgetWarning,
	} {
		if value == "" || value == "Unknown" {
			t.Errorf("%s = %q", name, value)
		}
	}
	if !got.CanPause || !got.CanStop || got.TaskState != "paused" {
		t.Fatalf("top bar actions/state = %#v", got)
	}

	unknown := taskControlsTopBar(frontendstate.TopBarView{}, taskcontrols.Props{})
	for name, value := range map[string]string{
		"provider": unknown.Provider, "model": unknown.Model, "forecast": unknown.ForecastCost,
		"tokens": unknown.ActualTokens, "cost": unknown.ActualCost,
		"pricing": unknown.PricingSnapshot, "remaining": unknown.RemainingBudget,
	} {
		if value != "Unknown" {
			t.Errorf("unknown %s = %q", name, value)
		}
	}
}

// TestREPO041b_TaskTitleSurvivesTaskControlsResourceNotReady reproduces the
// selection-lost-on-resize defect at the view-model level. A viewport change
// does not touch the selected thread or its transcript, both of which are
// read from their own resources, but it can leave `useSelectedTaskControls`'s
// `fetch.UseResource` reporting not-ready for a render or two -- a refetch
// mid-flight, or a loader call made while `projectionReady` had not yet
// caught up. Before this fix, TaskTitle was written only inside the
// `controls != nil` branch of the top bar composition, so any such render
// reverted the header to the empty string -- which the shell renders as
// "No task yet" -- even though a real thread stayed selected throughout and
// the transcript kept rendering it. composeTaskTopBar must set TaskTitle from
// the thread unconditionally so the header cannot desync from the resource
// the transcript already trusts.
func TestREPO041b_TaskTitleSurvivesTaskControlsResourceNotReady(t *testing.T) {
	const threadTitle = "Fix the pricing snapshot regression"
	ready := taskcontrols.Props{TaskState: domain.TaskStateRunning}

	t.Run("controls ready", func(t *testing.T) {
		got := composeTaskTopBar(frontendstate.TopBarView{}, threadTitle, &ready)
		if got.TaskTitle != threadTitle {
			t.Fatalf("TaskTitle = %q, want %q", got.TaskTitle, threadTitle)
		}
	})

	t.Run("controls resource not ready mid-resize", func(t *testing.T) {
		// This is the exact shape of a render caught between a resize-driven
		// re-render and the task-controls resource resolving: the thread
		// selection (and so the transcript) is fully populated, but the
		// resource this render composed the rest of the top bar from has not
		// answered yet, so the caller has nothing to pass but nil.
		got := composeTaskTopBar(frontendstate.TopBarView{}, threadTitle, nil)
		if got.TaskTitle != threadTitle {
			t.Fatalf("TaskTitle = %q, want %q (selection and transcript were never lost)", got.TaskTitle, threadTitle)
		}
	})

	t.Run("nothing selected still reads as no task yet", func(t *testing.T) {
		got := composeTaskTopBar(frontendstate.TopBarView{}, "", nil)
		if got.TaskTitle != "" {
			t.Fatalf("TaskTitle = %q, want empty so the shell's fallback renders \"No task yet\"", got.TaskTitle)
		}
	})
}
