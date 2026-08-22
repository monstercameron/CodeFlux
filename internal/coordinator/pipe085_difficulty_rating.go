package coordinator

import (
	"codeflux.dev/codeflux/internal/pipeline"
)

// checkDifficultyRating is stage 42's (difficulty-rating, PIPE-085)
// coordinator performer.
//
// pipeline.RateDifficultyFromContract is real, directly tested, and pure
// over a caller-supplied pipeline.ContractProperties (pipeline/
// pipe086_087_difficulty_rubric.go). This wrapper closes the same narrow
// gap the other declaration-shaped wrappers above do: the Performer named
// the pipeline-package function itself, which does not resolve against
// internal/coordinator's own declarations.
//
// computed distinguishes a run whose contract was actually adapted into
// ContractProperties from one where nothing has been adapted yet.
// ContractProperties' own doc comment names this exact seam: "A caller
// adapting describeContracts' own map[string]any evidence into this shape
// is the clean seam this ticket set is asked to expose rather than to
// wire." A zero-value ContractProperties is not a neutral or empty rating
// the way an empty DependencyBudget is a real empty budget -- it rates as
// Direct regardless of what the real contract states, so calling
// RateDifficultyFromContract on one nothing derived and reporting the
// stage held would report a rating this run's contract never earned.
//
// The call site that adapts describeContracts' own evidence into
// ContractProperties remains Unestablished (PIPE-085's own checks.go
// entry): agent_execution.go is reserved for the single wiring packet and
// is not touched here.
func checkDifficultyRating(props pipeline.ContractProperties, computed bool) stageOutcome {
	if !computed {
		return skippedWith(
			"stage 42's difficulty rating has not been computed for this "+
				"run yet: nothing adapts describeContracts' own evidence "+
				"into pipeline.ContractProperties, so there is nothing "+
				"pipeline.RateDifficultyFromContract can honestly rate",
			map[string]any{"reason": "no contract properties were supplied"})
	}
	tier, justification := pipeline.RateDifficultyFromContract(props)
	return held(
		"rated "+tier+": "+justification,
		map[string]any{"tier": tier, "justification": justification})
}
