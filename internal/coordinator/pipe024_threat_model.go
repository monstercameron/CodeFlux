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
// Interface (PIPE-163l).
//
// Population: whatever deriveProcessBoundaryThreatModel (agent_stage_appended.go)
// read from the produced source -- process-input channels the program
// actually reads, declared as untrusted crossings validated by the program
// own parsing. Upstream facts: the go/ast scan of every non-test produced
// file. Outputs: held when the declaration constructs, broke when
// pipeline.NewThreatModel refuses it, or a skip when nothing derived one.
// Evidence: trust_boundary_count, untrusted_input_count, secret_count, and
// secret_derivation, which says the third of those is the absence of a
// deriver rather than a scan result.
//
// Shared invariant: this declaration is the ONE source stages 59 and 60 read
// about secrets -- 59 for whether a leak check has a population, 60 for
// whether it may probe one. A probe asserting a declared secret this model
// does not hold is verifying a different program (PIPE-163c). Pinned in
// pipe163c_interface_test.go.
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
	return heldEnvelope(
		"the declared threat model constructed without refusal",
		pipeline.StageEvidence{
			// The secret population carries the honesty axis structurally
			// (PIPE-164d): what was previously the prose marker
			// secret_derivation is now StagePopulation.Derivation, and it
			// flattens to that same key, so durable rows are unchanged.
			Population: &pipeline.StagePopulation{
				Subject:  "secret",
				Examined: len(model.Secrets()),
				Derivation: pipeline.NotDerived(
					"no deriver maps a requirement or source onto declared " +
						"secrets yet, so this count is the absence of a " +
						"derivation rather than an examined-and-empty set"),
				EstablishedBy: "the process-boundary threat model derived from a go/ast scan of the produced source",
			},
			Extra: map[string]any{
				"trust_boundary_count":  len(model.TrustBoundaries()),
				"untrusted_input_count": len(model.UntrustedInputs()),
			},
		})
}
