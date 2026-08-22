package assurance

import (
	"sort"

	"codeflux.dev/codeflux/internal/planning"
)

// This file computes LAD-078's mutation-assurance figure. TODOS.md's
// 2026-08-09 observation named the defect directly: "one viable generic
// mutant can currently earn strong mutation assurance." A 100% catch rate
// over a single mutant of one operator class is a green number that proves
// almost nothing about what the suite actually exercises. MeasureMutationAssurance
// makes mutation assurance depend on viable count and operator/domain
// breadth, not on the caught percentage alone, and it never fails a run
// even when it downgrades that percentage's meaning to "thin."

// minViableMutantsForStrongAssurance and minOperatorBreadthForStrongAssurance
// are the floors StrongAssurance requires below. They are deliberately
// small, conservative numbers rather than tuned thresholds: the property
// this file exists to establish is that ONE viable mutant of ONE operator
// can never again read as strong, not that some particular larger count is
// the right bar. Widening either floor is a reviewed change to this file.
const (
	minViableMutantsForStrongAssurance   = 3
	minOperatorBreadthForStrongAssurance = 2
)

// MutantRecord is one mutant's classification (R38-TEST-001) and its
// observed outcome, as retained by whatever produced the mutation run. This
// package does not depend on how that ledger is stored; it only requires
// the same classify-before-score discipline planning.MutationScoringLedger
// already enforces, which MeasureMutationAssurance composes with directly.
type MutantRecord struct {
	ID             string
	Classification planning.MutantClassification
	Outcome        planning.MutantOutcome
}

// MutationAssuranceFigure is LAD-078's mutation-assurance report.
type MutationAssuranceFigure struct {
	Score planning.MutationScore
	// OperatorsRepresented are the domain mutation operators
	// (planning.DeriveMutationOperators) the run's semantic relations and
	// resource-domain obligations actually licensed -- the "domain breadth"
	// half of the calibration.
	OperatorsRepresented []planning.DomainMutationOperator
	// ViableCount is Score.Distinct + Score.Unknown -- the same denominator
	// Score.Percent itself is computed against, exposed here by name so a
	// reader does not have to re-derive it.
	ViableCount int
	// SurvivingDistinctMutantIDs names every mutant classified Distinct
	// whose recorded outcome was Survived: a genuine behavioral obligation
	// the suite did not catch, named individually rather than folded into a
	// percentage.
	SurvivingDistinctMutantIDs []string
	// StrongAssurance is true only when the score is perfect AND the viable
	// count and operator breadth both clear their floors. A perfect score
	// over a thin mutant set is reported honestly as NOT strong -- the
	// exact defect this file exists to close.
	StrongAssurance bool
}

// AnySurvivingDistinctMutant reports whether at least one distinct mutant
// survived -- LAD-078's required headline: this lowers assurance
// unconditionally, even when every pipeline stage is satisfied.
func (figure MutationAssuranceFigure) AnySurvivingDistinctMutant() bool {
	return len(figure.SurvivingDistinctMutantIDs) > 0
}

// MeasureMutationAssurance classifies and scores records with a
// planning.MutationScoringLedger (reusing R38-TEST-001's own
// classify-before-score ordering guarantee rather than re-deriving a
// percentage independently), then names every surviving distinct mutant and
// checks the score against operator and viable-count breadth.
//
// A record with an unrecognized classification or outcome, or a duplicate
// ID, is skipped rather than allowed to abort the whole observation --
// see the package doc comment: this layer never fails a run. Score() can
// fail with a genuinely empty ledger, so records with a zero score are
// returned rather than propagating that as an error either.
func MeasureMutationAssurance(
	records []MutantRecord,
	relations []planning.SemanticRelation,
	resourceObligations []planning.ResourceDomainObligation,
) MutationAssuranceFigure {
	ledger := planning.NewMutationScoringLedger()
	var surviving []string
	seen := map[string]bool{}
	for _, record := range records {
		if record.ID == "" || seen[record.ID] {
			continue
		}
		if !record.Classification.Valid() || !record.Outcome.Valid() {
			continue
		}
		seen[record.ID] = true
		if err := ledger.Classify(record.ID, record.Classification); err != nil {
			continue
		}
		if err := ledger.RecordOutcome(record.ID, record.Outcome); err != nil {
			continue
		}
		if record.Classification == planning.ClassificationDistinct &&
			record.Outcome == planning.MutantSurvived {
			surviving = append(surviving, record.ID)
		}
	}
	sort.Strings(surviving)

	score, err := ledger.Score()
	if err != nil {
		// Every retained record was skipped above, or none were supplied:
		// an honest zero-value score, not a fabricated one.
		score = planning.MutationScore{}
	}

	operators := planning.DeriveMutationOperators(relations, resourceObligations)
	viable := score.Distinct + score.Unknown

	strong := score.Distinct > 0 &&
		score.DistinctCaught == score.Distinct &&
		score.Unknown == 0 &&
		viable >= minViableMutantsForStrongAssurance &&
		len(operators) >= minOperatorBreadthForStrongAssurance

	return MutationAssuranceFigure{
		Score:                      score,
		OperatorsRepresented:       operators,
		ViableCount:                viable,
		SurvivingDistinctMutantIDs: surviving,
		StrongAssurance:            strong,
	}
}
