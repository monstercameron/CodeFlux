package coordinator

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	agentloop "codeflux.dev/codeflux/internal/agent"
	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/planning"
	"codeflux.dev/codeflux/internal/repair"
	"codeflux.dev/codeflux/internal/storage"
)

// planningRepairProjectionManager is the fail-closed rung-runner seam for
// blocked cascaded-planning repair epochs.
type planningRepairProjectionManager interface {
	BuildProjection(context.Context, planningRepairRequest) ([]byte, error)
}

type planningRepairRequest struct {
	ProjectID domain.ProjectID
	TaskID    domain.TaskID
	RunID     domain.RunID
	Blocked   storage.BlockedPlanningRepair
	Memory    []agentloop.RepositoryContextItem
}

type transactionalPlanningRepairManager struct {
	repositories *storage.Repositories
}

type canonicalPlanningRepairEpoch struct {
	Epoch          domain.RepairEpoch
	RootRevisionID domain.StagedRevisionID
	BaseRevisionID domain.StagedRevisionID
	Authority      storage.CurrentAuthorityManifest
	Bootstrap      storage.CanonicalAuthorityBootstrap
}

func newTransactionalPlanningRepairManager(repositories ...*storage.Repositories) planningRepairProjectionManager {
	manager := transactionalPlanningRepairManager{}
	if len(repositories) > 0 {
		manager.repositories = repositories[0]
	}
	return manager
}

func planningRepairMemorySnapshotHash(items []agentloop.RepositoryContextItem) (string, error) {
	type exposure struct {
		Path string `json:"path"`
		Hash string `json:"content_sha256"`
	}
	exposures := make([]exposure, 0, len(items))
	for _, item := range items {
		path := strings.TrimSpace(item.Path)
		hash := strings.TrimSpace(item.ContentSHA256)
		if path == "" {
			return "", errors.New("repair memory exposure omitted its host path")
		}
		if hash == "" {
			hash = textSHA(item.ContentRedacted)
		}
		if !isCanonicalSHA256(hash) {
			return "", fmt.Errorf("repair memory exposure %q has invalid content hash", path)
		}
		exposures = append(exposures, exposure{Path: path, Hash: hash})
	}
	slices.SortFunc(exposures, func(a, b exposure) int { return strings.Compare(a.Path+"\x00"+a.Hash, b.Path+"\x00"+b.Hash) })
	encoded, err := json.Marshal(exposures)
	if err != nil {
		return "", err
	}
	return textSHA(string(encoded)), nil
}

type planningRepairGroupProjection struct {
	ID                    string           `json:"id"`
	FindingIDs            []string         `json:"finding_ids"`
	SourceFindingIDs      []string         `json:"source_finding_ids,omitempty"`
	DependsOn             []string         `json:"depends_on"`
	Weight                int              `json:"critical_path_weight"`
	ScheduledSurfaces     []repair.Surface `json:"scheduled_surfaces"`
	AuthorizedArtifactIDs []string         `json:"authorized_artifact_ids,omitempty"`
	CanonicalSurfaceIDs   []string         `json:"canonical_surface_ids,omitempty"`
	BaseSHA256            string           `json:"base_sha256,omitempty"`
	ScheduledReadsSHA256  string           `json:"scheduled_reads_sha256,omitempty"`
	ScheduledWritesSHA256 string           `json:"scheduled_writes_sha256,omitempty"`
	ForbiddenWritesSHA256 string           `json:"forbidden_writes_sha256,omitempty"`
	PatchBudgetSHA256     string           `json:"patch_budget_sha256,omitempty"`
}

type planningRepairAuthorityItemProjection struct {
	ID               string   `json:"id"`
	Kind             string   `json:"kind"`
	InvariantID      string   `json:"invariant_id,omitempty"`
	AuthoritySHA256  string   `json:"authority_sha256"`
	OracleSHA256     string   `json:"oracle_sha256,omitempty"`
	AffectedSurfaces []string `json:"affected_surfaces"`
	Status           string   `json:"status"`
}

type planningRepairMemoryProjection struct {
	Path          string `json:"path"`
	ContentSHA256 string `json:"content_sha256"`
	Content       string `json:"content_redacted"`
	Authority     string `json:"authority"`
}

// BuildProjection validates the sealed batch, resolves reviewer routing hints
// against the host planning frontier, compiles conservative dependency groups,
// and binds the result to an authority manifest. Unresolved prose is never
// treated as evidence of independence: it shares one frontier-wide surface.
func (manager transactionalPlanningRepairManager) BuildProjection(ctx context.Context, request planningRepairRequest) ([]byte, error) {
	blocked := request.Blocked
	if strings.TrimSpace(blocked.ReviewID) == "" || len(blocked.Findings) == 0 {
		return nil, errors.New("transactional planning repair requires a sealed review and findings")
	}
	graphJSON, err := blocked.Graph.CanonicalJSON()
	if err != nil && manager.repositories == nil {
		graphJSON, err = json.Marshal(blocked.Graph)
	}
	if err != nil {
		return nil, err
	}
	candidateHash := textSHA(string(graphJSON))
	emptyHash := textSHA("[]")
	memoryHash, err := planningRepairMemorySnapshotHash(request.Memory)
	if err != nil {
		return nil, err
	}
	authority, err := repair.NewAuthorityManifest(
		textSHA(fmt.Sprintf("requirement-revision:%d", blocked.Graph.RequirementRevision)),
		emptyHash, emptyHash, memoryHash, candidateHash, candidateHash,
	)
	if err != nil {
		return nil, err
	}
	works := make([]repair.FindingWork, 0, len(blocked.Findings))
	workIndex := make(map[string]int, len(blocked.Findings))
	workReview := make(map[string]string, len(blocked.Findings))
	knownRows := make(map[string]bool, len(blocked.Findings))
	frontierSurface := repair.Surface{Kind: repair.SurfaceInvariant, Name: "planning-frontier"}
	catalog := canonicalPlanningRepairSurfaces(blocked.Graph)
	frontierKnown := false
	for _, surface := range catalog {
		frontierKnown = frontierKnown || surface.Key() == frontierSurface.Key()
	}
	if !frontierKnown {
		catalog = append(catalog, frontierSurface)
	}
	catalogSet, err := repair.NewSurfaceSet(catalog...)
	if err != nil {
		return nil, fmt.Errorf("build canonical planning repair surface catalog: %w", err)
	}
	for findingIndex, finding := range blocked.Findings {
		rowIdentity := strings.TrimSpace(finding.ID)
		if rowIdentity == "" {
			rowIdentity = strings.TrimSpace(finding.PhaseReviewID) + "\x00" + strings.TrimSpace(finding.FindingID)
			if rowIdentity == "\x00"+strings.TrimSpace(finding.FindingID) {
				rowIdentity = fmt.Sprintf("fixture-row-%d", findingIndex)
			}
		}
		if strings.TrimSpace(finding.FindingID) == "" || knownRows[rowIdentity] ||
			finding.Disposition != "confirmed" || !finding.BlocksSuccessors ||
			strings.TrimSpace(finding.ArtifactSpanRedacted) == "" {
			return nil, fmt.Errorf("transactional planning repair has malformed finding %q", finding.FindingID)
		}
		knownRows[rowIdentity] = true
		// Existing planning reviews still carry redacted prose. Resolve only exact
		// graph identities named by that prose; otherwise serialize conservatively
		// on the complete frontier until the structured reviewer schema lands.
		resolvedByKey := map[string]repair.Surface{}
		span := strings.TrimSpace(finding.ArtifactSpanRedacted)
		if routedIDs, routed := planningReviewRoutedArtifactIDs(span); routed {
			if len(routedIDs) == 0 {
				return nil, fmt.Errorf("transactional planning repair finding %q has invalid routed artifact IDs", finding.FindingID)
			}
			for _, routedID := range routedIDs {
				matched := false
				for _, surface := range catalog {
					if surface.Name == routedID {
						resolvedByKey[surface.Key()] = surface
						matched = true
					}
				}
				if !matched {
					return nil, fmt.Errorf("transactional planning repair finding %q routes unknown artifact %q", finding.FindingID, routedID)
				}
			}
			expandAggregateOverflowRepairSurfaces(catalog, routedIDs, resolvedByKey)
			expandInterfaceChoiceRepairSurfaces(blocked.Graph, catalog, routedIDs, resolvedByKey)
		} else {
			// Legacy retained reviews predate structured artifact routing. Preserve
			// their conservative exact-name resolution for restart compatibility.
			for _, surface := range catalog {
				if strings.Contains(span, surface.Name) {
					resolvedByKey[surface.Key()] = surface
				}
			}
		}
		if len(resolvedByKey) == 0 {
			resolvedByKey[frontierSurface.Key()] = frontierSurface
		}
		proposals := make([]repair.SurfaceProposal, 0, len(resolvedByKey))
		for _, surface := range resolvedByKey {
			proposals = append(proposals, repair.SurfaceProposal(surface))
		}
		surface, err := repair.ResolveSurfaceProposals(proposals, catalogSet)
		if err != nil {
			return nil, err
		}
		invariant := strings.TrimSpace(finding.InvariantRedacted)
		if existing, duplicateAcrossReviews := workIndex[finding.FindingID]; duplicateAcrossReviews {
			if workReview[finding.FindingID] == strings.TrimSpace(finding.PhaseReviewID) {
				return nil, fmt.Errorf("transactional planning repair has malformed finding %q", finding.FindingID)
			}
			combinedByKey := map[string]repair.Surface{}
			for _, item := range append(works[existing].Writes.Items(), surface.Items()...) {
				combinedByKey[item.Key()] = item
			}
			combinedItems := make([]repair.Surface, 0, len(combinedByKey))
			for _, item := range combinedByKey {
				combinedItems = append(combinedItems, item)
			}
			combined, err := repair.NewSurfaceSet(combinedItems...)
			if err != nil {
				return nil, err
			}
			works[existing].Reads, works[existing].Writes = combined, combined
			if invariant != "" && !slices.Contains(works[existing].Invariants, invariant) {
				works[existing].Invariants = append(works[existing].Invariants, invariant)
			}
			continue
		}
		workIndex[finding.FindingID] = len(works)
		workReview[finding.FindingID] = strings.TrimSpace(finding.PhaseReviewID)
		works = append(works, repair.FindingWork{ID: finding.FindingID, Reads: surface, Writes: surface, Invariants: []string{invariant}})
	}
	repairGraph, err := repair.BuildDependencyGraph(works, planningRepairSemanticEdges(blocked.Graph, works))
	if err != nil {
		return nil, fmt.Errorf("build transactional planning repair graph: %w", err)
	}
	plan, err := repair.CompileRepairPlan(repairGraph)
	if err != nil {
		return nil, fmt.Errorf("compile transactional planning repair plan: %w", err)
	}
	groups := make([]planningRepairGroupProjection, 0, len(plan.Groups))
	for _, group := range plan.Groups {
		scheduledByKey := map[string]repair.Surface{}
		for _, findingID := range group.FindingIDs {
			for _, work := range works {
				if work.ID == findingID {
					for _, surface := range work.Writes.Items() {
						scheduledByKey[surface.Key()] = surface
					}
				}
			}
		}
		scheduled := make([]repair.Surface, 0, len(scheduledByKey))
		for _, surface := range scheduledByKey {
			scheduled = append(scheduled, surface)
		}
		surfaceSet, err := repair.NewSurfaceSet(scheduled...)
		if err != nil {
			return nil, err
		}
		groups = append(groups, planningRepairGroupProjection{
			ID: group.ID, FindingIDs: group.FindingIDs, SourceFindingIDs: append([]string(nil), group.FindingIDs...),
			DependsOn: group.DependsOn, Weight: group.Weight,
			ScheduledSurfaces: surfaceSet.Items(),
		})
	}
	ready := repair.ReadyGroups(plan, map[string]bool{}, map[string]bool{}, repair.ScheduleCaps{
		// Sequential mode is the canonical bootstrap. Fanout remains disabled
		// until durable recovery, topology invalidation, and promotion E2E pass.
		Concurrency: 1, AvailableTokens: -1, AvailableCostMicros: -1,
	})
	readyIDs := make([]string, 0, len(ready))
	for _, group := range ready {
		readyIDs = append(readyIDs, group.ID)
	}
	slices.Sort(readyIDs)
	var activeGroup *planningRepairGroupProjection
	deferredGroupIDs := []string{}
	for index := range groups {
		if slices.Contains(readyIDs, groups[index].ID) {
			copy := groups[index]
			activeGroup = &copy
		} else {
			deferredGroupIDs = append(deferredGroupIDs, groups[index].ID)
		}
	}
	slices.Sort(deferredGroupIDs)
	review := json.RawMessage(blockedReviewProjection(blocked))
	if !json.Valid(review) {
		return nil, errors.New("transactional planning repair review projection is invalid")
	}
	projection := struct {
		Mode              string                                  `json:"mode"`
		Atomicity         string                                  `json:"atomicity"`
		Barrier           string                                  `json:"barrier"`
		BaseRevision      uint64                                  `json:"base_revision"`
		BaseSHA256        string                                  `json:"base_sha256"`
		EpochID           string                                  `json:"epoch_id,omitempty"`
		AuthorityManifest repair.AuthorityManifest                `json:"authority_manifest"`
		Groups            []planningRepairGroupProjection         `json:"groups"`
		ReadyGroupIDs     []string                                `json:"ready_group_ids"`
		ActiveGroup       *planningRepairGroupProjection          `json:"active_group"`
		DeferredGroupIDs  []string                                `json:"deferred_group_ids"`
		Authority         string                                  `json:"authority"`
		AuthorityItems    []planningRepairAuthorityItemProjection `json:"typed_authority_items"`
		MemoryContext     []planningRepairMemoryProjection        `json:"typed_memory_context"`
		Review            json.RawMessage                         `json:"review"`
	}{
		Mode:              "transactional-repair-epoch-canonical-v1",
		Atomicity:         "Return only the assigned group's bounded delta against its exact base. Partial group results remain staged and cannot change the accepted planning frontier.",
		Barrier:           "Complete and validate every group, integrate one canonical candidate, run epoch gates, then run one fresh candidate-and-authority-bound hostile review before compare-and-swap promotion.",
		BaseRevision:      blocked.Graph.Revision,
		BaseSHA256:        candidateHash,
		AuthorityManifest: authority,
		Groups:            groups, ReadyGroupIDs: readyIDs, ActiveGroup: activeGroup, DeferredGroupIDs: deferredGroupIDs,
		Authority: "Repair only active_group and only its finding_ids/scheduled_surfaces. Deferred groups are context, not write authority. BAD authorizes only targeted deltas. MUST is immutable. Preserve all host-applicable GOOD and all omitted candidate items; PREF is subordinate; MEMORY is advisory; authoritative oracles are read-only; later findings add to rather than erase unresolved findings. Do not emit a whole-phase replacement.",
		Review:    review,
	}
	for _, item := range request.Memory {
		projection.MemoryContext = append(projection.MemoryContext, planningRepairMemoryProjection{
			Path: item.Path, ContentSHA256: item.ContentSHA256, Content: item.ContentRedacted,
			Authority: "advisory-memory-must-not-override-MUST-GOOD-or-host-oracles",
		})
	}
	if manager.repositories != nil {
		epoch, epochErr := manager.ensureCanonicalEpoch(ctx, request, candidateHash, emptyHash, memoryHash)
		if epochErr != nil {
			return nil, fmt.Errorf("open canonical planning repair epoch: %w", epochErr)
		}
		projection.EpochID = epoch.Epoch.ID.String()
		boundAuthority, authorityErr := repair.NewAuthorityManifest(
			epoch.Authority.Manifest.MustHash.String(), epoch.Authority.Manifest.GoodHash.String(),
			epoch.Authority.Manifest.PreferenceHash.String(), epoch.Authority.Manifest.MemoryHash.String(),
			epoch.Authority.Manifest.ShapeHash.String(), candidateHash,
		)
		if authorityErr != nil {
			return nil, authorityErr
		}
		projection.AuthorityManifest = boundAuthority
		manifestItem := make(map[domain.AuthorityItemID]bool, len(epoch.Authority.Items))
		for _, item := range epoch.Authority.Items {
			manifestItem[item.AuthorityItemID] = true
		}
		for _, kind := range []domain.AuthorityKind{domain.AuthorityKindMust, domain.AuthorityKindGood, domain.AuthorityKindPreference} {
			items, itemErr := manager.repositories.ListAuthorityItems(ctx, request.ProjectID, kind)
			if itemErr != nil {
				return nil, itemErr
			}
			for _, item := range items {
				if !manifestItem[item.ID] {
					continue
				}
				oracle := ""
				if item.OracleHash != nil {
					oracle = item.OracleHash.String()
				}
				projection.AuthorityItems = append(projection.AuthorityItems, planningRepairAuthorityItemProjection{
					ID: item.ID.String(), Kind: string(item.Kind), InvariantID: item.InvariantID.String(),
					AuthoritySHA256: item.AuthorityHash.String(), OracleSHA256: oracle,
					AffectedSurfaces: append([]string(nil), item.AffectedSurfaces...), Status: string(item.Status),
				})
			}
		}
		groups, readyIDs, activeGroup, deferredIDs, planErr := manager.ensureCanonicalRepairPlan(ctx, request, epoch, works, repairGraph, plan, candidateHash, emptyHash)
		if planErr != nil {
			return nil, fmt.Errorf("persist canonical planning repair plan: %w", planErr)
		}
		projection.Groups, projection.ReadyGroupIDs, projection.ActiveGroup, projection.DeferredGroupIDs = groups, readyIDs, activeGroup, deferredIDs
	}
	// Exact reviewer routing is an authenticated narrowing layer for retained
	// batches created before typed routing was persisted. Keep the batch/group
	// records immutable and expose only IDs belonging to the active findings.
	if projection.ActiveGroup != nil {
		for _, findingID := range projection.ActiveGroup.SourceFindingIDs {
			projection.ActiveGroup.AuthorizedArtifactIDs = append(projection.ActiveGroup.AuthorizedArtifactIDs, blocked.AuthorizedArtifactIDs[findingID]...)
		}
		// The durable scheduler expands reviewer-routed artifacts to their
		// deterministic semantic write closure (for example a choice assertion,
		// its resolution, numeric contract, and bound units). Aggregate repair
		// admission must use that exact scheduled closure too. Restricting it to
		// the original reviewer list made a correctly leased execution repair
		// silently restore the old unit tests before staging, so L9 rediscovered
		// the same byte-policy defect on the integrated candidate.
		for _, surface := range projection.ActiveGroup.ScheduledSurfaces {
			projection.ActiveGroup.AuthorizedArtifactIDs = append(projection.ActiveGroup.AuthorizedArtifactIDs, surface.Name)
		}
		slices.Sort(projection.ActiveGroup.AuthorizedArtifactIDs)
		projection.ActiveGroup.AuthorizedArtifactIDs = slices.Compact(projection.ActiveGroup.AuthorizedArtifactIDs)
	}
	encoded, err := json.Marshal(projection)
	if err != nil {
		return nil, err
	}
	return encoded, nil
}

func (manager transactionalPlanningRepairManager) ensureCanonicalEpoch(ctx context.Context, request planningRepairRequest, candidateHash, emptyHash, memorySnapshotHash string) (canonicalPlanningRepairEpoch, error) {
	blocked := request.Blocked
	if request.ProjectID.IsZero() || request.TaskID.IsZero() || request.RunID.IsZero() || blocked.Graph.ID == "" || blocked.Graph.Revision == 0 {
		return canonicalPlanningRepairEpoch{}, errors.New("canonical repair epoch scope is incomplete")
	}
	parse := func(raw string) domain.ContentHash {
		value, _ := domain.ParseContentHash(raw)
		return value
	}
	sourceRevision := parse(textSHA(blocked.Graph.RepositoryRevision))
	statement := parse(textSHA(fmt.Sprintf("planning-requirement\x00%s\x00%d", blocked.Graph.ID, blocked.Graph.RequirementRevision)))
	bootstrapProvenance := canonicalPlanningAuthorityBootstrapProvenance(request.ProjectID, sourceRevision, statement)
	openProvenance := parse(textSHA(blocked.ReviewID + "\x00canonical-open\x00" + candidateHash))
	invariantID, err := domain.NewInvariantID()
	if err != nil {
		return canonicalPlanningRepairEpoch{}, err
	}
	mustID, err := domain.NewAuthorityItemID()
	if err != nil {
		return canonicalPlanningRepairEpoch{}, err
	}
	bootstrap, err := manager.repositories.EnsureCanonicalAuthorityBootstrap(ctx, storage.EnsureCanonicalAuthorityBootstrap{
		Invariant: domain.Invariant{
			ID: invariantID, ProjectID: request.ProjectID, StatementHash: statement,
			SourceRevisionHash: sourceRevision, ProvenanceHash: bootstrapProvenance,
		},
		Must: domain.AuthorityItem{
			ID: mustID, ProjectID: request.ProjectID, Kind: domain.AuthorityKindMust,
			Source: domain.AuthoritySourceUser, RecordedBy: domain.AuthoritySourceCoordinator,
			SourceRevisionHash: sourceRevision, AffectedSurfaces: []string{"planning-frontier"},
			AuthorityHash: statement, ProvenanceHash: bootstrapProvenance, Status: domain.AuthorityStatusCommitted,
		},
	})
	if err != nil {
		return canonicalPlanningRepairEpoch{}, err
	}
	existing, loadErr := manager.repositories.LoadCanonicalRepairEpochByFrontier(ctx, request.ProjectID, blocked.Graph.ID, blocked.Graph.Revision)
	if errors.Is(loadErr, storage.ErrNotFound) {
		// A fresh hostile review runs against the staged integrated candidate,
		// whose graph revision is intentionally ahead of the committed frontier.
		// That candidate is another batch in the current epoch, not authority to
		// open an epoch at a frontier revision that does not exist yet.
		existing, loadErr = manager.repositories.LoadCurrentCanonicalRepairEpochByGraph(ctx, request.ProjectID, blocked.Graph.ID)
	}
	if loadErr == nil {
		current, currentErr := manager.repositories.GetCurrentAuthorityManifest(ctx, request.ProjectID)
		if currentErr != nil || current.Manifest.ID != existing.Authority.ManifestID || current.Manifest.AuthorityHash != existing.Authority.AuthorityHash || existing.Authority.MemoryHash.String() != memorySnapshotHash {
			return canonicalPlanningRepairEpoch{}, domain.ErrStaleAuthority
		}
		baseRevisionID := existing.RootRevisionID
		if candidateHash != existing.Epoch.ExpectedFrontierHash.String() {
			candidate, _ := domain.ParseContentHash(candidateHash)
			revisions, revisionErr := manager.repositories.ListCanonicalRepairRevisions(ctx, request.ProjectID, existing.Epoch.ID)
			if revisionErr != nil {
				return canonicalPlanningRepairEpoch{}, revisionErr
			}
			var retainedBaseRevisionID domain.StagedRevisionID
			for _, revision := range revisions {
				if revision.Kind == domain.StagedRevisionIntegration && revision.CandidateHash == candidate {
					retainedBaseRevisionID = revision.ID
				}
			}
			baseRevisionID = retainedBaseRevisionID
			if baseRevisionID.IsZero() {
				return canonicalPlanningRepairEpoch{}, fmt.Errorf("canonical repair batch base %s is not a retained integration", candidateHash)
			}
			payload, payloadErr := manager.repositories.LoadPlanningCandidatePayload(ctx, request.ProjectID, baseRevisionID)
			if payloadErr != nil || payload.ContentHash != candidate || payload.GraphRedactedJSON != string(mustCanonicalPlanningJSON(blocked.Graph)) {
				return canonicalPlanningRepairEpoch{}, fmt.Errorf("canonical repair batch base payload changed: %w", storage.ErrConflict)
			}
		} else if err := manager.ensureCanonicalRootPayload(ctx, request, existing.RootRevisionID, candidateHash, openProvenance); err != nil {
			return canonicalPlanningRepairEpoch{}, err
		}
		return canonicalPlanningRepairEpoch{Epoch: existing.Epoch, RootRevisionID: existing.RootRevisionID, BaseRevisionID: baseRevisionID, Authority: current, Bootstrap: bootstrap}, nil
	} else if !errors.Is(loadErr, storage.ErrNotFound) {
		return canonicalPlanningRepairEpoch{}, loadErr
	}
	must := bootstrap.Must.AuthorityHash
	good, pref, memory := parse(emptyHash), parse(emptyHash), parse(memorySnapshotHash)
	shape, oracle := parse(candidateHash), parse(emptyHash)
	authorityHash, err := domain.DeriveAuthorityManifestHash(must, good, oracle)
	if err != nil {
		return canonicalPlanningRepairEpoch{}, err
	}
	current, currentErr := manager.repositories.GetCurrentAuthorityManifest(ctx, request.ProjectID)
	items := []domain.AuthorityItemID{bootstrap.Must.ID}
	if currentErr == nil {
		good, pref, oracle = current.Manifest.GoodHash, current.Manifest.PreferenceHash, current.Manifest.OracleHash
		authorityHash, err = domain.DeriveAuthorityManifestHash(must, good, oracle)
		if err != nil {
			return canonicalPlanningRepairEpoch{}, err
		}
		for _, item := range current.Items {
			if !slices.Contains(items, item.AuthorityItemID) {
				items = append(items, item.AuthorityItemID)
			}
		}
	}
	if currentErr != nil || current.Manifest.MustHash != must || current.Manifest.GoodHash != good || current.Manifest.PreferenceHash != pref || current.Manifest.MemoryHash != memory || current.Manifest.ShapeHash != shape || current.Manifest.OracleHash != oracle {
		expectedRevision := uint64(0)
		if currentErr == nil {
			expectedRevision = current.HeadRevision
		} else if !errors.Is(currentErr, storage.ErrNotFound) {
			return canonicalPlanningRepairEpoch{}, currentErr
		}
		manifestID, idErr := domain.NewAuthorityManifestID()
		if idErr != nil {
			return canonicalPlanningRepairEpoch{}, idErr
		}
		provenance := parse(textSHA(blocked.ReviewID + "\x00" + candidateHash))
		manifest := domain.AuthorityManifest{ID: manifestID, ProjectID: request.ProjectID, MustHash: must, GoodHash: good, PreferenceHash: pref, MemoryHash: memory, ShapeHash: shape, OracleHash: oracle, AuthorityHash: authorityHash, SourceRevisionHash: sourceRevision, ProvenanceHash: provenance}
		recorded, recordErr := manager.repositories.RecordAuthorityManifest(ctx, storage.RecordAuthorityManifest{Manifest: manifest, AuthorityItemIDs: items, ExpectedHeadRevision: expectedRevision})
		if recordErr != nil {
			return canonicalPlanningRepairEpoch{}, recordErr
		}
		current = storage.CurrentAuthorityManifest{Manifest: recorded, HeadRevision: expectedRevision + 1}
	}
	epochID, err := domain.NewRepairEpochID()
	if err != nil {
		return canonicalPlanningRepairEpoch{}, err
	}
	rootID, err := domain.NewStagedRevisionID()
	if err != nil {
		return canonicalPlanningRepairEpoch{}, err
	}
	provenance := openProvenance
	epoch := domain.RepairEpoch{ID: epochID, ProjectID: request.ProjectID, TaskID: request.TaskID, RunID: request.RunID, GraphID: blocked.Graph.ID, FrontierRevision: blocked.Graph.Revision, ExpectedFrontierHash: parse(candidateHash), InitialCandidateHash: parse(candidateHash), State: domain.RepairEpochStateOpen}
	snapshot := domain.EpochAuthoritySnapshot{ManifestID: current.Manifest.ID, AuthorityHash: current.Manifest.AuthorityHash, MustHash: current.Manifest.MustHash, GoodHash: current.Manifest.GoodHash, PreferenceHash: current.Manifest.PreferenceHash, MemoryHash: current.Manifest.MemoryHash, ShapeHash: current.Manifest.ShapeHash, OracleHash: current.Manifest.OracleHash}
	opened, err := manager.repositories.OpenCanonicalRepairEpoch(ctx, storage.OpenCanonicalRepairEpoch{OpenRepairEpoch: storage.OpenRepairEpoch{Epoch: epoch, InitialStagedRevisionID: rootID, ProvenanceHash: provenance}, Authority: snapshot})
	if err != nil {
		return canonicalPlanningRepairEpoch{}, err
	}
	current, err = manager.repositories.GetCurrentAuthorityManifest(ctx, request.ProjectID)
	if err != nil {
		return canonicalPlanningRepairEpoch{}, err
	}
	loaded, err := manager.repositories.LoadCanonicalRepairEpochByID(ctx, request.ProjectID, opened.ID)
	if err != nil {
		return canonicalPlanningRepairEpoch{}, err
	}
	if err := manager.ensureCanonicalRootPayload(ctx, request, loaded.RootRevisionID, candidateHash, provenance); err != nil {
		return canonicalPlanningRepairEpoch{}, err
	}
	return canonicalPlanningRepairEpoch{Epoch: opened, RootRevisionID: loaded.RootRevisionID, BaseRevisionID: loaded.RootRevisionID, Authority: current, Bootstrap: bootstrap}, nil
}

func canonicalPlanningAuthorityBootstrapProvenance(projectID domain.ProjectID, sourceRevision, statement domain.ContentHash) domain.ContentHash {
	value, _ := domain.ParseContentHash(textSHA("canonical-authority-bootstrap\x00" + projectID.String() + "\x00" + sourceRevision.String() + "\x00" + statement.String()))
	return value
}

func mustCanonicalPlanningJSON(graph planning.Graph) []byte {
	body, _ := graph.CanonicalJSON()
	return body
}

func (manager transactionalPlanningRepairManager) ensureCanonicalRootPayload(ctx context.Context, request planningRepairRequest, rootID domain.StagedRevisionID, candidateHash string, provenance domain.ContentHash) error {
	graphJSON, err := request.Blocked.Graph.CanonicalJSON()
	if err != nil {
		return err
	}
	content, err := domain.ParseContentHash(candidateHash)
	if err != nil {
		return err
	}
	return manager.repositories.RecordPlanningCandidatePayload(ctx, storage.PlanningCandidatePayload{
		ProjectID: request.ProjectID, StagedRevisionID: rootID, ContentHash: content,
		ProvenanceHash: provenance, GraphRedactedJSON: string(graphJSON),
	})
}

func (execution *AgentExecution) blockedPlanningRepairProjection(
	ctx context.Context, scope agentScope, runID domain.RunID, blocked storage.BlockedPlanningRepair, memory ...[]agentloop.RepositoryContextItem,
) ([]byte, error) {
	if execution.planningRepairManager == nil {
		return blockedReviewProjection(blocked), nil
	}
	var snapshot []agentloop.RepositoryContextItem
	if len(memory) > 0 {
		snapshot = memory[0]
	}
	return execution.planningRepairManager.BuildProjection(ctx, planningRepairRequest{ProjectID: scope.projectID, TaskID: scope.taskID, RunID: runID, Blocked: blocked, Memory: snapshot})
}
