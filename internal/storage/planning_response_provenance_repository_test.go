package storage

import (
	"errors"
	"fmt"
	"testing"

	"codeflux.dev/codeflux/internal/planning"
)

// provisionPlanningResponseTurn provisions one real dispatched planning
// phase turn, so PIPE-139dr tests have a real (graph_id, phase_turn_id)
// pair to bind response provenance rows to.
func provisionPlanningResponseTurn(
	t *testing.T, fixture boundAgentRunFixture, graphID string, base int,
) (turnID string) {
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
	turn.ID = fmt.Sprintf("turn-response-%d", base)
	turn.GraphID, turn.DispatchKey = graphID, fmt.Sprintf("response-dispatch-%d", base)
	turn.PredecessorRevision = seed.Revision
	if err := fixture.repositories.RecordPlanningPhaseDispatch(t.Context(), turn); err != nil {
		t.Fatal(err)
	}
	return turn.ID
}

func TestPIPE139dr_ValidationRejectsUnknownDispatchKindAndBlankResponseModel(t *testing.T) {
	base := RecordPlanningResponseProvenance{
		ID: "prov-1", PhaseTurnID: "turn-1", GraphID: "graph-1",
		DispatchKind: PlanningResponseDispatchLiveProvider, ProviderRequestID: "req-1",
		ResponseModelIdentifier: "gpt-5.6-sol",
	}
	if err := validatePlanningResponseProvenance(base); err != nil {
		t.Fatalf("valid live-provider provenance rejected: %v", err)
	}
	unknownKind := base
	unknownKind.DispatchKind = "invented-kind"
	if err := validatePlanningResponseProvenance(unknownKind); err == nil {
		t.Fatal("an undeclared dispatch kind was accepted")
	}
	blankModel := base
	blankModel.ResponseModelIdentifier = ""
	if err := validatePlanningResponseProvenance(blankModel); err == nil {
		t.Fatal("a blank response model identifier was accepted")
	}
}

func TestPIPE139dr_DispatchShapePerKindIsEnforced(t *testing.T) {
	liveProvider := RecordPlanningResponseProvenance{
		ID: "prov-live", PhaseTurnID: "turn-1", GraphID: "graph-1",
		DispatchKind: PlanningResponseDispatchLiveProvider, ProviderRequestID: "req-1",
		ResponseModelIdentifier: "gpt-5.6-sol",
	}
	if err := validatePlanningResponseProvenance(liveProvider); err != nil {
		t.Fatalf("valid live-provider provenance rejected: %v", err)
	}
	missingRequest := liveProvider
	missingRequest.ProviderRequestID = ""
	if err := validatePlanningResponseProvenance(missingRequest); err == nil {
		t.Fatal("a live-provider row with no provider request ID was accepted")
	}
	liveWithCapture := liveProvider
	liveWithCapture.CaptureOfID = "prov-earlier"
	if err := validatePlanningResponseProvenance(liveWithCapture); err == nil {
		t.Fatal("a live-provider row citing a capture was accepted")
	}

	replay := RecordPlanningResponseProvenance{
		ID: "prov-replay", PhaseTurnID: "turn-2", GraphID: "graph-1",
		DispatchKind: PlanningResponseDispatchReplay, CaptureOfID: "prov-live",
		ResponseModelIdentifier: "gpt-5.6-sol",
	}
	if err := validatePlanningResponseProvenance(replay); err != nil {
		t.Fatalf("valid replay provenance rejected: %v", err)
	}
	missingCapture := replay
	missingCapture.CaptureOfID = ""
	if err := validatePlanningResponseProvenance(missingCapture); err == nil {
		t.Fatal("a replay row with no capture identity was accepted")
	}
	replayWithRequest := replay
	replayWithRequest.ProviderRequestID = "req-fresh"
	if err := validatePlanningResponseProvenance(replayWithRequest); err == nil {
		t.Fatal("a replay row carrying a fresh provider request was accepted")
	}
}

func TestPlanningPhaseResponseAtomicallyPersistsProviderProvenance(t *testing.T) {
	fixture := createBoundAgentRunFixture(t, 901_000)
	graphID := "planning-response-atomic-provenance"
	turnID := provisionPlanningResponseTurn(t, fixture, graphID, 901_000)
	reply, event := `{}`, `{"type":"turn.completed"}`
	provenance := RecordPlanningResponseProvenance{
		ID: "prov-atomic", PhaseTurnID: turnID, GraphID: graphID,
		DispatchKind: PlanningResponseDispatchLiveProvider, ProviderRequestID: "mrq-atomic",
		ResponseModelIdentifier: "gpt-5.6-sol",
	}
	if err := fixture.repositories.RecordPlanningPhaseResponse(t.Context(), RecordPlanningPhaseResponse{
		ID: turnID, ReplySHA256: planningBodySHA(reply), ReplyRedacted: reply,
		EventSHA256: planningBodySHA(event), EventRedacted: event, UsageRedactedJSON: `{}`,
		DecodeAccepted: true, SemanticAccepted: true, ResponseProvenance: &provenance,
	}); err != nil {
		t.Fatal(err)
	}
	loaded, found, err := fixture.repositories.PlanningResponseProvenanceByTurn(t.Context(), turnID)
	if err != nil || !found || loaded.ProviderRequestID != "mrq-atomic" {
		t.Fatalf("atomic provenance = %#v, found=%v, err=%v", loaded, found, err)
	}

	rollbackTurn := provisionPlanningResponseTurn(t, fixture, "planning-response-atomic-rollback", 901_002)
	bad := provenance
	bad.ID, bad.PhaseTurnID, bad.GraphID = "prov-atomic-bad", rollbackTurn, graphID
	if err := fixture.repositories.RecordPlanningPhaseResponse(t.Context(), RecordPlanningPhaseResponse{
		ID: rollbackTurn, ReplySHA256: planningBodySHA(reply), ReplyRedacted: reply,
		EventSHA256: planningBodySHA(event), EventRedacted: event, UsageRedactedJSON: `{}`,
		DecodeAccepted: true, SemanticAccepted: true, ResponseProvenance: &bad,
	}); err == nil {
		t.Fatal("mismatched graph provenance unexpectedly committed")
	}
	var state string
	if err := fixture.repositories.database.sql.QueryRowContext(t.Context(), `SELECT state FROM planning_phase_turns WHERE id=?`, rollbackTurn).Scan(&state); err != nil {
		t.Fatal(err)
	}
	if state != "dispatched" {
		t.Fatalf("phase response was not rolled back with provenance failure: state=%q", state)
	}
}

func TestPIPE139dr_LiveProviderAndReplayAreDistinguishable(t *testing.T) {
	fixture := createBoundAgentRunFixture(t, 901_001)
	turnA := provisionPlanningResponseTurn(t, fixture, "planning-response-live-replay", 901_001)

	live := RecordPlanningResponseProvenance{
		ID: "prov-live-1", PhaseTurnID: turnA, GraphID: "planning-response-live-replay",
		DispatchKind: PlanningResponseDispatchLiveProvider, ProviderRequestID: "provider-request-1",
		ResponseModelIdentifier: "gpt-5.6-sol",
	}
	if err := fixture.repositories.RecordPlanningResponseProvenance(t.Context(), live); err != nil {
		t.Fatalf("record live-provider provenance: %v", err)
	}
	loadedLive, found, err := fixture.repositories.PlanningResponseProvenanceByTurn(t.Context(), turnA)
	if err != nil {
		t.Fatal(err)
	}
	if !found || loadedLive.DispatchKind != PlanningResponseDispatchLiveProvider ||
		loadedLive.ProviderRequestID != "provider-request-1" || loadedLive.CaptureOfID != "" {
		t.Fatalf("live-provider round trip = %#v", loadedLive)
	}

	turnB := provisionPlanningResponseTurn(t, fixture, "planning-response-live-replay-2", 901_011)
	replay := RecordPlanningResponseProvenance{
		ID: "prov-replay-1", PhaseTurnID: turnB, GraphID: "planning-response-live-replay-2",
		DispatchKind: PlanningResponseDispatchReplay, CaptureOfID: live.ID,
		ResponseModelIdentifier: "gpt-5.6-sol",
	}
	if err := fixture.repositories.RecordPlanningResponseProvenance(t.Context(), replay); err != nil {
		t.Fatalf("record replay provenance: %v", err)
	}
	loadedReplay, found, err := fixture.repositories.PlanningResponseProvenanceByTurn(t.Context(), turnB)
	if err != nil {
		t.Fatal(err)
	}
	if !found || loadedReplay.DispatchKind != PlanningResponseDispatchReplay ||
		loadedReplay.CaptureOfID != live.ID || loadedReplay.ProviderRequestID != "" {
		t.Fatalf("replay round trip = %#v", loadedReplay)
	}
	if loadedLive.DispatchKind == loadedReplay.DispatchKind {
		t.Fatal("live-provider and replay rows were not distinguishable")
	}
}

func TestPIPE139dr_ReplayModelMismatchIsRejected(t *testing.T) {
	fixture := createBoundAgentRunFixture(t, 901_101)
	turnA := provisionPlanningResponseTurn(t, fixture, "planning-response-mismatch", 901_101)
	live := RecordPlanningResponseProvenance{
		ID: "prov-live-mismatch", PhaseTurnID: turnA, GraphID: "planning-response-mismatch",
		DispatchKind: PlanningResponseDispatchLiveProvider, ProviderRequestID: "provider-request-mismatch",
		ResponseModelIdentifier: "gpt-5.6-sol",
	}
	if err := fixture.repositories.RecordPlanningResponseProvenance(t.Context(), live); err != nil {
		t.Fatal(err)
	}
	turnB := provisionPlanningResponseTurn(t, fixture, "planning-response-mismatch-2", 901_111)
	// A replay claiming a DIFFERENT response model than the row it captures
	// actually recorded is a fabricated provenance chain, not a legitimate
	// replay -- it must be refused, not persisted.
	replay := RecordPlanningResponseProvenance{
		ID: "prov-replay-mismatch", PhaseTurnID: turnB, GraphID: "planning-response-mismatch-2",
		DispatchKind: PlanningResponseDispatchReplay, CaptureOfID: live.ID,
		ResponseModelIdentifier: "a-different-model-entirely",
	}
	err := fixture.repositories.RecordPlanningResponseProvenance(t.Context(), replay)
	if err == nil {
		t.Fatal("a replay claiming a different response model than its capture was accepted")
	}
	_, found, lookupErr := fixture.repositories.PlanningResponseProvenanceByTurn(t.Context(), turnB)
	if lookupErr != nil {
		t.Fatal(lookupErr)
	}
	if found {
		t.Fatal("a rejected mismatched replay was nonetheless persisted")
	}
}

func TestPIPE139dr_ReplayMustCiteALiveProviderCapture(t *testing.T) {
	fixture := createBoundAgentRunFixture(t, 901_201)
	turnA := provisionPlanningResponseTurn(t, fixture, "planning-response-chain", 901_201)
	live := RecordPlanningResponseProvenance{
		ID: "prov-live-chain", PhaseTurnID: turnA, GraphID: "planning-response-chain",
		DispatchKind: PlanningResponseDispatchLiveProvider, ProviderRequestID: "provider-request-chain",
		ResponseModelIdentifier: "gpt-5.6-sol",
	}
	if err := fixture.repositories.RecordPlanningResponseProvenance(t.Context(), live); err != nil {
		t.Fatal(err)
	}
	turnB := provisionPlanningResponseTurn(t, fixture, "planning-response-chain-2", 901_211)
	firstReplay := RecordPlanningResponseProvenance{
		ID: "prov-replay-chain-1", PhaseTurnID: turnB, GraphID: "planning-response-chain-2",
		DispatchKind: PlanningResponseDispatchReplay, CaptureOfID: live.ID,
		ResponseModelIdentifier: "gpt-5.6-sol",
	}
	if err := fixture.repositories.RecordPlanningResponseProvenance(t.Context(), firstReplay); err != nil {
		t.Fatal(err)
	}
	turnC := provisionPlanningResponseTurn(t, fixture, "planning-response-chain-3", 901_221)
	// A replay-of-a-replay would let a fabricated model claim propagate
	// through a capture that was never itself observed from a provider.
	secondReplay := RecordPlanningResponseProvenance{
		ID: "prov-replay-chain-2", PhaseTurnID: turnC, GraphID: "planning-response-chain-3",
		DispatchKind: PlanningResponseDispatchReplay, CaptureOfID: firstReplay.ID,
		ResponseModelIdentifier: "gpt-5.6-sol",
	}
	if err := fixture.repositories.RecordPlanningResponseProvenance(t.Context(), secondReplay); err == nil {
		t.Fatal("a replay citing a replay (not a live-provider capture) was accepted")
	}
}

func TestPIPE139dr_MissingProvenanceRendersUnrecordedNeverAProviderClaim(t *testing.T) {
	fixture := createBoundAgentRunFixture(t, 901_301)
	turn := provisionPlanningResponseTurn(t, fixture, "planning-response-legacy", 901_301)
	_, found, err := fixture.repositories.PlanningResponseProvenanceByTurn(t.Context(), turn)
	if err != nil {
		t.Fatal(err)
	}
	if found {
		t.Fatal("a turn with no recorded response provenance was reported as found")
	}
}

func TestPIPE139dr_TurnGraphConsistencyIsEnforced(t *testing.T) {
	fixture := createBoundAgentRunFixture(t, 901_401)
	turnA := provisionPlanningResponseTurn(t, fixture, "planning-response-graph-a", 901_401)
	if err := fixture.repositories.CreatePlanningGraph(t.Context(), CreatePlanningGraph{
		TaskID: fixture.task.ID, RunID: fixture.runID, GraphID: "planning-response-graph-b",
		RepositoryRevision: "repo-rev", RequirementRevision: fixture.requirement.Revision,
	}); err != nil {
		t.Fatal(err)
	}
	mismatched := RecordPlanningResponseProvenance{
		ID: "prov-graph-mismatch", PhaseTurnID: turnA, GraphID: "planning-response-graph-b",
		DispatchKind: PlanningResponseDispatchLiveProvider, ProviderRequestID: "req-mismatch",
		ResponseModelIdentifier: "gpt-5.6-sol",
	}
	if err := fixture.repositories.RecordPlanningResponseProvenance(t.Context(), mismatched); err == nil {
		t.Fatal("a provenance row naming the wrong graph for its turn was accepted")
	}
}

func TestPIPE139dr_ProvenanceRowsAreImmutable(t *testing.T) {
	fixture := createBoundAgentRunFixture(t, 901_501)
	turn := provisionPlanningResponseTurn(t, fixture, "planning-response-immutable", 901_501)
	live := RecordPlanningResponseProvenance{
		ID: "prov-immutable", PhaseTurnID: turn, GraphID: "planning-response-immutable",
		DispatchKind: PlanningResponseDispatchLiveProvider, ProviderRequestID: "req-immutable",
		ResponseModelIdentifier: "gpt-5.6-sol",
	}
	if err := fixture.repositories.RecordPlanningResponseProvenance(t.Context(), live); err != nil {
		t.Fatal(err)
	}
	if _, err := fixture.repositories.database.sql.ExecContext(t.Context(),
		`UPDATE planning_response_provenance SET response_model_identifier = 'someone-else'
		 WHERE id = ?`, live.ID); err == nil {
		t.Fatal("a response provenance row accepted an update")
	}
	if _, err := fixture.repositories.database.sql.ExecContext(t.Context(),
		`DELETE FROM planning_response_provenance WHERE id = ?`, live.ID); err == nil {
		t.Fatal("a response provenance row accepted a delete")
	}
}

func TestPIPE139dr_DuplicateProvenanceForTheSameTurnIsRefused(t *testing.T) {
	fixture := createBoundAgentRunFixture(t, 901_601)
	turn := provisionPlanningResponseTurn(t, fixture, "planning-response-duplicate", 901_601)
	first := RecordPlanningResponseProvenance{
		ID: "prov-duplicate-1", PhaseTurnID: turn, GraphID: "planning-response-duplicate",
		DispatchKind: PlanningResponseDispatchLiveProvider, ProviderRequestID: "req-duplicate-1",
		ResponseModelIdentifier: "gpt-5.6-sol",
	}
	if err := fixture.repositories.RecordPlanningResponseProvenance(t.Context(), first); err != nil {
		t.Fatal(err)
	}
	second := RecordPlanningResponseProvenance{
		ID: "prov-duplicate-2", PhaseTurnID: turn, GraphID: "planning-response-duplicate",
		DispatchKind: PlanningResponseDispatchLiveProvider, ProviderRequestID: "req-duplicate-2",
		ResponseModelIdentifier: "gpt-5.6-sol",
	}
	err := fixture.repositories.RecordPlanningResponseProvenance(t.Context(), second)
	if err == nil {
		t.Fatal("a second provenance row for an already-recorded turn was accepted")
	}
	if !errors.Is(err, ErrConflict) && !errors.Is(err, ErrConstraint) {
		t.Fatalf("duplicate provenance error = %v, want ErrConflict or ErrConstraint", err)
	}
	loaded, found, loadErr := fixture.repositories.PlanningResponseProvenanceByTurn(t.Context(), turn)
	if loadErr != nil {
		t.Fatal(loadErr)
	}
	if !found || loaded.ID != first.ID {
		t.Fatalf("duplicate attempt corrupted the original row: %#v", loaded)
	}
}
