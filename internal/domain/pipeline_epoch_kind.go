package domain

// PipelineEpochKind classifies WHAT one durable pipeline epoch or attempt
// record IS for, recorded once at creation and never inferred afterward
// (R36-SPINE-010).
//
// Five heterogeneous mechanisms already mint their own record of one
// pipeline epoch or attempt -- a planning boundary, a coding-model run, a
// validation run, a repair epoch, and a recovery attempt -- each in its own
// identity space. Nothing previously named which of those five a given row
// was, so a reader auditing the pipeline's history had no closed vocabulary
// to ask "what kind of epoch was this" and could only guess from context.
type PipelineEpochKind string

const (
	// PipelineEpochKindPlanningBoundary marks a planning-graph epoch: the
	// boundary between one accepted planning frontier and the next.
	PipelineEpochKindPlanningBoundary PipelineEpochKind = "planning-boundary"
	// PipelineEpochKindCodingModel marks a run attempt that produced or
	// changed code.
	PipelineEpochKindCodingModel PipelineEpochKind = "coding-model"
	// PipelineEpochKindValidation marks a validation-run attempt.
	PipelineEpochKindValidation PipelineEpochKind = "validation"
	// PipelineEpochKindRepair marks a repair epoch (transactional repair).
	PipelineEpochKindRepair PipelineEpochKind = "repair"
	// PipelineEpochKindRecovery marks a recovery attempt.
	PipelineEpochKindRecovery PipelineEpochKind = "recovery"

	// PipelineEpochKindUnknown is never persisted. It is the value a reader
	// reports for a legacy row, or a subject nobody has recorded a kind for
	// yet -- read back on a miss, never guessed forward from context. See
	// AllPipelineEpochKinds and IsValid, which both deliberately exclude it:
	// a caller may not assert this value at creation.
	PipelineEpochKindUnknown PipelineEpochKind = "unknown"
)

var pipelineEpochKinds = []PipelineEpochKind{
	PipelineEpochKindPlanningBoundary,
	PipelineEpochKindCodingModel,
	PipelineEpochKindValidation,
	PipelineEpochKindRepair,
	PipelineEpochKindRecovery,
}

// AllPipelineEpochKinds returns the complete declared kind set a row may be
// CREATED with. PipelineEpochKindUnknown is deliberately excluded.
func AllPipelineEpochKinds() []PipelineEpochKind {
	return append([]PipelineEpochKind(nil), pipelineEpochKinds...)
}

// IsValid reports whether kind is one of the five kinds a caller may assert
// at creation. PipelineEpochKindUnknown returns false here on purpose: it is
// a read-side default for absence, not a value anything may claim.
func (kind PipelineEpochKind) IsValid() bool {
	return containsState(pipelineEpochKinds, kind)
}

// PipelineEpochSubjectKind names which of the five existing identity spaces
// a pipeline_epoch_kinds row's subject_id belongs to. Closed: adding a sixth
// subject is a schema change, not a string nobody validated.
type PipelineEpochSubjectKind string

const (
	PipelineEpochSubjectRun                PipelineEpochSubjectKind = "run"
	PipelineEpochSubjectRepairEpoch        PipelineEpochSubjectKind = "repair-epoch"
	PipelineEpochSubjectPlanningGraph      PipelineEpochSubjectKind = "planning-graph"
	PipelineEpochSubjectValidationRun      PipelineEpochSubjectKind = "validation-run"
	PipelineEpochSubjectRecoveryAssessment PipelineEpochSubjectKind = "recovery-assessment"
)

var pipelineEpochSubjectKinds = []PipelineEpochSubjectKind{
	PipelineEpochSubjectRun,
	PipelineEpochSubjectRepairEpoch,
	PipelineEpochSubjectPlanningGraph,
	PipelineEpochSubjectValidationRun,
	PipelineEpochSubjectRecoveryAssessment,
}

// AllPipelineEpochSubjectKinds returns the complete declared subject-kind
// set.
func AllPipelineEpochSubjectKinds() []PipelineEpochSubjectKind {
	return append([]PipelineEpochSubjectKind(nil), pipelineEpochSubjectKinds...)
}

// IsValid reports whether the subject kind is declared.
func (kind PipelineEpochSubjectKind) IsValid() bool {
	return containsState(pipelineEpochSubjectKinds, kind)
}
