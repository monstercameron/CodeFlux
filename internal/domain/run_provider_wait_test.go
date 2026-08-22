package domain

import (
	"errors"
	"testing"
)

func TestPIPE072_RunProviderWaitEveryAllowedTransitionPasses(t *testing.T) {
	for from, tos := range runProviderWaitTransitions {
		for to := range tos {
			if err := ValidateRunProviderWaitTransition(from, to); err != nil {
				t.Fatalf("run provider wait %s -> %s should be legal, got %v", from, to, err)
			}
		}
	}
}

func TestPIPE072_RunProviderWaitIllegalExitsReturnTypedErrors(t *testing.T) {
	cases := []struct {
		name string
		from RunProviderWaitState
		to   RunProviderWaitState
	}{
		{"resumed cannot re-enter waiting", RunProviderWaitStateResumed, RunProviderWaitStateWaiting},
		{"abandoned cannot re-enter waiting", RunProviderWaitStateAbandoned, RunProviderWaitStateWaiting},
		{"resumed is terminal", RunProviderWaitStateResumed, RunProviderWaitStateAbandoned},
		{"abandoned is terminal", RunProviderWaitStateAbandoned, RunProviderWaitStateResumed},
		{"waiting cannot re-enter waiting", RunProviderWaitStateWaiting, RunProviderWaitStateWaiting},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			err := ValidateRunProviderWaitTransition(test.from, test.to)
			if !errors.Is(err, ErrInvalidTransition) {
				t.Fatalf("error = %v, want ErrInvalidTransition", err)
			}
			var typed *TransitionError
			if !errors.As(err, &typed) || typed.Error() == "" {
				t.Fatalf("error = %#v, want user-presentable TransitionError", err)
			}
		})
	}
}

func TestPIPE072_RunProviderWaitUnknownStateReturnsTypedError(t *testing.T) {
	err := ValidateRunProviderWaitTransition(RunProviderWaitState("invented"), RunProviderWaitStateWaiting)
	if !errors.Is(err, ErrUnknownState) {
		t.Fatalf("error = %v, want ErrUnknownState", err)
	}
	var typed *TransitionError
	if !errors.As(err, &typed) {
		t.Fatalf("error = %T, want *TransitionError", err)
	}
}

func TestPIPE072_RunProviderWaitTerminalStates(t *testing.T) {
	if RunProviderWaitStateWaiting.IsTerminal() {
		t.Fatal("waiting must not be terminal")
	}
	if !RunProviderWaitStateResumed.IsTerminal() {
		t.Fatal("resumed must be terminal")
	}
	if !RunProviderWaitStateAbandoned.IsTerminal() {
		t.Fatal("abandoned must be terminal")
	}
}

// TestPIPE072_EntryOnlyAcceptedWhileRunIsRunning is the discriminating case: a
// throttled run's wait may only be entered while the run is actually working
// (RunStateRunning). Every other RunState -- including the ones an old caller
// might plausibly try, like paused or already recovering -- must refuse with a
// typed error, because entering the wait there would misattribute the stall.
func TestPIPE072_EntryOnlyAcceptedWhileRunIsRunning(t *testing.T) {
	if err := ValidateRunProviderWaitEntry(RunStateRunning); err != nil {
		t.Fatalf("entry from running should be legal, got %v", err)
	}
	for _, state := range AllRunStates() {
		if state == RunStateRunning {
			continue
		}
		t.Run(string(state), func(t *testing.T) {
			err := ValidateRunProviderWaitEntry(state)
			if !errors.Is(err, ErrInvalidTransition) {
				t.Fatalf("error = %v, want ErrInvalidTransition", err)
			}
			var typed *TransitionError
			if !errors.As(err, &typed) || typed.Error() == "" {
				t.Fatalf("error = %#v, want user-presentable TransitionError", err)
			}
		})
	}
}

func TestPIPE072_EntryRejectsUnknownRunState(t *testing.T) {
	err := ValidateRunProviderWaitEntry(RunState("invented"))
	if !errors.Is(err, ErrUnknownState) {
		t.Fatalf("error = %v, want ErrUnknownState", err)
	}
}

func TestPIPE072_RunProviderWaitIDRoundTrips(t *testing.T) {
	id, err := NewRunProviderWaitID()
	if err != nil {
		t.Fatal(err)
	}
	if id.IsZero() {
		t.Fatal("generated ID must not be zero")
	}
	parsed, err := ParseRunProviderWaitID(id.String())
	if err != nil {
		t.Fatal(err)
	}
	if parsed.String() != id.String() {
		t.Fatalf("round trip = %s, want %s", parsed.String(), id.String())
	}
	if _, err := ParseRunProviderWaitID("not-a-valid-id"); err == nil {
		t.Fatal("malformed ID must be rejected")
	}
}
