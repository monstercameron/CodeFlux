package storage

import (
	"testing"

	"codeflux.dev/codeflux/internal/domain"
)

// TestPIPE145ajRepairEpochBenchmarkCountsAreRealNotDefaulted is the
// discrimination proof PIPE-145aj asks for: every count this query reports
// must come from a real row this test inserted, never from a Go zero value
// nobody set. It checks the counts twice -- once against a fresh epoch with
// no activity (where every count is honestly 0 because the query found
// nothing), and again after inserting exactly one of each kind of row
// (where every count must move to reflect it).
func TestPIPE145ajRepairEpochBenchmarkCountsAreRealNotDefaulted(t *testing.T) {
	fixture := createRepairEpochFixture(t, 41000)
	if _, err := fixture.repositories.OpenRepairEpoch(t.Context(), OpenRepairEpoch{Epoch: fixture.epoch, InitialStagedRevisionID: fixture.stagedID, ProvenanceHash: repairContentHash("c")}); err != nil {
		t.Fatal(err)
	}

	zeroCounts, err := fixture.repositories.RepairEpochBenchmarkCountsForProject(t.Context(), fixture.projectID)
	if err != nil {
		t.Fatal(err)
	}
	if zeroCounts.Patches != 0 || zeroCounts.AcceptedPatches != 0 || zeroCounts.AdversarialReviews != 0 || zeroCounts.PatchRetries != 0 || zeroCounts.AcceptedFrontiers != 0 {
		t.Fatalf("fresh epoch has activity counts before any row was inserted: %+v", zeroCounts)
	}
	if zeroCounts.FrontierRevisions != 1 {
		t.Fatalf("frontier revisions = %d, want 1 for the fixture's own opened epoch", zeroCounts.FrontierRevisions)
	}

	_, _, finding := prepareRepairFinding(t, fixture, domain.FindingDispositionOpen, 41020)
	if err := fixture.repositories.RecordRepairFindings(t.Context(), fixture.projectID, fixture.epoch.ID, []domain.Finding{finding}, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := fixture.repositories.TransitionRepairEpoch(t.Context(), fixture.projectID, fixture.epoch.ID, domain.RepairEpochStateOpen, domain.RepairEpochStatePatching, repairContentHash("d")); err != nil {
		t.Fatal(err)
	}

	applied := domain.PatchProposal{
		ID: repairDomainID(t, domain.ParsePatchProposalID, "pat_", 41030), EpochID: fixture.epoch.ID,
		BaseHash: repairContentHash("1"), FindingIDs: []domain.FindingID{finding.ID},
		PredictedReadHash: repairContentHash("2"), PredictedWriteHash: repairContentHash("3"),
		PatchHash: repairContentHash("4"), TestsHash: repairContentHash("5"), AssumptionsHash: repairContentHash("6"),
		ProvenanceHash: repairContentHash("7"), Outcome: domain.PatchOutcomeApplied,
	}
	if err := fixture.repositories.RecordPatchProposal(t.Context(), fixture.projectID, applied); err != nil {
		t.Fatal(err)
	}
	invalid := applied
	invalid.ID = repairDomainID(t, domain.ParsePatchProposalID, "pat_", 41031)
	invalid.PatchHash = repairContentHash("8")
	invalid.Outcome = domain.PatchOutcomeInvalid
	if err := fixture.repositories.RecordPatchProposal(t.Context(), fixture.projectID, invalid); err != nil {
		t.Fatal(err)
	}

	if _, err := fixture.repositories.TransitionRepairEpoch(t.Context(), fixture.projectID, fixture.epoch.ID, domain.RepairEpochStatePatching, domain.RepairEpochStateIntegrating, repairContentHash("e")); err != nil {
		t.Fatal(err)
	}
	if _, err := fixture.repositories.TransitionRepairEpoch(t.Context(), fixture.projectID, fixture.epoch.ID, domain.RepairEpochStateIntegrating, domain.RepairEpochStateReviewing, repairContentHash("f")); err != nil {
		t.Fatal(err)
	}
	review := RepairEpochReview{
		ID: "rev_41040", ProjectID: fixture.projectID, EpochID: fixture.epoch.ID,
		CandidateHash: repairContentHash("9"), ResponseHash: repairContentHash("a"),
		DimensionsHash: repairContentHash("b"), ProvenanceHash: repairContentHash("c"), Cleared: false,
	}
	if err := fixture.repositories.RecordRepairEpochReview(t.Context(), review); err != nil {
		t.Fatal(err)
	}

	// repair_groups/repair_group_attempts/repair_promotions have no exported
	// single-row constructor narrow enough for a metrics-only fixture -- their
	// real write paths are the group-compile / attempt-lifecycle / promotion-
	// barrier machinery this ticket's scope does not otherwise touch. Insert
	// directly, respecting exactly the columns and CHECK constraints migration
	// 000077 declares, so the query under test is exercised against the same
	// row shapes production would write.
	mustGraphSQL(t, fixture.repositories.database, `INSERT INTO repair_groups(id,epoch_id,stable_key_sha256,base_candidate_sha256,scheduled_read_sha256,scheduled_write_sha256,forbidden_write_sha256,patch_budget_sha256,provenance_sha256,state,created_at_unix_micros,updated_at_unix_micros) VALUES(?,?,?,?,?,?,?,?,?,'pending',1,1)`,
		"rpg_41050", fixture.epoch.ID, repairContentHash("1"), repairContentHash("2"), repairContentHash("3"), repairContentHash("4"), repairContentHash("5"), repairContentHash("6"), repairContentHash("7"))
	mustGraphSQL(t, fixture.repositories.database, `INSERT INTO repair_group_attempts(id,group_id,attempt,idempotency_key,base_candidate_sha256,context_sha256,authority_manifest_sha256,provenance_sha256,state,created_at_unix_micros,updated_at_unix_micros) VALUES(?,?,1,?,?,?,?,?,'running',1,1)`,
		"rga_41051", "rpg_41050", "idem-41051", repairContentHash("2"), repairContentHash("8"), repairContentHash("9"), repairContentHash("a"))
	mustGraphSQL(t, fixture.repositories.database, `INSERT INTO repair_group_attempts(id,group_id,attempt,idempotency_key,base_candidate_sha256,context_sha256,authority_manifest_sha256,provenance_sha256,state,created_at_unix_micros,updated_at_unix_micros) VALUES(?,?,2,?,?,?,?,?,'running',2,2)`,
		"rga_41052", "rpg_41050", "idem-41052", repairContentHash("2"), repairContentHash("8"), repairContentHash("9"), repairContentHash("a"))
	mustGraphSQL(t, fixture.repositories.database, `INSERT INTO repair_promotions(id,epoch_id,expected_frontier_sha256,candidate_sha256,cleared_review_sha256,provenance_sha256,status,created_at_unix_micros) VALUES(?,?,?,?,?,?,'promoted',1)`,
		"rpm_41060", fixture.epoch.ID, repairContentHash("b"), repairContentHash("c"), repairContentHash("d"), repairContentHash("e"))

	counts, err := fixture.repositories.RepairEpochBenchmarkCountsForProject(t.Context(), fixture.projectID)
	if err != nil {
		t.Fatal(err)
	}
	if counts.Patches != 2 {
		t.Fatalf("patches = %d, want 2", counts.Patches)
	}
	if counts.AcceptedPatches != 1 {
		t.Fatalf("accepted patches = %d, want 1 (only the applied one)", counts.AcceptedPatches)
	}
	if counts.AdversarialReviews != 1 {
		t.Fatalf("adversarial reviews = %d, want 1", counts.AdversarialReviews)
	}
	if counts.PatchRetries != 1 {
		t.Fatalf("patch retries = %d, want 1 (the group's second attempt only)", counts.PatchRetries)
	}
	if counts.AcceptedFrontiers != 1 {
		t.Fatalf("accepted frontiers = %d, want 1", counts.AcceptedFrontiers)
	}
	if counts.FrontierRevisions != 1 {
		t.Fatalf("frontier revisions = %d, want 1", counts.FrontierRevisions)
	}
}

// TestPIPE145ajRepairEpochBenchmarkCountsScopedToProject proves the same
// project-boundary discipline ClosedFindingRecurrenceCountsForProject
// enforces: activity recorded under one project must never move another
// project's counts.
func TestPIPE145ajRepairEpochBenchmarkCountsScopedToProject(t *testing.T) {
	first := createRepairEpochFixture(t, 41100)
	if _, err := first.repositories.OpenRepairEpoch(t.Context(), OpenRepairEpoch{Epoch: first.epoch, InitialStagedRevisionID: first.stagedID, ProvenanceHash: repairContentHash("c")}); err != nil {
		t.Fatal(err)
	}
	_, _, finding := prepareRepairFinding(t, first, domain.FindingDispositionOpen, 41120)
	if err := first.repositories.RecordRepairFindings(t.Context(), first.projectID, first.epoch.ID, []domain.Finding{finding}, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := first.repositories.TransitionRepairEpoch(t.Context(), first.projectID, first.epoch.ID, domain.RepairEpochStateOpen, domain.RepairEpochStatePatching, repairContentHash("d")); err != nil {
		t.Fatal(err)
	}
	applied := domain.PatchProposal{
		ID: repairDomainID(t, domain.ParsePatchProposalID, "pat_", 41130), EpochID: first.epoch.ID,
		BaseHash: repairContentHash("1"), FindingIDs: []domain.FindingID{finding.ID},
		PredictedReadHash: repairContentHash("2"), PredictedWriteHash: repairContentHash("3"),
		PatchHash: repairContentHash("4"), TestsHash: repairContentHash("5"), AssumptionsHash: repairContentHash("6"),
		ProvenanceHash: repairContentHash("7"), Outcome: domain.PatchOutcomeApplied,
	}
	if err := first.repositories.RecordPatchProposal(t.Context(), first.projectID, applied); err != nil {
		t.Fatal(err)
	}

	second := createRepairEpochFixture(t, 41200)
	if _, err := second.repositories.OpenRepairEpoch(t.Context(), OpenRepairEpoch{Epoch: second.epoch, InitialStagedRevisionID: second.stagedID, ProvenanceHash: repairContentHash("c")}); err != nil {
		t.Fatal(err)
	}

	firstCounts, err := first.repositories.RepairEpochBenchmarkCountsForProject(t.Context(), first.projectID)
	if err != nil || firstCounts.Patches != 1 || firstCounts.AcceptedPatches != 1 {
		t.Fatalf("first project counts=%+v err=%v", firstCounts, err)
	}
	secondCounts, err := second.repositories.RepairEpochBenchmarkCountsForProject(t.Context(), second.projectID)
	if err != nil || secondCounts.Patches != 0 || secondCounts.AcceptedPatches != 0 {
		t.Fatalf("second (unrelated) project counts leaked activity: counts=%+v err=%v", secondCounts, err)
	}
}

func TestPIPE145ajRepairEpochBenchmarkCountsRequireProjectID(t *testing.T) {
	fixture := createRepairEpochFixture(t, 41300)
	if _, err := fixture.repositories.RepairEpochBenchmarkCountsForProject(t.Context(), domain.ProjectID{}); err == nil {
		t.Fatal("zero project ID accepted for repair epoch benchmark counts")
	}
}

// TestPIPE145ajWholeArtifactRevisionKindIsSchemaForbidden backs the claim
// coordinator's assembleRepairEpochMeasurements relies on to report
// WholeArtifactGenerations as a real, measured 0 rather than an omitted
// field: migration 000077's repair_staged_revisions.revision_kind CHECK
// admits only 'root'/'patch'/'integration', so no row in this schema can
// ever represent a whole-artifact regeneration inside a repair epoch. If a
// future migration widened that CHECK, this test would start failing and
// the coordinator comment claiming "schema-forbidden, not omitted" would no
// longer be true.
func TestPIPE145ajWholeArtifactRevisionKindIsSchemaForbidden(t *testing.T) {
	fixture := createRepairEpochFixture(t, 41400)
	if _, err := fixture.repositories.OpenRepairEpoch(t.Context(), OpenRepairEpoch{Epoch: fixture.epoch, InitialStagedRevisionID: fixture.stagedID, ProvenanceHash: repairContentHash("c")}); err != nil {
		t.Fatal(err)
	}
	_, err := fixture.repositories.database.sql.ExecContext(t.Context(),
		`INSERT INTO repair_staged_revisions(id,epoch_id,sequence,parent_sha256,content_sha256,revision_kind,status,provenance_sha256,created_at_unix_micros) VALUES(?,?,2,?,?,?,?,?,?)`,
		"stg_41400_whole", fixture.epoch.ID, repairContentHash("1"), repairContentHash("2"), "whole-artifact", "candidate", repairContentHash("3"), 2)
	if err == nil {
		t.Fatal("schema accepted a whole-artifact revision_kind; WholeArtifactGenerations can no longer be assumed zero by construction")
	}
}
