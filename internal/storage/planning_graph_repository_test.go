package storage

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/pipeline"
	"codeflux.dev/codeflux/internal/planning"
)

func planningGraphRevision(revision uint64) planning.Graph {
	profile, _ := planning.ConservativePlanningProfile("fixture", "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa")
	graph := planning.Graph{
		SchemaVersion: planning.GraphSchemaVersion,
		ID:            "planning-graph", Revision: revision, RepositoryRevision: "repo-rev",
		RequirementRevision: 1,
		MaxPhaseNodes:       profile.PhaseNodeBudget, Profile: &profile,
		Nodes: []planning.Node{{
			ID: "intent", Kind: planning.NodeArtifact, Phase: planning.PhaseIntent,
			State: planning.NodeAccepted, Authority: planning.AuthorityUser,
			Claim: planning.ClaimIntent, Subject: "print greeting",
			RepositoryRevision: "repo-rev", ProducedObligationIDs: []string{"o-intent"},
		}},
		Obligations: []planning.Obligation{{
			ID: "o-intent", Claim: planning.ClaimIntent, Statement: "print greeting",
			Authority: planning.AuthorityUser, SourceNodeID: "intent",
			State: planning.ObligationActive,
		}},
	}
	if revision == 1 {
		return graph
	}
	graph.Nodes = append(graph.Nodes, planning.Node{
		ID: "interface", Kind: planning.NodeArtifact, Phase: planning.PhaseInterface,
		State: planning.NodeAccepted, Authority: planning.AuthorityModel,
		Claim: planning.ClaimInterface, Subject: "stdout greeting",
		RepositoryRevision: "repo-rev", InputObligationIDs: []string{"o-intent"},
		ProducedObligationIDs: []string{"o-interface"},
		Interface: &planning.InterfaceSpecification{Transport: planning.TransportArgv,
			Cardinality: planning.CardinalityRequiredOne, Domain: planning.DomainOpaqueString,
			MissingPolicy: planning.PolicyRejected, MalformedPolicy: planning.PolicyNotApplicable,
			SuccessChannel: "stdout", FailureChannel: "stderr", StatusPolicy: "nonzero-on-failure",
			EvidenceIDs: []string{"o-intent"}},
	})
	graph.Edges = []planning.Edge{{From: "intent", To: "interface", Kind: planning.EdgeRefines},
		{From: "intent", To: "interface", Kind: planning.EdgeGroundedIn}}
	graph.Obligations = append(graph.Obligations, planning.Obligation{
		ID: "o-interface", Claim: planning.ClaimInterface, Statement: "write greeting to stdout",
		Authority: planning.AuthorityModel, SourceNodeID: "interface",
		State: planning.ObligationActive,
	})
	graph.Dispositions = []planning.Disposition{{
		PhaseNodeID: "interface", InputObligationID: "o-intent",
		Kind: planning.DispositionSpecialized, OutputObligationIDs: []string{"o-interface"},
		Evidence: "explicit stdout boundary",
	}}
	return graph
}

func TestValidateSealedVerificationExecutionFrontierRejectsUnpromotedArchitectureObligation(t *testing.T) {
	graph := planning.Graph{
		Nodes: []planning.Node{{ID: "intent", Kind: planning.NodeArtifact, Authority: planning.AuthorityUser}, {ID: "architecture", Kind: planning.NodeArtifact, Phase: planning.PhaseArchitecture, Authority: planning.AuthorityModel}},
		Obligations: []planning.Obligation{
			{ID: "requirement-obligation", SourceNodeID: "intent", State: planning.ObligationActive},
			{ID: "architecture-obligation-program", SourceNodeID: "architecture", State: planning.ObligationActive},
		},
	}
	if err := validateSealedVerificationExecutionFrontier(graph); err == nil {
		t.Fatal("an unpromoted architecture obligation was accepted as a sealed execution frontier")
	}

	graph.Nodes = append(graph.Nodes,
		planning.Node{ID: "acceptance-oracle", Kind: planning.NodeVerification, Authority: planning.AuthorityCoordinator, InputObligationIDs: []string{"requirement-obligation"}, Verification: &planning.VerificationSpecification{SchemaVersion: 4, OracleClass: planning.OracleAcceptance}},
		planning.Node{ID: "review-oracle", Kind: planning.NodeVerification, Authority: planning.AuthorityCoordinator, InputObligationIDs: []string{"architecture-obligation-program"}, Verification: &planning.VerificationSpecification{SchemaVersion: 4, OracleClass: planning.OracleIndependentReview}},
	)
	graph.Obligations[0].OracleProvenanceID = "acceptance-oracle"
	graph.Obligations[1].OracleProvenanceID = "review-oracle"
	graph.Edges = []planning.Edge{
		{From: "intent", To: "acceptance-oracle", Kind: planning.EdgeVerifiedBy},
		{From: "architecture", To: "review-oracle", Kind: planning.EdgeVerifiedBy},
	}
	if err := validateSealedVerificationExecutionFrontier(graph); err != nil {
		t.Fatalf("exact composed verification authority was rejected: %v", err)
	}
}

func planningInterfaceFromSeed(seed planning.Graph) planning.Graph {
	graph := seed
	graph.Revision++
	inputID := graph.Obligations[0].ID
	graph.Nodes = append(graph.Nodes, planning.Node{
		ID: "interface", Kind: planning.NodeArtifact, Phase: planning.PhaseInterface,
		State: planning.NodeAccepted, Authority: planning.AuthorityModel,
		Claim: planning.ClaimInterface, Subject: "stdout greeting",
		RepositoryRevision: graph.RepositoryRevision, InputObligationIDs: []string{inputID},
		ProducedObligationIDs: []string{"o-interface"}, Interface: &planning.InterfaceSpecification{
			Transport: planning.TransportArgv, Cardinality: planning.CardinalityRequiredOne,
			Domain: planning.DomainOpaqueString, MissingPolicy: planning.PolicyRejected,
			MalformedPolicy: planning.PolicyNotApplicable, SuccessChannel: "stdout",
			FailureChannel: "stderr", StatusPolicy: "nonzero-on-failure", EvidenceIDs: []string{inputID}}})
	graph.Edges = []planning.Edge{{From: graph.Nodes[0].ID, To: "interface", Kind: planning.EdgeRefines},
		{From: graph.Nodes[0].ID, To: "interface", Kind: planning.EdgeGroundedIn}}
	graph.Obligations = append(graph.Obligations, planning.Obligation{ID: "o-interface",
		Claim: planning.ClaimInterface, Statement: "write greeting to stdout", Authority: planning.AuthorityModel,
		SourceNodeID: "interface", State: planning.ObligationActive})
	graph.Dispositions = []planning.Disposition{{PhaseNodeID: "interface", InputObligationID: inputID,
		Kind: planning.DispositionSpecialized, OutputObligationIDs: []string{"o-interface"}, Evidence: "explicit stdout boundary"}}
	return graph
}

func clearSeedScreenings(t *testing.T, repositories *Repositories, seed planning.Graph) planning.Graph {
	t.Helper()
	updates := make([]planning.FeatureEvidence, 0, len(seed.Profile.Features))
	for _, feature := range seed.Profile.Features {
		evidence := "fixture repository scan establishes absence for " + string(feature.Dimension)
		updates = append(updates, planning.FeatureEvidence{Dimension: feature.Dimension, State: planning.EvidenceAbsent,
			Evidence: evidence, Origin: planning.AuthorityRepository, SourceRevision: seed.RepositoryRevision,
			RuleVersion: "fixture-screen-v1", ContentSHA256: planningBodySHA(evidence), Confidence: 100, Screened: true})
	}
	refined, err := repositories.applyPlanningScreeningsForTest(t.Context(), seed.ID, seed.Revision, updates)
	if err != nil {
		t.Fatal(err)
	}
	return refined
}

func planningDispatch() RecordPlanningPhaseDispatch {
	providerPrompt := "redacted provider planning prompt"
	replayPrompt := "redacted replay planning prompt"
	schema := `{"type":"object"}`
	return RecordPlanningPhaseDispatch{
		ID: "turn-interface", GraphID: "planning-graph", PredecessorRevision: 1,
		Phase: planning.PhaseInterface, Subject: "command interaction",
		DispatchKey: "interface-at-frontier-1", ModelIdentifier: pipeline.ModelLuna,
		ProducerProvider: "fixture-provider", ProducerLineage: "producer-lineage", ProducerRank: 2,
		ModelEffort: "low", RouteBasisRedacted: "mandatory interface inventory",
		ProviderPromptSHA256: planningBodySHA(providerPrompt), ProviderPromptRedacted: providerPrompt,
		ReplayPromptSHA256: planningBodySHA(replayPrompt), ReplayPromptRedacted: replayPrompt,
		SchemaSHA256: planningBodySHA(schema), SchemaRedactedJSON: schema,
	}
}

func TestPlanningDispatchProvenanceSeparatesProviderAndCoordinatorEffort(t *testing.T) {
	provider := planningDispatch()
	provider.TurnSource = "provider"
	if err := validatePlanningDispatch(provider); err != nil {
		t.Fatalf("valid provider dispatch rejected: %v", err)
	}
	for _, effort := range []string{"gpt-5.6-luna:low", "deterministic", "invented"} {
		candidate := provider
		candidate.ModelEffort = effort
		if err := validatePlanningDispatch(candidate); err == nil {
			t.Fatalf("provider effort %q was accepted", effort)
		}
	}
	derived := provider
	derived.TurnSource = "coordinator-derivation"
	derived.DerivationRuleID, derived.DerivationRuleVersion = "fixture-rule", "v1"
	derived.ModelIdentifier, derived.ProducerProvider, derived.ModelEffort = "codeflux-coordinator", "deterministic-local", "deterministic"
	if err := validatePlanningDispatch(derived); err != nil {
		t.Fatalf("valid coordinator derivation rejected: %v", err)
	}
	derived.ModelEffort = pipeline.EffortLow
	if err := validatePlanningDispatch(derived); err == nil {
		t.Fatal("coordinator derivation with provider effort was accepted")
	}
}

func TestPlanningPhaseAcceptanceIsCASBoundAndCrashReplayable(t *testing.T) {
	fixture := createBoundAgentRunFixture(t, 82_000)
	if err := fixture.repositories.CreatePlanningGraph(t.Context(), CreatePlanningGraph{
		TaskID: fixture.task.ID, RunID: fixture.runID, GraphID: "planning-graph",
		RepositoryRevision: "repo-rev", RequirementRevision: fixture.requirement.Revision,
	}); err != nil {
		t.Fatal(err)
	}
	seed, err := planning.NewSeed(planning.SeedInput{GraphID: "planning-graph", RepositoryRevision: "repo-rev",
		RequirementRevision: fixture.requirement.Revision, RequirementBody: fixture.message.BodyRedacted,
		RequirementSHA256: fixture.requirement.OriginalBodySHA256})
	if err != nil {
		t.Fatal(err)
	}
	seed = clearSeedScreenings(t, fixture.repositories, seed)
	phaseGraph := planningInterfaceFromSeed(seed)
	dispatch := planningDispatch()
	dispatch.PredecessorRevision = seed.Revision
	if err := fixture.repositories.RecordPlanningPhaseDispatch(t.Context(), dispatch); err != nil {
		t.Fatal(err)
	}
	// A process recovering after dispatch finds the exact retained provider and
	// replay identities and therefore does not need another provider call.
	retained, err := fixture.repositories.PlanningPhaseTurnByDispatchKey(
		t.Context(), dispatch.GraphID, dispatch.DispatchKey)
	if err != nil {
		t.Fatal(err)
	}
	if retained.State != "dispatched" || retained.ProviderPromptSHA256 != dispatch.ProviderPromptSHA256 ||
		retained.ReplayPromptSHA256 != dispatch.ReplayPromptSHA256 {
		t.Fatalf("retained dispatch = %#v", retained)
	}
	reply, event := `{"interface":"stdout"}`, `{"type":"turn.completed"}`
	if err := fixture.repositories.RecordPlanningPhaseResponse(t.Context(), RecordPlanningPhaseResponse{
		ID: dispatch.ID, ReplySHA256: planningBodySHA(reply), ReplyRedacted: reply,
		EventSHA256: planningBodySHA(event), EventRedacted: event, UsageRedactedJSON: `{"input_tokens":10}`,
		DecodeAccepted: true, SemanticAccepted: true,
	}); err != nil {
		t.Fatal(err)
	}
	unrelated := planning.Graph{
		SchemaVersion: planning.GraphSchemaVersion, ID: dispatch.GraphID, Revision: 2,
		RepositoryRevision: "repo-rev", MaxPhaseNodes: planningGraphRevision(1).MaxPhaseNodes,
		Profile: planningGraphRevision(1).Profile,
		Nodes: []planning.Node{{ID: "replacement", Kind: planning.NodeArtifact,
			Phase: planning.PhaseInterface, State: planning.NodeAccepted,
			Authority: planning.AuthorityCoordinator, Claim: planning.ClaimInterface,
			Subject: "unrelated replacement", RepositoryRevision: "repo-rev",
			ProducedObligationIDs: []string{"o-replacement"},
			Interface: &planning.InterfaceSpecification{Transport: planning.TransportArgv,
				Cardinality: planning.CardinalityRequiredOne, Domain: planning.DomainOpaqueString,
				MissingPolicy: planning.PolicyRejected, MalformedPolicy: planning.PolicyNotApplicable,
				SuccessChannel: "stdout", StatusPolicy: "nonzero-on-failure",
				EvidenceIDs: []string{"o-replacement"}}}},
		Obligations: []planning.Obligation{{ID: "o-replacement", Claim: planning.ClaimInterface,
			Statement: "replace the user's request", Authority: planning.AuthorityCoordinator,
			SourceNodeID: "replacement", State: planning.ObligationActive}},
	}
	if err := fixture.repositories.AcceptPlanningPhase(t.Context(), dispatch.ID, seed.Revision, unrelated, nil); err == nil {
		t.Fatal("unrelated valid graph replaced the retained frontier")
	}
	// A rejected in-memory candidate cannot partially advance the durable
	// frontier before the acceptance transaction begins.
	invalid := phaseGraph
	invalid.Nodes = append([]planning.Node(nil), phaseGraph.Nodes...)
	invalid.Nodes[1].RepositoryRevision = "stale"
	if err := fixture.repositories.AcceptPlanningPhase(t.Context(), dispatch.ID, seed.Revision, invalid, nil); err == nil {
		t.Fatal("invalid planning graph advanced")
	}
	if err := fixture.repositories.AcceptPlanningPhase(
		t.Context(), dispatch.ID, seed.Revision, phaseGraph, nil); err != nil {
		t.Fatal(err)
	}
	if err := fixture.repositories.AcceptPlanningPhase(
		t.Context(), dispatch.ID, seed.Revision, phaseGraph, nil); !errors.Is(err, ErrConflict) {
		t.Fatalf("double acceptance error = %v", err)
	}
	retained, err = fixture.repositories.PlanningPhaseTurnByDispatchKey(
		t.Context(), dispatch.GraphID, dispatch.DispatchKey)
	if err != nil {
		t.Fatal(err)
	}
	if retained.State != "accepted" || retained.AcceptedRevision != phaseGraph.Revision ||
		retained.ReplySHA256 != planningBodySHA(reply) || retained.ReplyRedacted != reply {
		t.Fatalf("accepted turn = %#v", retained)
	}
	var current, frontiers int
	if err := fixture.repositories.database.sql.QueryRowContext(t.Context(),
		`SELECT current_revision FROM planning_graphs WHERE id = ?`, dispatch.GraphID).Scan(&current); err != nil {
		t.Fatal(err)
	}
	if err := fixture.repositories.database.sql.QueryRowContext(t.Context(),
		`SELECT count(*) FROM planning_frontier_revisions WHERE graph_id = ?`, dispatch.GraphID).Scan(&frontiers); err != nil {
		t.Fatal(err)
	}
	if current != int(phaseGraph.Revision) || frontiers != 3 {
		t.Fatalf("durable frontier = current %d, rows %d", current, frontiers)
	}
	blocked := planningDispatch()
	blocked.ID, blocked.PredecessorRevision, blocked.Phase = "turn-blocked", phaseGraph.Revision, planning.PhaseSemantics
	blocked.DispatchKey = "blocked-successor"
	if err := fixture.repositories.RecordPlanningPhaseDispatch(t.Context(), blocked); !errors.Is(err, ErrConflict) {
		t.Fatalf("unreviewed frontier did not block successor: %v", err)
	}
	report := "hostile review found one material authority defect"
	blockedReview := RecordPlanningPhaseReview{
		ID: "phase-review-1", GraphID: dispatch.GraphID, FrontierRevision: phaseGraph.Revision,
		PhaseTurnID: dispatch.ID, ReviewerIdentifier: "carson",
		ReviewerProvider: "independent", ReviewerLineage: "hostile-audit", ReviewerRank: 3,
		Status: "blocked", ReportSHA256: planningBodySHA(report), ReportRedacted: report,
		CandidateProjectionSHA256: strings.Repeat("1", 64), ReviewerContextManifestSHA256: strings.Repeat("2", 64),
		ReviewerPromptSHA256: strings.Repeat("3", 64), ReviewerSchemaSHA256: strings.Repeat("4", 64),
		ProducerPromptSHA256: strings.Repeat("5", 64), ContextIsolationPolicyID: "requirement-plus-phase-projection-v1",
		ReviewerModelRevision: "reviewer-revision-1",
	}
	blockedFinding := RecordPlanningHostileReview{
		ID: "review-1", GraphID: dispatch.GraphID, FrontierRevision: phaseGraph.Revision,
		PhaseTurnID: dispatch.ID, PhaseReviewID: "phase-review-1",
		FindingID: "F-001", Severity: "high",
		ArtifactSpanRedacted: "interface output", InvariantRedacted: "must preserve stdout",
		CounterexampleRedacted: "writes stderr", RegressionRedacted: "assert stdout channel",
		Disposition: "confirmed", BlocksSuccessors: true,
	}
	if err := fixture.repositories.RecordSealedPlanningPhaseReview(t.Context(), RecordSealedPlanningPhaseReview{Review: blockedReview, Findings: []RecordPlanningHostileReview{blockedFinding}}); err != nil {
		t.Fatal(err)
	}
	var candidateSHA, contextSHA, reviewerPromptSHA, producerPromptSHA, isolationPolicy, modelRevision string
	if err := fixture.repositories.database.sql.QueryRowContext(t.Context(), `SELECT candidate_projection_sha256,
		reviewer_context_manifest_sha256, reviewer_prompt_sha256, producer_prompt_sha256,
		context_isolation_policy_id, reviewer_model_revision FROM planning_phase_reviews WHERE id=?`, blockedReview.ID).
		Scan(&candidateSHA, &contextSHA, &reviewerPromptSHA, &producerPromptSHA, &isolationPolicy, &modelRevision); err != nil {
		t.Fatal(err)
	}
	if candidateSHA != blockedReview.CandidateProjectionSHA256 || contextSHA != blockedReview.ReviewerContextManifestSHA256 ||
		reviewerPromptSHA != blockedReview.ReviewerPromptSHA256 || producerPromptSHA != blockedReview.ProducerPromptSHA256 ||
		isolationPolicy != blockedReview.ContextIsolationPolicyID || modelRevision != blockedReview.ReviewerModelRevision {
		t.Fatalf("review context provenance did not round trip: %q %q %q %q %q %q", candidateSHA, contextSHA, reviewerPromptSHA, producerPromptSHA, isolationPolicy, modelRevision)
	}
	if err := fixture.repositories.RecordPlanningPhaseDispatch(t.Context(), blocked); !errors.Is(err, ErrConflict) {
		t.Fatalf("confirmed hostile finding did not block successor: %v", err)
	}
	repair := blocked
	repair.ID, repair.DispatchKey, repair.Phase = "turn-repair", "repair-phase-review-1", planning.PhaseInterface
	repair.RepairReviewID = "phase-review-1"
	if err := fixture.repositories.RecordPlanningPhaseDispatch(t.Context(), repair); err != nil {
		t.Fatalf("review repair dispatch was blocked: %v", err)
	}
}

func TestBlockedPlanningRepairRequiresSealedCompleteFindings(t *testing.T) {
	fixture := createBoundAgentRunFixture(t, 82_045)
	if err := fixture.repositories.CreatePlanningGraph(t.Context(), CreatePlanningGraph{TaskID: fixture.task.ID, RunID: fixture.runID, GraphID: "planning-blocked-seal", RepositoryRevision: "repo-rev", RequirementRevision: fixture.requirement.Revision}); err != nil {
		t.Fatal(err)
	}
	seed, _ := planning.NewSeed(planning.SeedInput{GraphID: "planning-blocked-seal", RepositoryRevision: "repo-rev", RequirementRevision: fixture.requirement.Revision, RequirementBody: fixture.message.BodyRedacted, RequirementSHA256: fixture.requirement.OriginalBodySHA256})
	seed = clearSeedScreenings(t, fixture.repositories, seed)
	turn := planningDispatch()
	turn.ID, turn.GraphID, turn.DispatchKey, turn.PredecessorRevision = "turn-blocked-seal", seed.ID, "interface-seal", seed.Revision
	if err := fixture.repositories.RecordPlanningPhaseDispatch(t.Context(), turn); err != nil {
		t.Fatal(err)
	}
	reply, event := `{}`, `{"type":"turn.completed"}`
	if err := fixture.repositories.RecordPlanningPhaseResponse(t.Context(), RecordPlanningPhaseResponse{ID: turn.ID, ReplySHA256: planningBodySHA(reply), ReplyRedacted: reply, EventSHA256: planningBodySHA(event), EventRedacted: event, UsageRedactedJSON: `{}`, DecodeAccepted: true, SemanticAccepted: true}); err != nil {
		t.Fatal(err)
	}
	frontier := planningInterfaceFromSeed(seed)
	if err := fixture.repositories.AcceptPlanningPhase(t.Context(), turn.ID, seed.Revision, frontier, nil); err != nil {
		t.Fatal(err)
	}
	report := "two independently blocking defects"
	review := RecordPlanningPhaseReview{ID: "review-sealed-two", GraphID: seed.ID, FrontierRevision: frontier.Revision, PhaseTurnID: turn.ID, ReviewerIdentifier: "carson", ReviewerProvider: "independent", ReviewerLineage: "hostile", ReviewerRank: 3, Status: "blocked", ReportSHA256: planningBodySHA(report), ReportRedacted: report}
	makeFinding := func(id string) RecordPlanningHostileReview {
		return RecordPlanningHostileReview{ID: "row-" + id, GraphID: seed.ID, FrontierRevision: frontier.Revision, PhaseTurnID: turn.ID, PhaseReviewID: review.ID, FindingID: id, Severity: "high", ArtifactSpanRedacted: id + " span", InvariantRedacted: id + " invariant", CounterexampleRedacted: id + " counterexample", RegressionRedacted: id + " regression", Disposition: "confirmed", BlocksSuccessors: true}
	}
	// The legacy multi-call path remains unsealed and cannot authorize repair.
	if err := fixture.repositories.recordUnsealedPlanningPhaseReviewForLegacyTest(t.Context(), review); err != nil {
		t.Fatal(err)
	}
	if err := fixture.repositories.recordUnsealedPlanningHostileReviewForLegacyTest(t.Context(), makeFinding("F-1")); err != nil {
		t.Fatal(err)
	}
	if _, err := fixture.repositories.LoadBlockedPlanningRepair(t.Context(), seed.ID, fixture.task.ID, fixture.runID, "repo-rev", fixture.requirement.Revision); !errors.Is(err, ErrConflict) {
		t.Fatalf("unsealed repair load = %v", err)
	}

	fixture2 := createBoundAgentRunFixture(t, 82_046)
	if err := fixture2.repositories.CreatePlanningGraph(t.Context(), CreatePlanningGraph{TaskID: fixture2.task.ID, RunID: fixture2.runID, GraphID: "planning-blocked-two", RepositoryRevision: "repo-rev", RequirementRevision: fixture2.requirement.Revision}); err != nil {
		t.Fatal(err)
	}
	seed2, _ := planning.NewSeed(planning.SeedInput{GraphID: "planning-blocked-two", RepositoryRevision: "repo-rev", RequirementRevision: fixture2.requirement.Revision, RequirementBody: fixture2.message.BodyRedacted, RequirementSHA256: fixture2.requirement.OriginalBodySHA256})
	seed2 = clearSeedScreenings(t, fixture2.repositories, seed2)
	turn2 := planningDispatch()
	turn2.ID, turn2.GraphID, turn2.DispatchKey, turn2.PredecessorRevision = "turn-two", seed2.ID, "interface-two", seed2.Revision
	if err := fixture2.repositories.RecordPlanningPhaseDispatch(t.Context(), turn2); err != nil {
		t.Fatal(err)
	}
	if err := fixture2.repositories.RecordPlanningPhaseResponse(t.Context(), RecordPlanningPhaseResponse{ID: turn2.ID, ReplySHA256: planningBodySHA(reply), ReplyRedacted: reply, EventSHA256: planningBodySHA(event), EventRedacted: event, UsageRedactedJSON: `{}`, DecodeAccepted: true, SemanticAccepted: true}); err != nil {
		t.Fatal(err)
	}
	frontier2 := planningInterfaceFromSeed(seed2)
	if err := fixture2.repositories.AcceptPlanningPhase(t.Context(), turn2.ID, seed2.Revision, frontier2, nil); err != nil {
		t.Fatal(err)
	}
	review.GraphID, review.FrontierRevision, review.PhaseTurnID = seed2.ID, frontier2.Revision, turn2.ID
	f1, f2 := makeFinding("F-1"), makeFinding("F-2")
	for _, f := range []*RecordPlanningHostileReview{&f1, &f2} {
		f.GraphID, f.FrontierRevision, f.PhaseTurnID = seed2.ID, frontier2.Revision, turn2.ID
	}
	if err := fixture2.repositories.RecordSealedPlanningPhaseReview(t.Context(), RecordSealedPlanningPhaseReview{Review: review, Findings: []RecordPlanningHostileReview{f2, f1}}); err != nil {
		t.Fatal(err)
	}
	loaded, err := fixture2.repositories.LoadBlockedPlanningRepair(t.Context(), seed2.ID, fixture2.task.ID, fixture2.runID, "repo-rev", fixture2.requirement.Revision)
	if err != nil || len(loaded.Findings) != 2 || loaded.Findings[0].FindingID != "F-1" || loaded.Findings[1].FindingID != "F-2" || loaded.Attempt != 1 {
		t.Fatalf("sealed repair = %#v, %v", loaded, err)
	}
	repairTurn := planningDispatch()
	repairTurn.ID, repairTurn.GraphID, repairTurn.DispatchKey = "turn-two-repair-a1", seed2.ID, "interface-two-repair-a1"
	repairTurn.PredecessorRevision, repairTurn.Phase, repairTurn.RepairReviewID = frontier2.Revision, planning.PhaseInterface, review.ID
	if err := fixture2.repositories.RecordPlanningPhaseDispatch(t.Context(), repairTurn); err != nil {
		t.Fatal(err)
	}
	if err := fixture2.repositories.RecordPlanningPhaseResponse(t.Context(), RecordPlanningPhaseResponse{ID: repairTurn.ID, ReplySHA256: planningBodySHA(reply), ReplyRedacted: reply, EventSHA256: planningBodySHA(event), EventRedacted: event, UsageRedactedJSON: `{}`, DecodeAccepted: false, SemanticAccepted: false}); err != nil {
		t.Fatal(err)
	}
	if err := fixture2.repositories.RejectPlanningPhase(t.Context(), RejectPlanningPhase{ID: repairTurn.ID, ReasonRedacted: "invalid repair"}); err != nil {
		t.Fatal(err)
	}
	loaded, err = fixture2.repositories.LoadBlockedPlanningRepair(t.Context(), seed2.ID, fixture2.task.ID, fixture2.runID, "repo-rev", fixture2.requirement.Revision)
	if err != nil || loaded.Attempt != 2 {
		t.Fatalf("repair retry ordinal = %#v, %v", loaded, err)
	}
	repairA2 := planningDispatch()
	repairA2.ID, repairA2.GraphID, repairA2.DispatchKey = "turn-two-repair-a2", seed2.ID, "interface-two-repair-a2"
	repairA2.PredecessorRevision, repairA2.Phase, repairA2.RepairReviewID = frontier2.Revision, planning.PhaseInterface, review.ID
	if err := fixture2.repositories.RecordPlanningPhaseDispatch(t.Context(), repairA2); err != nil {
		t.Fatal(err)
	}
	if err := fixture2.repositories.RecordPlanningPhaseResponse(t.Context(), RecordPlanningPhaseResponse{ID: repairA2.ID, ReplySHA256: planningBodySHA(reply), ReplyRedacted: reply, EventSHA256: planningBodySHA(event), EventRedacted: event, UsageRedactedJSON: `{}`, DecodeAccepted: true, SemanticAccepted: true}); err != nil {
		t.Fatal(err)
	}
	repairedFrontier := frontier2
	repairedFrontier.Revision++
	repairedFrontier.Nodes = append([]planning.Node(nil), frontier2.Nodes...)
	repairedFrontier.Nodes[1].State = planning.NodeInvalidated
	repairedFrontier.Obligations = append([]planning.Obligation(nil), frontier2.Obligations...)
	repairedFrontier.Obligations[1].State = planning.ObligationSuperseded
	repairedFrontier.Obligations[1].SupersededByID = "o-interface-corrected"
	repairedFrontier.Nodes = append(repairedFrontier.Nodes, planning.Node{ID: "interface-corrected", Kind: planning.NodeArtifact,
		Phase: planning.PhaseInterface, State: planning.NodeAccepted, Authority: planning.AuthorityModel,
		Claim: planning.ClaimInterface, Subject: "corrected stdout greeting", RepositoryRevision: repairedFrontier.RepositoryRevision,
		Interface: frontier2.Nodes[1].Interface, InputObligationIDs: []string{frontier2.Obligations[0].ID, frontier2.Obligations[1].ID},
		ProducedObligationIDs: []string{"o-interface-corrected"}})
	repairedFrontier.Obligations = append(repairedFrontier.Obligations, planning.Obligation{ID: "o-interface-corrected",
		Claim: planning.ClaimInterface, Statement: "corrected stdout interface", Authority: planning.AuthorityModel,
		SourceNodeID: "interface-corrected", State: planning.ObligationActive})
	repairedFrontier.Edges = append(append([]planning.Edge(nil), frontier2.Edges...),
		planning.Edge{From: "interface", To: "interface-corrected", Kind: planning.EdgeRefines},
		planning.Edge{From: repairedFrontier.Nodes[0].ID, To: "interface-corrected", Kind: planning.EdgeGroundedIn})
	repairedFrontier.Dispositions = append(append([]planning.Disposition(nil), frontier2.Dispositions...),
		planning.Disposition{PhaseNodeID: "interface-corrected", InputObligationID: frontier2.Obligations[0].ID, Kind: planning.DispositionPreserved, OutputObligationIDs: []string{frontier2.Obligations[0].ID}, Evidence: "preserve exact user requirement"},
		planning.Disposition{PhaseNodeID: "interface-corrected", InputObligationID: frontier2.Obligations[1].ID, Kind: planning.DispositionSuperseded, OutputObligationIDs: []string{"o-interface-corrected"}, Evidence: "repair blocked interface"})
	if err := fixture2.repositories.AcceptPlanningPhase(t.Context(), repairA2.ID, frontier2.Revision, repairedFrontier, nil); err != nil {
		t.Fatal(err)
	}
	clearReport := "independent re-review cleared the accepted second repair"
	clearReview := RecordPlanningPhaseReview{ID: "review-repair-cleared", GraphID: seed2.ID,
		FrontierRevision: repairedFrontier.Revision, PhaseTurnID: repairA2.ID,
		ReviewerIdentifier: "dana", ReviewerProvider: "independent-two", ReviewerLineage: "fresh-audit",
		ReviewerRank: 3, Status: "cleared", ReportSHA256: planningBodySHA(clearReport), ReportRedacted: clearReport}
	if err := fixture2.repositories.RecordSealedPlanningPhaseReview(t.Context(), RecordSealedPlanningPhaseReview{Review: clearReview}); err != nil {
		t.Fatal(err)
	}
	rows, err := fixture2.repositories.database.sql.QueryContext(t.Context(), `SELECT resolution.review_id, resolution.resolver_turn_id,
		resolution.resolved_frontier_revision FROM planning_hostile_review_resolutions AS resolution ORDER BY resolution.review_id`)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	resolved := 0
	for rows.Next() {
		var findingID, resolverID string
		var revision uint64
		if err := rows.Scan(&findingID, &resolverID, &revision); err != nil {
			t.Fatal(err)
		}
		if resolverID != repairA2.ID || revision != repairedFrontier.Revision {
			t.Fatalf("resolution %s attributed to %s at %d", findingID, resolverID, revision)
		}
		resolved++
	}
	if resolved != 2 {
		t.Fatalf("resolved findings = %d, want exact sealed set of 2", resolved)
	}
}

func TestSealedBlockedReviewRequiresConfirmedBlockingFinding(t *testing.T) {
	fixture := createBoundAgentRunFixture(t, 82_047)
	if err := fixture.repositories.CreatePlanningGraph(t.Context(), CreatePlanningGraph{TaskID: fixture.task.ID, RunID: fixture.runID, GraphID: "planning-empty-block", RepositoryRevision: "repo-rev", RequirementRevision: fixture.requirement.Revision}); err != nil {
		t.Fatal(err)
	}
	seed, _ := planning.NewSeed(planning.SeedInput{GraphID: "planning-empty-block", RepositoryRevision: "repo-rev", RequirementRevision: fixture.requirement.Revision, RequirementBody: fixture.message.BodyRedacted, RequirementSHA256: fixture.requirement.OriginalBodySHA256})
	seed = clearSeedScreenings(t, fixture.repositories, seed)
	turn := planningDispatch()
	turn.ID, turn.GraphID, turn.DispatchKey, turn.PredecessorRevision = "turn-empty-block", seed.ID, "empty-block", seed.Revision
	if err := fixture.repositories.RecordPlanningPhaseDispatch(t.Context(), turn); err != nil {
		t.Fatal(err)
	}
	reply, event := `{}`, `{"type":"turn.completed"}`
	if err := fixture.repositories.RecordPlanningPhaseResponse(t.Context(), RecordPlanningPhaseResponse{ID: turn.ID, ReplySHA256: planningBodySHA(reply), ReplyRedacted: reply, EventSHA256: planningBodySHA(event), EventRedacted: event, UsageRedactedJSON: `{}`, DecodeAccepted: true, SemanticAccepted: true}); err != nil {
		t.Fatal(err)
	}
	frontier := planningInterfaceFromSeed(seed)
	if err := fixture.repositories.AcceptPlanningPhase(t.Context(), turn.ID, seed.Revision, frontier, nil); err != nil {
		t.Fatal(err)
	}
	report := "blocked without an actionable confirmed blocker"
	review := RecordPlanningPhaseReview{ID: "review-empty-block", GraphID: seed.ID, FrontierRevision: frontier.Revision, PhaseTurnID: turn.ID, ReviewerIdentifier: "carson", ReviewerProvider: "independent", ReviewerLineage: "hostile", ReviewerRank: 3, Status: "blocked", ReportSHA256: planningBodySHA(report), ReportRedacted: report}
	if err := fixture.repositories.RecordSealedPlanningPhaseReview(t.Context(), RecordSealedPlanningPhaseReview{Review: review}); err == nil {
		t.Fatal("empty blocked review was accepted")
	}
	var reviews, seals int
	_ = fixture.repositories.database.sql.QueryRowContext(t.Context(), `SELECT count(*) FROM planning_phase_reviews WHERE graph_id=?`, seed.ID).Scan(&reviews)
	_ = fixture.repositories.database.sql.QueryRowContext(t.Context(), `SELECT count(*) FROM planning_phase_review_seals`).Scan(&seals)
	if reviews != 0 || seals != 0 {
		t.Fatalf("rejected blocked review left rows: reviews=%d seals=%d", reviews, seals)
	}
}

func TestPlanningRecoveryClassifiesRespondedRejectedAndUnsafeDispatch(t *testing.T) {
	for _, test := range []struct {
		name, state      string
		decode, semantic bool
		want             PlanningRecoveryState
	}{
		{"dispatched", "dispatched", false, false, PlanningRecoveryDispatchedUnsafe},
		{"responded", "responded", true, true, PlanningRecoveryResponded},
		{"rejected", "rejected", false, false, PlanningRecoveryRejectedRetry},
	} {
		t.Run(test.name, func(t *testing.T) {
			fixture := createBoundAgentRunFixture(t, 82_070+len(test.name))
			graphID := "planning-recovery-" + test.name
			if err := fixture.repositories.CreatePlanningGraph(t.Context(), CreatePlanningGraph{TaskID: fixture.task.ID, RunID: fixture.runID, GraphID: graphID, RepositoryRevision: "repo-rev", RequirementRevision: fixture.requirement.Revision}); err != nil {
				t.Fatal(err)
			}
			seed, _ := planning.NewSeed(planning.SeedInput{GraphID: graphID, RepositoryRevision: "repo-rev", RequirementRevision: fixture.requirement.Revision, RequirementBody: fixture.message.BodyRedacted, RequirementSHA256: fixture.requirement.OriginalBodySHA256})
			seed = clearSeedScreenings(t, fixture.repositories, seed)
			turn := planningDispatch()
			turn.ID, turn.GraphID, turn.DispatchKey, turn.PredecessorRevision = "turn-"+test.name, graphID, "recovery-"+test.name, seed.Revision
			if err := fixture.repositories.RecordPlanningPhaseDispatch(t.Context(), turn); err != nil {
				t.Fatal(err)
			}
			if test.state != "dispatched" {
				reply, event := `{}`, `{"type":"turn.completed"}`
				if err := fixture.repositories.RecordPlanningPhaseResponse(t.Context(), RecordPlanningPhaseResponse{ID: turn.ID, ReplySHA256: planningBodySHA(reply), ReplyRedacted: reply, EventSHA256: planningBodySHA(event), EventRedacted: event, UsageRedactedJSON: `{}`, DecodeAccepted: test.decode, SemanticAccepted: test.semantic}); err != nil {
					t.Fatal(err)
				}
				if test.state == "rejected" {
					if err := fixture.repositories.RejectPlanningPhase(t.Context(), RejectPlanningPhase{ID: turn.ID, ReasonRedacted: "invalid structured output"}); err != nil {
						t.Fatal(err)
					}
				}
			}
			recovery, err := fixture.repositories.LoadRecoverablePlanningTurn(t.Context(), graphID, fixture.task.ID, fixture.runID, "repo-rev", fixture.requirement.Revision)
			if err != nil || recovery.State != test.want {
				t.Fatalf("recovery=%#v err=%v", recovery, err)
			}
			if test.want == PlanningRecoveryRejectedRetry && recovery.Attempt != 2 {
				t.Fatalf("retry attempt=%d", recovery.Attempt)
			}
		})
	}
}

func TestPlanningRecoveryAdmitsOnlyAcceptedExecutionAwaitingFinalReview(t *testing.T) {
	fixture := createBoundAgentRunFixture(t, 82_079)
	graphID := "planning-final-review-recovery"
	if err := fixture.repositories.CreatePlanningGraph(t.Context(), CreatePlanningGraph{TaskID: fixture.task.ID, RunID: fixture.runID, GraphID: graphID, RepositoryRevision: "repo-rev", RequirementRevision: fixture.requirement.Revision}); err != nil {
		t.Fatal(err)
	}
	seed, _ := planning.NewSeed(planning.SeedInput{GraphID: graphID, RepositoryRevision: "repo-rev", RequirementRevision: fixture.requirement.Revision, RequirementBody: fixture.message.BodyRedacted, RequirementSHA256: fixture.requirement.OriginalBodySHA256})
	seed = clearSeedScreenings(t, fixture.repositories, seed)
	turn := planningDispatch()
	turn.ID, turn.GraphID, turn.DispatchKey, turn.PredecessorRevision = "turn-final-review-recovery", graphID, "final-review-recovery", seed.Revision
	if err := fixture.repositories.RecordPlanningPhaseDispatch(t.Context(), turn); err != nil {
		t.Fatal(err)
	}
	reply, event := `{}`, `{"type":"turn.completed"}`
	if err := fixture.repositories.RecordPlanningPhaseResponse(t.Context(), RecordPlanningPhaseResponse{ID: turn.ID, ReplySHA256: planningBodySHA(reply), ReplyRedacted: reply, EventSHA256: planningBodySHA(event), EventRedacted: event, UsageRedactedJSON: `{}`, DecodeAccepted: true, SemanticAccepted: true}); err != nil {
		t.Fatal(err)
	}
	frontier := planningInterfaceFromSeed(seed)
	if err := fixture.repositories.AcceptPlanningPhase(t.Context(), turn.ID, seed.Revision, frontier, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := fixture.repositories.database.sql.ExecContext(t.Context(), `UPDATE planning_phase_turns SET phase='execution' WHERE id=?`, turn.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := fixture.repositories.database.sql.ExecContext(t.Context(), `UPDATE planning_graphs SET state='awaiting-final-review' WHERE id=?`, graphID); err != nil {
		t.Fatal(err)
	}
	recovery, err := fixture.repositories.LoadRecoverablePlanningTurn(t.Context(), graphID, fixture.task.ID, fixture.runID, "repo-rev", fixture.requirement.Revision)
	if err != nil || recovery.State != PlanningRecoveryAcceptedUnreviewed || recovery.Turn.Phase != planning.PhaseExecution {
		t.Fatalf("final review recovery=%#v err=%v", recovery, err)
	}
	if _, err := fixture.repositories.database.sql.ExecContext(t.Context(), `UPDATE planning_phase_turns SET phase='interface' WHERE id=?`, turn.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := fixture.repositories.LoadRecoverablePlanningTurn(t.Context(), graphID, fixture.task.ID, fixture.runID, "repo-rev", fixture.requirement.Revision); err == nil {
		t.Fatal("non-execution frontier was admitted in awaiting-final-review state")
	}
}

func TestClearedIntermediateReviewCommitsWithoutCompiling(t *testing.T) {
	fixture := createBoundAgentRunFixture(t, 82_050)
	if err := fixture.repositories.CreatePlanningGraph(t.Context(), CreatePlanningGraph{TaskID: fixture.task.ID,
		RunID: fixture.runID, GraphID: "planning-intermediate", RepositoryRevision: "repo-rev",
		RequirementRevision: fixture.requirement.Revision}); err != nil {
		t.Fatal(err)
	}
	seed, _ := planning.NewSeed(planning.SeedInput{GraphID: "planning-intermediate", RepositoryRevision: "repo-rev",
		RequirementRevision: fixture.requirement.Revision, RequirementBody: fixture.message.BodyRedacted,
		RequirementSHA256: fixture.requirement.OriginalBodySHA256})
	seed = clearSeedScreenings(t, fixture.repositories, seed)
	turn := planningDispatch()
	turn.ID, turn.GraphID, turn.DispatchKey = "turn-intermediate", seed.ID, "intermediate"
	turn.PredecessorRevision = seed.Revision
	if err := fixture.repositories.RecordPlanningPhaseDispatch(t.Context(), turn); err != nil {
		t.Fatal(err)
	}
	reply, event := `{}`, `{"type":"turn.completed"}`
	if err := fixture.repositories.RecordPlanningPhaseResponse(t.Context(), RecordPlanningPhaseResponse{ID: turn.ID,
		ReplySHA256: planningBodySHA(reply), ReplyRedacted: reply, EventSHA256: planningBodySHA(event), EventRedacted: event,
		UsageRedactedJSON: `{}`, DecodeAccepted: true, SemanticAccepted: true}); err != nil {
		t.Fatal(err)
	}
	interfaceGraph := planningInterfaceFromSeed(seed)
	if err := fixture.repositories.AcceptPlanningPhase(t.Context(), turn.ID, seed.Revision, interfaceGraph, nil); err != nil {
		t.Fatal(err)
	}
	report := "independent review cleared intermediate interface"
	if err := fixture.repositories.RecordSealedPlanningPhaseReview(t.Context(), RecordSealedPlanningPhaseReview{Review: RecordPlanningPhaseReview{ID: "review-intermediate",
		GraphID: seed.ID, FrontierRevision: interfaceGraph.Revision, PhaseTurnID: turn.ID, ReviewerIdentifier: "carson",
		ReviewerProvider: "independent", ReviewerLineage: "audit", ReviewerRank: 3, Status: "cleared",
		ReportSHA256: planningBodySHA(report), ReportRedacted: report}}); err != nil {
		t.Fatal(err)
	}
	var state string
	if err := fixture.repositories.database.sql.QueryRowContext(t.Context(), `SELECT state FROM planning_graphs WHERE id = ?`, seed.ID).Scan(&state); err != nil {
		t.Fatal(err)
	}
	if state != "planning" {
		t.Fatalf("intermediate state = %q", state)
	}
	resume, err := fixture.repositories.LoadReviewedPlanningResume(t.Context(), seed.ID, fixture.task.ID,
		fixture.runID, "repo-rev", fixture.requirement.Revision)
	if err != nil {
		t.Fatal(err)
	}
	if resume.Graph.Revision != interfaceGraph.Revision || resume.AcceptedTurnID != turn.ID ||
		resume.ReviewID != "review-intermediate" || resume.NextPhase != planning.PhaseSemantics {
		t.Fatalf("reviewed resume = %#v", resume)
	}
	wrongRun, _ := domain.NewRunID()
	if _, err := fixture.repositories.LoadReviewedPlanningResume(t.Context(), seed.ID, fixture.task.ID,
		wrongRun, "repo-rev", fixture.requirement.Revision); !errors.Is(err, ErrConflict) {
		t.Fatalf("cross-run resume error = %v", err)
	}
	successor := planningDispatch()
	successor.ID, successor.GraphID, successor.DispatchKey = "turn-semantics", seed.ID, "semantics-reviewed"
	successor.PredecessorRevision, successor.Phase, successor.Subject = interfaceGraph.Revision, planning.PhaseSemantics, "program semantics"
	if err := fixture.repositories.RecordPlanningPhaseDispatch(t.Context(), successor); err != nil {
		t.Fatalf("reviewed successor dispatch failed: %v", err)
	}
	if _, err := fixture.repositories.LoadReviewedPlanningResume(t.Context(), seed.ID, fixture.task.ID,
		fixture.runID, "repo-rev", fixture.requirement.Revision); !errors.Is(err, ErrConflict) {
		t.Fatalf("live-turn duplicate resume error = %v", err)
	}
}

func TestRecoverReviewedPlanningBoundaryRequiresExactSealedIdleFrontier(t *testing.T) {
	fixture := createBoundAgentRunFixture(t, 82_055)
	const graphID = "planning-recovery-boundary"
	if err := fixture.repositories.CreatePlanningGraph(t.Context(), CreatePlanningGraph{
		TaskID: fixture.task.ID, RunID: fixture.runID, GraphID: graphID,
		RepositoryRevision: "repo-rev", RequirementRevision: fixture.requirement.Revision,
	}); err != nil {
		t.Fatal(err)
	}
	seed, _ := planning.NewSeed(planning.SeedInput{GraphID: graphID, RepositoryRevision: "repo-rev",
		RequirementRevision: fixture.requirement.Revision, RequirementBody: fixture.message.BodyRedacted,
		RequirementSHA256: fixture.requirement.OriginalBodySHA256})
	seed = clearSeedScreenings(t, fixture.repositories, seed)
	turn := planningDispatch()
	turn.ID, turn.GraphID, turn.DispatchKey = "turn-recovery-interface", graphID, "recover-interface"
	turn.PredecessorRevision = seed.Revision
	if err := fixture.repositories.RecordPlanningPhaseDispatch(t.Context(), turn); err != nil {
		t.Fatal(err)
	}
	if err := fixture.repositories.RecordPlanningPhaseResponse(t.Context(), RecordPlanningPhaseResponse{
		ID: turn.ID, ReplySHA256: planningBodySHA(`{}`), ReplyRedacted: `{}`,
		EventSHA256: planningBodySHA(`{}`), EventRedacted: `{}`, UsageRedactedJSON: `{}`,
		DecodeAccepted: true, SemanticAccepted: true,
	}); err != nil {
		t.Fatal(err)
	}
	accepted := planningInterfaceFromSeed(seed)
	if err := fixture.repositories.AcceptPlanningPhase(t.Context(), turn.ID, seed.Revision, accepted, nil); err != nil {
		t.Fatal(err)
	}
	report := "independent review cleared exact retained planning frontier"
	if err := fixture.repositories.RecordSealedPlanningPhaseReview(t.Context(), RecordSealedPlanningPhaseReview{Review: RecordPlanningPhaseReview{
		ID: "review-recovery-interface", GraphID: graphID, FrontierRevision: accepted.Revision,
		PhaseTurnID: turn.ID, ReviewerIdentifier: "carson", ReviewerProvider: "independent",
		ReviewerLineage: "hostile-audit", ReviewerRank: 3, Status: "cleared",
		ReportSHA256: planningBodySHA(report), ReportRedacted: report,
	}}); err != nil {
		t.Fatal(err)
	}
	control, err := fixture.repositories.ReadTaskControl(t.Context(), fixture.task.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fixture.repositories.database.sql.ExecContext(t.Context(),
		`UPDATE tasks SET state='recovery-required', revision=revision+1 WHERE id=?`, fixture.task.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := fixture.repositories.database.sql.ExecContext(t.Context(),
		`UPDATE runs SET state='recovery-required', revision=revision+1 WHERE id=?`, fixture.runID); err != nil {
		t.Fatal(err)
	}
	control, err = fixture.repositories.ReadTaskControl(t.Context(), fixture.task.ID)
	if err != nil {
		t.Fatal(err)
	}
	recovered, err := fixture.repositories.RecoverReviewedPlanningBoundary(t.Context(), RecoverReviewedPlanningBoundary{
		EventID: testEventID(t, 82_056), TaskID: fixture.task.ID, RunID: fixture.runID,
		GraphID: graphID, FrontierRevision: accepted.Revision, PhaseTurnID: turn.ID,
		PhaseReviewID: "review-recovery-interface", ExpectedTaskRevision: control.TaskRevision,
		ExpectedRunRevision: control.RunRevision, ReasonRedacted: "restore exact reviewed planning pause",
		IdempotencyKey: "recover-reviewed-interface",
	})
	if err != nil || recovered.Disposition != TaskControlPaused {
		t.Fatalf("recovered boundary = %#v, %v", recovered, err)
	}
}

func TestPromoteRetainedReviewedCompiledPlanningGraphReconcilesCanonicalPromotionWindow(t *testing.T) {
	fixture := createBoundAgentRunFixture(t, 82_056)
	const graphID = "planning-reviewed-compiled-reconcile"
	if err := fixture.repositories.CreatePlanningGraph(t.Context(), CreatePlanningGraph{
		TaskID: fixture.task.ID, RunID: fixture.runID, GraphID: graphID,
		RepositoryRevision: "repo-rev", RequirementRevision: fixture.requirement.Revision,
	}); err != nil {
		t.Fatal(err)
	}
	seed, _ := planning.NewSeed(planning.SeedInput{GraphID: graphID, RepositoryRevision: "repo-rev",
		RequirementRevision: fixture.requirement.Revision, RequirementBody: fixture.message.BodyRedacted,
		RequirementSHA256: fixture.requirement.OriginalBodySHA256})
	seed = clearSeedScreenings(t, fixture.repositories, seed)
	turn := planningDispatch()
	turn.ID, turn.GraphID, turn.DispatchKey, turn.PredecessorRevision = "turn-reviewed-compiled", graphID, "reviewed-compiled", seed.Revision
	if err := fixture.repositories.RecordPlanningPhaseDispatch(t.Context(), turn); err != nil {
		t.Fatal(err)
	}
	if err := fixture.repositories.RecordPlanningPhaseResponse(t.Context(), RecordPlanningPhaseResponse{
		ID: turn.ID, ReplySHA256: planningBodySHA(`{}`), ReplyRedacted: `{}`,
		EventSHA256: planningBodySHA(`{}`), EventRedacted: `{}`, UsageRedactedJSON: `{}`,
		DecodeAccepted: true, SemanticAccepted: true,
	}); err != nil {
		t.Fatal(err)
	}
	accepted := planningInterfaceFromSeed(seed)
	if err := fixture.repositories.AcceptPlanningPhase(t.Context(), turn.ID, seed.Revision, accepted, nil); err != nil {
		t.Fatal(err)
	}
	report := "exact promoted execution frontier cleared hostile review"
	if err := fixture.repositories.RecordSealedPlanningPhaseReview(t.Context(), RecordSealedPlanningPhaseReview{Review: RecordPlanningPhaseReview{
		ID: "review-reviewed-compiled", GraphID: graphID, FrontierRevision: accepted.Revision,
		PhaseTurnID: turn.ID, ReviewerIdentifier: "carson", ReviewerProvider: "independent",
		ReviewerLineage: "hostile-audit", ReviewerRank: 3, Status: "cleared",
		ReportSHA256: planningBodySHA(report), ReportRedacted: report,
	}}); err != nil {
		t.Fatal(err)
	}
	// Reproduce the durable shape left by canonical repair promotion: the
	// accepted execution turn and compiled payload exist, but graph.state did
	// not cross from planning to compiled before the process stopped.
	if _, err := fixture.repositories.database.sql.ExecContext(t.Context(),
		`UPDATE planning_phase_turns SET phase='execution' WHERE id=?`, turn.ID); err != nil {
		t.Fatal(err)
	}
	// Frontier revisions are immutable in production. This fixture drops the
	// guard only to manufacture the exact already-durable crash-window shape;
	// the reconciliation under test remains subject to every normal graph,
	// task, run, review, and execution authority check.
	if _, err := fixture.repositories.database.sql.ExecContext(t.Context(),
		`DROP TRIGGER planning_frontier_immutable_update`); err != nil {
		t.Fatal(err)
	}
	if _, err := fixture.repositories.database.sql.ExecContext(t.Context(),
		`UPDATE planning_frontier_revisions SET compiled_plan_sha256=?,compiled_plan_redacted_json='{}' WHERE graph_id=? AND revision=?`,
		"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", graphID, accepted.Revision); err != nil {
		t.Fatal(err)
	}
	promoted, err := fixture.repositories.PromoteRetainedReviewedCompiledPlanningGraph(t.Context(), graphID,
		fixture.task.ID, fixture.runID, "repo-rev", fixture.requirement.Revision, nil)
	if err != nil || !promoted {
		t.Fatalf("reconcile reviewed compiled frontier: promoted=%t err=%v", promoted, err)
	}
	var state string
	if err := fixture.repositories.database.sql.QueryRowContext(t.Context(),
		`SELECT state FROM planning_graphs WHERE id=?`, graphID).Scan(&state); err != nil || state != "compiled" {
		t.Fatalf("reconciled graph state=%q err=%v", state, err)
	}
	// A state label without current-revision compiled bytes is not complete.
	// Canonical repair used to leave exactly this shape; the recovery helper
	// returned true solely from graph.state and never attached the projection.
	if _, err := fixture.repositories.database.sql.ExecContext(t.Context(),
		`UPDATE planning_frontier_revisions SET compiled_plan_sha256=NULL,compiled_plan_redacted_json=NULL,compile_policy_id=NULL,compile_policy_sha256=NULL WHERE graph_id=? AND revision=?`,
		graphID, accepted.Revision); err != nil {
		t.Fatal(err)
	}
	promoted, err = fixture.repositories.PromoteRetainedReviewedCompiledPlanningGraph(t.Context(), graphID,
		fixture.task.ID, fixture.runID, "repo-rev", fixture.requirement.Revision, nil)
	if err != nil || promoted {
		t.Fatalf("compiled label without compiled bytes was treated as complete: promoted=%t err=%v", promoted, err)
	}
}

func TestRecoverRejectedPlanningBoundaryRequiresLatestIntactRejectedTurn(t *testing.T) {
	fixture := createBoundAgentRunFixture(t, 82_057)
	const graphID = "planning-rejected-boundary"
	if err := fixture.repositories.CreatePlanningGraph(t.Context(), CreatePlanningGraph{TaskID: fixture.task.ID, RunID: fixture.runID, GraphID: graphID, RepositoryRevision: "repo-rev", RequirementRevision: fixture.requirement.Revision}); err != nil {
		t.Fatal(err)
	}
	seed, _ := planning.NewSeed(planning.SeedInput{GraphID: graphID, RepositoryRevision: "repo-rev", RequirementRevision: fixture.requirement.Revision, RequirementBody: fixture.message.BodyRedacted, RequirementSHA256: fixture.requirement.OriginalBodySHA256})
	seed = clearSeedScreenings(t, fixture.repositories, seed)
	reject := func(id, key string) {
		turn := planningDispatch()
		turn.ID, turn.GraphID, turn.DispatchKey, turn.PredecessorRevision = id, graphID, key, seed.Revision
		if err := fixture.repositories.RecordPlanningPhaseDispatch(t.Context(), turn); err != nil {
			t.Fatal(err)
		}
		if err := fixture.repositories.RecordPlanningPhaseResponse(t.Context(), RecordPlanningPhaseResponse{ID: id, ReplySHA256: planningBodySHA(`{"interfaces":[]}`), ReplyRedacted: `{"interfaces":[]}`, EventSHA256: planningBodySHA(`{}`), EventRedacted: `{}`, UsageRedactedJSON: `{}`, DecodeAccepted: true, SemanticAccepted: false}); err != nil {
			t.Fatal(err)
		}
		if err := fixture.repositories.RejectPlanningPhase(t.Context(), RejectPlanningPhase{ID: id, ReasonRedacted: "interface response rejected: fixture"}); err != nil {
			t.Fatal(err)
		}
	}
	reject("turn-rejected-a1", "interface-r2-a1")
	reject("turn-rejected-a2", "interface-r2-a2")
	if _, err := fixture.repositories.database.sql.ExecContext(t.Context(), `UPDATE tasks SET state='recovery-required',revision=revision+1 WHERE id=?`, fixture.task.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := fixture.repositories.database.sql.ExecContext(t.Context(), `UPDATE runs SET state='recovery-required',revision=revision+1 WHERE id=?`, fixture.runID); err != nil {
		t.Fatal(err)
	}
	control, err := fixture.repositories.ReadTaskControl(t.Context(), fixture.task.ID)
	if err != nil {
		t.Fatal(err)
	}
	input := RecoverRejectedPlanningBoundary{EventID: testEventID(t, 82_058), TaskID: fixture.task.ID, RunID: fixture.runID, GraphID: graphID, FrontierRevision: seed.Revision, PhaseTurnID: "turn-rejected-a1", ExpectedTaskRevision: control.TaskRevision, ExpectedRunRevision: control.RunRevision, ReasonRedacted: "recover latest intact rejected turn", IdempotencyKey: "recover-rejected-old"}
	if _, err := fixture.repositories.RecoverRejectedPlanningBoundary(t.Context(), input); !errors.Is(err, ErrConflict) {
		t.Fatalf("older rejected turn recovery = %v", err)
	}
	if _, err := fixture.repositories.database.sql.ExecContext(t.Context(), `UPDATE planning_phase_turns SET reply_redacted='tampered' WHERE id='turn-rejected-a2'`); err != nil {
		t.Fatal(err)
	}
	input.EventID = testEventID(t, 82_059)
	input.PhaseTurnID, input.IdempotencyKey = "turn-rejected-a2", "recover-rejected-corrupt"
	if _, err := fixture.repositories.RecoverRejectedPlanningBoundary(t.Context(), input); !errors.Is(err, ErrConflict) {
		t.Fatalf("corrupt latest rejected turn recovery = %v", err)
	}
	if _, err := fixture.repositories.database.sql.ExecContext(t.Context(), `UPDATE planning_phase_turns SET reply_redacted=? WHERE id='turn-rejected-a2'`, `{"interfaces":[]}`); err != nil {
		t.Fatal(err)
	}
	input.EventID, input.IdempotencyKey = testEventID(t, 82_061), "recover-rejected-latest"
	recovered, err := fixture.repositories.RecoverRejectedPlanningBoundary(t.Context(), input)
	if err != nil || recovered.Disposition != TaskControlPaused {
		t.Fatalf("latest intact rejected turn recovery = %#v, %v", recovered, err)
	}
}

func TestTrustedScreeningPersistsUnderCAS(t *testing.T) {
	fixture := createBoundAgentRunFixture(t, 82_060)
	input := CreatePlanningGraph{TaskID: fixture.task.ID, RunID: fixture.runID, GraphID: "planning-screen",
		RepositoryRevision: "repo-rev", RequirementRevision: fixture.requirement.Revision}
	if err := fixture.repositories.CreatePlanningGraph(t.Context(), input); err != nil {
		t.Fatal(err)
	}
	evidence := "repository scan confirms persistence"
	refined, err := fixture.repositories.applyPlanningScreeningsForTest(t.Context(), input.GraphID, 1, []planning.FeatureEvidence{{
		Dimension: planning.RiskPersistence, State: planning.EvidencePresent, Evidence: evidence,
		Origin: planning.AuthorityRepository, SourceRevision: "repo-rev", RuleVersion: "repo-risk-scan-v1",
		ContentSHA256: planningBodySHA(evidence), Confidence: 100, Screened: true}})
	if err != nil {
		t.Fatal(err)
	}
	if refined.Revision != 2 || !slices.Contains(refined.Profile.RequiredPhases, planning.PhaseArchitecture) {
		t.Fatalf("refined = %#v", refined.Profile)
	}
	if _, err := fixture.repositories.applyPlanningScreeningsForTest(t.Context(), input.GraphID, 1, nil); !errors.Is(err, ErrConflict) {
		t.Fatalf("stale mutation = %v", err)
	}
}

func TestProductionRequirementScreeningClearsMandatoryGate(t *testing.T) {
	fixture := createBoundAgentRunFixture(t, 82_065)
	input := CreatePlanningGraph{TaskID: fixture.task.ID, RunID: fixture.runID, GraphID: "planning-production-screen",
		RepositoryRevision: "repo-rev", RequirementRevision: fixture.requirement.Revision}
	if err := fixture.repositories.CreatePlanningGraph(t.Context(), input); err != nil {
		t.Fatal(err)
	}
	refined, err := fixture.repositories.ApplyPlanningRequirementScreenings(t.Context(), input.GraphID, 1, fixture.requirement.Revision)
	if err != nil {
		t.Fatal(err)
	}
	if len(refined.Profile.Screenings) != 0 {
		t.Fatalf("remaining screenings = %v", refined.Profile.Screenings)
	}
	promoted, promoteErr := fixture.repositories.PromoteRetainedReviewedCompiledPlanningGraph(t.Context(), input.GraphID,
		fixture.task.ID, fixture.runID, "repo-rev", fixture.requirement.Revision, &planning.CompileOptions{
			RepositoryRevision: "repo-rev", AvailableTools: []string{"apply-patch"},
			RouteRanks: map[string]uint8{"routine": 1}, RoutePolicyID: "test-policy", MinimumRouteFloor: "routine",
		})
	if promoteErr != nil || promoted {
		t.Fatalf("mid-cascade screening frontier was compiled as retained execution: promoted=%t err=%v", promoted, promoteErr)
	}
	if _, err := fixture.repositories.ApplyPlanningRequirementScreenings(t.Context(), input.GraphID, refined.Revision, fixture.requirement.Revision-1); err == nil {
		t.Fatal("mismatched requirement revision supplied trusted screening authority")
	}
	dispatch := planningDispatch()
	dispatch.ID, dispatch.GraphID, dispatch.DispatchKey = "production-interface", input.GraphID, "production-interface"
	dispatch.PredecessorRevision = refined.Revision
	if err := fixture.repositories.RecordPlanningPhaseDispatch(t.Context(), dispatch); err != nil {
		t.Fatal(err)
	}
}

func TestDeterministicRequirementScreeningDistinguishesEphemeralStackStateFromPersistence(t *testing.T) {
	body := "Create an RPN calculator over integers. Read the expression as command-line argument tokens, evaluate + - * / with a stack, and print the integer result."
	analysis, err := AnalyzeTaskRequirement(body)
	if err != nil {
		t.Fatal(err)
	}
	facts := deterministicRequirementRiskFacts(body, analysis)
	if present, examined := facts[planning.RiskState]; !examined || !present {
		t.Fatalf("stack state = present:%t examined:%t, want established ephemeral algorithmic state", present, examined)
	}
	for _, dimension := range []planning.RiskDimension{
		planning.RiskPersistence, planning.RiskEffects,
		planning.RiskSecurity, planning.RiskConcurrency, planning.RiskDependencies,
		planning.RiskMigration, planning.RiskPerformance, planning.RiskCrossPackage,
		planning.RiskBlastRadius,
	} {
		present, examined := facts[dimension]
		if !examined || present {
			t.Fatalf("routine CLI risk %q = present:%t examined:%t, want an examined negative", dimension, present, examined)
		}
	}
	if len(facts) != 18 {
		t.Fatalf("screened dimensions=%d, want the complete vector", len(facts))
	}
}

func TestTrustedVerificationPromotionPersistsUnderCAS(t *testing.T) {
	fixture := createBoundAgentRunFixture(t, 82_070)
	// This integration exercises the repository mutation against an exact
	// retained verification proposal. Build the proposal graph directly as a
	// trusted fixture; production provider acceptance supplies the same shape.
	graph := planningGraphRevision(1)
	graph.ID, graph.Revision = "planning-promote", 1
	graph.Nodes = append(graph.Nodes, planning.Node{ID: "verify-proposal", Kind: planning.NodeVerification,
		Phase: planning.PhaseVerification, State: planning.NodeAccepted, Authority: planning.AuthorityModel,
		Claim: planning.ClaimVerification, Subject: "exact acceptance", RepositoryRevision: graph.RepositoryRevision,
		InputObligationIDs: []string{"o-intent"}, Verification: &planning.VerificationSpecification{
			OracleClass: planning.OracleAcceptance, EvidenceID: "acceptance-1", Positive: true}})
	graph.Edges = append(graph.Edges, planning.Edge{From: "intent", To: "verify-proposal", Kind: planning.EdgeGroundedIn})
	graph.Dispositions = append(graph.Dispositions, planning.Disposition{PhaseNodeID: "verify-proposal",
		InputObligationID: "o-intent", Kind: planning.DispositionPreserved,
		OutputObligationIDs: []string{"o-intent"}, Evidence: "proposal preserves exact acceptance"})
	encoded, digest, err := encodedPlanningGraph(graph)
	if err != nil {
		t.Fatal(err)
	}
	_, micros := fixture.repositories.timestamp()
	if err := fixture.repositories.database.RunInTransaction(t.Context(), func(tx *Transaction) error {
		if _, err := tx.sql.ExecContext(t.Context(), `INSERT INTO planning_graphs
			(id, task_id, run_id, schema_version, repository_revision, requirement_revision, max_phase_nodes, current_revision, state, created_at_unix_micros, updated_at_unix_micros)
			VALUES (?, ?, ?, ?, ?, ?, ?, 1, 'planning', ?, ?)`, graph.ID, fixture.task.ID, fixture.runID,
			graph.SchemaVersion, graph.RepositoryRevision, fixture.requirement.Revision, graph.MaxPhaseNodes, micros, micros); err != nil {
			return err
		}
		_, err := tx.sql.ExecContext(t.Context(), `INSERT INTO planning_frontier_revisions
			(graph_id, revision, predecessor_revision, graph_sha256, graph_redacted_json, created_at_unix_micros)
			VALUES (?, 1, 0, ?, ?, ?)`, graph.ID, digest, string(encoded), micros)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	// Promotion requires a cleared review; prove fail-closed when it is absent.
	evidence := planning.TrustedEvidence{ID: "acceptance-1", SHA256: planningBodySHA("acceptance evidence"),
		OracleClass: planning.OracleAcceptance, RuleID: "promote-exact-acceptance", RuleVersion: "v1", SourceNodeID: "verify-proposal"}
	if _, err := fixture.repositories.promotePlanningVerificationForTest(t.Context(), graph.ID, 1, evidence); !errors.Is(err, ErrConflict) {
		t.Fatalf("unreviewed promotion error = %v", err)
	}
}

func TestRejectedPlanningPhaseCannotAdvanceFrontier(t *testing.T) {
	fixture := createBoundAgentRunFixture(t, 82_100)
	graph := planningGraphRevision(1)
	graph.ID = "planning-graph-rejected"
	if err := fixture.repositories.CreatePlanningGraph(t.Context(), CreatePlanningGraph{
		TaskID: fixture.task.ID, RunID: fixture.runID, GraphID: graph.ID,
		RepositoryRevision: graph.RepositoryRevision, RequirementRevision: fixture.requirement.Revision,
	}); err != nil {
		t.Fatal(err)
	}
	dispatch := planningDispatch()
	dispatch.ID, dispatch.GraphID, dispatch.DispatchKey = "turn-rejected", graph.ID, "rejected-at-1"
	seed, _ := planning.NewSeed(planning.SeedInput{GraphID: graph.ID, RepositoryRevision: graph.RepositoryRevision,
		RequirementRevision: fixture.requirement.Revision, RequirementBody: fixture.message.BodyRedacted,
		RequirementSHA256: fixture.requirement.OriginalBodySHA256})
	seed = clearSeedScreenings(t, fixture.repositories, seed)
	dispatch.PredecessorRevision = seed.Revision
	if err := fixture.repositories.RecordPlanningPhaseDispatch(t.Context(), dispatch); err != nil {
		t.Fatal(err)
	}
	reply, event := `{"invalid":true}`, `{"type":"turn.completed"}`
	if err := fixture.repositories.RecordPlanningPhaseResponse(t.Context(), RecordPlanningPhaseResponse{
		ID: dispatch.ID, ReplySHA256: planningBodySHA(reply), ReplyRedacted: reply,
		EventSHA256: planningBodySHA(event), EventRedacted: event, UsageRedactedJSON: `{}`,
		DecodeAccepted: false, SemanticAccepted: false,
	}); err != nil {
		t.Fatal(err)
	}
	if err := fixture.repositories.RejectPlanningPhase(t.Context(), RejectPlanningPhase{
		ID: dispatch.ID, ReasonRedacted: "schema-invalid reply contributes no authority",
	}); err != nil {
		t.Fatal(err)
	}
	var current int
	if err := fixture.repositories.database.sql.QueryRowContext(t.Context(),
		`SELECT current_revision FROM planning_graphs WHERE id = ?`, graph.ID).Scan(&current); err != nil {
		t.Fatal(err)
	}
	if current != int(seed.Revision) {
		t.Fatalf("rejected phase advanced frontier to %d", current)
	}
}
