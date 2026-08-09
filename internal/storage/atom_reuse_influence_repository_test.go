package storage

import (
	"testing"

	"codeflux.dev/codeflux/internal/retrievalgate"
)

func TestLAD064_RecordAtomReuseInfluencePersistsExactRevision(t *testing.T) {
	ctx := t.Context()
	repositories, task := createTaskFixture(t, 5700)
	projectID := testProjectID(t, 5700)
	repositoryID := testRepositoryID(t, 5701)
	episode := mustOpenEpisode(t, repositories, 5703, projectID, repositoryID, task)
	revision := mustAdmittedAtomDocumentationRevision(
		t, testAtomID(t, 5704), 1, testAtomContractHash(t, 'd'))
	if _, err := repositories.CreateAtomDocumentationRevision(ctx,
		CreateAtomDocumentationRevision{ProjectID: projectID, Revision: revision}); err != nil {
		t.Fatal(err)
	}

	recorded, err := repositories.RecordAtomReuseInfluence(ctx, RecordAtomReuseInfluence{
		ID: "atom-influence-fixture", EpisodeID: episode.ID,
		RevisionID: revision.RevisionID, Action: retrievalgate.AgentInfluenceActionRejected,
		JustificationRedacted: "the candidate solves inventory reservation, not this task",
		IdempotencyKey:        "atom-influence-fixture-key",
	})
	if err != nil {
		t.Fatal(err)
	}
	if recorded.RevisionID != revision.RevisionID ||
		recorded.Action != retrievalgate.AgentInfluenceActionRejected {
		t.Fatalf("recorded atom influence = %#v", recorded)
	}

	listed, err := repositories.ListAtomReuseInfluenceByEpisode(ctx, episode.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(listed) != 1 || listed[0].RevisionID != revision.RevisionID ||
		listed[0].JustificationRedacted != "the candidate solves inventory reservation, not this task" {
		t.Fatalf("listed atom influence = %#v", listed)
	}

	// An exact retry is idempotent rather than producing a second decision.
	if _, err := repositories.RecordAtomReuseInfluence(ctx, RecordAtomReuseInfluence{
		ID: "atom-influence-fixture", EpisodeID: episode.ID,
		RevisionID: revision.RevisionID, Action: retrievalgate.AgentInfluenceActionRejected,
		JustificationRedacted: "the candidate solves inventory reservation, not this task",
		IdempotencyKey:        "atom-influence-fixture-key",
	}); err != nil {
		t.Fatalf("idempotent retry: %v", err)
	}
	listed, err = repositories.ListAtomReuseInfluenceByEpisode(ctx, episode.ID)
	if err != nil || len(listed) != 1 {
		t.Fatalf("after retry: listed=%#v err=%v", listed, err)
	}
}
