package repair

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"slices"
	"strings"
)

const ReviewerInstruction = `Review every configured dimension. Continue after discovering a blocker. Return every independently justified finding discovered during this pass. Do not claim proof of completeness. Return only the structured JSON response.`

type FindingDependency struct {
	FindingID string `json:"finding_id"`
	Reason    string `json:"reason"`
}
type Finding struct {
	ID                string              `json:"id"`
	AuthorityIDs      []string            `json:"authority_ids"`
	AffectedSurfaces  []Surface           `json:"affected_surfaces"`
	ProposedReads     []SurfaceProposal   `json:"proposed_reads,omitempty"`
	ProposedWrites    []SurfaceProposal   `json:"proposed_writes,omitempty"`
	AtomicInvariants  []string            `json:"atomic_invariants,omitempty"`
	ViolatedInvariant string              `json:"violated_invariant"`
	Observed          string              `json:"observed"`
	Expected          string              `json:"expected"`
	Counterexample    string              `json:"counterexample"`
	Reproducer        string              `json:"reproducer,omitempty"`
	RegressionOracle  string              `json:"regression_oracle"`
	ClosureOracle     string              `json:"closure_oracle,omitempty"`
	Dependencies      []FindingDependency `json:"dependencies"`
	Confidence        float64             `json:"confidence"`
}
type DimensionResult struct {
	Dimension string `json:"dimension"`
	Screened  bool   `json:"screened"`
}
type ReviewResponse struct {
	Findings   []Finding         `json:"findings"`
	Dimensions []DimensionResult `json:"dimensions"`
}
type FindingValidation struct {
	KnownAuthorityIDs       map[string]struct{}
	AssignedAuthorityIDs    map[string]struct{}
	RequiredDimensions      []string
	RequireSurfaceProposals bool
}

func DecodeReviewResponse(data []byte, rules FindingValidation) (ReviewResponse, error) {
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	var response ReviewResponse
	if err := decoder.Decode(&response); err != nil {
		return ReviewResponse{}, fmt.Errorf("decode structured findings: %w", err)
	}
	if err := decoder.Decode(&struct{}{}); err != io.EOF {
		return ReviewResponse{}, fmt.Errorf("%w: trailing review content", ErrInvalid)
	}
	if err := response.Validate(rules); err != nil {
		return ReviewResponse{}, err
	}
	return response, nil
}

func (response ReviewResponse) Validate(rules FindingValidation) error {
	seenDimensions := map[string]bool{}
	for _, dimension := range response.Dimensions {
		if validateID("review dimension", dimension.Dimension) != nil || seenDimensions[dimension.Dimension] {
			return fmt.Errorf("%w: malformed or duplicate review dimension", ErrInvalid)
		}
		seenDimensions[dimension.Dimension] = dimension.Screened
	}
	for _, required := range rules.RequiredDimensions {
		if !seenDimensions[required] {
			return fmt.Errorf("%w: review dimension %q was not screened", ErrInvalid, required)
		}
	}
	seenFindings := map[string]bool{}
	for index := range response.Findings {
		finding := &response.Findings[index]
		if validateID("finding id", finding.ID) != nil || seenFindings[finding.ID] {
			return fmt.Errorf("%w: malformed or duplicate finding id", ErrInvalid)
		}
		seenFindings[finding.ID] = true
		if finding.Confidence <= 0 || finding.Confidence > 1 || len(finding.AuthorityIDs) == 0 || (!rules.RequireSurfaceProposals && len(finding.AffectedSurfaces) == 0) || strings.TrimSpace(finding.ViolatedInvariant) == "" || strings.TrimSpace(finding.Observed) == "" || strings.TrimSpace(finding.Expected) == "" || strings.TrimSpace(finding.Counterexample) == "" || strings.TrimSpace(finding.RegressionOracle) == "" {
			return fmt.Errorf("%w: incomplete blocking finding %s", ErrInvalid, finding.ID)
		}
		ids, err := canonicalStrings(finding.AuthorityIDs)
		if err != nil {
			return err
		}
		finding.AuthorityIDs = ids
		for _, id := range ids {
			if _, known := rules.KnownAuthorityIDs[id]; !known {
				return fmt.Errorf("%w: ungrounded authority %s", ErrInvalid, id)
			}
			if len(rules.AssignedAuthorityIDs) > 0 {
				if _, assigned := rules.AssignedAuthorityIDs[id]; !assigned {
					return fmt.Errorf("%w: authority amplification %s", ErrInvalid, id)
				}
			}
		}
		if len(finding.AffectedSurfaces) > 0 {
			set, err := NewSurfaceSet(finding.AffectedSurfaces...)
			if err != nil {
				return err
			}
			finding.AffectedSurfaces = set.Items()
		}
		if rules.RequireSurfaceProposals {
			if len(finding.ProposedWrites) == 0 || strings.TrimSpace(finding.ClosureOracle) == "" {
				return fmt.Errorf("%w: finding %s lacks proposed writes or closure oracle", ErrInvalid, finding.ID)
			}
			for _, proposal := range append(append([]SurfaceProposal{}, finding.ProposedReads...), finding.ProposedWrites...) {
				if !proposal.Kind.valid() || validateID("proposed surface", proposal.Name) != nil {
					return fmt.Errorf("%w: finding %s has malformed proposed surface", ErrInvalid, finding.ID)
				}
			}
		}
		finding.AtomicInvariants, err = canonicalStrings(finding.AtomicInvariants)
		if err != nil {
			return err
		}
		slices.SortFunc(finding.Dependencies, func(a, b FindingDependency) int { return strings.Compare(a.FindingID, b.FindingID) })
		for i, dep := range finding.Dependencies {
			if validateID("finding dependency", dep.FindingID) != nil || strings.TrimSpace(dep.Reason) == "" || dep.FindingID == finding.ID || (i > 0 && dep.FindingID == finding.Dependencies[i-1].FindingID) {
				return fmt.Errorf("%w: malformed finding dependency", ErrInvalid)
			}
		}
	}
	for _, finding := range response.Findings {
		for _, dep := range finding.Dependencies {
			if !seenFindings[dep.FindingID] {
				return fmt.Errorf("%w: dependency %s is not in this review", ErrInvalid, dep.FindingID)
			}
		}
	}
	return nil
}

func ReviewJSONSchema() map[string]any {
	return map[string]any{"type": "object", "required": []string{"findings", "dimensions"}, "additionalProperties": false, "description": ReviewerInstruction}
}
