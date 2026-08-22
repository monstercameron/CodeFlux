package timeline

import (
	"errors"
	"fmt"
	"testing"

	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/events"
)

func mustRunID(t *testing.T, ordinal uint64) domain.RunID {
	t.Helper()
	value, err := domain.ParseRunID(fmt.Sprintf("run_018f0123-4567-789a-8bcd-%012d", ordinal))
	if err != nil {
		t.Fatal(err)
	}
	return value
}

func runWaitEnteredEvent(t *testing.T, sequence uint64, runID domain.RunID, reason string) events.SessionEvent {
	t.Helper()
	return timelineEvent(t, sequence, events.KindRunProviderWaitChanged, events.Payload{
		RunProviderWaitChanged: &events.RunProviderWaitChanged{
			RunID: runID, To: domain.RunProviderWaitStateWaiting, Reason: reason,
		},
	})
}

func runWaitExitedEvent(
	t *testing.T, sequence uint64, runID domain.RunID, to domain.RunProviderWaitState, reason string,
) events.SessionEvent {
	t.Helper()
	return timelineEvent(t, sequence, events.KindRunProviderWaitChanged, events.Payload{
		RunProviderWaitChanged: &events.RunProviderWaitChanged{
			RunID: runID, From: domain.RunProviderWaitStateWaiting, To: to, Reason: reason,
		},
	})
}

// TestPIPE072_ThrottledRunRendersWaitingOnProviderNotWorking is the ticket's
// discriminating case at the frontend boundary: a throttled run's timeline
// item reports RunTimelineWaitingOnProvider, and its label is distinct from
// both "Working" (which would read as an ordinary run) and any "Blocked"
// wording used elsewhere in this codebase for a stage that could not run
// because something upstream did not happen -- a different fact.
func TestPIPE072_ThrottledRunRendersWaitingOnProviderNotWorking(t *testing.T) {
	runID := mustRunID(t, 1)
	items, err := GroupEvents([]events.SessionEvent{runWaitEnteredEvent(t, 1, runID, "rate-limited")})
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 {
		t.Fatalf("items = %#v, want exactly 1", items)
	}
	item := items[0]
	if item.RunProviderWait == nil || item.RunProviderWait.RunID != runID.String() {
		t.Fatalf("run provider wait projection = %#v", item.RunProviderWait)
	}
	if item.RunProviderWait.State != string(domain.RunProviderWaitStateWaiting) {
		t.Fatalf("projected state = %s", item.RunProviderWait.State)
	}
	status := item.RunTimelineStatus()
	if status != RunTimelineWaitingOnProvider {
		t.Fatalf("run timeline status = %s, want waiting-on-provider", status)
	}
	if status.Label() == RunTimelineWorking.Label() || status.Label() == "Blocked" {
		t.Fatalf("waiting label %q collided with working/blocked wording", status.Label())
	}
	if status.Label() != "Waiting on provider" {
		t.Fatalf("waiting label = %q", status.Label())
	}
}

// TestPIPE072_ResolvedWaitUpdatesTheSameItemInPlaceAndStopsWaiting proves the
// exit event replaces the entry projection in place (one stable item, keyed
// by run ID -- like tool and approval projections already do) and that the
// timeline stops showing waiting-on-provider once the wait is resolved.
func TestPIPE072_ResolvedWaitUpdatesTheSameItemInPlaceAndStopsWaiting(t *testing.T) {
	runID := mustRunID(t, 2)
	entered := runWaitEnteredEvent(t, 1, runID, "rate-limited")
	resolved := runWaitExitedEvent(t, 2, runID, domain.RunProviderWaitStateResumed, "provider responded")

	items, err := GroupEvents([]events.SessionEvent{entered, resolved})
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 {
		t.Fatalf("items = %#v, want exactly 1 (same run, same key)", items)
	}
	item := items[0]
	if item.FirstSequence != 1 || item.LastSequence != 2 {
		t.Fatalf("item sequence span = %d..%d, want 1..2", item.FirstSequence, item.LastSequence)
	}
	if item.RunProviderWait.State != string(domain.RunProviderWaitStateResumed) {
		t.Fatalf("projected state after resolve = %s", item.RunProviderWait.State)
	}
	if status := item.RunTimelineStatus(); status != RunTimelineWorking {
		t.Fatalf("run timeline status after resolve = %s, want working", status)
	}
}

func TestPIPE072_AbandonedWaitAlsoStopsWaiting(t *testing.T) {
	runID := mustRunID(t, 3)
	entered := runWaitEnteredEvent(t, 1, runID, "rate-limited")
	abandoned := runWaitExitedEvent(t, 2, runID, domain.RunProviderWaitStateAbandoned, "retry budget exhausted")

	items, err := GroupEvents([]events.SessionEvent{entered, abandoned})
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 || items[0].RunTimelineStatus() != RunTimelineWorking {
		t.Fatalf("items after abandon = %#v", items)
	}
}

// TestPIPE072_ItemWithNoWaitProjectionReadsAsWorking is the frontend-side
// legacy-read case: an item grouped only from events that existed before
// PIPE-072 (or a run that was simply never throttled) carries no
// RunProviderWait projection at all. It must render exactly as it always
// has, not panic and not read as waiting.
func TestPIPE072_ItemWithNoWaitProjectionReadsAsWorking(t *testing.T) {
	item := Item{}
	if status := item.RunTimelineStatus(); status != RunTimelineWorking {
		t.Fatalf("status of a legacy item = %s, want working", status)
	}
	if item.RunTimelineStatus().Label() != "Working" {
		t.Fatalf("label of a legacy item = %q", item.RunTimelineStatus().Label())
	}
}

// buildIllegalRunProviderWaitEvent constructs an event without the
// t.Fatal-on-error helper timelineEvent uses, because the illegal cases here
// are expected to fail Build's own validation -- the same
// domain.ValidateRunProviderWaitTransition path GroupEvents and
// MergeThreadPage would otherwise reach through event.Validate(). Failing
// this early, at construction, is stronger evidence than failing inside the
// reducer: it proves no caller anywhere in this codebase can hand the
// timeline an event carrying an invented transition.
func buildIllegalRunProviderWaitEvent(t *testing.T, payload events.RunProviderWaitChanged) (events.SessionEvent, error) {
	t.Helper()
	return events.NewSessionEvent{
		SessionID: mustSessionID(t), ThreadID: mustThreadID(t),
		Kind: events.KindRunProviderWaitChanged, PayloadVersion: 1,
		Payload: events.Payload{RunProviderWaitChanged: &payload},
	}.Build(1, fixedTimelineTime)
}

// TestPIPE072_IllegalRunProviderWaitTransitionsAreRefusedAtConstruction
// proves the illegal-transition guard reaches every path an event can enter
// this codebase through: an event claiming a run entered waiting and was
// simultaneously resumed (skipping the wait), and one claiming a run entered
// an already-open wait a second time, both fail with a typed error the
// moment they are built -- before GroupEvents or MergeThreadPage would ever
// see them, so an invented history can never reach the timeline.
func TestPIPE072_IllegalRunProviderWaitTransitionsAreRefusedAtConstruction(t *testing.T) {
	runID := mustRunID(t, 4)
	cases := []struct {
		name    string
		payload events.RunProviderWaitChanged
	}{
		{"entry cannot skip straight to resumed", events.RunProviderWaitChanged{
			RunID: runID, To: domain.RunProviderWaitStateResumed, Reason: "invented",
		}},
		{"waiting cannot re-enter waiting", events.RunProviderWaitChanged{
			RunID: runID, From: domain.RunProviderWaitStateWaiting, To: domain.RunProviderWaitStateWaiting, Reason: "invented",
		}},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			_, err := buildIllegalRunProviderWaitEvent(t, test.payload)
			if err == nil {
				t.Fatal("illegal run provider wait transition was accepted")
			}
			if !errors.Is(err, domain.ErrInvalidTransition) {
				t.Fatalf("error = %v, want wrapping domain.ErrInvalidTransition", err)
			}
		})
	}
}
