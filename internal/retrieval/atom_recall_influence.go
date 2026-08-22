package retrieval

import (
	"context"
	"errors"

	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/fingerprint"
	"codeflux.dev/codeflux/internal/retrievalgate"
	"codeflux.dev/codeflux/internal/storage"
)

// RecordAtomRecallInfluence closes PIPE-056: "record influence through the
// existing retrieval.RecordInfluence path when a recalled atom is accepted
// or rejected... use that path; do not build a second one."
//
// Why this could not simply call RecordInfluence directly before now:
// InfluentialMemoryItem's decision field is unexported and produced only by
// RunPreWorkGate's own discovery-then-eligibility pass, over
// domain.MemoryArtifactKindExecutableAtomReference revisions -- a substrate
// nothing wrote into until PIPE-056's registration-time mirror
// (internal/coordinator's mirrorRegisteredAtomAsMemoryReference). A
// contract-hash match found by the pipeline's OWN atom-registry recall
// (internal/coordinator/agent_stage_recall.go's bindRecallDecisions,
// against internal/coordinator's separate atom_documentation_revisions
// registry) is therefore never itself an InfluentialMemoryItem, and could
// never honestly reach RecordInfluence.
//
// This function is the bridge, not a second path: given one caller-
// identified ExecutableAtomReference revision (the atom recall's own
// registry lookup already found), it runs the EXACT SAME
// retrievalgate.EvaluateEligibility sequence RunPreWorkGate runs for every
// other discovered candidate -- no fabricated eligibility, no bypassed
// gate -- logs the candidate and its decision through the same storage
// calls RunPreWorkGate itself uses (so the audit trail is indistinguishable
// from an ordinary discovery), and only then calls the sealed
// Service.RecordInfluence below.
//
// It does not call RunPreWorkGate itself: that would log a second, full
// discovery pass (and a fallback row on every candidate not otherwise
// discovered) for every atom-recall decision a run makes, which is neither
// what happened (this candidate was found by the atom registry, not by
// project-memory discovery) nor bounded the way recall's own decision loop
// needs. One query row is shared across every candidate this recall pass
// evaluates -- see queryID -- exactly mirroring RunPreWorkGate's one
// query/many candidates shape.
//
// Idempotent by construction, not by a special case: candidateID and
// decisionID are both deterministically derived from queryID and the
// revision ID (deriveCandidateID, deriveDecisionID, both already used by
// RunPreWorkGate/RecordInfluence), so calling this twice for the same
// queryID, revision, and outcome produces the identical row twice -- the
// second write's primary-key collision surfaces as storage.ErrConflict,
// which this function treats as "already recorded," not as a failure.
func (service *Service) RecordAtomRecallInfluence(
	ctx context.Context,
	queryID string,
	projectID domain.ProjectID,
	taskID domain.TaskID,
	boundary domain.MemoryQueryProjectBoundary,
	task fingerprint.ExactFingerprint,
	revision storage.MemoryArtifactRevisionRecord,
	action retrievalgate.AgentInfluenceAction,
	justification string,
) error {
	if service == nil || service.store == nil {
		return errors.New("retrieval service is unavailable")
	}
	if queryID == "" {
		return errors.New("atom recall influence query ID must not be empty")
	}
	if err := boundary.Validate(); err != nil {
		return err
	}
	if err := task.Validate(); err != nil {
		return err
	}
	if boundary.Project != projectID {
		return errors.New("project boundary must match the recall's own project")
	}

	var taskIDPointer *domain.TaskID
	if !taskID.IsZero() {
		id := taskID
		taskIDPointer = &id
	}
	if err := service.store.CreateMemoryRetrievalQuery(ctx, storage.CreateMemoryRetrievalQuery{
		ID: queryID, ProjectID: projectID, TaskID: taskIDPointer,
		FingerprintSchemaVersion: int(task.SchemaVersion),
		QueryKind:                storage.RetrievalQueryApplicabilityFilter,
	}); err != nil && !errors.Is(err, storage.ErrConflict) {
		return err
	}

	candidate, err := service.buildEligibilityCandidate(ctx, revision, projectID)
	if err != nil {
		return err
	}
	decision, err := retrievalgate.EvaluateEligibility(candidate, boundary, task)
	if err != nil {
		return err
	}

	candidateID := deriveCandidateID(queryID, revision.RevisionID)
	if err := service.store.CreateMemoryRetrievalCandidate(ctx, storage.CreateMemoryRetrievalCandidate{
		ID: candidateID, QueryID: queryID, RevisionID: revision.RevisionID, Rank: 1,
		Channels: []storage.MemoryRetrievalCandidateSource{storage.RetrievalCandidateApplicabilityPass},
	}); err != nil && !errors.Is(err, storage.ErrConflict) {
		return err
	}

	if !decision.Eligible {
		detail := boundedReasonDetail(decision.Detail)
		err := service.store.CreateMemoryRetrievalDecision(ctx, storage.CreateMemoryRetrievalDecision{
			ID: deriveDecisionID(candidateID), CandidateID: candidateID,
			Decision: "rejected", ReasonKind: storage.MemoryRetrievalDecisionReason(decision.Reason),
			ReasonDetailRedacted: &detail,
		})
		if err != nil && !errors.Is(err, storage.ErrConflict) {
			return err
		}
		// Not RecordInfluence's own error shape (that is reserved for a
		// caller trying to record influence for a candidate this function's
		// own eligibility pass just refused): this durably records the
		// eligibility refusal exactly as RunPreWorkGate would have, and
		// reports it plainly so the caller's best-effort posture (matching
		// every other registration write in internal/coordinator) can trace
		// why nothing further happened without a silent no-op.
		return errAtomCandidateIneligible
	}

	item := InfluentialMemoryItem{
		CandidateID: candidateID, RevisionID: revision.RevisionID, Kind: revision.Kind,
		decision: decision,
	}
	if err := service.RecordInfluence(ctx, item, action, justification); err != nil &&
		!errors.Is(err, storage.ErrConflict) {
		return err
	}
	return nil
}

// errAtomCandidateIneligible is RecordAtomRecallInfluence's own sentinel for
// the (durably recorded) case where the mirrored atom candidate does not
// currently pass retrievalgate's eligibility gates -- most commonly because
// its memory-artifact maturity has not yet been promoted to an authority-
// bearing state. This is a real, honest outcome, never a fabricated one:
// eligibility is not waived for atom candidates.
var errAtomCandidateIneligible = errors.New(
	"atom candidate is not currently eligible for recorded influence")
