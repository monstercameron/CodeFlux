package coordinator

import (
	"encoding/json"
	"fmt"
	"reflect"
	"slices"

	"codeflux.dev/codeflux/internal/domain"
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
	// PIPE-149w. Two sides that both ADDED the same element, with nothing in
	// the base, are merged element by element rather than refused whole.
	//
	// This is not an add/remove conflict at all -- nothing was removed. It is
	// two additions of one identity, and it happens because several planning
	// nodes are coordinator-derived and deterministically named from the
	// revision: applyModelVerificationPhase builds
	// `verification-acceptance-r<N>` and `verification-properties-r<N>` on
	// every patch, so any two repair groups in one batch necessarily both
	// contain them, differing only where their graphs differ. Refusing the
	// whole node discarded the entire integration over content the two sides
	// mostly agreed on. Rung 151's 2026-08-22 pass 18 died exactly there:
	// `planning integration add/remove conflict at
	// $/Nodes[verification-acceptance-r9]`, and the retained journal records
	// the same class against `$/Nodes[if-inventory-r4]` earlier.
	//
	// Merging with an absent base is strictly sharper than refusing: every key
	// the two additions agree on resolves, and disagreement still conflicts --
	// at the exact leaf that differs, named in the path, instead of at the node.
	// A genuine add/remove, where one side has the element and the other does
	// not, still falls through to the refusal below.
	// The empty base has to MATCH THE SHAPE, or the recursion does not descend.
	// mergePlanningJSON switches on the base's type, so handing it a nil base
	// falls straight through to its final refusal and the whole element is
	// still reported at the node -- no sharper than the message it replaced.
	// That was the first version of this fix, and its own test caught it.
	if !baseExists && leftExists && rightExists {
		if _, leftMap := left.(map[string]any); leftMap {
			if _, rightMap := right.(map[string]any); rightMap {
				merged, err := mergePlanningJSON(map[string]any{}, left, right, path)
				return merged, true, err
			}
		}
		if _, leftList := left.([]any); leftList {
			if _, rightList := right.([]any); rightList {
				merged, err := mergePlanningJSON([]any{}, left, right, path)
				return merged, true, err
			}
		}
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
	if id, _ := object["ID"].(string); id != "" {
		return id
	}
	return planningCompositeObjectID(object)
}

// planningCompositeObjectID names the planning records whose identity is a
// composite key rather than an `id` field (PIPE-149m).
//
// WHY THIS IS NOT A LOOSENING. mergePlanningJSON merges an identified
// collection element by element and conflicts only when two groups changed the
// SAME element. That is the behaviour every identified collection already
// gets. planning.Disposition simply has no field called `id` -- its identity
// is (PhaseNodeID, InputObligationID), which is exactly as stable and exactly
// as unique. Without this, planningListHasStableIDs saw an unidentified list,
// the merge fell through to its last case, and two repair groups that touched
// two DIFFERENT dispositions were reported as an overlapping write to the
// whole collection.
//
// Rung 151's 2026-08-22 pass 6 died that way at 87 seconds with "planning
// integration overlapping write at $/Dispositions", having cleared interface
// and begun its repair epoch. Two groups writing the same disposition still
// conflict, which is the property that matters.
func planningCompositeObjectID(object map[string]any) string {
	read := func(names ...string) string {
		for _, name := range names {
			if value, _ := object[name].(string); value != "" {
				return value
			}
		}
		return ""
	}
	phaseNode := read("phase_node_id", "PhaseNodeID")
	inputObligation := read("input_obligation_id", "InputObligationID")
	if phaseNode != "" && inputObligation != "" {
		return "disposition\x00" + phaseNode + "\x00" + inputObligation
	}
	// planning.Edge is {From, To, Kind} and nothing else, so the whole value IS
	// its identity (PIPE-149p). Two repair groups can therefore only ADD or
	// REMOVE an edge, never disagree about its content, which makes an
	// identified merge total for this collection: an element present in both
	// sides is unchanged, and one present in exactly one side is that side's
	// addition. Without a key the merger saw an unkeyed list and reported two
	// groups that added two DIFFERENT edges as one overlapping write, which is
	// how rung 151's 2026-08-22 pass 9 died at 253s with "planning integration
	// overlapping write at $/Edges".
	from := read("from", "From")
	to := read("to", "To")
	kind := read("kind", "Kind")
	if from != "" && to != "" && kind != "" && len(object) == 3 {
		return "edge\x00" + from + "\x00" + to + "\x00" + kind
	}
	return ""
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

// sequentialPatchChainTip reports the index (into patches) of the one patch
// whose staged ancestry — walked through parent revision ids across the whole
// epoch, integrations included — passes through every other patch in the
// batch, or -1 when the patches are not one chain. A batch whose groups
// staged strictly sequentially (each dispatched on the previous group's
// integrated result) accumulates all changes into that tip, so the tip is
// the integrated document and no re-merge against the batch base is needed
// (PIPE-151cm).
// stagedChainReachesBase reports whether walking the tip's staged ancestry
// (parent revision ids, integrations included) reaches the batch base. The
// chain-tip shortcut and the tip-vs-parent validation in PrepareFinalCandidate
// are sound only for a chain actually rooted at the base this batch claims;
// anything else falls back to the three-way merge and its whole-composite
// validation.
func stagedChainReachesBase(
	revisions []domain.CanonicalRepairRevision,
	tip domain.CanonicalRepairRevision,
	baseID domain.StagedRevisionID,
) bool {
	if tip.ID == baseID {
		return false
	}
	byID := make(map[domain.StagedRevisionID]domain.CanonicalRepairRevision, len(revisions))
	for _, revision := range revisions {
		byID[revision.ID] = revision
	}
	current, bound := tip.ID, len(revisions)+1
	for range bound {
		revision, ok := byID[current]
		if !ok || revision.ParentRevisionID == nil {
			return false
		}
		parent := *revision.ParentRevisionID
		if parent == baseID {
			return true
		}
		if parent == current {
			return false
		}
		current = parent
	}
	return false
}

func sequentialPatchChainTip(
	revisions []domain.CanonicalRepairRevision,
	patches []domain.CanonicalRepairRevision,
) int {
	if len(patches) == 0 {
		return -1
	}
	if len(patches) == 1 {
		return 0
	}
	byID := make(map[domain.StagedRevisionID]domain.CanonicalRepairRevision, len(revisions))
	for _, revision := range revisions {
		byID[revision.ID] = revision
	}
	ancestors := func(start domain.StagedRevisionID) map[domain.StagedRevisionID]bool {
		seen := map[domain.StagedRevisionID]bool{}
		current, bound := start, len(revisions)+1
		for range bound {
			revision, ok := byID[current]
			if !ok || revision.ParentRevisionID == nil {
				break
			}
			parent := *revision.ParentRevisionID
			if seen[parent] {
				break
			}
			seen[parent] = true
			current = parent
		}
		return seen
	}
	for tipIndex, tip := range patches {
		lineage := ancestors(tip.ID)
		allInside := true
		for otherIndex, other := range patches {
			if otherIndex == tipIndex {
				continue
			}
			if !lineage[other.ID] {
				allInside = false
				break
			}
		}
		if allInside {
			return tipIndex
		}
	}
	return -1
}
