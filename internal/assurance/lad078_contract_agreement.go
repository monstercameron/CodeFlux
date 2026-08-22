// Package assurance is LAD-078's observation-and-calibration layer.
//
// TODOS.md LAD-078 draws a line the rest of the pipeline does not: a green
// stage name proves contract-to-implementation AGREEMENT (the code does what
// the contract said) but says nothing about contract-to-intent
// SOUNDNESS/COMPLETENESS (the contract said what the requirement meant).
// Nothing downstream of Phase A catches a wrong contract, so a run can be
// entirely green -- every gate satisfied -- and still be wrong about what it
// was asked to build. This package answers that second question from
// RETAINED FACTS the pipeline already writes (PIPE-144 evidence levels,
// PIPE-139cq refinement claims, R38-DECOMP-002 completeness, R38-TEST-001
// mutation classification), never from stage pass/fail alone.
//
// This is deliberately an OBSERVATION layer, not a gate: every function here
// is pure, takes retained facts as plain values, and returns a report. None
// of them can fail a run -- see lad078_run_calibration.go's
// CalibrateRunAssurance, which has no error return at all, structurally.
package assurance

import (
	"sort"

	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/pipeline"
)

// evidenceLevelsStrongestFirst is §10's four positive assurance levels,
// strongest first. domain.AssuranceLevel's own ordering (the `rank` method)
// is unexported, so this package reconstructs the same ordering through the
// exported EvidenceLevel.AtLeast seam rather than duplicating an ordering
// domain.go does not expose: for any recorded level, the first candidate in
// this slice it is AtLeast is exactly that level, because AtLeast is
// monotonic in the same ordering.
var evidenceLevelsStrongestFirst = []domain.AssuranceLevel{
	domain.AssuranceLevelFullyEvaluated,
	domain.AssuranceLevelModelVerified,
	domain.AssuranceLevelContractChecked,
	domain.AssuranceLevelRuntimeOnly,
}

// StageEvidenceFact is one satisfied-or-not pipeline stage, reduced to the
// fields this package's calibration needs: whether the gate held, and --
// PIPE-144's distinction -- what evidence the caller recorded for that
// verdict. A caller adapts its retained record (storage.PipelineStageRecord
// or an equivalent) into this shape at the boundary; this package does not
// import internal/storage, so it stays usable against any retained source
// of the same facts, including a fixture in a test.
type StageEvidenceFact struct {
	Stage         pipeline.Number
	Name          string
	State         pipeline.State
	EvidenceLevel domain.EvidenceLevel
}

// Satisfied reports whether this stage's gate held.
func (fact StageEvidenceFact) Satisfied() bool {
	return fact.State == pipeline.StateSatisfied
}

// Skipped reports whether this stage had no need of its check -- an
// applicability skip, never manufactured evidence for a check that did not
// run.
func (fact StageEvidenceFact) Skipped() bool {
	return fact.State == pipeline.StateSkipped
}

// WeakStageEvidence names one satisfied stage whose recorded evidence does
// not meet a required floor.
type WeakStageEvidence struct {
	Stage pipeline.Number
	Name  string
	Level domain.EvidenceLevel
}

// ContractAgreementFigure is LAD-078's contract-to-implementation AGREEMENT
// figure: does the code do what the contract says, and how strong is the
// evidence behind each "yes".
//
// This is deliberately a figure entirely separate from
// ContractIntentSoundnessFigure (lad078_contract_intent_soundness.go): a run
// can score high here -- every gate held, on strong evidence -- while
// scoring low there, because agreement never asks whether the contract
// itself was the right one. See CalibrateRunAssurance's doc comment for how
// the two combine into one report without being collapsed into one number.
type ContractAgreementFigure struct {
	TotalStages     int
	SatisfiedStages int
	SkippedStages   int
	FailedStages    int
	// WeakEvidence lists every satisfied stage whose evidence does not meet
	// RequiredAssurance, by name, so a reader never has to re-derive which
	// stages were the weak ones from a bare percentage.
	WeakEvidence []WeakStageEvidence
	// EvidenceFloor is the strongest level EVERY satisfied stage's evidence
	// meets -- the run's weakest link, not its best case. It is the second
	// result, false, when at least one satisfied stage never recorded a
	// level at all (EvidenceLevelUnknown), because "we do not know" is
	// weaker than every named level, not absent from the calculation.
	EvidenceFloor      domain.AssuranceLevel
	EvidenceFloorKnown bool
	// RequiredAssurance is the floor this run's task actually declared
	// (domain.CreateTask.RequiredAssurance in the retained record). Percent
	// and MeetsRequiredAssurance are both computed against it.
	RequiredAssurance domain.AssuranceLevel
	// Percent is SatisfiedStages / TotalStages, exactly the number a green
	// stage count alone would already show. It is retained here because the
	// point of this package is to sit that number beside evidence strength
	// and soundness, not because it is itself new information.
	Percent float64
}

// MeetsRequiredAssurance reports whether every satisfied stage's evidence
// clears RequiredAssurance -- equivalently, whether WeakEvidence is empty.
func (figure ContractAgreementFigure) MeetsRequiredAssurance() bool {
	return len(figure.WeakEvidence) == 0
}

// FullyGreen reports whether every stage this run recorded was satisfied --
// the "green stage name" reading LAD-078 exists to look past.
func (figure ContractAgreementFigure) FullyGreen() bool {
	return figure.TotalStages > 0 && figure.SatisfiedStages == figure.TotalStages
}

// MeasureContractAgreement computes LAD-078's contract-to-implementation
// figure from one run's retained stage facts.
//
// requiredAssurance is the task's own declared floor (domain.CreateTask's
// RequiredAssurance); passing the zero value is refused nowhere in this
// package (this is an observation layer, see the package doc comment), but
// a zero AssuranceLevel satisfies no EvidenceLevel.AtLeast check, so every
// satisfied stage reports as weak evidence against it. That is the honest
// reading of "no floor was declared": nothing has been shown to meet an
// undeclared requirement.
func MeasureContractAgreement(
	stages []StageEvidenceFact,
	requiredAssurance domain.AssuranceLevel,
) ContractAgreementFigure {
	figure := ContractAgreementFigure{
		TotalStages:       len(stages),
		RequiredAssurance: requiredAssurance,
	}

	var satisfiedLevels []domain.EvidenceLevel
	for _, stage := range stages {
		switch {
		case stage.Satisfied():
			figure.SatisfiedStages++
			satisfiedLevels = append(satisfiedLevels, stage.EvidenceLevel)
			if !stage.EvidenceLevel.AtLeast(requiredAssurance) {
				figure.WeakEvidence = append(figure.WeakEvidence, WeakStageEvidence{
					Stage: stage.Stage, Name: stage.Name, Level: stage.EvidenceLevel,
				})
			}
		case stage.Skipped():
			figure.SkippedStages++
		case stage.State == pipeline.StateFailed:
			figure.FailedStages++
		}
	}
	sort.Slice(figure.WeakEvidence, func(i, j int) bool {
		return figure.WeakEvidence[i].Stage < figure.WeakEvidence[j].Stage
	})

	figure.EvidenceFloor, figure.EvidenceFloorKnown = weakestLinkFloor(satisfiedLevels)

	if figure.TotalStages > 0 {
		figure.Percent = 100 * float64(figure.SatisfiedStages) / float64(figure.TotalStages)
	} else {
		figure.Percent = 100
	}
	return figure
}

// weakestLinkFloor returns the strongest level every one of levels is
// AtLeast -- the run's weakest satisfied stage sets the ceiling for what the
// whole run can honestly claim, exactly as a chain is only as strong as its
// weakest link. It returns false when levels is empty (nothing to floor) or
// when at least one entry never recorded a level at all.
func weakestLinkFloor(levels []domain.EvidenceLevel) (domain.AssuranceLevel, bool) {
	if len(levels) == 0 {
		return "", false
	}
	for _, candidate := range evidenceLevelsStrongestFirst {
		allMeet := true
		for _, level := range levels {
			if !level.AtLeast(candidate) {
				allMeet = false
				break
			}
		}
		if allMeet {
			return candidate, true
		}
	}
	return "", false
}
