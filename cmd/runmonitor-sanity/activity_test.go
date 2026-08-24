package main

import (
	"fmt"
	"strings"
	"testing"

	"codeflux.dev/codeflux/web/frontend/runmonitor"
)

func TestActivitySummaryUsesOnlyRedactedDisplayFields(t *testing.T) {
	payload := `{"tool":{"command_name":"apply-patch","state":"succeeded","redacted_summary":"app/app.go patched","raw_arguments":"SECRET"}}`
	got := activitySummary("tool-completed", payload)
	if got != "apply-patch succeeded -- app/app.go patched" {
		t.Fatalf("summary = %q", got)
	}
	if strings.Contains(got, "SECRET") {
		t.Fatal("raw tool arguments reached the activity summary")
	}
}

func TestActivitySummaryUnwrapsAttemptDeathAndBoundsText(t *testing.T) {
	payload := `{"attempt_death":{"attempt":3,"phase":"planning","gate":"plan-incomplete","cause":"` + strings.Repeat("x", 400) + `"}}`
	got := activitySummary("attempt-death", payload)
	if !strings.HasPrefix(got, "attempt 3 stopped at planning / plan-incomplete:") {
		t.Fatalf("summary did not unwrap attempt death: %q", got)
	}
	if len([]rune(got)) != 240 || !strings.HasSuffix(got, "...") {
		t.Fatalf("bounded summary runes=%d tail=%q", len([]rune(got)), got[len(got)-3:])
	}
}

func TestWatchActivityKeepsNewestEntriesAndCountsDropped(t *testing.T) {
	w := &watchScan{}
	for i := 1; i <= maximumActivityEntries+7; i++ {
		w.appendActivity(runmonitor.ActivityEntry{Sequence: uint64(i), Summary: fmt.Sprint(i)})
	}
	if len(w.activity) != maximumActivityEntries || w.activityDropped != 7 {
		t.Fatalf("activity=%d dropped=%d", len(w.activity), w.activityDropped)
	}
	if w.activity[0].Sequence != 8 || w.activity[len(w.activity)-1].Sequence != maximumActivityEntries+7 {
		t.Fatalf("retained sequence range = %d..%d", w.activity[0].Sequence, w.activity[len(w.activity)-1].Sequence)
	}
}
