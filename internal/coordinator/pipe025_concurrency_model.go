package coordinator

import (
	"codeflux.dev/codeflux/internal/pipeline"
)

// checkConcurrencyModel is stage 47's (concurrency-model, PIPE-025)
// coordinator performer.
//
// pipeline.ValidateConcurrencyModel is real, directly tested, and pure over
// a caller-supplied pipeline.ConcurrencyModel (pipeline/
// pipe025_concurrency_model.go). This wrapper closes the same narrow gap
// checkThreatModel does: the Performer named the pipeline-package validator
// itself, which does not resolve against internal/coordinator's own
// declarations.
//
// declared distinguishes a run that supplied a real declaration from one
// that has not. ConcurrencyModel's own doc comment is explicit that "a
// ConcurrencyModel with no Units and no Shared is not a missing record: it
// is the honest declaration that the work is fully sequential" -- which is
// exactly why declared must be a separate, explicit statement from the
// caller rather than inferred from an empty model: this wrapper cannot
// otherwise tell a genuinely sequential run apart from a run whose
// concurrency model nothing has derived yet, and reporting the latter held
// would fabricate a declaration this run never made.
//
// The call site that adapts a run's design into a ConcurrencyModel remains
// Unestablished (PIPE-025's own checks.go entry): agent_execution.go is
// reserved for the single wiring packet and is not touched here.
func checkConcurrencyModel(model pipeline.ConcurrencyModel, declared bool) stageOutcome {
	if !declared {
		return skippedWith(
			"stage 47's concurrency model has not been derived from this "+
				"run's design yet: nothing adapts a run's design into a "+
				"pipeline.ConcurrencyModel, so there is nothing "+
				"pipeline.ValidateConcurrencyModel can honestly validate",
			map[string]any{"reason": "no concurrency model declaration was supplied"})
	}
	if err := pipeline.ValidateConcurrencyModel(model); err != nil {
		return broke(
			"the declared concurrency model was refused: "+err.Error(),
			map[string]any{"error": err.Error()})
	}
	return held(
		"the declared concurrency model validated",
		map[string]any{
			"unit_count":   len(model.Units),
			"shared_count": len(model.Shared),
		})
}
