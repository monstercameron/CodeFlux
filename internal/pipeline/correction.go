package pipeline

import "sort"

// CorrectionFrontier returns the smallest stage set that must be recomputed
// after the named stages fail or become stale. It includes each root and every
// transitive dependent, but never unrelated prerequisites or siblings. The
// result follows Flow order so prompts, ledgers, and schedulers stay stable.
func CorrectionFrontier(requirements []Requirement, roots []Number) []Number {
	needed := make(map[Number]bool, len(roots))
	for _, root := range roots {
		needed[root] = true
	}
	changed := true
	for changed {
		changed = false
		for _, requirement := range requirements {
			if needed[requirement.Stage] {
				continue
			}
			for _, dependency := range requirement.Requires {
				if needed[dependency] {
					needed[requirement.Stage] = true
					changed = true
					break
				}
			}
		}
	}
	result := make([]Number, 0, len(needed))
	for stage := range needed {
		result = append(result, stage)
	}
	sort.Slice(result, func(i, j int) bool { return result[i] < result[j] })
	return result
}

// IntersectStages preserves candidates' order while retaining only members of
// the correction frontier. A nil frontier means a normal full run; a non-nil
// empty frontier means no stage needs execution.
func IntersectStages(candidates []Number, frontier map[Number]bool) []Number {
	if frontier == nil {
		return append([]Number(nil), candidates...)
	}
	result := make([]Number, 0, len(candidates))
	for _, stage := range candidates {
		if frontier[stage] {
			result = append(result, stage)
		}
	}
	return result
}

// RequirementsForStages retains the full declared dependency list for each
// selected stage. A correction scheduler supplies exact cached results for
// prerequisites outside the selection; deleting those edges would allow a
// descendant to run without proving the state it depends on.
func RequirementsForStages(requirements []Requirement, stages []Number) []Requirement {
	selected := make(map[Number]bool, len(stages))
	for _, stage := range stages {
		selected[stage] = true
	}
	result := make([]Requirement, 0, len(stages))
	for _, requirement := range requirements {
		if !selected[requirement.Stage] {
			continue
		}
		result = append(result, Requirement{
			Stage:    requirement.Stage,
			Requires: append([]Number(nil), requirement.Requires...),
		})
	}
	return result
}
