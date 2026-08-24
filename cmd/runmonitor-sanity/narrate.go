package main

import (
	"fmt"
	"io"
	"sort"
	"strings"
	"time"

	"codeflux.dev/codeflux/internal/pipeline"
	"codeflux.dev/codeflux/web/frontend/runmonitor"
)

// narrator streams the run's progress to standard output, one line per
// observable movement, while the tool's own diagnostics stay on standard
// error. The split is the point: a reader tailing stdout -- a person, or an
// agent watching a rung it launched -- gets the run, not the watcher's
// bookkeeping, and gets it as plain lines that can be read as they arrive
// rather than a page that has to be rendered.
//
// Every line is `<timestamp>  <tag>  <detail>`: a fixed vocabulary of tags in
// the first column so a reader can filter, and a timestamp that is the
// event's own when the movement came from the run's stream. Nothing here
// prints anything the browser surface would not: the same bounded, redacted
// activity feed, the same projected stage states.
type narrator struct {
	out io.Writer
	// lastActivitySeq is the newest event already narrated. The activity feed
	// is bounded, so entries can fall off its head; they are always older than
	// this mark, because every poll narrates before the next one trims.
	lastActivitySeq uint64
	// dropped is how many events the bounded feed had shed the last time this
	// stream said so. A reader that is told nothing assumes it has everything.
	dropped     int
	transitions int
	stageStates map[string]pipeline.State
	attempt     uint64
	taskState   string
	counts      string
	// describedRun fingerprints the run description already narrated, so a
	// re-read of unchanged metadata does not repeat the header.
	describedRun  string
	lastHeartbeat time.Time
	// The handoff card: where this monitor serves, which run it settled on,
	// and the run's own description. It is emitted once per run, and only
	// after the description has had a chance to land, because a card that
	// names the address but not the rung is half a handoff.
	servingURL   string
	rung         int
	root         string
	dbPath       string
	readyPending bool
	readyBy      time.Time
}

// narratedEventDetail bounds one event's prose. The feed already truncates
// at its own width for the page; the stream cuts further because events are
// most of its volume and every line carries the sequence that reads the whole
// payload back. Losing the tail of a sentence costs nothing when the row is
// addressable.
const narratedEventDetail = 160

// handoffGrace is how long the card waits for the run to stamp its own
// description. A run whose harness predates that stamp still gets a card --
// late is better than never, and absent is worse than partial.
const handoffGrace = 20 * time.Second

func newNarrator(out io.Writer) *narrator {
	return &narrator{out: out, stageStates: map[string]pipeline.State{}}
}

// line writes one narration record. Write errors are dropped deliberately: a
// closed pipe on the progress stream must not take down the watcher that a
// browser may still be reading.
func (n *narrator) line(at time.Time, tag, format string, args ...any) {
	if n == nil {
		return
	}
	_, _ = fmt.Fprintf(n.out, "%s  %-8s %s\n",
		at.UTC().Format(time.RFC3339), tag, fmt.Sprintf(format, args...))
}

// serving records the address this monitor answers on, so the handoff card
// can carry it. Called before any run is attached, because the page is served
// before the run exists.
func (n *narrator) serving(addr string) {
	if n == nil {
		return
	}
	n.servingURL = "http://" + addr + "/"
}

// waiting announces the run this stream is about to describe, before it
// exists. A reader that connects at launch sees what is being waited for
// instead of silence.
func (n *narrator) waiting(target attachTarget) {
	n.lastHeartbeat = time.Now()
	n.line(time.Now(), "waiting", "rung=%d since=%s timeout=%s",
		target.rung, target.since.Format(time.RFC3339), target.timeout)
}

// heartbeat proves the stream is alive during a long wait. A silent tail is
// indistinguishable from a dead watcher, and reporting a run as "not started"
// when the watcher itself died would be exactly the wrong conclusion.
func (n *narrator) heartbeat(target attachTarget, waitingSince time.Time) {
	if time.Since(n.lastHeartbeat) < time.Minute {
		return
	}
	n.lastHeartbeat = time.Now()
	n.line(time.Now(), "waiting", "rung=%d elapsed=%s (no run directory yet)",
		target.rung, time.Since(waitingSince).Round(time.Second))
}

// watching resets the stream to a new run. Every derived mark is cleared:
// carrying stage state across a handoff would narrate the previous run's
// progress as this one's.
func (n *narrator) watching(tag, identity, dbPath string, rung int) {
	if n == nil {
		return
	}
	n.lastActivitySeq = 0
	n.dropped = 0
	n.transitions = 0
	n.stageStates = map[string]pipeline.State{}
	n.attempt = 0
	n.taskState = ""
	n.counts = ""
	n.describedRun = ""
	n.rung = rung
	n.root = identity
	n.dbPath = dbPath
	n.readyPending = true
	n.readyBy = time.Now().Add(handoffGrace)
	n.line(time.Now(), tag, "rung=%d root=%s", rung, identity)
}

// handoff writes the card once the run has described itself, or once the
// grace has passed. Every line carries the `ready` tag so a launcher can lift
// the whole block with one filter and hand it to a person: where to look,
// which run it is, and what the rung was asked to do.
func (n *narrator) handoff(facts []runmonitor.MetadataFact) {
	if n == nil || !n.readyPending {
		return
	}
	if len(facts) == 0 && time.Now().Before(n.readyBy) {
		return
	}
	n.readyPending = false
	if n.servingURL != "" {
		address, port := splitAddress(n.servingURL)
		n.line(time.Now(), "ready", "url=%s", n.servingURL)
		n.line(time.Now(), "ready", "addr=%s port=%s", address, port)
	} else {
		n.line(time.Now(), "ready", "url=(not serving; this monitor writes the stream only)")
	}
	n.line(time.Now(), "ready", "rung=%d root=%s", n.rung, n.root)
	if n.dbPath != "" {
		n.line(time.Now(), "ready", "db=%s", n.dbPath)
	}
	described := map[string]string{}
	for _, fact := range facts {
		described[fact.Key] = fact.Value
	}
	for _, wanted := range []struct{ label, key string }{
		{"name", "friendly_name"},
		{"ticket", "ladder_ticket"},
		{"transport", "model_transport"},
		{"harness", "harness_git_revision"},
		{"launched", "launched_at_utc"},
		{"requirement", "requirement_prompt"},
	} {
		if value := strings.TrimSpace(described[wanted.key]); value != "" {
			n.line(time.Now(), "ready", "%s=%s", wanted.label, truncateActivitySummary(value, 300))
		}
	}
	if len(facts) == 0 {
		n.line(time.Now(), "ready", "description=none recorded (this run predates the run-metadata stamp)")
	}
	// Every line in this stream is a summary of a row that is still in the
	// database. Saying how to get from one to the other is what allows the
	// lines to stay short: nothing here is the only copy of anything.
	n.line(time.Now(), "ready", "expand=runmonitor-sanity -db %s -ref <handle>   (handles: ref=<table>#<n>, seq=<n>; -ref-help maps every line tag to its record)",
		orNone(n.dbPath))
	n.line(time.Now(), "ready", "report=go run ./cmd/codeflux-dev run-report %s", orNone(n.dbPath))
}

// splitAddress separates a served URL back into the two fields a reader is
// usually asked for. A URL that does not carry a port reports the port as
// unknown rather than inventing 80.
func splitAddress(url string) (string, string) {
	authority := strings.TrimSuffix(strings.TrimPrefix(url, "http://"), "/")
	index := strings.LastIndex(authority, ":")
	if index < 0 {
		return authority, "-"
	}
	return authority[:index], authority[index+1:]
}

// describeRun narrates the run's own description once it exists -- friendly name,
// ticket, requirement, launch configuration, harness revision. Without it a
// reader arriving at the stream knows a rung is moving but not what it was
// asked to build, which is most of what judging progress requires. The values
// are the same redacted ones the page shows.
func (n *narrator) describeRun(facts []runmonitor.MetadataFact) {
	if n == nil || len(facts) == 0 {
		return
	}
	stamp := fmt.Sprintf("%d facts", len(facts))
	for _, fact := range facts {
		stamp += "|" + fact.Key
	}
	if stamp == n.describedRun {
		return
	}
	n.describedRun = stamp
	for _, fact := range facts {
		n.line(time.Now(), "meta", "%s=%s", fact.Key, truncateActivitySummary(fact.Value, 300))
	}
}

// diagnose writes the records the diagnostic families produced. They arrive
// already ordered and already deduplicated, so this only formats them.
func (n *narrator) diagnose(records []record) {
	if n == nil {
		return
	}
	for _, entry := range records {
		n.line(entry.at, entry.tag, "%s", entry.detail)
	}
}

// observe narrates everything that moved since the last call: new events,
// stage outcomes, attempt deaths, task-state changes, and the reached count
// when it changes. It is called after the monitor has absorbed a poll, so it
// describes the same projection the page is showing.
func (n *narrator) observe(monitor runmonitor.Monitor, activity []runmonitor.ActivityEntry, dropped int) {
	if n == nil {
		return
	}
	if dropped > n.dropped {
		oldest := uint64(0)
		if len(activity) > 0 {
			oldest = activity[0].Sequence
		}
		n.line(time.Now(), "dropped", "%d older events left the bounded feed; "+
			"read them with SELECT * FROM session_events WHERE sequence < %d",
			dropped-n.dropped, oldest)
		n.dropped = dropped
	}
	for _, entry := range activity {
		if entry.Sequence <= n.lastActivitySeq {
			continue
		}
		n.lastActivitySeq = entry.Sequence
		n.line(entry.At, "event", "seq=%d %s%s", entry.Sequence, entry.Kind,
			detailSuffix(truncateActivitySummary(entry.Summary, narratedEventDetail)))
	}

	for _, transition := range monitor.Transitions[min(n.transitions, len(monitor.Transitions)):] {
		switch transition.Kind {
		case runmonitor.TransitionAttemptDeath:
			n.line(transition.At, "death", "attempt=%d phase=%s gate=%s%s",
				transition.Attempt, orNone(transition.Phase), orNone(transition.Gate),
				detailSuffix(transition.Cause))
		case runmonitor.TransitionTaskState:
			n.line(transition.At, "task", "%s -> %s",
				orNone(transition.FromTo[0]), orNone(transition.FromTo[1]))
		}
	}
	n.transitions = len(monitor.Transitions)

	// An attempt boundary rebuilds the ledger from that attempt's rows, so
	// stage marks carried across it would suppress the restart: a rung that
	// re-reaches instructions on attempt 23 must narrate it again, or the
	// stream falls silent exactly when the pipeline starts over and a reader
	// mistakes a restart for a stall. Runs that record no attempt-death event
	// -- most of them -- have no other boundary signal at all.
	if monitor.Attempt != n.attempt {
		if n.attempt != 0 {
			n.line(time.Now(), "attempt", "%d -> %d (pipeline restarted; stages re-narrate)",
				n.attempt, monitor.Attempt)
			n.stageStates = map[string]pipeline.State{}
		}
		n.attempt = monitor.Attempt
	}

	for _, stage := range sortedStages(monitor) {
		if n.stageStates[stage.Name] == stage.State || stage.State == "" {
			continue
		}
		n.stageStates[stage.Name] = stage.State
		n.line(time.Now(), "stage", "%d %s -> %s", stage.Number, stage.Name, stage.State)
	}

	satisfied, failed, blocked, declined, unrecorded := monitor.Counts()

	counts := fmt.Sprintf("attempt=%d task=%s ok=%d fail=%d blocked=%d declined=%d unreached=%d",
		monitor.Attempt, orNone(monitor.TaskState), satisfied, failed, blocked, declined, unrecorded)
	if counts != n.counts {
		n.counts = counts
		n.line(time.Now(), "progress", "%s", counts)
	}
}

// sortedStages orders a poll's changes the way the flow runs, so two stages
// recorded in one scan narrate in flow order rather than map order.
func sortedStages(monitor runmonitor.Monitor) []runmonitor.StageView {
	stages := make([]runmonitor.StageView, 0, len(monitor.Stages))
	for _, stage := range monitor.Stages {
		stages = append(stages, stage)
	}
	sort.Slice(stages, func(a, b int) bool {
		if stages[a].Number != stages[b].Number {
			return stages[a].Number < stages[b].Number
		}
		return stages[a].Name < stages[b].Name
	})
	return stages
}

// detailSuffix keeps a free-text detail on the same line and on one line: a
// narration record that spans newlines stops being one record.
func detailSuffix(detail string) string {
	flattened := strings.Join(strings.Fields(detail), " ")
	if flattened == "" {
		return ""
	}
	return " " + flattened
}

func orNone(value string) string {
	if strings.TrimSpace(value) == "" {
		return "-"
	}
	return value
}
