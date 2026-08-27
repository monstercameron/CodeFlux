package coordinator

import (
	"codeflux.dev/codeflux/internal/pipeline"
)

// checkResourceAndEffectDeclaration is stage 45's (resource-and-effect-
// declaration, PIPE-023) coordinator performer.
//
// pipeline.DeclareResourcesAndEffects is real, directly tested, and pure
// over a caller-supplied []pipeline.DeclaredResource (pipeline/
// pipe023_resource_declaration.go). This wrapper closes the same narrow gap
// checkDataModel does: pipeline.Checks named the pipeline-package function
// itself as Performer, which TestPIPE004a_EveryDeclaredStagePerformerExists
// refuses because it does not resolve against internal/coordinator's own
// declarations. checkResourceLifetime (pipe030_resource_lifetime.go)
// already calls pipeline.DeclareResourcesAndEffects directly, from a
// statically-derived resource list of its own -- this wrapper is the
// separate, honestly-undeclared-input path for stage 45 itself, not a
// duplicate of stage 52's already-wired one.
//
// declared distinguishes a run that actually supplied its own resource
// declaration from one that has not -- an empty declaration is otherwise
// indistinguishable from "nothing was declared" (see
// ResourceAndEffectDeclaration's own doc comment: "returns an honest
// zero-resource ResourceAndEffectDeclaration for a nil or empty entry
// list"), and reporting that case held would fabricate a declaration this
// run never made.
//
// The call site that adapts a run's own contracts into declared resources
// remains Unestablished (PIPE-023's own checks.go entry): agent_execution.go
// is reserved for the single wiring packet and is not touched here.
// Interface (PIPE-163l).
//
// Population: the resources analyzeResourceLifetime found in the produced
// source -- unlike stages 47 and 48, this deriver genuinely populates its
// slice, and stage 52 judges the same analysis from the lifetime side. The
// declaration IS the derived list; the gate is whether every declared
// resource named a release path.
//
// declared is passed true unconditionally by the call site, because the
// analysis always runs: the distinction it carries elsewhere -- derived
// versus never adapted -- does not apply here.
func checkResourceAndEffectDeclaration(resources []pipeline.DeclaredResource, declared bool) stageOutcome {
	if !declared {
		return skippedWith(
			"stage 45's resource-and-effect declaration has not been "+
				"derived from this run's contracts yet: nothing adapts a "+
				"run's contracts into declared resource entries, so there "+
				"is nothing pipeline.DeclareResourcesAndEffects can "+
				"honestly declare",
			map[string]any{"reason": "no resource declaration was supplied"})
	}
	declaration, err := pipeline.DeclareResourcesAndEffects(resources)
	if err != nil {
		return broke(
			"the declared resources were refused: "+err.Error(),
			map[string]any{"error": err.Error()})
	}
	return heldEnvelope(
		"every declared resource named a release path",
		pipeline.StageEvidence{Population: &pipeline.StagePopulation{
			Subject:       "resource",
			Examined:      len(declaration.DeclaredResources()),
			Derivation:    pipeline.DerivationDerived,
			EstablishedBy: "the resource-lifetime analysis over the parsed produced source",
		}})
}
