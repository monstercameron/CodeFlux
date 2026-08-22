package storage

import (
	"strings"
	"testing"

	"codeflux.dev/codeflux/internal/planning"
)

// planningFrontierRecordFixtureGraph gives the storage-layer round-trip
// test a small but real graph -- an accepted intent artifact grounding an
// accepted interface artifact -- built the same way internal/planning's own
// replay tests build one, so this test proves the STORAGE layer, not a
// second planning-graph construction.
func planningFrontierRecordFixtureGraph() planning.Graph {
	profile, err := planning.ConservativePlanningProfile("fixture", strings.Repeat("a", 64))
	if err != nil {
		panic(err)
	}
	return planning.Graph{
		SchemaVersion: planning.GraphSchemaVersion, ID: "graph-pipe139ct-1", Revision: 1,
		RepositoryRevision: "repo-abc", RequirementRevision: 1,
		MaxPhaseNodes: profile.PhaseNodeBudget, Profile: &profile,
		Nodes: []planning.Node{
			{ID: "n-intent", Kind: planning.NodeArtifact, Phase: planning.PhaseIntent, State: planning.NodeAccepted,
				Authority: planning.AuthorityUser, Claim: planning.ClaimIntent, Subject: "requested greeting",
				RepositoryRevision: "repo-abc", ProducedObligationIDs: []string{"o-intent"}},
		},
		Obligations: []planning.Obligation{
			{ID: "o-intent", Claim: planning.ClaimIntent, Statement: "print exactly ok",
				Authority: planning.AuthorityUser, SourceNodeID: "n-intent", State: planning.ObligationActive},
		},
	}
}

func planningFrontierRecordInputs(
	t *testing.T,
	fixture regretFixture,
	graphID string,
	graph planning.Graph,
) []RecordPlanningFrontierRecord {
	t.Helper()
	records, err := planning.DecomposeGraph(graph)
	if err != nil {
		t.Fatalf("DecomposeGraph: %v", err)
	}
	inputs := make([]RecordPlanningFrontierRecord, len(records))
	for i, record := range records {
		inputs[i] = RecordPlanningFrontierRecord{
			ProjectID: fixture.projectID, TaskID: fixture.taskID, RunID: fixture.runID,
			GraphID: graphID, SequenceNo: record.SequenceNo, Kind: record.Kind,
			PayloadJSON: string(record.PayloadJSON),
		}
	}
	return inputs
}

// TestPIPE139ct_PlanningFrontierRecordsRoundTripAndReplayThroughRealSQLite
// is the ticket's own Verify clause against real SQLite: every record type
// round-trips, and feeding the loaded records back through
// planning.ReplayFrontier reconstructs the exact same frontier the original
// graph had. Every record in this batch is written with the SAME commit
// timestamp (RecordPlanningFrontierRecords assigns one timestamp per
// batch), which is exactly the "equal timestamps" case the ticket names --
// SequenceNo, not insertion order, is what makes replay deterministic here.
func TestPIPE139ct_PlanningFrontierRecordsRoundTripAndReplayThroughRealSQLite(t *testing.T) {
	ctx := t.Context()
	fixture := newRegretFixture(t, 91100)
	graph := planningFrontierRecordFixtureGraph()
	graphID := "graph-pipe139ct-1"

	inputs := planningFrontierRecordInputs(t, fixture, graphID, graph)
	if len(inputs) < 3 {
		t.Fatalf("fixture graph decomposed into only %d records", len(inputs))
	}
	if err := fixture.repositories.RecordPlanningFrontierRecords(ctx, inputs); err != nil {
		t.Fatalf("RecordPlanningFrontierRecords: %v", err)
	}

	loaded, err := fixture.repositories.LoadPlanningFrontierRecords(ctx, graphID)
	if err != nil {
		t.Fatalf("LoadPlanningFrontierRecords: %v", err)
	}
	if len(loaded) != len(inputs) {
		t.Fatalf("len(loaded) = %d, want %d", len(loaded), len(inputs))
	}
	firstMicros := loaded[0].RecordedAtUnixMicros
	for _, record := range loaded {
		if record.RecordedAtUnixMicros != firstMicros {
			t.Fatalf("fixture records do not share one commit timestamp: %d vs %d", record.RecordedAtUnixMicros, firstMicros)
		}
	}

	header := planning.GraphReplayHeader{
		SchemaVersion: graph.SchemaVersion, ID: graph.ID,
		RepositoryRevision: graph.RepositoryRevision, RequirementRevision: graph.RequirementRevision,
		MaxPhaseNodes: graph.MaxPhaseNodes,
	}
	replayed, err := planning.ReplayFrontier(header, loaded)
	if err != nil {
		t.Fatalf("ReplayFrontier: %v", err)
	}

	wantJSON, err := graph.CanonicalJSON()
	if err != nil {
		t.Fatalf("graph.CanonicalJSON: %v", err)
	}
	gotJSON, err := replayed.CanonicalJSON()
	if err != nil {
		t.Fatalf("replayed.CanonicalJSON: %v", err)
	}
	if string(gotJSON) != string(wantJSON) {
		t.Fatalf("replayed frontier differs from the original:\n got:  %s\n want: %s", gotJSON, wantJSON)
	}
}

// TestPIPE139ct_PlanningFrontierRecordsAreContentAddressedIdempotent proves
// a retried write of the exact same record batch (the crash-before-commit-
// confirmation case every durable write in this schema must tolerate)
// collapses onto the rows already there instead of duplicating evidence.
func TestPIPE139ct_PlanningFrontierRecordsAreContentAddressedIdempotent(t *testing.T) {
	ctx := t.Context()
	fixture := newRegretFixture(t, 91200)
	graph := planningFrontierRecordFixtureGraph()
	graphID := "graph-pipe139ct-2"
	inputs := planningFrontierRecordInputs(t, fixture, graphID, graph)

	if err := fixture.repositories.RecordPlanningFrontierRecords(ctx, inputs); err != nil {
		t.Fatalf("first write: %v", err)
	}
	if err := fixture.repositories.RecordPlanningFrontierRecords(ctx, inputs); err != nil {
		t.Fatalf("retried write: %v", err)
	}

	loaded, err := fixture.repositories.LoadPlanningFrontierRecords(ctx, graphID)
	if err != nil {
		t.Fatalf("LoadPlanningFrontierRecords: %v", err)
	}
	if len(loaded) != len(inputs) {
		t.Fatalf("len(loaded) = %d after a retried identical write, want %d (no duplicates)", len(loaded), len(inputs))
	}
}

// TestPIPE139ct_PlanningFrontierRecordsRefuseUnrecognizedKind proves the
// kind check fails closed before any SQL runs, rather than letting an
// unrecognized string reach the database's own CHECK constraint.
func TestPIPE139ct_PlanningFrontierRecordsRefuseUnrecognizedKind(t *testing.T) {
	ctx := t.Context()
	fixture := newRegretFixture(t, 91300)
	err := fixture.repositories.RecordPlanningFrontierRecords(ctx, []RecordPlanningFrontierRecord{{
		ProjectID: fixture.projectID, TaskID: fixture.taskID, RunID: fixture.runID,
		GraphID: "graph-pipe139ct-3", SequenceNo: 1,
		Kind: planning.RecordKind("not-a-real-kind"), PayloadJSON: `{}`,
	}})
	if err == nil {
		t.Fatal("expected a refusal for an unrecognized record kind")
	}
	if !strings.Contains(err.Error(), "not-a-real-kind") {
		t.Fatalf("error %q does not name the offending kind", err.Error())
	}
}

// TestPIPE139ct_PlanningFrontierRecordsAreImmutable proves an immutable
// predecessor recorded to this ledger cannot be rewritten: migration
// 000099's triggers refuse both UPDATE and DELETE against real SQLite.
func TestPIPE139ct_PlanningFrontierRecordsAreImmutable(t *testing.T) {
	ctx := t.Context()
	fixture := newRegretFixture(t, 91400)
	graph := planningFrontierRecordFixtureGraph()
	graphID := "graph-pipe139ct-4"
	inputs := planningFrontierRecordInputs(t, fixture, graphID, graph)
	if err := fixture.repositories.RecordPlanningFrontierRecords(ctx, inputs); err != nil {
		t.Fatalf("RecordPlanningFrontierRecords: %v", err)
	}

	_, updateErr := fixture.repositories.database.sql.ExecContext(ctx,
		`UPDATE planning_frontier_records SET payload_json = '{}' WHERE graph_id = ? AND sequence_no = 1`,
		graphID)
	if updateErr == nil {
		t.Fatal("expected UPDATE against an immutable planning frontier record to fail")
	}
	if !strings.Contains(updateErr.Error(), "immutable") {
		t.Fatalf("UPDATE error %q does not name the immutability guard", updateErr.Error())
	}

	_, deleteErr := fixture.repositories.database.sql.ExecContext(ctx,
		`DELETE FROM planning_frontier_records WHERE graph_id = ? AND sequence_no = 1`,
		graphID)
	if deleteErr == nil {
		t.Fatal("expected DELETE against an immutable planning frontier record to fail")
	}
	if !strings.Contains(deleteErr.Error(), "immutable") {
		t.Fatalf("DELETE error %q does not name the immutability guard", deleteErr.Error())
	}

	loaded, err := fixture.repositories.LoadPlanningFrontierRecords(ctx, graphID)
	if err != nil {
		t.Fatalf("LoadPlanningFrontierRecords: %v", err)
	}
	if len(loaded) != len(inputs) {
		t.Fatalf("len(loaded) = %d after refused mutations, want %d unchanged", len(loaded), len(inputs))
	}
}
