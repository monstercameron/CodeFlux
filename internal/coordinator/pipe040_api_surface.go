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
	// Changed is the subset of Candidate this run itself produced or changed.
	// It scopes the MINIMAL claim only, and it scopes the RESULT rather than
	// the input: ComputeUnusedExports must keep seeing every file, because a
	// symbol is unused only when NOTHING anywhere references it, and hiding
	// the unchanged files would turn every cross-package caller invisible and
	// report half the module unused (PIPE-163j).
	//
	// Empty means unscoped, which is the honest default when attribution
	// could not be established: the gate then examines everything, exactly as
	// it did before, rather than silently narrowing to nothing.
	Changed []pipeline.APISurfaceFile
}

// attributableUnusedExports narrows a module-wide unused-export result to the
// symbols this run's own changed files declare.
//
// The narrowing is by DECLARATION, not by package: a package holding one
// changed file must not answer for an untouched symbol beside it. An empty
// changed set means attribution established nothing, and the whole result is
// returned unnarrowed -- failing toward examining more, which is the same
// direction every other attribution-scoped gate takes (PIPE-111a).
func attributableUnusedExports(
	unused []pipeline.ExportedSymbol, changed []pipeline.APISurfaceFile,
) ([]pipeline.ExportedSymbol, error) {
	if len(changed) == 0 {
		return unused, nil
	}
	declared, err := pipeline.ComputeExportedSurface(changed)
	if err != nil {
		return nil, err
	}
	own := make(map[string]bool, len(declared))
	for _, symbol := range declared {
		own[symbol.Package+"|"+symbol.Name] = true
	}
	attributable := make([]pipeline.ExportedSymbol, 0, len(unused))
	for _, symbol := range unused {
		if own[symbol.Package+"|"+symbol.Name] {
			attributable = append(attributable, symbol)
		}
	}
	return attributable, nil
}

// apiSurfaceMinimalityScope says which population the minimality claim was
// judged over, so a held row cannot be read as a module-wide guarantee.
func apiSurfaceMinimalityScope(changed []pipeline.APISurfaceFile) string {
	if len(changed) == 0 {
		return "whole module: attribution established no changed file set, so " +
			"the minimality claim was not narrowed"
	}
	return "this run's own changed files; usage was resolved across the whole module"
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
//
// Interface (PIPE-163l/PIPE-163j).
//
// Population: TWO, and they are not the same one. The MINIMAL claim runs
// pipeline.ComputeUnusedExports over input.Candidate, which
// apiSurfaceStageOutcome fills from workingTreeAPISurfaceFiles -- every Go
// file in the module, with no reference to what this run produced or
// changed. The UNBROKEN claim compares pipeline.ComputeExportedSurface of
// input.Base against the candidate's, scoped to the task's base revision.
// So one claim is answerable for the run and the other is answerable for the
// repository, which is the PIPE-115 defect the coverage gate already removed
// and this stage still carries (recorded in pipe163j_interface_test.go).
//
// Consumed upstream facts: the worktree binding's BaseRevision
// (resolveBaseRevision), the module root and import paths
// (moduleRootIn/goImportPathFor), and the base revision's files read through
// `git ls-tree`/`git show` by baseRevisionAPISurfaceFiles.
//
// Produced states: skipped when nothing was captured; broke naming
// package.Name for every unused export; broke when either side will not
// parse; broke naming every removed or resignatured export; held. Evidence
// (PIPE-164 envelope): exported_symbols_examined and established_by from the
// population, claims_measured/claims_unmeasured naming whether the
// base-revision comparison happened, and the Extra keys unused,
// unused_module_wide, minimality_scope, error, scope, compared.
//
// Skip-authority shape: bare, deliberately -- "nothing has been captured"
// means nothing looked, and the bundle must fail closed on it.
//
// Adjacent-stage invariants: greenfield is also the SILENT DEGRADATION
// path. resolveBaseRevision returns "" for a missing repository or a failed
// binding read, and baseRevisionAPISurfaceFiles returns ok=false with a nil
// error when `git ls-tree` fails, so Compared false covers both "there is no
// base" and "the base could not be read" -- which is why the held verdict
// below may not claim a comparison when Compared is false. Stage 64 answers
// the same "what did the previous version carry" question from `git show
// HEAD:` instead of from this base revision; the two disagree once the run
// has committed (pinned in pipe163j_interface_test.go).
func checkAPISurface(input apiSurfaceInput, declared bool) stageOutcome {
	if !declared {
		// STAYS BARE (PIPE-164c): "nothing captured the surface" is an
		// unwired gate, not a population this run scanned and found empty,
		// so it carries no StageSkip and the bundle keeps failing it closed.
		return skippedEnvelope(
			"stage 63's api surface has not been captured for this run "+
				"yet: nothing parses a run's produced tree into "+
				"pipeline.APISurfaceFile values, so there is nothing "+
				"pipeline.ComputeUnusedExports or "+
				"pipeline.JudgeAPISurfaceUnbroken can honestly examine",
			pipeline.StageEvidence{
				Extra: map[string]any{"reason": "no api surface input was supplied"},
			})
	}
	unused, err := pipeline.ComputeUnusedExports(input.Candidate)
	if err != nil {
		return brokeEnvelope(
			"could not compute the exported surface: "+err.Error(),
			pipeline.StageEvidence{Extra: map[string]any{"error": err.Error()}})
	}
	// THE RESULT IS SCOPED, NOT THE INPUT. Every file above; only this run's
	// own exports below. Before this, a symbol the run never opened was named
	// as the reason the run failed -- the defect PIPE-115 removed from the
	// coverage gate, still live here, and sharp enough that a run changing
	// NOTHING failed for a pre-existing unused export (PIPE-163j).
	attributable, filterErr := attributableUnusedExports(unused.Unused, input.Changed)
	if filterErr != nil {
		return brokeEnvelope(
			"could not compute this run's own exported surface: "+filterErr.Error(),
			pipeline.StageEvidence{Extra: map[string]any{"error": filterErr.Error()}})
	}
	if len(attributable) > 0 {
		names := make([]string, 0, len(attributable))
		for _, sym := range attributable {
			names = append(names, sym.Package+"."+sym.Name)
		}
		return brokeEnvelope(
			"the api surface exports symbols referenced from nowhere",
			pipeline.StageEvidence{
				Extra: map[string]any{
					"unused":             names,
					"unused_module_wide": len(unused.Unused),
					"minimality_scope":   apiSurfaceMinimalityScope(input.Changed),
				},
			})
	}

	baseSurface, err := pipeline.ComputeExportedSurface(input.Base)
	if err != nil {
		return brokeEnvelope(
			"could not compute the base revision's exported surface: "+err.Error(),
			pipeline.StageEvidence{Extra: map[string]any{"error": err.Error()}})
	}
	candidateSurface, err := pipeline.ComputeExportedSurface(input.Candidate)
	if err != nil {
		return brokeEnvelope(
			"could not compute the candidate's exported surface: "+err.Error(),
			pipeline.StageEvidence{Extra: map[string]any{"error": err.Error()}})
	}
	compatibility, err := pipeline.JudgeAPISurfaceUnbroken(input.Scope, baseSurface, candidateSurface)
	if err != nil {
		return brokeEnvelope(
			"the api surface broke compatibility: "+err.Error(),
			pipeline.StageEvidence{Extra: map[string]any{"error": err.Error()}})
	}
	envelope := pipeline.StageEvidence{
		Population: &pipeline.StagePopulation{
			Subject:    "exported_symbols",
			Examined:   len(candidateSurface),
			Derivation: pipeline.DerivationDerived,
			EstablishedBy: "go/ast parse of the produced tree's Go files, " +
				"cross-package usage resolved over the whole module",
		},
		Extra: map[string]any{
			"scope": string(compatibility.Scope), "compared": compatibility.Compared,
			// A held row is exactly where "nothing unused" gets read as a
			// module-wide guarantee, so the scope travels with it and not
			// only with the failure (PIPE-164c).
			"minimality_scope": apiSurfaceMinimalityScope(input.Changed),
		},
	}
	// A VERDICT MAY NOT CLAIM THE COMPARISON ITS OWN EVIDENCE SAYS DID NOT
	// HAPPEN. JudgeAPISurfaceUnbroken is careful here and says so in its own
	// doc comment: greenfield returns Compared false precisely so an empty
	// diff is not reported as a pass. This sentence then said "broke no
	// export the base revision carried" either way, with compared: false
	// sitting beside it in the evidence contradicting it.
	//
	// It matters most where it is least visible: greenfield is also the
	// SILENT DEGRADATION path. apiSurfaceStageOutcome falls back to it when
	// the worktree binding carries no base revision and when `git ls-tree`
	// fails, neither of which returns an error, so a run whose base revision
	// could not be READ was told that it broke none of the base revision's
	// exports (PIPE-163j).
	if !compatibility.Compared {
		// The uncompared half, as data: a reader grading this row does not
		// have to parse the detail sentence to learn that one of the stage's
		// two claims was never evaluated.
		envelope.Claims = &pipeline.StageClaims{
			Measured: []string{"exported symbols referenced from nowhere"},
			Unmeasured: []string{
				"exports the base revision carried: no base-revision surface " +
					"was compared, which is also what this stage records when " +
					"the base revision could not be read",
			},
		}
		return heldEnvelope(
			"the api surface exports nothing unused; no base-revision "+
				"surface was compared, so this stage makes no claim about "+
				"exports the base revision carried",
			envelope)
	}
	envelope.Claims = &pipeline.StageClaims{
		Measured: []string{
			"exported symbols referenced from nowhere",
			"every export the base revision carried, by name, kind and signature",
		},
	}
	return heldEnvelope(
		"the api surface exports nothing unused and broke no export the base revision carried",
		envelope)
}
