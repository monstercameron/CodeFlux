// Package runmonitor renders the live run-monitor surface: one view of a
// task attempt's delivery flow while it runs, answering three questions at a
// glance -- where the flow is (which stages hold, failed, or are blocked),
// why it moved (gate verdicts and attempt deaths as they are published), and
// how much of the declared flow has even been reached.
//
// It is a secondary front-end surface beside the existing timeline and
// pipeline-ledger views, not a replacement for them: the ledger remains the
// authoritative per-attempt record (and this package consumes its rows), and
// the timeline remains the conversational record. This package adds what
// neither of those shows -- the shape of the whole flow at once, updating as
// the harness works through attempts and gates.
//
// The state here is a client-side projection over wires that already exist:
// PipelineStageService.ListPipelineStages for the per-stage rows and the
// session event stream for liveness (attempt deaths, task-state changes).
// It owns presentation and reduction only; nothing here decides anything
// about a run.
package runmonitor

import (
	"time"

	"codeflux.dev/codeflux/internal/events"
	"codeflux.dev/codeflux/internal/pipeline"
	"codeflux.dev/codeflux/web/frontend/pipelineledger"
)

// StageView is the monitor's live view of one stage of the flow, keyed by
// stage NAME (a number is only an address in the flow of the build that wrote
// it; the name is what survives a renumber). State is the empty string when
// the current attempt has not recorded the stage yet -- which this surface
// must show as its own thing rather than folding into any recorded outcome.
// Current is a projection-only frontier marker assigned by Spine to the first
// declared stage with no ledger row; it is never persisted as an outcome.
type StageView struct {
	Number          pipeline.Number
	Name            string
	State           pipeline.State
	Current         bool
	ElapsedMeasured bool
	Elapsed         time.Duration
	History         StageHistory
}

// CostSummary carries an exact priced subtotal plus calls whose price is
// unknown. Numerator/Denominator are in currency minor units; UnknownCalls is
// never folded into the subtotal as zero.
type CostSummary struct {
	Known        bool
	Numerator    int64
	Denominator  int64
	Currency     string
	Calls        int
	UnknownCalls int
}

// StageHistory summarizes every immutable ledger row for one stable stage
// name across all attempts in the retained rung.
type StageHistory struct {
	Visits          int
	Satisfied       int
	Failed          int
	Blocked         int
	Skipped         int
	NotImplemented  int
	ElapsedMeasured bool
	Elapsed         time.Duration
	Cost            CostSummary
}

// RunMetrics is the retained rung's review summary. Rejections are durable
// attempt-death events; RecordedSpan is the measured interval between the
// first and latest durable session event.
type RunMetrics struct {
	Attempts             int
	Rejections           int
	RecordedSpanMeasured bool
	RecordedSpan         time.Duration
	Cost                 CostSummary
}

// ActivityEntry is one browser-safe line from the observed run's durable
// session event stream. Summary must already be redacted by the producer; the
// component never receives raw payloads, prompts, tool arguments, or encoded
// graph patches.
type ActivityEntry struct {
	Sequence uint64
	At       time.Time
	Kind     string
	Summary  string
}

// MetadataFact is one row of the run's self-description: the friendly rung
// name, the requirement prompt, who launched it, the harness revision, the
// launch configuration. The producer stores these already redacted
// (run_review_metadata.value_redacted), and this type carries them no
// further than the page, so nothing here may hold a credential.
//
// Key/value rather than a struct of named fields, deliberately: the storage
// side chose key/value so a new reviewable fact is a row and not a schema
// change, and a fixed struct here would put that schema back one layer up
// and silently drop every key it had not been taught.
type MetadataFact struct {
	Key   string
	Value string
}

// ReviewArtifacts are the human-readable implementation records attached to
// the selected rung. The plan comes from immutable SQLite rows; Sources are
// limited upstream to the plan's declared relative paths in the isolated task
// worktree. The component never receives an absolute path.
type ReviewArtifacts struct {
	Plan    PlanReview
	Sources []SourceReview
}

type PlanReview struct {
	Present  bool
	Revision uint64
	Overview string
	Steps    []PlanStepReview
}

type PlanStepReview struct {
	Ordinal int
	Kind    string
	Title   string
	Detail  string
	Files   []string
}

type SourceReview struct {
	Path      string
	State     string
	Content   string
	Bytes     int64
	Truncated bool
}

// PhaseRollup counts one phase's recorded outcomes so the reader can see a
// phase's shape without reading every stage chip. Unrecorded is derived by
// the component from the difference between the rollup's total and what the
// flow declares, because "has not run yet" and "ran and established nothing"
// must stay visually distinct here just as they are in the ledger.
type PhaseRollup struct {
	Phase     pipeline.Phase
	Satisfied int
	Failed    int
	Blocked   int
	Declined  int // skipped or not-implemented: established nothing
	Recorded  int // every row the ledger returned for this phase
}

// TransitionKind closes the set of movements this monitor renders. Each kind
// comes from a different wire, and the kind decides which fields mean
// something -- a transition with KindAttemptDeath reads Gate and Cause, one
// with KindTaskState reads From/To, and nothing reads both.
type TransitionKind string

const (
	// TransitionAttemptDeath records where one attempt stopped, exactly as
	// the session stream's attempt-death event reported it.
	TransitionAttemptDeath TransitionKind = "attempt-death"
	// TransitionTaskState records the monitored task changing state.
	TransitionTaskState TransitionKind = "task-state"
)

// Transition is one observable movement of the run, newest-last in
// Monitor.Transitions. Seq is the session event's sequence number when the
// movement came from the stream (zero for ledger-driven entries, which are
// refreshes rather than events); the component surfaces out-of-order or
// duplicate sequences as what they are rather than reordering history.
type Transition struct {
	Kind    TransitionKind
	Seq     uint64
	At      time.Time
	Attempt uint32
	Phase   string
	Gate    string
	Cause   string
	FromTo  [2]string
}

// Monitor is the reducible state of one run-monitor view. It is a value:
// every Reduce returns a fresh Monitor and leaves its input untouched, the
// same discipline the session projection's reducers follow, so a render pass
// racing an update can never observe a half-applied batch.
type Monitor struct {
	// Attempt is the attempt the latest ledger refresh described.
	Attempt uint64
	// TaskState is the monitored task's last reported state, empty until a
	// task-state update arrives.
	TaskState string
	// Stages holds every recorded stage keyed by name.
	Stages map[string]StageView
	// Transitions is the append-only movement log, oldest first.
	Transitions []Transition
	// LastSeq is the highest event sequence applied. A caller re-subscribing
	// after a transport loss resumes from here; the snapshot-repair decision
	// stays with the transport layer, which already owns that vocabulary.
	LastSeq uint64
	// Metadata is the run's self-description, key-sorted, empty for a run
	// whose database predates migration 103. Empty means "this run did not
	// record any", which the component says out loud rather than rendering
	// an absent section that reads as a page still loading.
	Metadata []MetadataFact
	Metrics  RunMetrics
}

// NewMonitor returns an empty monitor ready to reduce updates.
func NewMonitor() Monitor {
	return Monitor{Stages: map[string]StageView{}}
}

// UpdateKind closes the set of inputs Reduce accepts, mirroring the session
// projection's own closed-vocabulary style: an update carries exactly one
// kind's payload, and Reduce ignores anything else rather than guessing.
type UpdateKind string

const (
	// UpdateLedger replaces the stage rows wholesale from one
	// ListPipelineStages read. Wholesale, not merged: the ledger read is the
	// authority for what the attempt recorded, and merging would let a stale
	// row survive a re-read that no longer contains it.
	UpdateLedger UpdateKind = "ledger"
	// UpdateAttemptDeath applies one session attempt-death event.
	UpdateAttemptDeath UpdateKind = "attempt-death"
	// UpdateTaskState applies one session task-state-changed event.
	UpdateTaskState UpdateKind = "task-state"
	// UpdateMetadata replaces the run's self-description wholesale, on the
	// same reasoning as UpdateLedger: the table read is the authority for
	// what the run recorded, and merging would let a key survive a re-read
	// that no longer contains it.
	UpdateMetadata UpdateKind = "metadata"
)

// Update is one input to Reduce. Exactly the field selected by Kind carries
// payload; Seq is the event sequence where the input came from the stream
// and is ignored for ledger refreshes.
type Update struct {
	Kind      UpdateKind
	Seq       uint64
	Ledger    LedgerUpdate
	Attempt   events.AttemptDeath
	AT        time.Time
	TaskState TaskStateChanged
	Metadata  []MetadataFact
}

// LedgerUpdate is one wholesale stage-row read.
type LedgerUpdate struct {
	Attempt uint64
	Rows    []pipelineledger.StageRow
	History map[string]StageHistory
	Metrics RunMetrics
}

// TaskStateChanged mirrors the session event's own payload shape.
type TaskStateChanged struct {
	From string
	To   string
}

// Reduce applies one update and returns the next monitor. It never mutates
// its input, and an update older than the stream position already applied
// (by sequence) is dropped rather than double-counted -- a redelivered
// attempt-death after a reconnect must not become two movements in the log.
func Reduce(m Monitor, u Update) Monitor {
	next := m.clone()
	switch u.Kind {
	case UpdateMetadata:
		next.Metadata = append([]MetadataFact(nil), u.Metadata...)
	case UpdateLedger:
		next.Attempt = u.Ledger.Attempt
		next.Metrics = u.Ledger.Metrics
		next.Stages = make(map[string]StageView, len(u.Ledger.Rows))
		for _, row := range u.Ledger.Rows {
			next.Stages[row.Name] = StageView{
				Number:          row.Number,
				Name:            row.Name,
				State:           row.State,
				ElapsedMeasured: row.ElapsedMeasured,
				Elapsed:         row.Elapsed,
				History:         u.Ledger.History[row.Name],
			}
		}
	case UpdateAttemptDeath:
		if u.Seq != 0 && u.Seq <= m.LastSeq {
			return m
		}
		next.Transitions = append(next.Transitions, Transition{
			Kind:    TransitionAttemptDeath,
			Seq:     u.Seq,
			At:      u.AT,
			Attempt: u.Attempt.Attempt,
			Phase:   u.Attempt.Phase,
			Gate:    u.Attempt.Gate,
			Cause:   u.Attempt.Cause,
		})
		if u.Seq > next.LastSeq {
			next.LastSeq = u.Seq
		}
	case UpdateTaskState:
		if u.Seq != 0 && u.Seq <= m.LastSeq {
			return m
		}
		next.TaskState = string(u.TaskState.To)
		next.Transitions = append(next.Transitions, Transition{
			Kind:   TransitionTaskState,
			Seq:    u.Seq,
			At:     u.AT,
			FromTo: [2]string{u.TaskState.From, u.TaskState.To},
		})
		if u.Seq > next.LastSeq {
			next.LastSeq = u.Seq
		}
	default:
		return m
	}
	return next
}

// Rollups counts every recorded stage into its phase, in flow order. The
// phase each stage files under is PhaseOf's answer -- which attributes the
// appended registration stages to the movements whose work they register,
// not to the numeric tail -- so these rollups cannot disagree with the rest
// of the product about what "the atoms phase" did.
func (m Monitor) Rollups() []PhaseRollup {
	rollups := make([]PhaseRollup, len(pipeline.Phases))
	for i, phase := range pipeline.Phases {
		rollups[i].Phase = phase
	}
	for _, stage := range m.Stages {
		phase, ok := pipeline.PhaseOf(stage.Number)
		if !ok {
			continue
		}
		for i := range rollups {
			if rollups[i].Phase != phase {
				continue
			}
			rollups[i].Recorded++
			switch stage.State {
			case pipeline.StateSatisfied:
				rollups[i].Satisfied++
			case pipeline.StateFailed:
				rollups[i].Failed++
			case pipeline.StateBlocked:
				rollups[i].Blocked++
			case pipeline.StateSkipped, pipeline.StateNotImplemented:
				rollups[i].Declined++
			}
		}
	}
	return rollups
}

// Counts totals the whole monitor across phases: the four recorded outcomes
// plus how many stages the flow declares beyond what any attempt has recorded
// yet. Reached is deliberately absent -- "how far did it get" needs the flow's
// ordering, which is the spine's job, not a sum's.
func (m Monitor) Counts() (satisfied, failed, blocked, declined, unrecorded int) {
	for _, stage := range m.Stages {
		switch stage.State {
		case pipeline.StateSatisfied:
			satisfied++
		case pipeline.StateFailed:
			failed++
		case pipeline.StateBlocked:
			blocked++
		case pipeline.StateSkipped, pipeline.StateNotImplemented:
			declined++
		}
	}
	unrecorded = len(pipeline.Flow) - len(m.Stages)
	if unrecorded < 0 {
		unrecorded = 0
	}
	return satisfied, failed, blocked, declined, unrecorded
}

// clone copies the map and slice headers so Reduce can append and assign
// without aliasing its input.
func (m Monitor) clone() Monitor {
	next := Monitor{
		Attempt:     m.Attempt,
		TaskState:   m.TaskState,
		LastSeq:     m.LastSeq,
		Stages:      make(map[string]StageView, len(m.Stages)),
		Transitions: append([]Transition(nil), m.Transitions...),
		Metadata:    append([]MetadataFact(nil), m.Metadata...),
		Metrics:     m.Metrics,
	}
	for name, stage := range m.Stages {
		next.Stages[name] = stage
	}
	return next
}
