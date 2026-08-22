package coordinator

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"slices"

	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/repair"
	"codeflux.dev/codeflux/internal/retrievalgate"
	"codeflux.dev/codeflux/internal/storage"
)

// PIPE-145al ("Record patch- and epoch-scoped memory influence"). Depends
// on PIPE-145ak (repair_memory_eligibility.go): influence can only be
// recorded for a repair.MemoryContext that PIPE-145ak's
// EligibleRepairMemoryContext actually admitted, never for a hand-built
// value a caller merely labelled eligible.
//
// This composes, rather than reimplements, three existing pieces: MEM-033's
// exposure relation (already written by RecordEligibleRepairMemoryExposure)
// is checked here so influence cannot be recorded for something never
// actually shown; (*storage.Repositories).RecordEpisodeMemoryInfluence
// (MEM-004a, wave-1's PIPE-056) records the action/justification exactly as
// it does for the general run; and
// (*storage.Repositories).RecordRepairMemoryInfluenceLink (this ticket's
// migration 000102) binds that same influence event to the repair epoch and
// staged candidate it was exercised against.

// ErrRepairMemoryInfluenceIneligible is returned when the caller passes a
// repair.MemoryContext that was never actually admitted by
// DecideRepairMemoryEligibility (Eligible or AdvisoryOnly false) --
// recording influence for it would let repair context quietly carry memory
// that was never eligible, exactly the failure mode PIPE-145ak/al exist to
// prevent.
var ErrRepairMemoryInfluenceIneligible = errors.New("repair memory influence: candidate was never admitted into repair context")

// ErrRepairMemoryInfluenceUnexposed is returned when the memory item's
// artifact carries no MEM-033 exposure relation to the named episode -- an
// item that was never actually shown to this run cannot honestly have
// influenced it.
var ErrRepairMemoryInfluenceUnexposed = errors.New("repair memory influence: candidate was never exposed to this episode")

// RecordRepairMemoryInfluenceRequest is everything recording one epoch/
// candidate-scoped influence fact needs.
type RecordRepairMemoryInfluenceRequest struct {
	// Memory must be a value EligibleRepairMemoryContext produced (or one
	// carrying the same Eligible/AdvisoryOnly guarantee) -- never a
	// hand-built literal.
	Memory              repair.MemoryContext
	EpisodeID           domain.EpisodeID
	EpochID             domain.RepairEpochID
	StagedCandidateHash domain.ContentHash
	FindingGroupID      *domain.RepairGroupID
	Action              retrievalgate.AgentInfluenceAction
	Justification       string
	ProvenanceHash      domain.ContentHash
}

// RecordRepairMemoryInfluence is PIPE-145al's entry point.
//
// Refuses (before writing anything) a candidate this run's own eligibility
// decision never admitted, and a candidate whose artifact was never exposed
// to this episode. Otherwise records the influence event through the
// existing MEM-004a path and links it to this epoch's staged candidate,
// idempotently: recording the identical influence twice returns the same
// link both times rather than erroring or duplicating.
func RecordRepairMemoryInfluence(
	ctx context.Context, repositories *storage.Repositories, request RecordRepairMemoryInfluenceRequest,
) (storage.RepairMemoryInfluenceLink, error) {
	if !request.Memory.Eligible || !request.Memory.AdvisoryOnly {
		return storage.RepairMemoryInfluenceLink{}, ErrRepairMemoryInfluenceIneligible
	}
	revisionID, err := domain.ParseMemoryArtifactRevisionID(request.Memory.RevisionID)
	if err != nil {
		return storage.RepairMemoryInfluenceLink{}, err
	}
	revision, err := repositories.GetMemoryArtifactRevision(ctx, revisionID)
	if err != nil {
		return storage.RepairMemoryInfluenceLink{}, err
	}
	lineage, err := repositories.GetMemoryArtifactLineage(ctx, revision.ArtifactID)
	if err != nil {
		return storage.RepairMemoryInfluenceLink{}, err
	}
	if !slices.Contains(lineage.SupportingEpisodes, request.EpisodeID) {
		return storage.RepairMemoryInfluenceLink{}, ErrRepairMemoryInfluenceUnexposed
	}

	digest := sha256.Sum256([]byte(request.EpisodeID.String() + "\x00" + request.Memory.ID + "\x00" + request.EpochID.String()))
	influenceEventID := "repair-influence-event-" + hex.EncodeToString(digest[:])
	event, err := repositories.RecordEpisodeMemoryInfluence(ctx, storage.RecordEpisodeMemoryInfluence{
		ID: influenceEventID, EpisodeID: request.EpisodeID, CandidateID: request.Memory.ID,
		Action: request.Action, JustificationRedacted: request.Justification,
		IdempotencyKey: influenceEventID,
	})
	if err != nil {
		return storage.RepairMemoryInfluenceLink{}, err
	}
	return repositories.RecordRepairMemoryInfluenceLink(ctx, storage.RecordRepairMemoryInfluenceLink{
		InfluenceEventID: event.ID, EpochID: request.EpochID, StagedCandidateHash: request.StagedCandidateHash,
		FindingGroupID: request.FindingGroupID, ProvenanceHash: request.ProvenanceHash,
	})
}
