package coordinator

import (
	"codeflux.dev/codeflux/internal/pipeline"
)

// checkDependencyBudget is stage 48's (dependency-budget, PIPE-026)
// coordinator performer.
//
// pipeline.NewDependencyBudget is real, directly tested, and pure over a
// caller-supplied []pipeline.DependencyBudgetEntry (pipeline/
// pipe026_dependency_budget.go). This wrapper closes the same narrow gap
// checkConcurrencyModel does: the Performer named the pipeline-package
// constructor itself, which does not resolve against internal/coordinator's
// own declarations. It is distinct from AuditDependencies
// (pipe033_dependency_audit.go, stage 55, dependency-audit), which checks a
// run's actual dependencies against the budget this stage constructs, not
// against a fabricated one.
//
// declared distinguishes a run that supplied real budget entries from one
// that has not -- DependencyBudget's own doc comment is explicit that "an
// honest empty DependencyBudget for a nil or empty entry list" is the
// correct answer for a standard-library-only program, which is exactly why
// this wrapper cannot infer absence from an empty entries slice: doing so
// would either report a genuinely dependency-free run skipped, or construct
// a never-derived budget from nothing and report it held.
//
// The call site that adapts a run's declared dependency entries into this
// constructor remains Unestablished (PIPE-026's own checks.go entry):
// agent_execution.go is reserved for the single wiring packet and is not
// touched here.
// Interface (PIPE-163l).
//
// Population: dependency budget entries derived from what the PRODUCED FILES
// IMPORT -- not from go.mod, which is read only to learn this run's own module
// path so a self-import is not counted as a dependency. Everything else is
// classified by whether its first path element contains a dot, the same rule
// the Go toolchain applies to separate a fetched module from the standard
// library (the 8/24 packet).
//
// WHAT THE DERIVED PATH CAN CARRY: only the empty budget.
// deriveDependencyBudget reports underived the moment a third-party import
// appears, and otherwise returns an empty entry list, so it has no path that
// populates an entry. entry_derivation records that, because entry_count: 0
// otherwise reads as a measured absence of dependencies rather than as the
// reach of the deriver -- the distinction stage 46 secret_derivation records
// for a field nothing fills (PIPE-163c C3).
func checkDependencyBudget(entries []pipeline.DependencyBudgetEntry, declared bool) stageOutcome {
	if !declared {
		return skippedWith(
			"stage 48's dependency budget has not been derived from this "+
				"run's declared dependencies yet: nothing adapts a run's "+
				"declared dependency entries into this constructor, so "+
				"there is nothing pipeline.NewDependencyBudget can "+
				"honestly construct",
			map[string]any{"reason": "no dependency budget entries were supplied"})
	}
	budget, err := pipeline.NewDependencyBudget(entries)
	if err != nil {
		return broke(
			"the declared dependency budget was refused: "+err.Error(),
			map[string]any{"error": err.Error()})
	}
	return heldEnvelope(
		"the declared dependency budget constructed without refusal",
		pipeline.StageEvidence{
			Population: &pipeline.StagePopulation{
				Subject:  "entry",
				Examined: len(budget.Entries()),
				Derivation: pipeline.EmptyCaseOnly(
					"the deriver admits a budget solely for a module " +
						"importing nothing outside its own packages and the " +
						"standard library, and reports underived otherwise, " +
						"so it can never populate an entry"),
				EstablishedBy: "a go/ast scan of what the produced files import",
			},
			Extra: map[string]any{"empty": budget.Empty()},
		})
}
