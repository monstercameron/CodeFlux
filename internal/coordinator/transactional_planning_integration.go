package coordinator

import (
	"encoding/json"
	"fmt"
	"reflect"
	"slices"

	"codeflux.dev/codeflux/internal/planning"
)

// planningRepairIntegrationBase materializes the coordinator-owned lifecycle
// envelope shared by every sibling patch before their model-owned leaves are
// merged. Repair application is monotone: it invalidates the accepted phase
// node and appends one revision-scoped successor. The epoch root therefore is
// not the structural three-way ancestor of sibling patch payloads—the no-op
// successor is. Building it through the same phase repair functions prevents
// a shared successor node from being misclassified as two conflicting adds.
func planningRepairIntegrationBase(base planning.Graph, phase planning.PhaseKind) (planning.Graph, error) {
	switch phase {
	case planning.PhaseInterface:
		current, err := acceptedInterfaceRepairSource(base)
		if err != nil {
			return planning.Graph{}, err
		}
		return applyInterfacePhaseAnswer(base, interfaceAnswerFromSpecification(*current))
	case planning.PhaseSemantics:
		return applySemanticsPhaseRepair(base, semanticsPhaseAnswer{})
	case planning.PhaseArchitecture:
		return applyArchitecturePhaseRepair(base, architecturePhaseAnswer{})
	default:
		return base, nil
	}
}

// mergePlanningJSON performs a deterministic three-way merge. Identified
// planning collections merge by stable host ID; scalar collections and
// unkeyed values merge only when one side preserved the base or both sides
// produced the same value. Uncertain overlap is a conflict, never last-writer
// wins.
func mergePlanningJSON(base, left, right any, path string) (any, error) {
	if reflect.DeepEqual(left, right) {
		return left, nil
	}
	if reflect.DeepEqual(left, base) {
		return right, nil
	}
	if reflect.DeepEqual(right, base) {
		return left, nil
	}
	switch baseTyped := base.(type) {
	case map[string]any:
		leftTyped, leftOK := left.(map[string]any)
		rightTyped, rightOK := right.(map[string]any)
		if !leftOK || !rightOK {
			return nil, fmt.Errorf("planning integration type conflict at %s", path)
		}
		keys := map[string]bool{}
		for key := range baseTyped {
			keys[key] = true
		}
		for key := range leftTyped {
			keys[key] = true
		}
		for key := range rightTyped {
			keys[key] = true
		}
		ordered := make([]string, 0, len(keys))
		for key := range keys {
			ordered = append(ordered, key)
		}
		slices.Sort(ordered)
		merged := make(map[string]any, len(ordered))
		for _, key := range ordered {
			baseValue, baseExists := baseTyped[key]
			leftValue, leftExists := leftTyped[key]
			rightValue, rightExists := rightTyped[key]
			value, exists, err := mergePlanningPresence(baseValue, baseExists, leftValue, leftExists, rightValue, rightExists, path+"/"+key)
			if err != nil {
				return nil, err
			}
			if exists {
				merged[key] = value
			}
		}
		return merged, nil
	case []any:
		leftTyped, leftOK := left.([]any)
		rightTyped, rightOK := right.([]any)
		if !leftOK || !rightOK {
			return nil, fmt.Errorf("planning integration collection conflict at %s", path)
		}
		if planningListHasStableIDs(baseTyped) && planningListHasStableIDs(leftTyped) && planningListHasStableIDs(rightTyped) {
			return mergePlanningIDList(baseTyped, leftTyped, rightTyped, path)
		}
	}
	return nil, fmt.Errorf("planning integration overlapping write at %s", path)
}

func mergePlanningPresence(base any, baseExists bool, left any, leftExists bool, right any, rightExists bool, path string) (any, bool, error) {
	if leftExists == rightExists && (!leftExists || reflect.DeepEqual(left, right)) {
		return left, leftExists, nil
	}
	if leftExists == baseExists && (!leftExists || reflect.DeepEqual(left, base)) {
		return right, rightExists, nil
	}
	if rightExists == baseExists && (!rightExists || reflect.DeepEqual(right, base)) {
		return left, leftExists, nil
	}
	if baseExists && leftExists && rightExists {
		merged, err := mergePlanningJSON(base, left, right, path)
		return merged, true, err
	}
	return nil, false, fmt.Errorf("planning integration add/remove conflict at %s", path)
}

func planningObjectID(value any) string {
	object, ok := value.(map[string]any)
	if !ok {
		return ""
	}
	if id, _ := object["id"].(string); id != "" {
		return id
	}
	id, _ := object["ID"].(string)
	return id
}

func planningListHasStableIDs(values []any) bool {
	seen := map[string]bool{}
	for _, value := range values {
		id := planningObjectID(value)
		if id == "" || seen[id] {
			return false
		}
		seen[id] = true
	}
	return len(values) > 0
}

func mergePlanningIDList(base, left, right []any, path string) ([]any, error) {
	index := func(values []any) map[string]any {
		result := make(map[string]any, len(values))
		for _, value := range values {
			result[planningObjectID(value)] = value
		}
		return result
	}
	baseByID, leftByID, rightByID := index(base), index(left), index(right)
	ordered, included := []string{}, map[string]bool{}
	for _, value := range base {
		id := planningObjectID(value)
		ordered, included[id] = append(ordered, id), true
	}
	additions := []string{}
	for id := range leftByID {
		if !included[id] {
			additions, included[id] = append(additions, id), true
		}
	}
	for id := range rightByID {
		if !included[id] {
			additions, included[id] = append(additions, id), true
		}
	}
	slices.Sort(additions)
	ordered = append(ordered, additions...)
	result := make([]any, 0, len(ordered))
	for _, id := range ordered {
		value, exists, err := mergePlanningPresence(baseByID[id], baseByID[id] != nil, leftByID[id], leftByID[id] != nil, rightByID[id], rightByID[id] != nil, path+"["+id+"]")
		if err != nil {
			return nil, err
		}
		if exists {
			result = append(result, value)
		}
	}
	return result, nil
}

func mergePlanningDocuments(baseJSON string, candidateJSON []string) (string, error) {
	if len(candidateJSON) == 0 {
		return "", fmt.Errorf("planning integration has no candidates")
	}
	decode := func(raw string) (any, error) {
		var value any
		err := json.Unmarshal([]byte(raw), &value)
		return value, err
	}
	base, err := decode(baseJSON)
	if err != nil {
		return "", err
	}
	merged := base
	for index, raw := range candidateJSON {
		candidate, err := decode(raw)
		if err != nil {
			return "", err
		}
		if index == 0 {
			merged = candidate
			continue
		}
		merged, err = mergePlanningJSON(base, merged, candidate, "$")
		if err != nil {
			return "", err
		}
	}
	encoded, err := json.Marshal(merged)
	return string(encoded), err
}
