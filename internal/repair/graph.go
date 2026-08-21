package repair

import (
	"fmt"
	"slices"
	"strings"
)

type DependencyStrength string

const (
	DependencyHard DependencyStrength = "HARD"
	// DependencySoft is an uncertain overlap. It orders separate groups and
	// never proves that they are safe to fan out.
	DependencySoft  DependencyStrength = "SOFT"
	DependencyMerge DependencyStrength = "MERGE"
)

type DependencyReason string

const (
	ReasonExplicit        DependencyReason = "explicit"
	ReasonWriteWrite      DependencyReason = "write-write"
	ReasonWriteRead       DependencyReason = "write-read"
	ReasonSharedContract  DependencyReason = "shared-contract"
	ReasonSharedInvariant DependencyReason = "shared-invariant"
	ReasonStaticSemantic  DependencyReason = "static-semantic"
)

type FindingWork struct {
	ID                   string
	Reads, Writes        SurfaceSet
	Invariants, Oracles  []string
	ExplicitDependencies []string
	EstimatedInputTokens int
	EstimatedCostMicros  int64
	Provider             string
}
type SemanticEdge struct {
	From, To string
	Strength DependencyStrength
}
type DependencyEdge struct {
	From, To string
	Strength DependencyStrength
	Reason   DependencyReason
}
type DependencyGraph struct {
	Nodes []FindingWork
	Edges []DependencyEdge
}

func BuildDependencyGraph(findings []FindingWork, semantic []SemanticEdge) (DependencyGraph, error) {
	nodes := append([]FindingWork(nil), findings...)
	slices.SortFunc(nodes, func(a, b FindingWork) int { return strings.Compare(a.ID, b.ID) })
	known := map[string]bool{}
	for _, node := range nodes {
		if validateID("finding", node.ID) != nil || known[node.ID] {
			return DependencyGraph{}, fmt.Errorf("%w: malformed or duplicate graph node", ErrInvalid)
		}
		known[node.ID] = true
	}
	edges := map[string]DependencyEdge{}
	add := func(edge DependencyEdge) {
		key := edge.From + "\x00" + edge.To
		if prior, ok := edges[key]; !ok || dependencyRank(edge.Strength) > dependencyRank(prior.Strength) {
			edges[key] = edge
		}
	}
	for _, node := range nodes {
		for _, dependency := range node.ExplicitDependencies {
			if !known[dependency] || dependency == node.ID {
				return DependencyGraph{}, fmt.Errorf("%w: unknown explicit dependency", ErrInvalid)
			}
			add(DependencyEdge{dependency, node.ID, DependencyHard, ReasonExplicit})
		}
	}
	for i, left := range nodes {
		for j := i + 1; j < len(nodes); j++ {
			right := nodes[j]
			ww, err := left.Writes.Intersects(right.Writes)
			if err != nil {
				return DependencyGraph{}, err
			}
			if ww {
				add(DependencyEdge{left.ID, right.ID, DependencyMerge, ReasonWriteWrite})
				add(DependencyEdge{right.ID, left.ID, DependencyMerge, ReasonWriteWrite})
				continue
			}
			lr, err := left.Writes.Intersects(right.Reads)
			if err != nil {
				return DependencyGraph{}, err
			}
			rl, err := right.Writes.Intersects(left.Reads)
			if err != nil {
				return DependencyGraph{}, err
			}
			if lr {
				add(DependencyEdge{left.ID, right.ID, DependencyHard, ReasonWriteRead})
			}
			if rl {
				add(DependencyEdge{right.ID, left.ID, DependencyHard, ReasonWriteRead})
			}
			if intersectsStrings(left.Invariants, right.Invariants) || intersectsStrings(left.Oracles, right.Oracles) {
				add(DependencyEdge{left.ID, right.ID, DependencyMerge, ReasonSharedInvariant})
				add(DependencyEdge{right.ID, left.ID, DependencyMerge, ReasonSharedInvariant})
			}
		}
	}
	for _, edge := range semantic {
		if !known[edge.From] || !known[edge.To] || edge.From == edge.To || (edge.Strength != DependencyHard && edge.Strength != DependencySoft && edge.Strength != DependencyMerge) {
			return DependencyGraph{}, fmt.Errorf("%w: malformed semantic edge", ErrInvalid)
		}
		add(DependencyEdge{edge.From, edge.To, edge.Strength, ReasonStaticSemantic})
	}
	result := DependencyGraph{Nodes: nodes}
	for _, edge := range edges {
		result.Edges = append(result.Edges, edge)
	}
	slices.SortFunc(result.Edges, func(a, b DependencyEdge) int {
		return strings.Compare(a.From+"\x00"+a.To+"\x00"+string(a.Strength)+"\x00"+string(a.Reason), b.From+"\x00"+b.To+"\x00"+string(b.Strength)+"\x00"+string(b.Reason))
	})
	return result, nil
}

func dependencyRank(strength DependencyStrength) int {
	switch strength {
	case DependencySoft:
		return 1
	case DependencyHard:
		return 2
	case DependencyMerge:
		return 3
	default:
		return 0
	}
}
func intersectsStrings(a, b []string) bool {
	set := map[string]bool{}
	for _, x := range a {
		set[x] = true
	}
	for _, x := range b {
		if set[x] {
			return true
		}
	}
	return false
}

type PatchGroup struct {
	ID                   string
	FindingIDs           []string
	DependsOn            []string
	Weight               int
	EstimatedInputTokens int
	EstimatedCostMicros  int64
	Provider             string
}
type RepairPlan struct{ Groups []PatchGroup }

func CompileRepairPlan(graph DependencyGraph) (RepairPlan, error) {
	// Only explicit MERGE edges and actual directional cycles collapse.
	// Uncertain SOFT overlap remains as separate, serialized groups.
	parent := map[string]string{}
	for _, n := range graph.Nodes {
		parent[n.ID] = n.ID
	}
	var find func(string) string
	find = func(x string) string {
		if parent[x] != x {
			parent[x] = find(parent[x])
		}
		return parent[x]
	}
	union := func(a, b string) {
		a, b = find(a), find(b)
		if a != b {
			if a < b {
				parent[b] = a
			} else {
				parent[a] = b
			}
		}
	}
	for _, e := range graph.Edges {
		if e.Strength == DependencyMerge {
			union(e.From, e.To)
		}
	}
	// Repeatedly collapse hard cycles at the current component level.
	for {
		changed := false
		reach := map[string]map[string]bool{}
		for _, e := range graph.Edges {
			a, b := find(e.From), find(e.To)
			if (e.Strength == DependencyHard || e.Strength == DependencySoft) && a != b {
				if reach[a] == nil {
					reach[a] = map[string]bool{}
				}
				reach[a][b] = true
			}
		}
		for k := range parent {
			r := find(k)
			if reach[r] == nil {
				reach[r] = map[string]bool{}
			}
		}
		for k := range reach {
			closure(k, reach, map[string]bool{})
		}
		for a, targets := range reach {
			for b := range targets {
				if reach[b][a] && find(a) != find(b) {
					union(a, b)
					changed = true
				}
			}
		}
		if !changed {
			break
		}
	}
	members := map[string][]string{}
	nodeByID := map[string]FindingWork{}
	for _, n := range graph.Nodes {
		root := find(n.ID)
		members[root] = append(members[root], n.ID)
		nodeByID[n.ID] = n
	}
	groupFor := map[string]string{}
	plan := RepairPlan{}
	for _, ids := range members {
		slices.Sort(ids)
		hash, _ := canonicalHash(ids)
		g := PatchGroup{ID: "group-" + hash[:16], FindingIDs: ids}
		providers := map[string]bool{}
		for _, id := range ids {
			n := nodeByID[id]
			g.EstimatedInputTokens += n.EstimatedInputTokens
			g.EstimatedCostMicros += n.EstimatedCostMicros
			if n.Provider != "" {
				providers[n.Provider] = true
			}
		}
		if len(providers) == 1 {
			for p := range providers {
				g.Provider = p
			}
		}
		for _, id := range ids {
			groupFor[id] = g.ID
		}
		plan.Groups = append(plan.Groups, g)
	}
	deps := map[string]map[string]bool{}
	for _, e := range graph.Edges {
		if e.Strength != DependencyHard && e.Strength != DependencySoft {
			continue
		}
		from, to := groupFor[e.From], groupFor[e.To]
		if from != to {
			if deps[to] == nil {
				deps[to] = map[string]bool{}
			}
			deps[to][from] = true
		}
	}
	for i := range plan.Groups {
		for dep := range deps[plan.Groups[i].ID] {
			plan.Groups[i].DependsOn = append(plan.Groups[i].DependsOn, dep)
		}
		slices.Sort(plan.Groups[i].DependsOn)
	}
	weights := map[string]int{}
	var weight func(string) int
	weight = func(id string) int {
		if weights[id] > 0 {
			return weights[id]
		}
		best := 0
		for _, g := range plan.Groups {
			if slices.Contains(g.DependsOn, id) {
				best = max(best, weight(g.ID))
			}
		}
		weights[id] = 1 + best
		return weights[id]
	}
	for i := range plan.Groups {
		plan.Groups[i].Weight = weight(plan.Groups[i].ID)
	}
	slices.SortFunc(plan.Groups, func(a, b PatchGroup) int { return strings.Compare(a.ID, b.ID) })
	return plan, nil
}
func closure(id string, graph map[string]map[string]bool, visiting map[string]bool) {
	if visiting[id] {
		return
	}
	visiting[id] = true
	for next := range graph[id] {
		closure(next, graph, visiting)
		for target := range graph[next] {
			graph[id][target] = true
		}
	}
	delete(visiting, id)
}

type ScheduleCaps struct {
	Concurrency         int
	ProviderConcurrency map[string]int
	AvailableTokens     int
	AvailableCostMicros int64
}

func ReadyGroups(plan RepairPlan, completed, running map[string]bool, caps ScheduleCaps) []PatchGroup {
	slots := caps.Concurrency - len(running)
	if slots <= 0 {
		return nil
	}
	usedProvider := map[string]int{}
	for _, g := range plan.Groups {
		if running[g.ID] {
			usedProvider[g.Provider]++
		}
	}
	candidates := []PatchGroup{}
	for _, g := range plan.Groups {
		if completed[g.ID] || running[g.ID] {
			continue
		}
		ready := true
		for _, dep := range g.DependsOn {
			if !completed[dep] {
				ready = false
			}
		}
		if ready {
			candidates = append(candidates, g)
		}
	}
	slices.SortFunc(candidates, func(a, b PatchGroup) int {
		if a.Weight != b.Weight {
			return b.Weight - a.Weight
		}
		return strings.Compare(a.ID, b.ID)
	})
	selected := []PatchGroup{}
	tokens, cost := 0, int64(0)
	for _, g := range candidates {
		if len(selected) >= slots {
			break
		}
		limit := caps.ProviderConcurrency[g.Provider]
		if limit > 0 && usedProvider[g.Provider] >= limit {
			continue
		}
		if caps.AvailableTokens >= 0 && tokens+g.EstimatedInputTokens > caps.AvailableTokens {
			continue
		}
		if caps.AvailableCostMicros >= 0 && cost+g.EstimatedCostMicros > caps.AvailableCostMicros {
			continue
		}
		selected = append(selected, g)
		tokens += g.EstimatedInputTokens
		cost += g.EstimatedCostMicros
		usedProvider[g.Provider]++
	}
	return selected
}
