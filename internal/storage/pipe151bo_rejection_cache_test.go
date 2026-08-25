package storage

import (
	"testing"

	"codeflux.dev/codeflux/internal/planning"
)

// PIPE-151bo (run-global rejection bound): rung 6 re-entered its interface
// cascade three times and paid eight provider turns for one unchanged
// rejection, because the identical-rejection breaker's streak lives in
// memory and each re-entry starts blind. ListPlanningPhaseRejections is
// the read that lets the coordinator count retained rejections across the
// whole run — and it must return only rejections whose reply actually
// arrived, because AbandonPlanningPhaseDispatch also records
// state='rejected' for turns lost at the transport, and counting those
// would let dropped sockets walk a run toward abandonment.

func TestPIPE151boRetainedRejectionsAreListedAndTransportLossesAreNot(t *testing.T) {
	fixture := createBoundAgentRunFixture(t, 83_151)
	const graphID = "planning-rejection-cache"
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

	const rejection = "interface response rejected: acceptance argument 0=\"3\" is not exactly bound"
	rejectTurn := func(id, key string) {
		turn := planningDispatch()
		turn.ID, turn.GraphID, turn.DispatchKey = id, graphID, key
		turn.PredecessorRevision = seed.Revision
		turn.ProviderPromptSHA256 = planningBodySHA("prompt " + id)
		turn.ProviderPromptRedacted = "prompt " + id
		if err := fixture.repositories.RecordPlanningPhaseDispatch(t.Context(), turn); err != nil {
			t.Fatal(err)
		}
		if err := fixture.repositories.RecordPlanningPhaseResponse(t.Context(), RecordPlanningPhaseResponse{
			ID: id, ReplySHA256: planningBodySHA(`{"interfaces":[]}`), ReplyRedacted: `{"interfaces":[]}`,
			EventSHA256: planningBodySHA(`{}`), EventRedacted: `{}`, UsageRedactedJSON: `{}`,
			DecodeAccepted: true, SemanticAccepted: false,
		}); err != nil {
			t.Fatal(err)
		}
		if err := fixture.repositories.RejectPlanningPhase(t.Context(), RejectPlanningPhase{
			ID: id, ReasonRedacted: rejection,
		}); err != nil {
			t.Fatal(err)
		}
	}
	rejectTurn("turn-cache-a1", "interface-at-frontier-2-a1")
	rejectTurn("turn-cache-a2", "interface-at-frontier-2-a2")

	// A turn lost at the transport (state rejected, but no reply ever
	// arrived) must never appear in the list.
	lost := planningDispatch()
	lost.ID, lost.GraphID, lost.DispatchKey = "turn-cache-lost", graphID, "interface-at-frontier-2-a3"
	lost.PredecessorRevision = seed.Revision
	lost.ProviderPromptSHA256 = planningBodySHA("prompt lost at the transport")
	lost.ProviderPromptRedacted = "prompt lost at the transport"
	if err := fixture.repositories.RecordPlanningPhaseDispatch(t.Context(), lost); err != nil {
		t.Fatal(err)
	}
	if err := fixture.repositories.AbandonPlanningPhaseDispatch(t.Context(), RejectPlanningPhase{
		ID: lost.ID, ReasonRedacted: "provider stream ended before any reply",
	}); err != nil {
		t.Fatal(err)
	}

	rejections, err := fixture.repositories.ListPlanningPhaseRejections(t.Context(), graphID)
	if err != nil {
		t.Fatal(err)
	}
	if len(rejections) != 2 {
		t.Fatalf("expected exactly the 2 retained rejections, got %d: %v", len(rejections), rejections)
	}
	for _, listed := range rejections {
		if listed != rejection {
			t.Fatalf("unexpected rejection listed: %q", listed)
		}
	}
}
