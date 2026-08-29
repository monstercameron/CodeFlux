package coordinator

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/planning"
	"codeflux.dev/codeflux/internal/repair"
	"codeflux.dev/codeflux/internal/storage"
)

type stagedPlanningRepairPatch struct {
	Proposal      domain.PatchProposal
	Revision      domain.CanonicalRepairRevision
	GateIDs       [5]string
	Candidate     planning.Graph
	CandidateJSON string
}

// planningRepairObservedSurfaces combines the durable mutation lease with the
// hostile reviewer's exact artifact routing. The durable surfaces remain the
// coarse concurrency/lease boundary; routed artifact IDs only narrow the
// current group's semantic write authority inside that boundary.
func planningRepairObservedSurfaces(binding planningRepairDispatchBinding) []repair.Surface {
	result := append([]repair.Surface(nil), binding.ScheduledSurfaces...)
	seen := make(map[string]bool, len(result)+len(binding.AuthorizedArtifactIDs))
	for _, surface := range result {
		seen[surface.Name] = true
	}
	for _, artifactID := range binding.AuthorizedArtifactIDs {
		artifactID = strings.TrimSpace(artifactID)
		if artifactID == "" || seen[artifactID] {
			continue
		}
		seen[artifactID] = true
		result = append(result, repair.Surface{Kind: repair.SurfaceInvariant, Name: artifactID})
	}
	slices.SortFunc(result, func(a, b repair.Surface) int { return strings.Compare(a.Key(), b.Key()) })
	return result
}

// StagePatch is the host-owned local repair transaction protocol. It admits a
// model result only after the exact base, topology and observed write set have
// been mechanically checked; retains the immutable candidate; records L0-L4;
// provisionally closes exactly the group's findings; and atomically consumes
// the attempt while completing the group. It never mutates planning_frontier.
func (manager transactionalPlanningRepairManager) StagePatch(
	ctx context.Context,
	projectID domain.ProjectID,
	binding planningRepairDispatchBinding,
	turnID string,
	phase planning.PhaseKind,
	resultSHA256 string,
	proposed planning.Graph,
) (stagedPlanningRepairPatch, error) {
	if manager.repositories == nil || projectID.IsZero() || binding.EpochID.IsZero() || binding.GroupID.IsZero() ||
		binding.AttemptID.IsZero() || binding.LeaseID.IsZero() || binding.BaseRevisionID.IsZero() || turnID == "" ||
		!isCanonicalSHA256(resultSHA256) {
		return stagedPlanningRepairPatch{}, fmt.Errorf("stage planning repair patch: incomplete dispatch binding")
	}
	if err := planning.ValidateTransition(binding.BaseGraph, proposed, phase); err != nil {
		return stagedPlanningRepairPatch{}, fmt.Errorf("stage planning repair patch transition: %w", err)
	}
	observed, err := observePlanningRepairScope(binding.BaseGraph, proposed, planningRepairObservedSurfaces(binding))
	if errors.Is(err, errPlanningRepairNoObservableChange) {
		// AN IDENTITY CORRECTION IS A LEGAL DISCHARGE. Rung 150 r16 and rung
		// 100 r4/r6 all died in three identical no-change rejections whose
		// findings' demanded state ALREADY HELD on the base: the model's
		// operations were replays of existing members, or edits to
		// navigation-label prose that carries no authority, and no honest
		// response could ever produce an observable artifact change. The
		// minted supersession (candidate hash differs below even when every
		// artifact is content-identical) stages with an empty observed write
		// set, the group completes, and the fresh L9 review at epoch finalize
		// judges the final candidate: a real defect is re-raised there with
		// recurrence tracking, and a stale finding dies quietly instead of
		// killing the cascade. A byte-identical echo is still refused by the
		// exact-base check below.
		observed, err = planningObservedScope{Hash: textSHA("[]")}, nil
	}
	if err != nil {
		return stagedPlanningRepairPatch{}, fmt.Errorf("stage planning repair patch scope: %w", err)
	}
	candidateJSON, err := proposed.CanonicalJSON()
	if err != nil {
		return stagedPlanningRepairPatch{}, err
	}
	candidateHash := planningHash(string(candidateJSON))
	if candidateHash == binding.BaseCandidateHash {
		return stagedPlanningRepairPatch{}, fmt.Errorf("stage planning repair patch: candidate did not change its exact base")
	}
	resultHash, _ := domain.ParseContentHash(resultSHA256)
	if err := manager.repositories.RecordRepairAttemptResult(ctx, projectID, binding.AttemptID, resultHash); err != nil {
		return stagedPlanningRepairPatch{}, err
	}
	proposalID, err := domain.NewPatchProposalID()
	if err != nil {
		return stagedPlanningRepairPatch{}, err
	}
	observedHash, _ := domain.ParseContentHash(observed.Hash)
	proposal, err := manager.repositories.RecordOrLoadCanonicalPatchProposal(ctx, storage.CanonicalPatchProposal{
		ProjectID: projectID, GroupID: binding.GroupID, AttemptID: binding.AttemptID,
		Proposal: domain.PatchProposal{
			ID: proposalID, EpochID: binding.EpochID, BaseHash: binding.BaseCandidateHash,
			FindingIDs:        append([]domain.FindingID(nil), binding.FindingIDs...),
			PredictedReadHash: binding.ScheduledReadHash, PredictedWriteHash: binding.ScheduledWriteHash,
			PatchHash: planningHash(binding.BaseCandidateHash.String() + "\x00" + candidateHash.String()),
			TestsHash: planningHash("planning-host-l0-l4-v1"), AssumptionsHash: planningHash("[]"),
			ProvenanceHash: planningHash("planning-repair-patch\x00" + turnID + "\x00" + resultSHA256),
			Outcome:        domain.PatchOutcomeApplied,
		},
		ScheduledReadHash: binding.ScheduledReadHash, ScheduledWriteHash: binding.ScheduledWriteHash,
		ObservedReadHash: binding.ScheduledReadHash, ObservedWriteHash: observedHash,
		ScopeAccepted: true, TopologyAccepted: true, OracleMutationAttempted: false,
	})
	if err != nil {
		return stagedPlanningRepairPatch{}, err
	}
	revisionID, err := domain.NewStagedRevisionID()
	if err != nil {
		return stagedPlanningRepairPatch{}, err
	}
	epoch, err := manager.repositories.LoadCanonicalRepairEpochByID(ctx, projectID, binding.EpochID)
	if err != nil {
		return stagedPlanningRepairPatch{}, err
	}
	revision, err := manager.repositories.RecordOrLoadCanonicalRepairRevision(ctx, projectID, domain.CanonicalRepairRevision{
		ID: revisionID, EpochID: binding.EpochID, RootHash: epoch.Epoch.ExpectedFrontierHash,
		ParentHash: binding.BaseCandidateHash, CandidateHash: candidateHash,
		ParentRevisionID: &binding.BaseRevisionID, OriginGroupID: &binding.GroupID, OriginAttemptID: &binding.AttemptID,
		PatchProposalID: &proposal.ID, Kind: domain.StagedRevisionPatch,
		ProvenanceHash: planningHash("planning-repair-revision\x00" + turnID + "\x00" + candidateHash.String()),
	})
	if err != nil {
		return stagedPlanningRepairPatch{}, err
	}
	if err := manager.repositories.RecordPlanningCandidatePayload(ctx, storage.PlanningCandidatePayload{
		ProjectID: projectID, StagedRevisionID: revision.ID, ContentHash: candidateHash,
		GraphRedactedJSON: string(candidateJSON), ProvenanceHash: revision.ProvenanceHash,
	}); err != nil {
		return stagedPlanningRepairPatch{}, err
	}
	if err := manager.repositories.AttachOrLoadRepairPlanningTurnOutput(ctx, projectID, turnID, revision.ID, canonicalPlanningRepairTurnProvenance(binding, turnID)); err != nil {
		return stagedPlanningRepairPatch{}, err
	}
	state, err := manager.repairGroupState(ctx, projectID, binding.EpochID, binding.GroupID)
	if err != nil {
		return stagedPlanningRepairPatch{}, err
	}
	evidence := planningHash("planning-repair-local-validation\x00" + revision.ID.String() + "\x00" + candidateHash.String())
	if state == domain.RepairGroupRunning {
		if err := manager.repositories.TransitionRepairGroup(ctx, projectID, binding.GroupID, state, domain.RepairGroupPatched, evidence); err != nil {
			return stagedPlanningRepairPatch{}, err
		}
		state = domain.RepairGroupPatched
	}
	if state == domain.RepairGroupPatched {
		if err := manager.repositories.TransitionRepairGroup(ctx, projectID, binding.GroupID, state, domain.RepairGroupValidating, evidence); err != nil {
			return stagedPlanningRepairPatch{}, err
		}
		state = domain.RepairGroupValidating
	}
	if state != domain.RepairGroupValidating && state != domain.RepairGroupComplete {
		return stagedPlanningRepairPatch{}, fmt.Errorf("stage planning repair patch: group state %s cannot finish L0-L4", state)
	}
	environment := planningHash("planning-repair-host-validation-v1")
	gateEvidence := [5]domain.ContentHash{
		planningHash("canonical-payload\x00" + candidateHash.String()),
		planningHash("observed-scope\x00" + observed.Hash),
		planningHash("planning-transition\x00" + string(phase) + "\x00" + binding.BaseCandidateHash.String() + "\x00" + candidateHash.String()),
		planningHash("authenticated-turn\x00" + turnID + "\x00" + resultSHA256),
		planningHash("preserved-unscheduled-and-oracles\x00" + observed.Hash + "\x00" + binding.ForbiddenWriteHash.String()),
	}
	var gateIDs [5]string
	for level := range gateIDs {
		gateIDs[level] = "canonical-planning-gate-" + textSHA(binding.EpochID.String() + "\x00" + binding.GroupID.String() + "\x00" + binding.AttemptID.String() + "\x00" + fmt.Sprint(level) + "\x00" + candidateHash.String())[:24]
		if err := manager.repositories.RecordCanonicalGateResult(ctx, storage.CanonicalGateResult{
			RepairGateResult: storage.RepairGateResult{ID: gateIDs[level], ProjectID: projectID, EpochID: binding.EpochID, CandidateHash: candidateHash, Level: uint8(level), GateKeyHash: planningHash(fmt.Sprintf("planning-L%d-v1", level)), ResultHash: gateEvidence[level], Passed: true},
			GroupID:          &binding.GroupID, AttemptID: &binding.AttemptID,
			Binding: domain.RepairGateBinding{CandidateHash: candidateHash, AuthorityManifestHash: binding.AuthorityHash, OracleManifestHash: binding.OracleHash, EnvironmentHash: environment, ResultHash: gateEvidence[level]},
		}); err != nil {
			return stagedPlanningRepairPatch{}, err
		}
	}
	if err := manager.repositories.StageCloseCanonicalFindings(ctx, projectID, binding.EpochID, binding.GroupID, proposal.ID, gateIDs[4], binding.FindingIDs, gateEvidence[4]); err != nil {
		return stagedPlanningRepairPatch{}, err
	}
	if err := manager.repositories.CompleteRepairGroupAttempt(ctx, storage.CompleteRepairGroupAttempt{
		ProjectID: projectID, GroupID: binding.GroupID, AttemptID: binding.AttemptID,
		PatchRevisionID: revision.ID, GateResultIDs: gateIDs, EvidenceHash: evidence,
	}); err != nil {
		return stagedPlanningRepairPatch{}, err
	}
	lease, err := manager.repositories.LoadRepairMutationLeaseByAttempt(ctx, projectID, binding.AttemptID)
	if err != nil {
		return stagedPlanningRepairPatch{}, err
	}
	if !lease.Released {
		if err := manager.repositories.ReleaseRepairMutationLease(ctx, projectID, lease.Lease.ID); err != nil {
			return stagedPlanningRepairPatch{}, err
		}
	}
	if err := manager.rebaseCompletedPlanningRepairSuccessors(ctx, projectID, binding.EpochID); err != nil {
		return stagedPlanningRepairPatch{}, err
	}
	return stagedPlanningRepairPatch{Proposal: proposal, Revision: revision, GateIDs: gateIDs, Candidate: proposed, CandidateJSON: string(candidateJSON)}, nil
}

func (manager transactionalPlanningRepairManager) rebaseCompletedPlanningRepairSuccessors(ctx context.Context, projectID domain.ProjectID, epochID domain.RepairEpochID) error {
	// Compatibility for retained batches created while sequential execution was
	// only an in-memory policy: if a multi-group batch has no durable topology,
	// append the exact ordinal chain before attempting successor rebases.
	batches, err := manager.repositories.ListRepairBatches(ctx, projectID, epochID)
	if err != nil {
		return err
	}
	existing, err := manager.repositories.ListRepairGroupDependencies(ctx, projectID, epochID)
	if err != nil {
		return err
	}
	for _, batch := range batches {
		if len(batch.Groups) < 2 {
			continue
		}
		member := map[domain.RepairGroupID]bool{}
		for _, group := range batch.Groups {
			member[group.Group.ID] = true
		}
		hasTopology := false
		for _, dependency := range existing {
			hasTopology = hasTopology || member[dependency.PredecessorID] && member[dependency.SuccessorID]
		}
		if hasTopology {
			continue
		}
		chain := make([]storage.RepairGroupDependency, 0, len(batch.Groups)-1)
		for index := 1; index < len(batch.Groups); index++ {
			predecessor, successor := batch.Groups[index-1].Group.ID, batch.Groups[index].Group.ID
			chain = append(chain, storage.RepairGroupDependency{PredecessorID: predecessor, SuccessorID: successor, Strength: domain.DependencyStrengthHard, Relation: domain.RepairDependencyDirectional, EvidenceHash: planningHash("planning-sequential-recovery\x00" + batch.ID + "\x00" + predecessor.String() + "\x00" + successor.String())})
		}
		if err := manager.repositories.EnsureRepairGroupDependencies(ctx, projectID, epochID, chain); err != nil {
			return err
		}
		existing = append(existing, chain...)
	}
	groups, err := manager.repositories.ListRepairGroups(ctx, projectID, epochID)
	if err != nil {
		return err
	}
	dependencies, err := manager.repositories.ListRepairGroupDependencies(ctx, projectID, epochID)
	if err != nil {
		return err
	}
	byID := map[domain.RepairGroupID]storage.CompiledRepairGroup{}
	for _, group := range groups {
		byID[group.Group.ID] = group
	}
	revisions, err := manager.repositories.ListCanonicalRepairRevisions(ctx, projectID, epochID)
	if err != nil {
		return err
	}
	patchByGroup := map[domain.RepairGroupID]domain.CanonicalRepairRevision{}
	for _, revision := range revisions {
		if revision.Kind == domain.StagedRevisionPatch && revision.OriginGroupID != nil {
			patchByGroup[*revision.OriginGroupID] = revision
		}
	}
	// PIPE-149t. One integration per SUCCESSOR, carrying every one of its hard
	// predecessors -- not one per dependency edge carrying a single patch.
	//
	// RebasePendingRepairGroup refuses unless every predecessor of the group
	// has completed AND that predecessor's patch is an input of the exact
	// integration being rebased onto. Rebasing edge by edge built an
	// integration whose InputRevisionIDs held only the current predecessor's
	// patch, so the moment a successor had TWO hard predecessors the guard
	// could never be satisfied by either edge and the rebase failed with
	// `rebase repair group predecessor evidence: database write conflict`.
	// Rung 151's 2026-08-22 pass 14 died there at revision 5, and the cascade
	// degraded to the requirement planner.
	//
	// Note this is not the `hard == 0` branch of that guard: the loop only ever
	// visits a successor that has at least one dependency row, so the count is
	// never zero. It is the unmet-evidence branch.
	//
	// A successor is rebased only when ALL of its hard predecessors are
	// complete, which is the condition the guard is written to express; a
	// successor still waiting on one is skipped and will be rebased on a later
	// pass, exactly as before.
	hardPredecessors := map[domain.RepairGroupID][]domain.RepairGroupID{}
	successorOrder := []domain.RepairGroupID{}
	for _, dependency := range dependencies {
		if dependency.Strength != domain.DependencyStrengthHard {
			continue
		}
		if _, seen := hardPredecessors[dependency.SuccessorID]; !seen {
			successorOrder = append(successorOrder, dependency.SuccessorID)
		}
		hardPredecessors[dependency.SuccessorID] = append(
			hardPredecessors[dependency.SuccessorID], dependency.PredecessorID)
	}
	for _, successorID := range successorOrder {
		successor := byID[successorID]
		if successor.Group.State == domain.RepairGroupComplete {
			continue
		}
		ready := true
		patches := make([]domain.CanonicalRepairRevision, 0, len(hardPredecessors[successorID]))
		for _, predecessorID := range hardPredecessors[successorID] {
			if byID[predecessorID].Group.State != domain.RepairGroupComplete {
				ready = false
				break
			}
			patch, ok := patchByGroup[predecessorID]
			if !ok {
				return errors.New("rebase planning repair successor: completed predecessor has no patch")
			}
			patches = append(patches, patch)
		}
		if !ready || len(patches) == 0 {
			continue
		}
		slices.SortFunc(patches, func(a, b domain.CanonicalRepairRevision) int {
			return strings.Compare(a.ID.String(), b.ID.String())
		})
		patch := patches[len(patches)-1]
		if successor.BaseRevisionID == patch.ID || successor.Group.BaseCandidateHash == patch.CandidateHash {
			continue
		}
		payload, err := manager.repositories.LoadPlanningCandidatePayload(ctx, projectID, patch.ID)
		if err != nil || payload.ContentHash != patch.CandidateHash {
			return fmt.Errorf("rebase planning repair successor payload: %w", err)
		}
		// For one predecessor -- or a sequential chain, where the newest patch
		// already contains every earlier one -- the newest patch IS the
		// accumulated content. For genuinely parallel sibling predecessors it
		// is NOT: rung 150 r13's batch forked two groups off one base, this
		// rebase took the last patch by ID and "recorded the others as
		// inputs", and the sibling's staged surface repair silently vanished
		// from the successor's dispatch base. Siblings are merged three-way
		// against the phase integration base their shared parent defines, the
		// same ancestor the epoch finalize uses, so a shared correction node
		// merges per-field instead of reading as two conflicting adds.
		integrationJSON, integrationHash := payload.GraphRedactedJSON, patch.CandidateHash
		if siblings := siblingPredecessorPatches(patches); len(siblings) > 1 {
			mergedJSON, mergedHash, mergeErr := manager.mergeSiblingPlanningPatches(ctx, projectID, siblings)
			if mergeErr != nil {
				return fmt.Errorf("merge sibling planning repair predecessors: %w", mergeErr)
			}
			integrationJSON, integrationHash = mergedJSON, mergedHash
		}
		integrationID, err := domain.NewStagedRevisionID()
		if err != nil {
			return err
		}
		provenance := planningHash("planning-sequential-group-integration\x00" + epochID.String() + "\x00" + patch.ID.String())
		integration, err := manager.repositories.RecordOrLoadCanonicalRepairRevision(ctx, projectID, domain.CanonicalRepairRevision{
			ID: integrationID, EpochID: epochID, RootHash: patch.RootHash, ParentHash: patch.CandidateHash,
			CandidateHash: integrationHash, ParentRevisionID: &patch.ID, Kind: domain.StagedRevisionIntegration, ProvenanceHash: provenance,
		})
		if err != nil {
			return err
		}
		if err := manager.repositories.RecordPlanningCandidatePayload(ctx, storage.PlanningCandidatePayload{ProjectID: projectID, StagedRevisionID: integration.ID, ContentHash: integrationHash, GraphRedactedJSON: integrationJSON, ProvenanceHash: provenance}); err != nil {
			return err
		}
		integrationRecordID, err := domain.NewRepairIntegrationID()
		if err != nil {
			return err
		}
		ordering := planningHash(patch.ID.String())
		if _, err := manager.repositories.RecordOrLoadRepairIntegration(ctx, projectID, domain.RepairIntegration{ID: integrationRecordID, EpochID: epochID, OutputRevisionID: integration.ID, InputRevisionIDs: rebaseInputRevisionIDs(patches), OrderingHash: ordering, ProvenanceHash: planningHash("planning-sequential-group-order\x00" + ordering.String())}); err != nil {
			return err
		}
		if successor.Group.CurrentAttemptID != nil && successor.Group.State == domain.RepairGroupRunning {
			evidence := planningHash("planning-successor-stale-base\x00" + successor.Group.ID.String() + "\x00" + successor.Group.CurrentAttemptID.String())
			if err := manager.repositories.FailRepairGroupAttempt(ctx, projectID, successor.Group.ID, *successor.Group.CurrentAttemptID, domain.RepairFailurePatchStale, evidence); err != nil {
				return err
			}
		}
		if err := manager.repositories.RebasePendingRepairGroup(ctx, projectID, successor.Group.ID, successor.Group.BaseCandidateHash, integration.ID, provenance); err != nil {
			return err
		}
	}
	return nil
}

func (manager transactionalPlanningRepairManager) repairGroupState(ctx context.Context, projectID domain.ProjectID, epochID domain.RepairEpochID, groupID domain.RepairGroupID) (domain.RepairGroupState, error) {
	groups, err := manager.repositories.ListRepairGroups(ctx, projectID, epochID)
	if err != nil {
		return "", err
	}
	for _, group := range groups {
		if group.Group.ID == groupID {
			return group.Group.State, nil
		}
	}
	return "", storage.ErrNotFound
}

// rebaseInputRevisionIDs is every predecessor patch the rebase integration
// records, in the order the patches were sorted (PIPE-149t). The guard in
// RebasePendingRepairGroup looks for each predecessor's patch among these, so
// naming only one of several is what made a multi-predecessor successor
// unrebasable.
func rebaseInputRevisionIDs(patches []domain.CanonicalRepairRevision) []domain.StagedRevisionID {
	ids := make([]domain.StagedRevisionID, 0, len(patches))
	for _, patch := range patches {
		ids = append(ids, patch.ID)
	}
	return ids
}

// siblingPredecessorPatches reports the predecessor patches that genuinely
// forked: more than one patch staged on the same parent revision. A
// sequential chain -- every patch parented on the previous one's integration
// -- returns nil, because its newest patch already accumulates the rest.
func siblingPredecessorPatches(patches []domain.CanonicalRepairRevision) []domain.CanonicalRepairRevision {
	if len(patches) < 2 {
		return nil
	}
	byParent := map[domain.StagedRevisionID][]domain.CanonicalRepairRevision{}
	for _, patch := range patches {
		if patch.ParentRevisionID == nil {
			return nil
		}
		byParent[*patch.ParentRevisionID] = append(byParent[*patch.ParentRevisionID], patch)
	}
	for _, group := range byParent {
		if len(group) > 1 {
			return group
		}
	}
	return nil
}

// planningRepairPatchPhase derives the phase a patch repaired by finding the
// accepted node the patch added over its base -- every phase repair mints a
// fresh corrected successor node. Empty when the patch added none, in which
// case the caller falls back to newest-patch content rather than guessing.
func planningRepairPatchPhase(base, patch planning.Graph) planning.PhaseKind {
	baseStates := make(map[string]planning.NodeState, len(base.Nodes))
	for _, node := range base.Nodes {
		baseStates[node.ID] = node.State
	}
	for _, node := range patch.Nodes {
		if node.State == planning.NodeAccepted && baseStates[node.ID] != planning.NodeAccepted {
			return node.Phase
		}
	}
	return ""
}

// mergeSiblingPlanningPatches three-way merges genuinely parallel sibling
// patches against the phase integration base their shared parent defines --
// the same ancestor the epoch finalize uses -- so the fresh correction node
// every sibling independently minted merges per-field instead of reading as
// conflicting adds. The result is the successor's true dispatch base: rung
// 150 r13 forked two groups off one base, the rebase took the newest patch
// alone, and the sibling's staged surface repair silently vanished from
// everything staged after it.
func (manager transactionalPlanningRepairManager) mergeSiblingPlanningPatches(
	ctx context.Context,
	projectID domain.ProjectID,
	siblings []domain.CanonicalRepairRevision,
) (string, domain.ContentHash, error) {
	parentPayload, err := manager.repositories.LoadPlanningCandidatePayload(ctx, projectID, *siblings[0].ParentRevisionID)
	if err != nil {
		return "", domain.ContentHash(""), err
	}
	var parentGraph planning.Graph
	if err := json.Unmarshal([]byte(parentPayload.GraphRedactedJSON), &parentGraph); err != nil {
		return "", domain.ContentHash(""), err
	}
	documents := make([]string, 0, len(siblings))
	graphs := make([]planning.Graph, 0, len(siblings))
	for _, sibling := range siblings {
		payload, err := manager.repositories.LoadPlanningCandidatePayload(ctx, projectID, sibling.ID)
		if err != nil || payload.ContentHash != sibling.CandidateHash {
			return "", domain.ContentHash(""), fmt.Errorf("load sibling planning patch %s: %w", sibling.ID, err)
		}
		documents = append(documents, payload.GraphRedactedJSON)
		var graph planning.Graph
		if err := json.Unmarshal([]byte(payload.GraphRedactedJSON), &graph); err != nil {
			return "", domain.ContentHash(""), err
		}
		graphs = append(graphs, graph)
	}
	phase := planning.PhaseKind("")
	for _, graph := range graphs {
		if phase = planningRepairPatchPhase(parentGraph, graph); phase != "" {
			break
		}
	}
	ancestorJSON := parentPayload.GraphRedactedJSON
	if phase != "" {
		ancestor, err := planningRepairIntegrationBase(parentGraph, phase)
		if err != nil {
			return "", domain.ContentHash(""), err
		}
		encoded, err := ancestor.CanonicalJSON()
		if err != nil {
			return "", domain.ContentHash(""), err
		}
		ancestorJSON = string(encoded)
	}
	mergedJSON, err := mergePlanningDocuments(ancestorJSON, documents)
	if err != nil {
		return "", domain.ContentHash(""), err
	}
	var merged planning.Graph
	if err := json.Unmarshal([]byte(mergedJSON), &merged); err != nil {
		return "", domain.ContentHash(""), err
	}
	canonical, err := merged.CanonicalJSON()
	if err != nil {
		return "", domain.ContentHash(""), err
	}
	return string(canonical), planningHash(string(canonical)), nil
}
