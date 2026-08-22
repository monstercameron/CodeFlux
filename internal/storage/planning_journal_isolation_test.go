package storage

import (
	"fmt"
	"testing"

	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/planning"
)

// provisionBoundRunOnSharedRepositories builds one complete task+run on an
// ALREADY-OPEN repositories handle, rather than opening its own database the
// way createBoundAgentRunFixture does. PIPE-139ds needs two runs inside the
// SAME database to prove Inspect() scoping actually isolates them --
// two calls to createBoundAgentRunFixture each open their own temp SQLite
// file, which would make isolation trivially true and prove nothing about
// the WHERE clause under test.
func provisionBoundRunOnSharedRepositories(
	t *testing.T, repositories *Repositories, base int,
) boundAgentRunFixture {
	t.Helper()
	body := "Implement WidgetB in internal/widgetb.go if needed.\n" +
		"`WidgetB` must return the configured value.\n" +
		"go test ./internal/widgetb\n" +
		"Acceptance: the targeted package tests pass."
	projectID := testProjectID(t, base)
	repositoryID := testRepositoryID(t, base+1)
	mustCreateProjectRepository(t, repositories, projectID, repositoryID)
	threadID := testThreadID(t, base+2)
	if _, err := repositories.CreateThread(t.Context(), CreateThread{
		ID: threadID, ProjectID: projectID, RepositoryID: repositoryID,
		Title: "Shared-database run fixture",
	}); err != nil {
		t.Fatal(err)
	}
	analysis, err := AnalyzeTaskRequirement(body)
	if err != nil {
		t.Fatal(err)
	}
	message, err := repositories.AppendMessage(t.Context(), AppendMessage{
		ID: testMessageID(t, base+3), ThreadID: threadID,
		Role: MessageRoleUser, BodyRedacted: body,
		IdempotencyKey: fmt.Sprintf("shared-run-message-%d", base),
	})
	if err != nil {
		t.Fatal(err)
	}
	task, err := repositories.CreateTask(t.Context(), CreateTask{
		ID: testTaskID(t, base+4), ThreadID: threadID,
		RepositoryID: repositoryID, RequestMessageID: &message.ID,
		PolicyPreset:      domain.PolicyPresetBalanced,
		ReasoningEffort:   domain.ReasoningEffortStandard,
		RiskLevel:         analysis.RiskLevel,
		RequiredAssurance: domain.AssuranceLevelRuntimeOnly,
		IdempotencyKey:    fmt.Sprintf("shared-run-task-%d", base),
	})
	if err != nil {
		t.Fatal(err)
	}
	requirement, err := repositories.RecordTaskRequirement(t.Context(), RecordTaskRequirement{
		TaskID: task.ID, MessageID: message.ID, Analysis: analysis,
		IdempotencyKey: fmt.Sprintf("shared-run-requirement-%d", base),
	})
	if err != nil {
		t.Fatal(err)
	}
	contextInput := validContextManifestInput(repositoryID)
	contextInput.ID = fmt.Sprintf("%064x", base)
	contextInput.RepositoryRevision = fmt.Sprintf("%040x", base)
	contextInput.RequirementSHA256 = requirement.OriginalBodySHA256
	if _, err := repositories.RecordContextManifest(t.Context(), contextInput); err != nil {
		t.Fatal(err)
	}
	policyRevision, forecastRevision, budgetID := recordPreflightInputs(t, repositories, task, base+10, nil)
	task = transitionTaskFixtureToReady(t, repositories, task, base+30)
	preflight, err := repositories.PrepareTaskExecution(t.Context(), PrepareTaskExecution{
		TaskID: task.ID, ExpectedTaskRevision: task.Revision,
		PolicyRevision: policyRevision.Revision, ForecastRevision: forecastRevision.Revision,
		BudgetID: budgetID, BudgetLimitRevision: 0,
		IdempotencyKey: fmt.Sprintf("shared-run-preflight-%d", base),
	})
	if err != nil {
		t.Fatal(err)
	}
	runID, err := domain.NewRunID()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := repositories.StartPreparedTaskRun(t.Context(), StartPreparedTaskRun{
		RunID: runID, EventID: testEventID(t, base+40),
		TaskID: task.ID, PreflightRevision: preflight.Revision,
		ExpectedTaskRevision: task.Revision, Attempt: 1,
		IdempotencyKey:      fmt.Sprintf("shared-run-start-%d", base),
		EventIdempotencyKey: fmt.Sprintf("shared-run-start-event-%d", base),
	}); err != nil {
		t.Fatal(err)
	}
	return boundAgentRunFixture{
		agentPlanFixture: agentPlanFixture{
			repositories: repositories, task: task, message: message, requirement: requirement,
		},
		runID: runID,
	}
}

// planningJournalFixture is one fully-populated planning journal: a graph,
// an accepted turn, a blocked review with one confirmed finding, a repair
// turn, and the cleared review that resolves the finding.
type planningJournalFixture struct {
	graphID          string
	turnID           string
	blockedReviewID  string
	findingRowID     string
	repairTurnID     string
	clearedReviewID  string
	acceptedRevision uint64
	repairedRevision uint64
}

func provisionPlanningJournalFixture(
	t *testing.T, fixture boundAgentRunFixture, graphID string, base int,
) planningJournalFixture {
	t.Helper()
	if err := fixture.repositories.CreatePlanningGraph(t.Context(), CreatePlanningGraph{
		TaskID: fixture.task.ID, RunID: fixture.runID, GraphID: graphID,
		RepositoryRevision: "repo-rev", RequirementRevision: fixture.requirement.Revision,
	}); err != nil {
		t.Fatal(err)
	}
	seed, err := planning.NewSeed(planning.SeedInput{
		GraphID: graphID, RepositoryRevision: "repo-rev",
		RequirementRevision: fixture.requirement.Revision, RequirementBody: fixture.message.BodyRedacted,
		RequirementSHA256: fixture.requirement.OriginalBodySHA256,
	})
	if err != nil {
		t.Fatal(err)
	}
	seed = clearSeedScreenings(t, fixture.repositories, seed)
	turn := planningDispatch()
	turn.ID = fmt.Sprintf("turn-journal-%d", base)
	turn.GraphID, turn.DispatchKey = graphID, fmt.Sprintf("journal-dispatch-%d", base)
	turn.PredecessorRevision = seed.Revision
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
	reviewID := fmt.Sprintf("review-journal-%d", base)
	findingRowID := fmt.Sprintf("finding-journal-%d", base)
	report := fmt.Sprintf("blocking defect %d", base)
	review := RecordPlanningPhaseReview{
		ID: reviewID, GraphID: graphID, FrontierRevision: frontier.Revision, PhaseTurnID: turn.ID,
		ReviewerIdentifier: "carson", ReviewerProvider: "independent", ReviewerLineage: "hostile",
		ReviewerRank: 3, Status: "blocked", ReportSHA256: planningBodySHA(report), ReportRedacted: report,
	}
	finding := RecordPlanningHostileReview{
		ID: findingRowID, GraphID: graphID, FrontierRevision: frontier.Revision, PhaseTurnID: turn.ID,
		PhaseReviewID: reviewID, FindingID: fmt.Sprintf("F-%d", base),
		Severity: "high", ArtifactSpanRedacted: "span", InvariantRedacted: "invariant",
		CounterexampleRedacted: "counterexample", RegressionRedacted: "regression",
		Disposition: "confirmed", BlocksSuccessors: true,
	}
	if err := fixture.repositories.RecordSealedPlanningPhaseReview(t.Context(), RecordSealedPlanningPhaseReview{
		Review: review, Findings: []RecordPlanningHostileReview{finding},
	}); err != nil {
		t.Fatal(err)
	}
	repairTurn := planningDispatch()
	repairTurn.ID = fmt.Sprintf("turn-journal-repair-%d", base)
	repairTurn.GraphID, repairTurn.DispatchKey = graphID, fmt.Sprintf("journal-repair-dispatch-%d", base)
	repairTurn.PredecessorRevision, repairTurn.Phase, repairTurn.RepairReviewID = frontier.Revision, planning.PhaseInterface, reviewID
	if err := fixture.repositories.RecordPlanningPhaseDispatch(t.Context(), repairTurn); err != nil {
		t.Fatal(err)
	}
	if err := fixture.repositories.RecordPlanningPhaseResponse(t.Context(), RecordPlanningPhaseResponse{
		ID: repairTurn.ID, ReplySHA256: planningBodySHA(reply), ReplyRedacted: reply,
		EventSHA256: planningBodySHA(event), EventRedacted: event,
		UsageRedactedJSON: `{}`, DecodeAccepted: true, SemanticAccepted: true,
	}); err != nil {
		t.Fatal(err)
	}
	repairedFrontier := frontier
	repairedFrontier.Revision++
	repairedFrontier.Nodes = append([]planning.Node(nil), frontier.Nodes...)
	repairedFrontier.Nodes[1].State = planning.NodeInvalidated
	repairedFrontier.Obligations = append([]planning.Obligation(nil), frontier.Obligations...)
	repairedFrontier.Obligations[1].State = planning.ObligationSuperseded
	repairedFrontier.Obligations[1].SupersededByID = fmt.Sprintf("o-interface-corrected-%d", base)
	correctedID := fmt.Sprintf("interface-corrected-%d", base)
	correctedObligationID := fmt.Sprintf("o-interface-corrected-%d", base)
	repairedFrontier.Nodes = append(repairedFrontier.Nodes, planning.Node{
		ID: correctedID, Kind: planning.NodeArtifact, Phase: planning.PhaseInterface,
		State: planning.NodeAccepted, Authority: planning.AuthorityModel, Claim: planning.ClaimInterface,
		Subject: "corrected stdout greeting", RepositoryRevision: repairedFrontier.RepositoryRevision,
		Interface:             frontier.Nodes[1].Interface,
		InputObligationIDs:    []string{frontier.Obligations[0].ID, frontier.Obligations[1].ID},
		ProducedObligationIDs: []string{correctedObligationID},
	})
	repairedFrontier.Obligations = append(repairedFrontier.Obligations, planning.Obligation{
		ID: correctedObligationID, Claim: planning.ClaimInterface, Statement: "corrected stdout interface",
		Authority: planning.AuthorityModel, SourceNodeID: correctedID, State: planning.ObligationActive,
	})
	repairedFrontier.Edges = append(append([]planning.Edge(nil), frontier.Edges...),
		planning.Edge{From: "interface", To: correctedID, Kind: planning.EdgeRefines},
		planning.Edge{From: repairedFrontier.Nodes[0].ID, To: correctedID, Kind: planning.EdgeGroundedIn})
	repairedFrontier.Dispositions = append(append([]planning.Disposition(nil), frontier.Dispositions...),
		planning.Disposition{PhaseNodeID: correctedID, InputObligationID: frontier.Obligations[0].ID, Kind: planning.DispositionPreserved, OutputObligationIDs: []string{frontier.Obligations[0].ID}, Evidence: "preserve exact user requirement"},
		planning.Disposition{PhaseNodeID: correctedID, InputObligationID: frontier.Obligations[1].ID, Kind: planning.DispositionSuperseded, OutputObligationIDs: []string{correctedObligationID}, Evidence: "repair blocked interface"})
	if err := fixture.repositories.AcceptPlanningPhase(t.Context(), repairTurn.ID, frontier.Revision, repairedFrontier, nil); err != nil {
		t.Fatal(err)
	}
	clearedReviewID := fmt.Sprintf("review-journal-cleared-%d", base)
	clearReport := fmt.Sprintf("independent re-review cleared repair %d", base)
	clearReview := RecordPlanningPhaseReview{
		ID: clearedReviewID, GraphID: graphID, FrontierRevision: repairedFrontier.Revision, PhaseTurnID: repairTurn.ID,
		ReviewerIdentifier: "dana", ReviewerProvider: "independent-two", ReviewerLineage: "fresh-audit",
		ReviewerRank: 3, Status: "cleared", ReportSHA256: planningBodySHA(clearReport), ReportRedacted: clearReport,
	}
	if err := fixture.repositories.RecordSealedPlanningPhaseReview(t.Context(), RecordSealedPlanningPhaseReview{Review: clearReview}); err != nil {
		t.Fatal(err)
	}
	return planningJournalFixture{
		graphID: graphID, turnID: turn.ID, blockedReviewID: reviewID, findingRowID: findingRowID,
		repairTurnID: repairTurn.ID, clearedReviewID: clearedReviewID,
		acceptedRevision: frontier.Revision, repairedRevision: repairedFrontier.Revision,
	}
}

func inspectPlanningEntityStrings(
	t *testing.T, repositories *Repositories, entity InspectionEntity, taskID domain.TaskID, runID domain.RunID, field string,
) []string {
	t.Helper()
	result, err := repositories.Inspect(t.Context(), InspectionQuery{
		Entity: entity, TaskID: taskID.String(), RunID: runID.String(), Limit: 100,
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.Truncated {
		t.Fatalf("inspection of %s truncated unexpectedly", entity)
	}
	values := make([]string, 0, len(result.Rows))
	for _, row := range result.Rows {
		values = append(values, row.Fields[field])
	}
	return values
}

func TestPIPE139ds_TwoRunsPlanningJournalNeverBleedsAcrossInspect(t *testing.T) {
	repositories := openTestRepositories(t)
	runA := provisionBoundRunOnSharedRepositories(t, repositories, 950_001)
	runB := provisionBoundRunOnSharedRepositories(t, repositories, 950_101)
	journalA := provisionPlanningJournalFixture(t, runA, "planning-isolation-a", 950_001)
	journalB := provisionPlanningJournalFixture(t, runB, "planning-isolation-b", 950_101)

	for _, check := range []struct {
		entity InspectionEntity
		field  string
		wantA  string
		wantB  string
	}{
		{InspectPlanningGraph, "id", journalA.graphID, journalB.graphID},
		{InspectPlanningPhaseTurn, "id", journalA.turnID, journalB.turnID},
		{InspectPlanningPhaseReview, "id", journalA.blockedReviewID, journalB.blockedReviewID},
		{InspectPlanningHostileReview, "id", journalA.findingRowID, journalB.findingRowID},
		{InspectPlanningReviewResolution, "review_id", journalA.findingRowID, journalB.findingRowID},
	} {
		valuesForA := inspectPlanningEntityStrings(t, repositories, check.entity, runA.task.ID, runA.runID, check.field)
		valuesForB := inspectPlanningEntityStrings(t, repositories, check.entity, runB.task.ID, runB.runID, check.field)
		if !containsString(valuesForA, check.wantA) {
			t.Fatalf("%s: run A's own %s %q missing from its own report: %v", check.entity, check.field, check.wantA, valuesForA)
		}
		if containsString(valuesForA, check.wantB) {
			t.Fatalf("%s: run A's report leaked run B's %s %q: %v", check.entity, check.field, check.wantB, valuesForA)
		}
		if !containsString(valuesForB, check.wantB) {
			t.Fatalf("%s: run B's own %s %q missing from its own report: %v", check.entity, check.field, check.wantB, valuesForB)
		}
		if containsString(valuesForB, check.wantA) {
			t.Fatalf("%s: run B's report leaked run A's %s %q: %v", check.entity, check.field, check.wantA, valuesForB)
		}
	}

	// The repair/review/finding/resolution linkage itself: the finding this
	// run's review confirmed is the exact one this run's resolution closed,
	// and it is closed by this run's own repair turn -- not the other run's.
	resolutionsForA, err := repositories.Inspect(t.Context(), InspectionQuery{
		Entity: InspectPlanningReviewResolution, TaskID: runA.task.ID.String(), RunID: runA.runID.String(), Limit: 10,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(resolutionsForA.Rows) != 1 || resolutionsForA.Rows[0].Fields["review_id"] != journalA.findingRowID ||
		resolutionsForA.Rows[0].Fields["resolver_turn_id"] != journalA.repairTurnID {
		t.Fatalf("run A resolution linkage = %#v", resolutionsForA.Rows)
	}
}

func TestPIPE139ds_EqualTimestampTurnOrderingIsDeterministic(t *testing.T) {
	fixture := createBoundAgentRunFixture(t, 950_201)
	// Each turn lives on its OWN graph: a single graph only ever has one
	// live turn per (predecessor revision, phase), so two turns that need to
	// coexist unresolved -- to be raced against each other below -- cannot
	// share a graph. What is under test is the ORDER BY tiebreaker in
	// Inspect(), which is graph-agnostic, so this does not weaken the proof.
	dispatchSoloTurn := func(id, graphID string) RecordPlanningPhaseDispatch {
		if err := fixture.repositories.CreatePlanningGraph(t.Context(), CreatePlanningGraph{
			TaskID: fixture.task.ID, RunID: fixture.runID, GraphID: graphID,
			RepositoryRevision: "repo-rev", RequirementRevision: fixture.requirement.Revision,
		}); err != nil {
			t.Fatal(err)
		}
		seed, err := planning.NewSeed(planning.SeedInput{
			GraphID: graphID, RepositoryRevision: "repo-rev",
			RequirementRevision: fixture.requirement.Revision, RequirementBody: fixture.message.BodyRedacted,
			RequirementSHA256: fixture.requirement.OriginalBodySHA256,
		})
		if err != nil {
			t.Fatal(err)
		}
		seed = clearSeedScreenings(t, fixture.repositories, seed)
		turn := planningDispatch()
		turn.ID, turn.GraphID, turn.DispatchKey = id, graphID, "equal-ts-"+id
		turn.PredecessorRevision = seed.Revision
		if err := fixture.repositories.RecordPlanningPhaseDispatch(t.Context(), turn); err != nil {
			t.Fatal(err)
		}
		return turn
	}
	// The case under test: two turns forced to the exact same
	// created_at_unix_micros -- the timestamp alone can no longer order
	// them, so this exposes an unstable sort that a bare ORDER BY
	// created_at would have.
	turnLow := dispatchSoloTurn("turn-equal-ts-a-low", "planning-equal-ts-a")
	turnHigh := dispatchSoloTurn("turn-equal-ts-b-high", "planning-equal-ts-b")
	const forcedTimestamp = 1_700_000_000_000_000
	for _, id := range []string{turnLow.ID, turnHigh.ID} {
		if _, err := fixture.repositories.database.sql.ExecContext(t.Context(),
			`UPDATE planning_phase_turns SET created_at_unix_micros = ?, updated_at_unix_micros = ? WHERE id = ?`,
			forcedTimestamp, forcedTimestamp, id); err != nil {
			t.Fatal(err)
		}
	}
	// turn-equal-ts-a-low < turn-equal-ts-b-high lexicographically, so a
	// stable (timestamp, id) order always lists the "a-low" turn first.
	// Run the query several times: a nondeterministic sort (e.g. one that
	// relied on timestamp alone, or on SQLite's unspecified tie order)
	// would be exposed by the order actually flipping between calls, not by
	// a single run happening to come back "wrong".
	for attempt := 0; attempt < 5; attempt++ {
		ids := inspectPlanningEntityStrings(t, fixture.repositories, InspectPlanningPhaseTurn, fixture.task.ID, fixture.runID, "id")
		if len(ids) != 2 || ids[0] != turnLow.ID || ids[1] != turnHigh.ID {
			t.Fatalf("attempt %d: equal-timestamp turn order = %v, want [%s %s]", attempt, ids, turnLow.ID, turnHigh.ID)
		}
	}
}

func TestPIPE139ds_TruncationIsDetected(t *testing.T) {
	fixture := createBoundAgentRunFixture(t, 950_301)
	// One graph per turn (see TestPIPE139ds_EqualTimestampTurnOrderingIsDeterministic
	// for why): three turns all live for the same task/run is what exercises
	// Inspect()'s bound, which is graph-agnostic.
	for index := range 3 {
		graphID := fmt.Sprintf("planning-truncation-%d", index)
		if err := fixture.repositories.CreatePlanningGraph(t.Context(), CreatePlanningGraph{
			TaskID: fixture.task.ID, RunID: fixture.runID, GraphID: graphID,
			RepositoryRevision: "repo-rev", RequirementRevision: fixture.requirement.Revision,
		}); err != nil {
			t.Fatal(err)
		}
		seed, err := planning.NewSeed(planning.SeedInput{
			GraphID: graphID, RepositoryRevision: "repo-rev",
			RequirementRevision: fixture.requirement.Revision, RequirementBody: fixture.message.BodyRedacted,
			RequirementSHA256: fixture.requirement.OriginalBodySHA256,
		})
		if err != nil {
			t.Fatal(err)
		}
		seed = clearSeedScreenings(t, fixture.repositories, seed)
		turn := planningDispatch()
		turn.ID = fmt.Sprintf("turn-truncation-%d", index)
		turn.GraphID, turn.DispatchKey = graphID, fmt.Sprintf("truncation-dispatch-%d", index)
		turn.PredecessorRevision = seed.Revision
		if err := fixture.repositories.RecordPlanningPhaseDispatch(t.Context(), turn); err != nil {
			t.Fatal(err)
		}
	}
	result, err := fixture.repositories.Inspect(t.Context(), InspectionQuery{
		Entity: InspectPlanningPhaseTurn, TaskID: fixture.task.ID.String(), RunID: fixture.runID.String(), Limit: 2,
	})
	if err != nil {
		t.Fatal(err)
	}
	if !result.Truncated {
		t.Fatal("three turns under a limit of two were not reported as truncated")
	}
	if len(result.Rows) != 2 {
		t.Fatalf("truncated result returned %d rows, want 2", len(result.Rows))
	}
}

func TestPIPE139ds_CorruptCrossGraphReferenceIsRefusedByTheSchema(t *testing.T) {
	fixture := createBoundAgentRunFixture(t, 950_401)
	journal := provisionPlanningJournalFixture(t, fixture, "planning-corrupt-a", 950_401)
	if err := fixture.repositories.CreatePlanningGraph(t.Context(), CreatePlanningGraph{
		TaskID: fixture.task.ID, RunID: fixture.runID, GraphID: "planning-corrupt-b",
		RepositoryRevision: "repo-rev", RequirementRevision: fixture.requirement.Revision,
	}); err != nil {
		t.Fatal(err)
	}
	// A hostile finding claiming to belong to graph B, while actually
	// naming graph A's turn and review, is a corrupt cross-graph reference.
	// The schema's own FK/consistency constraints must refuse it outright --
	// it must never reach a report to be caught there instead.
	_, err := fixture.repositories.database.sql.ExecContext(t.Context(),
		`INSERT INTO planning_hostile_reviews (
			id, graph_id, frontier_revision, phase_turn_id, phase_review_id, finding_id,
			severity, artifact_span_redacted, invariant_redacted, counterexample_redacted,
			regression_redacted, disposition, blocks_successors, created_at_unix_micros
		) VALUES (?, ?, ?, ?, ?, ?, 'high', 'span', 'invariant', 'counterexample', 'regression', 'confirmed', 1, 1)`,
		"finding-corrupt-cross-graph", "planning-corrupt-b", journal.acceptedRevision,
		journal.turnID, journal.blockedReviewID, "F-CORRUPT")
	if err == nil {
		t.Fatal("a hostile finding naming a different graph than its own turn/review was accepted")
	}
}
