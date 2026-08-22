package coordinator

import (
	"codeflux.dev/codeflux/internal/pipeline"
)

// checkCompatibility is stage 64's (compatibility, PIPE-041) coordinator
// performer.
//
// pipeline.ValidateCompatibility is real, directly tested, and pure over a
// caller-supplied pipeline.CompatibilityDeclaration (pipeline/
// pipe041_compatibility.go). This wrapper closes the same narrow gap the
// other declaration-shaped wrappers above do: the Performer named the
// pipeline-package validator itself, which does not resolve against
// internal/coordinator's own declarations.
//
// declared distinguishes a run that actually diffed its wire contract and
// evidence-bearing columns against the base revision from one that has
// not. ValidateCompatibility's own doc comment is explicit that "a nil or
// empty declaration is not refused outright ... a run examining no field,
// reading no legacy column, and stating no migration exists at all has
// nothing to report a break in" -- which is exactly why this wrapper cannot
// infer absence from a zero-value CompatibilityDeclaration: an empty
// declaration validates trivially, so calling ValidateCompatibility on one
// nothing derived and reporting the stage held would fabricate a comparison
// this run never performed.
//
// The call site that diffs a run's produced wire contract and
// evidence-bearing columns against the base revision remains Unestablished
// (PIPE-041's own checks.go entry): agent_execution.go is reserved for the
// single wiring packet and is not touched here.
func checkCompatibility(declaration pipeline.CompatibilityDeclaration, declared bool) stageOutcome {
	if !declared {
		return skippedWith(
			"stage 64's compatibility declaration has not been derived "+
				"from this run's wire contract yet: nothing diffs a run's "+
				"produced wire contract and evidence-bearing columns "+
				"against the base revision, so there is nothing "+
				"pipeline.ValidateCompatibility can honestly validate",
			map[string]any{"reason": "no compatibility declaration was supplied"})
	}
	validated, err := pipeline.ValidateCompatibility(declaration)
	if err != nil {
		return broke(
			"the declared compatibility was refused: "+err.Error(),
			map[string]any{"error": err.Error()})
	}
	return held(
		"the declared compatibility validated",
		map[string]any{
			"field_surface_count": len(validated.FieldSurface),
			"legacy_read_count":   len(validated.LegacyReads),
		})
}
