package pipeline

// PIPE-084. RungAtLeast answers "how often was each rung reached" for one
// run: whether the rung it finished on is at least as costly as a candidate
// rung, using the same model-then-effort ordering validateEscalation
// enforces (rungCost). A run's finishing rung being at or past a candidate
// means the run passed through or landed on that rung on its way there,
// because the ladder only ever climbs (PIPE-077 refuses a descending one).
func RungAtLeast(candidate, finished string) (bool, error) {
	candidateRung, err := ParseRung(candidate)
	if err != nil {
		return false, err
	}
	finishedRung, err := ParseRung(finished)
	if err != nil {
		return false, err
	}
	return rungCost(finishedRung) >= rungCost(candidateRung), nil
}
