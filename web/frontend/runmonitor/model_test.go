package runmonitor

import (
	"testing"
	"time"

	"codeflux.dev/codeflux/internal/events"
	"codeflux.dev/codeflux/internal/pipeline"
	"codeflux.dev/codeflux/web/frontend/pipelineledger"
)

func ledgerRow(number pipeline.Number, name string, state pipeline.State) pipelineledger.StageRow {
	return pipelineledger.StageRow{Number: number, Name: name, State: state}
}

func TestReduceLedgerReplacesWholesaleAndKeysByName(t *testing.T) {
	history := map[string]StageHistory{
		"instructions": {Visits: 3, Failed: 1, ElapsedMeasured: true, Elapsed: 2 * time.Second},
	}
	metrics := RunMetrics{Attempts: 3, Rejections: 1, RecordedSpanMeasured: true, RecordedSpan: time.Minute}
	m := Reduce(NewMonitor(), Update{
		Kind: UpdateLedger,
		Ledger: LedgerUpdate{
			Attempt: 7,
			History: history,
			Metrics: metrics,
			Rows: []pipelineledger.StageRow{
				ledgerRow(pipeline.StageInstructions, "instructions", pipeline.StateSatisfied),
				ledgerRow(pipeline.StageContracts, "contracts", pipeline.StateFailed),
			},
		},
	})
	if m.Attempt != 7 {
		t.Fatalf("Attempt = %d, want 7", m.Attempt)
	}
	if got := len(m.Stages); got != 2 {
		t.Fatalf("len(Stages) = %d, want 2", got)
	}
	contracts, ok := m.Stages["contracts"]
	if !ok {
		t.Fatal("stage keyed by name 'contracts' missing")
	}
	if contracts.State != pipeline.StateFailed || contracts.Number != pipeline.StageContracts {
		t.Fatalf("contracts view = %+v", contracts)
	}
	if got := m.Stages["instructions"].History; got.Visits != 3 || got.Failed != 1 || got.Elapsed != 2*time.Second {
		t.Fatalf("instructions history = %+v", got)
	}
	if m.Metrics != metrics {
		t.Fatalf("metrics = %+v, want %+v", m.Metrics, metrics)
	}
}

// A stale re-read that no longer contains a row must remove it: merging
// would let an outcome the authority no longer reports survive forever.
func TestReduceLedgerSecondReadRemovesAbsentRows(t *testing.T) {
	m := Reduce(NewMonitor(), Update{
		Kind: UpdateLedger,
		Ledger: LedgerUpdate{Rows: []pipelineledger.StageRow{
			ledgerRow(pipeline.StageInstructions, "instructions", pipeline.StateSatisfied),
			ledgerRow(pipeline.StageClarification, "clarification", pipeline.StateSatisfied),
		}},
	})
	m = Reduce(m, Update{
		Kind: UpdateLedger,
		Ledger: LedgerUpdate{Rows: []pipelineledger.StageRow{
			ledgerRow(pipeline.StageInstructions, "instructions", pipeline.StateSatisfied),
		}},
	})
	if _, ok := m.Stages["clarification"]; ok {
		t.Fatal("row absent from the second read survived")
	}
	if _, ok := m.Stages["instructions"]; !ok {
		t.Fatal("present row was dropped")
	}
}

func TestReduceAttemptDeathAppendsTransitionAndAdvancesSeq(t *testing.T) {
	at := time.Date(2026, 8, 23, 7, 0, 53, 0, time.UTC)
	m := Reduce(NewMonitor(), Update{
		Kind: UpdateAttemptDeath, Seq: 41, AT: at,
		Attempt: events.AttemptDeath{
			Attempt: 3, Phase: "planning", Gate: "plan-incomplete",
			Cause: "planned files do not all exist yet",
		},
	})
	if len(m.Transitions) != 1 {
		t.Fatalf("len(Transitions) = %d, want 1", len(m.Transitions))
	}
	got := m.Transitions[0]
	if got.Kind != TransitionAttemptDeath || got.Seq != 41 || got.Gate != "plan-incomplete" || got.Cause == "" {
		t.Fatalf("transition = %+v", got)
	}
	if m.LastSeq != 41 {
		t.Fatalf("LastSeq = %d, want 41", m.LastSeq)
	}
}

// A redelivered event after reconnect must not become a second movement:
// duplication is exactly what the transport's replay controls reproduce,
// and the reducer is where it gets absorbed.
func TestReduceDropsStaleSequences(t *testing.T) {
	m := Reduce(NewMonitor(), Update{
		Kind: UpdateAttemptDeath, Seq: 50,
		Attempt: events.AttemptDeath{Cause: "first"},
	})
	stale := Reduce(m, Update{
		Kind: UpdateAttemptDeath, Seq: 50,
		Attempt: events.AttemptDeath{Cause: "duplicate"},
	})
	if len(stale.Transitions) != 1 {
		t.Fatalf("redelivery produced %d transitions, want 1", len(stale.Transitions))
	}
	fresh := Reduce(m, Update{
		Kind: UpdateAttemptDeath, Seq: 51,
		Attempt: events.AttemptDeath{Cause: "next"},
	})
	if len(fresh.Transitions) != 2 {
		t.Fatalf("fresh event dropped: %d transitions, want 2", len(fresh.Transitions))
	}
}

func TestReduceTaskStateUpdatesStateAndLogs(t *testing.T) {
	m := Reduce(NewMonitor(), Update{
		Kind: UpdateTaskState, Seq: 9,
		TaskState: TaskStateChanged{From: "working", To: "paused"},
	})
	if m.TaskState != "paused" {
		t.Fatalf("TaskState = %q, want paused", m.TaskState)
	}
	if len(m.Transitions) != 1 || m.Transitions[0].Kind != TransitionTaskState {
		t.Fatalf("transitions = %+v", m.Transitions)
	}
}

// Reduce must never alias its input: the projection is rendered while later
// updates are applied, so a shared backing array would let a render observe
// a transition that has not been applied yet.
func TestReduceDoesNotAliasInput(t *testing.T) {
	base := Reduce(NewMonitor(), Update{
		Kind: UpdateAttemptDeath, Seq: 1,
		Attempt: events.AttemptDeath{Cause: "one"},
	})
	next := Reduce(base, Update{
		Kind: UpdateAttemptDeath, Seq: 2,
		Attempt: events.AttemptDeath{Cause: "two"},
	})
	if len(base.Transitions) != 1 {
		t.Fatalf("base gained transitions: %d", len(base.Transitions))
	}
	next.Transitions[0].Cause = "mutated"
	if base.Transitions[0].Cause == "mutated" {
		t.Fatal("base aliases next's transition slice")
	}
}

func TestReduceMetadataReplacesWholesale(t *testing.T) {
	m := Reduce(NewMonitor(), Update{
		Kind: UpdateMetadata,
		Metadata: []MetadataFact{
			{Key: "friendly_name", Value: "outbox delivery"},
			{Key: "model_transport", Value: "api"},
		},
	})
	if got := len(m.Metadata); got != 2 {
		t.Fatalf("len(Metadata) = %d, want 2", got)
	}
	if m.Metadata[0].Key != "friendly_name" || m.Metadata[0].Value != "outbox delivery" {
		t.Fatalf("first fact = %+v", m.Metadata[0])
	}

	// A second read is the authority, exactly as a ledger re-read is: a key
	// the run no longer reports must not survive because it was seen once.
	m = Reduce(m, Update{
		Kind:     UpdateMetadata,
		Metadata: []MetadataFact{{Key: "model_transport", Value: "codex-exec"}},
	})
	if got := len(m.Metadata); got != 1 {
		t.Fatalf("after re-read len(Metadata) = %d, want 1", got)
	}
	if m.Metadata[0].Value != "codex-exec" {
		t.Fatalf("re-read value = %q, want codex-exec", m.Metadata[0].Value)
	}
}

// TestReduceMetadataDoesNotAliasInput guards the same property the ledger
// path has: the caller's slice is copied, so a watcher reusing its buffer
// between polls cannot mutate a monitor it already handed on.
func TestReduceMetadataDoesNotAliasInput(t *testing.T) {
	facts := []MetadataFact{{Key: "operator_name", Value: "Earl Cameron"}}
	m := Reduce(NewMonitor(), Update{Kind: UpdateMetadata, Metadata: facts})
	facts[0].Value = "someone else"
	if m.Metadata[0].Value != "Earl Cameron" {
		t.Fatalf("monitor aliased the caller's slice: %q", m.Metadata[0].Value)
	}
}

// TestReduceMetadataSurvivesOtherUpdates keeps the run's self-description
// from being cleared by the ledger refreshes that arrive every poll: the
// facts are stamped once at rung start and must outlive every later update.
func TestReduceMetadataSurvivesOtherUpdates(t *testing.T) {
	m := Reduce(NewMonitor(), Update{
		Kind:     UpdateMetadata,
		Metadata: []MetadataFact{{Key: "ladder_ticket", Value: "rung-158"}},
	})
	m = Reduce(m, Update{
		Kind: UpdateLedger,
		Ledger: LedgerUpdate{Attempt: 3, Rows: []pipelineledger.StageRow{
			ledgerRow(pipeline.StageInstructions, "instructions", pipeline.StateSatisfied),
		}},
	})
	m = Reduce(m, Update{Kind: UpdateTaskState, Seq: 9, TaskState: TaskStateChanged{From: "planning", To: "coding"}})
	if got := len(m.Metadata); got != 1 || m.Metadata[0].Value != "rung-158" {
		t.Fatalf("metadata lost after later updates: %+v", m.Metadata)
	}
}
