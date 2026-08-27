package runtranscript

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/forecast"
	"codeflux.dev/codeflux/internal/pipeline"
	"codeflux.dev/codeflux/internal/planning"
	"codeflux.dev/codeflux/internal/policy"
	"codeflux.dev/codeflux/internal/storage"
)

func sha256Hex(body string) string {
	sum := sha256.Sum256([]byte(body))
	return hex.EncodeToString(sum[:])
}

// probeClock is a manually steerable clock so evidence can be recorded a
// controlled, known interval before a matching prompt projection. It is
// otherwise a fine-grained auto-incrementing clock, like the one storage's
// own tests use, so every other write still gets a strictly increasing
// timestamp.
type probeClock struct {
	mu      sync.Mutex
	current time.Time
}

func newProbeClock() *probeClock {
	return &probeClock{current: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)}
}

func (clock *probeClock) now() time.Time {
	clock.mu.Lock()
	defer clock.mu.Unlock()
	clock.current = clock.current.Add(time.Millisecond)
	return clock.current
}

func (clock *probeClock) advance(delta time.Duration) {
	clock.mu.Lock()
	defer clock.mu.Unlock()
	clock.current = clock.current.Add(delta)
}

// seedTranscriptFixture seeds one temporary migrated SQLite database using
// only exported internal/storage APIs (this file lives in
// internal/runtranscript, an external consumer of internal/storage). It
// returns the repositories handle, task ID, and run ID string so a caller can
// drive its own assertions against the transcript read surfaces.
func seedTranscriptFixture(t *testing.T) (*storage.Repositories, domain.TaskID, string) {
	t.Helper()
	ctx := context.Background()

	database, err := storage.Open(ctx, storage.OpenOptions{
		Path: filepath.Join(t.TempDir(), "codeflux.sqlite3"),
	})
	if err != nil {
		t.Fatalf("open database: %v", err)
	}
	t.Cleanup(func() {
		if err := database.Close(context.Background()); err != nil {
			t.Errorf("close database: %v", err)
		}
	})
	if _, err := database.Migrate(ctx, storage.MigrationOptions{
		ApplicationVersion: "fixture-probe",
		BackupDirectory:    filepath.Join(t.TempDir(), "backups"),
		AvailableBytes:     func(string) (uint64, error) { return ^uint64(0), nil },
	}); err != nil {
		t.Fatalf("migrate database: %v", err)
	}

	clock := newProbeClock()
	repositories, err := storage.NewRepositories(database, clock.now)
	if err != nil {
		t.Fatalf("new repositories: %v", err)
	}

	// --- project / repository / thread ------------------------------------
	projectID, err := domain.NewProjectID()
	if err != nil {
		t.Fatal(err)
	}
	repositoryID, err := domain.NewRepositoryID()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := repositories.CreateProject(ctx, storage.CreateProject{
		ID: projectID, Name: "Fixture Probe",
	}); err != nil {
		t.Fatalf("create project: %v", err)
	}
	if _, err := repositories.CreateRepository(ctx, storage.CreateRepository{
		ID: repositoryID, ProjectID: projectID,
		CanonicalPath: "/fixture/probe", GitIdentity: "git-fixture-probe",
	}); err != nil {
		t.Fatalf("create repository: %v", err)
	}
	threadID, err := domain.NewThreadID()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := repositories.CreateThread(ctx, storage.CreateThread{
		ID: threadID, ProjectID: projectID, RepositoryID: repositoryID,
		Title: "Fixture probe thread",
	}); err != nil {
		t.Fatalf("create thread: %v", err)
	}

	// --- message / task / requirement --------------------------------------
	body := "Implement Widget in internal/widget.go if needed.\n" +
		"`Widget` must return the configured value.\n" +
		"go test ./internal/widget\n" +
		"Acceptance: the targeted package tests pass."
	analysis, err := storage.AnalyzeTaskRequirement(body)
	if err != nil {
		t.Fatalf("analyze task requirement: %v", err)
	}

	messageID, err := domain.NewMessageID()
	if err != nil {
		t.Fatal(err)
	}
	message, err := repositories.AppendMessage(ctx, storage.AppendMessage{
		ID: messageID, ThreadID: threadID, Role: storage.MessageRoleUser,
		BodyRedacted: body, IdempotencyKey: "fixture-message",
	})
	if err != nil {
		t.Fatalf("append message: %v", err)
	}

	taskID, err := domain.NewTaskID()
	if err != nil {
		t.Fatal(err)
	}
	task, err := repositories.CreateTask(ctx, storage.CreateTask{
		ID: taskID, ThreadID: threadID, RepositoryID: repositoryID,
		RequestMessageID:  &message.ID,
		PolicyPreset:      domain.PolicyPresetBalanced,
		ReasoningEffort:   domain.ReasoningEffortStandard,
		RiskLevel:         analysis.RiskLevel,
		RequiredAssurance: domain.AssuranceLevelRuntimeOnly,
		IdempotencyKey:    "fixture-task",
	})
	if err != nil {
		t.Fatalf("create task: %v", err)
	}

	requirement, err := repositories.RecordTaskRequirement(ctx, storage.RecordTaskRequirement{
		TaskID: task.ID, MessageID: message.ID, Analysis: analysis,
		IdempotencyKey: "fixture-requirement",
	})
	if err != nil {
		t.Fatalf("record task requirement: %v", err)
	}

	// --- advance the task to ready, exactly as storage's own execution
	// preflight fixtures do (draft -> forecasting -> awaiting-plan-approval
	// -> ready), the only sequence ValidateTaskTransition admits before a run
	// can start ------------------------------------------------------------
	transitions := []struct {
		from domain.TaskState
		to   domain.TaskState
	}{
		{domain.TaskStateDraft, domain.TaskStateForecasting},
		{domain.TaskStateForecasting, domain.TaskStateAwaitingPlanApproval},
		{domain.TaskStateAwaitingPlanApproval, domain.TaskStateReady},
	}
	for index, transition := range transitions {
		eventID, err := domain.NewEventID()
		if err != nil {
			t.Fatal(err)
		}
		var approval domain.ApprovalRequestState
		if transition.from == domain.TaskStateAwaitingPlanApproval {
			approval = domain.ApprovalRequestStateGranted
		}
		changed, err := repositories.TransitionTask(ctx, storage.TransitionTask{
			EventID: eventID, TaskID: task.ID, ExpectedRevision: task.Revision,
			From: transition.from, To: transition.to, Approval: approval,
			IdempotencyKey: fmt.Sprintf("fixture-ready-%d", index),
		})
		if err != nil {
			t.Fatalf("transition task %s -> %s: %v", transition.from, transition.to, err)
		}
		task = changed.Task
	}

	// --- policy / forecast / budget / preflight / run ----------------------
	snapshot, err := policy.Select(policy.SelectionInput{BaselineModelRevision: "fixture-revision-1"})
	if err != nil {
		t.Fatalf("select policy: %v", err)
	}
	policyRevision, err := repositories.RecordExecutionPolicy(ctx, storage.RecordExecutionPolicy{
		TaskID: task.ID, Policy: snapshot, IdempotencyKey: "fixture-policy",
	})
	if err != nil {
		t.Fatalf("record execution policy: %v", err)
	}

	forecastValue, err := forecast.Generate(forecast.Input{
		RepositoryRevision: "fixture-repo-rev", TaskFingerprint: "fixture-fingerprint",
		TaskClass:                forecast.TaskClassFeature,
		RepositorySize:           forecast.RepositorySize{Files: 100, Bytes: 1024},
		LikelyFiles:              []string{"internal/widget.go"},
		ValidationCommands:       []string{"go test ./..."},
		Policy:                   snapshot,
		ToolConfigurationVersion: "tools-v1",
		ValidationProfileVersion: "validation-v1",
	})
	if err != nil {
		t.Fatalf("generate forecast: %v", err)
	}
	eligibility, err := forecast.NewCounterfactualEligibility(true, []string{"fixture-task"})
	if err != nil {
		t.Fatalf("counterfactual eligibility: %v", err)
	}
	forecastRevision, err := repositories.RecordEffortForecast(ctx, storage.RecordEffortForecast{
		TaskID: task.ID, PolicyRevision: policyRevision.Revision, Forecast: forecastValue,
		Eligibility: eligibility, IdempotencyKey: "fixture-forecast",
	})
	if err != nil {
		t.Fatalf("record effort forecast: %v", err)
	}

	budgetID, err := domain.NewBudgetID()
	if err != nil {
		t.Fatal(err)
	}
	budget, err := snapshot.BudgetDefaults.Materialize(budgetID)
	if err != nil {
		t.Fatalf("materialize budget: %v", err)
	}
	if _, err := repositories.CreateBudget(ctx, storage.CreateBudget{
		TaskID: task.ID, Budget: budget,
	}); err != nil {
		t.Fatalf("create budget: %v", err)
	}

	preflight, err := repositories.PrepareTaskExecution(ctx, storage.PrepareTaskExecution{
		TaskID: task.ID, ExpectedTaskRevision: task.Revision,
		PolicyRevision: policyRevision.Revision, ForecastRevision: forecastRevision.Revision,
		BudgetID: budgetID, BudgetLimitRevision: 0, IdempotencyKey: "fixture-preflight",
	})
	if err != nil {
		t.Fatalf("prepare task execution: %v", err)
	}

	runID, err := domain.NewRunID()
	if err != nil {
		t.Fatal(err)
	}
	startEventID, err := domain.NewEventID()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := repositories.StartPreparedTaskRun(ctx, storage.StartPreparedTaskRun{
		RunID: runID, EventID: startEventID, TaskID: task.ID,
		PreflightRevision: preflight.Revision, ExpectedTaskRevision: task.Revision,
		Attempt: 1, IdempotencyKey: "fixture-run", EventIdempotencyKey: "fixture-run-event",
	}); err != nil {
		t.Fatalf("start prepared task run: %v", err)
	}
	// task is now 'running' and the run is 'starting' -- both durable, both
	// via the one production path that is allowed to make them so.

	// --- planning graph: seed, resolve the mandatory risk-screening phase
	// (a coordinator-only mutation, never a model turn), then dispatch three
	// interface-phase turns on the same graph/phase/predecessor-revision
	// frontier: two rejected, one accepted (accepted turn created LAST) ------
	const graphID = "fixture-probe-graph"
	const repositoryRevision = "fixture-repo-revision-1"
	if err := repositories.CreatePlanningGraph(ctx, storage.CreatePlanningGraph{
		TaskID: task.ID, RunID: runID, GraphID: graphID,
		RepositoryRevision: repositoryRevision, RequirementRevision: requirement.Revision,
	}); err != nil {
		t.Fatalf("create planning graph: %v", err)
	}

	seed, err := planning.NewSeed(planning.SeedInput{
		GraphID: graphID, RepositoryRevision: repositoryRevision,
		RequirementRevision: requirement.Revision, RequirementBody: message.BodyRedacted,
		RequirementSHA256: requirement.OriginalBodySHA256,
	})
	if err != nil {
		t.Fatalf("build planning seed: %v", err)
	}

	// A fresh seed's NextRequiredWork is always PhaseDepth (mandatory risk
	// screening) before anything else. ApplyPlanningRequirementScreenings is
	// the exported, production coordinator-authority path that resolves it
	// deterministically from the durable requirement analysis; it is not a
	// planning_phase_turn; the internal/storage tests reach the same state
	// via an unexported test-only helper this file cannot call.
	refined, err := repositories.ApplyPlanningRequirementScreenings(
		ctx, graphID, seed.Revision, requirement.Revision,
	)
	if err != nil {
		t.Fatalf("apply planning requirement screenings: %v", err)
	}

	schema := `{"type":"object"}`
	dispatchTurn := func(id, dispatchKey string) storage.RecordPlanningPhaseDispatch {
		providerPrompt := "redacted provider planning prompt for " + id
		replayPrompt := "redacted replay planning prompt for " + id
		return storage.RecordPlanningPhaseDispatch{
			ID: id, GraphID: graphID, PredecessorRevision: refined.Revision,
			Phase: planning.PhaseInterface, Subject: "command interaction",
			DispatchKey: dispatchKey, ModelIdentifier: pipeline.ModelLuna,
			ProducerProvider: "fixture-provider", ProducerLineage: "fixture-lineage", ProducerRank: 2,
			ModelEffort: pipeline.EffortLow, RouteBasisRedacted: "mandatory interface inventory",
			ProviderPromptSHA256: sha256Hex(providerPrompt), ProviderPromptRedacted: providerPrompt,
			ReplayPromptSHA256: sha256Hex(replayPrompt), ReplayPromptRedacted: replayPrompt,
			SchemaSHA256: sha256Hex(schema), SchemaRedactedJSON: schema,
		}
	}

	// Turn A: dispatched -> responded (decode accepted, semantic rejected)
	// -> rejected.
	turnA := dispatchTurn("fixture-turn-a", "fixture-interface-attempt-a")
	if err := repositories.RecordPlanningPhaseDispatch(ctx, turnA); err != nil {
		t.Fatalf("dispatch turn A: %v", err)
	}
	replyA, eventA := `{"interface":"stdout-a"}`, `{"type":"turn.completed.a"}`
	if err := repositories.RecordPlanningPhaseResponse(ctx, storage.RecordPlanningPhaseResponse{
		ID: turnA.ID, ReplySHA256: sha256Hex(replyA), ReplyRedacted: replyA,
		EventSHA256: sha256Hex(eventA), EventRedacted: eventA,
		UsageRedactedJSON: `{"input_tokens":10}`,
		DecodeAccepted:    true, SemanticAccepted: false,
	}); err != nil {
		t.Fatalf("respond turn A: %v", err)
	}
	if err := repositories.RejectPlanningPhase(ctx, storage.RejectPlanningPhase{
		ID: turnA.ID, ReasonRedacted: "semantic reviewer rejected turn A",
	}); err != nil {
		t.Fatalf("reject turn A: %v", err)
	}

	// Turn B: same shape, also rejected.
	turnB := dispatchTurn("fixture-turn-b", "fixture-interface-attempt-b")
	if err := repositories.RecordPlanningPhaseDispatch(ctx, turnB); err != nil {
		t.Fatalf("dispatch turn B: %v", err)
	}
	replyB, eventB := `{"interface":"stdout-b"}`, `{"type":"turn.completed.b"}`
	if err := repositories.RecordPlanningPhaseResponse(ctx, storage.RecordPlanningPhaseResponse{
		ID: turnB.ID, ReplySHA256: sha256Hex(replyB), ReplyRedacted: replyB,
		EventSHA256: sha256Hex(eventB), EventRedacted: eventB,
		UsageRedactedJSON: `{"input_tokens":10}`,
		DecodeAccepted:    true, SemanticAccepted: false,
	}); err != nil {
		t.Fatalf("respond turn B: %v", err)
	}
	if err := repositories.RejectPlanningPhase(ctx, storage.RejectPlanningPhase{
		ID: turnB.ID, ReasonRedacted: "semantic reviewer rejected turn B",
	}); err != nil {
		t.Fatalf("reject turn B: %v", err)
	}

	// Turn C: dispatched -> responded (decode+semantic accepted) -> accepted.
	// Created last, after both rejections above.
	turnC := dispatchTurn("fixture-turn-c", "fixture-interface-attempt-c")
	if err := repositories.RecordPlanningPhaseDispatch(ctx, turnC); err != nil {
		t.Fatalf("dispatch turn C: %v", err)
	}
	replyC, eventC := `{"interface":"stdout"}`, `{"type":"turn.completed.c"}`
	if err := repositories.RecordPlanningPhaseResponse(ctx, storage.RecordPlanningPhaseResponse{
		ID: turnC.ID, ReplySHA256: sha256Hex(replyC), ReplyRedacted: replyC,
		EventSHA256: sha256Hex(eventC), EventRedacted: eventC,
		UsageRedactedJSON: `{"input_tokens":12}`,
		DecodeAccepted:    true, SemanticAccepted: true,
	}); err != nil {
		t.Fatalf("respond turn C: %v", err)
	}

	phaseGraph := planningInterfaceFromSeed(refined)
	if err := repositories.AcceptPlanningPhase(ctx, turnC.ID, refined.Revision, phaseGraph, nil); err != nil {
		t.Fatalf("accept turn C: %v", err)
	}

	// --- prompt projections --------------------------------------------------
	const matchedModelIdentifier = "fixture-coding-model-x"
	projection1JSON := `{"round":1}`
	if err := repositories.RecordPromptProjection(ctx, storage.RecordPromptProjection{
		ID: "fixture-projection-1", TaskID: task.ID, RunID: runID, Round: 1,
		ProviderAdapter: "fixture-adapter", ProviderAdapterVersion: "v1",
		ModelIdentifier: "fixture-coding-model-other", ModelRevision: "r1",
		TaskGoalBytes: 10, RepositoryContextBytes: 20, PlanBytes: 5,
		FactualEventsBytes: 5, ToolSchemasBytes: 5, PreviousResultsBytes: 0,
		TotalProjectionBytes: 45, ProjectionSHA256: sha256Hex(projection1JSON),
		ProjectionRedactedJSON: projection1JSON,
	}); err != nil {
		t.Fatalf("record prompt projection 1: %v", err)
	}

	// --- provider request / attempt / evidence chain, recorded just before
	// the second (matching) projection ---------------------------------------
	registered, err := repositories.EnsureProviderRegistration(ctx, storage.EnsureProviderRegistration{
		DisplayName: "Fixture Provider", ProviderType: "fixture",
		AdapterName: "fixture-adapter", AdapterVersion: "v1", ProviderVersion: "v1",
		EndpointRedacted: "https://example.invalid/fixture", CapabilitiesJSON: `{"tools":true}`,
		ModelIdentifier: matchedModelIdentifier, ModelVersion: "v1",
	})
	if err != nil {
		t.Fatalf("ensure provider registration: %v", err)
	}

	requestID, err := domain.NewModelRequestID()
	if err != nil {
		t.Fatal(err)
	}
	pricingRevisionID := registered.PricingRevisionID
	request, err := repositories.PlanProviderLogicalRequest(ctx, storage.PlanProviderLogicalRequest{
		ID: requestID, TaskID: task.ID, RunID: &runID,
		ProviderID:                      registered.ProviderID,
		ProviderConfigurationRevisionID: registered.ConfigurationRevisionID,
		AdapterName:                     "fixture-adapter", AdapterVersion: "v1", ProviderVersion: "v1",
		ModelIdentifier:   matchedModelIdentifier,
		ModelVersion:      "v1",
		PricingRevisionID: &pricingRevisionID,
		RequestSHA256:     sha256Hex("fixture provider request body"),
		IdempotencyKey:    "fixture-provider-request",
	})
	if err != nil {
		t.Fatalf("plan provider logical request: %v", err)
	}

	if _, err := repositories.TransitionProviderLogicalRequest(ctx, storage.TransitionProviderLogicalRequest{
		ID: request.ID, ExpectedRevision: request.Revision,
		From: storage.ProviderLogicalRequestPlanned, To: storage.ProviderLogicalRequestInFlight,
		AccountingStatus: storage.ProviderAccountingUnknown,
	}); err != nil {
		t.Fatalf("transition provider logical request in-flight: %v", err)
	}

	attempt, err := repositories.CreateProviderRequestAttempt(ctx, storage.CreateProviderRequestAttempt{
		ID: "fixture-provider-attempt-1", LogicalRequestID: request.ID, AttemptNumber: 1,
	})
	if err != nil {
		t.Fatalf("create provider request attempt: %v", err)
	}

	startObserved := time.Now().UTC()
	attempt, err = repositories.TransitionProviderRequestAttempt(ctx, storage.TransitionProviderRequestAttempt{
		ID: attempt.ID, ExpectedRevision: attempt.Revision,
		From: storage.ProviderRequestAttemptPrepared, To: storage.ProviderRequestAttemptStarted,
		EffectStatus: storage.ProviderRequestEffectPossible, ObservedAt: startObserved,
	})
	if err != nil {
		t.Fatalf("transition provider attempt started: %v", err)
	}

	completedObserved := startObserved.Add(10 * time.Millisecond)
	attempt, err = repositories.TransitionProviderRequestAttempt(ctx, storage.TransitionProviderRequestAttempt{
		ID: attempt.ID, ExpectedRevision: attempt.Revision,
		From: storage.ProviderRequestAttemptStarted, To: storage.ProviderRequestAttemptSucceeded,
		EffectStatus: storage.ProviderRequestEffectConfirmed, ObservedAt: completedObserved,
	})
	if err != nil {
		t.Fatalf("transition provider attempt succeeded: %v", err)
	}

	if _, err := repositories.AppendProviderAttemptEvidence(ctx, storage.AppendProviderAttemptEvidence{
		ID: "fixture-provider-evidence-1", AttemptID: attempt.ID, Sequence: 1,
		Kind: "effect-observed", Final: true,
		ContentSHA256:   sha256Hex("fixture provider final response body"),
		SummaryRedacted: "assistant produced the final output", ByteCount: 256,
	}); err != nil {
		t.Fatalf("append provider attempt evidence: %v", err)
	}

	// The second projection is recorded a controlled few seconds after the
	// evidence above, carrying the same model identifier, so a caller reading
	// both back has a real, known interval to check.
	clock.advance(2 * time.Second)
	projection2JSON := `{"round":2}`
	if err := repositories.RecordPromptProjection(ctx, storage.RecordPromptProjection{
		ID: "fixture-projection-2", TaskID: task.ID, RunID: runID, Round: 2,
		ProviderAdapter: "fixture-adapter", ProviderAdapterVersion: "v1",
		ModelIdentifier: matchedModelIdentifier, ModelRevision: "r1",
		TaskGoalBytes: 10, RepositoryContextBytes: 20, PlanBytes: 5,
		FactualEventsBytes: 5, ToolSchemasBytes: 5, PreviousResultsBytes: 8,
		TotalProjectionBytes: 53, ProjectionSHA256: sha256Hex(projection2JSON),
		ProjectionRedactedJSON: projection2JSON,
	}); err != nil {
		t.Fatalf("record prompt projection 2: %v", err)
	}

	// --- pipeline stage records: two attempts, at least one satisfied and
	// at least one failed. StartedAt is anchored to the injected 2026-01-01
	// clock's own projection timestamps, not the wall clock -- everything
	// else in this fixture uses that injected clock, so a wall-clock
	// StartedAt would sort after every round instead of around them. --------
	seededProjections, err := repositories.ListPromptProjectionsForRun(ctx, task.ID, runID.String())
	if err != nil {
		t.Fatalf("read seeded projections: %v", err)
	}
	if len(seededProjections) != 2 {
		t.Fatalf("seeded projections = %d, want 2", len(seededProjections))
	}
	for _, stage := range []struct {
		attempt   uint64
		number    pipeline.Number
		state     pipeline.State
		detail    string
		startedAt time.Time
	}{
		{1, pipeline.StageInstructions, pipeline.StateSatisfied,
			"fixture instructions satisfied", seededProjections[0].CreatedAt.Add(-time.Second)},
		{1, pipeline.StageClarification, pipeline.StateFailed,
			"fixture clarification failed", seededProjections[0].CreatedAt.Add(-time.Second)},
		{2, pipeline.StageInstructions, pipeline.StateSatisfied,
			"fixture instructions satisfied on retry",
			seededProjections[1].CreatedAt.Add(-time.Millisecond)},
	} {
		if _, err := repositories.RecordPipelineStageResult(ctx, storage.RecordPipelineStage{
			TaskID: task.ID, RunID: &runID, Attempt: stage.attempt, Stage: stage.number,
			State: stage.state, DetailRedacted: stage.detail, StartedAt: stage.startedAt,
		}); err != nil {
			t.Fatalf("record attempt %d stage %v: %v", stage.attempt, stage.number, err)
		}
	}

	return repositories, task.ID, runID.String()
}

// planningInterfaceFromSeed derives the successor planning graph that admits
// one model-authored PhaseInterface node atop the given frontier -- the same
// shape internal/storage's own tests build for the accepted candidate of an
// interface-phase turn. It is reproduced here, rather than reused, because it
// is an unexported test helper of the storage package; this copy only uses
// exported planning.* identifiers, since this file lives outside that
// package.
func planningInterfaceFromSeed(seed planning.Graph) planning.Graph {
	graph := seed
	graph.Revision++
	inputID := graph.Obligations[0].ID
	graph.Nodes = append(graph.Nodes, planning.Node{
		ID: "fixture-interface", Kind: planning.NodeArtifact, Phase: planning.PhaseInterface,
		State: planning.NodeAccepted, Authority: planning.AuthorityModel,
		Claim: planning.ClaimInterface, Subject: "stdout greeting",
		RepositoryRevision: graph.RepositoryRevision, InputObligationIDs: []string{inputID},
		ProducedObligationIDs: []string{"fixture-o-interface"},
		Interface: &planning.InterfaceSpecification{
			Transport: planning.TransportArgv, Cardinality: planning.CardinalityRequiredOne,
			Domain: planning.DomainOpaqueString, MissingPolicy: planning.PolicyRejected,
			MalformedPolicy: planning.PolicyNotApplicable, SuccessChannel: "stdout",
			FailureChannel: "stderr", StatusPolicy: "nonzero-on-failure", EvidenceIDs: []string{inputID},
		},
	})
	graph.Edges = []planning.Edge{
		{From: graph.Nodes[0].ID, To: "fixture-interface", Kind: planning.EdgeRefines},
		{From: graph.Nodes[0].ID, To: "fixture-interface", Kind: planning.EdgeGroundedIn},
	}
	graph.Obligations = append(graph.Obligations, planning.Obligation{
		ID: "fixture-o-interface", Claim: planning.ClaimInterface,
		Statement: "write greeting to stdout", Authority: planning.AuthorityModel,
		SourceNodeID: "fixture-interface", State: planning.ObligationActive,
	})
	graph.Dispositions = []planning.Disposition{{
		PhaseNodeID: "fixture-interface", InputObligationID: inputID,
		Kind: planning.DispositionSpecialized, OutputObligationIDs: []string{"fixture-o-interface"},
		Evidence: "explicit stdout boundary",
	}}
	return graph
}
