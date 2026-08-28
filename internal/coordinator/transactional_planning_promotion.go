package coordinator

import (
	"context"
	"encoding/json"
	"fmt"

	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/planning"
	"codeflux.dev/codeflux/internal/storage"
)

type canonicalPlanningReviewOutcome struct {
	Promoted bool
	Blocked  *storage.BlockedPlanningRepair
}

// ApplyCanonicalReview seals L9 against the prepared candidate. A clearance
// performs the sole frontier mutation through the storage CAS. A blocker
// returns a typed next-batch input while leaving the accepted frontier intact.
func (manager transactionalPlanningRepairManager) ApplyCanonicalReview(
	ctx context.Context,
	projectID domain.ProjectID,
	prepared preparedPlanningRepairCandidate,
	phase planning.PhaseKind,
	review canonicalPlanningReviewResult,
	repairTurnIDs []string,
	compileOptions *planning.CompileOptions,
) (canonicalPlanningReviewOutcome, error) {
	if manager.repositories == nil || projectID.IsZero() || prepared.Epoch.Epoch.ID.IsZero() ||
		!isCanonicalSHA256(review.ResponseHash) || !isCanonicalSHA256(review.DimensionsHash) ||
		!isCanonicalSHA256(review.FindingsHash) || !isCanonicalSHA256(review.ReviewerConfigurationHash) || !isCanonicalSHA256(review.ProvenanceHash) {
		return canonicalPlanningReviewOutcome{}, fmt.Errorf("apply canonical planning review: incomplete bound review")
	}
	reviewID := "canonical-planning-review-" + textSHA(prepared.Epoch.Epoch.ID.String() + "\x00" + prepared.CandidateHash.String() + "\x00" + review.ResponseHash)[:24]
	responseHash, _ := domain.ParseContentHash(review.ResponseHash)
	dimensionsHash, _ := domain.ParseContentHash(review.DimensionsHash)
	findingsHash, _ := domain.ParseContentHash(review.FindingsHash)
	reviewerConfigurationHash, _ := domain.ParseContentHash(review.ReviewerConfigurationHash)
	provenanceHash, _ := domain.ParseContentHash(review.ProvenanceHash)
	cleared := review.Answer.Verdict == "cleared" && len(review.Answer.Findings) == 0
	payload, err := json.Marshal(struct {
		Phase  planning.PhaseKind   `json:"phase"`
		Answer planningReviewAnswer `json:"answer"`
	}{Phase: phase, Answer: review.Answer})
	if err != nil {
		return canonicalPlanningReviewOutcome{}, err
	}
	if err := manager.repositories.RecordCanonicalEpochReviewWithPayload(ctx, storage.CanonicalEpochReviewWithPayload{
		Review: storage.CanonicalEpochReview{
			RepairEpochReview:     storage.RepairEpochReview{ID: reviewID, ProjectID: projectID, EpochID: prepared.Epoch.Epoch.ID, CandidateHash: prepared.CandidateHash, ResponseHash: responseHash, DimensionsHash: dimensionsHash, ProvenanceHash: provenanceHash, Cleared: cleared},
			AuthorityManifestHash: prepared.Epoch.Authority.AuthorityHash, GoodManifestHash: prepared.Epoch.Authority.GoodHash,
			ReviewerConfigurationHash: reviewerConfigurationHash, FindingsHash: findingsHash,
		}, PayloadHash: planningHash(string(payload)), PayloadRedactedJSON: string(payload),
	}); err != nil {
		return canonicalPlanningReviewOutcome{}, err
	}
	gateID := "canonical-planning-gate-" + textSHA(prepared.Epoch.Epoch.ID.String() + "\x00L9\x00" + prepared.CandidateHash.String() + "\x00" + review.ResponseHash)[:24]
	if err := manager.repositories.RecordCanonicalGateResult(ctx, storage.CanonicalGateResult{
		RepairGateResult: storage.RepairGateResult{ID: gateID, ProjectID: projectID, EpochID: prepared.Epoch.Epoch.ID, CandidateHash: prepared.CandidateHash, Level: 9, GateKeyHash: planningHash("planning-L9-v1"), ResultHash: responseHash, Passed: cleared, ReviewID: reviewID},
		Binding:          domain.RepairGateBinding{CandidateHash: prepared.CandidateHash, AuthorityManifestHash: prepared.Epoch.Authority.AuthorityHash, OracleManifestHash: prepared.Epoch.Authority.OracleHash, EnvironmentHash: prepared.EnvironmentHash, ResultHash: responseHash},
	}); err != nil {
		return canonicalPlanningReviewOutcome{}, err
	}
	if !cleared {
		findings := make([]storage.RecordPlanningHostileReview, 0, len(review.Answer.Findings))
		for _, finding := range review.Answer.Findings {
			blocks := finding.Disposition == "confirmed" && (finding.Severity == "blocker" || finding.Severity == "high")
			if !blocks {
				continue
			}
			findings = append(findings, storage.RecordPlanningHostileReview{
				FindingID: finding.ID, Severity: finding.Severity, ArtifactSpanRedacted: finding.ArtifactSpan,
				InvariantRedacted: finding.Invariant, CounterexampleRedacted: finding.Counterexample,
				RegressionRedacted: finding.Regression, Disposition: finding.Disposition, BlocksSuccessors: blocks,
			})
		}
		blocked := storage.BlockedPlanningRepair{Graph: prepared.Graph, ReviewID: reviewID, Phase: phase, Findings: findings, Attempt: 1, Report: review.Answer.Report}
		return canonicalPlanningReviewOutcome{Blocked: &blocked}, nil
	}
	if len(repairTurnIDs) == 0 {
		return canonicalPlanningReviewOutcome{}, fmt.Errorf("apply canonical planning review: cleared review omitted repair turn lineage")
	}
	current, err := manager.repositories.LoadCanonicalRepairEpochByID(ctx, projectID, prepared.Epoch.Epoch.ID)
	if err != nil {
		return canonicalPlanningReviewOutcome{}, err
	}
	if current.Epoch.State == domain.RepairEpochStateReviewing {
		if _, err := manager.repositories.TransitionRepairEpoch(ctx, projectID, prepared.Epoch.Epoch.ID, domain.RepairEpochStateReviewing, domain.RepairEpochStatePromotable, responseHash); err != nil {
			return canonicalPlanningReviewOutcome{}, err
		}
	} else if current.Epoch.State != domain.RepairEpochStatePromotable {
		return canonicalPlanningReviewOutcome{}, fmt.Errorf("apply canonical planning review: epoch state %s is not reviewable", current.Epoch.State)
	}
	promotionID, err := domain.NewPromotionID()
	if err != nil {
		return canonicalPlanningReviewOutcome{}, err
	}
	promotion := domain.Promotion{ID: promotionID, EpochID: prepared.Epoch.Epoch.ID, ExpectedFrontierHash: prepared.Epoch.Epoch.ExpectedFrontierHash, CandidateHash: prepared.CandidateHash, ClearedReviewHash: responseHash, ProvenanceHash: provenanceHash, Status: domain.PromotionStatusPromoted}
	promotionInput := storage.PromoteCanonicalRepairEpoch{
		ProjectID: projectID, Promotion: promotion, FinalRevisionID: prepared.Revision.ID,
		SealedReviewID: reviewID, AuthorityManifestHash: prepared.Epoch.Authority.AuthorityHash,
		EnvironmentHash: prepared.EnvironmentHash, ReviewerConfigurationHash: reviewerConfigurationHash,
		FindingsHash: findingsHash, RepairPlanningTurnIDs: repairTurnIDs, CandidateGraphRedactedJSON: prepared.GraphJSON,
	}
	if phase == planning.PhaseExecution {
		if compileOptions == nil {
			return canonicalPlanningReviewOutcome{}, fmt.Errorf("apply canonical planning review: execution promotion omitted compile policy")
		}
		compiled, err := planning.Compile(prepared.Graph, *compileOptions)
		if err != nil {
			return canonicalPlanningReviewOutcome{}, fmt.Errorf("apply canonical planning review: deterministic compilation: %w", err)
		}
		promotionInput.CompiledPlanSHA256 = compiled.PlanSHA256
		promotionInput.CompiledPlanRedactedJSON = string(compiled.CanonicalJSON)
		promotionInput.CompilePolicyID = compiled.CompilePolicyID
		promotionInput.CompilePolicySHA256 = compiled.CompilePolicySHA256
	} else if compileOptions != nil {
		return canonicalPlanningReviewOutcome{}, fmt.Errorf("apply canonical planning review: non-execution promotion supplied compile policy")
	}
	if _, err := manager.repositories.PromoteOrLoadCanonicalRepairEpoch(ctx, promotionInput); err != nil {
		return canonicalPlanningReviewOutcome{}, err
	}
	return canonicalPlanningReviewOutcome{Promoted: true}, nil
}
