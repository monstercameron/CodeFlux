package coordinator

import (
	"context"
	"encoding/json"
	"fmt"

	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/repair"
)

type repairStagingStore interface {
	RecordPatchProposal(context.Context, domain.ProjectID, domain.PatchProposal) error
	RecordStagedRevision(context.Context, domain.ProjectID, domain.StagedRevision) error
}

type stageRepairPatchInput struct {
	ProjectID, EpochProjectID domain.ProjectID
	EpochID                   domain.RepairEpochID
	PatchID                   domain.PatchProposalID
	StagedID                  domain.StagedRevisionID
	Sequence                  uint64
	Proposal                  repair.PatchProposal
	ProposalRules             repair.ProposalRules
	EffectsInput              repair.EffectsInput
	Allowed                   repair.SurfaceSet
	Budget                    repair.PatchBudget
	CandidateHash             domain.ContentHash
	ProvenanceHash            domain.ContentHash
	FindingIDs                map[string]domain.FindingID
}

func stageRepairPatch(ctx context.Context, store repairStagingStore, input stageRepairPatchInput) (repair.ObservedEffects, error) {
	if store == nil || input.ProjectID.IsZero() || input.ProjectID != input.EpochProjectID || input.EpochID.IsZero() || input.PatchID.IsZero() || input.StagedID.IsZero() || input.Sequence < 2 || input.CandidateHash.IsZero() || input.ProvenanceHash.IsZero() {
		return repair.ObservedEffects{}, fmt.Errorf("stage repair patch: invalid durable boundary")
	}
	if err := input.Proposal.Validate(input.ProposalRules); err != nil {
		return repair.ObservedEffects{}, err
	}
	effects, err := repair.DeriveObservedEffects(input.EffectsInput)
	if err != nil {
		return repair.ObservedEffects{}, err
	}
	if err := repair.CheckPatchScope(input.ProposalRules.ExpectedBaseHash, input.Proposal.BaseHash, effects.Writes, input.Proposal.PredictedWrites, input.Allowed); err != nil {
		return repair.ObservedEffects{}, err
	}
	if err := repair.EvaluateBudget(input.Budget, repair.PatchEffects{Writes: effects.Writes, ChangedLines: effects.ChangedLines, PublicAPIChanged: effects.PublicAPIChanged, SchemaChanged: effects.SchemaChanged, DependencyChanged: effects.DependencyChanged}); err != nil {
		return repair.ObservedEffects{}, err
	}
	baseHash, _ := domain.ParseContentHash(input.Proposal.BaseHash)
	readsHash := hashRepairValue(input.Proposal.PredictedReads.Items())
	writesHash := hashRepairValue(input.Proposal.PredictedWrites.Items())
	testsHash := hashRepairValue(input.Proposal.TestsChanged)
	assumptionsHash := hashRepairValue(input.Proposal.Assumptions)
	patchHash, _ := domain.ParseContentHash(textSHA(input.Proposal.Patch))
	findingIDs := make([]domain.FindingID, 0, len(input.Proposal.FindingIDs))
	for _, raw := range input.Proposal.FindingIDs {
		id, found := input.FindingIDs[raw]
		if !found || id.IsZero() {
			return repair.ObservedEffects{}, fmt.Errorf("stage repair patch: missing durable finding identity %q", raw)
		}
		findingIDs = append(findingIDs, id)
	}
	proposal := domain.PatchProposal{ID: input.PatchID, EpochID: input.EpochID, BaseHash: baseHash, FindingIDs: findingIDs, PredictedReadHash: readsHash, PredictedWriteHash: writesHash, PatchHash: patchHash, TestsHash: testsHash, AssumptionsHash: assumptionsHash, ProvenanceHash: input.ProvenanceHash, Outcome: domain.PatchOutcomeApplied}
	if err := store.RecordPatchProposal(ctx, input.ProjectID, proposal); err != nil {
		return repair.ObservedEffects{}, err
	}
	staged := domain.StagedRevision{ID: input.StagedID, EpochID: input.EpochID, Sequence: input.Sequence, ParentHash: baseHash, ContentHash: input.CandidateHash, PatchProposalID: &input.PatchID, Status: domain.StagedRevisionStatusCandidate, ProvenanceHash: input.ProvenanceHash}
	if err := store.RecordStagedRevision(ctx, input.ProjectID, staged); err != nil {
		return repair.ObservedEffects{}, err
	}
	return effects, nil
}

func hashRepairValue(value any) domain.ContentHash {
	encoded, _ := json.Marshal(value)
	hash, _ := domain.ParseContentHash(textSHA(string(encoded)))
	return hash
}
