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
// Interface (PIPE-163l).
//
// Population: the concurrency model deriveConcurrencyModel produced. That
// deriver reports underived the moment a goroutine, channel, select, send, or
// sync import appears, and otherwise returns the zero-unit model, so a held
// row here is always the honest empty case and never a modelled concurrent
// design. Stage 51 consumes the same fact from the other side: derived means
// there is nothing to interleave, underived means there is and no model
// describes it.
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
	// The zero-unit model is the ONLY one this constructor can be handed:
	// deriveConcurrencyModel reports underived the moment a goroutine,
	// channel, select, send, or sync import appears, so a held row here is
	// always the honest empty case rather than a modelled concurrent design
	// (PIPE-163h).
	return heldEnvelope(
		"the declared concurrency model validated",
		pipeline.StageEvidence{
			Population: &pipeline.StagePopulation{
				Subject:  "unit",
				Examined: len(model.Units),
				Derivation: pipeline.EmptyCaseOnly(
					"the deriver reports underived the moment a goroutine, " +
						"channel, select, send or sync import appears, so it " +
						"can only ever hand this constructor the zero-unit model"),
				EstablishedBy: "a go/ast scan of the produced source for concurrency constructs",
			},
			Extra: map[string]any{"shared_count": len(model.Shared)},
		})
}
