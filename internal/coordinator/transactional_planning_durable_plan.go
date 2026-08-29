package coordinator

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/repair"
	"codeflux.dev/codeflux/internal/storage"
)

func canonicalSurfaceKind(kind repair.SurfaceKind) (domain.CanonicalSurfaceKind, error) {
	switch kind {
	case repair.SurfaceFile:
		return domain.CanonicalSurfaceFile, nil
	case repair.SurfacePackage:
		return domain.CanonicalSurfacePackage, nil
	case repair.SurfaceSymbol:
		return domain.CanonicalSurfaceSymbol, nil
	case repair.SurfaceType:
		return domain.CanonicalSurfaceType, nil
	case repair.SurfaceAPI:
		return domain.CanonicalSurfaceAPI, nil
	case repair.SurfaceSchema:
		return domain.CanonicalSurfaceSchema, nil
	case repair.SurfaceTable:
		return domain.CanonicalSurfaceTable, nil
	case repair.SurfaceColumn:
		return domain.CanonicalSurfaceColumn, nil
	case repair.SurfaceStateKey:
		return domain.CanonicalSurfaceState, nil
	case repair.SurfaceConfigKey:
		return domain.CanonicalSurfaceConfig, nil
	case repair.SurfaceDependency:
		return domain.CanonicalSurfaceDependency, nil
	case repair.SurfaceInvariant:
		return domain.CanonicalSurfaceInvariant, nil
	case repair.SurfaceOracle:
		return domain.CanonicalSurfaceOracle, nil
	default:
		return "", fmt.Errorf("unsupported canonical planning surface kind %q", kind)
	}
}

func planningHash(raw string) domain.ContentHash {
	value, _ := domain.ParseContentHash(textSHA(raw))
	return value
}

func surfaceManifestHash(ids []domain.CanonicalSurfaceID) domain.ContentHash {
	unique := make(map[string]struct{}, len(ids))
	for _, id := range ids {
		unique[id.String()] = struct{}{}
	}
	values := make([]string, 0, len(unique))
	for id := range unique {
		values = append(values, id)
	}
	slices.Sort(values)
	return planningHash(strings.Join(values, "\n"))
}

func stablePlanningGroupHash(reviewID string, findingIDs []string) domain.ContentHash {
	ids := append([]string(nil), findingIDs...)
	slices.Sort(ids)
	return planningHash("review=" + reviewID + "\nfindings=" + strings.Join(ids, "\n"))
}

// serializePlanningRepairPlan turns the canonical bootstrap's single-worker
// policy into durable topology. A scheduler concurrency limit alone is not a
// dependency: without an edge, a later group retains the epoch root as its
// base and can clobber a completed predecessor when it is eventually run.
func serializePlanningRepairPlan(plan repair.RepairPlan) repair.RepairPlan {
	result := repair.RepairPlan{Groups: append([]repair.PatchGroup(nil), plan.Groups...)}
	selected := map[string]bool{}
	order := make([]string, 0, len(result.Groups))
	for len(order) < len(result.Groups) {
		ready := make([]repair.PatchGroup, 0)
		for _, group := range result.Groups {
			if selected[group.ID] {
				continue
			}
			available := true
			for _, dependency := range group.DependsOn {
				available = available && selected[dependency]
			}
			if available {
				ready = append(ready, group)
			}
		}
		if len(ready) == 0 {
			return plan // CompileRepairPlan already rejects cycles; fail closed upstream.
		}
		slices.SortFunc(ready, func(a, b repair.PatchGroup) int {
			if a.Weight != b.Weight {
				return b.Weight - a.Weight
			}
			return strings.Compare(a.ID, b.ID)
		})
		selected[ready[0].ID] = true
		order = append(order, ready[0].ID)
	}
	byID := map[string]int{}
	for index := range result.Groups {
		result.Groups[index].DependsOn = append([]string(nil), result.Groups[index].DependsOn...)
		byID[result.Groups[index].ID] = index
	}
	for index := 1; index < len(order); index++ {
		group := &result.Groups[byID[order[index]]]
		if !slices.Contains(group.DependsOn, order[index-1]) {
			group.DependsOn = append(group.DependsOn, order[index-1])
			slices.Sort(group.DependsOn)
		}
	}
	return result
}

func canonicalScheduledRepairSurfaces(workByID map[string]repair.FindingWork, findingIDs []string) (repair.SurfaceSet, error) {
	byKey := make(map[string]repair.Surface)
	for _, findingID := range findingIDs {
		work, ok := workByID[findingID]
		if !ok {
			return repair.SurfaceSet{}, fmt.Errorf("repair group references unknown finding %q", findingID)
		}
		for _, surface := range work.Writes.Items() {
			if prior, exists := byKey[surface.Key()]; exists && prior != surface {
				return repair.SurfaceSet{}, fmt.Errorf("repair surface %s has conflicting ancestry", surface.Key())
			}
			byKey[surface.Key()] = surface
		}
	}
	values := make([]repair.Surface, 0, len(byKey))
	for _, surface := range byKey {
		values = append(values, surface)
	}
	return repair.NewSurfaceSet(values...)
}

func (manager transactionalPlanningRepairManager) ensureCanonicalRepairPlan(
	ctx context.Context,
	request planningRepairRequest,
	epoch canonicalPlanningRepairEpoch,
	works []repair.FindingWork,
	repairGraph repair.DependencyGraph,
	plan repair.RepairPlan,
	candidateHash string,
	emptyHash string,
) ([]planningRepairGroupProjection, []string, *planningRepairGroupProjection, []string, error) {
	plan = serializePlanningRepairPlan(plan)
	blocked := request.Blocked
	workByID := make(map[string]repair.FindingWork, len(works))
	allSurfaces := map[string]repair.Surface{}
	for _, work := range works {
		workByID[work.ID] = work
		for _, surface := range append(work.Reads.Items(), work.Writes.Items()...) {
			allSurfaces[surface.Key()] = surface
		}
	}
	surfaceKeys := make([]string, 0, len(allSurfaces))
	for key := range allSurfaces {
		surfaceKeys = append(surfaceKeys, key)
	}
	slices.Sort(surfaceKeys)
	candidate, err := domain.ParseContentHash(candidateHash)
	if err != nil {
		return nil, nil, nil, nil, fmt.Errorf("parse candidate hash: %w", err)
	}
	canonicalInputs := make([]domain.CanonicalSurface, 0, len(surfaceKeys))
	for _, key := range surfaceKeys {
		surface := allSurfaces[key]
		kind, err := canonicalSurfaceKind(surface.Kind)
		if err != nil {
			return nil, nil, nil, nil, fmt.Errorf("canonical surface kind: %w", err)
		}
		id, err := domain.NewCanonicalSurfaceID()
		if err != nil {
			return nil, nil, nil, nil, fmt.Errorf("mint canonical surface id: %w", err)
		}
		canonicalInputs = append(canonicalInputs, domain.CanonicalSurface{
			ID: id, ProjectID: request.ProjectID, Kind: kind, Revision: blocked.Graph.Revision,
			CanonicalNameHash: planningHash(key), ContentHash: candidate,
			ProvenanceHash: planningHash("planning-surface\x00" + blocked.Graph.ID + "\x00" + fmt.Sprint(blocked.Graph.Revision) + "\x00" + key + "\x00" + candidateHash),
		})
	}
	canonicalSurfaces, err := manager.repositories.EnsureCanonicalSurfaces(ctx, canonicalInputs, nil)
	if err != nil {
		return nil, nil, nil, nil, fmt.Errorf("ensure canonical surfaces: %w", err)
	}
	canonicalByKey := make(map[string]domain.CanonicalSurface, len(surfaceKeys))
	for index, key := range surfaceKeys {
		canonicalByKey[key] = canonicalSurfaces[index]
	}

	// A phase repair chain may re-raise ONE finding id at successive frontier
	// revisions (rung 100 r19b: missing-required-library-interfaces confirmed
	// at revisions 5 and 6). The canonical batch stamps every finding with the
	// latest review's id, so duplicates collide on the storage layer's
	// (review, finding) uniqueness and the whole batch is refused. The latest
	// occurrence carries the text written against the current frontier; it is
	// the live one.
	chainFindings := dedupePlanningChainFindings(blocked.Findings)
	findingInputs := make([]storage.CanonicalFinding, 0, len(chainFindings))
	for _, source := range chainFindings {
		work, ok := workByID[source.FindingID]
		if !ok {
			continue
		}
		findingID, err := domain.NewFindingID()
		if err != nil {
			return nil, nil, nil, nil, fmt.Errorf("mint finding id: %w", err)
		}
		surfaceIDs := make([]domain.CanonicalSurfaceID, 0, work.Writes.Len())
		for _, surface := range work.Writes.Items() {
			surfaceIDs = append(surfaceIDs, canonicalByKey[surface.Key()].ID)
		}
		findingInputs = append(findingInputs, storage.CanonicalFinding{
			SourcePhaseReviewID: blocked.ReviewID, SourceReviewerFindingID: source.FindingID,
			Finding: domain.Finding{
				ID: findingID, EpochID: epoch.Epoch.ID, InvariantID: epoch.Bootstrap.Invariant.ID,
				AuthorityIDs:         []domain.AuthorityItemID{epoch.Bootstrap.Must.ID},
				ObservedHash:         planningHash("observed\x00" + source.ArtifactSpanRedacted),
				ExpectedHash:         planningHash("expected\x00" + source.InvariantRedacted),
				CounterexampleHash:   planningHash("counterexample\x00" + source.CounterexampleRedacted),
				RegressionOracleHash: planningHash("regression\x00" + source.RegressionRedacted),
				// Severity is reviewer routing metadata, not canonical finding identity.
				// The durable batch loader intentionally reconstructs every accepted
				// blocker with the conservative "blocker" class, so binding provenance
				// to the reviewer's original spelling (for example "high") makes an
				// otherwise exact crash/retry replay conflict. The sealed source review
				// still authenticates the original severity; the canonical finding binds
				// the stable review/finding keys and its typed evidence hashes.
				ProvenanceHash:       planningHash("review-finding\x00" + blocked.ReviewID + "\x00" + source.FindingID + "\x00confirmed-blocking"),
				ConfidenceMillionths: 1_000_000, Disposition: domain.FindingDispositionOpen,
			},
			SurfaceIDs: surfaceIDs,
		})
	}
	findingBySource := make(map[string]storage.CanonicalFinding, len(findingInputs))
	for _, finding := range findingInputs {
		findingBySource[finding.SourceReviewerFindingID] = finding
	}

	compileGroups := make([]storage.CompileRepairGroup, 0, len(plan.Groups))
	localGroupID := make(map[string]domain.RepairGroupID, len(plan.Groups))
	stableByLocal := make(map[string]domain.ContentHash, len(plan.Groups))
	for _, sourceGroup := range plan.Groups {
		groupID, err := domain.NewRepairGroupID()
		if err != nil {
			return nil, nil, nil, nil, fmt.Errorf("mint repair group id: %w", err)
		}
		localGroupID[sourceGroup.ID] = groupID
		stable := stablePlanningGroupHash(blocked.ReviewID, sourceGroup.FindingIDs)
		stableByLocal[sourceGroup.ID] = stable
		findingIDs := make([]domain.FindingID, 0, len(sourceGroup.FindingIDs))
		readIDs, writeIDs := []domain.CanonicalSurfaceID{}, []domain.CanonicalSurfaceID{}
		surfaceLinks := map[string]storage.RepairGroupSurface{}
		for _, sourceFindingID := range sourceGroup.FindingIDs {
			findingIDs = append(findingIDs, findingBySource[sourceFindingID].Finding.ID)
			work := workByID[sourceFindingID]
			for _, surface := range work.Reads.Items() {
				id := canonicalByKey[surface.Key()].ID
				readIDs = append(readIDs, id)
				surfaceLinks[id.String()+"\x00read"] = storage.RepairGroupSurface{SurfaceID: id, Access: domain.SurfaceAccessRead}
			}
			for _, surface := range work.Writes.Items() {
				id := canonicalByKey[surface.Key()].ID
				writeIDs = append(writeIDs, id)
				surfaceLinks[id.String()+"\x00write"] = storage.RepairGroupSurface{SurfaceID: id, Access: domain.SurfaceAccessWrite}
			}
		}
		links := make([]storage.RepairGroupSurface, 0, len(surfaceLinks))
		for _, link := range surfaceLinks {
			links = append(links, link)
		}
		slices.SortFunc(links, func(a, b storage.RepairGroupSurface) int {
			return strings.Compare(a.SurfaceID.String()+"\x00"+string(a.Access), b.SurfaceID.String()+"\x00"+string(b.Access))
		})
		compileGroups = append(compileGroups, storage.CompileRepairGroup{
			Group: domain.RepairGroup{
				ID: groupID, EpochID: epoch.Epoch.ID, StableKeyHash: stable, BaseCandidateHash: candidate,
				ScheduledReadHash: surfaceManifestHash(readIDs), ScheduledWriteHash: surfaceManifestHash(writeIDs),
				ForbiddenWriteHash: planningHash("outside-scheduled-writes\x00oracles"),
				PatchBudgetHash:    planningHash("delta-only\x00preserve-omitted\x00no-oracle-mutation\x00sequential-v1"),
				ProvenanceHash:     planningHash("repair-group\x00" + stable.String() + "\x00" + candidateHash), State: domain.RepairGroupPending,
			},
			BaseRevisionID: epoch.BaseRevisionID, FindingIDs: findingIDs, Surfaces: links,
		})
	}

	groupForFinding := map[string]string{}
	for _, group := range plan.Groups {
		for _, findingID := range group.FindingIDs {
			groupForFinding[findingID] = group.ID
		}
	}
	type dependencyPayload struct {
		strength domain.DependencyStrength
		relation domain.RepairDependencyRelation
	}
	dependencyByPair := map[string]dependencyPayload{}
	for _, edge := range repairGraph.Edges {
		from, to := groupForFinding[edge.From], groupForFinding[edge.To]
		if from == "" || to == "" || from == to || edge.Strength == repair.DependencyMerge {
			continue
		}
		payload := dependencyPayload{strength: domain.DependencyStrengthSoft, relation: domain.RepairDependencyUncertain}
		if edge.Strength == repair.DependencyHard {
			payload = dependencyPayload{strength: domain.DependencyStrengthHard, relation: domain.RepairDependencyDirectional}
		}
		key := from + "\x00" + to
		if prior, ok := dependencyByPair[key]; !ok || payload.strength == domain.DependencyStrengthHard && prior.strength != domain.DependencyStrengthHard {
			dependencyByPair[key] = payload
		}
	}
	// Persist scheduler serialization as hard lineage, including edges that do
	// not arise from semantic coupling. These edges make successor rebasing and
	// crash recovery authoritative rather than an in-memory scheduling hint.
	for _, successor := range plan.Groups {
		for _, predecessor := range successor.DependsOn {
			key := predecessor + "\x00" + successor.ID
			if _, exists := dependencyByPair[key]; !exists {
				dependencyByPair[key] = dependencyPayload{strength: domain.DependencyStrengthHard, relation: domain.RepairDependencyDirectional}
			}
		}
	}
	dependencies := make([]storage.RepairGroupDependency, 0, len(dependencyByPair))
	for key, payload := range dependencyByPair {
		parts := strings.Split(key, "\x00")
		dependencies = append(dependencies, storage.RepairGroupDependency{
			PredecessorID: localGroupID[parts[0]], SuccessorID: localGroupID[parts[1]], Strength: payload.strength, Relation: payload.relation,
			EvidenceHash: planningHash("planning-topology\x00" + key + "\x00" + string(payload.strength)),
		})
	}
	slices.SortFunc(dependencies, func(a, b storage.RepairGroupDependency) int {
		return strings.Compare(a.PredecessorID.String()+a.SuccessorID.String(), b.PredecessorID.String()+b.SuccessorID.String())
	})
	batchStable := planningHash("planning-repair-batch\x00" + blocked.ReviewID + "\x00" + epoch.BaseRevisionID.String() + "\x00" + candidateHash)
	batchReport := strings.TrimSpace(blocked.Report)
	if batchReport == "" {
		batchReport = "The sealed hostile review returned confirmed blocking findings."
	}
	batchContext := storage.RepairBatchContext{Phase: string(blocked.Phase), ReportRedacted: batchReport, ReportHash: planningHash(batchReport)}
	for _, source := range chainFindings {
		finding, ok := findingBySource[source.FindingID]
		if !ok {
			continue
		}
		batchContext.Findings = append(batchContext.Findings, storage.RepairBatchFindingContext{
			FindingID:        finding.Finding.ID,
			ArtifactSpanHash: planningHash(source.ArtifactSpanRedacted), ArtifactSpanRedacted: source.ArtifactSpanRedacted,
			InvariantHash: planningHash(source.InvariantRedacted), InvariantRedacted: source.InvariantRedacted,
			CounterexampleHash: planningHash(source.CounterexampleRedacted), CounterexampleRedacted: source.CounterexampleRedacted,
			RegressionHash: planningHash(source.RegressionRedacted), RegressionRedacted: source.RegressionRedacted,
		})
	}
	batch, err := manager.repositories.AppendOrLoadRepairBatch(ctx, storage.AppendRepairBatch{
		ID: "planning-repair-batch-" + batchStable.String()[:24], ProjectID: request.ProjectID,
		EpochID: epoch.Epoch.ID, SourceReviewID: blocked.ReviewID, StableKeyHash: batchStable,
		BaseRevisionID: epoch.BaseRevisionID, BaseCandidateHash: candidate,
		ProvenanceHash: planningHash("planning-repair-batch-provenance\x00" + batchStable.String()),
		Findings:       findingInputs, Groups: compileGroups, Dependencies: dependencies, Context: &batchContext,
	})
	if err != nil {
		return nil, nil, nil, nil, fmt.Errorf("ensure canonical findings and groups: %w", err)
	}
	compiled := batch.Groups
	compiledByStable := make(map[domain.ContentHash]storage.CompiledRepairGroup, len(compiled))
	for _, group := range compiled {
		compiledByStable[group.Group.StableKeyHash] = group
	}
	complete, active := map[string]bool{}, map[string]bool{}
	for local, stable := range stableByLocal {
		state := compiledByStable[stable].Group.State
		if state == domain.RepairGroupComplete {
			complete[local] = true
		}
		if state == domain.RepairGroupRunning || state == domain.RepairGroupPatched || state == domain.RepairGroupValidating {
			active[local] = true
		}
	}
	ready := []repair.PatchGroup{}
	if len(active) == 1 {
		for _, group := range plan.Groups {
			if active[group.ID] {
				ready = append(ready, group)
			}
		}
	} else if len(active) == 0 {
		ready = repair.ReadyGroups(plan, complete, active, repair.ScheduleCaps{Concurrency: 1, AvailableTokens: -1, AvailableCostMicros: -1})
	} else {
		return nil, nil, nil, nil, fmt.Errorf("sequential repair epoch has %d active groups", len(active))
	}
	readyLocal := map[string]bool{}
	for _, group := range ready {
		readyLocal[group.ID] = true
		actual := compiledByStable[stableByLocal[group.ID]].Group
		switch actual.State {
		case domain.RepairGroupPending:
			err = manager.repositories.TransitionRepairGroup(ctx, request.ProjectID, actual.ID, domain.RepairGroupPending, domain.RepairGroupReady, planningHash("scheduler-ready\x00"+actual.StableKeyHash.String()))
		case domain.RepairGroupNeedsReplan:
			err = manager.repositories.TransitionRepairGroup(ctx, request.ProjectID, actual.ID, domain.RepairGroupNeedsReplan, domain.RepairGroupPending, planningHash("scheduler-rebased\x00"+actual.StableKeyHash.String()))
			if err == nil {
				err = manager.repositories.TransitionRepairGroup(ctx, request.ProjectID, actual.ID, domain.RepairGroupPending, domain.RepairGroupReady, planningHash("scheduler-ready-after-rebase\x00"+actual.StableKeyHash.String()))
			}
		case domain.RepairGroupRetryableFailed:
			err = manager.repositories.TransitionRepairGroup(ctx, request.ProjectID, actual.ID, domain.RepairGroupRetryableFailed, domain.RepairGroupReady, planningHash("scheduler-retry\x00"+actual.StableKeyHash.String()))
		case domain.RepairGroupReady:
			// Idempotent projection replay.
		case domain.RepairGroupRunning:
			// A lost coordinator response re-exposes the same durable attempt;
			// dispatch binding decides whether its result already exists.
		default:
			err = fmt.Errorf("selected repair group %s is in non-dispatchable state %s", actual.ID, actual.State)
		}
		if err != nil {
			return nil, nil, nil, nil, fmt.Errorf("load repair batches: %w", err)
		}
	}
	loadedBatch, err := manager.repositories.ListRepairBatches(ctx, request.ProjectID, epoch.Epoch.ID)
	if err != nil {
		return nil, nil, nil, nil, fmt.Errorf("list repair groups: %w", err)
	}
	compiled = nil
	for _, candidateBatch := range loadedBatch {
		if candidateBatch.SourceReviewID == blocked.ReviewID {
			compiled = candidateBatch.Groups
			break
		}
	}
	if len(compiled) == 0 {
		return nil, nil, nil, nil, fmt.Errorf("canonical repair batch %s disappeared", blocked.ReviewID)
	}
	compiledByStable = make(map[domain.ContentHash]storage.CompiledRepairGroup, len(compiled))
	for _, group := range compiled {
		compiledByStable[group.Group.StableKeyHash] = group
	}

	projections := make([]planningRepairGroupProjection, 0, len(plan.Groups))
	readyIDs, deferredIDs := []string{}, []string{}
	var activeProjection *planningRepairGroupProjection
	for _, sourceGroup := range plan.Groups {
		actual := compiledByStable[stableByLocal[sourceGroup.ID]]
		findingIDs := make([]string, len(actual.FindingIDs))
		for index, findingID := range actual.FindingIDs {
			findingIDs[index] = findingID.String()
		}
		projection := planningRepairGroupProjection{
			ID: actual.Group.ID.String(), FindingIDs: findingIDs, SourceFindingIDs: append([]string(nil), sourceGroup.FindingIDs...), Weight: sourceGroup.Weight,
			BaseSHA256: actual.Group.BaseCandidateHash.String(), ScheduledReadsSHA256: actual.Group.ScheduledReadHash.String(),
			ScheduledWritesSHA256: actual.Group.ScheduledWriteHash.String(), ForbiddenWritesSHA256: actual.Group.ForbiddenWriteHash.String(),
			PatchBudgetSHA256: actual.Group.PatchBudgetHash.String(),
		}
		for _, surface := range actual.Surfaces {
			if surface.Access == domain.SurfaceAccessWrite {
				projection.CanonicalSurfaceIDs = append(projection.CanonicalSurfaceIDs, surface.SurfaceID.String())
			}
		}
		slices.Sort(projection.CanonicalSurfaceIDs)
		for _, dependency := range sourceGroup.DependsOn {
			projection.DependsOn = append(projection.DependsOn, compiledByStable[stableByLocal[dependency]].Group.ID.String())
		}
		if set, setErr := canonicalScheduledRepairSurfaces(workByID, sourceGroup.FindingIDs); setErr == nil {
			projection.ScheduledSurfaces = set.Items()
		} else {
			return nil, nil, nil, nil, setErr
		}
		projections = append(projections, projection)
		if readyLocal[sourceGroup.ID] {
			readyIDs = append(readyIDs, projection.ID)
			copy := projection
			activeProjection = &copy
		} else {
			deferredIDs = append(deferredIDs, projection.ID)
		}
	}
	slices.Sort(readyIDs)
	slices.Sort(deferredIDs)
	_ = emptyHash // retained until typed forbidden/oracle manifests replace the bootstrap constant.
	return projections, readyIDs, activeProjection, deferredIDs, nil
}

// dedupePlanningChainFindings keeps the LAST occurrence of each reviewer
// finding id in chain order: the chain is ordered by frontier revision, so
// the last occurrence is the one written against the current frontier.
func dedupePlanningChainFindings(findings []storage.RecordPlanningHostileReview) []storage.RecordPlanningHostileReview {
	lastIndex := make(map[string]int, len(findings))
	for index, source := range findings {
		lastIndex[source.FindingID] = index
	}
	result := make([]storage.RecordPlanningHostileReview, 0, len(findings))
	for index, source := range findings {
		if lastIndex[source.FindingID] == index {
			result = append(result, source)
		}
	}
	return result
}
