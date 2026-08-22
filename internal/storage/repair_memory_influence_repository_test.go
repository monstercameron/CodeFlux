package storage

import (
	"errors"
	"testing"

	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/retrievalgate"
)

// TestPIPE145alRecordRepairMemoryInfluenceLinkBindsRealEpochAndCandidate is
// the real-SQLite proof that recording a link actually binds an existing
// influence event to a real epoch and a real staged candidate, and that the
// promoted status it reports is derived live from repair_staged_revisions
// rather than a value the caller supplied.
func TestPIPE145alRecordRepairMemoryInfluenceLinkBindsRealEpochAndCandidate(t *testing.T) {
	fixture := createRepairEpochFixture(t, 42000)
	if _, err := fixture.repositories.OpenRepairEpoch(t.Context(), OpenRepairEpoch{Epoch: fixture.epoch, InitialStagedRevisionID: fixture.stagedID, ProvenanceHash: repairContentHash("c")}); err != nil {
		t.Fatal(err)
	}
	stagedHash := fixture.epoch.InitialCandidateHash

	repositoryID := testRepositoryID(t, 42001)
	_, candidateID := mustEligibleMemoryCandidateFixture(t, fixture.repositories, fixture.projectID, repositoryID, fixture.task.ID, 42020)
	episode := mustOpenEpisode(t, fixture.repositories, 42030, fixture.projectID, repositoryID, fixture.task)

	influenceEvent, err := fixture.repositories.RecordEpisodeMemoryInfluence(t.Context(), RecordEpisodeMemoryInfluence{
		ID: "influence-42040", EpisodeID: episode.ID, CandidateID: candidateID,
		Action: retrievalgate.AgentInfluenceActionAdapted, JustificationRedacted: "adapted the pattern for this repair patch",
		IdempotencyKey: "idem-42040",
	})
	if err != nil {
		t.Fatal(err)
	}

	link, err := fixture.repositories.RecordRepairMemoryInfluenceLink(t.Context(), RecordRepairMemoryInfluenceLink{
		InfluenceEventID: influenceEvent.ID, EpochID: fixture.epoch.ID, StagedCandidateHash: stagedHash,
		ProvenanceHash: repairContentHash("d"),
	})
	if err != nil {
		t.Fatal(err)
	}
	if link.EpochID != fixture.epoch.ID || link.StagedCandidateHash != stagedHash {
		t.Fatalf("link = %+v", link)
	}
	if link.Promoted {
		t.Fatal("a candidate row still in 'candidate' status reported Promoted=true")
	}

	links, err := fixture.repositories.RepairMemoryInfluenceLinksForEpoch(t.Context(), fixture.epoch.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(links) != 1 || links[0].InfluenceEventID != influenceEvent.ID {
		t.Fatalf("epoch links = %+v", links)
	}
}

// TestPIPE145alRecordRepairMemoryInfluenceLinkRefusesACandidateAbsentFromTheEpoch
// proves the migration's own trigger: an influence link cannot name a
// staged candidate hash that does not actually exist in the linked epoch --
// the DB itself refuses a fabricated candidate/epoch pairing, not merely
// application code.
func TestPIPE145alRecordRepairMemoryInfluenceLinkRefusesACandidateAbsentFromTheEpoch(t *testing.T) {
	fixture := createRepairEpochFixture(t, 42100)
	if _, err := fixture.repositories.OpenRepairEpoch(t.Context(), OpenRepairEpoch{Epoch: fixture.epoch, InitialStagedRevisionID: fixture.stagedID, ProvenanceHash: repairContentHash("c")}); err != nil {
		t.Fatal(err)
	}
	repositoryID := testRepositoryID(t, 42101)
	_, candidateID := mustEligibleMemoryCandidateFixture(t, fixture.repositories, fixture.projectID, repositoryID, fixture.task.ID, 42120)
	episode := mustOpenEpisode(t, fixture.repositories, 42130, fixture.projectID, repositoryID, fixture.task)
	influenceEvent, err := fixture.repositories.RecordEpisodeMemoryInfluence(t.Context(), RecordEpisodeMemoryInfluence{
		ID: "influence-42140", EpisodeID: episode.ID, CandidateID: candidateID,
		Action: retrievalgate.AgentInfluenceActionUsed, JustificationRedacted: "used as-is",
		IdempotencyKey: "idem-42140",
	})
	if err != nil {
		t.Fatal(err)
	}

	neverStaged := repairContentHash("f")
	if _, err := fixture.repositories.RecordRepairMemoryInfluenceLink(t.Context(), RecordRepairMemoryInfluenceLink{
		InfluenceEventID: influenceEvent.ID, EpochID: fixture.epoch.ID, StagedCandidateHash: neverStaged,
		ProvenanceHash: repairContentHash("d"),
	}); err == nil {
		t.Fatal("link accepted a staged candidate hash absent from the epoch")
	}
}

// TestPIPE145alRecordRepairMemoryInfluenceLinkIsIdempotentButRefusesADivergentRetry
// proves both halves of "a double-record is idempotent": recording the exact
// same link twice succeeds and returns the same row, while recording a
// DIFFERENT epoch/candidate under the same influence event is a conflict
// rather than silently overwriting history.
func TestPIPE145alRecordRepairMemoryInfluenceLinkIsIdempotentButRefusesADivergentRetry(t *testing.T) {
	fixture := createRepairEpochFixture(t, 42200)
	if _, err := fixture.repositories.OpenRepairEpoch(t.Context(), OpenRepairEpoch{Epoch: fixture.epoch, InitialStagedRevisionID: fixture.stagedID, ProvenanceHash: repairContentHash("c")}); err != nil {
		t.Fatal(err)
	}
	repositoryID := testRepositoryID(t, 42201)
	_, candidateID := mustEligibleMemoryCandidateFixture(t, fixture.repositories, fixture.projectID, repositoryID, fixture.task.ID, 42220)
	episode := mustOpenEpisode(t, fixture.repositories, 42230, fixture.projectID, repositoryID, fixture.task)
	influenceEvent, err := fixture.repositories.RecordEpisodeMemoryInfluence(t.Context(), RecordEpisodeMemoryInfluence{
		ID: "influence-42240", EpisodeID: episode.ID, CandidateID: candidateID,
		Action: retrievalgate.AgentInfluenceActionRejected, JustificationRedacted: "did not match the finding's actual cause",
		IdempotencyKey: "idem-42240",
	})
	if err != nil {
		t.Fatal(err)
	}
	stagedHash := fixture.epoch.InitialCandidateHash
	input := RecordRepairMemoryInfluenceLink{
		InfluenceEventID: influenceEvent.ID, EpochID: fixture.epoch.ID, StagedCandidateHash: stagedHash,
		ProvenanceHash: repairContentHash("d"),
	}
	first, err := fixture.repositories.RecordRepairMemoryInfluenceLink(t.Context(), input)
	if err != nil {
		t.Fatal(err)
	}
	second, err := fixture.repositories.RecordRepairMemoryInfluenceLink(t.Context(), input)
	if err != nil {
		t.Fatal(err)
	}
	if first.CreatedAt != second.CreatedAt {
		t.Fatalf("double-record was not idempotent: first=%+v second=%+v", first, second)
	}
	links, err := fixture.repositories.RepairMemoryInfluenceLinksForEpoch(t.Context(), fixture.epoch.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(links) != 1 {
		t.Fatalf("double-record produced %d rows, want 1", len(links))
	}

	divergent := input
	divergent.StagedCandidateHash = repairContentHash("e")
	// "e" is not a real staged candidate, so this would fail the existence
	// trigger before ever reaching the conflict check -- record a second,
	// real staged revision so the divergence check is what actually fires.
	secondRevisionID, err := domain.ParseStagedRevisionID("stg_" + testUUID(42250))
	if err != nil {
		t.Fatal(err)
	}
	if err := fixture.repositories.RecordStagedRevision(t.Context(), fixture.projectID, domain.StagedRevision{
		ID: secondRevisionID, EpochID: fixture.epoch.ID, Sequence: 2, ParentHash: fixture.epoch.InitialCandidateHash,
		ContentHash: divergent.StagedCandidateHash, Status: domain.StagedRevisionStatusCandidate, ProvenanceHash: repairContentHash("1"),
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := fixture.repositories.RecordRepairMemoryInfluenceLink(t.Context(), divergent); !errors.Is(err, ErrConflict) {
		t.Fatalf("divergent retry error = %v, want ErrConflict", err)
	}
}
