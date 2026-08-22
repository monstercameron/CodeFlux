package storage

import (
	"testing"

	"codeflux.dev/codeflux/internal/domain"
)

// preparePipe145lAuthority registers one invariant and one committed GOOD
// authority item over it, mirroring the shape
// repair_epoch_repository_test.go's prepareRepairFinding uses for a single
// invariant. It is defined independently here (rather than reused from that
// file) so PIPE-145l's recurrence tests can register more than one
// project-scoped invariant -- repair_invariants enforces
// UNIQUE(project_id, statement_sha256), so distinguishing "cause" requires a
// distinct statementSeed per invariant, which prepareRepairFinding's fixed
// internal content does not offer.
func preparePipe145lAuthority(t *testing.T, fixture repairEpochFixture, statementSeed string, number int) (domain.Invariant, domain.AuthorityItem) {
	t.Helper()
	oracle := repairContentHash("a")
	invariant := domain.Invariant{ID: repairDomainID(t, domain.ParseInvariantID, "inv_", number), ProjectID: fixture.projectID, StatementHash: repairContentHash(statementSeed), SourceRevisionHash: repairContentHash("2"), ProvenanceHash: repairContentHash("3")}
	if _, err := fixture.repositories.RecordRepairInvariant(t.Context(), invariant); err != nil {
		t.Fatal(err)
	}
	authority := domain.AuthorityItem{ID: repairDomainID(t, domain.ParseAuthorityItemID, "aut_", number+1), ProjectID: fixture.projectID, InvariantID: invariant.ID, Kind: domain.AuthorityKindGood, Source: domain.AuthoritySourceValidation, RecordedBy: domain.AuthoritySourceCoordinator, SourceRevisionHash: repairContentHash("2"), AffectedSurfaces: []string{"file:main.go"}, OracleHash: &oracle, AuthorityHash: repairContentHash(statementSeed), ProvenanceHash: repairContentHash("5"), Status: domain.AuthorityStatusCommitted}
	if _, err := fixture.repositories.RecordAuthorityItem(t.Context(), authority); err != nil {
		t.Fatal(err)
	}
	return invariant, authority
}

// pipe145lFinding builds an unpersisted domain.Finding sharing one
// observed/expected/counterexample signature, so recurrence tests can vary
// exactly the fields PIPE-145l's identity must ignore (provenance,
// reproducer, regression oracle, confidence) or exactly the fields it must
// key on (invariant, observed/expected/counterexample).
func pipe145lFinding(t *testing.T, fixture repairEpochFixture, authority domain.AuthorityItem, number int, observed, expected, counterexample, detail string, confidence uint32, disposition domain.FindingDisposition) domain.Finding {
	t.Helper()
	return domain.Finding{
		ID: repairDomainID(t, domain.ParseFindingID, "fnd_", number), EpochID: fixture.epoch.ID, InvariantID: authority.InvariantID,
		AuthorityIDs: []domain.AuthorityItemID{authority.ID}, AffectedSurfaces: []string{"file:main.go"},
		ObservedHash: repairContentHash(observed), ExpectedHash: repairContentHash(expected), CounterexampleHash: repairContentHash(counterexample),
		RegressionOracleHash: repairContentHash(detail), ProvenanceHash: repairContentHash(detail),
		ConfidenceMillionths: confidence, Disposition: disposition,
	}
}

func TestPIPE145lClosedFindingIdentityStableAcrossReworderedDetail(t *testing.T) {
	fixture := createRepairEpochFixture(t, 40000)
	if _, err := fixture.repositories.OpenRepairEpoch(t.Context(), OpenRepairEpoch{Epoch: fixture.epoch, InitialStagedRevisionID: fixture.stagedID, ProvenanceHash: repairContentHash("c")}); err != nil {
		t.Fatal(err)
	}
	invariant, authority := preparePipe145lAuthority(t, fixture, "1", 40020)
	signature := ClosedFindingRecurrenceSignature{InvariantID: invariant.ID, ObservedHash: repairContentHash("6"), ExpectedHash: repairContentHash("7"), CounterexampleHash: repairContentHash("8")}

	if _, found, err := fixture.repositories.DetectClosedFindingRecurrence(t.Context(), fixture.projectID, signature); err != nil || found {
		t.Fatalf("recurrence detected before any finding exists: found=%v err=%v", found, err)
	}

	first := pipe145lFinding(t, fixture, authority, 40023, "6", "7", "8", "d", 900_000, domain.FindingDispositionUnsupported)
	if err := fixture.repositories.RecordRepairFindings(t.Context(), fixture.projectID, fixture.epoch.ID, []domain.Finding{first}, nil); err != nil {
		t.Fatal(err)
	}

	detected, found, err := fixture.repositories.DetectClosedFindingRecurrence(t.Context(), fixture.projectID, signature)
	if err != nil || !found || detected != first.ID {
		t.Fatalf("first-attempt detection: detected=%v found=%v err=%v", detected, found, err)
	}

	// A recurrence recorded on a later attempt with entirely different
	// provenance, regression-oracle evidence, and confidence -- the "detail"
	// this identity deliberately excludes -- must still resolve to the same
	// underlying defect and must reference the closed identity, never mutate
	// it.
	second := pipe145lFinding(t, fixture, authority, 40024, "6", "7", "8", "e", 500_000, domain.FindingDispositionOpen)
	second.RecurrenceOf = &first.ID
	if err := fixture.repositories.RecordRepairFindings(t.Context(), fixture.projectID, fixture.epoch.ID, []domain.Finding{second}, nil); err != nil {
		t.Fatalf("record reworded recurrence: %v", err)
	}
	if _, err := fixture.repositories.database.sql.ExecContext(t.Context(), `UPDATE repair_findings SET disposition='resolved' WHERE id=?`, first.ID); err == nil {
		t.Fatal("closed finding identity mutated by a later, reworded recurrence")
	}
	var originalDisposition string
	if err := fixture.repositories.database.sql.QueryRowContext(t.Context(), `SELECT disposition FROM repair_findings WHERE id=?`, first.ID).Scan(&originalDisposition); err != nil || originalDisposition != string(domain.FindingDispositionUnsupported) {
		t.Fatalf("original disposition=%q err=%v", originalDisposition, err)
	}

	// second is itself still open, so detection against the same signature
	// still returns the still-closed original -- the identity survived the
	// reworded attempt unchanged.
	detectedAgain, found, err := fixture.repositories.DetectClosedFindingRecurrence(t.Context(), fixture.projectID, signature)
	if err != nil || !found || detectedAgain != first.ID {
		t.Fatalf("post-recurrence detection: detected=%v found=%v err=%v", detectedAgain, found, err)
	}
}

func TestPIPE145lDifferentCausesGetDifferentIdentitiesDespiteIdenticalObservedExpectedText(t *testing.T) {
	fixture := createRepairEpochFixture(t, 40100)
	if _, err := fixture.repositories.OpenRepairEpoch(t.Context(), OpenRepairEpoch{Epoch: fixture.epoch, InitialStagedRevisionID: fixture.stagedID, ProvenanceHash: repairContentHash("c")}); err != nil {
		t.Fatal(err)
	}
	invariantA, authorityA := preparePipe145lAuthority(t, fixture, "1", 40120)
	invariantB, authorityB := preparePipe145lAuthority(t, fixture, "2", 40130)

	// Byte-identical observed/expected/counterexample text, but two distinct
	// invariants -- two distinct causes. Neither's closed finding may satisfy
	// a recurrence lookup scoped to the other's cause.
	closedA := pipe145lFinding(t, fixture, authorityA, 40123, "6", "7", "8", "d", 900_000, domain.FindingDispositionUnsupported)
	closedB := pipe145lFinding(t, fixture, authorityB, 40133, "6", "7", "8", "d", 900_000, domain.FindingDispositionUnsupported)
	if err := fixture.repositories.RecordRepairFindings(t.Context(), fixture.projectID, fixture.epoch.ID, []domain.Finding{closedA}, nil); err != nil {
		t.Fatal(err)
	}
	if err := fixture.repositories.RecordRepairFindings(t.Context(), fixture.projectID, fixture.epoch.ID, []domain.Finding{closedB}, nil); err != nil {
		t.Fatal(err)
	}

	signatureA := ClosedFindingRecurrenceSignature{InvariantID: invariantA.ID, ObservedHash: repairContentHash("6"), ExpectedHash: repairContentHash("7"), CounterexampleHash: repairContentHash("8")}
	signatureB := ClosedFindingRecurrenceSignature{InvariantID: invariantB.ID, ObservedHash: repairContentHash("6"), ExpectedHash: repairContentHash("7"), CounterexampleHash: repairContentHash("8")}

	detectedA, found, err := fixture.repositories.DetectClosedFindingRecurrence(t.Context(), fixture.projectID, signatureA)
	if err != nil || !found || detectedA != closedA.ID {
		t.Fatalf("signature A resolved=%v found=%v err=%v, want closedA", detectedA, found, err)
	}
	detectedB, found, err := fixture.repositories.DetectClosedFindingRecurrence(t.Context(), fixture.projectID, signatureB)
	if err != nil || !found || detectedB != closedB.ID {
		t.Fatalf("signature B resolved=%v found=%v err=%v, want closedB", detectedB, found, err)
	}
	if detectedA == detectedB {
		t.Fatal("two findings with different causes resolved to the same identity")
	}
}

func TestPIPE145lRecurrenceOfPreviouslyClosedFindingIsDetectedRatherThanFiledAsNew(t *testing.T) {
	fixture := createRepairEpochFixture(t, 40200)
	if _, err := fixture.repositories.OpenRepairEpoch(t.Context(), OpenRepairEpoch{Epoch: fixture.epoch, InitialStagedRevisionID: fixture.stagedID, ProvenanceHash: repairContentHash("c")}); err != nil {
		t.Fatal(err)
	}
	invariant, authority := preparePipe145lAuthority(t, fixture, "1", 40220)
	closed := pipe145lFinding(t, fixture, authority, 40223, "6", "7", "8", "d", 900_000, domain.FindingDispositionUnsupported)
	if err := fixture.repositories.RecordRepairFindings(t.Context(), fixture.projectID, fixture.epoch.ID, []domain.Finding{closed}, nil); err != nil {
		t.Fatal(err)
	}

	// This is the point of PIPE-145l: a caller assembling a fresh review's
	// findings detects the recurrence BEFORE deciding how to file it, rather
	// than defaulting to an unrelated new finding with no link to history.
	signature := ClosedFindingRecurrenceSignature{InvariantID: invariant.ID, ObservedHash: repairContentHash("6"), ExpectedHash: repairContentHash("7"), CounterexampleHash: repairContentHash("8")}
	detected, found, err := fixture.repositories.DetectClosedFindingRecurrence(t.Context(), fixture.projectID, signature)
	if err != nil || !found || detected != closed.ID {
		t.Fatalf("detection before filing: detected=%v found=%v err=%v", detected, found, err)
	}

	recurrence := pipe145lFinding(t, fixture, authority, 40224, "6", "7", "8", "e", 700_000, domain.FindingDispositionOpen)
	recurrence.RecurrenceOf = &detected
	if err := fixture.repositories.RecordRepairFindings(t.Context(), fixture.projectID, fixture.epoch.ID, []domain.Finding{recurrence}, nil); err != nil {
		t.Fatalf("record detected recurrence: %v", err)
	}

	counts, err := fixture.repositories.ClosedFindingRecurrenceCountsForProject(t.Context(), fixture.projectID)
	if err != nil {
		t.Fatal(err)
	}
	if counts.ClosedFindings != 1 || counts.RecurringClosedFindings != 1 {
		t.Fatalf("counts after one closed original and one open recurrence: %+v", counts)
	}

	// An unrelated new finding under a different invariant, closed directly
	// and with no recurrence link, must move ClosedFindings without moving
	// RecurringClosedFindings -- the recurrence metric counts only findings
	// actually linked by recurrence_of, never every closed finding.
	_, unrelatedAuthority := preparePipe145lAuthority(t, fixture, "2", 40230)
	unrelated := pipe145lFinding(t, fixture, unrelatedAuthority, 40233, "9", "a", "b", "f", 900_000, domain.FindingDispositionInvalid)
	if err := fixture.repositories.RecordRepairFindings(t.Context(), fixture.projectID, fixture.epoch.ID, []domain.Finding{unrelated}, nil); err != nil {
		t.Fatal(err)
	}
	counts, err = fixture.repositories.ClosedFindingRecurrenceCountsForProject(t.Context(), fixture.projectID)
	if err != nil {
		t.Fatal(err)
	}
	if counts.ClosedFindings != 2 || counts.RecurringClosedFindings != 1 {
		t.Fatalf("counts after an unrelated closed finding: %+v", counts)
	}
}

func TestPIPE145lClosedFindingRecurrenceCountsScopedToProject(t *testing.T) {
	first := createRepairEpochFixture(t, 40300)
	if _, err := first.repositories.OpenRepairEpoch(t.Context(), OpenRepairEpoch{Epoch: first.epoch, InitialStagedRevisionID: first.stagedID, ProvenanceHash: repairContentHash("c")}); err != nil {
		t.Fatal(err)
	}
	_, authority := preparePipe145lAuthority(t, first, "1", 40320)
	closed := pipe145lFinding(t, first, authority, 40323, "6", "7", "8", "d", 900_000, domain.FindingDispositionUnsupported)
	if err := first.repositories.RecordRepairFindings(t.Context(), first.projectID, first.epoch.ID, []domain.Finding{closed}, nil); err != nil {
		t.Fatal(err)
	}

	second := createRepairEpochFixture(t, 40400)
	if _, err := second.repositories.OpenRepairEpoch(t.Context(), OpenRepairEpoch{Epoch: second.epoch, InitialStagedRevisionID: second.stagedID, ProvenanceHash: repairContentHash("c")}); err != nil {
		t.Fatal(err)
	}

	firstCounts, err := first.repositories.ClosedFindingRecurrenceCountsForProject(t.Context(), first.projectID)
	if err != nil || firstCounts.ClosedFindings != 1 {
		t.Fatalf("first project counts=%+v err=%v", firstCounts, err)
	}
	secondCounts, err := second.repositories.ClosedFindingRecurrenceCountsForProject(t.Context(), second.projectID)
	if err != nil || secondCounts.ClosedFindings != 0 || secondCounts.RecurringClosedFindings != 0 {
		t.Fatalf("second (unrelated) project counts=%+v err=%v", secondCounts, err)
	}

	invariantA, found, err := first.repositories.DetectClosedFindingRecurrence(t.Context(), second.projectID, ClosedFindingRecurrenceSignature{InvariantID: closed.InvariantID, ObservedHash: repairContentHash("6"), ExpectedHash: repairContentHash("7"), CounterexampleHash: repairContentHash("8")})
	if err != nil || found {
		t.Fatalf("cross-project detection leaked: id=%v found=%v err=%v", invariantA, found, err)
	}
}

func TestPIPE145lDetectAndCountRequireProjectAndSignature(t *testing.T) {
	fixture := createRepairEpochFixture(t, 40500)
	validSignature := ClosedFindingRecurrenceSignature{InvariantID: repairDomainID(t, domain.ParseInvariantID, "inv_", 40520), ObservedHash: repairContentHash("6"), ExpectedHash: repairContentHash("7"), CounterexampleHash: repairContentHash("8")}
	if _, _, err := fixture.repositories.DetectClosedFindingRecurrence(t.Context(), domain.ProjectID{}, validSignature); err == nil {
		t.Fatal("zero project ID accepted")
	}
	if _, _, err := fixture.repositories.DetectClosedFindingRecurrence(t.Context(), fixture.projectID, ClosedFindingRecurrenceSignature{}); err == nil {
		t.Fatal("zero signature accepted")
	}
	if _, err := fixture.repositories.ClosedFindingRecurrenceCountsForProject(t.Context(), domain.ProjectID{}); err == nil {
		t.Fatal("zero project ID accepted for counts")
	}
}
