package pipeline

import "slices"

// Phase is one movement of the flow, named for what it builds rather than for
// where it sits.
//
// The stage list already documents seven phases in its comments. Naming them
// as values lets evidence be summarised at the granularity a person actually
// asks about — "what did the atoms cost" — without collapsing stages whose
// costs are not comparable. Phases are deliberately not folded into a coarser
// three, because control flow and verification consume real model time and
// attributing that time to "program" would say the assembly was expensive when
// the checking was.
type Phase string

const (
	// PhaseSpecification is stages 1-6: deciding what to build.
	PhaseSpecification Phase = "specification"
	// PhaseAtoms is stages 7-17: the smallest independently testable units.
	PhaseAtoms Phase = "atoms"
	// PhaseMolecules is stages 18-21: compositions of atoms and the
	// obligations composition creates.
	PhaseMolecules Phase = "molecules"
	// PhaseControlFlow is stages 22-25: ordering, termination, and the failure
	// paths.
	PhaseControlFlow Phase = "control-flow"
	// PhaseProgram is stages 26-29: assembly through end-to-end exercise.
	PhaseProgram Phase = "program"
	// PhaseVerification is stages 30-34: whether the checking was worth
	// anything.
	PhaseVerification Phase = "verification"
	// PhaseDelivery is stages 35-39: evidence, acceptance, and handover, plus
	// StageAcceptanceOracle and StageSkipAudit, appended after StageDeliver
	// by PIPE-020 and PIPE-042 rather than renumbered into the earlier
	// position they conceptually hold. The two registration stages appended
	// after them are not here: they belong beside atom-documentation and
	// molecule-verification, and appendedStagePhases files them under
	// PhaseAtoms and PhaseMolecules so their spend is attributed to the
	// movement that did the work rather than to the numeric tail the append
	// left them on.
	PhaseDelivery Phase = "delivery"
)

// Phases is every phase in flow order.
var Phases = []Phase{
	PhaseSpecification,
	PhaseAtoms,
	PhaseMolecules,
	PhaseControlFlow,
	PhaseProgram,
	PhaseVerification,
	PhaseDelivery,
}

// phaseBounds is the last stage number belonging to each phase, in order.
//
// Bounds are held as data rather than as a switch so that a stage added to the
// flow without a phase falls outside every bound and is reported unphased,
// instead of silently joining whichever branch happened to be last.
var phaseBounds = []struct {
	last  Number
	phase Phase
}{
	{StageRecall, PhaseSpecification},
	{StageAtomDocumentation, PhaseAtoms},
	{StageMoleculeVerification, PhaseMolecules},
	{StagePathCoverage, PhaseControlFlow},
	{StageEndToEndTests, PhaseProgram},
	{StageNonFunctional, PhaseVerification},
	{StageSkipAudit, PhaseDelivery},
}

// appendedStagePhases attributes a stage whose number the append-only tail
// gave it (see PIPE-045) to the phase its work actually belongs to, where
// that differs from what the numeric bounds would say.
//
// Registration writes the registry row for work PhaseAtoms and PhaseMolecules
// did; filing its cost under delivery because of where PIPE-048/PIPE-049
// happened to append it would make the delivery movement read expensive for
// work it never performed. The oracle and the skip audit stay in the bounds:
// both were accepted into delivery when they were appended, and moving them
// is PIPE-045's renumbering to decide, not this table's.
var appendedStagePhases = map[Number]Phase{
	StageAtomRegistration:     PhaseAtoms,
	StageMoleculeRegistration: PhaseMolecules,
}

// PhaseOf reports which phase a stage belongs to.
//
// The second result is false for a number outside the flow, which a caller
// must report as unattributed rather than defaulting into a phase. A cost
// summary that quietly files an unknown stage under delivery is worse than one
// that admits it does not know where the money went.
func PhaseOf(stage Number) (Phase, bool) {
	if stage < StageInstructions {
		return "", false
	}
	if phase, appended := appendedStagePhases[stage]; appended {
		return phase, true
	}
	for _, bound := range phaseBounds {
		if stage <= bound.last {
			return bound.phase, true
		}
	}
	return "", false
}

// Valid reports whether a phase is one of the flow's own.
func (phase Phase) Valid() bool {
	return slices.Contains(Phases, phase)
}
