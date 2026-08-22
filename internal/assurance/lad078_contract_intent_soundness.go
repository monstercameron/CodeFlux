package assurance

import (
	"sort"
	"strings"

	"codeflux.dev/codeflux/internal/coordinator"
	"codeflux.dev/codeflux/internal/planning"
)

// This file computes LAD-078's contract-to-intent SOUNDNESS/COMPLETENESS
// figure from two already-landed, already-pure sources of retained fact:
//
//   - internal/planning/refinement.go (PIPE-139cq): ValidateMonotonicRefinement
//     names four ways a downstream artifact can fail to account for an
//     upstream obligation -- missing, contradicted, duplicated, untraceable
//     -- but is fail-fast: it returns the FIRST violation and stops, which is
//     the right behavior for a gate but the wrong one for an observation
//     report that must name every gap, not just the first. ComputeObligationCoverage
//     below reimplements the same classification, exhaustively, over the
//     same exported types (planning.Obligation, planning.RefinementClaim),
//     without touching refinement.go.
//   - internal/coordinator/semantic_unit_completeness.go (R38-DECOMP-002):
//     MeasureObligationCompleteness already returns a full report (Mapped,
//     Exempted, Unmapped), so it is used directly rather than reimplemented.
//
// An UNTRACEABLE obligation is a contract with no path back to intent. An
// UNMAPPED dependency or boundary is a place the graph owed an obligation
// and never produced one. Both are soundness/completeness questions no
// green stage name answers, which is exactly why LAD-078 exists.

// ObligationCoverageFacts is PIPE-139cq's four rejection reasons, computed
// exhaustively rather than fail-fast, and named.
type ObligationCoverageFacts struct {
	// Applicable is how many upstream obligations were ObligationActive --
	// the denominator missing and duplicated are measured against.
	Applicable   int
	Missing      []string
	Contradicted []string
	Duplicated   []string
	// Untraceable names every claim that named an obligation ID absent from
	// the upstream frontier it was given, or that named no obligation or
	// artifact at all -- a contract with no path back to intent.
	Untraceable []string
}

// counted returns how many "considered" items this coverage measured and
// how many of them were good (neither missing, contradicted, duplicated,
// nor untraceable). Every applicable obligation and every untraceable claim
// is one considered item; missing, contradicted, and duplicated are each a
// bad outcome for one applicable obligation, and untraceable is a bad
// outcome for one untraceable claim.
func (facts ObligationCoverageFacts) counted() (considered, good int) {
	considered = facts.Applicable + len(facts.Untraceable)
	bad := len(facts.Missing) + len(facts.Contradicted) + len(facts.Duplicated) + len(facts.Untraceable)
	good = considered - bad
	if good < 0 {
		good = 0
	}
	return considered, good
}

// Percent is a coverage figure for obligations alone. An obligation set
// with nothing applicable and nothing untraceable reports 100 honestly,
// matching coordinator.CompletenessReport.Percent's zero-owed convention.
func (facts ObligationCoverageFacts) Percent() float64 {
	considered, good := facts.counted()
	if considered == 0 {
		return 100
	}
	return 100 * float64(good) / float64(considered)
}

// ComputeObligationCoverage classifies every upstream obligation and
// downstream claim by PIPE-139cq's four reasons, exhaustively.
func ComputeObligationCoverage(
	upstream []planning.Obligation,
	claims []planning.RefinementClaim,
) ObligationCoverageFacts {
	upstreamByID := make(map[string]planning.Obligation, len(upstream))
	for _, obligation := range upstream {
		upstreamByID[obligation.ID] = obligation
	}

	coverage := map[string][]planning.RefinementClaim{}
	var untraceable, contradicted []string
	for _, claim := range claims {
		obligationID := strings.TrimSpace(claim.ObligationID)
		artifactID := strings.TrimSpace(claim.ArtifactID)
		if obligationID == "" || artifactID == "" {
			untraceable = append(untraceable, describeUntraceableClaim(claim))
			continue
		}
		if _, known := upstreamByID[claim.ObligationID]; !known {
			untraceable = append(untraceable, claim.ObligationID)
			continue
		}
		if claim.Contradicts {
			contradicted = append(contradicted, claim.ObligationID)
			continue
		}
		if strings.TrimSpace(claim.Resolution) == "" {
			// An unresolved claim does not cover its obligation -- it may
			// still surface as Missing below -- but it is not itself an
			// error, matching ValidateMonotonicRefinement's own reading.
			continue
		}
		coverage[claim.ObligationID] = append(coverage[claim.ObligationID], claim)
	}

	var applicable []string
	for id, obligation := range upstreamByID {
		if obligation.State == planning.ObligationActive {
			applicable = append(applicable, id)
		}
	}
	sort.Strings(applicable)

	var missing, duplicated []string
	for _, id := range applicable {
		covering := coverage[id]
		if len(covering) == 0 {
			missing = append(missing, id)
			continue
		}
		if len(uniqueClaimArtifactIDs(covering)) > 1 {
			duplicated = append(duplicated, id)
		}
	}

	sort.Strings(untraceable)
	sort.Strings(contradicted)
	return ObligationCoverageFacts{
		Applicable:   len(applicable),
		Missing:      missing,
		Contradicted: contradicted,
		Duplicated:   duplicated,
		Untraceable:  untraceable,
	}
}

func describeUntraceableClaim(claim planning.RefinementClaim) string {
	obligationID := strings.TrimSpace(claim.ObligationID)
	if obligationID == "" {
		obligationID = "(no obligation ID)"
	}
	return obligationID
}

func uniqueClaimArtifactIDs(claims []planning.RefinementClaim) []string {
	seen := map[string]bool{}
	var ids []string
	for _, claim := range claims {
		if !seen[claim.ArtifactID] {
			seen[claim.ArtifactID] = true
			ids = append(ids, claim.ArtifactID)
		}
	}
	return ids
}

// ContractIntentSoundnessFigure is LAD-078's contract-to-intent
// SOUNDNESS/COMPLETENESS figure: does the contract say what the requirement
// meant. It is pooled from two independent retained-fact sources
// (obligation coverage and semantic-unit completeness) into one percentage,
// and always carries the named gaps a reader needs, never just the number.
//
// This figure is computed entirely separately from ContractAgreementFigure
// (lad078_contract_agreement.go): nothing here reads stage state or
// evidence level, and nothing there reads obligations or completeness. A
// run can be 100% agreement and far below 100% here, or the reverse, and
// CalibrateRunAssurance reports both rather than blending them into a
// single score that could hide either failure mode behind the other.
type ContractIntentSoundnessFigure struct {
	Obligations  ObligationCoverageFacts
	Completeness coordinator.CompletenessReport
	// NamedGaps is every untraceable obligation and every unmapped
	// dependency/boundary, sorted and de-duplicated, so a reader gets the
	// list without re-deriving it from the two source structs.
	NamedGaps []string
	Percent   float64
}

// MeasureContractIntentSoundness pools ObligationCoverageFacts and a
// coordinator.CompletenessReport into one soundness/completeness figure.
//
// Pooling is by considered-item count, not by averaging two percentages:
// two sources with very different denominators (three obligations, three
// hundred dependencies) would otherwise let the smaller source swing the
// number as much as the larger one. A run with no obligations and no
// dependencies/boundaries at all reports 100, matching both sources' own
// zero-owed convention.
func MeasureContractIntentSoundness(
	obligations ObligationCoverageFacts,
	completeness coordinator.CompletenessReport,
) ContractIntentSoundnessFigure {
	obligationConsidered, obligationGood := obligations.counted()

	completenessConsidered := completeness.Total()
	completenessGood := len(completeness.Mapped) + len(completeness.Exempted)

	totalConsidered := obligationConsidered + completenessConsidered
	var percent float64
	if totalConsidered == 0 {
		percent = 100
	} else {
		percent = 100 * float64(obligationGood+completenessGood) / float64(totalConsidered)
	}

	var gaps []string
	for _, id := range obligations.Untraceable {
		gaps = append(gaps, "untraceable obligation: "+id)
	}
	for _, subject := range completeness.Unmapped {
		gaps = append(gaps, "unmapped "+string(subject.Kind)+": "+subject.Name)
	}
	sort.Strings(gaps)

	return ContractIntentSoundnessFigure{
		Obligations:  obligations,
		Completeness: completeness,
		NamedGaps:    gaps,
		Percent:      percent,
	}
}
