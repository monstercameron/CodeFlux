package main

import (
	"bytes"
	"strings"
	"testing"
)

// TestPIPE139cu_PhasePartialReportRefusesUnknownTurn proves a partial report
// cannot be built for a turn identity the run's retained planning journal
// never saw -- the base case of "cannot be reviewed."
func TestPIPE139cu_PhasePartialReportRefusesUnknownTurn(t *testing.T) {
	data := runReportData{
		PlanningTurns: []runReportPlanningTurn{{ID: "turn-real", GraphID: "graph-a", DispatchKey: "interface/1", PromptSHA: "sha"}},
	}
	if _, err := buildRunReportPlanningPhasePartial(data, "turn-missing"); err == nil ||
		!strings.Contains(err.Error(), `turn "turn-missing" is not retained`) {
		t.Fatalf("unknown-turn error = %v", err)
	}
	if _, err := buildRunReportPlanningPhasePartial(data, "   "); err == nil ||
		!strings.Contains(err.Error(), "no turn identity was requested") {
		t.Fatalf("blank-turn error = %v", err)
	}
}

// TestPIPE139cu_PhasePartialReportRefusesMissingInputs proves a turn
// retained with no dispatch key or no prompt digest -- either boundary-
// unlike-real-data case a defect in retention could produce -- is refused
// rather than silently rendered as reviewable.
func TestPIPE139cu_PhasePartialReportRefusesMissingInputs(t *testing.T) {
	t.Run("missing dispatch key", func(t *testing.T) {
		data := runReportData{PlanningTurns: []runReportPlanningTurn{
			{ID: "turn-a", GraphID: "graph-a", DispatchKey: "", PromptSHA: "sha"},
		}}
		if _, err := buildRunReportPlanningPhasePartial(data, "turn-a"); err == nil ||
			!strings.Contains(err.Error(), "phase inputs unknown") {
			t.Fatalf("error = %v", err)
		}
	})
	t.Run("missing both prompt digests", func(t *testing.T) {
		data := runReportData{PlanningTurns: []runReportPlanningTurn{
			{ID: "turn-a", GraphID: "graph-a", DispatchKey: "interface/1", PromptSHA: "", ReplayPromptSHA: ""},
		}}
		if _, err := buildRunReportPlanningPhasePartial(data, "turn-a"); err == nil ||
			!strings.Contains(err.Error(), "retains no provider or replay prompt digest") {
			t.Fatalf("error = %v", err)
		}
	})
	t.Run("replay prompt digest alone is sufficient", func(t *testing.T) {
		data := runReportData{PlanningTurns: []runReportPlanningTurn{
			{ID: "turn-a", GraphID: "graph-a", State: "dispatched", DispatchKey: "interface/1", ReplayPromptSHA: "replay-sha"},
		}}
		if _, err := buildRunReportPlanningPhasePartial(data, "turn-a"); err != nil {
			t.Fatalf("unexpected refusal: %v", err)
		}
	})
}

// TestPIPE139cu_PhasePartialReportRefusesAcceptedTurnWithoutAcceptedRevision
// proves an accepted turn retaining no accepted frontier revision -- so
// there is nothing a review could actually have cleared -- is refused
// rather than reported as having accepted claims.
func TestPIPE139cu_PhasePartialReportRefusesAcceptedTurnWithoutAcceptedRevision(t *testing.T) {
	data := runReportData{PlanningTurns: []runReportPlanningTurn{
		{ID: "turn-a", GraphID: "graph-a", State: "accepted", DispatchKey: "interface/1", PromptSHA: "sha", AcceptedRevision: 0},
	}}
	if _, err := buildRunReportPlanningPhasePartial(data, "turn-a"); err == nil ||
		!strings.Contains(err.Error(), "accepted claims unknown") {
		t.Fatalf("error = %v", err)
	}
}

// TestPIPE139cu_PhasePartialReportRefusesCrossGraphFinding proves a finding
// whose graph ID diverges from its own turn's graph -- a corrupt or
// cross-graph-bled retained record -- is refused rather than silently
// included as this phase's obligation, mirroring
// TestRunReportRejectsCrossGraphPlanningAuthorityLinks's guarantee for the
// full run report.
func TestPIPE139cu_PhasePartialReportRefusesCrossGraphFinding(t *testing.T) {
	data := runReportData{
		PlanningTurns: []runReportPlanningTurn{
			{ID: "turn-a", GraphID: "graph-a", DispatchKey: "interface/1", PromptSHA: "sha"},
		},
		PlanningFindings: []runReportPlanningFinding{
			{FindingID: "IF-1", GraphID: "graph-b", TurnID: "turn-a", Disposition: "confirmed"},
		},
	}
	if _, err := buildRunReportPlanningPhasePartial(data, "turn-a"); err == nil ||
		!strings.Contains(err.Error(), "crosses graph boundary") {
		t.Fatalf("error = %v", err)
	}
}

// TestPIPE139cu_PhasePartialReportSurfacesOutstandingConfirmedFindings
// proves the report's actual purpose: a confirmed finding with no resolution
// yet is surfaced as outstanding, a resolved one is not, and a
// non-confirmed disposition (duplicate/unsupported/accepted-limitation) is
// never treated as a live obligation. None of this is a refusal condition --
// only a determinable render.
func TestPIPE139cu_PhasePartialReportSurfacesOutstandingConfirmedFindings(t *testing.T) {
	data := runReportData{
		PlanningTurns: []runReportPlanningTurn{
			{ID: "turn-a", GraphID: "graph-a", Phase: "interface", Subject: "CLI", State: "dispatched", DispatchKey: "interface/1", PromptSHA: "sha"},
		},
		PlanningFindings: []runReportPlanningFinding{
			{FindingID: "IF-1", GraphID: "graph-a", TurnID: "turn-a", ReviewID: "review-1", Disposition: "confirmed", FrontierRevision: 3, Severity: "blocker"},
			{FindingID: "IF-2", GraphID: "graph-a", TurnID: "turn-a", ReviewID: "review-2", Disposition: "confirmed", FrontierRevision: 5, Severity: "blocker"},
			{FindingID: "IF-3", GraphID: "graph-a", TurnID: "turn-a", ReviewID: "review-3", Disposition: "unsupported", FrontierRevision: 1, Severity: "minor"},
			{FindingID: "IF-4", GraphID: "graph-a", TurnID: "turn-other", ReviewID: "review-4", Disposition: "confirmed", FrontierRevision: 1, Severity: "blocker"},
		},
		PlanningResolutions: []runReportPlanningResolution{
			// review-1 is resolved AT its finding's own frontier: cleared.
			{GraphID: "graph-a", ReviewID: "review-1", ResolvedFrontierRevision: 3},
			// review-2's resolution has not yet reached the finding's frontier: still outstanding.
			{GraphID: "graph-a", ReviewID: "review-2", ResolvedFrontierRevision: 4},
		},
	}
	partial, err := buildRunReportPlanningPhasePartial(data, "turn-a")
	if err != nil {
		t.Fatal(err)
	}
	if len(partial.OutstandingFindings) != 1 || partial.OutstandingFindings[0].FindingID != "IF-2" {
		t.Fatalf("outstanding findings = %#v, want only IF-2", partial.OutstandingFindings)
	}
}

// TestPIPE139cu_PhasePartialReportRendersDeterministically proves the same
// retained facts render byte-identical text every time, and that an empty
// obligation set is rendered explicitly rather than as a blank section.
func TestPIPE139cu_PhasePartialReportRendersDeterministically(t *testing.T) {
	data := runReportData{PlanningTurns: []runReportPlanningTurn{{
		ID: "turn-a", GraphID: "graph-a", Phase: "interface", Subject: "CLI catalog",
		State: "accepted", DispatchKey: "interface/1", RouteBasis: "complex boundary",
		PromptSHA: "provider-sha", ReplayPromptSHA: "replay-sha", ReplySHA: "reply-sha",
		DecodeResult: "accepted", SemanticResult: "accepted",
		PredecessorRevision: 2, AcceptedRevision: 3,
	}}}
	partial, err := buildRunReportPlanningPhasePartial(data, "turn-a")
	if err != nil {
		t.Fatal(err)
	}
	var first, second bytes.Buffer
	if err := writeRunReportPlanningPhasePartial(&first, partial); err != nil {
		t.Fatal(err)
	}
	if err := writeRunReportPlanningPhasePartial(&second, partial); err != nil {
		t.Fatal(err)
	}
	if first.String() != second.String() {
		t.Fatalf("non-deterministic render:\nfirst:  %q\nsecond: %q", first.String(), second.String())
	}
	for _, required := range []string{
		"PLANNING PHASE PARTIAL REPORT: turn=turn-a phase=interface subject=CLI catalog state=accepted",
		"INPUTS CONSUMED", "predecessor revision: 2", "dispatch key: interface/1",
		"provider prompt sha256: provider-sha", "replay prompt sha256: replay-sha",
		"ACCEPTED CLAIMS", "accepted frontier revision: 3", "reply sha256: reply-sha",
		"OUTSTANDING OBLIGATIONS", "(none outstanding)",
	} {
		if !strings.Contains(first.String(), required) {
			t.Errorf("partial report missing %q:\n%s", required, first.String())
		}
	}
}

// TestPIPE139cu_PhasePartialReportRendersNonAcceptedStateExplicitly proves a
// dispatched-but-not-yet-accepted turn's ACCEPTED CLAIMS section says so
// explicitly instead of printing zero values that could be misread as a
// real accepted revision of 0.
func TestPIPE139cu_PhasePartialReportRendersNonAcceptedStateExplicitly(t *testing.T) {
	data := runReportData{PlanningTurns: []runReportPlanningTurn{{
		ID: "turn-a", GraphID: "graph-a", Phase: "interface", State: "dispatched",
		DispatchKey: "interface/1", PromptSHA: "sha",
	}}}
	partial, err := buildRunReportPlanningPhasePartial(data, "turn-a")
	if err != nil {
		t.Fatal(err)
	}
	var report bytes.Buffer
	if err := writeRunReportPlanningPhasePartial(&report, partial); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(report.String(), "(none: turn state is dispatched, not accepted)") {
		t.Fatalf("report did not say claims are absent explicitly:\n%s", report.String())
	}
}
