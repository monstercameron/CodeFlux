package coordinator

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	agentloop "codeflux.dev/codeflux/internal/agent"
	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/planning"
	"codeflux.dev/codeflux/internal/repair"
	"codeflux.dev/codeflux/internal/storage"
)

type planningRepairDispatchBinding struct {
	EpochID                domain.RepairEpochID
	FrontierRevision       uint64
	RootRevisionID         domain.StagedRevisionID
	BaseRevisionID         domain.StagedRevisionID
	GroupID                domain.RepairGroupID
	AttemptID              domain.RepairAttemptID
	AttemptState           domain.RepairAttemptState
	LeaseID                domain.RepairLeaseID
	FindingIDs             []domain.FindingID
	SurfaceIDs             []domain.CanonicalSurfaceID
	ScheduledSurfaces      []repair.Surface
	AuthorizedArtifactIDs  []string
	BaseCandidateHash      domain.ContentHash
	ScheduledReadHash      domain.ContentHash
	ScheduledWriteHash     domain.ContentHash
	ForbiddenWriteHash     domain.ContentHash
	PatchBudgetHash        domain.ContentHash
	ContextHash            domain.ContentHash
	AuthorityHash          domain.ContentHash
	OracleHash             domain.ContentHash
	MemoryHash             domain.ContentHash
	Memory                 []agentloop.RepositoryContextItem
	LeaseExpiresAt         time.Time
	ProjectionWithContract string
	BaseGraph              planning.Graph
}

type planningRepairDispatchProjection struct {
	EpochID       string                           `json:"epoch_id"`
	ActiveGroup   *planningRepairGroupProjection   `json:"active_group"`
	MemoryContext []planningRepairMemoryProjection `json:"typed_memory_context"`
	Review        struct {
		Phase planning.PhaseKind `json:"phase"`
	} `json:"review"`
}

// BindDispatch starts exactly one durable group attempt, acquires its host
// mutation lease, and injects the resulting PatchContract into the model
// projection. Replaying the same projection converges on the same attempt and
// lease identities; a persisted result is never dispatched to the model again.
func (manager transactionalPlanningRepairManager) BindDispatch(ctx context.Context, projectID domain.ProjectID, rawProjection string, ordinal uint64) (planningRepairDispatchBinding, error) {
	if manager.repositories == nil || projectID.IsZero() || rawProjection == "" {
		return planningRepairDispatchBinding{}, errors.New("bind planning repair dispatch: missing durable scope")
	}
	if ordinal == 0 {
		ordinal = 1
	}
	var projection planningRepairDispatchProjection
	if err := json.Unmarshal([]byte(rawProjection), &projection); err != nil || projection.ActiveGroup == nil {
		return planningRepairDispatchBinding{}, errors.New("bind planning repair dispatch: projection has no active group")
	}
	epochID, err := domain.ParseRepairEpochID(projection.EpochID)
	if err != nil {
		return planningRepairDispatchBinding{}, err
	}
	groupID, err := domain.ParseRepairGroupID(projection.ActiveGroup.ID)
	if err != nil {
		return planningRepairDispatchBinding{}, err
	}
	epoch, err := manager.repositories.LoadCanonicalRepairEpochByID(ctx, projectID, epochID)
	if err != nil {
		return planningRepairDispatchBinding{}, err
	}
	groups, err := manager.repositories.ListRepairGroups(ctx, projectID, epochID)
	if err != nil {
		return planningRepairDispatchBinding{}, err
	}
	var group storage.CompiledRepairGroup
	found := false
	for _, candidate := range groups {
		if candidate.Group.ID == groupID {
			group, found = candidate, true
			break
		}
	}
	if !found || (group.Group.State != domain.RepairGroupReady && group.Group.State != domain.RepairGroupRunning) {
		return planningRepairDispatchBinding{}, fmt.Errorf("bind planning repair dispatch: group %s is not dispatchable", groupID)
	}
	if group.BaseRevisionID.IsZero() {
		return planningRepairDispatchBinding{}, fmt.Errorf("bind planning repair dispatch: group %s has no durable base revision", groupID)
	}
	basePayload, err := manager.repositories.LoadPlanningCandidatePayload(ctx, projectID, group.BaseRevisionID)
	if err != nil {
		return planningRepairDispatchBinding{}, err
	}
	if basePayload.ContentHash != group.Group.BaseCandidateHash {
		return planningRepairDispatchBinding{}, errors.New("bind planning repair dispatch: base payload does not match group base")
	}
	var baseGraph planning.Graph
	if err := json.Unmarshal([]byte(basePayload.GraphRedactedJSON), &baseGraph); err != nil || baseGraph.Validate() != nil {
		return planningRepairDispatchBinding{}, errors.New("bind planning repair dispatch: durable base graph is invalid")
	}
	attemptID, err := domain.NewRepairAttemptID()
	if err != nil {
		return planningRepairDispatchBinding{}, err
	}
	contextHash := planningHash(rawProjection)
	provenance := planningHash("planning-repair-attempt\x00" + epochID.String() + "\x00" + groupID.String() + "\x00" + fmt.Sprint(ordinal) + "\x00" + contextHash.String())
	attempt, loadErr := manager.repositories.LoadRepairGroupAttempt(ctx, projectID, groupID, ordinal)
	if loadErr == nil {
		if attempt.BaseCandidateHash != group.Group.BaseCandidateHash || attempt.AuthorityManifestHash != epoch.Authority.AuthorityHash ||
			(attempt.State != domain.RepairAttemptRunning && attempt.State != domain.RepairAttemptResultPersisted) {
			return planningRepairDispatchBinding{}, errors.New("bind planning repair dispatch: retained attempt changed or is no longer live")
		}
		// A process restart may expose a different advisory-memory projection.
		// The retained response belongs to the immutable original attempt, so its
		// stored context and provenance—not a reconstruction—bind recovery.
		contextHash, provenance = attempt.ContextHash, attempt.ProvenanceHash
	} else if errors.Is(loadErr, storage.ErrNotFound) {
		attempt, err = manager.repositories.StartRepairGroupAttempt(ctx, projectID, domain.RepairGroupAttempt{
			ID: attemptID, GroupID: groupID, Attempt: ordinal,
			IdempotencyKey:    epochID.String() + "/" + groupID.String() + "/" + fmt.Sprint(ordinal),
			BaseCandidateHash: group.Group.BaseCandidateHash, ContextHash: contextHash,
			AuthorityManifestHash: epoch.Authority.AuthorityHash, ProvenanceHash: provenance,
			State: domain.RepairAttemptRunning,
		})
		if err != nil {
			return planningRepairDispatchBinding{}, err
		}
	} else {
		return planningRepairDispatchBinding{}, loadErr
	}
	if attempt.State != domain.RepairAttemptRunning && attempt.State != domain.RepairAttemptResultPersisted {
		return planningRepairDispatchBinding{}, fmt.Errorf("bind planning repair dispatch: attempt %s already has state %s", attempt.ID, attempt.State)
	}
	leaseSurfaces := make([]storage.LeaseSurface, 0, len(group.Surfaces))
	surfaceIDs := []domain.CanonicalSurfaceID{}
	for _, surface := range group.Surfaces {
		if surface.Access != domain.SurfaceAccessWrite {
			continue
		}
		leaseSurfaces = append(leaseSurfaces, storage.LeaseSurface(surface))
		surfaceIDs = append(surfaceIDs, surface.SurfaceID)
	}
	if len(leaseSurfaces) == 0 {
		return planningRepairDispatchBinding{}, errors.New("bind planning repair dispatch: group has no writable canonical surface")
	}
	slices.SortFunc(leaseSurfaces, func(a, b storage.LeaseSurface) int {
		if a.SurfaceID.String() < b.SurfaceID.String() {
			return -1
		}
		if a.SurfaceID.String() > b.SurfaceID.String() {
			return 1
		}
		return 0
	})
	slices.SortFunc(surfaceIDs, func(a, b domain.CanonicalSurfaceID) int {
		if a.String() < b.String() {
			return -1
		}
		if a.String() > b.String() {
			return 1
		}
		return 0
	})
	lease, leaseErr := manager.repositories.LoadRepairMutationLeaseByAttempt(ctx, projectID, attempt.ID)
	if leaseErr == nil {
		expiredBeforeAdmission := attempt.State == domain.RepairAttemptRunning && !lease.Lease.ExpiresAt.After(time.Now().UTC())
		if lease.Released || expiredBeforeAdmission || lease.Lease.SurfaceManifestHash != group.Group.ScheduledWriteHash || lease.Lease.ProvenanceHash != provenance || len(lease.Surfaces) != len(leaseSurfaces) {
			return planningRepairDispatchBinding{}, errors.New("bind planning repair dispatch: retained mutation lease is stale or changed")
		}
		for index := range leaseSurfaces {
			if lease.Surfaces[index].SurfaceID != leaseSurfaces[index].SurfaceID || lease.Surfaces[index].Access != leaseSurfaces[index].Access {
				return planningRepairDispatchBinding{}, errors.New("bind planning repair dispatch: retained mutation lease surface changed")
			}
		}
	} else if errors.Is(leaseErr, storage.ErrNotFound) {
		if attempt.State == domain.RepairAttemptResultPersisted {
			return planningRepairDispatchBinding{}, errors.New("bind planning repair dispatch: admitted result lost its mutation lease record")
		}
		leaseID, idErr := domain.NewRepairLeaseID()
		if idErr != nil {
			return planningRepairDispatchBinding{}, idErr
		}
		expires := time.Now().UTC().Add(30 * time.Minute)
		created, acquireErr := manager.repositories.AcquireOrLoadRepairMutationLease(ctx, storage.AcquireRepairMutationLease{
			Lease:    domain.RepairMutationLease{ID: leaseID, EpochID: epochID, GroupID: groupID, AttemptID: attempt.ID, SurfaceManifestHash: group.Group.ScheduledWriteHash, ProvenanceHash: provenance, ExpiresAt: expires},
			Surfaces: leaseSurfaces,
		})
		if acquireErr != nil {
			return planningRepairDispatchBinding{}, acquireErr
		}
		lease = storage.LoadedRepairMutationLease{Lease: created, Surfaces: leaseSurfaces}
	} else {
		return planningRepairDispatchBinding{}, leaseErr
	}
	binding := planningRepairDispatchBinding{
		EpochID: epochID, FrontierRevision: epoch.Epoch.FrontierRevision, RootRevisionID: epoch.RootRevisionID, BaseRevisionID: group.BaseRevisionID,
		GroupID: groupID, AttemptID: attempt.ID, AttemptState: attempt.State, LeaseID: lease.Lease.ID,
		FindingIDs: append([]domain.FindingID(nil), group.FindingIDs...), SurfaceIDs: surfaceIDs,
		ScheduledSurfaces:     append([]repair.Surface(nil), projection.ActiveGroup.ScheduledSurfaces...),
		AuthorizedArtifactIDs: append([]string(nil), projection.ActiveGroup.AuthorizedArtifactIDs...),
		BaseCandidateHash:     attempt.BaseCandidateHash, ScheduledReadHash: group.Group.ScheduledReadHash,
		ScheduledWriteHash: group.Group.ScheduledWriteHash, ForbiddenWriteHash: group.Group.ForbiddenWriteHash,
		PatchBudgetHash: group.Group.PatchBudgetHash, ContextHash: contextHash,
		AuthorityHash: epoch.Authority.AuthorityHash, OracleHash: epoch.Authority.OracleHash, MemoryHash: epoch.Authority.MemoryHash,
		LeaseExpiresAt: lease.Lease.ExpiresAt,
		BaseGraph:      baseGraph,
	}
	for _, item := range projection.MemoryContext {
		binding.Memory = append(binding.Memory, agentloop.RepositoryContextItem{Path: item.Path, ContentSHA256: item.ContentSHA256, ContentRedacted: item.Content})
	}
	var document map[string]any
	if err := json.Unmarshal([]byte(rawProjection), &document); err != nil {
		return planningRepairDispatchBinding{}, err
	}
	document["patch_contract"] = map[string]any{
		"epoch_id": epochID.String(), "epoch_root_revision_id": epoch.RootRevisionID.String(),
		"base_revision_id": group.BaseRevisionID.String(),
		"group_id":         groupID.String(), "attempt_id": attempt.ID.String(), "lease_id": lease.Lease.ID.String(),
		"base_sha256": attempt.BaseCandidateHash.String(), "authority_manifest_sha256": epoch.Authority.AuthorityHash.String(),
		"oracle_manifest_sha256": epoch.Authority.OracleHash.String(), "memory_snapshot_sha256": epoch.Authority.MemoryHash.String(),
		"scheduled_reads_sha256": group.Group.ScheduledReadHash.String(), "scheduled_writes_sha256": group.Group.ScheduledWriteHash.String(),
		"forbidden_writes_sha256": group.Group.ForbiddenWriteHash.String(), "patch_budget_sha256": group.Group.PatchBudgetHash.String(),
		"context_sha256": contextHash.String(), "lease_expires_at": lease.Lease.ExpiresAt.Format(time.RFC3339Nano),
	}
	promptCandidate := json.RawMessage(basePayload.GraphRedactedJSON)
	switch projection.Review.Phase {
	case planning.PhaseInterface:
		candidate, operationTargets, candidateErr := interfaceRepairPromptCandidate(baseGraph, projection.ActiveGroup.ScheduledSurfaces)
		if candidateErr == nil {
			promptCandidate = candidate
			document["operation_target_artifact_ids"] = operationTargets
			document["operation_add_child_object_schemas"] = interfaceRepairAddChildObjectSchemas()
			document["operation_add_child_value_constraints"] = interfaceRepairAddChildValueConstraints()
			replaceSchemas, schemaErr := interfaceRepairReplaceFieldSchemas(candidate, operationTargets)
			if schemaErr != nil {
				return planningRepairDispatchBinding{}, fmt.Errorf("bind interface replace-field schemas: %w", schemaErr)
			}
			document["operation_replace_field_schemas"] = replaceSchemas
			valueConstraints, constraintErr := interfaceRepairReplaceFieldValueConstraints(candidate, operationTargets)
			if constraintErr != nil {
				return planningRepairDispatchBinding{}, fmt.Errorf("bind interface replace-field value constraints: %w", constraintErr)
			}
			document["operation_replace_field_value_constraints"] = valueConstraints
		}
	case planning.PhaseSemantics:
		candidate, candidateErr := semanticsRepairPromptCandidate(baseGraph)
		if candidateErr != nil {
			return planningRepairDispatchBinding{}, fmt.Errorf("bind semantics repair prompt base: %w", candidateErr)
		}
		promptCandidate = candidate
	case planning.PhaseArchitecture:
		candidate, candidateErr := architectureRepairPromptCandidate(baseGraph)
		if candidateErr != nil {
			return planningRepairDispatchBinding{}, fmt.Errorf("bind architecture repair prompt base: %w", candidateErr)
		}
		promptCandidate = candidate
	case planning.PhaseVerification:
		candidate, candidateErr := verificationRepairPromptCandidate(baseGraph)
		if candidateErr != nil {
			return planningRepairDispatchBinding{}, fmt.Errorf("bind verification repair prompt base: %w", candidateErr)
		}
		promptCandidate = candidate
	case planning.PhaseExecution:
		candidate, candidateErr := executionRepairPromptCandidate(baseGraph)
		if candidateErr != nil {
			return planningRepairDispatchBinding{}, fmt.Errorf("bind execution repair prompt base: %w", candidateErr)
		}
		promptCandidate = candidate
	}
	document["active_group_base_candidate"] = promptCandidate
	encoded, err := json.Marshal(document)
	if err != nil {
		return planningRepairDispatchBinding{}, err
	}
	binding.ProjectionWithContract = string(encoded)
	return binding, nil
}

func verificationRepairPromptCandidate(graph planning.Graph) (json.RawMessage, error) {
	answer := verificationPhaseAnswer{ContractAssertions: []verificationContractAssertionAnswer{}}
	found := false
	for _, node := range graph.Nodes {
		if node.Phase != planning.PhaseVerification || node.State != planning.NodeAccepted || node.Verification == nil || node.Verification.Strategy != "property-feasibility-optimality" {
			continue
		}
		if found {
			return nil, errors.New("verification repair prompt base is ambiguous")
		}
		found = true
		for _, assertion := range node.Verification.ContractAssertions {
			answer.ContractAssertions = append(answer.ContractAssertions, verificationContractAssertionAnswer{
				ID: assertion.ID, Kind: assertion.Kind, Statement: assertion.Statement, TestMethod: assertion.TestMethod,
				ObligationIDs: append([]string(nil), assertion.ObligationIDs...), ArtifactIDs: append([]string(nil), assertion.ArtifactIDs...),
			})
		}
	}
	if !found || len(answer.ContractAssertions) == 0 {
		return nil, errors.New("verification repair prompt has no accepted base")
	}
	return json.Marshal(answer)
}

func semanticsRepairPromptCandidate(graph planning.Graph) (json.RawMessage, error) {
	return semanticsPromptCandidate(graph, false)
}

func semanticsPromptCandidate(graph planning.Graph, includeHostInvariants bool) (json.RawMessage, error) {
	answer := semanticsPhaseAnswer{Relations: []semanticRelationAnswer{}}
	copyStrings := func(values []string) []string {
		result := make([]string, len(values))
		copy(result, values)
		return result
	}
	found := false
	for _, node := range graph.Nodes {
		if node.Phase != planning.PhaseSemantics || node.State != planning.NodeAccepted || node.Semantics == nil {
			continue
		}
		if found {
			return nil, errors.New("semantics repair prompt base is ambiguous")
		}
		found = true
		for _, relation := range node.Semantics.Relations {
			if relation.Kind == "supported-operators" && !includeHostInvariants {
				continue // host-derived and recompiled after the model delta
			}
			relationIDs := copyStrings(relation.RelationIDs)
			if !includeHostInvariants {
				relationIDs = slices.DeleteFunc(relationIDs, func(id string) bool {
					return slices.ContainsFunc(node.Semantics.Relations, func(candidate planning.SemanticRelation) bool {
						return candidate.ID == id && candidate.Kind == "supported-operators"
					})
				})
			}
			answer.Relations = append(answer.Relations, semanticRelationAnswer{
				ID: relation.ID, Kind: relation.Kind, SubjectSourceID: relation.SubjectSourceID,
				SourceIDs: copyStrings(relation.SourceIDs), RelationIDs: relationIDs,
				Operators: copyStrings(relation.Operators),
			})
		}
	}
	if !found {
		return nil, errors.New("semantics repair prompt has no accepted base")
	}
	return json.Marshal(answer)
}

func semanticHostInvariantReviewCandidate(graph planning.Graph) (json.RawMessage, error) {
	type hostInvariantDocument struct {
		Authority      string                   `json:"authority"`
		DerivationRule string                   `json:"derivation_rule"`
		Relations      []semanticRelationAnswer `json:"relations"`
	}
	document := hostInvariantDocument{
		Authority:      "coordinator-derived",
		DerivationRule: "compile-semantic-host-invariants-v1",
		Relations:      []semanticRelationAnswer{},
	}
	found := false
	for _, node := range graph.Nodes {
		if node.Phase != planning.PhaseSemantics || node.State != planning.NodeAccepted || node.Semantics == nil {
			continue
		}
		if found {
			return nil, errors.New("semantics host-invariant review base is ambiguous")
		}
		found = true
		for _, relation := range node.Semantics.Relations {
			if relation.Kind != "supported-operators" {
				continue
			}
			document.Relations = append(document.Relations, semanticRelationAnswer{
				ID: relation.ID, Kind: relation.Kind, SubjectSourceID: relation.SubjectSourceID,
				SourceIDs: append([]string(nil), relation.SourceIDs...), RelationIDs: append([]string(nil), relation.RelationIDs...),
				Operators: append([]string(nil), relation.Operators...),
			})
		}
	}
	if !found {
		return nil, errors.New("semantics host-invariant review base has no accepted semantics")
	}
	return json.Marshal(document)
}

func architectureRepairPromptCandidate(graph planning.Graph) (json.RawMessage, error) {
	answer := architecturePhaseAnswer{Components: []architectureComponentAnswer{}}
	copyStrings := func(values []string) []string {
		result := make([]string, len(values))
		copy(result, values)
		return result
	}
	found := false
	for _, node := range graph.Nodes {
		if node.Phase != planning.PhaseArchitecture || node.State != planning.NodeAccepted || node.Architecture == nil {
			continue
		}
		if found {
			return nil, errors.New("architecture repair prompt base is ambiguous")
		}
		found = true
		for _, component := range node.Architecture.Components {
			answer.Components = append(answer.Components, architectureComponentAnswer{
				ID: component.ID, SemanticRelationIDs: copyStrings(component.SemanticRelationIDs),
			})
		}
	}
	if !found {
		return nil, errors.New("architecture repair prompt has no accepted base")
	}
	return json.Marshal(answer)
}
