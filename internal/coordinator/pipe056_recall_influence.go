package coordinator

import (
	"context"
	"encoding/json"
	"fmt"

	"codeflux.dev/codeflux/internal/atomdoc"
	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/fingerprint"
	"codeflux.dev/codeflux/internal/retrieval/recallkey"
	"codeflux.dev/codeflux/internal/retrievalgate"
	"codeflux.dev/codeflux/internal/storage"
)

// recordRecalledAtomInfluence is PIPE-056's recall-time half: for every
// contract this run's recall stage decided against the atom registry (the
// SAME registryContractIndex lookup classifyReuseRegret above already
// performs), it records the accept/reject fact through
// internal/retrieval.Service.RecordAtomRecallInfluence -- the bridge onto
// the sealed, existing retrieval.Service.RecordInfluence path -- so a
// recalled atom's reuse or refusal is auditable and, once
// mirrorRegisteredAtomAsMemoryReference has promoted its mirror to
// authority-bearing maturity, its influence lineage is walkable exactly the
// way §31 requires for a general memory item.
//
// "Accepted" and "rejected" map onto recall's own two decisions, taken
// AFTER PIPE-052's admitReuseDecisions downgrade so a contract-hash match
// this run's own verification did not hold this attempt for is correctly
// recorded rejected, not accepted:
//
//   - Decision == "reuse": recall's own artifact-based search matched this
//     contract, this run's own re-verification held for it, and the
//     registry independently has the same exact contract hash -- accepted.
//   - Decision == "write" (which classifyReuseRegret's own "recall-miss"
//     case above already flags): the registry has an exact contract-hash
//     match for this contract, and recall did not use it -- either because
//     its own artifact-based search missed it, or because PIPE-052 refused
//     an otherwise-matched candidate. Either way, the registry's candidate
//     was available and was not reused: rejected. This IS the auditable
//     half the ticket asks for; a rejection is not a non-event.
//
// A contract with no corresponding registry admission (PIPE-055's
// "registry-gap" case) has nothing to record influence FOR -- nothing was
// ever deposited, so there is no candidate whose disposition this could
// honestly log -- and is silently skipped, the same posture
// classifyReuseRegret already takes for that case.
//
// Best-effort throughout: a task with no durable exact-fingerprint binding
// (MEM-001; most fixtures, and any task preflighted before that ticket
// landed) or a coordinator built without a retrieval.Service (most
// fixtures; see AgentExecution.retrieval's own doc comment) records
// nothing, exactly like every other best-effort read/write in this
// package's recall stage.
func (execution *AgentExecution) recordRecalledAtomInfluence(
	ctx context.Context,
	scope agentScope,
	wanted map[string]producedFunction,
	decisions map[string]recallDecision,
	registry map[atomdoc.ContractHash]storage.AtomDocumentationRevision,
) {
	if execution == nil || execution.repositories == nil || execution.retrieval == nil {
		return
	}
	if len(registry) == 0 || len(decisions) == 0 || scope.taskID.IsZero() || scope.projectID.IsZero() {
		return
	}
	binding, err := execution.repositories.GetTaskExactFingerprintBinding(ctx, scope.taskID)
	if err != nil || binding.FingerprintJSON == "" {
		return
	}
	var exact fingerprint.ExactFingerprint
	if err := json.Unmarshal([]byte(binding.FingerprintJSON), &exact); err != nil {
		return
	}
	boundary := domain.MemoryQueryProjectBoundary{Project: scope.projectID}
	queryID := "atom-recall-influence:" + scope.taskID.String() + ":" + scope.revision

	for name, decision := range decisions {
		function, ok := wanted[name]
		if !ok {
			continue
		}
		hash := recallkey.ComputeContractHash(normalizeWantedContract(function))
		found, ok := registry[hash]
		if !ok {
			// PIPE-055 registry-gap: nothing to record influence for.
			continue
		}
		revision, ok := execution.findAtomReferenceMemoryRevision(ctx, scope, found.AtomID)
		if !ok {
			// The matching atom was never mirrored (registered before this
			// bridge existed, or the mirror itself failed) -- best-effort.
			continue
		}
		action := retrievalgate.AgentInfluenceActionRejected
		justification := fmt.Sprintf(
			"recall wrote %s instead of reusing the registry's exact contract-hash match (atom %s): %s",
			name, found.AtomID, decision.Justification)
		if decision.Decision == "reuse" {
			action = retrievalgate.AgentInfluenceActionUsed
			justification = fmt.Sprintf(
				"recall reused %s's exact contract-hash match for %s (source artifact %s)",
				found.AtomID, name, decision.MatchedArtifact)
		}
		if err := execution.retrieval.RecordAtomRecallInfluence(
			ctx, queryID, scope.projectID, scope.taskID, boundary, exact,
			revision, action, justification,
		); err != nil {
			tracef("memory", "atom recall influence not recorded for %s: %s", name, err)
		}
	}
}

// findAtomReferenceMemoryRevision reads back the mirror
// mirrorRegisteredAtomAsMemoryReference wrote for one registered atom,
// scoped to this project and repository -- the same bound
// discoverByKind(..., MemoryArtifactKindExecutableAtomReference, ...) uses
// in internal/retrieval, so a caller here sees exactly the candidate set
// RunPreWorkGate itself would have discovered.
func (execution *AgentExecution) findAtomReferenceMemoryRevision(
	ctx context.Context, scope agentScope, atomID domain.AtomID,
) (storage.MemoryArtifactRevisionRecord, bool) {
	if scope.repositoryID.IsZero() {
		return storage.MemoryArtifactRevisionRecord{}, false
	}
	revisions, err := execution.repositories.ListMemoryArtifactRevisionsByRepositoryAndKind(
		ctx, scope.projectID, scope.repositoryID, domain.MemoryArtifactKindExecutableAtomReference)
	if err != nil {
		return storage.MemoryArtifactRevisionRecord{}, false
	}
	for _, candidate := range revisions {
		if candidate.Content.AtomReference != nil && candidate.Content.AtomReference.Atom == atomID {
			return candidate, true
		}
	}
	return storage.MemoryArtifactRevisionRecord{}, false
}
