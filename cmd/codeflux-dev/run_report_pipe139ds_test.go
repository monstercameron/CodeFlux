package main

import (
	"bytes"
	"context"
	"strings"
	"testing"
	"time"

	"codeflux.dev/codeflux/internal/domain"
)

// PIPE-139ds. loadRunReportPlanningJournal's isolation and the schema's
// corrupt-cross-graph refusal are proven with real SQLite fixtures in
// internal/storage (TestPIPE139ds_TwoRunsPlanningJournalNeverBleedsAcrossInspect,
// TestPIPE139ds_EqualTimestampTurnOrderingIsDeterministic,
// TestPIPE139ds_TruncationIsDetected,
// TestPIPE139ds_CorruptCrossGraphReferenceIsRefusedByTheSchema) because that
// is where the query and the schema constraint actually live. These tests
// close the renderer-side half of the same ticket: NULL/state semantics for
// a turn that never got a decode/semantic result or an accepted revision,
// and the exact three-way "unrecorded / provider / coordinator-derivation"
// distinction the ticket's sibling (PIPE-139dr) requires never default to a
// provider claim.

func TestPIPE139ds_RejectedTurnWithNoDecodeOrAcceptedRevisionRendersSafely(t *testing.T) {
	taskID, err := domain.ParseTaskID("tsk_019fe947-6420-7888-93b5-058d8e0a1594")
	if err != nil {
		t.Fatal(err)
	}
	at := time.Date(2026, 8, 21, 12, 0, 0, 0, time.UTC)
	data := runReportData{
		Task:           runReportTask{ID: taskID, State: "running", CreatedAt: at},
		Run:            runReportRun{ID: "run-rejected", State: "running", CreatedAt: at},
		PlanningGraphs: []runReportPlanningGraph{{ID: "graph-rejected", RunID: "run-rejected", State: "planning", RepositoryRevision: "repo-a", RequirementRevision: 1, CurrentRevision: 1, CreatedAt: at, UpdatedAt: at}},
		PlanningTurns: []runReportPlanningTurn{{
			ID: "turn-rejected", GraphID: "graph-rejected", Phase: "interface", Subject: "CLI",
			State: "rejected", DispatchKey: "interface/attempt-1", Model: "gpt-5.6-sol", Provider: "codex",
			Lineage: "sol", ProducerRank: 33, Effort: "low", RouteBasis: "complex boundary",
			PromptSHA: "provider-sha", ReplayPromptSHA: "replay-sha", SchemaSHA: "schema-sha",
			// DecodeResult, SemanticResult, ReplySHA, EventSHA, UsageJSON, and
			// AcceptedRevision are all deliberately left zero-valued: a
			// rejected turn never decoded, never got a semantic result, and
			// never advanced the frontier.
			Rejection:           "malformed reply: missing required field",
			PredecessorRevision: 1, CreatedAt: at, UpdatedAt: at.Add(time.Second),
		}},
	}
	var report bytes.Buffer
	if err := writeRunReport(context.Background(), &report, data, reportLayers{Full: true}, nil); err != nil {
		t.Fatal(err)
	}
	rendered := report.String()
	for _, required := range []string{
		"TURN turn-rejected  phase=interface [REJECTED]",
		"predecessor/accepted revision: 1 / -",
		"decode/semantic: - / -",
		"rejection: malformed reply: missing required field",
	} {
		if !strings.Contains(rendered, required) {
			t.Errorf("report missing %q:\n%s", required, rendered)
		}
	}
	// A turn that never accepted a revision never had a chance for a host
	// gate correction to apply to it; the annotation-count line is specific
	// to accepted turns and must not appear for one that was rejected.
	if strings.Contains(rendered, "host gate annotations:") {
		t.Errorf("a rejected, never-accepted turn rendered a host gate annotation count:\n%s", rendered)
	}
}

func TestPIPE139ds_TurnSourceRendersExactlyThreeDistinctClaimsNeverAFabricatedDefault(t *testing.T) {
	taskID, err := domain.ParseTaskID("tsk_019fe947-6420-7888-93b5-058d8e0a1594")
	if err != nil {
		t.Fatal(err)
	}
	at := time.Date(2026, 8, 21, 12, 0, 0, 0, time.UTC)
	baseTurn := runReportPlanningTurn{
		GraphID: "graph-source", Phase: "interface", Subject: "CLI", State: "accepted",
		DispatchKey: "interface/attempt-1", Model: "gpt-5.6-sol", Provider: "codex", Lineage: "sol",
		ProducerRank: 33, Effort: "low", RouteBasis: "complex boundary", PromptSHA: "provider-sha",
		ReplayPromptSHA: "replay-sha", SchemaSHA: "schema-sha", PredecessorRevision: 1, AcceptedRevision: 2,
		CreatedAt: at, UpdatedAt: at,
	}

	for _, test := range []struct {
		name   string
		mutate func(*runReportPlanningTurn)
		want   string
		reject []string
	}{
		{
			name:   "legacy row with no recorded turn source",
			mutate: func(turn *runReportPlanningTurn) { turn.ID, turn.TurnSource = "turn-legacy", "" },
			want:   "response source: unrecorded",
			reject: []string{"response source: provider", "source: coordinator derivation"},
		},
		{
			name:   "live provider turn",
			mutate: func(turn *runReportPlanningTurn) { turn.ID, turn.TurnSource = "turn-provider", "provider" },
			want:   "response source: provider (retained turn source)",
			reject: []string{"response source: unrecorded", "source: coordinator derivation"},
		},
		{
			name: "coordinator derivation turn",
			mutate: func(turn *runReportPlanningTurn) {
				turn.ID, turn.TurnSource = "turn-derived", "coordinator-derivation"
				turn.DerivationRuleID, turn.DerivationRuleVersion = "behavior-from-architecture", "v1"
			},
			want:   "source: coordinator derivation rule=behavior-from-architecture version=v1 (zero provider usage)",
			reject: []string{"response source: unrecorded", "response source: provider"},
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			turn := baseTurn
			test.mutate(&turn)
			data := runReportData{
				Task: runReportTask{ID: taskID, State: "running", CreatedAt: at},
				Run:  runReportRun{ID: "run-source", State: "running", CreatedAt: at},
				PlanningGraphs: []runReportPlanningGraph{{
					ID: "graph-source", RunID: "run-source", State: "planning",
					RepositoryRevision: "repo-a", RequirementRevision: 1, CurrentRevision: 2,
					CreatedAt: at, UpdatedAt: at,
				}},
				PlanningTurns: []runReportPlanningTurn{turn},
			}
			var report bytes.Buffer
			if err := writeRunReport(context.Background(), &report, data, reportLayers{Full: true}, nil); err != nil {
				t.Fatal(err)
			}
			rendered := report.String()
			if !strings.Contains(rendered, test.want) {
				t.Errorf("%s: report missing %q:\n%s", test.name, test.want, rendered)
			}
			for _, forbidden := range test.reject {
				if strings.Contains(rendered, forbidden) {
					t.Errorf("%s: report wrongly claimed %q:\n%s", test.name, forbidden, rendered)
				}
			}
		})
	}
}
