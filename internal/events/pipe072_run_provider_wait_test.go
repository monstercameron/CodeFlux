package events

import (
	"errors"
	"testing"
	"time"

	"codeflux.dev/codeflux/internal/domain"
)

func pipe072TestEvent(t *testing.T, payload Payload) SessionEvent {
	t.Helper()
	session, err := domain.NewSessionID()
	if err != nil {
		t.Fatal(err)
	}
	thread, err := domain.NewThreadID()
	if err != nil {
		t.Fatal(err)
	}
	task, err := domain.NewTaskID()
	if err != nil {
		t.Fatal(err)
	}
	return SessionEvent{
		Sequence:       1,
		SessionID:      session,
		ThreadID:       thread,
		TaskID:         &task,
		Timestamp:      time.Date(2026, 8, 21, 12, 0, 0, 0, time.UTC),
		Kind:           KindRunProviderWaitChanged,
		Revision:       0,
		PayloadVersion: 1,
		Payload:        payload,
	}
}

func pipe072TestRunID(t *testing.T) domain.RunID {
	t.Helper()
	id, err := domain.NewRunID()
	if err != nil {
		t.Fatal(err)
	}
	return id
}

// TestPIPE072_RunProviderWaitChangedEntryIsMaterialAndValid asserts the new
// kind survives full envelope validation, is a distinct typed payload (not an
// interchangeable string), is correctness-bearing, and cannot be coalesced
// away -- a throttled run's wait must not silently drop under backpressure.
func TestPIPE072_RunProviderWaitChangedEntryIsMaterialAndValid(t *testing.T) {
	runID := pipe072TestRunID(t)
	event := pipe072TestEvent(t, Payload{RunProviderWaitChanged: &RunProviderWaitChanged{
		RunID: runID, To: domain.RunProviderWaitStateWaiting, Reason: "rate-limited",
	}})
	if err := event.Validate(); err != nil {
		t.Fatalf("valid entry event rejected: %v", err)
	}
	if !event.CorrectnessBearing() {
		t.Fatal("run provider wait change must be correctness-bearing")
	}
	if event.DeliveryClass() != DeliveryMaterial {
		t.Fatalf("delivery class = %v, want material", event.DeliveryClass())
	}
}

func TestPIPE072_RunProviderWaitChangedExitIsValid(t *testing.T) {
	runID := pipe072TestRunID(t)
	for _, to := range []domain.RunProviderWaitState{
		domain.RunProviderWaitStateResumed, domain.RunProviderWaitStateAbandoned,
	} {
		t.Run(string(to), func(t *testing.T) {
			event := pipe072TestEvent(t, Payload{RunProviderWaitChanged: &RunProviderWaitChanged{
				RunID: runID, From: domain.RunProviderWaitStateWaiting, To: to, Reason: "provider responded",
			}})
			if err := event.Validate(); err != nil {
				t.Fatalf("valid exit event rejected: %v", err)
			}
		})
	}
}

// TestPIPE072_RunProviderWaitChangedRejectsIllegalTransitions covers both the
// entry guard (From empty, To not Waiting) and an ordinary illegal exit
// (Waiting -> Waiting, or resuming what was never waiting), each returning a
// typed *domain.TransitionError rather than an opaque string mismatch.
func TestPIPE072_RunProviderWaitChangedRejectsIllegalTransitions(t *testing.T) {
	runID := pipe072TestRunID(t)
	cases := []struct {
		name    string
		payload RunProviderWaitChanged
	}{
		{"entry cannot claim resumed directly", RunProviderWaitChanged{
			RunID: runID, To: domain.RunProviderWaitStateResumed, Reason: "bad",
		}},
		{"entry cannot claim abandoned directly", RunProviderWaitChanged{
			RunID: runID, To: domain.RunProviderWaitStateAbandoned, Reason: "bad",
		}},
		{"waiting cannot re-enter waiting", RunProviderWaitChanged{
			RunID: runID, From: domain.RunProviderWaitStateWaiting, To: domain.RunProviderWaitStateWaiting, Reason: "bad",
		}},
		{"resumed cannot become abandoned", RunProviderWaitChanged{
			RunID: runID, From: domain.RunProviderWaitStateResumed, To: domain.RunProviderWaitStateAbandoned, Reason: "bad",
		}},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			event := pipe072TestEvent(t, Payload{RunProviderWaitChanged: &test.payload})
			err := event.Validate()
			if err == nil {
				t.Fatal("illegal run provider wait transition was accepted")
			}
			if !errors.Is(err, domain.ErrInvalidTransition) {
				t.Fatalf("error = %v, want wrapping domain.ErrInvalidTransition", err)
			}
			var typed *domain.TransitionError
			if !errors.As(err, &typed) {
				t.Fatalf("error = %T, want *domain.TransitionError", err)
			}
		})
	}
}

func TestPIPE072_RunProviderWaitChangedRejectsIncompletePayload(t *testing.T) {
	cases := []struct {
		name    string
		payload *RunProviderWaitChanged
	}{
		{"nil payload", nil},
		{"zero run ID", &RunProviderWaitChanged{To: domain.RunProviderWaitStateWaiting, Reason: "x"}},
		{"empty reason", &RunProviderWaitChanged{RunID: pipe072TestRunID(t), To: domain.RunProviderWaitStateWaiting}},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			event := pipe072TestEvent(t, Payload{RunProviderWaitChanged: test.payload})
			if err := event.Validate(); err == nil {
				t.Fatal("incomplete run provider wait payload was accepted")
			}
		})
	}
}

func TestPIPE072_RunProviderWaitChangedRejectsMultiplePayloads(t *testing.T) {
	runID := pipe072TestRunID(t)
	event := pipe072TestEvent(t, Payload{
		RunProviderWaitChanged: &RunProviderWaitChanged{
			RunID: runID, To: domain.RunProviderWaitStateWaiting, Reason: "rate-limited",
		},
		Error: &UserError{Code: ErrorCodeProvider, RedactedMessage: "x"},
	})
	if err := event.Validate(); err == nil {
		t.Fatal("event carrying two typed payloads was accepted")
	}
}
