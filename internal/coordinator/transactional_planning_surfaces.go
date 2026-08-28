package coordinator

import (
	"slices"

	"codeflux.dev/codeflux/internal/planning"
	"codeflux.dev/codeflux/internal/repair"
)

func planningRepairSemanticEdges(graph planning.Graph, works []repair.FindingWork) []repair.SemanticEdge {
	findingsBySurface := map[string][]string{}
	for _, work := range works {
		for _, surface := range work.Writes.Items() {
			findingsBySurface[surface.Name] = append(findingsBySurface[surface.Name], work.ID)
		}
	}
	edges := map[string]repair.SemanticEdge{}
	rank := func(strength repair.DependencyStrength) int {
		switch strength {
		case repair.DependencySoft:
			return 1
		case repair.DependencyHard:
			return 2
		case repair.DependencyMerge:
			return 3
		default:
			return 0
		}
	}
	add := func(fromSurface, toSurface string, strength repair.DependencyStrength) {
		for _, from := range findingsBySurface[fromSurface] {
			for _, to := range findingsBySurface[toSurface] {
				if from == to {
					continue
				}
				key := from + "\x00" + to
				if prior, ok := edges[key]; !ok || rank(strength) > rank(prior.Strength) {
					edges[key] = repair.SemanticEdge{From: from, To: to, Strength: strength}
				}
			}
		}
	}
	for _, node := range graph.Nodes {
		if node.Interface != nil {
			for _, surface := range node.Interface.Surfaces {
				members := []string{surface.ID}
				for _, value := range surface.Inputs {
					members = append(members, value.ID)
				}
				for _, value := range surface.Outputs {
					members = append(members, value.ID)
				}
				for _, value := range surface.Statuses {
					members = append(members, value.ID)
				}
				for _, value := range surface.Unresolved {
					members = append(members, value.ID)
				}
				for left := 0; left < len(members); left++ {
					for right := left + 1; right < len(members); right++ {
						// Shared interface membership is uncertain coupling. Give it a
						// deterministic direction so groups serialize without falsely
						// claiming an atomic invariant.
						if members[left] < members[right] {
							add(members[left], members[right], repair.DependencySoft)
						} else {
							add(members[right], members[left], repair.DependencySoft)
						}
					}
				}
			}
		}
		if node.Semantics != nil {
			for _, relation := range node.Semantics.Relations {
				for _, dependency := range relation.RelationIDs {
					add(dependency, relation.ID, repair.DependencyHard)
				}
			}
		}
		if node.Architecture != nil {
			relationsByComponent := map[string][]string{}
			for _, component := range node.Architecture.Components {
				relationsByComponent[component.ID] = component.SemanticRelationIDs
				for left := 0; left < len(component.SemanticRelationIDs); left++ {
					for right := left + 1; right < len(component.SemanticRelationIDs); right++ {
						add(component.SemanticRelationIDs[left], component.SemanticRelationIDs[right], repair.DependencyMerge)
						add(component.SemanticRelationIDs[right], component.SemanticRelationIDs[left], repair.DependencyMerge)
					}
				}
			}
			for _, dependency := range node.Architecture.Dependencies {
				for _, from := range relationsByComponent[dependency.FromComponentID] {
					for _, to := range relationsByComponent[dependency.ToComponentID] {
						add(from, to, repair.DependencyHard)
					}
				}
			}
		}
	}
	// A choice resolution, its assertion, and every production/test unit bound
	// to that assertion are one semantic write closure. Execution repair
	// reconstructs those records together, so scheduling findings on them as
	// independent writers creates sibling patches that compete on
	// InterfaceResolutions[*].Decision. Collapse the complete closure before
	// dispatch: one model proposes one immutable delta and the deterministic
	// coordinator integrates it once.
	nodes := map[string]planning.Node{}
	for _, node := range graph.Nodes {
		nodes[node.ID] = node
	}
	for _, resolution := range graph.InterfaceResolutions {
		members := []string{resolution.ID, resolution.ExecutionNodeID, resolution.VerificationNodeID}
		if resolution.NumericContract != nil {
			members = append(members, resolution.NumericContract.ID)
		}
		if verification := nodes[resolution.VerificationNodeID]; verification.Verification != nil {
			for _, assertion := range verification.Verification.ChoiceAssertions {
				if assertion.UnresolvedID == resolution.UnresolvedID {
					members = append(members, assertion.ID)
					if assertion.NumericContract != nil {
						members = append(members, assertion.NumericContract.ID)
					}
				}
			}
		}
		for _, node := range graph.Nodes {
			if node.Execution == nil || !slices.Contains(node.Execution.VerificationNodeIDs, resolution.VerificationNodeID) {
				continue
			}
			members = append(members, node.ID, node.Execution.ID)
		}
		slices.Sort(members)
		members = slices.Compact(members)
		for left := 0; left < len(members); left++ {
			for right := left + 1; right < len(members); right++ {
				add(members[left], members[right], repair.DependencyMerge)
				add(members[right], members[left], repair.DependencyMerge)
			}
		}
	}
	result := make([]repair.SemanticEdge, 0, len(edges))
	for _, edge := range edges {
		result = append(result, edge)
	}
	slices.SortFunc(result, func(a, b repair.SemanticEdge) int {
		if a.From+a.To < b.From+b.To {
			return -1
		}
		if a.From+a.To > b.From+b.To {
			return 1
		}
		return 0
	})
	return result
}

// canonicalPlanningRepairSurfaces is the host-owned vocabulary a reviewer may
// route findings onto. Reviewer prose can select one of these exact identities;
// it cannot invent a new write surface. The catalog intentionally includes the
// fine-grained phase artifacts that repair deltas actually name, not merely the
// coarse planning node IDs.
func canonicalPlanningRepairSurfaces(graph planning.Graph) []repair.Surface {
	byKey := map[string]repair.Surface{}
	add := func(kind repair.SurfaceKind, name string, parents ...string) {
		if name == "" {
			return
		}
		parent := ""
		if len(parents) != 0 {
			parent = parents[0]
		}
		surface := repair.Surface{Kind: kind, Name: name, Parent: parent}
		byKey[surface.Key()] = surface
	}
	for _, node := range graph.Nodes {
		add(repair.SurfaceInvariant, node.ID)
		if node.Interface != nil {
			add(repair.SurfaceAPI, node.Interface.ID)
			for _, surface := range node.Interface.Surfaces {
				add(repair.SurfaceAPI, surface.ID)
				owner := repair.Surface{Kind: repair.SurfaceAPI, Name: surface.ID}.Key()
				for _, input := range surface.Inputs {
					add(repair.SurfaceAPI, input.ID, owner)
				}
				for _, output := range surface.Outputs {
					add(repair.SurfaceAPI, output.ID, owner)
				}
				for _, status := range surface.Statuses {
					add(repair.SurfaceStateKey, status.ID, owner)
				}
				for _, unresolved := range surface.Unresolved {
					add(repair.SurfaceInvariant, unresolved.ID, owner)
				}
				for _, grammar := range surface.Grammars {
					grammarParent := repair.Surface{Kind: repair.SurfaceSchema, Name: grammar.ID}.Key()
					add(repair.SurfaceSchema, grammar.ID, owner)
					for _, segment := range grammar.Segments {
						add(repair.SurfaceSchema, segment.ID, grammarParent)
					}
				}
			}
			for _, deferred := range node.Interface.DeferredSemantics {
				parent := ""
				if deferred.ScopeID != "" {
					parent = repair.Surface{Kind: repair.SurfaceAPI, Name: deferred.ScopeID}.Key()
				}
				add(repair.SurfaceInvariant, deferred.ID, parent)
			}
		}
		if node.Semantics != nil {
			for _, entity := range node.Semantics.Entities {
				add(repair.SurfaceType, entity.ID)
			}
			for _, transition := range node.Semantics.Transitions {
				add(repair.SurfaceStateKey, transition.ID)
			}
			for _, effect := range node.Semantics.Effects {
				add(repair.SurfaceSymbol, effect.ID)
			}
			for _, invariant := range node.Semantics.Invariants {
				add(repair.SurfaceInvariant, invariant.ID)
			}
			for _, relation := range node.Semantics.Relations {
				add(repair.SurfaceDependency, relation.ID)
			}
		}
		if node.Architecture != nil {
			for _, component := range node.Architecture.Components {
				add(repair.SurfacePackage, component.ID)
				for _, relationID := range component.SemanticRelationIDs {
					add(repair.SurfaceDependency, relationID)
				}
			}
			for _, boundary := range node.Architecture.Boundaries {
				add(repair.SurfaceAPI, boundary.ID)
			}
		}
		if node.Behavior != nil {
			for _, unit := range node.Behavior.Units {
				add(repair.SurfaceSymbol, unit.ID)
			}
		}
		if node.Verification != nil {
			owner := repair.Surface{Kind: repair.SurfaceInvariant, Name: node.ID}.Key()
			for _, assertion := range node.Verification.Assertions {
				add(repair.SurfaceInvariant, assertion.ID, owner)
			}
			for _, assertion := range node.Verification.ContractAssertions {
				add(repair.SurfaceInvariant, assertion.ID, owner)
			}
			for _, assertion := range node.Verification.ChoiceAssertions {
				add(repair.SurfaceInvariant, assertion.ID, owner)
				if assertion.NumericContract != nil {
					add(repair.SurfaceSchema, assertion.NumericContract.ID,
						repair.Surface{Kind: repair.SurfaceInvariant, Name: assertion.ID}.Key())
				}
			}
		}
		if node.Execution != nil {
			add(repair.SurfaceFile, node.Execution.ID, repair.Surface{Kind: repair.SurfaceInvariant, Name: node.ID}.Key())
		}
	}
	for _, resolution := range graph.InterfaceResolutions {
		add(repair.SurfaceInvariant, resolution.ID,
			repair.Surface{Kind: repair.SurfaceInvariant, Name: resolution.VerificationNodeID}.Key())
		if resolution.NumericContract != nil {
			add(repair.SurfaceSchema, resolution.NumericContract.ID,
				repair.Surface{Kind: repair.SurfaceInvariant, Name: resolution.ID}.Key())
		}
	}
	result := make([]repair.Surface, 0, len(byKey))
	for _, surface := range byKey {
		result = append(result, surface)
	}
	slices.SortFunc(result, func(a, b repair.Surface) int {
		if a.Key() < b.Key() {
			return -1
		}
		if a.Key() > b.Key() {
			return 1
		}
		return 0
	})
	return result
}

// expandInterfaceChoiceRepairSurfaces grants one repair group the complete
// semantic write closure of a routed implementation choice. Execution repair
// reconstructs the resolution, its assertion, bound units, and structured
// numeric contract together; leasing only the reviewer-named assertion or
// test unit makes every correct reconstruction appear as a collateral write.
func expandInterfaceChoiceRepairSurfaces(graph planning.Graph, catalog []repair.Surface, routedIDs []string, resolved map[string]repair.Surface) {
	routed := make(map[string]bool, len(routedIDs))
	for _, id := range routedIDs {
		routed[id] = true
	}
	nodes := make(map[string]planning.Node, len(graph.Nodes))
	for _, node := range graph.Nodes {
		nodes[node.ID] = node
	}
	for _, resolution := range graph.InterfaceResolutions {
		members := map[string]bool{
			resolution.ID: true, resolution.ExecutionNodeID: true, resolution.VerificationNodeID: true,
		}
		if resolution.NumericContract != nil {
			members[resolution.NumericContract.ID] = true
		}
		if verification := nodes[resolution.VerificationNodeID]; verification.Verification != nil {
			for _, assertion := range verification.Verification.ChoiceAssertions {
				if assertion.UnresolvedID != resolution.UnresolvedID {
					continue
				}
				members[assertion.ID] = true
				if assertion.NumericContract != nil {
					members[assertion.NumericContract.ID] = true
				}
			}
		}
		for _, node := range graph.Nodes {
			if node.Execution == nil || !slices.Contains(node.Execution.VerificationNodeIDs, resolution.VerificationNodeID) {
				continue
			}
			members[node.ID] = true
			members[node.Execution.ID] = true
		}
		selected := false
		for id := range members {
			selected = selected || routed[id]
		}
		if !selected {
			continue
		}
		for _, surface := range catalog {
			if members[surface.Name] {
				resolved[surface.Key()] = surface
			}
		}
	}
}

// expandAggregateOverflowRepairSurfaces turns the host's bounded overflow
// placeholder into the exact existing scopes that a model may use when it
// replaces that placeholder with canonical unresolved leaves. The model still
// decides which leaves are required and authors them; this only makes the
// mutation lease reflect the semantic coupling already asserted by the
// review. Without it, the reviewer can request overflow decomposition while
// leasing only the disappearing placeholder, making every correct add-child
// operation fail scope validation.
func expandAggregateOverflowRepairSurfaces(catalog []repair.Surface, routedIDs []string, resolved map[string]repair.Surface) {
	byKey := make(map[string]repair.Surface, len(catalog))
	for _, surface := range catalog {
		byKey[surface.Key()] = surface
	}
	descendsFrom := func(surface repair.Surface, ancestor string) bool {
		seen := map[string]bool{}
		for parent := surface.Parent; parent != "" && !seen[parent]; {
			if parent == ancestor {
				return true
			}
			seen[parent] = true
			parent = byKey[parent].Parent
		}
		return false
	}
	for _, routedID := range routedIDs {
		if routedID != "unresolved-overflow" {
			continue
		}
		for _, overflow := range catalog {
			if overflow.Name != routedID || overflow.Parent == "" {
				continue
			}
			for _, candidate := range catalog {
				if candidate.Key() != overflow.Parent && descendsFrom(candidate, overflow.Parent) {
					resolved[candidate.Key()] = candidate
				}
			}
		}
	}
}
