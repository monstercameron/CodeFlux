package coordinator

import (
	"sort"
	"strings"

	"codeflux.dev/codeflux/internal/pipeline"
)

const semanticFrontierPolicyVersion = "semantic-frontier-proxy-v1"

var semanticRepairCategories = map[string]bool{
	"acceptance": true, "acceptance-overfit": true,
	"adversarial": true, "adversarial-review": true,
	"atom-fuzz": true, "atom-fuzz-target": true,
	"atom-fuzz-repair": true, "atom-mutation": true,
	"deterministic-refinement": true, "failure-handling": true,
	"global-invariants": true,
}

// observeAdaptiveRouting produces a shadow recommendation from structured
// frontier facts. It cannot move the run: convergence remains the authority
// until retained outcomes calibrate this proxy against cost and success.
func observeAdaptiveRouting(
	settings pipeline.Settings,
	from, actual, gate string,
	repeats int,
	facts map[string]any,
) map[string]any {
	categories := repairCategoryNames(facts)
	if len(categories) == 0 && strings.TrimSpace(gate) != "" {
		categories = []string{gate}
	}
	score := 0
	components := map[string]int{}
	for _, category := range categories {
		weight := 8
		if semanticRepairCategories[category] {
			weight = 25
		}
		components[category] = weight
		score += weight
	}
	if len(categories) > 1 {
		breadth := (len(categories) - 1) * 5
		components["breadth"] = breadth
		score += breadth
	}
	if repeats > 1 {
		repetition := (repeats - 1) * 10
		components["repetition"] = repetition
		score += repetition
	}
	if score > 100 {
		score = 100
	}
	distance := "local"
	switch {
	case score >= 70:
		distance = "severe"
	case score >= 45:
		distance = "broad"
	case score >= 20:
		distance = "semantic"
	}
	recommendation := from
	reason := "the bounded frontier is local enough to retry at the current capability"
	if score >= 20 {
		if next, exists := settings.NextRung(from); exists {
			recommendation = next
			reason = "semantic or broad debt recommends one bounded capability step"
		}
	}
	if actual == "" {
		actual = from
	}
	return map[string]any{
		"semantic_distance":            "proxy-" + distance,
		"semantic_distance_score":      score,
		"semantic_distance_components": components,
		"semantic_distance_policy":     semanticFrontierPolicyVersion,
		"smart_routing_mode":           "shadow",
		"smart_routing_recommendation": recommendation,
		"smart_routing_reason":         reason,
		"smart_routing_actual":         actual,
		"smart_routing_agreed":         recommendation == actual,
	}
}

func repairCategoryNames(facts map[string]any) []string {
	seen := map[string]bool{}
	switch categories := facts["repair_categories"].(type) {
	case []string:
		for _, category := range categories {
			if category = strings.TrimSpace(category); category != "" {
				seen[category] = true
			}
		}
	case []any:
		for _, raw := range categories {
			if category, ok := raw.(string); ok {
				if category = strings.TrimSpace(category); category != "" {
					seen[category] = true
				}
			}
		}
	}
	result := make([]string, 0, len(seen))
	for category := range seen {
		result = append(result, category)
	}
	sort.Strings(result)
	return result
}
