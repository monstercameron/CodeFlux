package main

import (
	"strings"
	"testing"
	"time"

	"codeflux.dev/codeflux/internal/pipeline"
	"codeflux.dev/codeflux/web/frontend/runmonitor"
)

func narratedMonitor() (runmonitor.Monitor, []runmonitor.ActivityEntry) {
	at := time.Date(2026, 8, 23, 21, 16, 15, 0, time.UTC)
	monitor := runmonitor.Monitor{
		Attempt:   2,
		TaskState: "running",
		Stages: map[string]runmonitor.StageView{
			"clarification": {Number: 2, Name: "clarification", State: pipeline.StateSatisfied},
			"instructions":  {Number: 1, Name: "instructions", State: pipeline.StateSatisfied},
			"atom-tests":    {Number: 20, Name: "atom-tests", State: pipeline.StateFailed},
			"unreached":     {Number: 30, Name: "unreached"},
		},
		Transitions: []runmonitor.Transition{
			{Kind: runmonitor.TransitionTaskState, At: at, FromTo: [2]string{"queued", "running"}},
			{Kind: runmonitor.TransitionAttemptDeath, At: at, Attempt: 1, Phase: "atoms", Gate: "atom-tests",
				Cause: "planned files\ndo not all exist yet"},
		},
	}
	activity := []runmonitor.ActivityEntry{
		{Sequence: 1, At: at, Kind: "thread-created", Summary: "thread created: First thread"},
		{Sequence: 2, At: at, Kind: "tool-completed", Summary: "apply-patch succeeded"},
	}
	return monitor, activity
}

func TestNarratorReportsEachMovementExactlyOnce(t *testing.T) {
	monitor, activity := narratedMonitor()
	var stream strings.Builder
	narrate := newNarrator(&stream)
	narrate.observe(monitor, activity, 0)
	first := stream.String()

	for _, required := range []string{
		"event    seq=1 thread-created thread created: First thread",
		"event    seq=2 tool-completed apply-patch succeeded",
		"task     queued -> running",
		"death    attempt=1 phase=atoms gate=atom-tests planned files do not all exist yet",
		"stage    1 instructions -> satisfied",
		"stage    2 clarification -> satisfied",
		"stage    20 atom-tests -> failed",
		"progress attempt=2 task=running ok=2 fail=1 blocked=0 declined=0 unreached=61",
	} {
		if !strings.Contains(first, required) {
			t.Fatalf("progress stream missing %q; got:\n%s", required, first)
		}
	}
	if strings.Contains(first, "30 unreached") {
		t.Fatal("a stage with no recorded outcome was narrated as if it had moved")
	}
	if index := strings.Index(first, "stage    20 atom-tests"); index >= 0 {
		if before := strings.Index(first, "stage    1 instructions"); before > index {
			t.Fatal("stages narrated out of flow order")
		}
	}
	// A cause that spans lines must not span records: a reader parsing lines
	// would attribute its tail to whatever movement came next.
	for _, line := range strings.Split(strings.TrimSpace(first), "\n") {
		if strings.TrimSpace(line) == "" {
			t.Fatalf("progress stream contains a blank record:\n%s", first)
		}
	}

	stream.Reset()
	narrate.observe(monitor, activity, 0)
	if repeated := stream.String(); repeated != "" {
		t.Fatalf("an unchanged run narrated again, so a tailing reader would double-count:\n%s", repeated)
	}
}

func TestNarratorRepeatsTheRunAfterAHandoff(t *testing.T) {
	monitor, activity := narratedMonitor()
	var stream strings.Builder
	narrate := newNarrator(&stream)
	narrate.observe(monitor, activity, 0)

	stream.Reset()
	narrate.watching("followed", "20260823T211500Z-isolated-rung-999-1", "", 999)
	narrate.observe(monitor, activity, 0)
	after := stream.String()
	if !strings.Contains(after, "followed rung=999 root=20260823T211500Z-isolated-rung-999-1") {
		t.Fatalf("handoff was not announced:\n%s", after)
	}
	if !strings.Contains(after, "stage    1 instructions -> satisfied") {
		t.Fatalf("the new run's state was suppressed by the previous run's marks:\n%s", after)
	}
}

func TestNarratorFlattensDetailOntoOneRecord(t *testing.T) {
	if got := detailSuffix("planned files\n  do not all exist yet\t"); got != " planned files do not all exist yet" {
		t.Fatalf("detailSuffix = %q", got)
	}
	if got := detailSuffix("   "); got != "" {
		t.Fatalf("an empty detail produced %q, which would leave a trailing separator", got)
	}
}

func TestNarratorReNarratesStagesAcrossAnAttemptBoundary(t *testing.T) {
	monitor, activity := narratedMonitor()
	var stream strings.Builder
	narrate := newNarrator(&stream)
	narrate.observe(monitor, activity, 0)

	// A new attempt rebuilds the ledger from its own rows. Most rungs record
	// no attempt-death event, so this is the only boundary a reader gets.
	stream.Reset()
	restarted := monitor
	restarted.Attempt = 3
	narrate.observe(restarted, activity, 0)
	after := stream.String()
	if !strings.Contains(after, "attempt  2 -> 3") {
		t.Fatalf("attempt boundary was not announced:\n%s", after)
	}
	if !strings.Contains(after, "stage    1 instructions -> satisfied") {
		t.Fatalf("the new attempt's stages were suppressed by the previous attempt's marks:\n%s", after)
	}
	if !strings.Contains(after, "progress attempt=3") {
		t.Fatalf("counts did not follow the attempt:\n%s", after)
	}
}

func TestHandoffCardCarriesTheAddressAndTheRunsOwnDescription(t *testing.T) {
	var stream strings.Builder
	narrate := newNarrator(&stream)
	narrate.serving("127.0.0.1:47390")
	narrate.watching("attached", "20260824T013945Z-isolated-rung-159-77",
		".artifacts/ladder/20260824T013945Z-isolated-rung-159-77/codeflux.sqlite3", 159)

	// Nothing is handed off while the run may still be about to describe
	// itself: a card naming the port but not the rung is half a handoff.
	stream.Reset()
	narrate.handoff(nil)
	if stream.String() != "" {
		t.Fatalf("card was emitted before the run described itself:\n%s", stream.String())
	}

	narrate.handoff([]runmonitor.MetadataFact{
		{Key: "friendly_name", Value: "159 serves readiness and liveness"},
		{Key: "ladder_ticket", Value: "rung-159"},
		{Key: "model_transport", Value: "codex-exec"},
		{Key: "requirement_prompt", Value: "Write a program in the module codeflux.test/workspace."},
		{Key: "unlisted_key", Value: "not part of the card"},
	})
	card := stream.String()
	for _, required := range []string{
		"ready    url=http://127.0.0.1:47390/",
		"ready    addr=127.0.0.1 port=47390",
		"ready    rung=159 root=20260824T013945Z-isolated-rung-159-77",
		"ready    db=.artifacts/ladder/20260824T013945Z-isolated-rung-159-77/codeflux.sqlite3",
		"ready    name=159 serves readiness and liveness",
		"ready    ticket=rung-159",
		"ready    transport=codex-exec",
		"ready    requirement=Write a program in the module codeflux.test/workspace.",
	} {
		if !strings.Contains(card, required) {
			t.Fatalf("card missing %q:\n%s", required, card)
		}
	}
	if strings.Contains(card, "unlisted_key") {
		t.Fatal("the card printed a key it does not curate, so it is not a fixed handoff shape")
	}

	stream.Reset()
	narrate.handoff([]runmonitor.MetadataFact{{Key: "ladder_ticket", Value: "rung-159"}})
	if stream.String() != "" {
		t.Fatalf("the card was handed off twice for one run:\n%s", stream.String())
	}
}

func TestHandoffCardStillArrivesForARunThatNeverDescribesItself(t *testing.T) {
	var stream strings.Builder
	narrate := newNarrator(&stream)
	narrate.watching("watching", "20260824T013945Z-isolated-rung-159-77", "", 159)
	// A run whose harness predates the metadata stamp must still be handed
	// off once the grace expires -- partial beats absent.
	narrate.readyBy = time.Now().Add(-time.Second)
	stream.Reset()
	narrate.handoff(nil)
	card := stream.String()
	if !strings.Contains(card, "rung=159") {
		t.Fatalf("no card after the grace expired:\n%s", card)
	}
	if !strings.Contains(card, "description=none recorded") {
		t.Fatalf("a missing description was passed off silently:\n%s", card)
	}
	if !strings.Contains(card, "url=(not serving") {
		t.Fatalf("a stream-only monitor implied an address it does not have:\n%s", card)
	}
}

func TestNarratorSaysWhenTheFeedHasDroppedOlderEvents(t *testing.T) {
	monitor, activity := narratedMonitor()
	var stream strings.Builder
	narrate := newNarrator(&stream)
	narrate.observe(monitor, activity, 0)

	// The activity feed is bounded upstream. A stream that stays silent about
	// what fell out reads as a complete history when it is not.
	stream.Reset()
	narrate.observe(monitor, activity, 7)
	dropped := stream.String()
	if !strings.Contains(dropped, "dropped  7 older events left the bounded feed") {
		t.Fatalf("dropped events were not reported:\n%s", dropped)
	}
	if !strings.Contains(dropped, "WHERE sequence < 1") {
		t.Fatalf("the dropped record did not say how to read them back:\n%s", dropped)
	}

	stream.Reset()
	narrate.observe(monitor, activity, 7)
	if repeat := stream.String(); repeat != "" {
		t.Fatalf("an unchanged drop count was reported again:\n%s", repeat)
	}
}
