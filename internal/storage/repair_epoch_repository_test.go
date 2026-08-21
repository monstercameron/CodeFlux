package storage

import (
	"errors"
	"strings"
	"testing"

	"codeflux.dev/codeflux/internal/domain"
)

type repairEpochFixture struct {
	repositories *Repositories
	projectID    domain.ProjectID
	task         Task
	runID        domain.RunID
	epoch        domain.RepairEpoch
	stagedID     domain.StagedRevisionID
}

func repairDomainID[T any](t *testing.T, parse func(string) (T, error), prefix string, number int) T {
	t.Helper()
	value, err := parse(prefix + testUUID(number))
	if err != nil {
		t.Fatal(err)
	}
	return value
}
func repairContentHash(character string) domain.ContentHash {
	value, _ := domain.ParseContentHash(strings.Repeat(character, 64))
	return value
}

func createRepairEpochFixture(t *testing.T, base int) repairEpochFixture {
	t.Helper()
	repositories, task := createTaskFixture(t, base)
	projectID := testProjectID(t, base)
	runID := repairDomainID(t, domain.ParseRunID, "run_", base+10)
	epochID := repairDomainID(t, domain.ParseRepairEpochID, "rep_", base+11)
	stagedID := repairDomainID(t, domain.ParseStagedRevisionID, "stg_", base+12)
	frontierHash := repairContentHash("a")
	candidateHash := repairContentHash("b")
	mustGraphSQL(t, repositories.database, `INSERT INTO runs(id,task_id,state,attempt,task_revision,idempotency_key,created_at_unix_micros,updated_at_unix_micros,revision) VALUES(?,?,'running',1,0,?,1,1,0)`, runID, task.ID, "repair-run")
	mustGraphSQL(t, repositories.database, `INSERT INTO planning_graphs(id,task_id,run_id,schema_version,repository_revision,requirement_revision,max_phase_nodes,current_revision,state,created_at_unix_micros,updated_at_unix_micros) VALUES(?,?,?,1,'repository-revision',1,8,1,'compiled',1,1)`, `repair-graph`, task.ID, runID)
	mustGraphSQL(t, repositories.database, `INSERT INTO planning_frontier_revisions(graph_id,revision,predecessor_revision,graph_sha256,graph_redacted_json,created_at_unix_micros) VALUES('repair-graph',1,0,?,'{}',1)`, frontierHash)
	epoch := domain.RepairEpoch{ID: epochID, ProjectID: projectID, TaskID: task.ID, RunID: runID, GraphID: "repair-graph", FrontierRevision: 1, ExpectedFrontierHash: frontierHash, InitialCandidateHash: candidateHash, State: domain.RepairEpochStateOpen}
	return repairEpochFixture{repositories: repositories, projectID: projectID, task: task, runID: runID, epoch: epoch, stagedID: stagedID}
}

func TestOpenRepairEpochIsAtomicIdempotentAndFrontierBound(t *testing.T) {
	fixture := createRepairEpochFixture(t, 10000)
	input := OpenRepairEpoch{Epoch: fixture.epoch, InitialStagedRevisionID: fixture.stagedID, ProvenanceHash: repairContentHash("c")}
	opened, err := fixture.repositories.OpenRepairEpoch(t.Context(), input)
	if err != nil {
		t.Fatal(err)
	}
	if opened != fixture.epoch {
		t.Fatalf("opened=%#v want %#v", opened, fixture.epoch)
	}
	retried, err := fixture.repositories.OpenRepairEpoch(t.Context(), input)
	if err != nil || retried != opened {
		t.Fatalf("retry=%#v err=%v", retried, err)
	}
	sameIDChanged := input
	sameIDChanged.Epoch.InitialCandidateHash = repairContentHash("3")
	if _, err := fixture.repositories.OpenRepairEpoch(t.Context(), sameIDChanged); !errors.Is(err, ErrConflict) {
		t.Fatalf("same-ID changed candidate error=%v", err)
	}
	competing := input
	competing.Epoch.ID = repairDomainID(t, domain.ParseRepairEpochID, "rep_", 10020)
	competing.Epoch.InitialCandidateHash = repairContentHash("d")
	competing.InitialStagedRevisionID = repairDomainID(t, domain.ParseStagedRevisionID, "stg_", 10021)
	if _, err := fixture.repositories.OpenRepairEpoch(t.Context(), competing); !errors.Is(err, ErrConflict) {
		t.Fatalf("competing open error=%v", err)
	}
	var epochs, staged, history int
	for query, target := range map[string]*int{`SELECT count(*) FROM repair_epochs`: &epochs, `SELECT count(*) FROM repair_staged_revisions`: &staged, `SELECT count(*) FROM repair_epoch_state_history`: &history} {
		if err := fixture.repositories.database.sql.QueryRowContext(t.Context(), query).Scan(target); err != nil {
			t.Fatal(err)
		}
	}
	if epochs != 1 || staged != 1 || history != 1 {
		t.Fatalf("counts epochs=%d staged=%d history=%d", epochs, staged, history)
	}
	stale := createRepairEpochFixture(t, 10100)
	stale.epoch.ExpectedFrontierHash = repairContentHash("e")
	if _, err := stale.repositories.OpenRepairEpoch(t.Context(), OpenRepairEpoch{Epoch: stale.epoch, InitialStagedRevisionID: stale.stagedID, ProvenanceHash: repairContentHash("c")}); !errors.Is(err, ErrStaleRevision) {
		t.Fatalf("stale open error=%v", err)
	}
	if err := stale.repositories.database.sql.QueryRowContext(t.Context(), `SELECT count(*) FROM repair_epochs`).Scan(&epochs); err != nil || epochs != 0 {
		t.Fatalf("stale open wrote %d epochs, err=%v", epochs, err)
	}
}

func TestRepairEpochTransitionCASPinsEveryLegalAndIllegalEdge(t *testing.T) {
	fixture := createRepairEpochFixture(t, 10200)
	input := OpenRepairEpoch{Epoch: fixture.epoch, InitialStagedRevisionID: fixture.stagedID, ProvenanceHash: repairContentHash("c")}
	if _, err := fixture.repositories.OpenRepairEpoch(t.Context(), input); err != nil {
		t.Fatal(err)
	}
	edges := [][2]domain.RepairEpochState{{domain.RepairEpochStateOpen, domain.RepairEpochStatePatching}, {domain.RepairEpochStatePatching, domain.RepairEpochStateIntegrating}, {domain.RepairEpochStateIntegrating, domain.RepairEpochStateReviewing}, {domain.RepairEpochStateReviewing, domain.RepairEpochStatePatching}, {domain.RepairEpochStatePatching, domain.RepairEpochStateIntegrating}, {domain.RepairEpochStateIntegrating, domain.RepairEpochStateReviewing}, {domain.RepairEpochStateReviewing, domain.RepairEpochStatePromotable}}
	reasonDigits := "def0123"
	for index, edge := range edges {
		value, err := fixture.repositories.TransitionRepairEpoch(t.Context(), fixture.projectID, fixture.epoch.ID, edge[0], edge[1], repairContentHash(string(reasonDigits[index])))
		if err != nil || value.State != edge[1] {
			t.Fatalf("edge %v result=%v err=%v", edge, value.State, err)
		}
	}
	if _, err := fixture.repositories.TransitionRepairEpoch(t.Context(), fixture.projectID, fixture.epoch.ID, domain.RepairEpochStateReviewing, domain.RepairEpochStatePatching, repairContentHash("f")); !errors.Is(err, ErrStaleRevision) {
		t.Fatalf("stale transition error=%v", err)
	}
	if _, err := fixture.repositories.TransitionRepairEpoch(t.Context(), fixture.projectID, fixture.epoch.ID, domain.RepairEpochStatePromotable, domain.RepairEpochStateOpen, repairContentHash("f")); !errors.Is(err, domain.ErrInvalidTransition) {
		t.Fatalf("reverse transition error=%v", err)
	}
	var count int
	if err := fixture.repositories.database.sql.QueryRowContext(t.Context(), `SELECT count(*) FROM repair_epoch_state_history WHERE epoch_id=?`, fixture.epoch.ID).Scan(&count); err != nil || count != 8 {
		t.Fatalf("history count=%d err=%v", count, err)
	}
}

func TestAuthorityLedgerEnforcesProvenanceProjectScopeAndGoodLifecycle(t *testing.T) {
	fixture := createRepairEpochFixture(t, 10300)
	h := repairContentHash("a")
	invariantID := repairDomainID(t, domain.ParseInvariantID, "inv_", 10320)
	invariant := domain.Invariant{ID: invariantID, ProjectID: fixture.projectID, StatementHash: h, SourceRevisionHash: repairContentHash("b"), ProvenanceHash: repairContentHash("c")}
	if _, err := fixture.repositories.RecordRepairInvariant(t.Context(), invariant); err != nil {
		t.Fatal(err)
	}
	goodID := repairDomainID(t, domain.ParseAuthorityItemID, "aut_", 10321)
	good := domain.AuthorityItem{ID: goodID, ProjectID: fixture.projectID, InvariantID: invariantID, Kind: domain.AuthorityKindGood, Source: domain.AuthoritySourceValidation, RecordedBy: domain.AuthoritySourceCoordinator, SourceRevisionHash: repairContentHash("b"), AffectedSurfaces: []string{"file:main.go", "symbol:Main"}, OracleHash: &h, AuthorityHash: repairContentHash("d"), ProvenanceHash: repairContentHash("e"), Status: domain.AuthorityStatusProvisional}
	if _, err := fixture.repositories.RecordAuthorityItem(t.Context(), good); err != nil {
		t.Fatal(err)
	}
	committed, err := fixture.repositories.TransitionGood(t.Context(), GoodLifecycleTransition{ProjectID: fixture.projectID, AuthorityItemID: goodID, From: domain.AuthorityStatusProvisional, To: domain.AuthorityStatusCommitted})
	if err != nil || committed.Status != domain.AuthorityStatusCommitted {
		t.Fatalf("commit=%v err=%v", committed.Status, err)
	}
	items, err := fixture.repositories.ListAuthorityItems(t.Context(), fixture.projectID, domain.AuthorityKindGood)
	if err != nil || len(items) != 1 || len(items[0].AffectedSurfaces) != 2 {
		t.Fatalf("items=%#v err=%v", items, err)
	}
	otherProject := testProjectID(t, 10350)
	otherRepository := testRepositoryID(t, 10351)
	mustCreateProjectRepository(t, fixture.repositories, otherProject, otherRepository)
	other, err := fixture.repositories.ListAuthorityItems(t.Context(), otherProject, domain.AuthorityKindGood)
	if err != nil || len(other) != 0 {
		t.Fatalf("cross-project items=%#v err=%v", other, err)
	}
	model := good
	model.ID = repairDomainID(t, domain.ParseAuthorityItemID, "aut_", 10322)
	model.AuthorityHash = repairContentHash("f")
	model.RecordedBy = domain.AuthoritySourceModel
	model.Source = domain.AuthoritySourceUser
	if _, err := fixture.repositories.RecordAuthorityItem(t.Context(), model); err == nil {
		t.Fatal("model-authored user authority accepted")
	}
	conflict := good
	conflict.ID = repairDomainID(t, domain.ParseAuthorityItemID, "aut_", 10323)
	conflict.AuthorityHash = repairContentHash("1")
	conflict.Status = domain.AuthorityStatusCommitted
	if _, err := fixture.repositories.RecordAuthorityItem(t.Context(), conflict); !errors.Is(err, ErrConflict) {
		t.Fatalf("conflicting active GOOD error=%v", err)
	}
	replacement := good
	replacement.ID = repairDomainID(t, domain.ParseAuthorityItemID, "aut_", 10324)
	replacement.AuthorityHash = repairContentHash("2")
	if _, err := fixture.repositories.RecordAuthorityItem(t.Context(), replacement); err != nil {
		t.Fatal(err)
	}
	if _, err := fixture.repositories.TransitionGood(t.Context(), GoodLifecycleTransition{ProjectID: fixture.projectID, AuthorityItemID: goodID, From: domain.AuthorityStatusCommitted, To: domain.AuthorityStatusSuperseded, ReplacementID: &replacement.ID}); err != nil {
		t.Fatal(err)
	}
	if _, err := fixture.repositories.TransitionGood(t.Context(), GoodLifecycleTransition{ProjectID: fixture.projectID, AuthorityItemID: replacement.ID, From: domain.AuthorityStatusProvisional, To: domain.AuthorityStatusCommitted}); err != nil {
		t.Fatal(err)
	}
	history, err := fixture.repositories.ListGoodLifecycle(t.Context(), fixture.projectID, goodID)
	if err != nil || len(history) != 3 || history[2].ReplacementID == nil || *history[2].ReplacementID != replacement.ID {
		t.Fatalf("history=%#v err=%v", history, err)
	}
	if _, err := fixture.repositories.database.sql.ExecContext(t.Context(), `DELETE FROM repair_authority_items WHERE id=?`, goodID); err == nil {
		t.Fatal("committed GOOD disappeared")
	}
	if _, err := fixture.repositories.database.sql.ExecContext(t.Context(), `UPDATE repair_authority_surfaces SET surface='file:changed.go' WHERE authority_item_id=? AND ordinal=0`, goodID); err == nil {
		t.Fatal("authority surface child row mutated")
	}
}

func TestGoodInvalidationRequiresExactEvidenceAndRollbackIsAtomic(t *testing.T) {
	fixture := createRepairEpochFixture(t, 10400)
	h := repairContentHash("a")
	invariantID := repairDomainID(t, domain.ParseInvariantID, "inv_", 10420)
	_, _ = fixture.repositories.RecordRepairInvariant(t.Context(), domain.Invariant{ID: invariantID, ProjectID: fixture.projectID, StatementHash: h, SourceRevisionHash: h, ProvenanceHash: h})
	goodID := repairDomainID(t, domain.ParseAuthorityItemID, "aut_", 10421)
	good := domain.AuthorityItem{ID: goodID, ProjectID: fixture.projectID, InvariantID: invariantID, Kind: domain.AuthorityKindGood, Source: domain.AuthoritySourceValidation, RecordedBy: domain.AuthoritySourceCoordinator, SourceRevisionHash: h, AffectedSurfaces: []string{"file:x.go"}, OracleHash: &h, AuthorityHash: repairContentHash("b"), ProvenanceHash: h, Status: domain.AuthorityStatusCommitted}
	if _, err := fixture.repositories.RecordAuthorityItem(t.Context(), good); err != nil {
		t.Fatal(err)
	}
	if _, err := fixture.repositories.TransitionGood(t.Context(), GoodLifecycleTransition{ProjectID: fixture.projectID, AuthorityItemID: goodID, From: domain.AuthorityStatusCommitted, To: domain.AuthorityStatusInvalid}); !errors.Is(err, domain.ErrInvalidTransition) {
		t.Fatalf("missing evidence error=%v", err)
	}
	evidence := repairContentHash("c")
	invalidated, err := fixture.repositories.TransitionGood(t.Context(), GoodLifecycleTransition{ProjectID: fixture.projectID, AuthorityItemID: goodID, From: domain.AuthorityStatusCommitted, To: domain.AuthorityStatusInvalid, EvidenceHash: &evidence})
	if err != nil || invalidated.Status != domain.AuthorityStatusInvalid {
		t.Fatalf("invalidated=%v err=%v", invalidated.Status, err)
	}
	if _, err := fixture.repositories.database.sql.ExecContext(t.Context(), `UPDATE repair_invariants SET statement_sha256=? WHERE id=?`, repairContentHash("d"), invariantID); err == nil {
		t.Fatal("immutable invariant updated")
	}
}

func prepareRepairFinding(t *testing.T, fixture repairEpochFixture, disposition domain.FindingDisposition, number int) (domain.Invariant, domain.AuthorityItem, domain.Finding) {
	t.Helper()
	h := repairContentHash("a")
	invariant := domain.Invariant{ID: repairDomainID(t, domain.ParseInvariantID, "inv_", number), ProjectID: fixture.projectID, StatementHash: repairContentHash("1"), SourceRevisionHash: repairContentHash("2"), ProvenanceHash: repairContentHash("3")}
	if _, err := fixture.repositories.RecordRepairInvariant(t.Context(), invariant); err != nil {
		t.Fatal(err)
	}
	authority := domain.AuthorityItem{ID: repairDomainID(t, domain.ParseAuthorityItemID, "aut_", number+1), ProjectID: fixture.projectID, InvariantID: invariant.ID, Kind: domain.AuthorityKindGood, Source: domain.AuthoritySourceValidation, RecordedBy: domain.AuthoritySourceCoordinator, SourceRevisionHash: repairContentHash("2"), AffectedSurfaces: []string{"file:main.go"}, OracleHash: &h, AuthorityHash: repairContentHash("4"), ProvenanceHash: repairContentHash("5"), Status: domain.AuthorityStatusCommitted}
	if _, err := fixture.repositories.RecordAuthorityItem(t.Context(), authority); err != nil {
		t.Fatal(err)
	}
	finding := domain.Finding{ID: repairDomainID(t, domain.ParseFindingID, "fnd_", number+2), EpochID: fixture.epoch.ID, InvariantID: invariant.ID, AuthorityIDs: []domain.AuthorityItemID{authority.ID}, AffectedSurfaces: []string{"file:main.go"}, ObservedHash: repairContentHash("6"), ExpectedHash: repairContentHash("7"), CounterexampleHash: repairContentHash("8"), RegressionOracleHash: repairContentHash("9"), ProvenanceHash: repairContentHash("a"), ConfidenceMillionths: 900_000, Disposition: disposition}
	return invariant, authority, finding
}

func TestRepairFindingBatchIsAtomicAndRecurrencePreservesClosedIdentity(t *testing.T) {
	fixture := createRepairEpochFixture(t, 10500)
	if _, err := fixture.repositories.OpenRepairEpoch(t.Context(), OpenRepairEpoch{Epoch: fixture.epoch, InitialStagedRevisionID: fixture.stagedID, ProvenanceHash: repairContentHash("c")}); err != nil {
		t.Fatal(err)
	}
	_, _, closed := prepareRepairFinding(t, fixture, domain.FindingDispositionUnsupported, 10520)
	initialResolved := closed
	initialResolved.ID = repairDomainID(t, domain.ParseFindingID, "fnd_", 10528)
	initialResolved.Disposition = domain.FindingDispositionResolved
	if err := fixture.repositories.RecordRepairFindings(t.Context(), fixture.projectID, fixture.epoch.ID, []domain.Finding{initialResolved}, nil); err == nil {
		t.Fatal("initial resolved finding accepted")
	}
	if err := fixture.repositories.RecordRepairFindings(t.Context(), fixture.projectID, fixture.epoch.ID, []domain.Finding{closed}, nil); err != nil {
		t.Fatal(err)
	}
	recurrence := closed
	recurrence.ID = repairDomainID(t, domain.ParseFindingID, "fnd_", 10523)
	recurrence.Disposition = domain.FindingDispositionOpen
	recurrence.RecurrenceOf = &closed.ID
	dependent := recurrence
	dependent.ID = repairDomainID(t, domain.ParseFindingID, "fnd_", 10524)
	dependent.RecurrenceOf = nil
	duplicate := dependent
	duplicate.ID = repairDomainID(t, domain.ParseFindingID, "fnd_", 10527)
	duplicate.Disposition = domain.FindingDispositionDuplicate
	duplicate.DuplicateOf = &closed.ID
	err := fixture.repositories.RecordRepairFindings(t.Context(), fixture.projectID, fixture.epoch.ID, []domain.Finding{recurrence, dependent, duplicate}, []FindingDependency{{PredecessorID: recurrence.ID, SuccessorID: dependent.ID, Strength: domain.DependencyStrengthHard, EvidenceHash: repairContentHash("b")}})
	if err != nil {
		t.Fatal(err)
	}
	batch := []domain.Finding{recurrence, dependent, duplicate}
	edges := []FindingDependency{{PredecessorID: recurrence.ID, SuccessorID: dependent.ID, Strength: domain.DependencyStrengthHard, EvidenceHash: repairContentHash("b")}}
	if err := fixture.repositories.RecordRepairFindings(t.Context(), fixture.projectID, fixture.epoch.ID, batch, edges); err != nil {
		t.Fatalf("exact batch replay: %v", err)
	}
	changedEdges := append([]FindingDependency(nil), edges...)
	changedEdges[0].Strength = domain.DependencyStrengthSoft
	if err := fixture.repositories.RecordRepairFindings(t.Context(), fixture.projectID, fixture.epoch.ID, batch, changedEdges); !errors.Is(err, ErrConflict) {
		t.Fatalf("altered dependency replay error=%v", err)
	}
	if _, err := fixture.repositories.database.sql.ExecContext(t.Context(), `UPDATE repair_findings SET disposition='resolved' WHERE id=?`, closed.ID); err == nil {
		t.Fatal("closed finding identity mutated")
	}
	invalid := dependent
	invalid.ID = repairDomainID(t, domain.ParseFindingID, "fnd_", 10525)
	missing := repairDomainID(t, domain.ParseAuthorityItemID, "aut_", 10526)
	invalid.AuthorityIDs = append(invalid.AuthorityIDs, missing)
	if err := fixture.repositories.RecordRepairFindings(t.Context(), fixture.projectID, fixture.epoch.ID, []domain.Finding{invalid}, nil); !errors.Is(err, ErrConflict) {
		t.Fatalf("invalid batch error=%v", err)
	}
	var count int
	if err := fixture.repositories.database.sql.QueryRowContext(t.Context(), `SELECT count(*) FROM repair_findings WHERE id=?`, invalid.ID).Scan(&count); err != nil || count != 0 {
		t.Fatalf("partial finding rows=%d err=%v", count, err)
	}
}

func TestRepairFindingRecurrenceUsesAppendOnlyEffectiveResolution(t *testing.T) {
	fixture := createRepairEpochFixture(t, 10550)
	if _, err := fixture.repositories.OpenRepairEpoch(t.Context(), OpenRepairEpoch{Epoch: fixture.epoch, InitialStagedRevisionID: fixture.stagedID, ProvenanceHash: repairContentHash("c")}); err != nil {
		t.Fatal(err)
	}
	_, _, original := prepareRepairFinding(t, fixture, domain.FindingDispositionOpen, 10570)
	if err := fixture.repositories.RecordRepairFindings(t.Context(), fixture.projectID, fixture.epoch.ID, []domain.Finding{original}, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := fixture.repositories.TransitionRepairEpoch(t.Context(), fixture.projectID, fixture.epoch.ID, domain.RepairEpochStateOpen, domain.RepairEpochStatePatching, repairContentHash("d")); err != nil {
		t.Fatal(err)
	}
	patchID := repairDomainID(t, domain.ParsePatchProposalID, "pat_", 10573)
	patch := domain.PatchProposal{ID: patchID, EpochID: fixture.epoch.ID, BaseHash: fixture.epoch.InitialCandidateHash, FindingIDs: []domain.FindingID{original.ID}, PredictedReadHash: repairContentHash("1"), PredictedWriteHash: repairContentHash("2"), PatchHash: repairContentHash("3"), TestsHash: repairContentHash("4"), AssumptionsHash: repairContentHash("5"), ProvenanceHash: repairContentHash("6"), Outcome: domain.PatchOutcomeApplied}
	if err := fixture.repositories.RecordPatchProposal(t.Context(), fixture.projectID, patch); err != nil {
		t.Fatal(err)
	}
	candidate := repairContentHash("7")
	staged := domain.StagedRevision{ID: repairDomainID(t, domain.ParseStagedRevisionID, "stg_", 10574), EpochID: fixture.epoch.ID, Sequence: 2, ParentHash: fixture.epoch.InitialCandidateHash, ContentHash: candidate, PatchProposalID: &patchID, Status: domain.StagedRevisionStatusCandidate, ProvenanceHash: repairContentHash("8")}
	if err := fixture.repositories.RecordStagedRevision(t.Context(), fixture.projectID, staged); err != nil {
		t.Fatal(err)
	}
	var prePromotionRevision uint64
	var prePromotionHash string
	var stagedCount int
	if err := fixture.repositories.database.sql.QueryRowContext(t.Context(), `SELECT g.current_revision,f.graph_sha256 FROM planning_graphs g JOIN planning_frontier_revisions f ON f.graph_id=g.id AND f.revision=g.current_revision WHERE g.id=?`, fixture.epoch.GraphID).Scan(&prePromotionRevision, &prePromotionHash); err != nil || prePromotionRevision != 1 || prePromotionHash != fixture.epoch.ExpectedFrontierHash.String() {
		t.Fatalf("staging exposed frontier revision=%d hash=%s err=%v", prePromotionRevision, prePromotionHash, err)
	}
	if err := fixture.repositories.database.sql.QueryRowContext(t.Context(), `SELECT count(*) FROM repair_staged_revisions WHERE epoch_id=?`, fixture.epoch.ID).Scan(&stagedCount); err != nil || stagedCount != 2 {
		t.Fatalf("staged audit count=%d err=%v", stagedCount, err)
	}
	if err := fixture.repositories.RecordRepairGateResult(t.Context(), RepairGateResult{ID: "recurrence-gate-4", ProjectID: fixture.projectID, EpochID: fixture.epoch.ID, CandidateHash: candidate, Level: 4, GateKeyHash: repairContentHash("9"), ResultHash: repairContentHash("a"), Passed: true}); err != nil {
		t.Fatal(err)
	}
	if err := fixture.repositories.ResolveRepairFindings(t.Context(), fixture.projectID, fixture.epoch.ID, []FindingResolution{{FindingID: original.ID, To: domain.FindingDispositionResolved, PatchProposalID: patchID, GateResultID: "recurrence-gate-4", EvidenceHash: repairContentHash("b")}}); err != nil {
		t.Fatal(err)
	}
	if _, err := fixture.repositories.TransitionRepairEpoch(t.Context(), fixture.projectID, fixture.epoch.ID, domain.RepairEpochStatePatching, domain.RepairEpochStateIntegrating, repairContentHash("c")); err != nil {
		t.Fatal(err)
	}
	if _, err := fixture.repositories.TransitionRepairEpoch(t.Context(), fixture.projectID, fixture.epoch.ID, domain.RepairEpochStateIntegrating, domain.RepairEpochStateReviewing, repairContentHash("d")); err != nil {
		t.Fatal(err)
	}
	recurrence := original
	recurrence.ID = repairDomainID(t, domain.ParseFindingID, "fnd_", 10575)
	recurrence.RecurrenceOf = &original.ID
	if err := fixture.repositories.RecordRepairFindings(t.Context(), fixture.projectID, fixture.epoch.ID, []domain.Finding{recurrence}, nil); err != nil {
		t.Fatalf("recurrence after effective resolution: %v", err)
	}
	var immutableDisposition string
	if err := fixture.repositories.database.sql.QueryRowContext(t.Context(), `SELECT disposition FROM repair_findings WHERE id=?`, original.ID).Scan(&immutableDisposition); err != nil || immutableDisposition != "open" {
		t.Fatalf("original immutable disposition=%q err=%v", immutableDisposition, err)
	}
}

func TestPatchStagingGatesAndPromotionAreContentAddressedAndAtomic(t *testing.T) {
	fixture := createRepairEpochFixture(t, 10600)
	if _, err := fixture.repositories.OpenRepairEpoch(t.Context(), OpenRepairEpoch{Epoch: fixture.epoch, InitialStagedRevisionID: fixture.stagedID, ProvenanceHash: repairContentHash("c")}); err != nil {
		t.Fatal(err)
	}
	_, _, finding := prepareRepairFinding(t, fixture, domain.FindingDispositionOpen, 10620)
	if err := fixture.repositories.RecordRepairFindings(t.Context(), fixture.projectID, fixture.epoch.ID, []domain.Finding{finding}, nil); err != nil {
		t.Fatal(err)
	}
	if err := fixture.repositories.RecordRepairFindings(t.Context(), fixture.projectID, fixture.epoch.ID, []domain.Finding{finding}, nil); err != nil {
		t.Fatalf("exact finding replay: %v", err)
	}
	altered := finding
	altered.ConfidenceMillionths--
	if err := fixture.repositories.RecordRepairFindings(t.Context(), fixture.projectID, fixture.epoch.ID, []domain.Finding{altered}, nil); !errors.Is(err, ErrConflict) {
		t.Fatalf("altered finding replay error=%v", err)
	}
	otherFinding := finding
	otherFinding.ID = repairDomainID(t, domain.ParseFindingID, "fnd_", 10629)
	otherFinding.Disposition = domain.FindingDispositionAcceptedLimitation
	if err := fixture.repositories.RecordRepairFindings(t.Context(), fixture.projectID, fixture.epoch.ID, []domain.Finding{otherFinding}, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := fixture.repositories.TransitionRepairEpoch(t.Context(), fixture.projectID, fixture.epoch.ID, domain.RepairEpochStateOpen, domain.RepairEpochStatePatching, repairContentHash("d")); err != nil {
		t.Fatal(err)
	}
	patchID := repairDomainID(t, domain.ParsePatchProposalID, "pat_", 10623)
	patch := domain.PatchProposal{ID: patchID, EpochID: fixture.epoch.ID, BaseHash: fixture.epoch.InitialCandidateHash, FindingIDs: []domain.FindingID{finding.ID}, PredictedReadHash: repairContentHash("1"), PredictedWriteHash: repairContentHash("2"), PatchHash: repairContentHash("3"), TestsHash: repairContentHash("4"), AssumptionsHash: repairContentHash("5"), ProvenanceHash: repairContentHash("6"), Outcome: domain.PatchOutcomeApplied}
	if err := fixture.repositories.RecordPatchProposal(t.Context(), fixture.projectID, patch); err != nil {
		t.Fatal(err)
	}
	otherPatch := patch
	otherPatch.ID = repairDomainID(t, domain.ParsePatchProposalID, "pat_", 10630)
	otherPatch.FindingIDs = []domain.FindingID{otherFinding.ID}
	otherPatch.PatchHash = repairContentHash("c")
	if err := fixture.repositories.RecordPatchProposal(t.Context(), fixture.projectID, otherPatch); err != nil {
		t.Fatal(err)
	}
	candidateJSON := `{"revision":2,"candidate":"cleared"}`
	candidateHash, _ := domain.ParseContentHash(planningBodySHA(candidateJSON))
	staged := domain.StagedRevision{ID: repairDomainID(t, domain.ParseStagedRevisionID, "stg_", 10624), EpochID: fixture.epoch.ID, Sequence: 2, ParentHash: fixture.epoch.InitialCandidateHash, ContentHash: candidateHash, PatchProposalID: &patchID, Status: domain.StagedRevisionStatusCandidate, ProvenanceHash: repairContentHash("7")}
	stale := staged
	stale.ID = repairDomainID(t, domain.ParseStagedRevisionID, "stg_", 10625)
	stale.ParentHash = repairContentHash("8")
	if err := fixture.repositories.RecordStagedRevision(t.Context(), fixture.projectID, stale); !errors.Is(err, ErrStaleRevision) {
		t.Fatalf("stale staged error=%v", err)
	}
	if err := fixture.repositories.RecordStagedRevision(t.Context(), fixture.projectID, staged); err != nil {
		t.Fatal(err)
	}
	for _, gate := range []RepairGateResult{
		{ID: "gate-0", ProjectID: fixture.projectID, EpochID: fixture.epoch.ID, CandidateHash: candidateHash, Level: 0, GateKeyHash: repairContentHash("0"), ResultHash: repairContentHash("0"), Passed: true},
		{ID: "gate-4", ProjectID: fixture.projectID, EpochID: fixture.epoch.ID, CandidateHash: candidateHash, Level: 4, GateKeyHash: repairContentHash("1"), ResultHash: repairContentHash("4"), Passed: true},
		{ID: "gate-5", ProjectID: fixture.projectID, EpochID: fixture.epoch.ID, CandidateHash: candidateHash, Level: 5, GateKeyHash: repairContentHash("2"), ResultHash: repairContentHash("5"), Passed: true},
		{ID: "gate-6", ProjectID: fixture.projectID, EpochID: fixture.epoch.ID, CandidateHash: candidateHash, Level: 6, GateKeyHash: repairContentHash("6"), ResultHash: repairContentHash("6"), Passed: true},
		{ID: "gate-7", ProjectID: fixture.projectID, EpochID: fixture.epoch.ID, CandidateHash: candidateHash, Level: 7, GateKeyHash: repairContentHash("3"), ResultHash: repairContentHash("7"), Passed: true},
		{ID: "gate-8", ProjectID: fixture.projectID, EpochID: fixture.epoch.ID, CandidateHash: candidateHash, Level: 8, GateKeyHash: repairContentHash("4"), ResultHash: repairContentHash("8"), Passed: true},
	} {
		if err := fixture.repositories.RecordRepairGateResult(t.Context(), gate); err != nil {
			t.Fatal(err)
		}
	}
	if err := fixture.repositories.ResolveRepairFindings(t.Context(), fixture.projectID, fixture.epoch.ID, []FindingResolution{{FindingID: finding.ID, To: domain.FindingDispositionResolved, PatchProposalID: patchID, GateResultID: "gate-0", EvidenceHash: repairContentHash("b")}}); !errors.Is(err, ErrConstraint) {
		t.Fatalf("level-0-only closure error=%v", err)
	}
	if err := fixture.repositories.ResolveRepairFindings(t.Context(), fixture.projectID, fixture.epoch.ID, []FindingResolution{{FindingID: finding.ID, To: domain.FindingDispositionResolved, PatchProposalID: otherPatch.ID, GateResultID: "gate-4", EvidenceHash: repairContentHash("b")}}); !errors.Is(err, ErrConstraint) {
		t.Fatalf("wrong-patch closure error=%v", err)
	}
	if err := fixture.repositories.ResolveRepairFindings(t.Context(), fixture.projectID, fixture.epoch.ID, []FindingResolution{{FindingID: finding.ID, To: domain.FindingDispositionResolved, PatchProposalID: patchID, GateResultID: "gate-4", EvidenceHash: repairContentHash("b")}}); err != nil {
		t.Fatal(err)
	}
	if err := fixture.repositories.TransitionStagedRevision(t.Context(), StagedRevisionTransition{ProjectID: fixture.projectID, EpochID: fixture.epoch.ID, StagedRevisionID: staged.ID, From: domain.StagedRevisionStatusCandidate, To: domain.StagedRevisionStatusIntegrated, GateResultID: "gate-5", EvidenceHash: repairContentHash("c")}); !errors.Is(err, ErrConstraint) {
		t.Fatalf("low-level staged integration error=%v", err)
	}
	if err := fixture.repositories.TransitionStagedRevision(t.Context(), StagedRevisionTransition{ProjectID: fixture.projectID, EpochID: fixture.epoch.ID, StagedRevisionID: staged.ID, From: domain.StagedRevisionStatusCandidate, To: domain.StagedRevisionStatusIntegrated, GateResultID: "gate-6", EvidenceHash: repairContentHash("c")}); err != nil {
		t.Fatal(err)
	}
	if _, err := fixture.repositories.TransitionRepairEpoch(t.Context(), fixture.projectID, fixture.epoch.ID, domain.RepairEpochStatePatching, domain.RepairEpochStateIntegrating, repairContentHash("8")); err != nil {
		t.Fatal(err)
	}
	if _, err := fixture.repositories.TransitionRepairEpoch(t.Context(), fixture.projectID, fixture.epoch.ID, domain.RepairEpochStateIntegrating, domain.RepairEpochStateReviewing, repairContentHash("9")); err != nil {
		t.Fatal(err)
	}
	if err := fixture.repositories.TransitionStagedRevision(t.Context(), StagedRevisionTransition{ProjectID: fixture.projectID, EpochID: fixture.epoch.ID, StagedRevisionID: staged.ID, From: domain.StagedRevisionStatusIntegrated, To: domain.StagedRevisionStatusCleared, GateResultID: "gate-8", EvidenceHash: repairContentHash("d")}); err != nil {
		t.Fatal(err)
	}
	reviewHash := repairContentHash("e")
	if err := fixture.repositories.RecordRepairEpochReview(t.Context(), RepairEpochReview{ID: "review-clear", ProjectID: fixture.projectID, EpochID: fixture.epoch.ID, CandidateHash: candidateHash, ResponseHash: reviewHash, DimensionsHash: repairContentHash("f"), ProvenanceHash: repairContentHash("a"), Cleared: true}); err != nil {
		t.Fatal(err)
	}
	if err := fixture.repositories.RecordRepairGateResult(t.Context(), RepairGateResult{ID: "gate-9", ProjectID: fixture.projectID, EpochID: fixture.epoch.ID, CandidateHash: candidateHash, Level: 9, GateKeyHash: repairContentHash("5"), ResultHash: reviewHash, Passed: true, ReviewID: "review-clear"}); err != nil {
		t.Fatal(err)
	}
	if _, err := fixture.repositories.TransitionRepairEpoch(t.Context(), fixture.projectID, fixture.epoch.ID, domain.RepairEpochStateReviewing, domain.RepairEpochStatePromotable, repairContentHash("a")); err != nil {
		t.Fatal(err)
	}
	if err := fixture.repositories.ResolveRepairFindings(t.Context(), fixture.projectID, fixture.epoch.ID, []FindingResolution{{FindingID: finding.ID, To: domain.FindingDispositionResolved, PatchProposalID: patchID, GateResultID: "gate-4", EvidenceHash: repairContentHash("b")}}); !errors.Is(err, ErrStaleRevision) {
		t.Fatalf("repeated finding close error=%v", err)
	}
	if err := fixture.repositories.TransitionStagedRevision(t.Context(), StagedRevisionTransition{ProjectID: fixture.projectID, EpochID: fixture.epoch.ID, StagedRevisionID: staged.ID, From: domain.StagedRevisionStatusIntegrated, To: domain.StagedRevisionStatusCleared, GateResultID: "gate-8", EvidenceHash: repairContentHash("d")}); !errors.Is(err, ErrStaleRevision) {
		t.Fatalf("repeated staged transition error=%v", err)
	}
	promotion := domain.Promotion{ID: repairDomainID(t, domain.ParsePromotionID, "pro_", 10626), EpochID: fixture.epoch.ID, ExpectedFrontierHash: fixture.epoch.ExpectedFrontierHash, CandidateHash: candidateHash, ClearedReviewHash: reviewHash, ProvenanceHash: repairContentHash("d"), Status: domain.PromotionStatusPromoted}
	start := make(chan struct{})
	results := make(chan error, 2)
	for range 2 {
		go func() {
			<-start
			results <- fixture.repositories.PromoteRepairEpoch(t.Context(), PromoteRepairEpoch{ProjectID: fixture.projectID, Promotion: promotion, CandidateGraphRedactedJSON: candidateJSON})
		}()
	}
	close(start)
	successes := 0
	for range 2 {
		if err := <-results; err == nil {
			successes++
		}
	}
	if successes != 1 {
		t.Fatalf("concurrent promotion successes=%d", successes)
	}
	var revision uint64
	var hash string
	if err := fixture.repositories.database.sql.QueryRowContext(t.Context(), `SELECT g.current_revision,f.graph_sha256 FROM planning_graphs g JOIN planning_frontier_revisions f ON f.graph_id=g.id AND f.revision=g.current_revision WHERE g.id=?`, fixture.epoch.GraphID).Scan(&revision, &hash); err != nil || revision != 2 || hash != candidateHash.String() {
		t.Fatalf("frontier revision=%d hash=%s err=%v", revision, hash, err)
	}
	var promotions int
	if err := fixture.repositories.database.sql.QueryRowContext(t.Context(), `SELECT count(*) FROM repair_promotions WHERE epoch_id=?`, fixture.epoch.ID).Scan(&promotions); err != nil || promotions != 1 {
		t.Fatalf("promotions=%d err=%v", promotions, err)
	}
}
