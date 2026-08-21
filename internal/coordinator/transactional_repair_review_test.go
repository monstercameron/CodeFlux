package coordinator

import (
	"context"
	"encoding/json"
	"testing"

	"codeflux.dev/codeflux/internal/repair"
)

type scriptedIntegratedReviewer struct {
	response []byte
	seen     integratedRepairReviewRequest
}

func (reviewer *scriptedIntegratedReviewer) ReviewIntegratedCandidate(_ context.Context, request integratedRepairReviewRequest) ([]byte, error) {
	reviewer.seen = request
	return reviewer.response, nil
}

func TestIntegratedReviewIsCandidateBoundFreshAndDimensionComplete(t *testing.T) {
	candidate := "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	answer, _ := json.Marshal(repair.ReviewResponse{Dimensions: []repair.DimensionResult{{Dimension: "authority", Screened: true}, {Dimension: "regression", Screened: true}}})
	reviewer := &scriptedIntegratedReviewer{response: answer}
	sealed, err := runIntegratedRepairReview(t.Context(), reviewer, integratedRepairReviewRequest{
		CandidateHash: candidate, AuthorityManifestHash: candidate, GOODManifestHash: candidate,
		ReviewerConfigurationHash: candidate, EnvironmentHash: candidate,
		MUST: []string{"MUST-1"}, CommittedGOOD: []string{"GOOD-1"}, PriorBAD: []string{"BAD-1"},
		RequirementProvenance: []string{"requirement-r1"}, Dimensions: []string{"regression", "authority"},
	})
	if err != nil || !sealed.Clear || sealed.CandidateHash != candidate || !isCanonicalSHA256(sealed.ResponseHash) || !isCanonicalSHA256(sealed.SealHash) {
		t.Fatalf("sealed=%+v err=%v", sealed, err)
	}
	if len(reviewer.seen.PriorBAD) != 1 || len(reviewer.seen.MUST) != 1 || len(reviewer.seen.CommittedGOOD) != 1 || len(reviewer.seen.RequirementProvenance) != 1 {
		t.Fatalf("reviewer did not receive current authority and history: %+v", reviewer.seen)
	}
}

func TestIntegratedReviewCannotClearAfterShortCircuitingDimensions(t *testing.T) {
	candidate := "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	answer, _ := json.Marshal(repair.ReviewResponse{Dimensions: []repair.DimensionResult{{Dimension: "authority", Screened: true}}})
	_, err := runIntegratedRepairReview(t.Context(), &scriptedIntegratedReviewer{response: answer}, integratedRepairReviewRequest{
		CandidateHash: candidate, AuthorityManifestHash: candidate, GOODManifestHash: candidate, ReviewerConfigurationHash: candidate, EnvironmentHash: candidate,
		MUST: []string{"MUST-1"}, Dimensions: []string{"authority", "regression"},
	})
	if err == nil {
		t.Fatal("short-circuit reviewer cleared without every dimension")
	}
}

func TestIntegratedReviewCanDiscoverEmergentFinding(t *testing.T) {
	candidate := "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	answer, _ := json.Marshal(repair.ReviewResponse{
		Dimensions: []repair.DimensionResult{{Dimension: "authority", Screened: true}},
		Findings:   []repair.Finding{{ID: "BAD-2", AuthorityIDs: []string{"MUST-1"}, AffectedSurfaces: []repair.Surface{{Kind: repair.SurfaceAPI, Name: "Login"}}, ViolatedInvariant: "wrong credentials never overlap unverified state", Observed: "both predicates can hold", Expected: "one status is selected", Counterexample: "unverified address with wrong password", RegressionOracle: "wrong password always selects 401", Confidence: 1}},
	})
	sealed, err := runIntegratedRepairReview(t.Context(), &scriptedIntegratedReviewer{response: answer}, integratedRepairReviewRequest{CandidateHash: candidate, AuthorityManifestHash: candidate, GOODManifestHash: candidate, ReviewerConfigurationHash: candidate, EnvironmentHash: candidate, MUST: []string{"MUST-1"}, PriorBAD: []string{"BAD-1"}, Dimensions: []string{"authority"}})
	if err != nil || sealed.Clear || len(sealed.Response.Findings) != 1 || sealed.Response.Findings[0].ID != "BAD-2" {
		t.Fatalf("sealed=%+v err=%v", sealed, err)
	}
}

func TestIntegratedReviewRefusesStaleOrUnboundManifests(t *testing.T) {
	candidate := "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	answer, _ := json.Marshal(repair.ReviewResponse{Dimensions: []repair.DimensionResult{{Dimension: "authority", Screened: true}}})
	request := integratedRepairReviewRequest{CandidateHash: candidate, AuthorityManifestHash: candidate, GOODManifestHash: candidate, ReviewerConfigurationHash: candidate, EnvironmentHash: candidate, MUST: []string{"MUST-1"}, Dimensions: []string{"authority"}}
	for _, clear := range []*string{&request.AuthorityManifestHash, &request.GOODManifestHash, &request.ReviewerConfigurationHash, &request.EnvironmentHash} {
		prior := *clear
		*clear = ""
		if _, err := runIntegratedRepairReview(t.Context(), &scriptedIntegratedReviewer{response: answer}, request); err == nil {
			t.Fatal("unbound integrated review was accepted")
		}
		*clear = prior
	}
}
