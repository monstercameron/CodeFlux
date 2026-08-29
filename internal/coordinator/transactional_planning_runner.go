package coordinator

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	agentloop "codeflux.dev/codeflux/internal/agent"
	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/events"
	"codeflux.dev/codeflux/internal/planning"
	"codeflux.dev/codeflux/internal/providers"
	"codeflux.dev/codeflux/internal/storage"
)

func canonicalPlanningProviderFailureClass(err error) domain.RepairAttemptFailureClass {
	if errors.Is(err, providers.ErrInvalidRequest) {
		return domain.RepairFailureBlocked
	}
	return domain.RepairFailureProvider
}

func (execution *AgentExecution) resumeCanonicalPlanningRepair(
	ctx context.Context,
	scope agentScope,
	runID domain.RunID,
	graphID string,
	requirementRevision uint64,
	prework []agentloop.RepositoryContextItem,
) (string, error, bool) {
	epoch, err := execution.repositories.LoadCurrentCanonicalRepairEpochByGraph(ctx, scope.projectID, graphID)
	if errors.Is(err, storage.ErrNotFound) {
		return "", nil, false
	}
	if err != nil {
		return "", err, true
	}
	if epoch.Epoch.TaskID != scope.taskID || epoch.Epoch.RunID != runID {
		return "", fmt.Errorf("resume canonical planning repair: epoch scope changed"), true
	}
	manager, ok := execution.planningRepairManager.(transactionalPlanningRepairManager)
	if !ok {
		return "", fmt.Errorf("resume canonical planning repair: transactional manager is unavailable"), true
	}
	// Recovery is idempotent: live leases and result-persisted attempts remain
	// untouched, while only expired, abandoned attempts become retryable. Do it
	// before selecting work so restart never dispatches against stale ownership.
	if _, recoverErr := execution.repositories.RecoverRepairEpoch(ctx, scope.projectID, epoch.Epoch.ID); recoverErr != nil {
		return "", recoverErr, true
	}
	if rebaseErr := manager.rebaseCompletedPlanningRepairSuccessors(ctx, scope.projectID, epoch.Epoch.ID); rebaseErr != nil {
		return "", rebaseErr, true
	}

	// A blocked L9 review is sealed with its exact redacted payload before the
	// next batch is compiled. If the process died in between, compile that batch
	// now from durable evidence rather than asking the reviewer again.
	if pending, pendingErr := execution.repositories.LoadPendingBlockedReviewContext(ctx, scope.projectID, epoch.Epoch.ID); pendingErr == nil {
		gateID := "canonical-planning-gate-" + textSHA(epoch.Epoch.ID.String() + "\x00L9\x00" + pending.Review.CandidateHash.String() + "\x00" + pending.Review.ResponseHash.String())[:24]
		if gateErr := execution.repositories.RecordCanonicalGateResult(ctx, storage.CanonicalGateResult{
			RepairGateResult: storage.RepairGateResult{ID: gateID, ProjectID: scope.projectID, EpochID: epoch.Epoch.ID, CandidateHash: pending.Review.CandidateHash, Level: 9, GateKeyHash: planningHash("planning-L9-v1"), ResultHash: pending.Review.ResponseHash, Passed: false, ReviewID: pending.Review.ID},
			Binding:          domain.RepairGateBinding{CandidateHash: pending.Review.CandidateHash, AuthorityManifestHash: epoch.Authority.AuthorityHash, OracleManifestHash: epoch.Authority.OracleHash, EnvironmentHash: planningHash("planning-repair-host-validation-v1"), ResultHash: pending.Review.ResponseHash},
		}); gateErr != nil {
			return "", gateErr, true
		}
		blocked, decodeErr := execution.blockedRepairFromCanonicalReview(ctx, scope.projectID, epoch, pending)
		if decodeErr != nil {
			return "", decodeErr, true
		}
		if _, buildErr := manager.BuildProjection(ctx, planningRepairRequest{ProjectID: scope.projectID, TaskID: scope.taskID, RunID: runID, Blocked: blocked, Memory: prework}); buildErr != nil {
			return "", buildErr, true
		}
	} else if !errors.Is(pendingErr, storage.ErrNotFound) {
		return "", pendingErr, true
	}

	work, workErr := execution.repositories.LoadNextCanonicalRepairWork(ctx, scope.projectID, epoch.Epoch.ID)
	if workErr == nil {
		// A retained dispatched turn has no exactly-once provider replay identity.
		// On an explicit process resume, close that unanswered turn as abandoned,
		// then fail only its owning attempt. The cached planning frontier and every
		// completed batch remain immutable and reusable.
		if work.CurrentAttemptID != nil && len(work.LiveTurnIDs) != 0 {
			recovery, recoveryErr := execution.repositories.LoadRecoverablePlanningTurn(ctx, graphID, scope.taskID, runID, scope.revision, requirementRevision)
			if recoveryErr == nil {
				for _, turnID := range work.LiveTurnIDs {
					if recovery.Turn.ID != turnID {
						continue
					}
					classification := domain.RepairFailureProvider
					evidenceKind := "abandoned-provider-dispatch"
					switch {
					case recovery.State == storage.PlanningRecoveryDispatchedUnsafe:
						reason := "canonical repair provider dispatch abandoned during process recovery; no model response was retained"
						if abandonErr := execution.repositories.AbandonPlanningPhaseDispatch(ctx, storage.RejectPlanningPhase{ID: turnID, ReasonRedacted: reason}); abandonErr != nil {
							return "", abandonErr, true
						}
					case recovery.State == storage.PlanningRecoveryResponded && recovery.Turn.Phase == planning.PhaseExecution && recovery.Turn.TurnSource == "coordinator-derivation":
						// Old execution repairs mechanically regenerated the same plan
						// that the hostile reviewer had rejected. They cannot converge.
						// Retain the response as audit evidence, fail only its attempt,
						// and let the next ordinal use the model-authored repair schema.
						classification = domain.RepairFailurePatchInvalid
						evidenceKind = "obsolete-deterministic-execution-repair"
					default:
						continue
					}
					evidence := planningHash("canonical-repair-" + evidenceKind + "\x00" + epoch.Epoch.ID.String() + "\x00" + work.Group.Group.ID.String() + "\x00" + work.CurrentAttemptID.String() + "\x00" + turnID)
					if failErr := execution.repositories.FailRepairGroupAttempt(ctx, scope.projectID, work.Group.Group.ID, *work.CurrentAttemptID, classification, evidence); failErr != nil {
						return "", failErr, true
					}
					work, workErr = execution.repositories.LoadNextCanonicalRepairWork(ctx, scope.projectID, epoch.Epoch.ID)
					if workErr != nil {
						return "", workErr, true
					}
					break
				}
			}
		}
		// Starting an attempt and recording its planning turn are two durable
		// writes. A process can die between them (for example, while rejecting an
		// oversized prepared prompt). Such an attempt has no provider work to
		// recover and must not be replayed with a newly reconstructed context.
		// Close only that unbound attempt, release its mutation lease atomically,
		// and let the durable scheduler issue the next ordinal against the same
		// cached phase frontier.
		if work.CurrentAttemptID != nil && len(work.LiveTurnIDs) == 0 {
			evidence := planningHash("canonical-repair-unbound-pre-dispatch-attempt\x00" + epoch.Epoch.ID.String() + "\x00" + work.Group.Group.ID.String() + "\x00" + work.CurrentAttemptID.String())
			if failErr := execution.repositories.FailRepairGroupAttempt(ctx, scope.projectID, work.Group.Group.ID, *work.CurrentAttemptID, domain.RepairFailurePatchIncomplete, evidence); failErr != nil {
				return "", failErr, true
			}
			work, workErr = execution.repositories.LoadNextCanonicalRepairWork(ctx, scope.projectID, epoch.Epoch.ID)
			if workErr != nil {
				return "", workErr, true
			}
		}
		blocked, decodeErr := execution.blockedRepairFromCanonicalBatch(ctx, scope.projectID, epoch.Epoch.ID, work.Context)
		if decodeErr != nil {
			return "", decodeErr, true
		}
		projection, projectionErr := manager.BuildProjection(ctx, planningRepairRequest{ProjectID: scope.projectID, TaskID: scope.taskID, RunID: runID, Blocked: blocked, Memory: prework})
		if projectionErr != nil {
			return "", projectionErr, true
		}
		// BuildProjection is the durable scheduler: it may transition a pending
		// or retryable group to ready. Reload after that transition so the
		// group-local attempt ordinal and live-turn set belong to the exact group
		// named by active_group rather than a previously observed pending group.
		work, workErr = execution.repositories.LoadNextCanonicalRepairWork(ctx, scope.projectID, epoch.Epoch.ID)
		if workErr != nil {
			return "", workErr, true
		}
		var scheduled planningRepairDispatchProjection
		if err := json.Unmarshal(projection, &scheduled); err != nil || scheduled.ActiveGroup == nil || scheduled.ActiveGroup.ID != work.Group.Group.ID.String() {
			return "", fmt.Errorf("canonical repair scheduler/loader group mismatch: %w", storage.ErrConflict), true
		}
		binding, bindErr := manager.BindDispatch(ctx, scope.projectID, string(projection), work.NextAttempt)
		if bindErr != nil {
			return "", bindErr, true
		}
		if len(work.LiveTurnIDs) != 0 {
			recovery, recoveryErr := execution.repositories.LoadRecoverablePlanningTurn(ctx, graphID, scope.taskID, runID, scope.revision, requirementRevision)
			if recoveryErr == nil {
				for _, turnID := range work.LiveTurnIDs {
					if recovery.Turn.ID == turnID {
						result, recoverErr := execution.recoverCanonicalPlanningRepairResponse(ctx, scope, binding, recovery.Turn)
						return result, recoverErr, true
					}
				}
			}
		}
		rejectedProjection := ""
		if recovery, recoveryErr := execution.repositories.LoadRecoverablePlanningTurn(ctx, graphID, scope.taskID, runID, scope.revision, requirementRevision); recoveryErr == nil &&
			recovery.State == storage.PlanningRecoveryRejectedRetry && recovery.Turn.RepairReviewID == blocked.ReviewID {
			if evidenceErr := authenticatePlanningTurnEvidence(recovery.Turn); evidenceErr != nil {
				return "", evidenceErr, true
			}
			rejected, rejectedErr := rejectedPlanningTurnProjection(recovery.Turn)
			if rejectedErr != nil {
				return "", rejectedErr, true
			}
			rejectedProjection = string(rejected)
		}
		result, dispatchErr := execution.dispatchCanonicalPlanningRepair(ctx, scope, graphID, blocked, string(projection), rejectedProjection, prework, binding, uint32(work.NextAttempt))
		return result, dispatchErr, true
	}
	if !errors.Is(workErr, storage.ErrNotFound) {
		return "", workErr, true
	}
	latest, latestErr := execution.repositories.LoadLatestRepairBatchContext(ctx, scope.projectID, epoch.Epoch.ID)
	if errors.Is(latestErr, storage.ErrNotFound) && epoch.Epoch.State == domain.RepairEpochStateOpen {
		// The epoch row was durably opened but the process died before its
		// first batch persisted (rung 100 r19b: ensureCanonicalRepairPlan
		// refused mid-write). There is nothing to resume — the ordinary
		// blocked-phase-review path replans the batch against the same open
		// epoch, which RecordOrLoad reuses.
		return "", nil, false
	}
	if latestErr != nil {
		return "", latestErr, true
	}
	phase := planning.PhaseKind(latest.Phase)
	result, finalizeErr := execution.reviewAndPromoteCanonicalPlanningRepair(ctx, scope, manager, epoch.Epoch.ID, phase, canonicalPlanningPhaseSchema(phase), prework)
	return result, finalizeErr, true
}

func (execution *AgentExecution) dispatchCanonicalPlanningRepair(ctx context.Context, scope agentScope, graphID string, blocked storage.BlockedPlanningRepair, projection string, rejectedProjection string, prework []agentloop.RepositoryContextItem, binding planningRepairDispatchBinding, attempt uint32) (string, error) {
	switch blocked.Phase {
	case planning.PhaseInterface:
		return execution.runAdaptivePlanningInterfacePhaseWith(ctx, scope, graphID, binding.BaseGraph, interfaceRunOptions{RepairReviewID: blocked.ReviewID, Attempt: attempt, ReviewProjection: projection, RejectedProjection: rejectedProjection, Prework: prework, RepairBinding: &binding})
	case planning.PhaseSemantics:
		return execution.runAdaptivePlanningSemanticsPhaseWith(ctx, scope, graphID, binding.BaseGraph, semanticsRunOptions{RepairReviewID: blocked.ReviewID, Attempt: attempt, ReviewProjection: projection, RejectedProjection: rejectedProjection, Prework: prework, RepairBinding: &binding})
	case planning.PhaseArchitecture:
		return execution.runAdaptivePlanningArchitecturePhaseWith(ctx, scope, graphID, binding.BaseGraph, architectureRunOptions{RepairReviewID: blocked.ReviewID, Attempt: attempt, ReviewProjection: projection, RejectedProjection: rejectedProjection, Prework: prework, RepairBinding: &binding})
	case planning.PhaseBehavior:
		return execution.runAdaptivePlanningBehaviorRepair(ctx, scope, graphID, binding.BaseGraph, blocked.ReviewID, attempt, binding)
	case planning.PhaseVerification:
		return execution.runAdaptivePlanningVerificationPhaseWith(ctx, scope, graphID, binding.BaseGraph, verificationRunOptions{Attempt: attempt, RepairReviewID: blocked.ReviewID, ReviewProjection: projection, RejectedProjection: rejectedProjection, Prework: prework, RepairBinding: &binding})
	case planning.PhaseExecution:
		return execution.runAdaptivePlanningExecutionPhaseWith(ctx, scope, graphID, binding.BaseGraph, executionRunOptions{Attempt: attempt, RepairReviewID: blocked.ReviewID, ReviewProjection: projection, RejectedProjection: rejectedProjection, Prework: prework, RepairBinding: &binding})
	default:
		return "", fmt.Errorf("canonical planning repair phase %q is not implemented", blocked.Phase)
	}
}

func (execution *AgentExecution) blockedRepairFromCanonicalBatch(ctx context.Context, projectID domain.ProjectID, epochID domain.RepairEpochID, contextValue storage.LoadedOpenRepairBatchContext) (storage.BlockedPlanningRepair, error) {
	var graph planning.Graph
	if err := json.Unmarshal([]byte(contextValue.BaseGraphRedactedJSON), &graph); err != nil || graph.Validate() != nil {
		return storage.BlockedPlanningRepair{}, fmt.Errorf("decode canonical repair batch base: %w", storage.ErrCorrupt)
	}
	routed := make(map[string][]string)
	retained, err := execution.repositories.LoadCanonicalEpochReviewWithPayloadByID(ctx, projectID, epochID, contextValue.SourceReviewID)
	if err == nil {
		var payload struct {
			Answer planningReviewAnswer `json:"answer"`
		}
		if json.Unmarshal([]byte(retained.PayloadRedactedJSON), &payload) != nil || retained.Review.CandidateHash != contextValue.BaseHash {
			return storage.BlockedPlanningRepair{}, fmt.Errorf("authenticate canonical repair batch review payload: %w", storage.ErrCorrupt)
		}
		for _, finding := range payload.Answer.Findings {
			routed[finding.ID] = finding.AffectedArtifactIDs
		}
	} else if !errors.Is(err, storage.ErrNotFound) {
		return storage.BlockedPlanningRepair{}, err
	}
	blocked := storage.BlockedPlanningRepair{Graph: graph, ReviewID: contextValue.SourceReviewID, Phase: planning.PhaseKind(contextValue.Phase), Report: contextValue.ReportRedacted, AuthorizedArtifactIDs: routed, Attempt: 1}
	for _, finding := range contextValue.Findings {
		blocked.Findings = append(blocked.Findings, storage.RecordPlanningHostileReview{FindingID: finding.SourceReviewerFindingID, Severity: "blocker", ArtifactSpanRedacted: finding.ArtifactSpanRedacted, InvariantRedacted: finding.InvariantRedacted, CounterexampleRedacted: finding.CounterexampleRedacted, RegressionRedacted: finding.RegressionRedacted, Disposition: "confirmed", BlocksSuccessors: true})
	}
	return blocked, nil
}

func (execution *AgentExecution) blockedRepairFromCanonicalReview(ctx context.Context, projectID domain.ProjectID, epoch storage.CanonicalRepairEpoch, pending storage.CanonicalEpochReviewWithPayload) (storage.BlockedPlanningRepair, error) {
	var payload struct {
		Phase  planning.PhaseKind   `json:"phase"`
		Answer planningReviewAnswer `json:"answer"`
	}
	if err := json.Unmarshal([]byte(pending.PayloadRedactedJSON), &payload); err != nil {
		return storage.BlockedPlanningRepair{}, err
	}
	revisions, err := execution.repositories.ListCanonicalRepairRevisions(ctx, projectID, epoch.Epoch.ID)
	if err != nil {
		return storage.BlockedPlanningRepair{}, err
	}
	var revisionID domain.StagedRevisionID
	for _, revision := range revisions {
		if revision.Kind == domain.StagedRevisionIntegration && revision.CandidateHash == pending.Review.CandidateHash {
			revisionID = revision.ID
		}
	}
	if revisionID.IsZero() {
		return storage.BlockedPlanningRepair{}, fmt.Errorf("pending canonical review candidate is not retained: %w", storage.ErrCorrupt)
	}
	candidate, err := execution.repositories.LoadPlanningCandidatePayload(ctx, projectID, revisionID)
	if err != nil {
		return storage.BlockedPlanningRepair{}, err
	}
	var graph planning.Graph
	if err := json.Unmarshal([]byte(candidate.GraphRedactedJSON), &graph); err != nil {
		return storage.BlockedPlanningRepair{}, err
	}
	blocked := storage.BlockedPlanningRepair{Graph: graph, ReviewID: pending.Review.ID, Phase: payload.Phase, Report: payload.Answer.Report, AuthorizedArtifactIDs: map[string][]string{}, Attempt: 1}
	for _, finding := range payload.Answer.Findings {
		if finding.Disposition != "confirmed" || (finding.Severity != "blocker" && finding.Severity != "high") {
			continue
		}
		blocked.AuthorizedArtifactIDs[finding.ID] = append([]string(nil), finding.AffectedArtifactIDs...)
		blocked.Findings = append(blocked.Findings, storage.RecordPlanningHostileReview{FindingID: finding.ID, Severity: finding.Severity, ArtifactSpanRedacted: planningReviewRoutedArtifactSpan(finding.ArtifactSpan, finding.AffectedArtifactIDs), InvariantRedacted: finding.Invariant, CounterexampleRedacted: finding.Counterexample, RegressionRedacted: finding.Regression, Disposition: finding.Disposition, BlocksSuccessors: true})
	}
	return blocked, nil
}

func canonicalPlanningPhaseSchema(phase planning.PhaseKind) string {
	switch phase {
	case planning.PhaseInterface:
		return string(interfacePhaseSchema().Schema)
	case planning.PhaseSemantics:
		return string(semanticsPhaseSchema().Schema)
	case planning.PhaseArchitecture:
		return string(architecturePhaseSchema().Schema)
	case planning.PhaseBehavior:
		return `{"kind":"codeflux-deterministic-behavior-derivation","version":1}`
	case planning.PhaseVerification:
		return string(verificationPhaseSchema().Schema)
	case planning.PhaseExecution:
		return `{"kind":"codeflux-deterministic-execution-derivation","version":"v2"}`
	default:
		return `{}`
	}
}

func (execution *AgentExecution) failCanonicalPlanningRepairAttempt(
	ctx context.Context,
	scope agentScope,
	binding *planningRepairDispatchBinding,
	classification domain.RepairAttemptFailureClass,
	cause error,
) error {
	if binding == nil {
		return nil
	}
	evidence := planningHash("canonical-runner-failure\x00" + string(classification) + "\x00" + cause.Error())
	if err := execution.repositories.FailRepairGroupAttempt(ctx, scope.projectID, binding.GroupID, binding.AttemptID, classification, evidence); err != nil {
		return fmt.Errorf("%w; durable repair-attempt failure transition also failed: %v", cause, err)
	}
	return nil
}

func (execution *AgentExecution) bindCanonicalPlanningRepairTurn(
	ctx context.Context,
	scope agentScope,
	binding *planningRepairDispatchBinding,
	turnID string,
) error {
	if binding == nil {
		return nil
	}
	_, err := execution.repositories.BindOrLoadRepairPlanningTurn(ctx, storage.RepairPlanningTurnBinding{
		TurnID: turnID, ProjectID: scope.projectID, EpochID: binding.EpochID,
		GroupID: binding.GroupID, AttemptID: binding.AttemptID, BaseStagedRevisionID: binding.BaseRevisionID,
		ProvenanceHash: canonicalPlanningRepairTurnProvenance(*binding, turnID),
	})
	return err
}

func canonicalPlanningRepairTurnProvenance(binding planningRepairDispatchBinding, turnID string) domain.ContentHash {
	return planningHash("canonical-repair-turn\x00" + turnID + "\x00" + binding.AttemptID.String() + "\x00" + binding.BaseRevisionID.String())
}

// recoverCanonicalPlanningRepairResponse consumes a retained, hash-authenticated
// response without another provider call. The exact staged base comes from the
// canonical attempt binding rather than from the unchanged accepted frontier.
func (execution *AgentExecution) recoverCanonicalPlanningRepairResponse(
	ctx context.Context,
	scope agentScope,
	binding planningRepairDispatchBinding,
	turn storage.PlanningPhaseTurn,
) (string, error) {
	if err := authenticatePlanningTurnEvidence(turn); err != nil {
		return "", err
	}
	base := binding.BaseGraph
	var proposed planning.Graph
	var err error
	switch turn.Phase {
	case planning.PhaseInterface:
		var answer interfacePhaseAnswer
		var shapeCorrections []string
		answer, shapeCorrections, err = applyAtomicInterfaceRepair(base, turn.ReplyRedacted)
		if err == nil && len(shapeCorrections) > 0 {
			execution.say(ctx, scope, events.KindMessageFinal,
				repairShapeCorrectionLine("interface", shapeCorrections))
		}
		if err == nil {
			// The frozen base was normalized before it was accepted. Re-normalizing
			// the complete document here would turn a bounded atomic operation into
			// unrelated host-authored mutations outside the group's lease. The one
			// lease-safe normalization DOES run: entries this repair ADDED to the
			// unresolved list (PIPE-149h touches nothing inherited), because the
			// live dispatch arm runs it and a durable RESUME of the same turn must
			// not reject what the live arm would have dropped.
			answer, _ = normalizeRepairAddedUnresolved(base, answer)
			err = validateInterfaceEvidence(scope.requirement, answer)
		}
		if err == nil {
			proposed, err = applyInterfacePhaseAnswer(base, answer)
		}
	case planning.PhaseSemantics:
		var allowed map[string]bool
		_, allowed, err = semanticsProjection(base)
		if err == nil {
			var answer semanticsPhaseAnswer
			answer, err = decodeSemanticsPhaseAnswer(turn.ReplyRedacted, allowed)
			if err == nil {
				err = validateSemanticsRepairPreservation(base, answer, binding.ProjectionWithContract)
			}
			if err == nil {
				proposed, err = applySemanticsPhaseRepair(base, answer)
			}
		}
	case planning.PhaseArchitecture:
		var allowed map[string]bool
		_, allowed, err = architectureProjection(base)
		if err == nil {
			var answer architecturePhaseAnswer
			answer, err = decodeArchitecturePhaseRepairDelta(turn.ReplyRedacted, allowed)
			if err == nil {
				proposed, err = applyArchitecturePhaseRepair(base, answer)
			}
		}
	case planning.PhaseBehavior:
		repairBase := base
		for index := range repairBase.Nodes {
			if repairBase.Nodes[index].Phase == planning.PhaseBehavior && repairBase.Nodes[index].State == planning.NodeAccepted {
				repairBase.Nodes[index].State = planning.NodeInvalidated
			}
		}
		var prompt, schema, reply, event string
		proposed, prompt, schema, reply, event, err = deterministicBehaviorEvidence(repairBase)
		if err == nil && (turn.ProviderPromptRedacted != prompt || turn.ReplayPromptRedacted != prompt || turn.SchemaRedactedJSON != schema || turn.ReplyRedacted != reply || turn.EventRedacted != event) {
			err = fmt.Errorf("recover canonical behavior repair: retained deterministic evidence changed")
		}
	case planning.PhaseVerification:
		var answer verificationPhaseAnswer
		answer, err = decodeVerificationPhaseAnswer(turn.ReplyRedacted)
		if err == nil {
			proposed, err = applyModelVerificationPhase(base, answer, &binding)
		}
	case planning.PhaseExecution:
		if turn.TurnSource == "coordinator-derivation" {
			proposed, err = applyDeterministicExecutionRepair(base, execution.settings.ModelLadder)
		} else {
			var answer executionPhaseAnswer
			answer, err = decodeExecutionPhaseAnswer(turn.ReplyRedacted)
			if err == nil {
				if !executionUnitAggregateAuthorized(base, binding.AuthorizedArtifactIDs) {
					answer.Units = retainedExecutionUnits(base)
				}
				answer = preserveUnauthorizedExecutionChoiceDecisions(base, answer, binding.AuthorizedArtifactIDs)
				proposed, err = applyModelExecutionPhase(base, answer, execution.settings.ModelLadder, true)
			}
		}
	default:
		err = fmt.Errorf("recover canonical planning repair: unsupported phase %q", turn.Phase)
	}
	if err != nil {
		return "", err
	}
	// Deterministic execution stores the derived execution-node delta, not the
	// entire successor graph. Recreate the same evidence envelope used at first
	// dispatch and authenticate it byte-for-byte before consuming the response.
	// Model-authored execution remains authenticated by its strict decoder and
	// host graph reconstruction above.
	if turn.Phase == planning.PhaseExecution && turn.TurnSource == "coordinator-derivation" {
		version := turn.DerivationRuleVersion
		prompt := "Compile one executable implementation unit from the independently reviewed adaptive planning graph. Own every active obligation, bind every implementation choice to the execution unit and independent verification oracle, and preserve all upstream authority."
		schema := fmt.Sprintf(`{"kind":"codeflux-deterministic-execution-derivation","version":%q}`, version)
		event := fmt.Sprintf(`{"source":"codeflux-coordinator","rule":"execution-from-reviewed-plan-%s"}`, version)
		reply, replyErr := adaptivePlanningExecutionDerivationReply(base, proposed)
		if replyErr != nil || turn.ProviderPromptRedacted != prompt || turn.ReplayPromptRedacted != prompt ||
			turn.SchemaRedactedJSON != schema || turn.EventRedacted != event || turn.ReplyRedacted != reply {
			return "", fmt.Errorf("recover canonical execution repair: retained derivation changed")
		}
	}
	return execution.finishCanonicalPlanningRepairTurn(ctx, scope, binding, turn.ID, turn.Phase, turn.SchemaRedactedJSON, turn.ReplySHA256, proposed)
}

// finishCanonicalPlanningRepairTurn is the only runner exit for a valid
// repair response. It stages the patch under its immutable attempt, waits for
// the whole epoch group barrier, integrates and validates one candidate, runs
// one fresh L9 review, and only then asks storage to atomically promote it.
// Every successful outcome is returned as progress so the legacy per-turn
// review path cannot see or accept an intermediate candidate.
func (execution *AgentExecution) finishCanonicalPlanningRepairTurn(
	ctx context.Context,
	scope agentScope,
	binding planningRepairDispatchBinding,
	turnID string,
	phase planning.PhaseKind,
	phaseSchema string,
	resultSHA256 string,
	proposed planning.Graph,
) (string, error) {
	manager, ok := execution.planningRepairManager.(transactionalPlanningRepairManager)
	if !ok {
		return "", fmt.Errorf("finish canonical planning repair: transactional manager is unavailable")
	}
	staged, err := manager.StagePatch(ctx, scope.projectID, binding, turnID, phase, resultSHA256, proposed)
	if err != nil {
		// PIPE-149g: a lease breach is a bounded, retryable attempt failure,
		// not the end of the cascade. The patch is still refused -- nothing
		// out of scope is staged -- but the group is released and the next
		// attempt is told exactly which artifact it must leave alone.
		if errors.Is(err, errPlanningRepairUnscheduledArtifact) {
			if failErr := execution.failCanonicalPlanningRepairAttempt(
				ctx, scope, &binding, domain.RepairFailureSemantic, err); failErr != nil {
				return "", failErr
			}
			return "", &adaptivePlanningRetryError{report: fmt.Sprintf(
				"Canonical %s repair group %s was refused for writing outside its lease and "+
					"was durably released for a bounded retry: %s. Change only the artifacts "+
					"active_group names; every other artifact is immutable in this group.",
				phase, binding.GroupID, err)}
		}
		// A repair that returns its base unchanged is the same bounded failure
		// shape as a lease breach: the patch is refused, nothing is staged, and
		// the next attempt is told what went wrong. Rung 150 r10 hit this on a
		// semantics repair -- the model echoed the accepted base because the
		// finding targeted a host-derived ordering it could not rewrite -- and
		// the raw error aborted the whole run without even recording an ending.
		// The interface branch already converts this to a rejection before
		// staging; the other phases arrive here.
		if errors.Is(err, errPlanningRepairNoObservableChange) {
			if failErr := execution.failCanonicalPlanningRepairAttempt(
				ctx, scope, &binding, domain.RepairFailureSemantic, err); failErr != nil {
				return "", failErr
			}
			return "", &adaptivePlanningRetryError{report: fmt.Sprintf(
				"Canonical %s repair group %s returned its base unchanged and was durably "+
					"released for a bounded retry: %s. Apply the confirmed findings' exact "+
					"changes to the scheduled artifacts; echoing the base back is not a repair.",
				phase, binding.GroupID, err)}
		}
		return "", err
	}
	groups, err := execution.repositories.ListRepairGroups(ctx, scope.projectID, binding.EpochID)
	if err != nil {
		return "", err
	}
	complete := 0
	for _, group := range groups {
		if group.Group.State == domain.RepairGroupComplete {
			complete++
		}
	}
	if complete != len(groups) {
		return "", &adaptivePlanningRepairProgressError{report: fmt.Sprintf(
			"Canonical repair staged and validated group %s at %s; epoch barrier is %d/%d complete.",
			binding.GroupID, staged.Revision.CandidateHash, complete, len(groups))}
	}
	return execution.reviewAndPromoteCanonicalPlanningRepair(ctx, scope, manager, binding.EpochID, phase, phaseSchema, binding.Memory)
}

func (execution *AgentExecution) reviewAndPromoteCanonicalPlanningRepair(
	ctx context.Context,
	scope agentScope,
	manager transactionalPlanningRepairManager,
	epochID domain.RepairEpochID,
	phase planning.PhaseKind,
	phaseSchema string,
	memory []agentloop.RepositoryContextItem,
) (string, error) {
	prepared, err := manager.PrepareFinalCandidate(ctx, scope.projectID, epochID, phase)
	if err != nil {
		return "", err
	}
	var review canonicalPlanningReviewResult
	retained, retainedErr := execution.repositories.LoadLatestCanonicalEpochReviewWithPayload(ctx, scope.projectID, epochID, prepared.CandidateHash)
	if retainedErr == nil {
		var payload struct {
			Phase  planning.PhaseKind   `json:"phase"`
			Answer planningReviewAnswer `json:"answer"`
		}
		if err := json.Unmarshal([]byte(retained.PayloadRedactedJSON), &payload); err != nil || payload.Phase != phase {
			return "", fmt.Errorf("resume canonical planning review payload: %w", storage.ErrCorrupt)
		}
		review = canonicalPlanningReviewResult{Answer: payload.Answer, ResponseHash: retained.Review.ResponseHash.String(), DimensionsHash: retained.Review.DimensionsHash.String(), FindingsHash: retained.Review.FindingsHash.String(), ReviewerConfigurationHash: retained.Review.ReviewerConfigurationHash.String(), ProvenanceHash: retained.Review.ProvenanceHash.String()}
	} else if errors.Is(retainedErr, storage.ErrNotFound) {
		review, err = execution.reviewCanonicalPlanningCandidate(ctx, scope, prepared, phase, phaseSchema)
		if err != nil {
			return "", err
		}
	} else {
		return "", retainedErr
	}
	turnIDs, err := execution.repositories.ListRepairPlanningTurnIDs(ctx, scope.projectID, epochID)
	if err != nil {
		return "", err
	}
	var compileOptions *planning.CompileOptions
	if phase == planning.PhaseExecution {
		options, optionErr := execution.adaptivePlanningExecutionCompileOptions(prepared.Graph)
		if optionErr != nil {
			return "", optionErr
		}
		compileOptions = &options
	}
	outcome, err := manager.ApplyCanonicalReview(ctx, scope.projectID, prepared, phase, review, turnIDs, compileOptions)
	if err != nil {
		return "", err
	}
	if outcome.Blocked != nil {
		epoch, loadErr := execution.repositories.LoadCanonicalRepairEpochByID(ctx, scope.projectID, epochID)
		if loadErr != nil {
			return "", loadErr
		}
		if _, planErr := manager.BuildProjection(ctx, planningRepairRequest{ProjectID: scope.projectID, TaskID: epoch.Epoch.TaskID, RunID: epoch.Epoch.RunID, Blocked: *outcome.Blocked, Memory: memory}); planErr != nil {
			return "", fmt.Errorf("persist next canonical repair batch: %w", planErr)
		}
		return "", &adaptivePlanningRepairProgressError{report: fmt.Sprintf(
			"Canonical repair candidate %s was retained without frontier mutation; fresh L9 returned %d blocking repair finding(s).",
			prepared.CandidateHash, len(outcome.Blocked.Findings))}
	}
	if !outcome.Promoted {
		return "", fmt.Errorf("canonical repair review produced neither a blocked batch nor promotion")
	}
	return "", &adaptivePlanningRepairProgressError{report: fmt.Sprintf(
		"Canonical repair epoch %s promoted candidate %s atomically after all groups and L0-L9 passed.",
		epochID, prepared.CandidateHash)}
}
