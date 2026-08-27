package runmonitor

import (
	"strings"
	"testing"
	"time"

	"codeflux.dev/codeflux/web/frontend/design"
	"codeflux.dev/codeflux/web/frontend/primitives"
	"github.com/monstercameron/GoWebComponents/v5/ui"
)

// PIPE-160c. Rung transitions on the wire.
//
// Escalation was invisible until somebody read a run report: the monitor
// could show that an attempt died but not that the harness had moved to a
// stronger model because of it, which is the single most consequential thing
// a ladder run does.

// TestRungTransitionReducesIntoTheMovementLog fixes what a rung transition
// carries. FromTo is the vocabulary the Transition type already reserved for
// exactly this, so a rung move reads as one movement in the same log as
// everything else rather than as a parallel history.
func TestRungTransitionReducesIntoTheMovementLog(t *testing.T) {
	at := time.Date(2026, 8, 27, 6, 0, 0, 0, time.UTC)
	monitor := Reduce(NewMonitor(), Update{
		Kind: UpdateRungTransition,
		Rung: RungTransition{
			At:                  at,
			Attempt:             8,
			Gate:                "plan-incomplete",
			From:                "gpt-5.6-luna:low",
			To:                  "gpt-5.6-terra:low",
			Outcome:             "escalated",
			RepeatCount:         3,
			EscalationThreshold: 3,
			RoutingActor:        "mechanical",
			ShadowKnown:         true,
			ShadowAgreed:        true,
			Ref:                 "episode_attempt_transitions#3",
		},
	})
	if len(monitor.Transitions) != 1 {
		t.Fatalf("transitions = %d, want 1", len(monitor.Transitions))
	}
	movement := monitor.Transitions[0]
	if movement.Kind != TransitionRung {
		t.Fatalf("kind = %q, want %q", movement.Kind, TransitionRung)
	}
	if movement.FromTo != [2]string{"gpt-5.6-luna:low", "gpt-5.6-terra:low"} {
		t.Fatalf("from/to = %v", movement.FromTo)
	}
	if movement.Gate != "plan-incomplete" || movement.Attempt != 8 {
		t.Fatalf("movement = %+v", movement)
	}
	if movement.Rung.Outcome != "escalated" || movement.Rung.RepeatCount != 3 {
		t.Fatalf("rung detail = %+v", movement.Rung)
	}
}

// TestRungTransitionsDedupeByRef is the redelivery discipline.
//
// These do not arrive on the session stream, so they carry no sequence
// number; the durable row handle is their identity instead. A watcher
// re-reading the table after a reconnect, or simply polling again before its
// watermark advanced, must not turn one escalation into two.
func TestRungTransitionsDedupeByRef(t *testing.T) {
	transition := RungTransition{
		Attempt: 8, Gate: "plan-incomplete",
		From: "a", To: "b", Outcome: "escalated",
		Ref: "episode_attempt_transitions#3",
	}
	monitor := Reduce(NewMonitor(), Update{Kind: UpdateRungTransition, Rung: transition})
	monitor = Reduce(monitor, Update{Kind: UpdateRungTransition, Rung: transition})
	if len(monitor.Transitions) != 1 {
		t.Fatalf("a redelivered rung transition was logged twice: %d entries", len(monitor.Transitions))
	}
	second := transition
	second.Ref = "episode_attempt_transitions#4"
	monitor = Reduce(monitor, Update{Kind: UpdateRungTransition, Rung: second})
	if len(monitor.Transitions) != 2 {
		t.Fatalf("a genuinely new transition was absorbed: %d entries", len(monitor.Transitions))
	}
}

// TestARungTransitionWithNoRefIsStillLogged: a producer that cannot supply a
// handle is not a reason to drop the movement. Dedup is a defence against
// redelivery, not an admission requirement.
func TestARungTransitionWithNoRefIsStillLogged(t *testing.T) {
	monitor := NewMonitor()
	for range 2 {
		monitor = Reduce(monitor, Update{
			Kind: UpdateRungTransition,
			Rung: RungTransition{From: "a", To: "b", Outcome: "escalated"},
		})
	}
	if len(monitor.Transitions) != 2 {
		t.Fatalf("unreferenced transitions = %d, want both logged", len(monitor.Transitions))
	}
}

// TestCurrentRungTracksTheLatestDestination gives the surface a headline: the
// rung the run is on NOW, which is what an operator checking in wants before
// they read any history.
func TestCurrentRungTracksTheLatestDestination(t *testing.T) {
	monitor := NewMonitor()
	monitor = Reduce(monitor, Update{Kind: UpdateRungTransition, Rung: RungTransition{
		From: "luna", To: "terra", Outcome: "escalated", Ref: "episode_attempt_transitions#1",
	}})
	monitor = Reduce(monitor, Update{Kind: UpdateRungTransition, Rung: RungTransition{
		From: "terra", To: "sol", Outcome: "escalated", Ref: "episode_attempt_transitions#2",
	}})
	if monitor.CurrentRung != "sol" {
		t.Fatalf("current rung = %q, want sol", monitor.CurrentRung)
	}
	if monitor.Escalations != 2 {
		t.Fatalf("escalations = %d, want 2", monitor.Escalations)
	}
}

// TestASendBackIsNotCountedAsAnEscalation: a sent-back attempt stays on its
// rung. Counting it as an escalation would report a run as climbing the
// ladder when it is looping in place, which is the opposite diagnosis.
func TestASendBackIsNotCountedAsAnEscalation(t *testing.T) {
	monitor := Reduce(NewMonitor(), Update{
		Kind: UpdateRungTransition,
		Rung: RungTransition{
			From: "luna", To: "luna", Outcome: "sent-back",
			Ref: "episode_attempt_transitions#1",
		},
	})
	if monitor.Escalations != 0 {
		t.Fatalf("escalations = %d, want 0 for a send-back", monitor.Escalations)
	}
	if monitor.CurrentRung != "luna" {
		t.Fatalf("current rung = %q, want luna", monitor.CurrentRung)
	}
}

// TestRungTransitionRendersLiveInTheMovementLog is the ticket's own success
// condition: the router panel renders escalation as it lands, not after the
// fact.
func TestRungTransitionRendersLiveInTheMovementLog(t *testing.T) {
	mode := primitives.Mode{Theme: design.ThemeDark, Density: design.DensityComfortable}
	monitor := Reduce(NewMonitor(), Update{
		Kind: UpdateRungTransition,
		Rung: RungTransition{
			At:      time.Date(2026, 8, 27, 6, 0, 0, 0, time.UTC),
			Attempt: 8, Gate: "plan-incomplete",
			From: "gpt-5.6-luna:low", To: "gpt-5.6-terra:low",
			Outcome: "escalated", RepeatCount: 3, EscalationThreshold: 3,
			ShadowKnown: true, ShadowAgreed: false,
			ShadowRecommendation: "gpt-5.6-sol:low",
			Ref:                  "episode_attempt_transitions#3",
		},
	})
	output, err := ui.RenderToString(RunMonitorCard(Props{
		Mode: mode, State: Ready, Monitor: monitor,
	}))
	if err != nil {
		t.Fatal(err)
	}
	for _, required := range []string{
		"escalated",
		"gpt-5.6-luna:low", "gpt-5.6-terra:low",
		"plan-incomplete",
		"repeat 3 of 3",
		"shadow router disagreed",
		"episode_attempt_transitions#3",
		`data-component="run-monitor-router"`,
		"on gpt-5.6-terra:low",
	} {
		if !strings.Contains(output, required) {
			t.Fatalf("rung transition surface is missing %q", required)
		}
	}
}

// TestAnUnobservedShadowRouterSaysNothingRatherThanAgreeing: the shadow
// router is not consulted on every transition, and rendering an absent
// observation as agreement would manufacture evidence that the live policy
// was independently confirmed.
func TestAnUnobservedShadowRouterSaysNothingRatherThanAgreeing(t *testing.T) {
	mode := primitives.Mode{Theme: design.ThemeDark, Density: design.DensityComfortable}
	monitor := Reduce(NewMonitor(), Update{
		Kind: UpdateRungTransition,
		Rung: RungTransition{
			From: "luna", To: "terra", Outcome: "escalated",
			ShadowKnown: false,
			Ref:         "episode_attempt_transitions#1",
		},
	})
	output, err := ui.RenderToString(RunMonitorCard(Props{Mode: mode, State: Ready, Monitor: monitor}))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(output, "shadow router agreed") || strings.Contains(output, "shadow router disagreed") {
		t.Fatal("an unobserved shadow router was rendered as a verdict")
	}
}

// TestRouterPanelIsAbsentUntilTheRunHasMoved: a run that has not changed rung
// has no router story, and an empty panel reading "on (unknown)" is noise.
func TestRouterPanelIsAbsentUntilTheRunHasMoved(t *testing.T) {
	mode := primitives.Mode{Theme: design.ThemeDark, Density: design.DensityComfortable}
	output, err := ui.RenderToString(RunMonitorCard(Props{
		Mode: mode, State: Ready, Monitor: NewMonitor(),
	}))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(output, `data-component="run-monitor-router"`) {
		t.Fatal("the router panel rendered for a run that has not moved rung")
	}
}
