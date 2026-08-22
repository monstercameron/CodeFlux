package storage

import (
	"testing"

	"codeflux.dev/codeflux/internal/domain"
)

// PIPE-145bh, storage half. internal/repair/authority_boundaries_test.go
// holds this ticket's main consolidated table -- every boundary provable
// with a pure function, no database required. Two of the Verify clause's
// eleven categories are NOT provable that way, because the refusal is
// enforced by a live SQLite transaction and a schema trigger rather than a
// pure function this repository could call in isolation:
//
//   - recurrence (PIPE-145l): "old identity remains closed and recurrence
//     metrics count only linked new findings" is already covered
//     end-to-end by repair_finding_recurrence_query_test.go's
//     TestPIPE145l* suite (identity survives a reworded recurrence,
//     different causes get different identities, counts are project-
//     scoped). What that suite does NOT prove, and what this file adds, is
//     the refusal side: a finding cannot claim recurrence_of an
//     identity that is not actually closed yet.
//
//   - leases and lineage's live CAS mechanics (one live owner per
//     group+attempt, a replay that changes surfaces conflicts) are already
//     covered by repair_epoch_durable_repository_test.go's existing
//     fixtures. Standing up a second, parallel fixture here (canonical
//     surfaces, a compiled group, a started attempt) to re-prove the same
//     mechanic would duplicate that coverage rather than add to it; this
//     file's job is the boundary that suite left unrepresented, not a
//     second copy of the ones it already covers.
//
// The shape-level halves of leases and lineage (a lease missing an expiry,
// an orphaned or self-referencing revision) are in
// internal/repair/authority_boundaries_test.go's own table, since
// domain.NewRepairMutationLease / domain.NewCanonicalRepairRevision /
// domain.NewRepairIntegration are pure and need no database.

// TestPIPE145bh_RecurrenceOfAnOpenFindingIsRefused proves the recurrence
// boundary's refusal side: repair_finding_scope_before_insert (migration
// 000077) requires the finding recurrence_of names to already be closed --
// "old identity remains closed" is meaningless if a still-open finding could
// be claimed as the thing recurring.
func TestPIPE145bh_RecurrenceOfAnOpenFindingIsRefused(t *testing.T) {
	fixture := createRepairEpochFixture(t, 43000)
	if _, err := fixture.repositories.OpenRepairEpoch(t.Context(), OpenRepairEpoch{Epoch: fixture.epoch, InitialStagedRevisionID: fixture.stagedID, ProvenanceHash: repairContentHash("c")}); err != nil {
		t.Fatal(err)
	}
	_, _, stillOpen := prepareRepairFinding(t, fixture, domain.FindingDispositionOpen, 43020)
	if err := fixture.repositories.RecordRepairFindings(t.Context(), fixture.projectID, fixture.epoch.ID, []domain.Finding{stillOpen}, nil); err != nil {
		t.Fatal(err)
	}

	claimedRecurrence := stillOpen
	claimedRecurrence.ID = repairDomainID(t, domain.ParseFindingID, "fnd_", 43025)
	claimedRecurrence.RecurrenceOf = &stillOpen.ID
	// Distinguish the signature so this is a genuinely new finding, not a
	// replay of the same identity.
	claimedRecurrence.ObservedHash = repairContentHash("9")

	if err := fixture.repositories.RecordRepairFindings(t.Context(), fixture.projectID, fixture.epoch.ID, []domain.Finding{claimedRecurrence}, nil); err == nil {
		t.Fatal("recurrence_of an open (not closed) finding was accepted")
	}

	// The finding it claimed as its origin must be provably unaffected by
	// the refused attempt.
	var disposition string
	if err := fixture.repositories.database.sql.QueryRowContext(t.Context(), `SELECT disposition FROM repair_findings WHERE id=?`, stillOpen.ID).Scan(&disposition); err != nil {
		t.Fatal(err)
	}
	if disposition != string(domain.FindingDispositionOpen) {
		t.Fatalf("refused recurrence attempt mutated the origin finding: disposition=%q", disposition)
	}
}
