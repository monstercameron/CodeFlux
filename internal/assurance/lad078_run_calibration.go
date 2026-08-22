package assurance

import (
	"sort"

	"codeflux.dev/codeflux/internal/coordinator"
	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/planning"
)

// RunAssuranceInput is every retained fact CalibrateRunAssurance needs, all
// supplied by value so this stays a pure function over records a caller
// already has, never a live read of its own.
type RunAssuranceInput struct {
	Stages            []StageEvidenceFact
	RequiredAssurance domain.AssuranceLevel

	UpstreamObligations []planning.Obligation
	RefinementClaims    []planning.RefinementClaim
	Completeness        coordinator.CompletenessReport

	MutationRecords     []MutantRecord
	SemanticRelations   []planning.SemanticRelation
	ResourceObligations []planning.ResourceDomainObligation
}

// RunAssuranceReport is LAD-078's calibrated read of one run: two SEPARATE
// figures -- contract-to-implementation agreement and contract-to-intent
// soundness/completeness -- plus mutation assurance, combined into one
// honest headline that a green stage count alone cannot produce.
type RunAssuranceReport struct {
	Agreement ContractAgreementFigure
	Soundness ContractIntentSoundnessFigure
	Mutation  MutationAssuranceFigure

	// FullyGreen mirrors Agreement.FullyGreen(): every recorded stage was
	// satisfied. It is surfaced at the top level because it is exactly the
	// fact a reader must NOT mistake for "assured" on its own.
	FullyGreen bool

	// WeaklyAssured is LAD-078's headline case: every stage is satisfied,
	// but the evidence behind that green run never rose above the required
	// floor (or was never recorded at all). A weakly-assured run is
	// reported as weakly-assured, never silently upgraded to "assured"
	// because its stage names all read as satisfied.
	WeaklyAssured bool

	// Assured is true only when the run is fully green, every satisfied
	// stage's evidence meets RequiredAssurance, no distinct mutant
	// survived, and nothing in the contract-to-intent figure is named as a
	// gap. Any one of those failing makes this false; it does not degrade
	// gracefully into a partial number, because "assured" is a claim this
	// package makes only when nothing it checked contradicts it.
	Assured bool

	// NamedGaps is the complete, sorted, de-duplicated union of every named
	// weakness this report found: weak-evidence stages, untraceable
	// obligations, unmapped dependencies/boundaries, and surviving distinct
	// mutants. A reader who wants "what, specifically, is wrong" never has
	// to reassemble it from three sub-reports.
	NamedGaps []string
}

// CalibrateRunAssurance computes LAD-078's full calibrated report from
// retained facts.
//
// This function has NO error return, structurally, by design: LAD-078
// requires that the observation layer never fail a run. Every sub-function
// it composes (MeasureContractAgreement, MeasureContractIntentSoundness,
// MeasureMutationAssurance) is total over its inputs -- nil slices, zero
// values, and empty reports all produce a defined, honest result rather
// than a panic or an error, so there is no failure path here to propagate
// even if a caller wanted one.
func CalibrateRunAssurance(input RunAssuranceInput) RunAssuranceReport {
	agreement := MeasureContractAgreement(input.Stages, input.RequiredAssurance)
	obligations := ComputeObligationCoverage(input.UpstreamObligations, input.RefinementClaims)
	soundness := MeasureContractIntentSoundness(obligations, input.Completeness)
	mutation := MeasureMutationAssurance(input.MutationRecords, input.SemanticRelations, input.ResourceObligations)

	fullyGreen := agreement.FullyGreen()
	weaklyAssured := fullyGreen && !agreement.MeetsRequiredAssurance()

	assured := fullyGreen &&
		agreement.MeetsRequiredAssurance() &&
		!mutation.AnySurvivingDistinctMutant() &&
		len(soundness.NamedGaps) == 0

	var gaps []string
	for _, weak := range agreement.WeakEvidence {
		gaps = append(gaps, "weak evidence: stage "+weak.Name+" recorded "+weak.Level.String())
	}
	gaps = append(gaps, soundness.NamedGaps...)
	for _, id := range mutation.SurvivingDistinctMutantIDs {
		gaps = append(gaps, "surviving distinct mutant: "+id)
	}
	sort.Strings(gaps)

	return RunAssuranceReport{
		Agreement:     agreement,
		Soundness:     soundness,
		Mutation:      mutation,
		FullyGreen:    fullyGreen,
		WeaklyAssured: weaklyAssured,
		Assured:       assured,
		NamedGaps:     gaps,
	}
}
