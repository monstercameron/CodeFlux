package coordinator

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"

	"codeflux.dev/codeflux/internal/repair"
)

type integratedRepairReviewRequest struct {
	CandidateHash, AuthorityManifestHash, GOODManifestHash string
	ReviewerConfigurationHash, EnvironmentHash             string
	MUST                                                   []string
	CommittedGOOD                                          []string
	PriorBAD                                               []string
	RequirementProvenance                                  []string
	Dimensions                                             []string
}

type integratedRepairReviewer interface {
	ReviewIntegratedCandidate(context.Context, integratedRepairReviewRequest) ([]byte, error)
}

type sealedIntegratedRepairReview struct {
	CandidateHash, AuthorityManifestHash, GOODManifestHash string
	ReviewerConfigurationHash, EnvironmentHash             string
	Response                                               repair.ReviewResponse
	ResponseHash, DimensionsHash, FindingsHash, SealHash   string
	Clear                                                  bool
}

func runIntegratedRepairReview(ctx context.Context, reviewer integratedRepairReviewer, request integratedRepairReviewRequest) (sealedIntegratedRepairReview, error) {
	if reviewer == nil || !isCanonicalSHA256(request.CandidateHash) || !isCanonicalSHA256(request.AuthorityManifestHash) ||
		!isCanonicalSHA256(request.GOODManifestHash) || !isCanonicalSHA256(request.ReviewerConfigurationHash) ||
		!isCanonicalSHA256(request.EnvironmentHash) || len(request.MUST) == 0 || len(request.Dimensions) == 0 {
		return sealedIntegratedRepairReview{}, fmt.Errorf("integrated repair review lacks candidate, authority, reviewer, or dimensions")
	}
	request.MUST = sortedUniqueRepairContext(request.MUST)
	request.CommittedGOOD = sortedUniqueRepairContext(request.CommittedGOOD)
	request.PriorBAD = sortedUniqueRepairContext(request.PriorBAD)
	request.RequirementProvenance = sortedUniqueRepairContext(request.RequirementProvenance)
	request.Dimensions = sortedUniqueRepairContext(request.Dimensions)
	answer, err := reviewer.ReviewIntegratedCandidate(ctx, request)
	if err != nil {
		return sealedIntegratedRepairReview{}, err
	}
	knownAuthority := make(map[string]struct{}, len(request.MUST)+len(request.CommittedGOOD))
	for _, id := range append(append([]string{}, request.MUST...), request.CommittedGOOD...) {
		knownAuthority[id] = struct{}{}
	}
	response, err := repair.DecodeReviewResponse(answer, repair.FindingValidation{
		KnownAuthorityIDs:  knownAuthority,
		RequiredDimensions: request.Dimensions,
	})
	if err != nil {
		return sealedIntegratedRepairReview{}, fmt.Errorf("integrated repair review grounding: %w", err)
	}
	canonical, err := json.Marshal(response)
	if err != nil {
		return sealedIntegratedRepairReview{}, err
	}
	responseHash := textSHA(string(canonical))
	dimensions, _ := json.Marshal(response.Dimensions)
	findings, _ := json.Marshal(response.Findings)
	sealed := sealedIntegratedRepairReview{
		CandidateHash: request.CandidateHash, AuthorityManifestHash: request.AuthorityManifestHash,
		GOODManifestHash: request.GOODManifestHash, ReviewerConfigurationHash: request.ReviewerConfigurationHash,
		EnvironmentHash: request.EnvironmentHash, Response: response, ResponseHash: responseHash,
		DimensionsHash: textSHA(string(dimensions)), FindingsHash: textSHA(string(findings)), Clear: len(response.Findings) == 0,
	}
	seal, _ := json.Marshal(struct {
		Candidate, Authority, GOOD, Reviewer, Environment, Response, Dimensions, Findings string
	}{sealed.CandidateHash, sealed.AuthorityManifestHash, sealed.GOODManifestHash, sealed.ReviewerConfigurationHash, sealed.EnvironmentHash, sealed.ResponseHash, sealed.DimensionsHash, sealed.FindingsHash})
	sealed.SealHash = textSHA(string(seal))
	return sealed, nil
}

func sortedUniqueRepairContext(values []string) []string {
	result := append([]string(nil), values...)
	sort.Strings(result)
	write := 0
	for _, value := range result {
		if value == "" || (write > 0 && result[write-1] == value) {
			continue
		}
		result[write] = value
		write++
	}
	return result[:write]
}
