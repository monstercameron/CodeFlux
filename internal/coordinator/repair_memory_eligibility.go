package coordinator

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"

	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/repair"
	"codeflux.dev/codeflux/internal/storage"
)

// PIPE-145ak ("Inject only eligible authority-bearing project memory into
// repair context slicing").
//
// internal/repair/context.go's SlicePatchContext already REFUSES a
// repair.MemoryContext whose Eligible or AdvisoryOnly field is false, or
// whose ProjectID does not match the epoch's own -- that is a defensive
// invariant check on already-decided input, and it is correct as it stands.
// What was missing is the PRODUCER: nothing anywhere in this tree ever
// constructs a repair.MemoryContext (grep confirms no production or test
// caller exists outside context_effects_test.go's hand-built fixtures), so
// the eligibility rules that exist elsewhere -- MEM-009's approval gate on
// untrusted repository text, MEM-012/013/013a's candidacy funnel refusing
// agent_self_report / unattributed / unapproved sources, and MEM-018's
// "advisory only through the send-back for the gate that already failed" --
// never actually reached repair context, because nothing composed them into
// one.
//
// This file is that composition. It deliberately does NOT re-implement
// MEM-009/012/013/013a: those gates run once, at memory-creation time, and
// are permanent -- anything reachable through
// storage.EligibleMemoryCandidate (MEM-004's durable eligible set,
// eligible_memory_preflight.go's own source of truth for the general run)
// already passed them. Re-deriving source admissibility here would be a
// second, divergent copy of a decision this codebase already makes once and
// durably. What this file adds on top, because repair context has a rule
// none of those already enforce, is: only MemoryArtifactKindAdvisoryPattern
// may ever reach repair context (repair memory is categorically advisory,
// never MUST- or committed-GOOD-equivalent authority -- the ticket's own
// words), the candidate must belong to the same project as the repair
// epoch, and MEM-018's send-back timing rule
// (DecideAdvisoryPatternAdmission, mem018_advisory_pattern_admission.go)
// gates WHEN it may be shown.

// RepairMemoryCandidate is one already-resolved fact set
// DecideRepairMemoryEligibility needs. It is resolved by
// LoadEligibleRepairMemoryCandidates from
// storage.EligibleMemoryCandidate + GetMemoryArtifactRevision +
// GetMemoryArtifactProject, so the decision itself stays pure and total --
// no I/O, no clock -- unit-testable without a database, the same shape
// mem018_advisory_pattern_admission.go's DecideAdvisoryPatternAdmission
// already uses and for the same reason.
type RepairMemoryCandidate struct {
	CandidateID       string
	RevisionID        string
	ContentHash       string
	ArtifactProjectID string
	Kind              domain.MemoryArtifactKind
	// IndexedGate is only meaningful when Kind is
	// MemoryArtifactKindAdvisoryPattern; empty otherwise.
	IndexedGate string
}

// RepairMemoryEligibilityRequest is the repair-epoch side of the decision:
// which project this epoch belongs to, which gate is sending work back
// right now, how many times it has already failed in this run, and (once
// admitted) which episode the resulting exposure records attach to.
type RepairMemoryEligibilityRequest struct {
	ProjectID        string
	RelevantSurfaces repair.SurfaceSet
	SendBackGate     string
	GateFailureCount uint64
	EpisodeID        domain.EpisodeID
}

// RepairMemoryEligibilityDecision is this ticket's answer for one
// candidate: whether it may reach repair context, and why -- so a refusal
// is auditable rather than a silent drop, matching
// AdvisoryPatternAdmissionDecision's own shape.
type RepairMemoryEligibilityDecision struct {
	Admit  bool
	Reason string
}

// DecideRepairMemoryEligibility applies, in order, every rule that
// disqualifies a candidate from repair context outright. The first rule a
// candidate fails is the one reported; later rules are not evaluated
// against a candidate already refused, matching
// DecideAdvisoryPatternAdmission's own short-circuit style.
func DecideRepairMemoryEligibility(candidate RepairMemoryCandidate, request RepairMemoryEligibilityRequest) RepairMemoryEligibilityDecision {
	if candidate.Kind != domain.MemoryArtifactKindAdvisoryPattern {
		return RepairMemoryEligibilityDecision{Reason: fmt.Sprintf(
			"repair context admits only advisory-pattern memory, never authority-bearing kind %q; "+
				"MUST and committed GOOD stay categorically separate from injected memory", candidate.Kind)}
	}
	if candidate.ArtifactProjectID == "" || request.ProjectID == "" || candidate.ArtifactProjectID != request.ProjectID {
		return RepairMemoryEligibilityDecision{Reason: fmt.Sprintf(
			"candidate belongs to project %q, not this repair epoch's project %q", candidate.ArtifactProjectID, request.ProjectID)}
	}
	admission := DecideAdvisoryPatternAdmission(AdvisoryPatternAdmissionRequest{
		IndexedGate:      candidate.IndexedGate,
		SendBackGate:     request.SendBackGate,
		GateFailureCount: request.GateFailureCount,
	})
	if !admission.Admit {
		return RepairMemoryEligibilityDecision{Reason: admission.Reason}
	}
	return RepairMemoryEligibilityDecision{Admit: true, Reason: admission.Reason}
}

// RepairMemoryExposureID deterministically identifies one candidate's
// exposure within one episode. It reuses the exact digest shape
// eligible_memory_preflight.go's recordReportedInfluence already uses for
// influence identity (sha256 of episode ID + NUL + candidate ID) so a
// repair exposure and a later influence report about the same
// candidate/episode pair are trivially correlatable without a lookup, and
// so PIPE-145al (recording patch/epoch-scoped memory influence, which
// depends on this ticket) has a stable identity to key on rather than
// inventing a second one.
func RepairMemoryExposureID(episodeID domain.EpisodeID, candidateID string) string {
	digest := sha256.Sum256([]byte(episodeID.String() + "\x00" + candidateID))
	return "repair-memory-exposure-" + hex.EncodeToString(digest[:])
}

// EligibleRepairMemoryContext converts every admitted candidate into a
// repair.MemoryContext and REFUSES every candidate
// DecideRepairMemoryEligibility does not admit by excluding it entirely --
// never by including it with Eligible=false. That is the failure mode this
// ticket exists to prevent: a caller building
// repair.ContextInput.Memory from this function's output can never
// accidentally hand SlicePatchContext an ineligible item, so
// SlicePatchContext's own defensive check (context.go's "ineligible or
// authority-bearing memory" refusal) has nothing left to refuse in
// practice -- it stays as the belt to this function's suspenders, not the
// only thing standing between an ineligible memory item and a patch prompt.
func EligibleRepairMemoryContext(
	candidates []RepairMemoryCandidate, request RepairMemoryEligibilityRequest,
) (admitted []repair.MemoryContext, refused int) {
	for _, candidate := range candidates {
		decision := DecideRepairMemoryEligibility(candidate, request)
		if !decision.Admit {
			refused++
			continue
		}
		admitted = append(admitted, repair.MemoryContext{
			ID:           candidate.CandidateID,
			RevisionID:   candidate.RevisionID,
			Hash:         candidate.ContentHash,
			ExposureID:   RepairMemoryExposureID(request.EpisodeID, candidate.CandidateID),
			ProjectID:    request.ProjectID,
			Surfaces:     request.RelevantSurfaces,
			Eligible:     true,
			AdvisoryOnly: true,
		})
	}
	return admitted, refused
}

// LoadEligibleRepairMemoryCandidates is the storage-composing half: it
// turns MEM-004's durable eligible set
// ((*storage.Repositories).ListEligibleMemoryForTask, the same read
// eligible_memory_preflight.go already uses for the general run) into the
// resolved RepairMemoryCandidate shape DecideRepairMemoryEligibility needs,
// by reading each candidate's revision and owning project.
//
// A revision or project that cannot be read is skipped rather than failing
// the whole call: an unreadable candidate cannot honestly be shown either
// way, and one bad row must not withhold every other eligible candidate
// from repair context.
//
// UNWIRED. Nothing in this tree calls it yet. The one place a repair
// attempt is actually about to run -- inside sendBack / AgentExecution.Run,
// internal/coordinator/agent_execution.go -- is reserved this session for
// the single wiring packet (see the fan-out coordination notes this task
// was given). This function plus EligibleRepairMemoryContext are the seam
// that call needs to make once that reservation lifts: load candidates,
// decide eligibility, hand the admitted set to
// repair.ContextInput.Memory before calling repair.SlicePatchContext.
// mem018_advisory_pattern_admission.go documents the identical block on the
// identical file for the general-run advisory path; this is the same
// situation for the repair path.
func LoadEligibleRepairMemoryCandidates(
	ctx context.Context, repositories *storage.Repositories, taskID domain.TaskID,
) ([]RepairMemoryCandidate, error) {
	eligible, err := repositories.ListEligibleMemoryForTask(ctx, taskID)
	if err != nil {
		return nil, err
	}
	candidates := make([]RepairMemoryCandidate, 0, len(eligible))
	for _, entry := range eligible {
		revision, err := repositories.GetMemoryArtifactRevision(ctx, entry.RevisionID)
		if err != nil {
			continue
		}
		projectID, found, err := repositories.GetMemoryArtifactProject(ctx, revision.ArtifactID)
		if err != nil || !found {
			continue
		}
		indexedGate := ""
		if revision.Kind == domain.MemoryArtifactKindAdvisoryPattern && revision.Content.AdvisoryPattern != nil {
			indexedGate = revision.Content.AdvisoryPattern.IndexedGate
		}
		candidates = append(candidates, RepairMemoryCandidate{
			CandidateID:       entry.CandidateID,
			RevisionID:        entry.RevisionID.String(),
			ContentHash:       revision.ContentSHA256,
			ArtifactProjectID: projectID.String(),
			Kind:              revision.Kind,
			IndexedGate:       indexedGate,
		})
	}
	return candidates, nil
}

// RecordEligibleRepairMemoryExposure writes the MEM-033 EXPOSED relation for
// every admitted candidate, at the point they are about to enter a patch
// prompt -- matching loadEligibleMemoryPreflight's own "written before the
// item reaches a prompt, best-effort" rule: a failure to record exposure
// must not fail the repair attempt (memory must never fail work that would
// otherwise succeed), but the conservative direction is to try, because an
// unrecorded exposure weakens a later independence check the same way it
// would for the general run.
func RecordEligibleRepairMemoryExposure(
	ctx context.Context, repositories *storage.Repositories, admitted []repair.MemoryContext, episodeID domain.EpisodeID,
) (exposureFailures int) {
	if episodeID.IsZero() {
		return len(admitted)
	}
	for _, item := range admitted {
		artifactRevisionID, err := domain.ParseMemoryArtifactRevisionID(item.RevisionID)
		if err != nil {
			exposureFailures++
			continue
		}
		revision, err := repositories.GetMemoryArtifactRevision(ctx, artifactRevisionID)
		if err != nil {
			exposureFailures++
			continue
		}
		if err := repositories.RecordMemoryArtifactEpisodeExposure(ctx, revision.ArtifactID, episodeID); err != nil {
			exposureFailures++
		}
	}
	return exposureFailures
}
