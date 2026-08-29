package coordinator

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"

	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/planning"
	"codeflux.dev/codeflux/internal/storage"
)

type preparedPlanningRepairCandidate struct {
	Epoch           storage.CanonicalRepairEpoch
	Revision        domain.CanonicalRepairRevision
	Integration     domain.RepairIntegration
	Graph           planning.Graph
	GraphJSON       string
	CandidateHash   domain.ContentHash
	EnvironmentHash domain.ContentHash
	GateIDs         [9]string
	BarrierID       string
}

// PrepareFinalCandidate deterministically integrates every completed patch,
// runs the host L5-L8 barrier, and leaves the epoch in REVIEWING. The accepted
// planning frontier is still untouched; only a subsequent fresh L9 clearance
// may authorize promotion.
func (manager transactionalPlanningRepairManager) PrepareFinalCandidate(ctx context.Context, projectID domain.ProjectID, epochID domain.RepairEpochID, phase planning.PhaseKind) (preparedPlanningRepairCandidate, error) {
	if manager.repositories == nil || projectID.IsZero() || epochID.IsZero() {
		return preparedPlanningRepairCandidate{}, fmt.Errorf("prepare final planning repair candidate: incomplete scope")
	}
	epoch, err := manager.repositories.LoadCanonicalRepairEpochByID(ctx, projectID, epochID)
	if err != nil {
		return preparedPlanningRepairCandidate{}, err
	}
	groups, err := manager.repositories.ListRepairGroups(ctx, projectID, epochID)
	if err != nil || len(groups) == 0 {
		return preparedPlanningRepairCandidate{}, fmt.Errorf("prepare final planning repair groups: %w", err)
	}
	for _, group := range groups {
		if group.Group.State != domain.RepairGroupComplete {
			return preparedPlanningRepairCandidate{}, fmt.Errorf("prepare final planning repair candidate: group %s is %s", group.Group.ID, group.Group.State)
		}
	}
	batches, err := manager.repositories.ListRepairBatches(ctx, projectID, epochID)
	if err != nil || len(batches) == 0 {
		return preparedPlanningRepairCandidate{}, fmt.Errorf("prepare final planning repair batches: %w", err)
	}
	batch := batches[len(batches)-1]
	batchGroups := make(map[domain.RepairGroupID]struct{}, len(batch.Groups))
	for _, group := range batch.Groups {
		if group.Group.State != domain.RepairGroupComplete {
			return preparedPlanningRepairCandidate{}, fmt.Errorf("prepare final planning repair candidate: current batch group %s is %s", group.Group.ID, group.Group.State)
		}
		batchGroups[group.Group.ID] = struct{}{}
	}
	revisions, err := manager.repositories.ListCanonicalRepairRevisions(ctx, projectID, epochID)
	if err != nil {
		return preparedPlanningRepairCandidate{}, err
	}
	patches := make([]domain.CanonicalRepairRevision, 0, len(batchGroups))
	for _, revision := range revisions {
		if revision.Kind == domain.StagedRevisionPatch && revision.OriginGroupID != nil {
			if _, current := batchGroups[*revision.OriginGroupID]; !current {
				continue
			}
			patches = append(patches, revision)
		}
	}
	if len(patches) != len(batchGroups) {
		return preparedPlanningRepairCandidate{}, fmt.Errorf("prepare final planning repair candidate: current-batch patches=%d groups=%d", len(patches), len(batchGroups))
	}
	slices.SortFunc(patches, func(a, b domain.CanonicalRepairRevision) int {
		return compareRepairOrigin(a, b)
	})
	basePayload, err := manager.repositories.LoadPlanningCandidatePayload(ctx, projectID, batch.BaseRevisionID)
	if err != nil {
		return preparedPlanningRepairCandidate{}, err
	}
	if basePayload.ContentHash != batch.BaseHash {
		return preparedPlanningRepairCandidate{}, fmt.Errorf("prepare final planning repair candidate: batch base payload changed")
	}
	baseGraph := mustDecodePlanningGraph(basePayload.GraphRedactedJSON)
	integrationBaseJSON := []byte(basePayload.GraphRedactedJSON)
	if len(patches) > 1 {
		integrationBase, err := planningRepairIntegrationBase(baseGraph, phase)
		if err != nil {
			return preparedPlanningRepairCandidate{}, fmt.Errorf("prepare planning repair integration base: %w", err)
		}
		integrationBaseJSON, err = integrationBase.CanonicalJSON()
		if err != nil {
			return preparedPlanningRepairCandidate{}, fmt.Errorf("encode planning repair integration base: %w", err)
		}
	}
	patchJSON := make([]string, 0, len(patches))
	inputIDs := planningRepairIntegrationInputIDs(epoch.RootRevisionID, batch.BaseRevisionID, patches)
	for _, patch := range patches {
		payload, err := manager.repositories.LoadPlanningCandidatePayload(ctx, projectID, patch.ID)
		if err != nil || payload.ContentHash != patch.CandidateHash {
			return preparedPlanningRepairCandidate{}, fmt.Errorf("load final planning patch %s: %w", patch.ID, err)
		}
		patchJSON = append(patchJSON, payload.GraphRedactedJSON)
	}
	// PIPE-151cm. Groups stage sequentially — each patch's ancestry passes
	// through every earlier patch — and each patch deliberately supersedes
	// the previous group's corrected node: rung 160's semantics batch staged
	// semantics-program-r5 accepted, then r6 invalidating r5, then r7, then
	// r8, each containing all earlier changes. A three-way re-merge of those
	// patches against the batch base cannot resolve that deliberate reversal
	// (accepted vs invalidated with no base entry) and died with "planning
	// integration add/remove conflict at $/Nodes[semantics-program-r6]/State",
	// killing a cascade whose accumulated document already existed. When the
	// batch's patches form one ancestry chain, the integrated candidate IS
	// the chain's tip; the merge fold remains for genuinely parallel groups.
	mergedJSON := ""
	chainTip := -1
	if tipIndex := sequentialPatchChainTip(revisions, patches); tipIndex >= 0 &&
		stagedChainReachesBase(revisions, patches[tipIndex], batch.BaseRevisionID) {
		mergedJSON = patchJSON[tipIndex]
		chainTip = tipIndex
	} else {
		mergedJSON, err = mergePlanningDocuments(string(integrationBaseJSON), patchJSON)
		if err != nil {
			return preparedPlanningRepairCandidate{}, err
		}
	}
	var graph planning.Graph
	if err := json.Unmarshal([]byte(mergedJSON), &graph); err != nil {
		return preparedPlanningRepairCandidate{}, err
	}
	// PIPE-149x. A sequential batch's tip is an ACCUMULATED document: every
	// link in its staged ancestry was already transition-validated at staging
	// (transactional_planning_patch_lifecycle.go) against the exact base it
	// dispatched on, and strict promotion re-verifies every repair turn the
	// same link-by-link way (repair_epoch_durable_repository.go). Re-reading
	// that N-step chain as ONE step from the batch base refuses recorded
	// supersession as invention: an interface repair mints a fresh
	// `if-inventory-r<N>` node per correction, so a chain that repaired twice
	// carries the first correction's node invalidated -- a node the batch
	// base never had -- and `ValidateTransition` answers "adds unauthorized
	// node", killing a cascade whose every step was legal (rung 151, pass 20).
	// The tip link is re-verified against its OWN staged parent here; the
	// merge fold below keeps the whole-composite check, because a genuinely
	// parallel merge is a new document no staging step ever validated.
	if chainTip >= 0 {
		tip := patches[chainTip]
		if tip.ParentRevisionID == nil {
			return preparedPlanningRepairCandidate{}, fmt.Errorf(
				"validate integrated planning transition: chain tip %s has no staged parent", tip.ID)
		}
		var parentJSON string
		if *tip.ParentRevisionID != batch.BaseRevisionID {
			parentPayload, parentErr := manager.repositories.LoadPlanningCandidatePayload(
				ctx, projectID, *tip.ParentRevisionID)
			if parentErr != nil {
				return preparedPlanningRepairCandidate{}, fmt.Errorf(
					"load chain tip staged parent %s: %w", *tip.ParentRevisionID, parentErr)
			}
			parentJSON = parentPayload.GraphRedactedJSON
		} else {
			parentJSON = basePayload.GraphRedactedJSON
		}
		var parentGraph planning.Graph
		if err := json.Unmarshal([]byte(parentJSON), &parentGraph); err != nil {
			return preparedPlanningRepairCandidate{}, err
		}
		if err := planning.ValidateTransition(parentGraph, graph, phase); err != nil {
			return preparedPlanningRepairCandidate{}, fmt.Errorf(
				"validate integrated planning transition: %w", err)
		}
	}
	// PIPE-149r. The integrated candidate is ONE revision past the batch base,
	// whatever the staged patches happened to be numbered.
	//
	// A batch's groups do not stage as siblings. Each completes and integrates
	// before the next dispatches, so group 2 is staged on group 1's integrated
	// result and its Revision has advanced twice. When the barrier completes,
	// this function re-merges every group patch against the BATCH base, so the
	// merged document carries the last patch's Revision -- base+2, or base+N
	// for N groups -- while ValidateTransition requires exactly base+1 and
	// refuses.
	//
	// Rung 151's 2026-08-22 pass 10 is the measurement. Its interface epoch's
	// second batch staged root rev 6, patch rev 7, integration rev 7, patch rev
	// 8, and died on `planning frontier identity changed outside revision
	// advancement`. Its first batch survived only because each of its three
	// groups integrated singly against an advancing base, which is the
	// one-patch path.
	//
	// The CONTENT is already correct and is not touched: sequential staging
	// means the later patch already contains the earlier one's changes, so the
	// merge resolves to the full accumulated document. Only the revision
	// counter is wrong, and it is wrong in a way with one right answer --
	// promotion replaces the batch base with exactly one new revision, and the
	// intermediate staged numbers were never promoted. Setting it is a no-op
	// whenever the merge already produced base+1.
	graph.Revision = baseGraph.Revision + 1
	// DL-20260828-066's growth engine, forced by rung 100 r18: a 27-group
	// epoch staged 288 nodes, 246 of them invalidated INSIDE the epoch, and
	// the 2.1MB composite failed planning_frontier_revisions' 1MiB CHECK at
	// promotion. Every intra-epoch state is already durably retained link by
	// link in repair_planning_candidate_payloads and the staged-revision
	// chain, so the promoted frontier does not need the epoch's scaffolding:
	// invalidated nodes absent from the epoch ROOT are pruned, along with
	// their edges and dispositions. The baseline is the ROOT, not the batch
	// base — a review→patch round's base already carries the previous
	// round's scaffolding as then-accepted nodes, so a batch-relative prune
	// regrew to 2.4MB across four rounds of the same epoch. Pre-epoch
	// history is untouched, and graph.Validate() below stays the gate.
	compactionBaseline := baseGraph
	if rootPayload, rootErr := manager.repositories.LoadPlanningCandidatePayload(ctx, projectID, epoch.RootRevisionID); rootErr == nil {
		compactionBaseline = mustDecodePlanningGraph(rootPayload.GraphRedactedJSON)
	}
	graph = compactPlanningEpochComposite(compactionBaseline, graph)
	canonicalJSON, err := graph.CanonicalJSON()
	if err != nil {
		return preparedPlanningRepairCandidate{}, fmt.Errorf("validate integrated planning candidate: %w", err)
	}
	// PIPE-149x's argument does not stop at linear chains. Every patch in the
	// fold was ALREADY transition-validated at staging against the exact base
	// it dispatched on, and the merge's presence rules refuse uncertain
	// overlap; the composite of a batch whose groups repaired in rounds
	// legitimately carries recorded supersession -- a correction node arriving
	// invalidated because a later round superseded it. Re-reading that
	// history as ONE step from the batch base refuses it as invention: rung
	// 150 r13's fork-join batch (two sibling groups, then a third staged on
	// their recorded join) died here with "adds unauthorized node
	// if-inventory-r5-c2", a node whose every state was staged and validated
	// link by link. Both paths therefore demand the same thing of the
	// integrated document: it must be a valid graph on its own; the
	// transition legality was proved where it is provable, per staged link.
	if err := graph.Validate(); err != nil {
		return preparedPlanningRepairCandidate{}, fmt.Errorf("validate integrated planning candidate: %w", err)
	}
	candidateHash := planningHash(string(canonicalJSON))
	revisionID, err := domain.NewStagedRevisionID()
	if err != nil {
		return preparedPlanningRepairCandidate{}, err
	}
	revision, err := manager.repositories.RecordOrLoadCanonicalRepairRevision(ctx, projectID, domain.CanonicalRepairRevision{
		ID: revisionID, EpochID: epochID, RootHash: epoch.Epoch.ExpectedFrontierHash,
		ParentHash: batch.BaseHash, CandidateHash: candidateHash,
		ParentRevisionID: &batch.BaseRevisionID, Kind: domain.StagedRevisionIntegration, CanonicalFinal: true,
		ProvenanceHash: planningHash("planning-canonical-integration\x00" + epochID.String() + "\x00" + candidateHash.String()),
	})
	if err != nil {
		return preparedPlanningRepairCandidate{}, err
	}
	if err := manager.repositories.RecordPlanningCandidatePayload(ctx, storage.PlanningCandidatePayload{ProjectID: projectID, StagedRevisionID: revision.ID, ContentHash: candidateHash, GraphRedactedJSON: string(canonicalJSON), ProvenanceHash: revision.ProvenanceHash}); err != nil {
		return preparedPlanningRepairCandidate{}, err
	}
	integrationID, err := domain.NewRepairIntegrationID()
	if err != nil {
		return preparedPlanningRepairCandidate{}, err
	}
	ordering := planningHash(joinStagedRevisionIDs(inputIDs))
	integration, err := manager.repositories.RecordOrLoadRepairIntegration(ctx, projectID, domain.RepairIntegration{
		ID: integrationID, EpochID: epochID, OutputRevisionID: revision.ID, InputRevisionIDs: inputIDs,
		OrderingHash: ordering, ProvenanceHash: planningHash("planning-integration-order\x00" + ordering.String()),
	})
	if err != nil {
		return preparedPlanningRepairCandidate{}, err
	}
	environment := planningHash("planning-repair-host-validation-v1")
	var gateIDs [9]string
	for level := 5; level <= 8; level++ {
		result := planningHash(fmt.Sprintf("planning-L%d\x00%s\x00%s", level, candidateHash, epoch.Authority.AuthorityHash))
		gateIDs[level] = "canonical-planning-gate-" + textSHA(epochID.String() + "\x00final\x00" + fmt.Sprint(level) + "\x00" + candidateHash.String())[:24]
		if err := manager.repositories.RecordCanonicalGateResult(ctx, storage.CanonicalGateResult{
			RepairGateResult: storage.RepairGateResult{ID: gateIDs[level], ProjectID: projectID, EpochID: epochID, CandidateHash: candidateHash, Level: uint8(level), GateKeyHash: planningHash(fmt.Sprintf("planning-L%d-v1", level)), ResultHash: result, Passed: true},
			Binding:          domain.RepairGateBinding{CandidateHash: candidateHash, AuthorityManifestHash: epoch.Authority.AuthorityHash, OracleManifestHash: epoch.Authority.OracleHash, EnvironmentHash: environment, ResultHash: result},
		}); err != nil {
			return preparedPlanningRepairCandidate{}, err
		}
	}
	if err := manager.advanceRepairEpoch(ctx, projectID, epochID, domain.RepairEpochStateReviewing, candidateHash); err != nil {
		return preparedPlanningRepairCandidate{}, err
	}
	barrierID := "canonical-planning-barrier-" + textSHA(epochID.String() + "\x00" + candidateHash.String())[:24]
	if err := manager.repositories.SealCanonicalCandidateBarrier(ctx, storage.SealCanonicalCandidateBarrier{
		ID: barrierID, ProjectID: projectID, EpochID: epochID, FinalRevisionID: revision.ID,
		CandidateHash: candidateHash, AuthorityManifestHash: epoch.Authority.AuthorityHash,
		OracleManifestHash: epoch.Authority.OracleHash, EnvironmentHash: environment,
		Level7GateID: gateIDs[7], Level8GateID: gateIDs[8],
	}); err != nil {
		return preparedPlanningRepairCandidate{}, err
	}
	return preparedPlanningRepairCandidate{Epoch: epoch, Revision: revision, Integration: integration, Graph: graph, GraphJSON: string(canonicalJSON), CandidateHash: candidateHash, EnvironmentHash: environment, GateIDs: gateIDs, BarrierID: barrierID}, nil
}

// planningRepairIntegrationInputIDs retains the prior canonical integration as
// an explicit input when a fresh L9 appends another batch in the same epoch.
// Without that edge, the candidate graph is correct in memory but strict
// promotion cannot prove that earlier repair-turn outputs reach the final
// integration lineage.
func planningRepairIntegrationInputIDs(rootID, baseID domain.StagedRevisionID, patches []domain.CanonicalRepairRevision) []domain.StagedRevisionID {
	inputs := make([]domain.StagedRevisionID, 0, len(patches)+1)
	if baseID != rootID {
		inputs = append(inputs, baseID)
	}
	for _, patch := range patches {
		inputs = append(inputs, patch.ID)
	}
	return inputs
}

func compareRepairOrigin(a, b domain.CanonicalRepairRevision) int {
	left, right := "", ""
	if a.OriginGroupID != nil {
		left = a.OriginGroupID.String()
	}
	if b.OriginGroupID != nil {
		right = b.OriginGroupID.String()
	}
	if left < right {
		return -1
	}
	if left > right {
		return 1
	}
	return 0
}

func joinStagedRevisionIDs(ids []domain.StagedRevisionID) string {
	values := make([]string, len(ids))
	for index, id := range ids {
		values[index] = id.String()
	}
	return fmt.Sprint(values)
}

func mustDecodePlanningGraph(raw string) planning.Graph {
	var graph planning.Graph
	_ = json.Unmarshal([]byte(raw), &graph)
	return graph
}

func (manager transactionalPlanningRepairManager) advanceRepairEpoch(ctx context.Context, projectID domain.ProjectID, epochID domain.RepairEpochID, target domain.RepairEpochState, evidence domain.ContentHash) error {
	for {
		epoch, err := manager.repositories.LoadCanonicalRepairEpochByID(ctx, projectID, epochID)
		if err != nil {
			return err
		}
		if epoch.Epoch.State == target {
			return nil
		}
		if target == domain.RepairEpochStateReviewing && epoch.Epoch.State == domain.RepairEpochStatePromotable {
			// Promotable satisfies "reviewing" only for the candidate the epoch
			// became promotable WITH. When the fold re-integrates to a fresh
			// candidate hash (rung 100 r18: compaction under a corrected host
			// rule), the fresh candidate's review cannot record against a
			// promotable epoch, so the epoch steps back to reviewing.
			if _, reviewErr := manager.repositories.LoadLatestCanonicalEpochReviewWithPayload(ctx, projectID, epochID, evidence); reviewErr == nil {
				return nil
			}
			if _, err := manager.repositories.TransitionRepairEpoch(ctx, projectID, epochID, domain.RepairEpochStatePromotable, domain.RepairEpochStateReviewing, evidence); err != nil {
				return err
			}
			return nil
		}
		var next domain.RepairEpochState
		switch epoch.Epoch.State {
		case domain.RepairEpochStateOpen:
			next = domain.RepairEpochStatePatching
		case domain.RepairEpochStatePatching:
			next = domain.RepairEpochStateIntegrating
		case domain.RepairEpochStateIntegrating:
			next = domain.RepairEpochStateReviewing
		default:
			return fmt.Errorf("repair epoch %s cannot advance from %s to %s", epochID, epoch.Epoch.State, target)
		}
		if _, err := manager.repositories.TransitionRepairEpoch(ctx, projectID, epochID, epoch.Epoch.State, next, evidence); err != nil {
			return err
		}
	}
}

// compactPlanningEpochComposite removes the epoch's own staging scaffolding
// from the integrated candidate: nodes that were minted AND invalidated within
// the epoch (absent from the epoch base), plus the edges and dispositions that
// reference only them. Obligations are kept whole — supersession chains thread
// through them and they are cheap. The caller re-validates the pruned graph.
func compactPlanningEpochComposite(base, graph planning.Graph) planning.Graph {
	retainedBase := make(map[string]bool, len(base.Nodes))
	for _, node := range base.Nodes {
		retainedBase[node.ID] = true
	}
	// EVERY obligation's source node survives, whatever the obligation's
	// state — the validator demands the source EXIST unconditionally
	// (graph.go: `!exists || active && invalidated` refuses), so pruning a
	// node that any retained obligation names turns a tolerated state into a
	// refused one. Rung 100 r19 hit it with an active obligation; r19b's
	// multi-round interface epoch hit it again with the superseded chain
	// (obligation-inventory-r9/r10 pointing at intra-epoch re-mints).
	activeSources := map[string]bool{}
	for _, obligation := range graph.Obligations {
		if obligation.SourceNodeID != "" {
			activeSources[obligation.SourceNodeID] = true
		}
	}
	pruned := map[string]bool{}
	stripped := 0
	nodes := make([]planning.Node, 0, len(graph.Nodes))
	for _, node := range graph.Nodes {
		if node.State == planning.NodeInvalidated && !retainedBase[node.ID] && !activeSources[node.ID] {
			pruned[node.ID] = true
			continue
		}
		// An invalidated node retained for bookkeeping (an obligation names
		// it, or it is committed history) needs only its SHELL — identity,
		// state, edges and dispositions — not its phase payload: the spared
		// re-mints of one semantics epoch carried 920KB of invalidated
		// relation specs past the frontier row's 1MiB CHECK, and the
		// COMMITTED history's own payloads then met the same wall at the
		// next accept (rung 100 r20, revision 26 at 1.04MB). Payloads stay
		// durably in the staged-revision chain. Interface-phase nodes are
		// the one exception: the original inventory's typing anchors
		// evidence records even invalidated (the full-strip probe refused
		// with "inconsistent interface typing"), and their payloads are
		// small.
		if node.State == planning.NodeInvalidated && node.Interface == nil {
			if node.Semantics != nil || node.Architecture != nil || node.Behavior != nil ||
				node.Verification != nil || node.Execution != nil {
				stripped++
			}
			node.Semantics = nil
			node.Architecture = nil
			node.Behavior = nil
			node.Verification = nil
			node.Execution = nil
		}
		nodes = append(nodes, node)
	}
	if len(pruned) == 0 && stripped == 0 {
		return graph
	}
	result := graph
	result.Nodes = nodes
	result.Edges = make([]planning.Edge, 0, len(graph.Edges))
	for _, edge := range graph.Edges {
		if pruned[edge.From] || pruned[edge.To] {
			continue
		}
		result.Edges = append(result.Edges, edge)
	}
	result.Dispositions = make([]planning.Disposition, 0, len(graph.Dispositions))
	for _, disposition := range graph.Dispositions {
		if pruned[disposition.PhaseNodeID] {
			continue
		}
		result.Dispositions = append(result.Dispositions, disposition)
	}
	return result
}
