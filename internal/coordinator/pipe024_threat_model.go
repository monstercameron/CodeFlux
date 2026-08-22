package coordinator

import (
	"codeflux.dev/codeflux/internal/pipeline"
)

// threatModelDeclaration bundles the four caller-supplied slices
// pipeline.NewThreatModel takes as separate arguments, so checkThreatModel
// has one value to say "declared" or "not declared" about rather than four
// independently-present-or-absent slices that could disagree with each
// other about whether a run actually declared a threat model at all.
type threatModelDeclaration struct {
	Boundaries []pipeline.TrustBoundary
	Inputs     []pipeline.UntrustedInput
	Secrets    []pipeline.DeclaredSecret
	NeverEmit  []pipeline.NeverEmitValue
}

// checkThreatModel is stage 46's (threat-model, PIPE-024) coordinator
// performer.
//
// pipeline.NewThreatModel is real, directly tested, and pure over
// caller-supplied trust boundaries, untrusted inputs, secrets, and
// never-emit values (pipeline/pipe024_threat_model.go). This wrapper closes
// the same narrow gap checkDataModel and checkResourceAndEffectDeclaration
// do: the Performer named the pipeline-package constructor itself, which
// does not resolve against internal/coordinator's own declarations.
//
// declared distinguishes a run that supplied a real declaration from one
// that has not -- NewThreatModel's own doc comment is explicit that "a run
// that touches no credential ... is a real, honest state, not a sign the
// stage was skipped", which is exactly why this wrapper cannot infer
// absence from an empty threatModelDeclaration: doing so would either
// report a genuinely credential-free run as skipped, or call
// NewThreatModel on a fabricated empty declaration and report a
// never-derived threat model held. declared is the caller's own statement
// of which case this is, kept separate from the declaration's own content.
//
// The call site that adapts a run's contracts into trust boundaries,
// untrusted inputs, secrets, and never-emit values remains Unestablished
// (PIPE-024's own checks.go entry): agent_execution.go is reserved for the
// single wiring packet and is not touched here.
func checkThreatModel(decl threatModelDeclaration, declared bool) stageOutcome {
	if !declared {
		return skippedWith(
			"stage 46's threat model has not been derived from this run's "+
				"contracts yet: nothing adapts a run's contracts into "+
				"trust boundaries, untrusted inputs, secrets, and "+
				"never-emit values, so there is nothing "+
				"pipeline.NewThreatModel can honestly construct",
			map[string]any{"reason": "no threat model declaration was supplied"})
	}
	model, err := pipeline.NewThreatModel(decl.Boundaries, decl.Inputs, decl.Secrets, decl.NeverEmit)
	if err != nil {
		return broke(
			"the declared threat model was refused: "+err.Error(),
			map[string]any{"error": err.Error()})
	}
	return held(
		"the declared threat model constructed without refusal",
		map[string]any{
			"trust_boundary_count":  len(model.TrustBoundaries()),
			"untrusted_input_count": len(model.UntrustedInputs()),
			"secret_count":          len(model.Secrets()),
		})
}
