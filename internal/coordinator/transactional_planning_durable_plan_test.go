package coordinator

import (
	"database/sql"
	"encoding/json"
	"path/filepath"
	"slices"
	"testing"

	agentloop "codeflux.dev/codeflux/internal/agent"
	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/planning"
	"codeflux.dev/codeflux/internal/repair"
	"codeflux.dev/codeflux/internal/storage"
	"codeflux.dev/codeflux/migrations"
	_ "modernc.org/sqlite"
)

func TestPlanningRepairMemorySnapshotIsOrderIndependentAndContentBound(t *testing.T) {
	a := agentloop.RepositoryContextItem{Path: "memory/a", ContentSHA256: textSHA("a"), ContentRedacted: "a"}
	b := agentloop.RepositoryContextItem{Path: "memory/b", ContentSHA256: textSHA("b"), ContentRedacted: "b"}
	first, err := planningRepairMemorySnapshotHash([]agentloop.RepositoryContextItem{a, b})
	if err != nil {
		t.Fatal(err)
	}
	second, err := planningRepairMemorySnapshotHash([]agentloop.RepositoryContextItem{b, a})
	if err != nil || first != second {
		t.Fatalf("memory snapshot is order-sensitive: %s %s err=%v", first, second, err)
	}
	b.ContentSHA256 = textSHA("changed")
	changed, err := planningRepairMemorySnapshotHash([]agentloop.RepositoryContextItem{a, b})
	if err != nil || changed == first {
		t.Fatalf("memory snapshot did not bind exposure content: %s err=%v", changed, err)
	}
}

func TestSerializePlanningRepairPlanPersistsAcyclicSingleWorkerLineage(t *testing.T) {
	plan := repair.RepairPlan{Groups: []repair.PatchGroup{
		{ID: "group-c", DependsOn: []string{"group-a"}, Weight: 1},
		{ID: "group-a", Weight: 3},
		{ID: "group-b", Weight: 2},
	}}
	serialized := serializePlanningRepairPlan(plan)
	byID := map[string]repair.PatchGroup{}
	for _, group := range serialized.Groups {
		byID[group.ID] = group
	}
	if len(byID["group-a"].DependsOn) != 0 {
		t.Fatalf("first group unexpectedly depends on %v", byID["group-a"].DependsOn)
	}
	if !slices.Equal(byID["group-b"].DependsOn, []string{"group-a"}) {
		t.Fatalf("second group lineage=%v", byID["group-b"].DependsOn)
	}
	if !slices.Equal(byID["group-c"].DependsOn, []string{"group-a", "group-b"}) {
		t.Fatalf("third group lineage=%v", byID["group-c"].DependsOn)
	}
	// The caller-owned plan remains immutable.
	if len(plan.Groups[1].DependsOn) != 0 || len(plan.Groups[2].DependsOn) != 0 {
		t.Fatalf("input plan was mutated: %#v", plan)
	}
}

func TestPlanningRepairIntegrationInputsChainNonRootBatchBase(t *testing.T) {
	root, err := domain.NewStagedRevisionID()
	if err != nil {
		t.Fatal(err)
	}
	base, err := domain.NewStagedRevisionID()
	if err != nil {
		t.Fatal(err)
	}
	patchA, _ := domain.NewStagedRevisionID()
	patchB, _ := domain.NewStagedRevisionID()
	patches := []domain.CanonicalRepairRevision{{ID: patchA}, {ID: patchB}}
	first := planningRepairIntegrationInputIDs(root, root, patches)
	if len(first) != 2 || first[0] != patchA || first[1] != patchB {
		t.Fatalf("root batch inputs=%v", first)
	}
	next := planningRepairIntegrationInputIDs(root, base, patches)
	if len(next) != 3 || next[0] != base || next[1] != patchA || next[2] != patchB {
		t.Fatalf("non-root batch omitted prior integration edge: %v", next)
	}
}

func TestCanonicalPlanningAuthorityBootstrapProvenanceUsesOnlyImmutableAuthorityIdentity(t *testing.T) {
	projectID, _ := domain.NewProjectID()
	otherProjectID, _ := domain.NewProjectID()
	source, _ := domain.ParseContentHash(textSHA("repository-revision"))
	statement, _ := domain.ParseContentHash(textSHA("requirement-statement"))
	first := canonicalPlanningAuthorityBootstrapProvenance(projectID, source, statement)
	second := canonicalPlanningAuthorityBootstrapProvenance(projectID, source, statement)
	if first.IsZero() || first != second {
		t.Fatalf("immutable authority identity did not converge: %s %s", first, second)
	}
	if other := canonicalPlanningAuthorityBootstrapProvenance(otherProjectID, source, statement); other == first {
		t.Fatal("bootstrap provenance did not bind project authority")
	}
	changedStatement, _ := domain.ParseContentHash(textSHA("changed-requirement-statement"))
	if canonicalPlanningAuthorityBootstrapProvenance(projectID, source, changedStatement) == first {
		t.Fatal("bootstrap provenance did not bind the requirement invariant")
	}
}

type canonicalPlanningManagerFixture struct {
	path                      string
	repositories              *storage.Repositories
	projectID                 domain.ProjectID
	taskID                    domain.TaskID
	runID                     domain.RunID
	graph                     planning.Graph
	reviewID, sourceFindingID string
}

func newCanonicalPlanningManagerFixture(t *testing.T) canonicalPlanningManagerFixture {
	t.Helper()
	path := filepath.Join(t.TempDir(), "canonical-planning-manager.sqlite3")
	raw, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	raw.SetMaxOpenConns(1)
	sources, err := migrations.Sources()
	if err != nil {
		t.Fatal(err)
	}
	for _, source := range sources {
		if _, err := raw.ExecContext(t.Context(), source.SQL); err != nil {
			t.Fatalf("apply %s: %v", source.Descriptor.Name, err)
		}
	}
	if _, err := raw.ExecContext(t.Context(), "PRAGMA foreign_keys=ON"); err != nil {
		t.Fatal(err)
	}
	projectID, _ := domain.NewProjectID()
	repositoryID, _ := domain.NewRepositoryID()
	threadID, _ := domain.NewThreadID()
	messageID, _ := domain.NewMessageID()
	taskID, _ := domain.NewTaskID()
	runID, _ := domain.NewRunID()
	requirement := "read one integer argument and print its square"
	statements := []struct {
		query string
		args  []any
	}{
		{`INSERT INTO projects(id,name,created_at_unix_micros,updated_at_unix_micros,revision) VALUES(?,'repair project',1,1,1)`, []any{projectID}},
		{`INSERT INTO repositories(id,project_id,canonical_path,git_identity,created_at_unix_micros,updated_at_unix_micros,revision) VALUES(?,?,'C:/repair-project','repair-revision',1,1,1)`, []any{repositoryID, projectID}},
		{`INSERT INTO threads(id,project_id,repository_id,title,created_at_unix_micros,updated_at_unix_micros,revision) VALUES(?,?,?,'repair thread',1,1,1)`, []any{threadID, projectID, repositoryID}},
		{`INSERT INTO messages(id,thread_id,sequence,role,body_redacted,idempotency_key,created_at_unix_micros) VALUES(?,?,1,'user',?,'request',1)`, []any{messageID, threadID, requirement}},
		{`INSERT INTO tasks(id,thread_id,repository_id,request_message_id,state,policy_preset,reasoning_effort,risk_level,required_assurance,idempotency_key,created_at_unix_micros,updated_at_unix_micros,revision) VALUES(?,?,?,?,'running','balanced','standard','routine','runtime-only','task',1,1,1)`, []any{taskID, threadID, repositoryID, messageID}},
		{`INSERT INTO runs(id,task_id,state,attempt,task_revision,idempotency_key,created_at_unix_micros,updated_at_unix_micros,revision) VALUES(?,?,'running',1,1,'run',1,1,1)`, []any{runID, taskID}},
	}
	for _, statement := range statements {
		if _, err := raw.ExecContext(t.Context(), statement.query, statement.args...); err != nil {
			t.Fatalf("seed canonical manager fixture: %v\n%s", err, statement.query)
		}
	}
	if err := raw.Close(); err != nil {
		t.Fatal(err)
	}
	database, err := storage.Open(t.Context(), storage.OpenOptions{Path: path, MaximumConnections: 1})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = database.Close(t.Context()) })
	repositories, err := storage.NewRepositories(database, nil)
	if err != nil {
		t.Fatal(err)
	}
	analysis, err := storage.AnalyzeTaskRequirement(requirement)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := repositories.RecordTaskRequirement(t.Context(), storage.RecordTaskRequirement{TaskID: taskID, MessageID: messageID, Analysis: analysis, IdempotencyKey: "requirement"}); err != nil {
		t.Fatal(err)
	}
	graphID := "canonical-planning-manager"
	if err := repositories.CreatePlanningGraph(t.Context(), storage.CreatePlanningGraph{TaskID: taskID, RunID: runID, GraphID: graphID, RepositoryRevision: "repair-revision", RequirementRevision: 1}); err != nil {
		t.Fatal(err)
	}
	graph, err := repositories.ApplyPlanningRequirementScreenings(t.Context(), graphID, 1, 1)
	if err != nil {
		t.Fatal(err)
	}
	reviewID, sourceFindingID := "review-canonical-manager", "finding-account-result"
	raw, err = sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	raw.SetMaxOpenConns(1)
	if _, err := raw.ExecContext(t.Context(), "PRAGMA foreign_keys=ON"); err != nil {
		t.Fatal(err)
	}
	reviewStatements := []struct {
		query string
		args  []any
	}{
		{`INSERT INTO planning_phase_turns(id,graph_id,predecessor_revision,phase,subject,state,dispatch_key,model_identifier,producer_provider,producer_lineage,producer_rank,model_effort,route_basis_redacted,provider_prompt_sha256,provider_prompt_redacted,replay_prompt_sha256,replay_prompt_redacted,schema_sha256,schema_redacted_json,reply_sha256,reply_redacted,event_sha256,event_redacted,usage_redacted_json,decode_result,semantic_result,accepted_revision,created_at_unix_micros,updated_at_unix_micros) VALUES('seed-turn',?,?,'interface','seed','accepted','seed','fixture','fixture','fixture',1,'standard','seed',?,'p',?,'p',?,'{}',?,'{}',?,'{}','{}','accepted','accepted',?,1,1)`, []any{graphID, graph.Revision - 1, textSHA("p"), textSHA("p"), textSHA("{}"), textSHA("{}"), textSHA("{}"), graph.Revision}},
		{`INSERT INTO planning_phase_reviews(id,graph_id,frontier_revision,phase_turn_id,reviewer_identifier,reviewer_provider,reviewer_lineage,reviewer_rank,status,report_sha256,report_redacted,created_at_unix_micros) VALUES(?,?,?,'seed-turn','hostile','fixture','independent',3,'blocked',?,'blocked',1)`, []any{reviewID, graphID, graph.Revision, textSHA("blocked")}},
		{`INSERT INTO planning_hostile_reviews(id,graph_id,frontier_revision,phase_turn_id,phase_review_id,finding_id,severity,artifact_span_redacted,invariant_redacted,counterexample_redacted,regression_redacted,disposition,blocks_successors,created_at_unix_micros) VALUES('finding-row',?,?,'seed-turn',?,?,'high','planning-frontier','result is exact','result is ambiguous','assert exact result','confirmed',1,1)`, []any{graphID, graph.Revision, reviewID, sourceFindingID}},
		{`INSERT INTO planning_phase_review_seals(review_id,finding_count,findings_sha256,created_at_unix_micros) VALUES(?,1,?,1)`, []any{reviewID, textSHA(sourceFindingID)}},
	}
	for _, statement := range reviewStatements {
		if _, err := raw.ExecContext(t.Context(), statement.query, statement.args...); err != nil {
			raw.Close()
			t.Fatalf("seed canonical manager review: %v\n%s", err, statement.query)
		}
	}
	if err := raw.Close(); err != nil {
		t.Fatal(err)
	}
	return canonicalPlanningManagerFixture{path: path, repositories: repositories, projectID: projectID, taskID: taskID, runID: runID, graph: graph, reviewID: reviewID, sourceFindingID: sourceFindingID}
}

func TestCanonicalPlanningRepairProjectionPersistsAndReplaysExactEpochPlan(t *testing.T) {
	fixture := newCanonicalPlanningManagerFixture(t)
	manager := newTransactionalPlanningRepairManager(fixture.repositories)
	request := planningRepairRequest{ProjectID: fixture.projectID, TaskID: fixture.taskID, RunID: fixture.runID, Blocked: storage.BlockedPlanningRepair{
		Graph: fixture.graph, ReviewID: fixture.reviewID, Phase: planning.PhaseInterface,
		Findings: []storage.RecordPlanningHostileReview{{FindingID: fixture.sourceFindingID, Severity: "high", ArtifactSpanRedacted: "planning-frontier", InvariantRedacted: "result is exact", CounterexampleRedacted: "result is ambiguous", RegressionRedacted: "assert exact result", Disposition: "confirmed", BlocksSuccessors: true}},
	}}
	first, err := manager.BuildProjection(t.Context(), request)
	if err != nil {
		t.Fatal(err)
	}
	second, err := manager.BuildProjection(t.Context(), request)
	if err != nil {
		t.Fatal(err)
	}
	var firstProjection, secondProjection struct {
		EpochID     string                          `json:"epoch_id"`
		Groups      []planningRepairGroupProjection `json:"groups"`
		ActiveGroup *planningRepairGroupProjection  `json:"active_group"`
	}
	if err := json.Unmarshal(first, &firstProjection); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(second, &secondProjection); err != nil {
		t.Fatal(err)
	}
	if firstProjection.EpochID == "" || firstProjection.EpochID != secondProjection.EpochID || len(firstProjection.Groups) != 1 || len(secondProjection.Groups) != 1 || firstProjection.Groups[0].ID != secondProjection.Groups[0].ID || firstProjection.Groups[0].FindingIDs[0] != secondProjection.Groups[0].FindingIDs[0] || firstProjection.ActiveGroup == nil || secondProjection.ActiveGroup == nil {
		t.Fatalf("durable projection did not converge\nfirst=%s\nsecond=%s", first, second)
	}
	bound, err := manager.(transactionalPlanningRepairManager).BindDispatch(t.Context(), fixture.projectID, string(first), 1)
	if err != nil {
		t.Fatal(err)
	}
	replayedProjection, err := manager.BuildProjection(t.Context(), request)
	if err != nil {
		t.Fatal(err)
	}
	replayed, err := manager.(transactionalPlanningRepairManager).BindDispatch(t.Context(), fixture.projectID, string(replayedProjection), 1)
	if err != nil {
		t.Fatal(err)
	}
	if bound.AttemptID != replayed.AttemptID || bound.LeaseID != replayed.LeaseID || bound.ContextHash != replayed.ContextHash || bound.ProjectionWithContract == "" {
		t.Fatalf("dispatch binding did not converge: first=%#v replay=%#v", bound, replayed)
	}
	raw, err := sql.Open("sqlite", fixture.path)
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	for table, want := range map[string]int{"repair_epochs": 1, "repair_invariants": 1, "repair_authority_items": 1, "repair_authority_manifests": 1, "repair_canonical_surfaces": 1, "repair_findings": 1, "repair_groups": 1, "repair_planning_candidate_payloads": 1} {
		var count int
		if err := raw.QueryRowContext(t.Context(), "SELECT count(*) FROM "+table).Scan(&count); err != nil || count != want {
			t.Fatalf("%s rows=%d want=%d err=%v", table, count, want, err)
		}
	}
	var running, attempts, leases int
	if err := raw.QueryRowContext(t.Context(), `SELECT count(*) FROM repair_groups WHERE state='running'`).Scan(&running); err != nil || running != 1 {
		t.Fatalf("running groups=%d err=%v", running, err)
	}
	if err := raw.QueryRowContext(t.Context(), `SELECT count(*) FROM repair_group_attempts`).Scan(&attempts); err != nil || attempts != 1 {
		t.Fatalf("attempt rows=%d err=%v", attempts, err)
	}
	if err := raw.QueryRowContext(t.Context(), `SELECT count(*) FROM repair_mutation_leases WHERE released_at_unix_micros IS NULL`).Scan(&leases); err != nil || leases != 1 {
		t.Fatalf("live leases=%d err=%v", leases, err)
	}
}

func TestCanonicalPlanningRepairDispatchIdentityIsGroupScoped(t *testing.T) {
	first, err := domain.NewRepairGroupID()
	if err != nil {
		t.Fatal(err)
	}
	second, err := domain.NewRepairGroupID()
	if err != nil {
		t.Fatal(err)
	}
	firstBinding := &planningRepairDispatchBinding{GroupID: first}
	secondBinding := &planningRepairDispatchBinding{GroupID: second}
	firstKey := canonicalPlanningRepairDispatchSuffix("sealed-review", 1, firstBinding)
	if replay := canonicalPlanningRepairDispatchSuffix("sealed-review", 1, firstBinding); replay != firstKey {
		t.Fatalf("exact group dispatch replay changed: first=%q replay=%q", firstKey, replay)
	}
	if secondKey := canonicalPlanningRepairDispatchSuffix("sealed-review", 1, secondBinding); secondKey == firstKey {
		t.Fatalf("distinct groups shared dispatch identity: %q", firstKey)
	}
	if retryKey := canonicalPlanningRepairDispatchSuffix("sealed-review", 2, firstBinding); retryKey == firstKey {
		t.Fatalf("distinct attempts shared dispatch identity: %q", firstKey)
	}
	if legacy := canonicalPlanningRepairDispatchSuffix("sealed-review", 1, nil); legacy != "-repair-sealed-review-a1" {
		t.Fatalf("legacy noncanonical identity changed: %q", legacy)
	}
}

func TestCanonicalPlanningRepairRejectedAttemptReplaysFromDurableBatch(t *testing.T) {
	fixture := newCanonicalPlanningManagerFixture(t)
	manager := newTransactionalPlanningRepairManager(fixture.repositories).(transactionalPlanningRepairManager)
	request := planningRepairRequest{ProjectID: fixture.projectID, TaskID: fixture.taskID, RunID: fixture.runID, Blocked: storage.BlockedPlanningRepair{
		Graph: fixture.graph, ReviewID: fixture.reviewID, Phase: planning.PhaseInterface,
		Findings: []storage.RecordPlanningHostileReview{{FindingID: fixture.sourceFindingID, Severity: "high", ArtifactSpanRedacted: "planning-frontier", InvariantRedacted: "result is exact", CounterexampleRedacted: "result is ambiguous", RegressionRedacted: "assert exact result", Disposition: "confirmed", BlocksSuccessors: true}},
	}}
	projection, err := manager.BuildProjection(t.Context(), request)
	if err != nil {
		t.Fatal(err)
	}
	binding, err := manager.BindDispatch(t.Context(), fixture.projectID, string(projection), 1)
	if err != nil {
		t.Fatal(err)
	}
	if err := fixture.repositories.FailRepairGroupAttempt(t.Context(), fixture.projectID, binding.GroupID, binding.AttemptID, domain.RepairFailurePatchInvalid, planningHash("fixture-rejected-repair")); err != nil {
		t.Fatal(err)
	}
	work, err := fixture.repositories.LoadNextCanonicalRepairWork(t.Context(), fixture.projectID, binding.EpochID)
	if err != nil {
		t.Fatal(err)
	}
	execution := AgentExecution{repositories: fixture.repositories}
	replayedBlocked, err := execution.blockedRepairFromCanonicalBatch(t.Context(), fixture.projectID, binding.EpochID, work.Context)
	if err != nil {
		t.Fatal(err)
	}
	if replayedBlocked.Findings[0].Severity != "blocker" {
		t.Fatalf("durable batch did not conservatively reconstruct severity: %#v", replayedBlocked.Findings[0])
	}
	replayedProjection, err := manager.BuildProjection(t.Context(), planningRepairRequest{ProjectID: fixture.projectID, TaskID: fixture.taskID, RunID: fixture.runID, Blocked: replayedBlocked})
	if err != nil {
		t.Fatalf("rejected repair did not converge through durable batch replay: %v", err)
	}
	replayedBinding, err := manager.BindDispatch(t.Context(), fixture.projectID, string(replayedProjection), work.NextAttempt)
	if err != nil {
		t.Fatal(err)
	}
	if replayedBinding.AttemptID == binding.AttemptID || work.NextAttempt != 2 {
		t.Fatalf("retry did not advance exactly once: first=%s replay=%s next=%d", binding.AttemptID, replayedBinding.AttemptID, work.NextAttempt)
	}
}

func TestCanonicalPlanningRepairPatchStagesAndCompletesWithoutMovingFrontier(t *testing.T) {
	fixture := newCanonicalPlanningManagerFixture(t)
	manager := newTransactionalPlanningRepairManager(fixture.repositories).(transactionalPlanningRepairManager)
	request := planningRepairRequest{ProjectID: fixture.projectID, TaskID: fixture.taskID, RunID: fixture.runID, Blocked: storage.BlockedPlanningRepair{
		Graph: fixture.graph, ReviewID: fixture.reviewID, Phase: planning.PhaseInterface,
		Findings: []storage.RecordPlanningHostileReview{{FindingID: fixture.sourceFindingID, Severity: "high", ArtifactSpanRedacted: "planning-frontier", InvariantRedacted: "result is exact", CounterexampleRedacted: "result is ambiguous", RegressionRedacted: "assert exact result", Disposition: "confirmed", BlocksSuccessors: true}},
	}}
	projection, err := manager.BuildProjection(t.Context(), request)
	if err != nil {
		t.Fatal(err)
	}
	binding, err := manager.BindDispatch(t.Context(), fixture.projectID, string(projection), 1)
	if err != nil {
		t.Fatal(err)
	}
	if err := fixture.repositories.RecordPlanningPhaseDispatch(t.Context(), storage.RecordPlanningPhaseDispatch{ID: "fixture-repair-turn", GraphID: fixture.graph.ID, PredecessorRevision: fixture.graph.Revision, Phase: planning.PhaseInterface, Subject: "repair", DispatchKey: "fixture-repair-dispatch", RepairReviewID: fixture.reviewID, ModelIdentifier: "gpt-5.6-luna", ProducerProvider: "fixture", ProducerLineage: "fixture", ProducerRank: 1, ModelEffort: "low", RouteBasisRedacted: "repair", ProviderPromptSHA256: textSHA("p"), ProviderPromptRedacted: "p", ReplayPromptSHA256: textSHA("p"), ReplayPromptRedacted: "p", SchemaSHA256: textSHA("{}"), SchemaRedactedJSON: "{}"}); err != nil {
		t.Fatal(err)
	}
	if _, err := fixture.repositories.BindOrLoadRepairPlanningTurn(t.Context(), storage.RepairPlanningTurnBinding{TurnID: "fixture-repair-turn", ProjectID: fixture.projectID, EpochID: binding.EpochID, GroupID: binding.GroupID, AttemptID: binding.AttemptID, BaseStagedRevisionID: binding.BaseRevisionID, ProvenanceHash: canonicalPlanningRepairTurnProvenance(binding, "fixture-repair-turn")}); err != nil {
		t.Fatal(err)
	}
	if err := fixture.repositories.RecordPlanningPhaseResponse(t.Context(), storage.RecordPlanningPhaseResponse{ID: "fixture-repair-turn", ReplySHA256: textSHA("{}"), ReplyRedacted: "{}", EventSHA256: textSHA("{}"), EventRedacted: "{}", UsageRedactedJSON: "{}", DecodeAccepted: true, SemanticAccepted: true}); err != nil {
		t.Fatal(err)
	}
	proposed, err := applyInterfacePhaseAnswer(binding.BaseGraph, interfacePhaseAnswer{
		Interfaces: []interfaceAnswer{{ID: "if-cli", Kind: "cli",
			Inputs: []interfaceInputAnswer{{ID: "in-value", Name: "value", Transport: "argv", Position: 0,
				Cardinality: "required-one", Domain: "integer", MissingPolicy: "rejected", MalformedPolicy: "rejected", Evidence: []string{"one integer argument"}}},
			Outputs: []interfaceOutputAnswer{{ID: "out-result", Channel: "stdout", Domain: "integer", Cardinality: "required-one", Framing: "one line", Condition: "success", AdditionalOutputPolicy: "unspecified", TerminatorPolicy: "unspecified", Evidence: []string{"print its square"}}}}},
		Evidence: "the requirement says one integer argument and print",
	})
	if err != nil {
		t.Fatal(err)
	}
	staged, err := manager.StagePatch(t.Context(), fixture.projectID, binding, "fixture-repair-turn", planning.PhaseInterface, textSHA("fixture-response"), proposed)
	if err != nil {
		t.Fatal(err)
	}
	if staged.Revision.ID.IsZero() || staged.Proposal.ID.IsZero() || staged.Candidate.Revision != fixture.graph.Revision+1 {
		t.Fatalf("incomplete staged patch: %#v", staged)
	}
	prepared, err := manager.PrepareFinalCandidate(t.Context(), fixture.projectID, binding.EpochID, planning.PhaseInterface)
	if err != nil {
		t.Fatal(err)
	}
	if prepared.Revision.ID.IsZero() || prepared.Integration.ID.IsZero() || prepared.CandidateHash.IsZero() || prepared.Graph.Revision != fixture.graph.Revision+1 {
		t.Fatalf("incomplete prepared final candidate: %#v", prepared)
	}
	replayedPrepared, err := manager.PrepareFinalCandidate(t.Context(), fixture.projectID, binding.EpochID, planning.PhaseInterface)
	if err != nil {
		t.Fatal(err)
	}
	if replayedPrepared.Revision.ID != prepared.Revision.ID || replayedPrepared.Integration.ID != prepared.Integration.ID || replayedPrepared.CandidateHash != prepared.CandidateHash {
		t.Fatalf("prepared candidate replay changed identity: first=%#v replay=%#v", prepared, replayedPrepared)
	}
	memoryHash, err := planningRepairMemorySnapshotHash(nil)
	if err != nil {
		t.Fatal(err)
	}
	continued, err := manager.ensureCanonicalEpoch(t.Context(), planningRepairRequest{
		ProjectID: fixture.projectID,
		TaskID:    fixture.taskID,
		RunID:     fixture.runID,
		Blocked: storage.BlockedPlanningRepair{
			Graph:    prepared.Graph,
			ReviewID: "fresh-staged-candidate-review",
		},
	}, prepared.CandidateHash.String(), textSHA("[]"), memoryHash)
	if err != nil {
		t.Fatalf("staged candidate was mistaken for a committed frontier: %v", err)
	}
	if continued.Epoch.ID != binding.EpochID || continued.BaseRevisionID != prepared.Revision.ID {
		t.Fatalf("staged candidate did not continue its epoch: got=%#v epoch=%s base=%s", continued, binding.EpochID, prepared.Revision.ID)
	}
	review := canonicalPlanningReviewResult{Answer: planningReviewAnswer{Verdict: "cleared", Report: "all dimensions screened", Findings: []planningReviewFinding{}}, ResponseHash: textSHA("cleared-response"), DimensionsHash: textSHA("all-dimensions"), FindingsHash: textSHA("[]"), ReviewerConfigurationHash: textSHA("reviewer-config"), ProvenanceHash: textSHA("review-provenance")}
	outcome, err := manager.ApplyCanonicalReview(t.Context(), fixture.projectID, prepared, planning.PhaseInterface, review, []string{"fixture-repair-turn"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !outcome.Promoted || outcome.Blocked != nil {
		t.Fatalf("cleared review did not promote: %#v", outcome)
	}
	raw, err := sql.Open("sqlite", fixture.path)
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	for query, want := range map[string]int{
		`SELECT count(*) FROM repair_groups WHERE state='complete'`:                                     1,
		`SELECT count(*) FROM repair_group_attempts WHERE state='consumed'`:                             1,
		`SELECT count(*) FROM repair_gate_results WHERE gate_level BETWEEN 0 AND 4 AND passed=1`:        5,
		`SELECT count(*) FROM repair_findings WHERE disposition='open'`:                                 1,
		`SELECT count(*) FROM repair_finding_dispositions WHERE to_disposition='staged-closed'`:         1,
		`SELECT count(*) FROM repair_mutation_leases WHERE released_at_unix_micros IS NULL`:             0,
		`SELECT count(*) FROM repair_epochs WHERE state='promoted'`:                                     1,
		`SELECT count(*) FROM repair_stage_integrations`:                                                1,
		`SELECT count(*) FROM repair_candidate_barriers`:                                                1,
		`SELECT count(*) FROM repair_gate_results WHERE gate_level BETWEEN 5 AND 8 AND passed=1`:        4,
		`SELECT count(*) FROM planning_frontier_revisions`:                                              3,
		`SELECT count(*) FROM planning_phase_turns WHERE id='fixture-repair-turn' AND state='accepted'`: 1,
	} {
		var count int
		if err := raw.QueryRowContext(t.Context(), query).Scan(&count); err != nil || count != want {
			t.Fatalf("query %q count=%d want=%d err=%v", query, count, want, err)
		}
	}
}
