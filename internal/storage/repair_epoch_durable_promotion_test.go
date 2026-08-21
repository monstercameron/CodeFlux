package storage

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sync"
	"testing"

	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/planning"
)

func prepareStrictCanonicalPromotion(t *testing.T, base int) (repairEpochFixture, PromoteCanonicalRepairEpoch) {
	t.Helper()
	fixture, snapshot, _ := createCanonicalBlockedFixture(t, base)
	if _, err := fixture.repositories.OpenCanonicalRepairEpoch(t.Context(), OpenCanonicalRepairEpoch{OpenRepairEpoch: OpenRepairEpoch{Epoch: fixture.epoch, InitialStagedRevisionID: fixture.stagedID, ProvenanceHash: repairContentHash("1")}, Authority: snapshot}); err != nil {
		t.Fatal(err)
	}
	var priorJSON, reviewSource string
	_ = fixture.repositories.database.sql.QueryRowContext(t.Context(), `SELECT graph_redacted_json FROM planning_frontier_revisions WHERE graph_id=? AND revision=?`, fixture.epoch.GraphID, fixture.epoch.FrontierRevision).Scan(&priorJSON)
	_ = fixture.repositories.database.sql.QueryRowContext(t.Context(), `SELECT id FROM planning_phase_reviews WHERE graph_id=? AND frontier_revision=? AND status='blocked'`, fixture.epoch.GraphID, fixture.epoch.FrontierRevision).Scan(&reviewSource)
	var candidate planning.Graph
	if err := json.Unmarshal([]byte(priorJSON), &candidate); err != nil {
		t.Fatal(err)
	}
	candidate.Revision++
	oldNode := &candidate.Nodes[len(candidate.Nodes)-1]
	oldNode.State = planning.NodeInvalidated
	oldObligation := &candidate.Obligations[len(candidate.Obligations)-1]
	oldObligation.State = planning.ObligationSuperseded
	oldObligation.SupersededByID = "o-interface-corrected"
	corrected := *oldNode
	corrected.ID = "interface-corrected"
	corrected.State = planning.NodeAccepted
	corrected.Subject = "corrected stdout greeting"
	corrected.InputObligationIDs = []string{candidate.Obligations[0].ID, oldObligation.ID}
	corrected.ProducedObligationIDs = []string{"o-interface-corrected"}
	candidate.Nodes = append(candidate.Nodes, corrected)
	candidate.Obligations = append(candidate.Obligations, planning.Obligation{ID: "o-interface-corrected", Claim: planning.ClaimInterface, Statement: "corrected stdout interface", Authority: planning.AuthorityModel, SourceNodeID: corrected.ID, State: planning.ObligationActive})
	candidate.Edges = append(candidate.Edges, planning.Edge{From: oldNode.ID, To: corrected.ID, Kind: planning.EdgeRefines}, planning.Edge{From: candidate.Nodes[0].ID, To: corrected.ID, Kind: planning.EdgeGroundedIn})
	candidate.Dispositions = append(candidate.Dispositions, planning.Disposition{PhaseNodeID: corrected.ID, InputObligationID: oldObligation.ID, Kind: planning.DispositionSuperseded, OutputObligationIDs: []string{"o-interface-corrected"}, Evidence: "repair blocked interface"})
	candidate.Dispositions = append(candidate.Dispositions, planning.Disposition{PhaseNodeID: corrected.ID, InputObligationID: candidate.Obligations[0].ID, Kind: planning.DispositionPreserved, OutputObligationIDs: []string{candidate.Obligations[0].ID}, Evidence: "preserve exact user requirement"})
	if err := candidate.Validate(); err != nil {
		t.Fatalf("candidate validate: %v", err)
	}
	intermediate := candidate
	intermediateEncoded, err := json.Marshal(intermediate)
	if err != nil {
		t.Fatal(err)
	}
	intermediateHash, _ := domain.ParseContentHash(planningBodySHA(string(intermediateEncoded)))
	candidate.Revision++
	firstCorrection := &candidate.Nodes[len(candidate.Nodes)-1]
	firstCorrection.State = planning.NodeInvalidated
	firstCorrectionOutput := &candidate.Obligations[len(candidate.Obligations)-1]
	firstCorrectionOutput.State = planning.ObligationSuperseded
	firstCorrectionOutput.SupersededByID = "o-interface-final"
	finalCorrection := *firstCorrection
	finalCorrection.ID = "interface-final"
	finalCorrection.State = planning.NodeAccepted
	finalCorrection.Subject = "final corrected stdout greeting"
	finalCorrection.InputObligationIDs = []string{candidate.Obligations[0].ID, firstCorrectionOutput.ID}
	finalCorrection.ProducedObligationIDs = []string{"o-interface-final"}
	candidate.Nodes = append(candidate.Nodes, finalCorrection)
	candidate.Obligations = append(candidate.Obligations, planning.Obligation{ID: "o-interface-final", Claim: planning.ClaimInterface, Statement: "final corrected stdout interface", Authority: planning.AuthorityModel, SourceNodeID: finalCorrection.ID, State: planning.ObligationActive})
	candidate.Edges = append(candidate.Edges, planning.Edge{From: firstCorrection.ID, To: finalCorrection.ID, Kind: planning.EdgeRefines}, planning.Edge{From: candidate.Nodes[0].ID, To: finalCorrection.ID, Kind: planning.EdgeGroundedIn})
	candidate.Dispositions = append(candidate.Dispositions, planning.Disposition{PhaseNodeID: finalCorrection.ID, InputObligationID: firstCorrectionOutput.ID, Kind: planning.DispositionSuperseded, OutputObligationIDs: []string{"o-interface-final"}, Evidence: "second repair batch"})
	candidate.Dispositions = append(candidate.Dispositions, planning.Disposition{PhaseNodeID: finalCorrection.ID, InputObligationID: candidate.Obligations[0].ID, Kind: planning.DispositionPreserved, OutputObligationIDs: []string{candidate.Obligations[0].ID}, Evidence: "preserve exact user requirement again"})
	if err := candidate.Validate(); err != nil {
		t.Fatalf("final candidate validate: %v", err)
	}
	encoded, err := json.Marshal(candidate)
	if err != nil {
		t.Fatal(err)
	}
	candidateHash, _ := domain.ParseContentHash(planningBodySHA(string(encoded)))
	turn := planningDispatch()
	turn.ID = "strict-turn-" + testUUID(base)
	turn.GraphID = fixture.epoch.GraphID
	turn.DispatchKey = "strict-dispatch"
	turn.PredecessorRevision = fixture.epoch.FrontierRevision
	turn.RepairReviewID = reviewSource
	if err := fixture.repositories.RecordPlanningPhaseDispatch(t.Context(), turn); err != nil {
		t.Fatal(err)
	}
	reply, event := `{}`, `{"type":"turn.completed"}`
	if err := fixture.repositories.RecordPlanningPhaseResponse(t.Context(), RecordPlanningPhaseResponse{ID: turn.ID, ReplySHA256: planningBodySHA(reply), ReplyRedacted: reply, EventSHA256: planningBodySHA(event), EventRedacted: event, UsageRedactedJSON: `{}`, DecodeAccepted: true, SemanticAccepted: true}); err != nil {
		t.Fatal(err)
	}
	secondTurn := turn
	secondTurn.ID = "strict-turn-2-" + testUUID(base)
	secondTurn.DispatchKey = "strict-dispatch-2"
	if err := fixture.repositories.RecordPlanningPhaseDispatch(t.Context(), secondTurn); err != nil {
		t.Fatal(err)
	}
	if err := fixture.repositories.RecordPlanningPhaseResponse(t.Context(), RecordPlanningPhaseResponse{ID: secondTurn.ID, ReplySHA256: planningBodySHA(reply), ReplyRedacted: reply, EventSHA256: planningBodySHA(event), EventRedacted: event, UsageRedactedJSON: `{}`, DecodeAccepted: true, SemanticAccepted: true}); err != nil {
		t.Fatal(err)
	}
	finalID := repairDomainID(t, domain.ParseStagedRevisionID, "stg_", base+20)
	intermediateID := repairDomainID(t, domain.ParseStagedRevisionID, "stg_", base+19)
	rootParent := fixture.stagedID
	intermediateRevision, err := fixture.repositories.RecordOrLoadCanonicalRepairRevision(t.Context(), fixture.projectID, domain.CanonicalRepairRevision{ID: intermediateID, EpochID: fixture.epoch.ID, RootHash: fixture.epoch.ExpectedFrontierHash, ParentHash: fixture.epoch.ExpectedFrontierHash, CandidateHash: intermediateHash, ProvenanceHash: repairContentHash("1"), ParentRevisionID: &rootParent, Kind: domain.StagedRevisionIntegration})
	if err != nil {
		t.Fatal(err)
	}
	if err := fixture.repositories.RecordPlanningCandidatePayload(t.Context(), PlanningCandidatePayload{ProjectID: fixture.projectID, StagedRevisionID: intermediateRevision.ID, ContentHash: intermediateHash, ProvenanceHash: repairContentHash("1"), GraphRedactedJSON: string(intermediateEncoded)}); err != nil {
		t.Fatal(err)
	}
	parent := intermediateRevision.ID
	revisionInput := domain.CanonicalRepairRevision{ID: finalID, EpochID: fixture.epoch.ID, RootHash: fixture.epoch.ExpectedFrontierHash, ParentHash: intermediateHash, CandidateHash: candidateHash, ProvenanceHash: repairContentHash("2"), ParentRevisionID: &parent, Kind: domain.StagedRevisionIntegration, CanonicalFinal: true}
	storedRevision, err := fixture.repositories.RecordOrLoadCanonicalRepairRevision(t.Context(), fixture.projectID, revisionInput)
	if err != nil {
		t.Fatal(err)
	}
	revisionInput.ID = repairDomainID(t, domain.ParseStagedRevisionID, "stg_", base+24)
	replayedRevision, err := fixture.repositories.RecordOrLoadCanonicalRepairRevision(t.Context(), fixture.projectID, revisionInput)
	if err != nil || replayedRevision.ID != storedRevision.ID {
		t.Fatalf("revision restart replay=%#v err=%v", replayedRevision, err)
	}
	finalID = storedRevision.ID
	integration := domain.RepairIntegration{ID: repairDomainID(t, domain.ParseRepairIntegrationID, "rpi_", base+21), EpochID: fixture.epoch.ID, OutputRevisionID: finalID, InputRevisionIDs: []domain.StagedRevisionID{intermediateRevision.ID}, OrderingHash: repairContentHash("3"), ProvenanceHash: repairContentHash("4")}
	storedIntegration, err := fixture.repositories.RecordOrLoadRepairIntegration(t.Context(), fixture.projectID, integration)
	if err != nil {
		t.Fatal(err)
	}
	integration.ID = repairDomainID(t, domain.ParseRepairIntegrationID, "rpi_", base+25)
	replayedIntegration, err := fixture.repositories.RecordOrLoadRepairIntegration(t.Context(), fixture.projectID, integration)
	if err != nil || replayedIntegration.ID != storedIntegration.ID {
		t.Fatalf("integration restart replay=%#v err=%v", replayedIntegration, err)
	}
	changedIntegration := integration
	changedIntegration.OrderingHash = repairContentHash("f")
	if _, err := fixture.repositories.RecordOrLoadRepairIntegration(t.Context(), fixture.projectID, changedIntegration); err == nil {
		t.Fatal("changed integration replay accepted")
	}
	if err := fixture.repositories.RecordPlanningCandidatePayload(t.Context(), PlanningCandidatePayload{ProjectID: fixture.projectID, StagedRevisionID: finalID, ContentHash: candidateHash, ProvenanceHash: repairContentHash("5"), GraphRedactedJSON: string(encoded)}); err != nil {
		t.Fatal(err)
	}
	groupID := repairDomainID(t, domain.ParseRepairGroupID, "rpg_", base+22)
	mustGraphSQL(t, fixture.repositories.database, `INSERT INTO repair_groups(id,epoch_id,stable_key_sha256,base_candidate_sha256,scheduled_read_sha256,scheduled_write_sha256,forbidden_write_sha256,patch_budget_sha256,provenance_sha256,state,revision,created_at_unix_micros,updated_at_unix_micros) VALUES(?,?,?,?,?,?,?,?,?,'complete',1,1,1)`, groupID, fixture.epoch.ID, repairContentHash("1"), fixture.epoch.ExpectedFrontierHash, repairContentHash("2"), repairContentHash("3"), repairContentHash("4"), repairContentHash("5"), repairContentHash("6"))
	promotionAttemptID := repairDomainID(t, domain.ParseRepairAttemptID, "rpa_", base+22)
	mustGraphSQL(t, fixture.repositories.database, `INSERT INTO repair_group_attempts(id,group_id,attempt,idempotency_key,base_candidate_sha256,context_sha256,authority_manifest_sha256,provenance_sha256,state,result_sha256,created_at_unix_micros,updated_at_unix_micros) VALUES(?,?,1,?,?,?,?,?,'consumed',?,1,1)`, promotionAttemptID, groupID, "promotion-attempt", fixture.epoch.ExpectedFrontierHash, repairContentHash("2"), snapshot.AuthorityHash, repairContentHash("3"), repairContentHash("4"))
	if binding, err := fixture.repositories.BindOrLoadRepairPlanningTurn(t.Context(), RepairPlanningTurnBinding{TurnID: turn.ID, ProjectID: fixture.projectID, EpochID: fixture.epoch.ID, GroupID: groupID, AttemptID: promotionAttemptID, BaseStagedRevisionID: fixture.stagedID, ProvenanceHash: repairContentHash("5")}); err != nil || binding.OutputStagedRevisionID != nil {
		t.Fatalf("bind before provider output=%#v err=%v", binding, err)
	}
	if err := fixture.repositories.AttachOrLoadRepairPlanningTurnOutput(t.Context(), fixture.projectID, turn.ID, intermediateRevision.ID, repairContentHash("5")); err != nil {
		t.Fatal(err)
	}
	if err := fixture.repositories.AttachOrLoadRepairPlanningTurnOutput(t.Context(), fixture.projectID, turn.ID, intermediateRevision.ID, repairContentHash("5")); err != nil {
		t.Fatalf("attach exact replay: %v", err)
	}
	secondGroupID := repairDomainID(t, domain.ParseRepairGroupID, "rpg_", base+26)
	mustGraphSQL(t, fixture.repositories.database, `INSERT INTO repair_groups(id,epoch_id,stable_key_sha256,base_candidate_sha256,scheduled_read_sha256,scheduled_write_sha256,forbidden_write_sha256,patch_budget_sha256,provenance_sha256,state,revision,created_at_unix_micros,updated_at_unix_micros) VALUES(?,?,?,?,?,?,?,?,?,'complete',1,1,1)`, secondGroupID, fixture.epoch.ID, repairContentHash("7"), intermediateHash, repairContentHash("8"), repairContentHash("9"), repairContentHash("a"), repairContentHash("b"), repairContentHash("c"))
	secondPromotionAttemptID := repairDomainID(t, domain.ParseRepairAttemptID, "rpa_", base+26)
	mustGraphSQL(t, fixture.repositories.database, `INSERT INTO repair_group_attempts(id,group_id,attempt,idempotency_key,base_candidate_sha256,context_sha256,authority_manifest_sha256,provenance_sha256,state,result_sha256,created_at_unix_micros,updated_at_unix_micros) VALUES(?,?,1,?,?,?,?,?,'consumed',?,1,1)`, secondPromotionAttemptID, secondGroupID, "promotion-attempt-2", intermediateHash, repairContentHash("d"), snapshot.AuthorityHash, repairContentHash("e"), repairContentHash("f"))
	if _, err := fixture.repositories.BindOrLoadRepairPlanningTurn(t.Context(), RepairPlanningTurnBinding{TurnID: secondTurn.ID, ProjectID: fixture.projectID, EpochID: fixture.epoch.ID, GroupID: secondGroupID, AttemptID: secondPromotionAttemptID, BaseStagedRevisionID: intermediateRevision.ID, ProvenanceHash: repairContentHash("6")}); err != nil {
		t.Fatal(err)
	}
	if err := fixture.repositories.AttachOrLoadRepairPlanningTurnOutput(t.Context(), fixture.projectID, secondTurn.ID, finalID, repairContentHash("6")); err != nil {
		t.Fatal(err)
	}
	if err := fixture.repositories.AttachOrLoadRepairPlanningTurnOutput(t.Context(), fixture.projectID, secondTurn.ID, intermediateRevision.ID, repairContentHash("6")); err == nil {
		t.Fatal("changed repair planning turn output replay accepted")
	}
	environment := repairContentHash("7")
	gate := func(level uint8, id, review string) {
		result := repairContentHash(string("89abcdef"[level%8]))
		if err := fixture.repositories.RecordCanonicalGateResult(t.Context(), CanonicalGateResult{RepairGateResult: RepairGateResult{ID: id, ProjectID: fixture.projectID, EpochID: fixture.epoch.ID, CandidateHash: candidateHash, Level: level, GateKeyHash: repairContentHash("a"), ResultHash: result, Passed: true, ReviewID: review}, Binding: domain.RepairGateBinding{CandidateHash: candidateHash, AuthorityManifestHash: snapshot.AuthorityHash, OracleManifestHash: snapshot.OracleHash, EnvironmentHash: environment, ResultHash: result}}); err != nil {
			t.Fatal(err)
		}
	}
	gate(7, "strict-l7", "")
	gate(8, "strict-l8", "")
	if err := fixture.repositories.SealCanonicalCandidateBarrier(t.Context(), SealCanonicalCandidateBarrier{ID: "strict-barrier", ProjectID: fixture.projectID, EpochID: fixture.epoch.ID, FinalRevisionID: finalID, CandidateHash: candidateHash, AuthorityManifestHash: snapshot.AuthorityHash, OracleManifestHash: snapshot.OracleHash, EnvironmentHash: environment, Level7GateID: "strict-l7", Level8GateID: "strict-l8"}); err != nil {
		t.Fatal(err)
	}
	for _, edge := range [][2]domain.RepairEpochState{{domain.RepairEpochStateOpen, domain.RepairEpochStatePatching}, {domain.RepairEpochStatePatching, domain.RepairEpochStateIntegrating}, {domain.RepairEpochStateIntegrating, domain.RepairEpochStateReviewing}} {
		if _, err := fixture.repositories.TransitionRepairEpoch(t.Context(), fixture.projectID, fixture.epoch.ID, edge[0], edge[1], repairContentHash("b")); err != nil {
			t.Fatal(err)
		}
	}
	reviewConfig, findings, response := repairContentHash("c"), repairContentHash("d"), repairContentHash("e")
	var invariantID domain.InvariantID
	var authorityID domain.AuthorityItemID
	if err := fixture.repositories.database.sql.QueryRowContext(t.Context(), `SELECT id FROM repair_invariants WHERE project_id=? LIMIT 1`, fixture.projectID).Scan(&invariantID); err != nil {
		t.Fatal(err)
	}
	if err := fixture.repositories.database.sql.QueryRowContext(t.Context(), `SELECT id FROM repair_authority_items WHERE project_id=? LIMIT 1`, fixture.projectID).Scan(&authorityID); err != nil {
		t.Fatal(err)
	}
	batchSurfaceInput := domain.CanonicalSurface{ID: repairDomainID(t, domain.ParseCanonicalSurfaceID, "srf_", base+30), ProjectID: fixture.projectID, Kind: domain.CanonicalSurfaceState, Revision: fixture.epoch.FrontierRevision, CanonicalNameHash: repairContentHash("0"), ContentHash: repairContentHash("1"), ProvenanceHash: repairContentHash("2")}
	batchSurfaces, err := fixture.repositories.EnsureCanonicalSurfaces(t.Context(), []domain.CanonicalSurface{batchSurfaceInput}, nil)
	if err != nil {
		t.Fatal(err)
	}
	textHash := func(value string) domain.ContentHash {
		hash, _ := domain.ParseContentHash(planningBodySHA(value))
		return hash
	}
	appendClosedBatch := func(reviewID, batchID, reviewerFindingID string, ordinal int, baseRevision domain.StagedRevisionID, baseHash domain.ContentHash, stable domain.ContentHash) domain.RepairGroupID {
		findingID := repairDomainID(t, domain.ParseFindingID, "fnd_", base+ordinal)
		groupID := repairDomainID(t, domain.ParseRepairGroupID, "rpg_", base+ordinal)
		finding := CanonicalFinding{SourcePhaseReviewID: reviewID, SourceReviewerFindingID: reviewerFindingID, SurfaceIDs: []domain.CanonicalSurfaceID{batchSurfaces[0].ID}, Finding: domain.Finding{ID: findingID, EpochID: fixture.epoch.ID, InvariantID: invariantID, ObservedHash: repairContentHash("3"), ExpectedHash: repairContentHash("4"), CounterexampleHash: repairContentHash("5"), RegressionOracleHash: repairContentHash("6"), ProvenanceHash: repairContentHash("7"), AuthorityIDs: []domain.AuthorityItemID{authorityID}, ConfidenceMillionths: 900000, Disposition: domain.FindingDispositionOpen}}
		contextValue := RepairBatchContext{Phase: "implementation", ReportRedacted: "blocked batch " + reviewerFindingID, ReportHash: textHash("blocked batch " + reviewerFindingID), Findings: []RepairBatchFindingContext{{FindingID: findingID, ArtifactSpanRedacted: "artifact " + reviewerFindingID, ArtifactSpanHash: textHash("artifact " + reviewerFindingID), InvariantRedacted: "invariant " + reviewerFindingID, InvariantHash: textHash("invariant " + reviewerFindingID), CounterexampleRedacted: "counterexample " + reviewerFindingID, CounterexampleHash: textHash("counterexample " + reviewerFindingID), RegressionRedacted: "regression " + reviewerFindingID, RegressionHash: textHash("regression " + reviewerFindingID)}}}
		input := AppendRepairBatch{ID: batchID, ProjectID: fixture.projectID, EpochID: fixture.epoch.ID, SourceReviewID: reviewID, StableKeyHash: stable, ProvenanceHash: repairContentHash("8"), BaseRevisionID: baseRevision, BaseCandidateHash: baseHash, Findings: []CanonicalFinding{finding}, Groups: []CompileRepairGroup{{Group: domain.RepairGroup{ID: groupID, EpochID: fixture.epoch.ID, StableKeyHash: stable, BaseCandidateHash: baseHash, ScheduledReadHash: repairContentHash("9"), ScheduledWriteHash: repairContentHash("a"), ForbiddenWriteHash: repairContentHash("b"), PatchBudgetHash: repairContentHash("c"), ProvenanceHash: repairContentHash("d"), State: domain.RepairGroupPending}, FindingIDs: []domain.FindingID{findingID}, Surfaces: []RepairGroupSurface{{SurfaceID: batchSurfaces[0].ID, Access: domain.SurfaceAccessWrite}}}}, Context: &contextValue}
		stored, err := fixture.repositories.AppendOrLoadRepairBatch(t.Context(), input)
		if err != nil || len(stored.Groups) != 1 {
			t.Fatalf("append strict repair batch=%#v err=%v", stored, err)
		}
		retry := input
		retry.ID += "-restart"
		retry.Findings[0].Finding.ID = repairDomainID(t, domain.ParseFindingID, "fnd_", base+ordinal+100)
		retry.Groups[0].Group.ID = repairDomainID(t, domain.ParseRepairGroupID, "rpg_", base+ordinal+100)
		retry.Groups[0].FindingIDs = []domain.FindingID{retry.Findings[0].Finding.ID}
		retryContext := *input.Context
		retryContext.Findings = append([]RepairBatchFindingContext(nil), input.Context.Findings...)
		retryContext.Findings[0].FindingID = retry.Findings[0].Finding.ID
		retry.Context = &retryContext
		replayed, err := fixture.repositories.AppendOrLoadRepairBatch(t.Context(), retry)
		if err != nil || replayed.ID != stored.ID || replayed.Groups[0].Group.ID != stored.Groups[0].Group.ID {
			t.Fatalf("restart strict repair batch=%#v err=%v", replayed, err)
		}
		patchID := fmt.Sprintf("strict-batch-patch-%d", ordinal)
		patchHash := textHash("strict batch patch " + reviewerFindingID)
		mustGraphSQL(t, fixture.repositories.database, `INSERT INTO repair_patch_proposals(id,epoch_id,group_id,base_sha256,predicted_reads_sha256,predicted_writes_sha256,scheduled_reads_sha256,scheduled_writes_sha256,observed_reads_sha256,observed_writes_sha256,patch_sha256,tests_sha256,assumptions_sha256,provenance_sha256,outcome,created_at_unix_micros) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,'proposed',2)`, patchID, fixture.epoch.ID, stored.Groups[0].Group.ID, baseHash, repairContentHash("1"), repairContentHash("2"), repairContentHash("3"), repairContentHash("4"), repairContentHash("5"), repairContentHash("6"), patchHash, repairContentHash("7"), repairContentHash("8"), repairContentHash("9"))
		mustGraphSQL(t, fixture.repositories.database, `INSERT INTO repair_patch_findings(patch_proposal_id,finding_id) VALUES(?,?)`, patchID, stored.Findings[0].Finding.ID)
		var sequence int
		if err := fixture.repositories.database.sql.QueryRowContext(t.Context(), `SELECT max(sequence)+1 FROM repair_staged_revisions WHERE epoch_id=?`, fixture.epoch.ID).Scan(&sequence); err != nil {
			t.Fatal(err)
		}
		patchRevisionID := repairDomainID(t, domain.ParseStagedRevisionID, "stg_", base+ordinal+200)
		mustGraphSQL(t, fixture.repositories.database, `INSERT INTO repair_staged_revisions(id,epoch_id,sequence,parent_sha256,content_sha256,epoch_root_sha256,parent_revision_id,revision_kind,origin_group_id,canonical_final,patch_proposal_id,status,provenance_sha256,created_at_unix_micros) VALUES(?,?,?,?,?,?,?,'patch',?,0,?,'candidate',?,2)`, patchRevisionID, fixture.epoch.ID, sequence, baseHash, patchHash, fixture.epoch.ExpectedFrontierHash, baseRevision, stored.Groups[0].Group.ID, patchID, repairContentHash("a"))
		mustGraphSQL(t, fixture.repositories.database, `INSERT INTO repair_staged_revision_status_history(staged_revision_id,sequence,from_status,to_status,evidence_sha256,created_at_unix_micros) VALUES(?,1,NULL,'candidate',?,2)`, patchRevisionID, repairContentHash("a"))
		for level := uint8(0); level <= 4; level++ {
			gateID := fmt.Sprintf("strict-batch-%d-l%d", ordinal, level)
			mustGraphSQL(t, fixture.repositories.database, `INSERT INTO repair_gate_results(id,epoch_id,group_id,candidate_sha256,gate_level,gate_key_sha256,result_sha256,passed,authority_manifest_sha256,oracle_manifest_sha256,validation_environment_sha256,created_at_unix_micros) VALUES(?,?,?,?,?,?,?,1,?,?,?,2)`, gateID, fixture.epoch.ID, stored.Groups[0].Group.ID, patchHash, level, stable, repairContentHash("b"), snapshot.AuthorityHash, snapshot.OracleHash, environment)
		}
		mustGraphSQL(t, fixture.repositories.database, `INSERT INTO repair_finding_dispositions(finding_id,sequence,from_disposition,to_disposition,patch_proposal_id,gate_result_id,evidence_sha256,created_at_unix_micros) VALUES(?,2,'open','staged-closed',?,?,?,2)`, stored.Findings[0].Finding.ID, patchID, fmt.Sprintf("strict-batch-%d-l4", ordinal), repairContentHash("c"))
		for _, edge := range [][2]domain.RepairGroupState{{domain.RepairGroupPending, domain.RepairGroupReady}, {domain.RepairGroupReady, domain.RepairGroupRunning}, {domain.RepairGroupRunning, domain.RepairGroupPatched}, {domain.RepairGroupPatched, domain.RepairGroupValidating}, {domain.RepairGroupValidating, domain.RepairGroupComplete}} {
			if err := fixture.repositories.TransitionRepairGroup(t.Context(), fixture.projectID, stored.Groups[0].Group.ID, edge[0], edge[1], repairContentHash("e")); err != nil {
				t.Fatal(err)
			}
		}
		return stored.Groups[0].Group.ID
	}
	blockedPayloadJSON := `{"status":"blocked","report":"redacted"}`
	blockedPayloadHash, _ := domain.ParseContentHash(planningBodySHA(blockedPayloadJSON))
	blockedReview := CanonicalEpochReview{RepairEpochReview: RepairEpochReview{ID: "strict-blocked-review", ProjectID: fixture.projectID, EpochID: fixture.epoch.ID, CandidateHash: candidateHash, ResponseHash: repairContentHash("2"), DimensionsHash: repairContentHash("3"), ProvenanceHash: repairContentHash("4"), Cleared: false}, AuthorityManifestHash: snapshot.AuthorityHash, GoodManifestHash: snapshot.GoodHash, ReviewerConfigurationHash: reviewConfig, FindingsHash: repairContentHash("5")}
	blockedWithPayload := CanonicalEpochReviewWithPayload{Review: blockedReview, PayloadHash: blockedPayloadHash, PayloadRedactedJSON: blockedPayloadJSON}
	if err := fixture.repositories.RecordCanonicalEpochReviewWithPayload(t.Context(), blockedWithPayload); err != nil {
		t.Fatal(err)
	}
	if err := fixture.repositories.RecordCanonicalEpochReviewWithPayload(t.Context(), blockedWithPayload); err != nil {
		t.Fatalf("blocked review payload exact replay: %v", err)
	}
	pending, err := fixture.repositories.LoadPendingBlockedReviewContext(t.Context(), fixture.projectID, fixture.epoch.ID)
	if err != nil || pending.Review.ID != blockedReview.ID || pending.PayloadHash != blockedPayloadHash || pending.PayloadRedactedJSON != blockedPayloadJSON || pending.Review.Cleared {
		t.Fatalf("pending blocked review restart=%#v err=%v", pending, err)
	}
	changedBlocked := blockedWithPayload
	changedBlocked.PayloadRedactedJSON = `{"status":"blocked","report":"changed"}`
	changedBlocked.PayloadHash, _ = domain.ParseContentHash(planningBodySHA(changedBlocked.PayloadRedactedJSON))
	if err := fixture.repositories.RecordCanonicalEpochReviewWithPayload(t.Context(), changedBlocked); err == nil {
		t.Fatal("changed blocked review payload replay accepted")
	}
	appendClosedBatch(blockedReview.ID, "strict-batch-1", "B1", 31, fixture.stagedID, fixture.epoch.ExpectedFrontierHash, repairContentHash("0"))
	if _, err := fixture.repositories.LoadPendingBlockedReviewContext(t.Context(), fixture.projectID, fixture.epoch.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("consumed blocked review remained pending: %v", err)
	}
	for _, edge := range [][2]domain.RepairEpochState{{domain.RepairEpochStatePatching, domain.RepairEpochStateIntegrating}, {domain.RepairEpochStateIntegrating, domain.RepairEpochStateReviewing}} {
		if _, err := fixture.repositories.TransitionRepairEpoch(t.Context(), fixture.projectID, fixture.epoch.ID, edge[0], edge[1], repairContentHash("f")); err != nil {
			t.Fatal(err)
		}
	}
	secondBlocked := blockedWithPayload
	secondBlocked.Review.ID = "strict-blocked-review-2"
	secondBlocked.Review.ResponseHash = repairContentHash("8")
	secondBlocked.PayloadRedactedJSON = `{"status":"blocked","report":"second redacted"}`
	secondBlocked.PayloadHash, _ = domain.ParseContentHash(planningBodySHA(secondBlocked.PayloadRedactedJSON))
	if err := fixture.repositories.RecordCanonicalEpochReviewWithPayload(t.Context(), secondBlocked); err != nil {
		t.Fatal(err)
	}
	pending, err = fixture.repositories.LoadPendingBlockedReviewContext(t.Context(), fixture.projectID, fixture.epoch.ID)
	if err != nil || pending.Review.ID != secondBlocked.Review.ID || pending.PayloadRedactedJSON != secondBlocked.PayloadRedactedJSON {
		t.Fatalf("second blocked review restart=%#v err=%v", pending, err)
	}
	appendClosedBatch(secondBlocked.Review.ID, "strict-batch-2", "B2", 32, intermediateRevision.ID, intermediateHash, repairContentHash("2"))
	for _, edge := range [][2]domain.RepairEpochState{{domain.RepairEpochStatePatching, domain.RepairEpochStateIntegrating}, {domain.RepairEpochStateIntegrating, domain.RepairEpochStateReviewing}} {
		if _, err := fixture.repositories.TransitionRepairEpoch(t.Context(), fixture.projectID, fixture.epoch.ID, edge[0], edge[1], repairContentHash("f")); err != nil {
			t.Fatal(err)
		}
	}
	review := CanonicalEpochReview{RepairEpochReview: RepairEpochReview{ID: "strict-review", ProjectID: fixture.projectID, EpochID: fixture.epoch.ID, CandidateHash: candidateHash, ResponseHash: response, DimensionsHash: repairContentHash("f"), ProvenanceHash: repairContentHash("1"), Cleared: true}, AuthorityManifestHash: snapshot.AuthorityHash, GoodManifestHash: snapshot.GoodHash, ReviewerConfigurationHash: reviewConfig, FindingsHash: findings}
	reviewPayloadJSON := `{"status":"cleared","redacted":true}`
	reviewPayloadHash, _ := domain.ParseContentHash(planningBodySHA(reviewPayloadJSON))
	reviewWithPayload := CanonicalEpochReviewWithPayload{Review: review, PayloadHash: reviewPayloadHash, PayloadRedactedJSON: reviewPayloadJSON}
	if err := fixture.repositories.RecordCanonicalEpochReviewWithPayload(t.Context(), reviewWithPayload); err != nil {
		t.Fatal(err)
	}
	if err := fixture.repositories.RecordCanonicalEpochReviewWithPayload(t.Context(), reviewWithPayload); err != nil {
		t.Fatalf("clear review payload exact replay: %v", err)
	}
	loadedReview, err := fixture.repositories.LoadLatestCanonicalEpochReviewWithPayload(t.Context(), fixture.projectID, fixture.epoch.ID, candidateHash)
	if err != nil || !loadedReview.Review.Cleared || loadedReview.Review.ID != review.ID || loadedReview.PayloadRedactedJSON != reviewPayloadJSON {
		t.Fatalf("clear review restart load=%#v err=%v", loadedReview, err)
	}
	if err := fixture.repositories.RecordCanonicalGateResult(t.Context(), CanonicalGateResult{RepairGateResult: RepairGateResult{ID: "strict-l9", ProjectID: fixture.projectID, EpochID: fixture.epoch.ID, CandidateHash: candidateHash, Level: 9, GateKeyHash: repairContentHash("a"), ResultHash: response, Passed: true, ReviewID: review.ID}, Binding: domain.RepairGateBinding{CandidateHash: candidateHash, AuthorityManifestHash: snapshot.AuthorityHash, OracleManifestHash: snapshot.OracleHash, EnvironmentHash: environment, ResultHash: response}}); err != nil {
		t.Fatal(err)
	}
	if _, err := fixture.repositories.TransitionRepairEpoch(t.Context(), fixture.projectID, fixture.epoch.ID, domain.RepairEpochStateReviewing, domain.RepairEpochStatePromotable, repairContentHash("2")); err != nil {
		t.Fatal(err)
	}
	loadedReview, err = fixture.repositories.LoadLatestCanonicalEpochReviewWithPayload(t.Context(), fixture.projectID, fixture.epoch.ID, candidateHash)
	if err != nil || !loadedReview.Review.Cleared || loadedReview.Review.ID != review.ID {
		t.Fatalf("promotable clear review restart load=%#v err=%v", loadedReview, err)
	}
	promotion := domain.Promotion{ID: repairDomainID(t, domain.ParsePromotionID, "pro_", base+23), EpochID: fixture.epoch.ID, ExpectedFrontierHash: fixture.epoch.ExpectedFrontierHash, CandidateHash: candidateHash, ClearedReviewHash: response, ProvenanceHash: repairContentHash("3"), Status: domain.PromotionStatusPromoted}
	return fixture, PromoteCanonicalRepairEpoch{ProjectID: fixture.projectID, Promotion: promotion, FinalRevisionID: finalID, SealedReviewID: review.ID, AuthorityManifestHash: snapshot.AuthorityHash, EnvironmentHash: environment, ReviewerConfigurationHash: reviewConfig, FindingsHash: findings, RepairPlanningTurnIDs: []string{turn.ID, secondTurn.ID}}
}

func TestStrictCanonicalPromotionConcurrentOneCommitAndExactReplay(t *testing.T) {
	fixture, input := prepareStrictCanonicalPromotion(t, 84200)
	currentEpoch, err := fixture.repositories.LoadCurrentCanonicalRepairEpochByGraph(t.Context(), fixture.projectID, fixture.epoch.GraphID)
	if err != nil || currentEpoch.Epoch.ID != fixture.epoch.ID {
		t.Fatalf("current graph epoch=%#v err=%v", currentEpoch, err)
	}
	turnIDs, err := fixture.repositories.ListRepairPlanningTurnIDs(t.Context(), fixture.projectID, fixture.epoch.ID)
	if err != nil || len(turnIDs) != 2 || turnIDs[0] != input.RepairPlanningTurnIDs[0] || turnIDs[1] != input.RepairPlanningTurnIDs[1] {
		t.Fatalf("repair planning turns=%v err=%v", turnIDs, err)
	}
	bindings, err := fixture.repositories.ListRepairPlanningTurnBindings(t.Context(), fixture.projectID, fixture.epoch.ID)
	if err != nil || len(bindings) != 2 || bindings[0].OutputStagedRevisionID == nil || bindings[1].OutputStagedRevisionID == nil || *bindings[0].OutputStagedRevisionID == *bindings[1].OutputStagedRevisionID {
		t.Fatalf("two-stage attached turn lineage=%#v err=%v", bindings, err)
	}
	type retainedGroupState struct {
		state    string
		revision uint64
	}
	retained := map[domain.RepairGroupID]retainedGroupState{}
	for _, binding := range bindings {
		var value retainedGroupState
		if err := fixture.repositories.database.sql.QueryRowContext(t.Context(), `SELECT state,revision FROM repair_groups WHERE id=?`, binding.GroupID).Scan(&value.state, &value.revision); err != nil {
			t.Fatal(err)
		}
		retained[binding.GroupID] = value
	}
	batchRows, err := fixture.repositories.database.sql.QueryContext(t.Context(), `SELECT g.id,g.state,g.revision FROM repair_batch_groups bg JOIN repair_batches b ON b.id=bg.batch_id JOIN repair_groups g ON g.id=bg.group_id WHERE b.epoch_id=? ORDER BY b.created_at_unix_micros,b.id`, fixture.epoch.ID)
	if err != nil {
		t.Fatal(err)
	}
	batchGroupCount := 0
	for batchRows.Next() {
		var groupID domain.RepairGroupID
		var value retainedGroupState
		if err := batchRows.Scan(&groupID, &value.state, &value.revision); err != nil {
			batchRows.Close()
			t.Fatal(err)
		}
		retained[groupID] = value
		batchGroupCount++
	}
	batchRows.Close()
	var batchCount, nonRootBatchCount int
	if err := fixture.repositories.database.sql.QueryRowContext(t.Context(), `SELECT count(*),sum(CASE WHEN base_revision_id=? THEN 1 ELSE 0 END) FROM repair_batches WHERE epoch_id=?`, *bindings[0].OutputStagedRevisionID, fixture.epoch.ID).Scan(&batchCount, &nonRootBatchCount); err != nil || batchCount != 2 || nonRootBatchCount != 1 || batchGroupCount != 2 {
		t.Fatalf("same-epoch two-batch composition batches=%d nonroot=%d groups=%d err=%v", batchCount, nonRootBatchCount, batchGroupCount, err)
	}
	var prePromotionRevision uint64
	if err := fixture.repositories.database.sql.QueryRowContext(t.Context(), `SELECT current_revision FROM planning_graphs WHERE id=?`, fixture.epoch.GraphID).Scan(&prePromotionRevision); err != nil || prePromotionRevision != fixture.epoch.FrontierRevision {
		t.Fatalf("staged candidates became visible before promotion revision=%d err=%v", prePromotionRevision, err)
	}
	var wg sync.WaitGroup
	errs := make(chan error, 2)
	for range 2 {
		wg.Add(1)
		go func() { defer wg.Done(); errs <- fixture.repositories.PromoteCanonicalRepairEpoch(t.Context(), input) }()
	}
	wg.Wait()
	close(errs)
	success := 0
	var failures []error
	for err := range errs {
		if err == nil {
			success++
		} else {
			failures = append(failures, err)
		}
	}
	if success != 2 {
		t.Fatalf("promotion successful deliveries=%d failures=%v", success, failures)
	}
	var current uint64
	var promotions int
	_ = fixture.repositories.database.sql.QueryRowContext(t.Context(), `SELECT current_revision FROM planning_graphs WHERE id=?`, fixture.epoch.GraphID).Scan(&current)
	_ = fixture.repositories.database.sql.QueryRowContext(t.Context(), `SELECT count(*) FROM repair_promotions WHERE epoch_id=?`, fixture.epoch.ID).Scan(&promotions)
	if current != fixture.epoch.FrontierRevision+2 || promotions != 1 {
		t.Fatalf("frontier=%d promotions=%d", current, promotions)
	}
	var intermediateFrontiers int
	if err := fixture.repositories.database.sql.QueryRowContext(t.Context(), `SELECT count(*) FROM planning_frontier_revisions WHERE graph_id=? AND revision=?`, fixture.epoch.GraphID, fixture.epoch.FrontierRevision+1).Scan(&intermediateFrontiers); err != nil || intermediateFrontiers != 0 {
		t.Fatalf("intermediate staged candidate leaked to frontier rows=%d err=%v", intermediateFrontiers, err)
	}
	for groupID, before := range retained {
		var after retainedGroupState
		if err := fixture.repositories.database.sql.QueryRowContext(t.Context(), `SELECT state,revision FROM repair_groups WHERE id=?`, groupID).Scan(&after.state, &after.revision); err != nil || after != before {
			t.Fatalf("prior group mutated group=%s before=%#v after=%#v err=%v", groupID, before, after, err)
		}
	}
	if _, err := fixture.repositories.LoadCurrentCanonicalRepairEpochByGraph(t.Context(), fixture.projectID, fixture.epoch.GraphID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("promoted graph epoch still current=%v", err)
	}
	for _, turnID := range input.RepairPlanningTurnIDs {
		var accepted uint64
		if err := fixture.repositories.database.sql.QueryRowContext(t.Context(), `SELECT accepted_revision FROM planning_phase_turns WHERE id=?`, turnID).Scan(&accepted); err != nil || accepted != current {
			t.Fatalf("turn %s accepted revision=%d err=%v", turnID, accepted, err)
		}
	}
	if err := fixture.repositories.PromoteCanonicalRepairEpoch(t.Context(), input); err != nil {
		t.Fatalf("committed promotion replay=%v", err)
	}
	restartedPromotionInput := input
	restartedPromotionInput.Promotion.ID = repairDomainID(t, domain.ParsePromotionID, "pro_", 84299)
	loadedPromotion, err := fixture.repositories.PromoteOrLoadCanonicalRepairEpoch(t.Context(), restartedPromotionInput)
	if err != nil || loadedPromotion.ID != input.Promotion.ID {
		t.Fatalf("post-commit promotion convergence=%#v err=%v", loadedPromotion, err)
	}
	changedRestartedPromotion := restartedPromotionInput
	changedRestartedPromotion.Promotion.ProvenanceHash = repairContentHash("f")
	if _, err := fixture.repositories.PromoteOrLoadCanonicalRepairEpoch(t.Context(), changedRestartedPromotion); err == nil {
		t.Fatal("changed post-commit promotion convergence accepted")
	}
	var oracleHash, goodHash domain.ContentHash
	if err := fixture.repositories.database.sql.QueryRowContext(t.Context(), `SELECT b.oracle_manifest_sha256,e.good_manifest_sha256 FROM repair_candidate_barriers b JOIN repair_epochs e ON e.id=b.epoch_id WHERE b.epoch_id=?`, fixture.epoch.ID).Scan(&oracleHash, &goodHash); err != nil {
		t.Fatal(err)
	}
	barrierReplay := SealCanonicalCandidateBarrier{ID: "strict-barrier", ProjectID: fixture.projectID, EpochID: fixture.epoch.ID, FinalRevisionID: input.FinalRevisionID, CandidateHash: input.Promotion.CandidateHash, AuthorityManifestHash: input.AuthorityManifestHash, OracleManifestHash: oracleHash, EnvironmentHash: input.EnvironmentHash, Level7GateID: "strict-l7", Level8GateID: "strict-l8"}
	if err := fixture.repositories.SealCanonicalCandidateBarrier(t.Context(), barrierReplay); err != nil {
		t.Fatalf("post-promotion barrier replay=%v", err)
	}
	changedBarrier := barrierReplay
	changedBarrier.EnvironmentHash = repairContentHash("0")
	if err := fixture.repositories.SealCanonicalCandidateBarrier(t.Context(), changedBarrier); err == nil {
		t.Fatal("changed post-promotion barrier replay accepted")
	}
	reviewReplay := CanonicalEpochReview{RepairEpochReview: RepairEpochReview{ID: "strict-review", ProjectID: fixture.projectID, EpochID: fixture.epoch.ID, CandidateHash: input.Promotion.CandidateHash, ResponseHash: input.Promotion.ClearedReviewHash, DimensionsHash: repairContentHash("f"), ProvenanceHash: repairContentHash("1"), Cleared: true}, AuthorityManifestHash: input.AuthorityManifestHash, GoodManifestHash: goodHash, ReviewerConfigurationHash: input.ReviewerConfigurationHash, FindingsHash: input.FindingsHash}
	if err := fixture.repositories.RecordCanonicalEpochReview(t.Context(), reviewReplay); err != nil {
		t.Fatalf("post-promotion review replay=%v", err)
	}
	changedReview := reviewReplay
	changedReview.FindingsHash = repairContentHash("0")
	if err := fixture.repositories.RecordCanonicalEpochReview(t.Context(), changedReview); err == nil {
		t.Fatal("changed post-promotion review replay accepted")
	}
	changed := input
	changed.EnvironmentHash = repairContentHash("f")
	if err := fixture.repositories.PromoteCanonicalRepairEpoch(t.Context(), changed); err == nil {
		t.Fatal("changed committed promotion replay accepted")
	}
	changed = input
	changed.RepairPlanningTurnIDs = []string{"different-repair-turn"}
	if err := fixture.repositories.PromoteCanonicalRepairEpoch(t.Context(), changed); err == nil {
		t.Fatal("changed committed promotion turn set accepted")
	}
}

func TestListRepairPlanningTurnIDsExcludesRejectedAttemptWithoutOutput(t *testing.T) {
	fixture, input := prepareStrictCanonicalPromotion(t, 84350)
	sourceTurnID := input.RepairPlanningTurnIDs[0]
	rejectedTurnID := sourceTurnID + "-rejected"
	mustGraphSQL(t, fixture.repositories.database, `INSERT INTO planning_phase_turns(
		id,graph_id,predecessor_revision,phase,subject,state,dispatch_key,repair_review_id,
		model_identifier,producer_provider,producer_lineage,producer_rank,model_effort,route_basis_redacted,
		provider_prompt_sha256,provider_prompt_redacted,replay_prompt_sha256,replay_prompt_redacted,
		schema_sha256,schema_redacted_json,reply_sha256,reply_redacted,event_sha256,event_redacted,
		usage_redacted_json,decode_result,semantic_result,accepted_revision,rejection_redacted,
		created_at_unix_micros,updated_at_unix_micros,turn_source,derivation_rule_id,derivation_rule_version)
		SELECT ?,graph_id,predecessor_revision,phase,subject,'rejected',?,repair_review_id,
		model_identifier,producer_provider,producer_lineage,producer_rank,model_effort,route_basis_redacted,
		provider_prompt_sha256,provider_prompt_redacted,replay_prompt_sha256,replay_prompt_redacted,
		schema_sha256,schema_redacted_json,reply_sha256,reply_redacted,event_sha256,event_redacted,
		usage_redacted_json,'rejected','rejected',NULL,'fixture rejected attempt',
		created_at_unix_micros+1,updated_at_unix_micros+1,turn_source,derivation_rule_id,derivation_rule_version
		FROM planning_phase_turns WHERE id=?`, rejectedTurnID, "rejected-"+sourceTurnID, sourceTurnID)
	mustGraphSQL(t, fixture.repositories.database, `INSERT INTO repair_planning_turn_bindings(turn_id,epoch_id,group_id,attempt_id,base_staged_revision_id,provenance_sha256,created_at_unix_micros)
		SELECT ?,epoch_id,group_id,attempt_id,base_staged_revision_id,provenance_sha256,created_at_unix_micros+1
		FROM repair_planning_turn_bindings WHERE turn_id=?`, rejectedTurnID, sourceTurnID)

	bindings, err := fixture.repositories.ListRepairPlanningTurnBindings(t.Context(), fixture.projectID, fixture.epoch.ID)
	if err != nil || len(bindings) != 3 {
		t.Fatalf("audit bindings=%#v err=%v", bindings, err)
	}
	turnIDs, err := fixture.repositories.ListRepairPlanningTurnIDs(t.Context(), fixture.projectID, fixture.epoch.ID)
	if err != nil || !slices.Equal(turnIDs, input.RepairPlanningTurnIDs) {
		t.Fatalf("promotable turn IDs=%v want=%v err=%v", turnIDs, input.RepairPlanningTurnIDs, err)
	}
}

func TestStrictCanonicalPromotionStaleAuthorityAndFrontierDoNotMutate(t *testing.T) {
	t.Run("authority", func(t *testing.T) {
		fixture, input := prepareStrictCanonicalPromotion(t, 84300)
		current, err := fixture.repositories.GetCurrentAuthorityManifest(t.Context(), fixture.projectID)
		if err != nil {
			t.Fatal(err)
		}
		next := current.Manifest
		next.ID = repairDomainID(t, domain.ParseAuthorityManifestID, "ram_", 84350)
		next.ShapeHash = repairContentHash("9")
		ids := make([]domain.AuthorityItemID, len(current.Items))
		for i, item := range current.Items {
			ids[i] = item.AuthorityItemID
		}
		if _, err := fixture.repositories.RecordAuthorityManifest(t.Context(), RecordAuthorityManifest{Manifest: next, AuthorityItemIDs: ids, ExpectedHeadRevision: current.HeadRevision}); err != nil {
			t.Fatal(err)
		}
		if err := fixture.repositories.PromoteCanonicalRepairEpoch(t.Context(), input); err == nil {
			t.Fatal("stale authority promoted")
		}
		assertCanonicalPromotionUntouched(t, fixture, input.RepairPlanningTurnIDs[0], fixture.epoch.FrontierRevision)
	})
	t.Run("frontier", func(t *testing.T) {
		fixture, input := prepareStrictCanonicalPromotion(t, 84400)
		mustGraphSQL(t, fixture.repositories.database, `INSERT INTO planning_frontier_revisions(graph_id,revision,predecessor_revision,graph_sha256,graph_redacted_json,created_at_unix_micros) SELECT graph_id,revision+1,revision,graph_sha256,graph_redacted_json,2 FROM planning_frontier_revisions WHERE graph_id=? AND revision=?`, fixture.epoch.GraphID, fixture.epoch.FrontierRevision)
		mustGraphSQL(t, fixture.repositories.database, `UPDATE planning_graphs SET current_revision=current_revision+1,updated_at_unix_micros=2 WHERE id=?`, fixture.epoch.GraphID)
		if err := fixture.repositories.PromoteCanonicalRepairEpoch(t.Context(), input); err == nil {
			t.Fatal("stale frontier promoted")
		}
		assertCanonicalPromotionUntouched(t, fixture, input.RepairPlanningTurnIDs[0], fixture.epoch.FrontierRevision+1)
	})
}

func assertCanonicalPromotionUntouched(t *testing.T, fixture repairEpochFixture, turnID string, wantRevision uint64) {
	t.Helper()
	var current uint64
	var promotions int
	var state string
	_ = fixture.repositories.database.sql.QueryRowContext(t.Context(), `SELECT current_revision FROM planning_graphs WHERE id=?`, fixture.epoch.GraphID).Scan(&current)
	_ = fixture.repositories.database.sql.QueryRowContext(t.Context(), `SELECT count(*) FROM repair_promotions WHERE epoch_id=?`, fixture.epoch.ID).Scan(&promotions)
	_ = fixture.repositories.database.sql.QueryRowContext(t.Context(), `SELECT state FROM planning_phase_turns WHERE id=?`, turnID).Scan(&state)
	if current != wantRevision || promotions != 0 || state != "responded" {
		t.Fatalf("frontier=%d promotions=%d turn=%s", current, promotions, state)
	}
}
