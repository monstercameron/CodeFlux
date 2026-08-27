package storage

// PIPE-151f: the loader an abandoned cascade uses to hand its confirmed
// hostile-review findings to the fallback run. Confirmed AND blocking AND
// never resolved is the exact population -- a demoted or repaired finding is
// spent authority, and handing it forward would constrain the fallback with
// something the cascade itself already discharged.

import (
	"testing"

	"codeflux.dev/codeflux/internal/planning"
)

func TestPIPE151fConfirmedUnresolvedFindingsSurvive(t *testing.T) {
	fixture := createBoundAgentRunFixture(t, 82_151)
	graphID := "planning-151f-findings"
	if err := fixture.repositories.CreatePlanningGraph(t.Context(), CreatePlanningGraph{
		TaskID: fixture.task.ID, RunID: fixture.runID, GraphID: graphID,
		RepositoryRevision: "repo-rev", RequirementRevision: fixture.requirement.Revision,
	}); err != nil {
		t.Fatal(err)
	}
	seed, _ := planning.NewSeed(planning.SeedInput{
		GraphID: graphID, RepositoryRevision: "repo-rev",
		RequirementRevision: fixture.requirement.Revision,
		RequirementBody:     fixture.message.BodyRedacted,
		RequirementSHA256:   fixture.requirement.OriginalBodySHA256,
	})
	seed = clearSeedScreenings(t, fixture.repositories, seed)
	turn := planningDispatch()
	turn.ID, turn.GraphID, turn.DispatchKey, turn.PredecessorRevision =
		"turn-151f", seed.ID, "interface-151f", seed.Revision
	if err := fixture.repositories.RecordPlanningPhaseDispatch(t.Context(), turn); err != nil {
		t.Fatal(err)
	}
	reply, event := `{}`, `{"type":"turn.completed"}`
	if err := fixture.repositories.RecordPlanningPhaseResponse(t.Context(), RecordPlanningPhaseResponse{
		ID: turn.ID, ReplySHA256: planningBodySHA(reply), ReplyRedacted: reply,
		EventSHA256: planningBodySHA(event), EventRedacted: event,
		UsageRedactedJSON: `{}`, DecodeAccepted: true, SemanticAccepted: true,
	}); err != nil {
		t.Fatal(err)
	}
	frontier := planningInterfaceFromSeed(seed)
	if err := fixture.repositories.AcceptPlanningPhase(t.Context(), turn.ID, seed.Revision, frontier, nil); err != nil {
		t.Fatal(err)
	}
	report := "hostile review confirmed two findings, one resolved later"
	review := RecordPlanningPhaseReview{
		ID: "review-151f", GraphID: seed.ID, FrontierRevision: frontier.Revision,
		PhaseTurnID: turn.ID, ReviewerIdentifier: "carson",
		ReviewerProvider: "independent", ReviewerLineage: "hostile", ReviewerRank: 3,
		Status: "blocked", ReportSHA256: planningBodySHA(report), ReportRedacted: report,
	}
	surviving := RecordPlanningHostileReview{
		ID: "row-151f-live", GraphID: seed.ID, FrontierRevision: frontier.Revision,
		PhaseTurnID: turn.ID, PhaseReviewID: review.ID, FindingID: "F-LIVE",
		Severity: "high", ArtifactSpanRedacted: "http body requirement",
		InvariantRedacted:      "output authority comes from the requirement, not from CLI examples",
		CounterexampleRedacted: "the plan invented an HTTP body from CLI output",
		RegressionRedacted:     "assert the requirement's own output channel",
		Disposition:            "confirmed", BlocksSuccessors: true,
	}
	resolved := surviving
	resolved.ID, resolved.FindingID = "row-151f-resolved", "F-RESOLVED"
	if err := fixture.repositories.RecordSealedPlanningPhaseReview(t.Context(), RecordSealedPlanningPhaseReview{
		Review: review, Findings: []RecordPlanningHostileReview{surviving, resolved},
	}); err != nil {
		t.Fatal(err)
	}
	// Resolve one of the two, the way a repair acceptance does.
	if _, err := fixture.repositories.database.sql.ExecContext(t.Context(),
		`INSERT INTO planning_hostile_review_resolutions (
			review_id, resolver_turn_id, resolved_frontier_revision,
			evidence_redacted, created_at_unix_micros
		) VALUES (?, ?, ?, ?, 1)`,
		resolved.ID, turn.ID, frontier.Revision, "repaired"); err != nil {
		t.Fatal(err)
	}

	findings, err := fixture.repositories.ListConfirmedUnresolvedPlanningFindings(t.Context(), graphID)
	if err != nil {
		t.Fatal(err)
	}
	if len(findings) != 1 {
		t.Fatalf("the fallback inherits %d finding(s), want exactly the unresolved one", len(findings))
	}
	if findings[0].FindingID != "F-LIVE" || !findings[0].BlocksSuccessors ||
		findings[0].Disposition != "confirmed" {
		t.Fatalf("the surviving finding is not the confirmed unresolved one: %+v", findings[0])
	}
	if findings[0].InvariantRedacted != surviving.InvariantRedacted ||
		findings[0].CounterexampleRedacted != surviving.CounterexampleRedacted {
		t.Fatal("the finding's substance did not survive the read")
	}

	// A graph with nothing confirmed hands nothing forward.
	empty, err := fixture.repositories.ListConfirmedUnresolvedPlanningFindings(t.Context(), "planning-151f-absent")
	if err != nil {
		t.Fatal(err)
	}
	if len(empty) != 0 {
		t.Fatalf("an absent graph produced findings: %v", empty)
	}
}
