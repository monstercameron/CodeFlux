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
	// StageSecurityVerification (PIPE-037) examines the produced program's
	// actual behaviour — the same movement StageAdversarial and
	// StageGlobalInvariants belong to — so it files under
	// PhaseVerification rather than under PhaseDelivery, where its numeric
	// tail happened to append it.
	StageSecurityVerification: PhaseVerification,
	// StageDifficultyRating (PIPE-085) rates a contract before any atom work
	// begins and is reviewed alongside the rest of Phase A's output — filing
	// its numeric tail under PhaseDelivery, where the append happened to
	// land it, would misreport a specification-time decision as a
	// delivery-time cost.
	StageDifficultyRating: PhaseSpecification,
	// StageDataModel (PIPE-022) records the specification's own types,
	// invariants, and unrepresentable states before any code is written —
	// filing its numeric tail under PhaseDelivery, where the append
	// happened to land it, would misreport a specification-time decision
	// as a delivery-time cost, the same reason StageDifficultyRating is
	// listed above.
	StageDataModel: PhaseSpecification,
	// StageSpecificationReview (PIPE-021) is a person's decision on the
	// contracts, data model, and threat model, made before any code is
	// written — filing its numeric tail under PhaseDelivery, where the
	// append happened to land it, would misreport a specification-time
	// decision as a delivery-time cost, the same reason StageDifficultyRating
	// is listed above.
	StageSpecificationReview: PhaseSpecification,
	// StageResourceAndEffectDeclaration (PIPE-023) names what the contracts
	// acquire before any atom work begins — filing its numeric tail under
	// PhaseDelivery, where the append happened to land it, would misreport
	// a specification-time decision as a delivery-time cost, the same
	// reason StageDifficultyRating is listed above.
	StageResourceAndEffectDeclaration: PhaseSpecification,
	// StageThreatModel (PIPE-024) records trust boundaries, untrusted
	// inputs, secrets, and values that may never be emitted, decided
	// alongside contracts and difficulty-rating before any atom work
	// begins — filing its numeric tail under PhaseDelivery, where the
	// append happened to land it, would misreport a specification-time
	// decision as a delivery-time cost, the same reason StageDifficultyRating
	// is listed above.
	StageThreatModel: PhaseSpecification,
	// StageConcurrencyModel (PIPE-025) records what runs concurrently,
	// what is shared, and what ordering or atomicity that sharing
	// requires, decided alongside contracts and difficulty-rating before
	// any atom work begins — filing its numeric tail under PhaseDelivery,
	// where the append happened to land it, would misreport a
	// specification-time decision as a delivery-time cost, the same
	// reason StageDifficultyRating is listed above.
	StageConcurrencyModel: PhaseSpecification,
	// StageDependencyBudget (PIPE-026) records a fact about what will be
	// built, decided alongside contracts and difficulty-rating before any
	// atom work begins — filing its numeric tail under PhaseDelivery,
	// where the append happened to land it, would misreport a
	// specification-time decision as a delivery-time cost, the same
	// reason StageDifficultyRating is listed above.
	StageDependencyBudget: PhaseSpecification,
	// StageMoleculePropertyTests (PIPE-027) states a property over a
	// molecule composition — the same movement StageMoleculeRegistration
	// above files under PhaseMolecules despite its own numeric tail, and
	// docs/plan.md §33's refined flow agrees: row 30 sits between
	// molecules (29) and molecule-verification (31), inside the same
	// contiguous molecule movement StageMoleculeRegistration's row 34
	// belongs to. Filing it under PhaseDelivery, where the append happened
	// to land it, would misreport work the molecule movement did as a
	// delivery-time cost.
	StageMoleculePropertyTests: PhaseMolecules,
	// StageMoleculeMutation (PIPE-028) scores whether a molecule's own tests
	// detect a defect in how it is wired together — the same movement
	// StageMoleculePropertyTests above files under PhaseMolecules, and
	// docs/plan.md §33's refined flow agrees: row 32 sits immediately after
	// molecule-verification (31), inside the same contiguous molecule
	// movement. Filing it under PhaseDelivery, where the append happened to
	// land it, would misreport work the molecule movement did as a
	// delivery-time cost.
	StageMoleculeMutation: PhaseMolecules,
	// StageCrashRecovery (PIPE-036) kills and restarts the built program —
	// the same movement StageAdversarial and StageSecurityVerification
	// belong to — so it files under PhaseVerification rather than under
	// PhaseDelivery, where its numeric tail happened to append it.
	StageCrashRecovery: PhaseVerification,
	// StageFaultInjection (PIPE-035) probes this program's own boundaries
	// under an environmental fault — the same movement StageCrashRecovery,
	// StageAdversarial, and StageSecurityVerification belong to — so it
	// files under PhaseVerification rather than under PhaseDelivery, where
	// its numeric tail happened to append it.
	StageFaultInjection: PhaseVerification,
	// StageConcurrencyVerification (PIPE-029) tests StageConcurrencyModel's
	// ordering and atomicity claims — the same movement StageControlFlow
	// and StagePathCoverage belong to, and docs/plan.md §33's refined flow
	// agrees: row 40 sits inside "Phase D: Control, Concurrency, and
	// Failure", immediately after path-coverage. Filing it under
	// PhaseDelivery, where the append happened to land it, would misreport
	// a control-flow-movement check as a delivery-time cost.
	StageConcurrencyVerification: PhaseControlFlow,
	// StageReproducibleBuild (PIPE-034) asks what the built artifact itself
	// is worth beyond the tests passing — the same movement
	// StagePlatformMatrix and StageNonFunctional belong to — so it files
	// under PhaseVerification rather than under PhaseDelivery, where its
	// numeric tail happened to append it.
	StageReproducibleBuild: PhaseVerification,
	// StageRegression (PIPE-039) asks whether the pre-existing suite still
	// passes at the produced revision — the same movement
	// StageReproducibleBuild, StagePlatformMatrix, and StageNonFunctional
	// belong to — so it files under PhaseVerification rather than under
	// PhaseDelivery, where its numeric tail happened to append it.
	StageRegression: PhaseVerification,
	// StageChangedLineCoverage (PIPE-039a) measures the produced revision's
	// own tests against what it changed — the same movement
	// StageRegression above belongs to — so it files under
	// PhaseVerification rather than under PhaseDelivery, where its numeric
	// tail happened to append it.
	StageChangedLineCoverage: PhaseVerification,
	// StageAPISurface (PIPE-040) asks what the produced revision did to the
	// exported surface that predates it — the same movement StageRegression
	// and StageChangedLineCoverage above belong to — so it files under
	// PhaseVerification rather than under PhaseDelivery, where its numeric
	// tail happened to append it.
	StageAPISurface: PhaseVerification,
	// StageObservability (PIPE-038) examines the produced program's own
	// failure behaviour under a built, engineered scenario — the same
	// movement StageAdversarial, StageSecurityVerification, and
	// StageCrashRecovery belong to — so it files under PhaseVerification
	// rather than under PhaseDelivery, where its numeric tail happened to
	// append it.
	StageObservability: PhaseVerification,
	// StageFailurePathInjection (PIPE-031) forces every declared failure
	// path to occur and checks it against its own obligation -- the same
	// movement StageControlFlow, StagePathCoverage, and
	// StageConcurrencyVerification belong to, and docs/plan.md §33's
	// refined flow agrees: row 39 sits inside "Phase D: Control,
	// Concurrency, and Failure", immediately after path-coverage. Filing it
	// under PhaseDelivery, where the append happened to land it, would
	// misreport a control-flow-movement check as a delivery-time cost.
	StageFailurePathInjection: PhaseControlFlow,
	// StageIndependentReview (PIPE-043) examines the produced diff against
	// the specification from outside the diff's own authorship — the same
	// movement StageAdversarial, StageSecurityVerification, and
	// StageObservability belong to — so it files under PhaseVerification
	// rather than under PhaseDelivery, where its numeric tail happened to
	// append it.
	StageIndependentReview: PhaseVerification,
	// StageCompatibility (PIPE-041) examines the produced program's actual
	// relationship to the previous version's data and to an older peer's
	// wire contract — the same movement StageAPISurface, StageAdversarial,
	// StageSecurityVerification, and StageIndependentReview belong to — so
	// it files under PhaseVerification rather than under PhaseDelivery,
	// where its numeric tail happened to append it.
	StageCompatibility: PhaseVerification,
	// StageProgramFuzz (PIPE-032) exercises the built program the same way
	// StageAdversarial (31) does -- the same movement StageAdversarial,
	// StageSecurityVerification, StageObservability, and
	// StageIndependentReview belong to -- so it files under
	// PhaseVerification rather than under PhaseDelivery, where its numeric
	// tail happened to append it.
	StageProgramFuzz: PhaseVerification,
	// StageResourceLifetime (PIPE-030) proves what StageResourceAndEffect
	// Declaration named is actually released -- the same movement
	// StageControlFlow, StagePathCoverage, StageFailurePathInjection, and
	// StageConcurrencyVerification belong to, and docs/plan.md §33's
	// refined flow agrees: row 41 sits inside "Phase D: Control,
	// Concurrency, and Failure", immediately after concurrency-verification.
	// Filing it under PhaseDelivery, where the append happened to land it,
	// would misreport a control-flow-movement check as a delivery-time
	// cost.
	StageResourceLifetime: PhaseControlFlow,
	// StageDependencyAudit (PIPE-033) checks the assembled program's own
	// go.mod/go.sum against pinning, use, licence compatibility, known
	// vulnerabilities, and the stage-48 budget -- the same movement
	// StageAssembly, StageProgram, StageIntegrationTests, and
	// StageEndToEndTests belong to (phaseBounds files StageEndToEndTests
	// under PhaseProgram), and docs/plan.md §33's refined flow agrees: row
	// 43 sits immediately after assembly (42), inside "Phase E: The
	// Program". Filing it under PhaseDelivery, where the append happened
	// to land it, would misreport a program-assembly-time check as a
	// delivery-time cost.
	StageDependencyAudit: PhaseProgram,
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
