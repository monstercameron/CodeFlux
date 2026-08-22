package coordinator

import (
	"codeflux.dev/codeflux/internal/pipeline"
)

// apiSurfaceInput bundles the values checkAPISurface needs to answer both of
// stage 63's own claims: the MINIMAL claim (ComputeUnusedExports, over the
// candidate revision alone) and the UNBROKEN claim (JudgeAPISurfaceUnbroken,
// comparing base against candidate). Scope carries APISurfaceScopeGreenfield
// for a brand-new package with no base revision to have broken -- see
// JudgeAPISurfaceUnbroken's own doc comment.
type apiSurfaceInput struct {
	Base      []pipeline.APISurfaceFile
	Candidate []pipeline.APISurfaceFile
	Scope     pipeline.APISurfaceChangeScope
}

// checkAPISurface is stage 63's (api-surface, PIPE-040) coordinator
// performer.
//
// pipeline.ComputeUnusedExports and pipeline.JudgeAPISurfaceUnbroken are
// both real, directly tested, and pure over caller-supplied
// []pipeline.APISurfaceFile / []pipeline.ExportedSymbol values (pipeline/
// pipe040_api_surface.go); neither reads a worktree file or shells out. This
// wrapper closes the same gap the other declaration-shaped wrappers above
// do, with one addition: pipeline.Checks previously named this stage's
// Performer "ComputeUnusedExports/JudgeAPISurfaceUnbroken" -- a slash-joined
// pair of names that is not a valid Go identifier and could never have
// resolved against anything, in this package or any other. A stage bound to
// two functions needs one coordinator entry point that calls both, the same
// way checkSecurityVerification calls VerifySecurityAgainstThreatModel's own
// two internal halves; it does not need, and cannot have, a Performer field
// naming two functions at once.
//
// declared distinguishes a run whose produced tree was actually captured
// into apiSurfaceInput from one where nothing has been captured yet. An
// empty Candidate is not an honest "nothing exported" the way an empty
// DependencyBudget is: ComputeUnusedExports over zero files answers a
// question about a produced tree this run has not actually looked at, so
// calling it on an uncaptured input and reporting a result would fabricate
// evidence about source nothing examined.
//
// The call site that parses a real run's produced tree into APISurfaceFile
// values and captures the base-revision surface remains Unestablished
// (PIPE-040's own checks.go entry): agent_execution.go is reserved for the
// single wiring packet and is not touched here.
func checkAPISurface(input apiSurfaceInput, declared bool) stageOutcome {
	if !declared {
		return skippedWith(
			"stage 63's api surface has not been captured for this run "+
				"yet: nothing parses a run's produced tree into "+
				"pipeline.APISurfaceFile values, so there is nothing "+
				"pipeline.ComputeUnusedExports or "+
				"pipeline.JudgeAPISurfaceUnbroken can honestly examine",
			map[string]any{"reason": "no api surface input was supplied"})
	}
	unused, err := pipeline.ComputeUnusedExports(input.Candidate)
	if err != nil {
		return broke(
			"could not compute the exported surface: "+err.Error(),
			map[string]any{"error": err.Error()})
	}
	if len(unused.Unused) > 0 {
		names := make([]string, 0, len(unused.Unused))
		for _, sym := range unused.Unused {
			names = append(names, sym.Package+"."+sym.Name)
		}
		return broke(
			"the api surface exports symbols referenced from nowhere",
			map[string]any{"unused": names})
	}

	baseSurface, err := pipeline.ComputeExportedSurface(input.Base)
	if err != nil {
		return broke(
			"could not compute the base revision's exported surface: "+err.Error(),
			map[string]any{"error": err.Error()})
	}
	candidateSurface, err := pipeline.ComputeExportedSurface(input.Candidate)
	if err != nil {
		return broke(
			"could not compute the candidate's exported surface: "+err.Error(),
			map[string]any{"error": err.Error()})
	}
	compatibility, err := pipeline.JudgeAPISurfaceUnbroken(input.Scope, baseSurface, candidateSurface)
	if err != nil {
		return broke(
			"the api surface broke compatibility: "+err.Error(),
			map[string]any{"error": err.Error()})
	}
	return held(
		"the api surface exports nothing unused and broke no export the base revision carried",
		map[string]any{"scope": string(compatibility.Scope), "compared": compatibility.Compared})
}
