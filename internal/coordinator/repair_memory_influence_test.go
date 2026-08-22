package coordinator

import (
	"errors"
	"testing"

	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/pipeline"
	"codeflux.dev/codeflux/internal/repair"
	"codeflux.dev/codeflux/internal/retrievalgate"
	"codeflux.dev/codeflux/internal/storage"
)

// PIPE-145al's own new logic is the precondition gate RecordRepairMemoryInfluence
// applies before ever touching the repair-epoch-scoped storage calls it
// composes: refuse a candidate this run's own eligibility decision never
// admitted, and refuse a candidate whose artifact was never exposed to the
// episode. Both are provable with a real memory artifact and episode alone,
// no repair epoch required, since both checks return before any
// repair-epoch-scoped write is attempted.
//
// The epoch/candidate-scoped linkage this function composes
// (storage.RecordRepairMemoryInfluenceLink) is proven end to end with a
// real repair epoch in
// internal/storage/repair_memory_influence_repository_test.go; standing up
// a full planning-graph/run/repair-epoch chain a second time here, through
// planning_graph_repository.go's exported surface (an excluded, read-only
// file this session may call but not edit), would re-prove storage-layer
// mechanics this ticket's storage tests already cover rather than this
// file's own new logic.

func TestPIPE145alRecordRepairMemoryInfluenceRefusesACandidateThisRunNeverAdmitted(t *testing.T) {
	repositories, _ := mustOpenRetrievalRepositories(t)
	projectID, repositoryID := mustCreateForecastFixtureProjectAndRepository(t, repositories)
	taskID, err := domain.NewTaskID()
	if err != nil {
		t.Fatal(err)
	}
	mustCreateForecastFixtureTask(t, repositories, projectID, repositoryID, taskID)
	_, revisionID, candidateID := mustCreateAdvisoryPatternMemoryFixture(t, repositories, projectID, repositoryID, taskID, pipeline.StageNameAdversarial)
	episode := mustOpenExposureEpisode(t, repositories, projectID, repositoryID, taskID, 145030)

	// Never exposed and never marked eligible -- a raw, hand-built
	// MemoryContext exactly as a careless caller might construct one,
	// skipping EligibleRepairMemoryContext entirely.
	notEligible := repair.MemoryContext{ID: candidateID, RevisionID: revisionID.String(), Eligible: false, AdvisoryOnly: true}
	_, err = RecordRepairMemoryInfluence(t.Context(), repositories, RecordRepairMemoryInfluenceRequest{
		Memory: notEligible, EpisodeID: episode.ID, Action: retrievalgate.AgentInfluenceActionUsed, Justification: "j",
	})
	if !errors.Is(err, ErrRepairMemoryInfluenceIneligible) {
		t.Fatalf("error = %v, want ErrRepairMemoryInfluenceIneligible", err)
	}

	authorityBearing := repair.MemoryContext{ID: candidateID, RevisionID: revisionID.String(), Eligible: true, AdvisoryOnly: false}
	_, err = RecordRepairMemoryInfluence(t.Context(), repositories, RecordRepairMemoryInfluenceRequest{
		Memory: authorityBearing, EpisodeID: episode.ID, Action: retrievalgate.AgentInfluenceActionUsed, Justification: "j",
	})
	if !errors.Is(err, ErrRepairMemoryInfluenceIneligible) {
		t.Fatalf("authority-bearing memory error = %v, want ErrRepairMemoryInfluenceIneligible", err)
	}
}

func TestPIPE145alRecordRepairMemoryInfluenceRefusesAnUnexposedCandidate(t *testing.T) {
	repositories, _ := mustOpenRetrievalRepositories(t)
	projectID, repositoryID := mustCreateForecastFixtureProjectAndRepository(t, repositories)
	taskID, err := domain.NewTaskID()
	if err != nil {
		t.Fatal(err)
	}
	mustCreateForecastFixtureTask(t, repositories, projectID, repositoryID, taskID)
	_, revisionID, candidateID := mustCreateAdvisoryPatternMemoryFixture(t, repositories, projectID, repositoryID, taskID, pipeline.StageNameAdversarial)
	episode := mustOpenExposureEpisode(t, repositories, projectID, repositoryID, taskID, 145040)

	// Eligible per this run's own decision, but this exact episode was
	// never actually shown the item -- RecordEligibleRepairMemoryExposure
	// (or RecordMemoryArtifactEpisodeExposure directly) was never called.
	eligibleButUnexposed := repair.MemoryContext{
		ID: candidateID, RevisionID: revisionID.String(), ProjectID: projectID.String(),
		Eligible: true, AdvisoryOnly: true,
	}
	_, err = RecordRepairMemoryInfluence(t.Context(), repositories, RecordRepairMemoryInfluenceRequest{
		Memory: eligibleButUnexposed, EpisodeID: episode.ID, Action: retrievalgate.AgentInfluenceActionAdapted, Justification: "j",
	})
	if !errors.Is(err, ErrRepairMemoryInfluenceUnexposed) {
		t.Fatalf("error = %v, want ErrRepairMemoryInfluenceUnexposed", err)
	}

	// Now expose it (MEM-033) and confirm the unexposed refusal specifically
	// -- not some other precondition -- is what previously fired: the same
	// request now clears the exposure check (and only fails further in,
	// on the repair-epoch-scoped write this fixture does not stand up,
	// which the real-SQLite epoch/candidate proof in
	// internal/storage/repair_memory_influence_repository_test.go already
	// covers).
	if err := repositories.RecordMemoryArtifactEpisodeExposure(t.Context(), mustArtifactIDForRevision(t, repositories, revisionID), episode.ID); err != nil {
		t.Fatal(err)
	}
	_, err = RecordRepairMemoryInfluence(t.Context(), repositories, RecordRepairMemoryInfluenceRequest{
		Memory: eligibleButUnexposed, EpisodeID: episode.ID, Action: retrievalgate.AgentInfluenceActionAdapted, Justification: "j",
	})
	if errors.Is(err, ErrRepairMemoryInfluenceUnexposed) {
		t.Fatal("unexposed refusal fired even after exposure was recorded")
	}
	if errors.Is(err, ErrRepairMemoryInfluenceIneligible) {
		t.Fatal("ineligible refusal fired for a request marked eligible and advisory-only")
	}
	// err is expected non-nil past this point: EpochID is the zero value,
	// so the composed storage.RecordEpisodeMemoryInfluence /
	// RecordRepairMemoryInfluenceLink calls fail on a real, different,
	// already-tested constraint (a zero repair epoch ID), not on this
	// file's own precondition logic.
	if err == nil {
		t.Fatal("expected a downstream storage error for a zero repair epoch ID")
	}
}

func mustArtifactIDForRevision(t *testing.T, repositories *storage.Repositories, revisionID domain.MemoryArtifactRevisionID) domain.MemoryArtifactID {
	t.Helper()
	revision, err := repositories.GetMemoryArtifactRevision(t.Context(), revisionID)
	if err != nil {
		t.Fatal(err)
	}
	return revision.ArtifactID
}
