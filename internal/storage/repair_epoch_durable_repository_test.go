package storage

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"testing"
	"time"

	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/planning"
)

func createCanonicalBlockedFixture(t *testing.T, base int) (repairEpochFixture, domain.EpochAuthoritySnapshot, CurrentAuthorityManifest) {
	t.Helper()
	bound := createBoundAgentRunFixture(t, base)
	projectID := testProjectID(t, base)
	graphID := "canonical-blocked-" + testUUID(base)
	if err := bound.repositories.CreatePlanningGraph(t.Context(), CreatePlanningGraph{TaskID: bound.task.ID, RunID: bound.runID, GraphID: graphID, RepositoryRevision: "repo-rev", RequirementRevision: bound.requirement.Revision}); err != nil {
		t.Fatal(err)
	}
	seed, _ := planning.NewSeed(planning.SeedInput{GraphID: graphID, RepositoryRevision: "repo-rev", RequirementRevision: bound.requirement.Revision, RequirementBody: bound.message.BodyRedacted, RequirementSHA256: bound.requirement.OriginalBodySHA256})
	seed = clearSeedScreenings(t, bound.repositories, seed)
	turn := planningDispatch()
	turn.ID, turn.GraphID, turn.DispatchKey, turn.PredecessorRevision = "canonical-turn-"+testUUID(base), graphID, "canonical-dispatch", seed.Revision
	if err := bound.repositories.RecordPlanningPhaseDispatch(t.Context(), turn); err != nil {
		t.Fatal(err)
	}
	reply, event := `{}`, `{"type":"turn.completed"}`
	if err := bound.repositories.RecordPlanningPhaseResponse(t.Context(), RecordPlanningPhaseResponse{ID: turn.ID, ReplySHA256: planningBodySHA(reply), ReplyRedacted: reply, EventSHA256: planningBodySHA(event), EventRedacted: event, UsageRedactedJSON: `{}`, DecodeAccepted: true, SemanticAccepted: true}); err != nil {
		t.Fatal(err)
	}
	frontier := planningInterfaceFromSeed(seed)
	if err := bound.repositories.AcceptPlanningPhase(t.Context(), turn.ID, seed.Revision, frontier, nil); err != nil {
		t.Fatal(err)
	}
	report := "canonical repair is required"
	review := RecordPlanningPhaseReview{ID: "canonical-review-" + testUUID(base), GraphID: graphID, FrontierRevision: frontier.Revision, PhaseTurnID: turn.ID, ReviewerIdentifier: "hostile", ReviewerProvider: "test", ReviewerLineage: "independent", ReviewerRank: 3, Status: "blocked", ReportSHA256: planningBodySHA(report), ReportRedacted: report}
	finding := RecordPlanningHostileReview{ID: "canonical-row-" + testUUID(base), GraphID: graphID, FrontierRevision: frontier.Revision, PhaseTurnID: turn.ID, PhaseReviewID: review.ID, FindingID: "F-1", Severity: "high", ArtifactSpanRedacted: "span", InvariantRedacted: "invariant", CounterexampleRedacted: "counterexample", RegressionRedacted: "regression", Disposition: "confirmed", BlocksSuccessors: true}
	if err := bound.repositories.RecordSealedPlanningPhaseReview(t.Context(), RecordSealedPlanningPhaseReview{Review: review, Findings: []RecordPlanningHostileReview{finding}}); err != nil {
		t.Fatal(err)
	}
	var frontierHash string
	if err := bound.repositories.database.sql.QueryRowContext(t.Context(), `SELECT graph_sha256 FROM planning_frontier_revisions WHERE graph_id=? AND revision=?`, graphID, frontier.Revision).Scan(&frontierHash); err != nil {
		t.Fatal(err)
	}
	parsedFrontier, _ := domain.ParseContentHash(frontierHash)
	invariantID := repairDomainID(t, domain.ParseInvariantID, "inv_", base+1)
	itemID := repairDomainID(t, domain.ParseAuthorityItemID, "aut_", base+2)
	if _, err := bound.repositories.RecordRepairInvariant(t.Context(), domain.Invariant{ID: invariantID, ProjectID: projectID, StatementHash: repairContentHash("1"), SourceRevisionHash: repairContentHash("2"), ProvenanceHash: repairContentHash("3")}); err != nil {
		t.Fatal(err)
	}
	if _, err := bound.repositories.RecordAuthorityItem(t.Context(), domain.AuthorityItem{ID: itemID, ProjectID: projectID, Kind: domain.AuthorityKindMust, Source: domain.AuthoritySourceUser, RecordedBy: domain.AuthoritySourceCoordinator, SourceRevisionHash: repairContentHash("2"), AffectedSurfaces: []string{"graph"}, AuthorityHash: repairContentHash("4"), ProvenanceHash: repairContentHash("5"), Status: domain.AuthorityStatusCommitted}); err != nil {
		t.Fatal(err)
	}
	must, good, oracle := repairContentHash("6"), repairContentHash("7"), repairContentHash("8")
	authority, _ := domain.DeriveAuthorityManifestHash(must, good, oracle)
	manifest := domain.AuthorityManifest{ID: repairDomainID(t, domain.ParseAuthorityManifestID, "ram_", base+3), ProjectID: projectID, MustHash: must, GoodHash: good, PreferenceHash: repairContentHash("9"), MemoryHash: repairContentHash("a"), ShapeHash: repairContentHash("b"), OracleHash: oracle, AuthorityHash: authority, SourceRevisionHash: repairContentHash("c"), ProvenanceHash: repairContentHash("d")}
	if _, err := bound.repositories.RecordAuthorityManifest(t.Context(), RecordAuthorityManifest{Manifest: manifest, AuthorityItemIDs: []domain.AuthorityItemID{itemID}}); err != nil {
		t.Fatal(err)
	}
	current, err := bound.repositories.GetCurrentAuthorityManifest(t.Context(), projectID)
	if err != nil {
		t.Fatal(err)
	}
	snapshot := domain.EpochAuthoritySnapshot{ManifestID: manifest.ID, AuthorityHash: authority, MustHash: must, GoodHash: good, PreferenceHash: manifest.PreferenceHash, MemoryHash: manifest.MemoryHash, ShapeHash: manifest.ShapeHash, OracleHash: oracle}
	epoch := domain.RepairEpoch{ID: repairDomainID(t, domain.ParseRepairEpochID, "rep_", base+4), ProjectID: projectID, TaskID: bound.task.ID, RunID: bound.runID, GraphID: graphID, FrontierRevision: frontier.Revision, ExpectedFrontierHash: parsedFrontier, InitialCandidateHash: parsedFrontier, State: domain.RepairEpochStateOpen}
	return repairEpochFixture{repositories: bound.repositories, projectID: projectID, task: bound.task, runID: bound.runID, epoch: epoch, stagedID: repairDomainID(t, domain.ParseStagedRevisionID, "stg_", base+5)}, snapshot, current
}

func TestCanonicalBlockedOpenRestartAndCurrentAuthority(t *testing.T) {
	fixture, snapshot, current := createCanonicalBlockedFixture(t, 84000)
	if current.HeadRevision != 1 || current.Manifest.ID != snapshot.ManifestID || len(current.Items) != 1 {
		t.Fatalf("current authority = %#v", current)
	}
	input := OpenCanonicalRepairEpoch{OpenRepairEpoch: OpenRepairEpoch{Epoch: fixture.epoch, InitialStagedRevisionID: fixture.stagedID, ProvenanceHash: repairContentHash("e")}, Authority: snapshot}
	opened, err := fixture.repositories.OpenCanonicalRepairEpoch(t.Context(), input)
	if err != nil {
		t.Fatal(err)
	}
	var graphJSON string
	if err := fixture.repositories.database.sql.QueryRowContext(t.Context(), `SELECT graph_redacted_json FROM planning_frontier_revisions WHERE graph_id=? AND revision=?`, fixture.epoch.GraphID, fixture.epoch.FrontierRevision).Scan(&graphJSON); err != nil {
		t.Fatal(err)
	}
	payload := PlanningCandidatePayload{ProjectID: fixture.projectID, StagedRevisionID: fixture.stagedID, ContentHash: fixture.epoch.ExpectedFrontierHash, ProvenanceHash: repairContentHash("1"), GraphRedactedJSON: graphJSON}
	if err := fixture.repositories.RecordPlanningCandidatePayload(t.Context(), payload); err != nil {
		t.Fatal(err)
	}
	if loaded, err := fixture.repositories.LoadPlanningCandidatePayload(t.Context(), fixture.projectID, fixture.stagedID); err != nil || loaded.GraphRedactedJSON != graphJSON {
		t.Fatalf("payload=%#v err=%v", loaded, err)
	}
	if err := fixture.repositories.RecordPlanningCandidatePayload(t.Context(), payload); err != nil {
		t.Fatal(err)
	}
	changedPayload := payload
	changedPayload.ProvenanceHash = repairContentHash("2")
	if err := fixture.repositories.RecordPlanningCandidatePayload(t.Context(), changedPayload); !errors.Is(err, ErrConflict) {
		t.Fatalf("changed payload=%v", err)
	}
	if _, err := fixture.repositories.database.sql.ExecContext(t.Context(), `UPDATE repair_planning_candidate_payloads SET graph_redacted_json='{}' WHERE staged_revision_id=?`, fixture.stagedID); err == nil {
		t.Fatal("candidate payload mutation accepted")
	}
	restarted := input
	restarted.Epoch.ID = repairDomainID(t, domain.ParseRepairEpochID, "rep_", 84020)
	restarted.InitialStagedRevisionID = repairDomainID(t, domain.ParseStagedRevisionID, "stg_", 84021)
	loaded, err := fixture.repositories.OpenCanonicalRepairEpoch(t.Context(), restarted)
	if err != nil || loaded.ID != opened.ID {
		t.Fatalf("restart open = %#v, %v", loaded, err)
	}
	byFrontier, err := fixture.repositories.LoadCanonicalRepairEpochByFrontier(t.Context(), fixture.projectID, fixture.epoch.GraphID, fixture.epoch.FrontierRevision)
	if err != nil || byFrontier.Epoch.ID != opened.ID || byFrontier.Authority != snapshot || byFrontier.RootRevisionID != fixture.stagedID {
		t.Fatalf("load = %#v, %v", byFrontier, err)
	}
	byID, err := fixture.repositories.LoadCanonicalRepairEpochByID(t.Context(), fixture.projectID, opened.ID)
	if err != nil || byID.RootRevisionID != fixture.stagedID {
		t.Fatalf("load by ID=%#v err=%v", byID, err)
	}
	changed := restarted
	changed.Authority.ShapeHash = repairContentHash("f")
	if _, err := fixture.repositories.OpenCanonicalRepairEpoch(t.Context(), changed); !errors.Is(err, ErrConflict) {
		t.Fatalf("changed restart = %v", err)
	}
	var epochs, roots int
	_ = fixture.repositories.database.sql.QueryRowContext(t.Context(), `SELECT count(*) FROM repair_epochs`).Scan(&epochs)
	_ = fixture.repositories.database.sql.QueryRowContext(t.Context(), `SELECT count(*) FROM repair_staged_revisions`).Scan(&roots)
	if epochs != 1 || roots != 1 {
		t.Fatalf("restart wrote epochs=%d roots=%d", epochs, roots)
	}
}

func TestCausalRepairReviewChainTraversesCanonicalBatchIntegration(t *testing.T) {
	fixture, snapshot, _ := createCanonicalBlockedFixture(t, 84_080)
	if _, err := fixture.repositories.OpenCanonicalRepairEpoch(t.Context(), OpenCanonicalRepairEpoch{
		OpenRepairEpoch: OpenRepairEpoch{Epoch: fixture.epoch, InitialStagedRevisionID: fixture.stagedID, ProvenanceHash: repairContentHash("e")},
		Authority:       snapshot,
	}); err != nil {
		t.Fatal(err)
	}
	var legacyReviewID string
	if err := fixture.repositories.database.sql.QueryRowContext(t.Context(), `SELECT id FROM planning_phase_reviews WHERE graph_id=? AND status='blocked'`, fixture.epoch.GraphID).Scan(&legacyReviewID); err != nil {
		t.Fatal(err)
	}
	priorBatchID, groupID := "causal-prior-batch", "causal-prior-group"
	patchID, integrationID := "causal-patch-revision", "causal-integration-revision"
	patchHash, integrationHash := repairContentHash("1"), repairContentHash("2")
	mustGraphSQL(t, fixture.repositories.database, `INSERT INTO repair_batches(id,epoch_id,source_review_id,stable_key_sha256,base_revision_id,base_candidate_sha256,provenance_sha256,created_at_unix_micros) VALUES(?,?,?,?,?,?,?,2)`, priorBatchID, fixture.epoch.ID, legacyReviewID, repairContentHash("3"), fixture.stagedID, fixture.epoch.ExpectedFrontierHash, repairContentHash("4"))
	mustGraphSQL(t, fixture.repositories.database, `INSERT INTO repair_groups(id,epoch_id,stable_key_sha256,base_candidate_sha256,scheduled_read_sha256,scheduled_write_sha256,forbidden_write_sha256,patch_budget_sha256,provenance_sha256,state,revision,created_at_unix_micros,updated_at_unix_micros) VALUES(?,?,?,?,?,?,?,?,?,'complete',1,2,2)`, groupID, fixture.epoch.ID, repairContentHash("5"), fixture.epoch.ExpectedFrontierHash, repairContentHash("6"), repairContentHash("7"), repairContentHash("8"), repairContentHash("9"), repairContentHash("a"))
	mustGraphSQL(t, fixture.repositories.database, `INSERT INTO repair_batch_groups(batch_id,group_id,ordinal) VALUES(?,?,0)`, priorBatchID, groupID)
	mustGraphSQL(t, fixture.repositories.database, `INSERT INTO repair_staged_revisions(id,epoch_id,sequence,parent_sha256,content_sha256,epoch_root_sha256,parent_revision_id,revision_kind,origin_group_id,canonical_final,status,provenance_sha256,created_at_unix_micros) VALUES(?,?,?,?,?,?,?,'patch',?,0,'integrated',?,3)`, patchID, fixture.epoch.ID, 2, fixture.epoch.ExpectedFrontierHash, patchHash, fixture.epoch.ExpectedFrontierHash, fixture.stagedID, groupID, repairContentHash("b"))
	mustGraphSQL(t, fixture.repositories.database, `INSERT INTO repair_staged_revisions(id,epoch_id,sequence,parent_sha256,content_sha256,epoch_root_sha256,parent_revision_id,revision_kind,canonical_final,status,provenance_sha256,created_at_unix_micros) VALUES(?,?,?,?,?,?,?,'integration',1,'integrated',?,4)`, integrationID, fixture.epoch.ID, 3, patchHash, integrationHash, fixture.epoch.ExpectedFrontierHash, patchID, repairContentHash("c"))
	mustGraphSQL(t, fixture.repositories.database, `INSERT INTO repair_stage_integrations(id,epoch_id,output_revision_id,ordering_sha256,provenance_sha256,created_at_unix_micros) VALUES('causal-integration',?,?,?,?,4)`, fixture.epoch.ID, integrationID, repairContentHash("d"), repairContentHash("e"))
	mustGraphSQL(t, fixture.repositories.database, `INSERT INTO repair_stage_integration_inputs(integration_id,input_revision_id,ordinal) VALUES('causal-integration',?,0)`, patchID)
	canonicalReviewID := "causal-canonical-review"
	mustGraphSQL(t, fixture.repositories.database, `INSERT INTO repair_epoch_reviews(id,epoch_id,candidate_sha256,response_sha256,dimensions_sha256,authority_manifest_sha256,good_manifest_sha256,reviewer_configuration_sha256,findings_sha256,status,sealed,provenance_sha256,created_at_unix_micros) VALUES(?,?,?,?,?,?,?,?,?,'blocked',1,?,5)`, canonicalReviewID, fixture.epoch.ID, integrationHash, repairContentHash("f"), repairContentHash("0"), snapshot.AuthorityHash, snapshot.GoodHash, repairContentHash("1"), repairContentHash("2"), repairContentHash("3"))
	mustGraphSQL(t, fixture.repositories.database, `INSERT INTO repair_batches(id,epoch_id,source_review_id,stable_key_sha256,base_revision_id,base_candidate_sha256,provenance_sha256,created_at_unix_micros) VALUES('causal-current-batch',?,?,?,?,?,?,6)`, fixture.epoch.ID, canonicalReviewID, repairContentHash("4"), integrationID, integrationHash, repairContentHash("5"))
	if err := fixture.repositories.database.RunInTransaction(t.Context(), func(transaction *Transaction) error {
		reviews, err := loadCausalPlanningRepairReviewIDsTx(t.Context(), transaction, fixture.epoch.GraphID, canonicalReviewID)
		if err != nil {
			return err
		}
		if len(reviews) != 1 || reviews[0] != legacyReviewID {
			return fmt.Errorf("causal reviews = %v, want [%s]", reviews, legacyReviewID)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestPlanningDispatchAuthenticatesCanonicalBlockedReviewGroupAttempt(t *testing.T) {
	fixture, snapshot, _ := createCanonicalBlockedFixture(t, 84900)
	if _, err := fixture.repositories.OpenCanonicalRepairEpoch(t.Context(), OpenCanonicalRepairEpoch{
		OpenRepairEpoch: OpenRepairEpoch{Epoch: fixture.epoch, InitialStagedRevisionID: fixture.stagedID, ProvenanceHash: repairContentHash("1")},
		Authority:       snapshot,
	}); err != nil {
		t.Fatal(err)
	}
	reviewID := "canonical-planning-review-dispatch"
	groupID := repairDomainID(t, domain.ParseRepairGroupID, "rpg_", 84910)
	earlierPendingGroupID := repairDomainID(t, domain.ParseRepairGroupID, "rpg_", 84909)
	attemptID := repairDomainID(t, domain.ParseRepairAttemptID, "rpa_", 84911)
	mustGraphSQL(t, fixture.repositories.database, `INSERT INTO repair_epoch_reviews(id,epoch_id,candidate_sha256,response_sha256,dimensions_sha256,authority_manifest_sha256,good_manifest_sha256,reviewer_configuration_sha256,findings_sha256,status,sealed,provenance_sha256,created_at_unix_micros) VALUES(?,?,?,?,?,?,?,?,?,'blocked',1,?,2)`, reviewID, fixture.epoch.ID, fixture.epoch.ExpectedFrontierHash, repairContentHash("2"), repairContentHash("3"), snapshot.AuthorityHash, snapshot.GoodHash, repairContentHash("4"), repairContentHash("5"), repairContentHash("6"))
	payload := `{"phase":"interface","answer":{"verdict":"blocked","report":"blocked","findings":[]}}`
	mustGraphSQL(t, fixture.repositories.database, `INSERT INTO repair_epoch_review_payloads(review_id,payload_sha256,payload_redacted_json,created_at_unix_micros) VALUES(?,?,?,2)`, reviewID, planningBodySHA(payload), payload)
	mustGraphSQL(t, fixture.repositories.database, `INSERT INTO repair_batches(id,epoch_id,source_review_id,stable_key_sha256,base_revision_id,base_candidate_sha256,provenance_sha256,created_at_unix_micros) VALUES('canonical-dispatch-batch',?,?,?,?,?,?,2)`, fixture.epoch.ID, reviewID, repairContentHash("7"), fixture.stagedID, fixture.epoch.ExpectedFrontierHash, repairContentHash("8"))
	mustGraphSQL(t, fixture.repositories.database, `INSERT INTO repair_batch_contexts(batch_id,phase,report_sha256,report_redacted,created_at_unix_micros) VALUES('canonical-dispatch-batch','interface',?,'blocked canonical review',2)`, planningBodySHA("blocked canonical review"))
	mustGraphSQL(t, fixture.repositories.database, `INSERT INTO repair_groups(id,epoch_id,stable_key_sha256,base_candidate_sha256,scheduled_read_sha256,scheduled_write_sha256,forbidden_write_sha256,patch_budget_sha256,provenance_sha256,state,current_attempt_id,revision,created_at_unix_micros,updated_at_unix_micros) VALUES(?,?,?,?,?,?,?,?,?,'pending',NULL,1,2,2)`, earlierPendingGroupID, fixture.epoch.ID, repairContentHash("8"), fixture.epoch.ExpectedFrontierHash, repairContentHash("9"), repairContentHash("a"), repairContentHash("b"), repairContentHash("c"), repairContentHash("d"))
	mustGraphSQL(t, fixture.repositories.database, `INSERT INTO repair_groups(id,epoch_id,stable_key_sha256,base_candidate_sha256,scheduled_read_sha256,scheduled_write_sha256,forbidden_write_sha256,patch_budget_sha256,provenance_sha256,state,current_attempt_id,revision,created_at_unix_micros,updated_at_unix_micros) VALUES(?,?,?,?,?,?,?,?,?,'ready',NULL,1,2,2)`, groupID, fixture.epoch.ID, repairContentHash("9"), fixture.epoch.ExpectedFrontierHash, repairContentHash("a"), repairContentHash("b"), repairContentHash("c"), repairContentHash("d"), repairContentHash("e"))
	mustGraphSQL(t, fixture.repositories.database, `INSERT INTO repair_batch_groups(batch_id,group_id,ordinal) VALUES('canonical-dispatch-batch',?,0),('canonical-dispatch-batch',?,1)`, earlierPendingGroupID, groupID)
	mustGraphSQL(t, fixture.repositories.database, `INSERT INTO repair_group_attempts(id,group_id,attempt,idempotency_key,base_candidate_sha256,context_sha256,authority_manifest_sha256,provenance_sha256,state,created_at_unix_micros,updated_at_unix_micros) VALUES(?,?,1,'canonical-dispatch-attempt',?,?,?,?,'running',2,2)`, attemptID, groupID, fixture.epoch.ExpectedFrontierHash, repairContentHash("f"), snapshot.AuthorityHash, repairContentHash("0"))
	mustGraphSQL(t, fixture.repositories.database, `UPDATE repair_groups SET state='running',current_attempt_id=?,revision=2 WHERE id=?`, attemptID, groupID)
	dispatch := RecordPlanningPhaseDispatch{
		ID: "canonical-dispatch-turn", GraphID: fixture.epoch.GraphID, PredecessorRevision: fixture.epoch.FrontierRevision,
		Phase: planning.PhaseInterface, Subject: "canonical repair", DispatchKey: "canonical-dispatch-key",
		RepairReviewID: reviewID, RepairEpochID: fixture.epoch.ID, RepairGroupID: groupID, RepairAttemptID: attemptID,
		ModelIdentifier: "gpt-5.6-luna", ProducerProvider: "fixture", ProducerLineage: "fixture", ProducerRank: 1, ModelEffort: "low",
		RouteBasisRedacted: "canonical blocked review", ProviderPromptSHA256: planningBodySHA("p"), ProviderPromptRedacted: "p",
		ReplayPromptSHA256: planningBodySHA("p"), ReplayPromptRedacted: "p", SchemaSHA256: planningBodySHA("{}"), SchemaRedactedJSON: "{}",
	}
	if err := fixture.repositories.RecordPlanningPhaseDispatch(t.Context(), dispatch); err != nil {
		t.Fatalf("canonical blocked review dispatch rejected: %v", err)
	}
	var graphJSON string
	if err := fixture.repositories.database.sql.QueryRowContext(t.Context(), `SELECT graph_redacted_json FROM planning_frontier_revisions WHERE graph_id=? AND revision=?`, fixture.epoch.GraphID, fixture.epoch.FrontierRevision).Scan(&graphJSON); err != nil {
		t.Fatal(err)
	}
	if err := fixture.repositories.RecordPlanningCandidatePayload(t.Context(), PlanningCandidatePayload{ProjectID: fixture.projectID, StagedRevisionID: fixture.stagedID, ContentHash: fixture.epoch.ExpectedFrontierHash, ProvenanceHash: repairContentHash("1"), GraphRedactedJSON: graphJSON}); err != nil {
		t.Fatal(err)
	}
	work, err := fixture.repositories.LoadNextCanonicalRepairWork(t.Context(), fixture.projectID, fixture.epoch.ID)
	if err != nil || work.Group.Group.ID != groupID || work.CurrentAttemptID == nil || *work.CurrentAttemptID != attemptID || work.NextAttempt != 1 {
		t.Fatalf("running group was not authoritative over earlier pending group: work=%#v err=%v", work, err)
	}
	mustGraphSQL(t, fixture.repositories.database, `UPDATE repair_group_attempts SET state='retryable' WHERE id=?`, attemptID)
	mustGraphSQL(t, fixture.repositories.database, `UPDATE repair_groups SET state='retryable-failed',current_attempt_id=NULL,revision=revision+1 WHERE id=?`, groupID)
	if err := fixture.repositories.TransitionRepairGroup(t.Context(), fixture.projectID, groupID, domain.RepairGroupRetryableFailed, domain.RepairGroupReady, repairContentHash("2")); err != nil {
		t.Fatal(err)
	}
	work, err = fixture.repositories.LoadNextCanonicalRepairWork(t.Context(), fixture.projectID, fixture.epoch.ID)
	if err != nil || work.Group.Group.ID != groupID || work.CurrentAttemptID != nil || work.NextAttempt != 2 {
		t.Fatalf("ready retry was not authoritative over earlier pending group: work=%#v err=%v", work, err)
	}
	wrongGroup := dispatch
	wrongGroup.ID = "canonical-dispatch-turn-wrong-group"
	wrongGroup.DispatchKey = "canonical-dispatch-key-wrong-group"
	wrongGroup.RepairGroupID = repairDomainID(t, domain.ParseRepairGroupID, "rpg_", 84912)
	if err := fixture.repositories.RecordPlanningPhaseDispatch(t.Context(), wrongGroup); !errors.Is(err, ErrConflict) {
		t.Fatalf("unbound canonical group dispatch=%v", err)
	}
	wrongPhase := dispatch
	wrongPhase.ID = "canonical-dispatch-turn-wrong-phase"
	wrongPhase.DispatchKey = "canonical-dispatch-key-wrong-phase"
	wrongPhase.Phase = planning.PhaseSemantics
	if err := fixture.repositories.RecordPlanningPhaseDispatch(t.Context(), wrongPhase); !errors.Is(err, ErrConflict) {
		t.Fatalf("canonical review phase mismatch dispatch=%v", err)
	}
}

func TestEnsureCanonicalAuthorityBootstrapRestart(t *testing.T) {
	repositories, _ := createTaskFixture(t, 84050)
	projectID := testProjectID(t, 84050)
	source := repairContentHash("1")
	input := EnsureCanonicalAuthorityBootstrap{Invariant: domain.Invariant{ID: repairDomainID(t, domain.ParseInvariantID, "inv_", 84051), ProjectID: projectID, StatementHash: repairContentHash("2"), SourceRevisionHash: source, ProvenanceHash: repairContentHash("3")}, Must: domain.AuthorityItem{ID: repairDomainID(t, domain.ParseAuthorityItemID, "aut_", 84052), ProjectID: projectID, Kind: domain.AuthorityKindMust, Source: domain.AuthoritySourceUser, RecordedBy: domain.AuthoritySourceCoordinator, SourceRevisionHash: source, AffectedSurfaces: []string{"requirement"}, AuthorityHash: repairContentHash("4"), ProvenanceHash: repairContentHash("5"), Status: domain.AuthorityStatusCommitted}}
	first, err := repositories.EnsureCanonicalAuthorityBootstrap(t.Context(), input)
	if err != nil {
		t.Fatal(err)
	}
	retry := input
	retry.Invariant.ID = repairDomainID(t, domain.ParseInvariantID, "inv_", 84053)
	retry.Must.ID = repairDomainID(t, domain.ParseAuthorityItemID, "aut_", 84054)
	loaded, err := repositories.EnsureCanonicalAuthorityBootstrap(t.Context(), retry)
	if err != nil || loaded.Invariant.ID != first.Invariant.ID || loaded.Must.ID != first.Must.ID {
		t.Fatalf("restart=%#v err=%v", loaded, err)
	}
	changed := retry
	changed.Must.ProvenanceHash = repairContentHash("6")
	if _, err := repositories.EnsureCanonicalAuthorityBootstrap(t.Context(), changed); !errors.Is(err, ErrConflict) {
		t.Fatalf("changed bootstrap=%v", err)
	}
	var invariants, musts int
	_ = repositories.database.sql.QueryRowContext(t.Context(), `SELECT count(*) FROM repair_invariants`).Scan(&invariants)
	_ = repositories.database.sql.QueryRowContext(t.Context(), `SELECT count(*) FROM repair_authority_items`).Scan(&musts)
	if invariants != 1 || musts != 1 {
		t.Fatalf("rows invariant=%d must=%d", invariants, musts)
	}
}

func TestCanonicalPromotionRejectsInvalidPlanningTransitionWithoutConsumingTurn(t *testing.T) {
	fixture, snapshot, _ := createCanonicalBlockedFixture(t, 84070)
	if _, err := fixture.repositories.OpenCanonicalRepairEpoch(t.Context(), OpenCanonicalRepairEpoch{OpenRepairEpoch: OpenRepairEpoch{Epoch: fixture.epoch, InitialStagedRevisionID: fixture.stagedID, ProvenanceHash: repairContentHash("1")}, Authority: snapshot}); err != nil {
		t.Fatal(err)
	}
	var graphJSON, reviewID string
	if err := fixture.repositories.database.sql.QueryRowContext(t.Context(), `SELECT graph_redacted_json FROM planning_frontier_revisions WHERE graph_id=? AND revision=?`, fixture.epoch.GraphID, fixture.epoch.FrontierRevision).Scan(&graphJSON); err != nil {
		t.Fatal(err)
	}
	if err := fixture.repositories.database.sql.QueryRowContext(t.Context(), `SELECT id FROM planning_phase_reviews WHERE graph_id=? AND frontier_revision=? AND status='blocked'`, fixture.epoch.GraphID, fixture.epoch.FrontierRevision).Scan(&reviewID); err != nil {
		t.Fatal(err)
	}
	var candidate planning.Graph
	if err := json.Unmarshal([]byte(graphJSON), &candidate); err != nil {
		t.Fatal(err)
	}
	candidate.Revision++
	encoded, err := json.Marshal(candidate)
	if err != nil {
		t.Fatal(err)
	}
	candidateHash, _ := domain.ParseContentHash(planningBodySHA(string(encoded)))
	finalID := repairDomainID(t, domain.ParseStagedRevisionID, "stg_", 84076)
	parent := fixture.stagedID
	if err := fixture.repositories.RecordCanonicalRepairRevision(t.Context(), fixture.projectID, domain.CanonicalRepairRevision{ID: finalID, EpochID: fixture.epoch.ID, RootHash: fixture.epoch.ExpectedFrontierHash, ParentHash: fixture.epoch.ExpectedFrontierHash, CandidateHash: candidateHash, ProvenanceHash: repairContentHash("2"), ParentRevisionID: &parent, Kind: domain.StagedRevisionIntegration, CanonicalFinal: true}); err != nil {
		t.Fatal(err)
	}
	if err := fixture.repositories.RecordPlanningCandidatePayload(t.Context(), PlanningCandidatePayload{ProjectID: fixture.projectID, StagedRevisionID: finalID, ContentHash: candidateHash, ProvenanceHash: repairContentHash("3"), GraphRedactedJSON: string(encoded)}); err != nil {
		t.Fatal(err)
	}
	turn := planningDispatch()
	turn.ID = "promotion-invalid-turn"
	turn.GraphID = fixture.epoch.GraphID
	turn.DispatchKey = "promotion-invalid"
	turn.PredecessorRevision = fixture.epoch.FrontierRevision
	turn.RepairReviewID = reviewID
	if err := fixture.repositories.RecordPlanningPhaseDispatch(t.Context(), turn); err != nil {
		t.Fatal(err)
	}
	reply, event := `{}`, `{"type":"turn.completed"}`
	if err := fixture.repositories.RecordPlanningPhaseResponse(t.Context(), RecordPlanningPhaseResponse{ID: turn.ID, ReplySHA256: planningBodySHA(reply), ReplyRedacted: reply, EventSHA256: planningBodySHA(event), EventRedacted: event, UsageRedactedJSON: `{}`, DecodeAccepted: true, SemanticAccepted: true}); err != nil {
		t.Fatal(err)
	}
	promotion := domain.Promotion{ID: repairDomainID(t, domain.ParsePromotionID, "pro_", 84077), EpochID: fixture.epoch.ID, ExpectedFrontierHash: fixture.epoch.ExpectedFrontierHash, CandidateHash: candidateHash, ClearedReviewHash: repairContentHash("4"), ProvenanceHash: repairContentHash("5"), Status: domain.PromotionStatusPromoted}
	err = fixture.repositories.PromoteCanonicalRepairEpoch(t.Context(), PromoteCanonicalRepairEpoch{ProjectID: fixture.projectID, Promotion: promotion, FinalRevisionID: finalID, SealedReviewID: "review", AuthorityManifestHash: snapshot.AuthorityHash, EnvironmentHash: repairContentHash("6"), ReviewerConfigurationHash: repairContentHash("7"), FindingsHash: repairContentHash("8"), RepairPlanningTurnIDs: []string{turn.ID}})
	if !errors.Is(err, ErrConflict) {
		t.Fatalf("invalid transition promotion=%v", err)
	}
	var state string
	var current uint64
	if err := fixture.repositories.database.sql.QueryRowContext(t.Context(), `SELECT state FROM planning_phase_turns WHERE id=?`, turn.ID).Scan(&state); err != nil {
		t.Fatal(err)
	}
	if err := fixture.repositories.database.sql.QueryRowContext(t.Context(), `SELECT current_revision FROM planning_graphs WHERE id=?`, fixture.epoch.GraphID).Scan(&current); err != nil {
		t.Fatal(err)
	}
	if state != "responded" || current != fixture.epoch.FrontierRevision {
		t.Fatalf("rollback state=%s frontier=%d", state, current)
	}
}

func TestCanonicalFindingRestartConvergesAndAuthenticatesHostSurfaces(t *testing.T) {
	fixture, snapshot, _ := createCanonicalBlockedFixture(t, 84100)
	input := OpenCanonicalRepairEpoch{OpenRepairEpoch: OpenRepairEpoch{Epoch: fixture.epoch, InitialStagedRevisionID: fixture.stagedID, ProvenanceHash: repairContentHash("e")}, Authority: snapshot}
	if _, err := fixture.repositories.OpenCanonicalRepairEpoch(t.Context(), input); err != nil {
		t.Fatal(err)
	}
	surfaceID := repairDomainID(t, domain.ParseCanonicalSurfaceID, "srf_", 84120)
	surface := domain.CanonicalSurface{ID: surfaceID, ProjectID: fixture.projectID, Kind: domain.CanonicalSurfaceState, Revision: fixture.epoch.FrontierRevision, CanonicalNameHash: repairContentHash("1"), ContentHash: repairContentHash("2"), ProvenanceHash: repairContentHash("3")}
	ensured, err := fixture.repositories.EnsureCanonicalSurfaces(t.Context(), []domain.CanonicalSurface{surface}, nil)
	if err != nil {
		t.Fatal(err)
	}
	surfaceID = ensured[0].ID
	retrySurface := surface
	retrySurface.ID = repairDomainID(t, domain.ParseCanonicalSurfaceID, "srf_", 84119)
	restartedSurfaces, err := fixture.repositories.EnsureCanonicalSurfaces(t.Context(), []domain.CanonicalSurface{retrySurface}, nil)
	if err != nil || restartedSurfaces[0].ID != surfaceID {
		t.Fatalf("restart surfaces=%#v err=%v", restartedSurfaces, err)
	}
	changedSurface := retrySurface
	changedSurface.ContentHash = repairContentHash("0")
	if _, err := fixture.repositories.EnsureCanonicalSurfaces(t.Context(), []domain.CanonicalSurface{changedSurface}, nil); !errors.Is(err, ErrConflict) {
		t.Fatalf("changed surface=%v", err)
	}
	var invariant domain.InvariantID
	if err := fixture.repositories.database.sql.QueryRowContext(t.Context(), `SELECT id FROM repair_invariants WHERE project_id=? LIMIT 1`, fixture.projectID).Scan(&invariant); err != nil {
		t.Fatal(err)
	}
	var authority domain.AuthorityItemID
	if err := fixture.repositories.database.sql.QueryRowContext(t.Context(), `SELECT id FROM repair_authority_items WHERE project_id=? LIMIT 1`, fixture.projectID).Scan(&authority); err != nil {
		t.Fatal(err)
	}
	makeFinding := func(id domain.FindingID, source string, disposition domain.FindingDisposition, recurrence *domain.FindingID) CanonicalFinding {
		return CanonicalFinding{SourcePhaseReviewID: "phase-review-1", SourceReviewerFindingID: source, Finding: domain.Finding{ID: id, EpochID: fixture.epoch.ID, InvariantID: invariant, AuthorityIDs: []domain.AuthorityItemID{authority}, ObservedHash: repairContentHash("4"), ExpectedHash: repairContentHash("5"), CounterexampleHash: repairContentHash("6"), RegressionOracleHash: repairContentHash("7"), ProvenanceHash: repairContentHash("8"), RecurrenceOf: recurrence, ConfidenceMillionths: 900000, Disposition: disposition}, SurfaceIDs: []domain.CanonicalSurfaceID{surfaceID}}
	}
	first := makeFinding(repairDomainID(t, domain.ParseFindingID, "fnd_", 84121), "F-1", domain.FindingDispositionAcceptedLimitation, nil)
	recorded, err := fixture.repositories.RecordOrLoadCanonicalFindings(t.Context(), fixture.projectID, fixture.epoch.ID, []CanonicalFinding{first})
	if err != nil {
		t.Fatal(err)
	}
	durable := recorded[0].Finding.ID
	second := makeFinding(repairDomainID(t, domain.ParseFindingID, "fnd_", 84122), "F-2", domain.FindingDispositionOpen, &durable)
	if _, err := fixture.repositories.RecordOrLoadCanonicalFindings(t.Context(), fixture.projectID, fixture.epoch.ID, []CanonicalFinding{second}); err != nil {
		t.Fatal(err)
	}
	retry := first
	retry.Finding.ID = repairDomainID(t, domain.ParseFindingID, "fnd_", 84123)
	replayed, err := fixture.repositories.RecordOrLoadCanonicalFindings(t.Context(), fixture.projectID, fixture.epoch.ID, []CanonicalFinding{retry})
	if err != nil || replayed[0].Finding.ID != durable {
		t.Fatalf("replay=%#v err=%v", replayed, err)
	}
	changed := retry
	changed.Finding.ExpectedHash = repairContentHash("9")
	if _, err := fixture.repositories.RecordOrLoadCanonicalFindings(t.Context(), fixture.projectID, fixture.epoch.ID, []CanonicalFinding{changed}); !errors.Is(err, ErrConflict) {
		t.Fatalf("changed replay=%v", err)
	}
	fixture.repositories.database.sql.SetMaxOpenConns(1)
	authorityItems, err := fixture.repositories.ListAuthorityItems(t.Context(), fixture.projectID, domain.AuthorityKindMust)
	if err != nil || len(authorityItems) != 1 {
		t.Fatalf("one-connection authority list=%#v err=%v", authorityItems, err)
	}
	listed, err := fixture.repositories.ListCanonicalFindings(t.Context(), fixture.projectID, fixture.epoch.ID)
	if err != nil || len(listed) != 2 || listed[0].Finding.ID != durable || listed[1].Finding.RecurrenceOf == nil || *listed[1].Finding.RecurrenceOf != durable {
		t.Fatalf("listed=%#v err=%v", listed, err)
	}
	groupID := repairDomainID(t, domain.ParseRepairGroupID, "rpg_", 84124)
	groupInput := CompileRepairGroup{Group: domain.RepairGroup{ID: groupID, EpochID: fixture.epoch.ID, StableKeyHash: repairContentHash("a"), BaseCandidateHash: fixture.epoch.ExpectedFrontierHash, ScheduledReadHash: repairContentHash("b"), ScheduledWriteHash: repairContentHash("c"), ForbiddenWriteHash: repairContentHash("d"), PatchBudgetHash: repairContentHash("e"), ProvenanceHash: repairContentHash("f"), State: domain.RepairGroupPending}, FindingIDs: []domain.FindingID{listed[1].Finding.ID}, Surfaces: []RepairGroupSurface{{SurfaceID: surfaceID, Access: domain.SurfaceAccessWrite}}}
	compiled, err := fixture.repositories.CompileOrLoadRepairGroups(t.Context(), fixture.projectID, fixture.epoch.ID, []CompileRepairGroup{groupInput}, nil)
	if err != nil || len(compiled) != 1 {
		t.Fatalf("compile=%#v err=%v", compiled, err)
	}
	durableGroup := compiled[0].Group.ID
	retryGroup := groupInput
	retryGroup.Group.ID = repairDomainID(t, domain.ParseRepairGroupID, "rpg_", 84125)
	reloaded, err := fixture.repositories.CompileOrLoadRepairGroups(t.Context(), fixture.projectID, fixture.epoch.ID, []CompileRepairGroup{retryGroup}, nil)
	if err != nil || reloaded[0].Group.ID != durableGroup {
		t.Fatalf("reload groups=%#v err=%v", reloaded, err)
	}
	changedGroup := retryGroup
	changedGroup.Group.PatchBudgetHash = repairContentHash("0")
	if _, err := fixture.repositories.CompileOrLoadRepairGroups(t.Context(), fixture.projectID, fixture.epoch.ID, []CompileRepairGroup{changedGroup}, nil); !errors.Is(err, ErrConflict) {
		t.Fatalf("changed group=%v", err)
	}
	if err := fixture.repositories.TransitionRepairGroup(t.Context(), fixture.projectID, durableGroup, domain.RepairGroupPending, domain.RepairGroupReady, repairContentHash("1")); err != nil {
		t.Fatal(err)
	}
	attempt := domain.RepairGroupAttempt{ID: repairDomainID(t, domain.ParseRepairAttemptID, "rpa_", 84126), GroupID: durableGroup, Attempt: 1, IdempotencyKey: "group-attempt-1", BaseCandidateHash: fixture.epoch.ExpectedFrontierHash, ContextHash: repairContentHash("2"), AuthorityManifestHash: snapshot.AuthorityHash, ProvenanceHash: repairContentHash("3"), State: domain.RepairAttemptRunning}
	started, err := fixture.repositories.StartRepairGroupAttempt(t.Context(), fixture.projectID, attempt)
	if err != nil {
		t.Fatal(err)
	}
	attempt.ID = repairDomainID(t, domain.ParseRepairAttemptID, "rpa_", 84127)
	restarted, err := fixture.repositories.StartRepairGroupAttempt(t.Context(), fixture.projectID, attempt)
	if err != nil || restarted.ID != started.ID {
		t.Fatalf("restart attempt=%#v err=%v", restarted, err)
	}
	if err := fixture.repositories.RecordRepairAttemptResult(t.Context(), fixture.projectID, started.ID, repairContentHash("4")); !errors.Is(err, ErrConflict) {
		t.Fatalf("result without live lease=%v", err)
	}
	if _, err := fixture.repositories.LoadRepairMutationLeaseByAttempt(t.Context(), fixture.projectID, started.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing lease=%v", err)
	}
	now := fixture.repositories.now().UTC()
	lease := AcquireRepairMutationLease{Lease: domain.RepairMutationLease{ID: repairDomainID(t, domain.ParseRepairLeaseID, "rpl_", 84128), EpochID: fixture.epoch.ID, GroupID: durableGroup, AttemptID: started.ID, SurfaceManifestHash: repairContentHash("4"), ProvenanceHash: repairContentHash("5"), ExpiresAt: now.Add(time.Minute)}, Surfaces: []LeaseSurface{{SurfaceID: surfaceID, Access: domain.SurfaceAccessWrite}}}
	if err := fixture.repositories.AcquireRepairMutationLease(t.Context(), lease); err != nil {
		t.Fatal(err)
	}
	if err := fixture.repositories.AcquireRepairMutationLease(t.Context(), lease); err != nil {
		t.Fatal(err)
	}
	retryLease := lease
	retryLease.Lease.ID = repairDomainID(t, domain.ParseRepairLeaseID, "rpl_", 84129)
	loadedLease, err := fixture.repositories.AcquireOrLoadRepairMutationLease(t.Context(), retryLease)
	if err != nil || loadedLease.ID != lease.Lease.ID {
		t.Fatalf("restart lease=%#v err=%v", loadedLease, err)
	}
	loadedByAttempt, err := fixture.repositories.LoadRepairMutationLeaseByAttempt(t.Context(), fixture.projectID, started.ID)
	if err != nil || loadedByAttempt.Lease.ID != lease.Lease.ID || len(loadedByAttempt.Surfaces) != 1 {
		t.Fatalf("load lease=%#v err=%v", loadedByAttempt, err)
	}
	renewedExpiry := now.Add(90 * time.Second)
	if err := fixture.repositories.RenewRepairMutationLease(t.Context(), fixture.projectID, lease.Lease.ID, now.Add(30*time.Second), renewedExpiry, repairContentHash("6")); !errors.Is(err, ErrStaleRevision) {
		t.Fatalf("stale renewal=%v", err)
	}
	if err := fixture.repositories.RenewRepairMutationLease(t.Context(), fixture.projectID, lease.Lease.ID, lease.Lease.ExpiresAt, renewedExpiry, repairContentHash("6")); err != nil {
		t.Fatal(err)
	}
	if err := fixture.repositories.RenewRepairMutationLease(t.Context(), fixture.projectID, lease.Lease.ID, lease.Lease.ExpiresAt, renewedExpiry, repairContentHash("6")); err != nil {
		t.Fatalf("renew replay=%v", err)
	}
	activeRecovery, err := fixture.repositories.RecoverRepairEpoch(t.Context(), fixture.projectID, fixture.epoch.ID)
	if err != nil || activeRecovery.ExpiredLeases != 0 || activeRecovery.RetryableGroups != 0 {
		t.Fatalf("active recovery=%#v err=%v", activeRecovery, err)
	}
	otherGroup := repairDomainID(t, domain.ParseRepairGroupID, "rpg_", 84130)
	otherAttempt := repairDomainID(t, domain.ParseRepairAttemptID, "rpa_", 84131)
	mustGraphSQL(t, fixture.repositories.database, `INSERT INTO repair_groups(id,epoch_id,stable_key_sha256,base_candidate_sha256,scheduled_read_sha256,scheduled_write_sha256,forbidden_write_sha256,patch_budget_sha256,provenance_sha256,state,revision,created_at_unix_micros,updated_at_unix_micros) VALUES(?,?,?,?,?,?,?,?,?,'pending',1,1,1)`, otherGroup, fixture.epoch.ID, repairContentHash("6"), fixture.epoch.ExpectedFrontierHash, repairContentHash("7"), repairContentHash("8"), repairContentHash("9"), repairContentHash("a"), repairContentHash("b"))
	if err := fixture.repositories.TransitionRepairGroup(t.Context(), fixture.projectID, otherGroup, domain.RepairGroupPending, domain.RepairGroupReady, repairContentHash("c")); err != nil {
		t.Fatal(err)
	}
	startedOther, err := fixture.repositories.StartRepairGroupAttempt(t.Context(), fixture.projectID, domain.RepairGroupAttempt{ID: otherAttempt, GroupID: otherGroup, Attempt: 1, IdempotencyKey: "other-attempt", BaseCandidateHash: fixture.epoch.ExpectedFrontierHash, ContextHash: repairContentHash("c"), AuthorityManifestHash: snapshot.AuthorityHash, ProvenanceHash: repairContentHash("d"), State: domain.RepairAttemptRunning})
	if err != nil || startedOther.ID != otherAttempt {
		t.Fatalf("start other attempt=%#v err=%v", startedOther, err)
	}
	third := makeFinding(repairDomainID(t, domain.ParseFindingID, "fnd_", 84130), "F-3", domain.FindingDispositionOpen, nil)
	thirdFindings, err := fixture.repositories.RecordOrLoadCanonicalFindings(t.Context(), fixture.projectID, fixture.epoch.ID, []CanonicalFinding{third})
	if err != nil {
		t.Fatal(err)
	}
	thirdFindingID := thirdFindings[0].Finding.ID
	mustGraphSQL(t, fixture.repositories.database, `INSERT INTO repair_group_findings(group_id,epoch_id,finding_id,created_at_unix_micros) VALUES(?,?,?,1)`, otherGroup, fixture.epoch.ID, thirdFindingID)
	conflicting := AcquireRepairMutationLease{Lease: domain.RepairMutationLease{ID: repairDomainID(t, domain.ParseRepairLeaseID, "rpl_", 84132), EpochID: fixture.epoch.ID, GroupID: otherGroup, AttemptID: otherAttempt, SurfaceManifestHash: repairContentHash("e"), ProvenanceHash: repairContentHash("f"), ExpiresAt: now.Add(time.Minute)}, Surfaces: []LeaseSurface{{SurfaceID: surfaceID, Access: domain.SurfaceAccessWrite}}}
	if err := fixture.repositories.AcquireRepairMutationLease(t.Context(), conflicting); err == nil {
		t.Fatal("overlapping write lease accepted")
	}
	otherSurfaceInput := surface
	otherSurfaceInput.ID = repairDomainID(t, domain.ParseCanonicalSurfaceID, "srf_", 84132)
	otherSurfaceInput.CanonicalNameHash = repairContentHash("e")
	otherSurfaceInput.ContentHash = repairContentHash("f")
	otherSurfaceInput.ProvenanceHash = repairContentHash("0")
	otherSurfaces, err := fixture.repositories.EnsureCanonicalSurfaces(t.Context(), []domain.CanonicalSurface{otherSurfaceInput}, nil)
	if err != nil {
		t.Fatal(err)
	}
	otherLease := AcquireRepairMutationLease{Lease: domain.RepairMutationLease{ID: repairDomainID(t, domain.ParseRepairLeaseID, "rpl_", 84133), EpochID: fixture.epoch.ID, GroupID: otherGroup, AttemptID: otherAttempt, SurfaceManifestHash: repairContentHash("1"), ProvenanceHash: repairContentHash("2"), ExpiresAt: now.Add(2 * time.Minute)}, Surfaces: []LeaseSurface{{SurfaceID: otherSurfaces[0].ID, Access: domain.SurfaceAccessWrite}}}
	if err := fixture.repositories.AcquireRepairMutationLease(t.Context(), otherLease); err != nil {
		t.Fatal(err)
	}
	if err := fixture.repositories.RecordRepairAttemptResult(t.Context(), fixture.projectID, otherAttempt, repairContentHash("8")); err != nil {
		t.Fatal(err)
	}
	patchID := repairDomainID(t, domain.ParsePatchProposalID, "pat_", 84135)
	patchHash := repairContentHash("c")
	patchInput := CanonicalPatchProposal{ProjectID: fixture.projectID, GroupID: otherGroup, AttemptID: otherAttempt, Proposal: domain.PatchProposal{ID: patchID, EpochID: fixture.epoch.ID, BaseHash: fixture.epoch.ExpectedFrontierHash, FindingIDs: []domain.FindingID{thirdFindingID}, PredictedReadHash: repairContentHash("1"), PredictedWriteHash: repairContentHash("2"), PatchHash: patchHash, TestsHash: repairContentHash("7"), AssumptionsHash: repairContentHash("8"), ProvenanceHash: repairContentHash("9"), Outcome: domain.PatchOutcomeProposed}, ScheduledReadHash: repairContentHash("3"), ScheduledWriteHash: repairContentHash("4"), ObservedReadHash: repairContentHash("5"), ObservedWriteHash: repairContentHash("6"), ScopeAccepted: true, TopologyAccepted: true}
	storedPatch, err := fixture.repositories.RecordOrLoadCanonicalPatchProposal(t.Context(), patchInput)
	if err != nil {
		t.Fatal(err)
	}
	patchInput.Proposal.ID = repairDomainID(t, domain.ParsePatchProposalID, "pat_", 84136)
	replayedPatch, err := fixture.repositories.RecordOrLoadCanonicalPatchProposal(t.Context(), patchInput)
	if err != nil || replayedPatch.ID != storedPatch.ID {
		t.Fatalf("patch restart replay=%#v err=%v", replayedPatch, err)
	}
	patchID = storedPatch.ID
	changedPatch := patchInput
	changedPatch.Proposal.TestsHash = repairContentHash("0")
	if _, err := fixture.repositories.RecordOrLoadCanonicalPatchProposal(t.Context(), changedPatch); !errors.Is(err, ErrConflict) {
		t.Fatalf("changed patch replay=%v", err)
	}
	dependent := repairDomainID(t, domain.ParseRepairGroupID, "rpg_", 84133)
	mustGraphSQL(t, fixture.repositories.database, `INSERT INTO repair_groups(id,epoch_id,stable_key_sha256,base_candidate_sha256,scheduled_read_sha256,scheduled_write_sha256,forbidden_write_sha256,patch_budget_sha256,provenance_sha256,state,revision,created_at_unix_micros,updated_at_unix_micros) VALUES(?,?,?,?,?,?,?,?,?,'pending',1,1,1)`, dependent, fixture.epoch.ID, repairContentHash("0"), fixture.epoch.ExpectedFrontierHash, repairContentHash("1"), repairContentHash("2"), repairContentHash("3"), repairContentHash("4"), repairContentHash("5"))
	mustGraphSQL(t, fixture.repositories.database, `INSERT INTO repair_group_dependencies(predecessor_group_id,successor_group_id,strength,relation,evidence_sha256,created_at_unix_micros) VALUES(?,?,'soft','uncertain',?,1)`, durableGroup, dependent, repairContentHash("6"))
	if err := fixture.repositories.TransitionRepairGroup(t.Context(), fixture.projectID, dependent, domain.RepairGroupPending, domain.RepairGroupReady, repairContentHash("7")); !errors.Is(err, ErrConflict) {
		t.Fatalf("blocked dependency ready=%v", err)
	}
	changedLease := lease
	changedLease.Lease.ExpiresAt = now.Add(2 * time.Minute)
	if err := fixture.repositories.AcquireRepairMutationLease(t.Context(), changedLease); !errors.Is(err, ErrConflict) {
		t.Fatalf("changed lease=%v", err)
	}
	otherProject := testProjectID(t, 84190)
	otherRepository := testRepositoryID(t, 84191)
	mustCreateProjectRepository(t, fixture.repositories, otherProject, otherRepository)
	if err := fixture.repositories.ReleaseRepairMutationLease(t.Context(), otherProject, lease.Lease.ID); !errors.Is(err, ErrStaleRevision) {
		t.Fatalf("cross-project release=%v", err)
	}
	originalNow := fixture.repositories.now
	fixture.repositories.now = func() time.Time { return now.Add(3 * time.Minute) }
	recovered, err := fixture.repositories.RecoverRepairEpoch(t.Context(), fixture.projectID, fixture.epoch.ID)
	fixture.repositories.now = originalNow
	if err != nil || recovered.ExpiredLeases != 2 || recovered.RetryableGroups != 1 {
		t.Fatalf("recovery=%#v err=%v", recovered, err)
	}
	var attemptHistory, groupHistory int
	_ = fixture.repositories.database.sql.QueryRowContext(t.Context(), `SELECT count(*) FROM repair_attempt_state_history WHERE attempt_id=? AND to_state='retryable'`, started.ID).Scan(&attemptHistory)
	_ = fixture.repositories.database.sql.QueryRowContext(t.Context(), `SELECT count(*) FROM repair_group_state_history WHERE group_id=? AND to_state='retryable-failed'`, durableGroup).Scan(&groupHistory)
	if attemptHistory != 1 || groupHistory != 1 {
		t.Fatalf("recovery histories attempt=%d group=%d", attemptHistory, groupHistory)
	}
	if err := fixture.repositories.TransitionRepairGroup(t.Context(), fixture.projectID, otherGroup, domain.RepairGroupRunning, domain.RepairGroupPatched, repairContentHash("9")); err != nil {
		t.Fatal(err)
	}
	if err := fixture.repositories.TransitionRepairGroup(t.Context(), fixture.projectID, otherGroup, domain.RepairGroupPatched, domain.RepairGroupValidating, repairContentHash("a")); err != nil {
		t.Fatal(err)
	}
	patchRevision := repairDomainID(t, domain.ParseStagedRevisionID, "stg_", 84135)
	parentRevision := fixture.stagedID
	storedPatchRevision, err := fixture.repositories.RecordOrLoadCanonicalRepairRevision(t.Context(), fixture.projectID, domain.CanonicalRepairRevision{ID: patchRevision, EpochID: fixture.epoch.ID, RootHash: fixture.epoch.ExpectedFrontierHash, ParentHash: fixture.epoch.ExpectedFrontierHash, CandidateHash: patchHash, ProvenanceHash: repairContentHash("d"), ParentRevisionID: &parentRevision, Kind: domain.StagedRevisionPatch, OriginGroupID: &otherGroup, OriginAttemptID: &otherAttempt, PatchProposalID: &patchID})
	if err != nil {
		t.Fatal(err)
	}
	patchRevision = storedPatchRevision.ID
	complete := CompleteRepairGroupAttempt{ProjectID: fixture.projectID, GroupID: otherGroup, AttemptID: otherAttempt, PatchRevisionID: patchRevision, EvidenceHash: repairContentHash("3")}
	for level := range complete.GateResultIDs {
		complete.GateResultIDs[level] = fmt.Sprintf("group-gate-%d", level)
	}
	if err := fixture.repositories.CompleteRepairGroupAttempt(t.Context(), complete); err == nil {
		t.Fatal("group completed without L0-L4")
	}
	var preCompleteGroup, preCompleteAttempt string
	_ = fixture.repositories.database.sql.QueryRowContext(t.Context(), `SELECT g.state,a.state FROM repair_groups g JOIN repair_group_attempts a ON a.id=? WHERE g.id=?`, otherAttempt, otherGroup).Scan(&preCompleteGroup, &preCompleteAttempt)
	if preCompleteGroup != "validating" || preCompleteAttempt != "result-persisted" {
		t.Fatalf("failed completion mutated lifecycle group=%s attempt=%s", preCompleteGroup, preCompleteAttempt)
	}
	for level := uint8(0); level <= 4; level++ {
		result := repairContentHash(string("cdef0"[level]))
		group, attemptID := otherGroup, otherAttempt
		if err := fixture.repositories.RecordCanonicalGateResult(t.Context(), CanonicalGateResult{RepairGateResult: RepairGateResult{ID: fmt.Sprintf("group-gate-%d", level), ProjectID: fixture.projectID, EpochID: fixture.epoch.ID, CandidateHash: patchHash, Level: level, GateKeyHash: repairContentHash("1"), ResultHash: result, Passed: true}, GroupID: &group, AttemptID: &attemptID, Binding: domain.RepairGateBinding{CandidateHash: patchHash, AuthorityManifestHash: snapshot.AuthorityHash, OracleManifestHash: snapshot.OracleHash, EnvironmentHash: repairContentHash("2"), ResultHash: result}}); err != nil {
			t.Fatal(err)
		}
	}
	if err := fixture.repositories.StageCloseCanonicalFindings(t.Context(), fixture.projectID, fixture.epoch.ID, otherGroup, patchID, complete.GateResultIDs[4], []domain.FindingID{thirdFindingID}, repairContentHash("2")); err != nil {
		t.Fatal(err)
	}
	if err := fixture.repositories.StageCloseCanonicalFindings(t.Context(), fixture.projectID, fixture.epoch.ID, otherGroup, patchID, complete.GateResultIDs[4], []domain.FindingID{thirdFindingID}, repairContentHash("2")); err != nil {
		t.Fatalf("stage close replay=%v", err)
	}
	if err := fixture.repositories.CompleteRepairGroupAttempt(t.Context(), complete); err != nil {
		t.Fatal(err)
	}
	if err := fixture.repositories.CompleteRepairGroupAttempt(t.Context(), complete); err != nil {
		t.Fatalf("complete replay=%v", err)
	}
	postCompletePatch, err := fixture.repositories.RecordOrLoadCanonicalPatchProposal(t.Context(), patchInput)
	if err != nil || postCompletePatch.ID != storedPatch.ID {
		t.Fatalf("post-complete patch replay=%#v err=%v", postCompletePatch, err)
	}
	postCompleteChangedPatch := patchInput
	postCompleteChangedPatch.Proposal.PatchHash = repairContentHash("f")
	if _, err := fixture.repositories.RecordOrLoadCanonicalPatchProposal(t.Context(), postCompleteChangedPatch); !errors.Is(err, ErrConflict) {
		t.Fatalf("post-complete changed patch replay=%v", err)
	}
	changedComplete := complete
	changedComplete.EvidenceHash = repairContentHash("4")
	if err := fixture.repositories.CompleteRepairGroupAttempt(t.Context(), changedComplete); !errors.Is(err, ErrConflict) {
		t.Fatalf("changed complete replay=%v", err)
	}
	sequential := repairDomainID(t, domain.ParseRepairGroupID, "rpg_", 84134)
	mustGraphSQL(t, fixture.repositories.database, `INSERT INTO repair_groups(id,epoch_id,stable_key_sha256,base_candidate_sha256,scheduled_read_sha256,scheduled_write_sha256,forbidden_write_sha256,patch_budget_sha256,provenance_sha256,state,revision,created_at_unix_micros,updated_at_unix_micros) VALUES(?,?,?,?,?,?,?,?,?,'pending',1,1,1)`, sequential, fixture.epoch.ID, repairContentHash("4"), fixture.epoch.ExpectedFrontierHash, repairContentHash("5"), repairContentHash("6"), repairContentHash("7"), repairContentHash("8"), repairContentHash("9"))
	mustGraphSQL(t, fixture.repositories.database, `INSERT INTO repair_group_base_revisions(group_id,sequence,base_revision_id,candidate_sha256,provenance_sha256,created_at_unix_micros) VALUES(?,1,?,?,?,1)`, sequential, fixture.stagedID, fixture.epoch.ExpectedFrontierHash, repairContentHash("a"))
	mustGraphSQL(t, fixture.repositories.database, `INSERT INTO repair_group_dependencies(predecessor_group_id,successor_group_id,strength,relation,evidence_sha256,created_at_unix_micros) VALUES(?,?,'hard','directional',?,1)`, otherGroup, sequential, repairContentHash("b"))
	integrationRevision := repairDomainID(t, domain.ParseStagedRevisionID, "stg_", 84136)
	integrationPayload := `{}`
	integrationHash, _ := domain.ParseContentHash(planningBodySHA(integrationPayload))
	if err := fixture.repositories.RecordCanonicalRepairRevision(t.Context(), fixture.projectID, domain.CanonicalRepairRevision{ID: integrationRevision, EpochID: fixture.epoch.ID, RootHash: fixture.epoch.ExpectedFrontierHash, ParentHash: patchHash, CandidateHash: integrationHash, ProvenanceHash: repairContentHash("f"), ParentRevisionID: &patchRevision, Kind: domain.StagedRevisionIntegration}); err != nil {
		t.Fatal(err)
	}
	if err := fixture.repositories.RecordPlanningCandidatePayload(t.Context(), PlanningCandidatePayload{ProjectID: fixture.projectID, StagedRevisionID: integrationRevision, ContentHash: integrationHash, ProvenanceHash: repairContentHash("f"), GraphRedactedJSON: integrationPayload}); err != nil {
		t.Fatal(err)
	}
	if err := fixture.repositories.RecordRepairIntegration(t.Context(), fixture.projectID, domain.RepairIntegration{ID: repairDomainID(t, domain.ParseRepairIntegrationID, "rpi_", 84137), EpochID: fixture.epoch.ID, OutputRevisionID: integrationRevision, InputRevisionIDs: []domain.StagedRevisionID{patchRevision}, OrderingHash: repairContentHash("0"), ProvenanceHash: repairContentHash("1")}); err != nil {
		t.Fatal(err)
	}
	listedRevisions, err := fixture.repositories.ListCanonicalRepairRevisions(t.Context(), fixture.projectID, fixture.epoch.ID)
	if err != nil {
		t.Fatal(err)
	}
	var sawPatch, sawIntegration bool
	for _, revision := range listedRevisions {
		switch revision.ID {
		case patchRevision:
			sawPatch = revision.Kind == domain.StagedRevisionPatch && revision.ParentRevisionID != nil && *revision.ParentRevisionID == fixture.stagedID && revision.OriginGroupID != nil && *revision.OriginGroupID == otherGroup && revision.OriginAttemptID != nil && *revision.OriginAttemptID == otherAttempt && revision.PatchProposalID != nil && *revision.PatchProposalID == patchID
		case integrationRevision:
			sawIntegration = revision.Kind == domain.StagedRevisionIntegration && revision.ParentRevisionID != nil && *revision.ParentRevisionID == patchRevision && revision.CandidateHash == integrationHash
		}
	}
	if !sawPatch || !sawIntegration {
		t.Fatalf("restart revision lineage patch=%t integration=%t revisions=%#v", sawPatch, sawIntegration, listedRevisions)
	}
	// PIPE-174o. A SOFT predecessor must not block the rebase: the scheduler
	// records only hard predecessors' patches as integration inputs
	// (PIPE-149t), so a completed soft predecessor's patch is correctly
	// absent from the integration. The guard counting soft rows as unmet
	// evidence killed rung 6's fourth repair epoch with "predecessor
	// evidence: database write conflict" (2026-08-27). The rebase below must
	// succeed WITH this soft edge present.
	softPredecessor := repairDomainID(t, domain.ParseRepairGroupID, "rpg_", 84139)
	mustGraphSQL(t, fixture.repositories.database, `INSERT INTO repair_groups(id,epoch_id,stable_key_sha256,base_candidate_sha256,scheduled_read_sha256,scheduled_write_sha256,forbidden_write_sha256,patch_budget_sha256,provenance_sha256,state,revision,created_at_unix_micros,updated_at_unix_micros) VALUES(?,?,?,?,?,?,?,?,?,'complete',1,1,1)`, softPredecessor, fixture.epoch.ID, repairContentHash("c"), fixture.epoch.ExpectedFrontierHash, repairContentHash("5"), repairContentHash("6"), repairContentHash("7"), repairContentHash("8"), repairContentHash("9"))
	mustGraphSQL(t, fixture.repositories.database, `INSERT INTO repair_group_dependencies(predecessor_group_id,successor_group_id,strength,relation,evidence_sha256,created_at_unix_micros) VALUES(?,?,'soft','directional',?,1)`, softPredecessor, sequential, repairContentHash("d"))
	if err := fixture.repositories.RebasePendingRepairGroup(t.Context(), fixture.projectID, sequential, fixture.epoch.ExpectedFrontierHash, integrationRevision, repairContentHash("2")); err != nil {
		t.Fatal(err)
	}
	if err := fixture.repositories.RebasePendingRepairGroup(t.Context(), fixture.projectID, sequential, fixture.epoch.ExpectedFrontierHash, integrationRevision, repairContentHash("2")); err != nil {
		t.Fatalf("rebase replay=%v", err)
	}
	if err := fixture.repositories.TransitionRepairGroup(t.Context(), fixture.projectID, sequential, domain.RepairGroupPending, domain.RepairGroupReady, repairContentHash("3")); err != nil {
		t.Fatal(err)
	}
	staleAttempt := domain.RepairGroupAttempt{ID: repairDomainID(t, domain.ParseRepairAttemptID, "rpa_", 84138), GroupID: sequential, Attempt: 1, IdempotencyKey: "sequential-attempt", BaseCandidateHash: fixture.epoch.ExpectedFrontierHash, ContextHash: repairContentHash("4"), AuthorityManifestHash: snapshot.AuthorityHash, ProvenanceHash: repairContentHash("5"), State: domain.RepairAttemptRunning}
	if _, err := fixture.repositories.StartRepairGroupAttempt(t.Context(), fixture.projectID, staleAttempt); err == nil {
		t.Fatal("successor started on root instead of rebased predecessor")
	}
	staleAttempt.BaseCandidateHash = integrationHash
	if _, err := fixture.repositories.StartRepairGroupAttempt(t.Context(), fixture.projectID, staleAttempt); err != nil {
		t.Fatal(err)
	}
	failureLease := AcquireRepairMutationLease{Lease: domain.RepairMutationLease{ID: repairDomainID(t, domain.ParseRepairLeaseID, "rpl_", 84138), EpochID: fixture.epoch.ID, GroupID: sequential, AttemptID: staleAttempt.ID, SurfaceManifestHash: repairContentHash("6"), ProvenanceHash: repairContentHash("7"), ExpiresAt: fixture.repositories.now().UTC().Add(time.Minute)}, Surfaces: []LeaseSurface{{SurfaceID: otherSurfaces[0].ID, Access: domain.SurfaceAccessWrite}}}
	if err := fixture.repositories.AcquireRepairMutationLease(t.Context(), failureLease); err != nil {
		t.Fatal(err)
	}
	if err := fixture.repositories.FailRepairGroupAttempt(t.Context(), fixture.projectID, sequential, staleAttempt.ID, domain.RepairFailureProvider, repairContentHash("8")); err != nil {
		t.Fatal(err)
	}
	if err := fixture.repositories.FailRepairGroupAttempt(t.Context(), fixture.projectID, sequential, staleAttempt.ID, domain.RepairFailureProvider, repairContentHash("8")); err != nil {
		t.Fatalf("failure replay=%v", err)
	}
	if err := fixture.repositories.FailRepairGroupAttempt(t.Context(), fixture.projectID, sequential, staleAttempt.ID, domain.RepairFailureDecode, repairContentHash("8")); !errors.Is(err, ErrConflict) {
		t.Fatalf("changed failure replay=%v", err)
	}
	var failureAttemptState, failureGroupState string
	var failureLeaseReleased sql.NullInt64
	_ = fixture.repositories.database.sql.QueryRowContext(t.Context(), `SELECT a.state,g.state,l.released_at_unix_micros FROM repair_group_attempts a JOIN repair_groups g ON g.id=a.group_id JOIN repair_mutation_leases l ON l.attempt_id=a.id WHERE a.id=?`, staleAttempt.ID).Scan(&failureAttemptState, &failureGroupState, &failureLeaseReleased)
	if failureAttemptState != "retryable" || failureGroupState != "retryable-failed" || !failureLeaseReleased.Valid {
		t.Fatalf("failed attempt=%s group=%s lease-released=%t", failureAttemptState, failureGroupState, failureLeaseReleased.Valid)
	}
	listedGroups, err := fixture.repositories.ListRepairGroups(t.Context(), fixture.projectID, fixture.epoch.ID)
	if err != nil {
		t.Fatal(err)
	}
	foundEffective := false
	for _, listedGroup := range listedGroups {
		if listedGroup.Group.ID == sequential {
			foundEffective = listedGroup.Group.BaseCandidateHash == integrationHash && listedGroup.BaseRevisionID == integrationRevision
		}
	}
	if !foundEffective {
		t.Fatalf("effective group base missing: %#v", listedGroups)
	}
	for _, edge := range [][2]domain.RepairEpochState{{domain.RepairEpochStateOpen, domain.RepairEpochStatePatching}, {domain.RepairEpochStatePatching, domain.RepairEpochStateIntegrating}, {domain.RepairEpochStateIntegrating, domain.RepairEpochStateReviewing}} {
		if _, err := fixture.repositories.TransitionRepairEpoch(t.Context(), fixture.projectID, fixture.epoch.ID, edge[0], edge[1], repairContentHash("6")); err != nil {
			t.Fatal(err)
		}
	}
	mustGraphSQL(t, fixture.repositories.database, `INSERT INTO repair_epoch_reviews(id,epoch_id,candidate_sha256,response_sha256,dimensions_sha256,authority_manifest_sha256,good_manifest_sha256,reviewer_configuration_sha256,findings_sha256,status,sealed,provenance_sha256,created_at_unix_micros) VALUES('repair-review-2',?,?,?,?,?,?,?,?,'blocked',1,?,2)`, fixture.epoch.ID, integrationHash, repairContentHash("1"), repairContentHash("2"), snapshot.AuthorityHash, snapshot.GoodHash, repairContentHash("3"), repairContentHash("4"), repairContentHash("5"))
	mustGraphSQL(t, fixture.repositories.database, `INSERT INTO repair_epoch_reviews(id,epoch_id,candidate_sha256,response_sha256,dimensions_sha256,authority_manifest_sha256,good_manifest_sha256,reviewer_configuration_sha256,findings_sha256,status,sealed,provenance_sha256,created_at_unix_micros) VALUES('repair-review-fail',?,?,?,?,?,?,?,?,'blocked',1,?,2)`, fixture.epoch.ID, integrationHash, repairContentHash("0"), repairContentHash("2"), snapshot.AuthorityHash, snapshot.GoodHash, repairContentHash("3"), repairContentHash("4"), repairContentHash("5"))
	failedFinding := makeFinding(repairDomainID(t, domain.ParseFindingID, "fnd_", 84148), "F-fail", domain.FindingDispositionOpen, nil)
	failedFinding.SourcePhaseReviewID = "repair-review-fail"
	missingSurface := repairDomainID(t, domain.ParseCanonicalSurfaceID, "srf_", 84149)
	failedBatch := AppendRepairBatch{ID: "repair-batch-fail", ProjectID: fixture.projectID, EpochID: fixture.epoch.ID, SourceReviewID: failedFinding.SourcePhaseReviewID, StableKeyHash: repairContentHash("6"), ProvenanceHash: repairContentHash("7"), BaseRevisionID: integrationRevision, BaseCandidateHash: integrationHash, Findings: []CanonicalFinding{failedFinding}, Groups: []CompileRepairGroup{{Group: domain.RepairGroup{ID: repairDomainID(t, domain.ParseRepairGroupID, "rpg_", 84149), EpochID: fixture.epoch.ID, StableKeyHash: repairContentHash("8"), BaseCandidateHash: integrationHash, ScheduledReadHash: repairContentHash("9"), ScheduledWriteHash: repairContentHash("a"), ForbiddenWriteHash: repairContentHash("b"), PatchBudgetHash: repairContentHash("c"), ProvenanceHash: repairContentHash("d"), State: domain.RepairGroupPending}, FindingIDs: []domain.FindingID{failedFinding.Finding.ID}, Surfaces: []RepairGroupSurface{{SurfaceID: missingSurface, Access: domain.SurfaceAccessWrite}}}}}
	if _, err := fixture.repositories.AppendOrLoadRepairBatch(t.Context(), failedBatch); err == nil {
		t.Fatal("invalid batch surface accepted")
	}
	var strandedFinding, strandedBatch int
	_ = fixture.repositories.database.sql.QueryRowContext(t.Context(), `SELECT count(*) FROM repair_findings WHERE epoch_id=? AND source_phase_review_id='repair-review-fail'`, fixture.epoch.ID).Scan(&strandedFinding)
	_ = fixture.repositories.database.sql.QueryRowContext(t.Context(), `SELECT count(*) FROM repair_batches WHERE epoch_id=? AND source_review_id='repair-review-fail'`, fixture.epoch.ID).Scan(&strandedBatch)
	if strandedFinding != 0 || strandedBatch != 0 {
		t.Fatalf("failed batch leaked finding=%d batch=%d", strandedFinding, strandedBatch)
	}
	fourth := makeFinding(repairDomainID(t, domain.ParseFindingID, "fnd_", 84139), "F-4", domain.FindingDispositionOpen, nil)
	fourth.SourcePhaseReviewID = "repair-review-2"
	batchGroupID := repairDomainID(t, domain.ParseRepairGroupID, "rpg_", 84140)
	textHash := func(value string) domain.ContentHash {
		hash, _ := domain.ParseContentHash(planningBodySHA(value))
		return hash
	}
	batchContext := RepairBatchContext{Phase: "implementation", ReportRedacted: "blocked report two", ReportHash: textHash("blocked report two"), Findings: []RepairBatchFindingContext{{FindingID: fourth.Finding.ID, ArtifactSpanRedacted: "artifact span", ArtifactSpanHash: textHash("artifact span"), InvariantRedacted: "must preserve invariant", InvariantHash: textHash("must preserve invariant"), CounterexampleRedacted: "counterexample", CounterexampleHash: textHash("counterexample"), RegressionRedacted: "regression oracle", RegressionHash: textHash("regression oracle")}}}
	batchInput := AppendRepairBatch{ID: "repair-batch-2", ProjectID: fixture.projectID, EpochID: fixture.epoch.ID, SourceReviewID: fourth.SourcePhaseReviewID, StableKeyHash: repairContentHash("7"), ProvenanceHash: repairContentHash("8"), BaseRevisionID: integrationRevision, BaseCandidateHash: integrationHash, Findings: []CanonicalFinding{fourth}, Groups: []CompileRepairGroup{{Group: domain.RepairGroup{ID: batchGroupID, EpochID: fixture.epoch.ID, StableKeyHash: repairContentHash("9"), BaseCandidateHash: integrationHash, ScheduledReadHash: repairContentHash("a"), ScheduledWriteHash: repairContentHash("b"), ForbiddenWriteHash: repairContentHash("c"), PatchBudgetHash: repairContentHash("d"), ProvenanceHash: repairContentHash("e"), State: domain.RepairGroupPending}, FindingIDs: []domain.FindingID{fourth.Finding.ID}, Surfaces: []RepairGroupSurface{{SurfaceID: surfaceID, Access: domain.SurfaceAccessWrite}}}}, Context: &batchContext}
	batch, err := fixture.repositories.AppendOrLoadRepairBatch(t.Context(), batchInput)
	if err != nil || len(batch.Groups) != 1 || batch.Groups[0].BaseRevisionID != integrationRevision || batch.Groups[0].Group.BaseCandidateHash != integrationHash {
		t.Fatalf("append review batch=%#v err=%v", batch, err)
	}
	var reopened, priorState string
	_ = fixture.repositories.database.sql.QueryRowContext(t.Context(), `SELECT state FROM repair_epochs WHERE id=?`, fixture.epoch.ID).Scan(&reopened)
	_ = fixture.repositories.database.sql.QueryRowContext(t.Context(), `SELECT state FROM repair_groups WHERE id=?`, otherGroup).Scan(&priorState)
	if reopened != "patching" || priorState != "complete" {
		t.Fatalf("batch reopen epoch=%s prior-group=%s", reopened, priorState)
	}
	retryBatch := batchInput
	retryBatch.ID = "repair-batch-2-random-restart"
	retryBatch.Findings[0].Finding.ID = repairDomainID(t, domain.ParseFindingID, "fnd_", 84141)
	retryBatch.Groups[0].Group.ID = repairDomainID(t, domain.ParseRepairGroupID, "rpg_", 84142)
	retryBatch.Groups[0].FindingIDs = []domain.FindingID{retryBatch.Findings[0].Finding.ID}
	retryContext := *batchInput.Context
	retryContext.Findings = append([]RepairBatchFindingContext(nil), batchInput.Context.Findings...)
	retryContext.Findings[0].FindingID = retryBatch.Findings[0].Finding.ID
	retryBatch.Context = &retryContext
	replayedBatch, err := fixture.repositories.AppendOrLoadRepairBatch(t.Context(), retryBatch)
	if err != nil || replayedBatch.ID != batch.ID || replayedBatch.Groups[0].Group.ID != batch.Groups[0].Group.ID {
		t.Fatalf("batch restart replay=%#v err=%v", replayedBatch, err)
	}
	listedBatches, err := fixture.repositories.ListRepairBatches(t.Context(), fixture.projectID, fixture.epoch.ID)
	if err != nil || len(listedBatches) != 1 || listedBatches[0].ID != batch.ID || len(listedBatches[0].Findings) != 1 || len(listedBatches[0].Groups) != 1 {
		t.Fatalf("list restart batches=%#v err=%v", listedBatches, err)
	}
	loadedContext, err := fixture.repositories.LoadLatestOpenRepairBatchContext(t.Context(), fixture.projectID, fixture.epoch.ID)
	if err != nil || loadedContext.BatchID != batch.ID || loadedContext.BaseRevisionID != integrationRevision || loadedContext.BaseGraphRedactedJSON != integrationPayload || len(loadedContext.Findings) != 1 || loadedContext.Findings[0].SourceReviewerFindingID != "F-4" || len(loadedContext.SurfaceIDs[batch.Findings[0].Finding.ID]) != 1 {
		t.Fatalf("load latest batch context=%#v err=%v", loadedContext, err)
	}
	nextWork, err := fixture.repositories.LoadNextCanonicalRepairWork(t.Context(), fixture.projectID, fixture.epoch.ID)
	if err != nil || nextWork.Group.Group.ID != batch.Groups[0].Group.ID || nextWork.NextAttempt != 1 || nextWork.CurrentAttemptID != nil || len(nextWork.LiveTurnIDs) != 0 {
		t.Fatalf("load next repair work=%#v err=%v", nextWork, err)
	}
	resume, err := fixture.repositories.LoadCanonicalRepairResumeByGraph(t.Context(), fixture.projectID, fixture.epoch.GraphID)
	if err != nil || resume.AllGroupsComplete || resume.NextWork == nil || resume.NextWork.Group.Group.ID != batch.Groups[0].Group.ID || resume.LatestBatchContext.BatchID != batch.ID {
		t.Fatalf("graph repair resume=%#v err=%v", resume, err)
	}
	changedBatch := retryBatch
	changedContext := *retryBatch.Context
	changedContext.ReportRedacted = "changed blocked report"
	changedContext.ReportHash = textHash(changedContext.ReportRedacted)
	changedBatch.Context = &changedContext
	if _, err := fixture.repositories.AppendOrLoadRepairBatch(t.Context(), changedBatch); !errors.Is(err, ErrConflict) {
		t.Fatalf("changed batch context replay=%v", err)
	}
	changedBatch = retryBatch
	changedBatch.Groups[0].Group.PatchBudgetHash = repairContentHash("f")
	// Scheduling hashes are derivation-owned and re-derive against the live
	// frontier; an identity-matched replay adopts the STORED scheduling
	// (rung 100 r19b) rather than refusing.
	adopted, err := fixture.repositories.AppendOrLoadRepairBatch(t.Context(), changedBatch)
	if err != nil || adopted.Groups[0].Group.PatchBudgetHash != batch.Groups[0].Group.PatchBudgetHash {
		t.Fatalf("identity-matched replay must adopt stored scheduling: %#v err=%v", adopted.Groups[0].Group, err)
	}
	secondGroup := batch.Groups[0].Group.ID
	if err := fixture.repositories.TransitionRepairGroup(t.Context(), fixture.projectID, secondGroup, domain.RepairGroupPending, domain.RepairGroupReady, repairContentHash("1")); err != nil {
		t.Fatal(err)
	}
	secondAttemptID := repairDomainID(t, domain.ParseRepairAttemptID, "rpa_", 84143)
	secondAttempt, err := fixture.repositories.StartRepairGroupAttempt(t.Context(), fixture.projectID, domain.RepairGroupAttempt{ID: secondAttemptID, GroupID: secondGroup, Attempt: 1, IdempotencyKey: "batch-2-attempt", BaseCandidateHash: integrationHash, ContextHash: repairContentHash("2"), AuthorityManifestHash: snapshot.AuthorityHash, ProvenanceHash: repairContentHash("3"), State: domain.RepairAttemptRunning})
	if err != nil {
		t.Fatal(err)
	}
	groupsWithAttempt, err := fixture.repositories.ListRepairGroups(t.Context(), fixture.projectID, fixture.epoch.ID)
	if err != nil {
		t.Fatal(err)
	}
	foundCurrentAttempt := false
	for _, group := range groupsWithAttempt {
		if group.Group.ID == secondGroup {
			foundCurrentAttempt = group.Group.CurrentAttemptID != nil && *group.Group.CurrentAttemptID == secondAttempt.ID
		}
	}
	if !foundCurrentAttempt {
		t.Fatalf("list repair groups omitted current attempt %s: %#v", secondAttempt.ID, groupsWithAttempt)
	}
	secondLease := AcquireRepairMutationLease{Lease: domain.RepairMutationLease{ID: repairDomainID(t, domain.ParseRepairLeaseID, "rpl_", 84143), EpochID: fixture.epoch.ID, GroupID: secondGroup, AttemptID: secondAttempt.ID, SurfaceManifestHash: repairContentHash("2"), ProvenanceHash: repairContentHash("3"), ExpiresAt: fixture.repositories.now().UTC().Add(time.Minute)}, Surfaces: []LeaseSurface{{SurfaceID: surfaceID, Access: domain.SurfaceAccessWrite}}}
	if err := fixture.repositories.AcquireRepairMutationLease(t.Context(), secondLease); err != nil {
		t.Fatal(err)
	}
	if err := fixture.repositories.RecordRepairAttemptResult(t.Context(), fixture.projectID, secondAttempt.ID, repairContentHash("4")); err != nil {
		t.Fatal(err)
	}
	secondPatchID := repairDomainID(t, domain.ParsePatchProposalID, "pat_", 84144)
	secondPatchHash := repairContentHash("5")
	secondPatch, err := fixture.repositories.RecordOrLoadCanonicalPatchProposal(t.Context(), CanonicalPatchProposal{ProjectID: fixture.projectID, GroupID: secondGroup, AttemptID: secondAttempt.ID, Proposal: domain.PatchProposal{ID: secondPatchID, EpochID: fixture.epoch.ID, BaseHash: integrationHash, FindingIDs: []domain.FindingID{batch.Findings[0].Finding.ID}, PredictedReadHash: repairContentHash("6"), PredictedWriteHash: repairContentHash("7"), PatchHash: secondPatchHash, TestsHash: repairContentHash("8"), AssumptionsHash: repairContentHash("9"), ProvenanceHash: repairContentHash("a"), Outcome: domain.PatchOutcomeProposed}, ScheduledReadHash: repairContentHash("b"), ScheduledWriteHash: repairContentHash("c"), ObservedReadHash: repairContentHash("d"), ObservedWriteHash: repairContentHash("e"), ScopeAccepted: true, TopologyAccepted: true})
	if err != nil {
		t.Fatal(err)
	}
	proposalResume, err := fixture.repositories.LoadNextCanonicalRepairWork(t.Context(), fixture.projectID, fixture.epoch.ID)
	if err != nil || proposalResume.Group.Group.ID != secondGroup || proposalResume.CurrentAttemptID == nil || *proposalResume.CurrentAttemptID != secondAttempt.ID {
		t.Fatalf("crash-after-proposal resume=%#v err=%v", proposalResume, err)
	}
	secondPatchRevisionID := repairDomainID(t, domain.ParseStagedRevisionID, "stg_", 84145)
	secondPatchRevision, err := fixture.repositories.RecordOrLoadCanonicalRepairRevision(t.Context(), fixture.projectID, domain.CanonicalRepairRevision{ID: secondPatchRevisionID, EpochID: fixture.epoch.ID, RootHash: fixture.epoch.ExpectedFrontierHash, ParentHash: integrationHash, CandidateHash: secondPatchHash, ProvenanceHash: repairContentHash("f"), ParentRevisionID: &integrationRevision, Kind: domain.StagedRevisionPatch, OriginGroupID: &secondGroup, OriginAttemptID: &secondAttempt.ID, PatchProposalID: &secondPatch.ID})
	if err != nil {
		t.Fatal(err)
	}
	if err := fixture.repositories.TransitionRepairGroup(t.Context(), fixture.projectID, secondGroup, domain.RepairGroupRunning, domain.RepairGroupPatched, repairContentHash("1")); err != nil {
		t.Fatal(err)
	}
	if err := fixture.repositories.TransitionRepairGroup(t.Context(), fixture.projectID, secondGroup, domain.RepairGroupPatched, domain.RepairGroupValidating, repairContentHash("2")); err != nil {
		t.Fatal(err)
	}
	validationResume, err := fixture.repositories.LoadNextCanonicalRepairWork(t.Context(), fixture.projectID, fixture.epoch.ID)
	if err != nil || validationResume.Group.Group.ID != secondGroup || validationResume.Group.Group.State != domain.RepairGroupValidating || validationResume.CurrentAttemptID == nil || *validationResume.CurrentAttemptID != secondAttempt.ID {
		t.Fatalf("crash-during-validation resume=%#v err=%v", validationResume, err)
	}
	secondComplete := CompleteRepairGroupAttempt{ProjectID: fixture.projectID, GroupID: secondGroup, AttemptID: secondAttempt.ID, PatchRevisionID: secondPatchRevision.ID, EvidenceHash: repairContentHash("3")}
	for level := uint8(0); level <= 4; level++ {
		secondComplete.GateResultIDs[level] = fmt.Sprintf("batch-2-gate-%d", level)
		result := repairContentHash(string("45678"[level]))
		group, attemptID := secondGroup, secondAttempt.ID
		if err := fixture.repositories.RecordCanonicalGateResult(t.Context(), CanonicalGateResult{RepairGateResult: RepairGateResult{ID: secondComplete.GateResultIDs[level], ProjectID: fixture.projectID, EpochID: fixture.epoch.ID, CandidateHash: secondPatchHash, Level: level, GateKeyHash: repairContentHash("4"), ResultHash: result, Passed: true}, GroupID: &group, AttemptID: &attemptID, Binding: domain.RepairGateBinding{CandidateHash: secondPatchHash, AuthorityManifestHash: snapshot.AuthorityHash, OracleManifestHash: snapshot.OracleHash, EnvironmentHash: repairContentHash("5"), ResultHash: result}}); err != nil {
			t.Fatal(err)
		}
	}
	if err := fixture.repositories.StageCloseCanonicalFindings(t.Context(), fixture.projectID, fixture.epoch.ID, secondGroup, secondPatch.ID, secondComplete.GateResultIDs[4], []domain.FindingID{batch.Findings[0].Finding.ID}, repairContentHash("6")); err != nil {
		t.Fatal(err)
	}
	stagedCloseResume, err := fixture.repositories.LoadNextCanonicalRepairWork(t.Context(), fixture.projectID, fixture.epoch.ID)
	if err != nil || stagedCloseResume.Group.Group.ID != secondGroup || stagedCloseResume.Group.Group.State != domain.RepairGroupValidating || stagedCloseResume.CurrentAttemptID == nil || *stagedCloseResume.CurrentAttemptID != secondAttempt.ID {
		t.Fatalf("crash-after-staged-close resume=%#v err=%v", stagedCloseResume, err)
	}
	if err := fixture.repositories.CompleteRepairGroupAttempt(t.Context(), secondComplete); err != nil {
		t.Fatal(err)
	}
	postCompleteContext, err := fixture.repositories.LoadLatestRepairBatchContext(t.Context(), fixture.projectID, fixture.epoch.ID)
	if err != nil || postCompleteContext.BatchID != batch.ID {
		t.Fatalf("post-complete batch context=%#v err=%v", postCompleteContext, err)
	}
	if _, err := fixture.repositories.LoadNextCanonicalRepairWork(t.Context(), fixture.projectID, fixture.epoch.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("completed batch redispatched=%v", err)
	}
	secondIntegrationID := repairDomainID(t, domain.ParseStagedRevisionID, "stg_", 84146)
	secondIntegrationHash := repairContentHash("7")
	secondIntegration, err := fixture.repositories.RecordOrLoadCanonicalRepairRevision(t.Context(), fixture.projectID, domain.CanonicalRepairRevision{ID: secondIntegrationID, EpochID: fixture.epoch.ID, RootHash: fixture.epoch.ExpectedFrontierHash, ParentHash: secondPatchHash, CandidateHash: secondIntegrationHash, ProvenanceHash: repairContentHash("8"), ParentRevisionID: &secondPatchRevision.ID, Kind: domain.StagedRevisionIntegration})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fixture.repositories.RecordOrLoadRepairIntegration(t.Context(), fixture.projectID, domain.RepairIntegration{ID: repairDomainID(t, domain.ParseRepairIntegrationID, "rpi_", 84147), EpochID: fixture.epoch.ID, OutputRevisionID: secondIntegration.ID, InputRevisionIDs: []domain.StagedRevisionID{secondPatchRevision.ID}, OrderingHash: repairContentHash("9"), ProvenanceHash: repairContentHash("a")}); err != nil {
		t.Fatal(err)
	}
	if _, err := fixture.repositories.TransitionRepairEpoch(t.Context(), fixture.projectID, fixture.epoch.ID, domain.RepairEpochStatePatching, domain.RepairEpochStateIntegrating, repairContentHash("b")); err != nil {
		t.Fatal(err)
	}
	if _, err := fixture.repositories.TransitionRepairEpoch(t.Context(), fixture.projectID, fixture.epoch.ID, domain.RepairEpochStateIntegrating, domain.RepairEpochStateReviewing, repairContentHash("c")); err != nil {
		t.Fatal(err)
	}
	mustGraphSQL(t, fixture.repositories.database, `INSERT INTO repair_epoch_reviews(id,epoch_id,candidate_sha256,response_sha256,dimensions_sha256,authority_manifest_sha256,good_manifest_sha256,reviewer_configuration_sha256,findings_sha256,status,sealed,provenance_sha256,created_at_unix_micros) VALUES('repair-review-3',?,?,?,?,?,?,?,?,'blocked',1,?,3)`, fixture.epoch.ID, secondIntegrationHash, repairContentHash("d"), repairContentHash("e"), snapshot.AuthorityHash, snapshot.GoodHash, repairContentHash("f"), repairContentHash("0"), repairContentHash("1"))
	var secondState, epochReviewState string
	_ = fixture.repositories.database.sql.QueryRowContext(t.Context(), `SELECT state FROM repair_groups WHERE id=?`, secondGroup).Scan(&secondState)
	_ = fixture.repositories.database.sql.QueryRowContext(t.Context(), `SELECT state FROM repair_epochs WHERE id=?`, fixture.epoch.ID).Scan(&epochReviewState)
	if secondState != "complete" || epochReviewState != "reviewing" {
		t.Fatalf("second batch lifecycle group=%s epoch=%s", secondState, epochReviewState)
	}
}
