package shell

import (
	"strings"
	"testing"

	"codeflux.dev/codeflux/web/frontend/design"
	"codeflux.dev/codeflux/web/frontend/primitives"
	"codeflux.dev/codeflux/web/frontend/state"
	"github.com/monstercameron/GoWebComponents/v5/ui"
)

// TestTheModelGroupIsOmittedWhenNothingIsMeasured is the header defect a route
// sweep found: /projects, /repositories, /settings and /code each drew
// "MODEL · UNKNOWN / Unknown · Unknown", and on the settings page that sat
// inches above the real configured model -- one page contradicting itself.
//
// Two separate mistakes produced it, and both are pinned here. The group was
// gated on TaskState alone, which is non-empty on routes carrying no task; and
// the gate was the `hidden` attribute, which cannot hide an element whose class
// sets `display: flex` -- `hidden` is a user-agent rule and the class is an
// author rule, so the author rule wins and the group was drawn regardless.
func TestTheModelGroupIsOmittedWhenNothingIsMeasured(t *testing.T) {
	rendered := renderApplicationBar(t, state.TopBarView{
		Repository: "engine/repo", Branch: "main", WorktreeStatus: "clean",
		// A task exists, so the old gate would pass...
		TaskState: "recovery-required",
		// ...and every instrument reports nothing.
		Provider: "Unknown", Model: "Unknown", Effort: "Unknown",
	})
	if strings.Contains(rendered, "Model ·") {
		t.Fatalf("the model group was drawn with nothing to report:\n%s", rendered)
	}
	if strings.Contains(strings.ToLower(rendered), "unknown · unknown") {
		t.Fatalf("the header renders a row of Unknowns:\n%s", rendered)
	}
	// The facts that ARE known still render, because they are what the header
	// is for.
	for _, expected := range []string{"engine/repo", "main", "clean"} {
		if !strings.Contains(rendered, expected) {
			t.Fatalf("the header dropped %q:\n%s", expected, rendered)
		}
	}
}

// TestTheModelGroupIsDrawnWhenTheModelIsKnown guards the cheap way to pass the
// test above: never drawing the group.
func TestTheModelGroupIsDrawnWhenTheModelIsKnown(t *testing.T) {
	rendered := renderApplicationBar(t, state.TopBarView{
		Repository: "engine/repo", Branch: "main", WorktreeStatus: "clean",
		TaskState: "running",
		Provider:  "openai", Model: "gpt-5.6-sol", Effort: "maximum",
	})
	for _, expected := range []string{"Model ·", "openai", "gpt-5.6-sol", "maximum"} {
		if !strings.Contains(rendered, expected) {
			t.Fatalf("the header omits %q for a task that reports it:\n%s",
				expected, rendered)
		}
	}
}

// TestAKnownProviderAloneStillDrawsTheGroup: the provider is half the claim,
// and a run that named its provider and not its model has still said
// something. Requiring both would hide a real reading.
func TestAKnownProviderAloneStillDrawsTheGroup(t *testing.T) {
	rendered := renderApplicationBar(t, state.TopBarView{
		Repository: "engine/repo", TaskState: "running",
		Provider: "openai", Model: "Unknown", Effort: "Unknown",
	})
	if !strings.Contains(rendered, "openai") {
		t.Fatalf("a known provider was dropped:\n%s", rendered)
	}
}

// TestNoTaskDrawsNoInstruments keeps the original intent: without a subject
// there is nothing to instrument, whatever the fields happen to hold.
func TestNoTaskDrawsNoInstruments(t *testing.T) {
	rendered := renderApplicationBar(t, state.TopBarView{
		Repository: "engine/repo", Branch: "main",
		TaskState: "",
		Provider:  "openai", Model: "gpt-5.6-sol",
	})
	if strings.Contains(rendered, "Model ·") {
		t.Fatalf("instruments were drawn with no task selected:\n%s", rendered)
	}
}

func renderApplicationBar(t *testing.T, view state.TopBarView) string {
	t.Helper()
	tokens, err := design.TokensFor(design.Options{})
	if err != nil {
		t.Fatal(err)
	}
	markup, err := ui.RenderToString(ui.CreateElement(ApplicationBar, ApplicationBarProps{
		View: view, Viewport: state.ViewportWide,
		Mode: primitives.Mode{Theme: tokens.Theme, Density: tokens.Density},
	}))
	if err != nil {
		t.Fatal(err)
	}
	return markup
}
