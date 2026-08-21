package repair

import (
	"fmt"
	"slices"
	"strings"
)

type SurfaceKind string

const (
	SurfaceFile       SurfaceKind = "file"
	SurfacePackage    SurfaceKind = "package"
	SurfaceSymbol     SurfaceKind = "symbol"
	SurfaceType       SurfaceKind = "type"
	SurfaceAPI        SurfaceKind = "api"
	SurfaceSchema     SurfaceKind = "schema"
	SurfaceTable      SurfaceKind = "table"
	SurfaceColumn     SurfaceKind = "column"
	SurfaceStateKey   SurfaceKind = "state-key"
	SurfaceConfigKey  SurfaceKind = "config-key"
	SurfaceDependency SurfaceKind = "dependency"
	SurfaceInvariant  SurfaceKind = "invariant"
	SurfaceOracle     SurfaceKind = "oracle"
)

func (kind SurfaceKind) valid() bool {
	return slices.Contains([]SurfaceKind{SurfaceFile, SurfacePackage, SurfaceSymbol, SurfaceType, SurfaceAPI, SurfaceSchema, SurfaceTable, SurfaceColumn, SurfaceStateKey, SurfaceConfigKey, SurfaceDependency, SurfaceInvariant, SurfaceOracle}, kind)
}

type Surface struct {
	Kind   SurfaceKind `json:"kind"`
	Name   string      `json:"name"`
	Parent string      `json:"parent,omitempty"`
}

func (surface Surface) Key() string { return string(surface.Kind) + ":" + surface.Name }

// SurfaceSet keeps the selected authority surfaces separate from the canonical
// ancestry universe used to compare them.  A reviewer is allowed to select a
// narrow leaf without thereby acquiring write authority over every ancestor,
// but dependency analysis still needs the complete host-authenticated ancestry
// to prove that two leaves are related or disjoint.
type SurfaceSet struct {
	items    []Surface
	universe []Surface
}

func NewSurfaceSet(items ...Surface) (SurfaceSet, error) {
	copyItems := append([]Surface(nil), items...)
	slices.SortFunc(copyItems, func(a, b Surface) int { return strings.Compare(a.Key(), b.Key()) })
	known := map[string]Surface{}
	for _, item := range copyItems {
		if !item.Kind.valid() || validateID("surface name", item.Name) != nil || strings.Contains(item.Name, ":") {
			return SurfaceSet{}, fmt.Errorf("%w: malformed surface", ErrInvalid)
		}
		if _, duplicate := known[item.Key()]; duplicate {
			return SurfaceSet{}, fmt.Errorf("%w: duplicate surface %s", ErrInvalid, item.Key())
		}
		if item.Parent == item.Key() {
			return SurfaceSet{}, fmt.Errorf("%w: surface contains itself", ErrInvalid)
		}
		known[item.Key()] = item
	}
	for _, item := range copyItems {
		seen := map[string]bool{item.Key(): true}
		for parent := item.Parent; parent != ""; {
			if seen[parent] {
				return SurfaceSet{}, fmt.Errorf("%w: surface ancestry cycle", ErrInvalid)
			}
			seen[parent] = true
			value, exists := known[parent]
			if !exists {
				break
			}
			parent = value.Parent
		}
	}
	return SurfaceSet{items: copyItems, universe: append([]Surface(nil), copyItems...)}, nil
}

func (set SurfaceSet) Items() []Surface { return append([]Surface(nil), set.items...) }
func (set SurfaceSet) Len() int         { return len(set.items) }

// SurfaceProposal is reviewer-supplied routing evidence. It carries no scope
// authority until the host resolves it against an exact canonical catalog.
type SurfaceProposal struct {
	Kind   SurfaceKind `json:"kind"`
	Name   string      `json:"name"`
	Parent string      `json:"parent,omitempty"`
}

type UnresolvedSurfaceError struct{ Proposal SurfaceProposal }

func (failure UnresolvedSurfaceError) Error() string {
	return "UNRESOLVED_SURFACE: " + string(failure.Proposal.Kind) + ":" + failure.Proposal.Name
}

// ResolveSurfaceProposals authenticates reviewer proposals using host-derived
// surfaces. A proposal may narrow to an exact catalog item; it may never
// create a new writable surface or ancestry relationship.
func ResolveSurfaceProposals(proposals []SurfaceProposal, catalog SurfaceSet) (SurfaceSet, error) {
	resolved := make([]Surface, 0, len(proposals))
	byKey := make(map[string]Surface, catalog.Len())
	for _, surface := range catalog.Items() {
		byKey[surface.Key()] = surface
	}
	for _, proposal := range proposals {
		candidate := Surface(proposal)
		if !candidate.Kind.valid() || validateID("surface name", candidate.Name) != nil {
			return SurfaceSet{}, UnresolvedSurfaceError{Proposal: proposal}
		}
		canonical, exists := byKey[candidate.Key()]
		if !exists || (proposal.Parent != "" && proposal.Parent != canonical.Parent) {
			return SurfaceSet{}, UnresolvedSurfaceError{Proposal: proposal}
		}
		resolved = append(resolved, canonical)
	}
	selected, err := NewSurfaceSet(resolved...)
	if err != nil {
		return SurfaceSet{}, err
	}
	selected.universe = catalog.knownItems()
	return selected, nil
}

func (set SurfaceSet) knownItems() []Surface {
	if len(set.universe) != 0 {
		return append([]Surface(nil), set.universe...)
	}
	return set.Items()
}

func (set SurfaceSet) relation(a, b Surface) (bool, bool) {
	if a.Key() == b.Key() {
		return true, true
	}
	index := map[string]Surface{}
	for _, item := range set.knownItems() {
		index[item.Key()] = item
	}
	walk := func(child Surface, target string) (bool, bool) {
		for child.Parent != "" {
			if child.Parent == target {
				return true, true
			}
			parent, ok := index[child.Parent]
			if !ok {
				return false, false
			}
			child = parent
		}
		return false, true
	}
	contains, known := walk(a, b.Key())
	if contains {
		return true, true
	}
	other, otherKnown := walk(b, a.Key())
	return other, known && otherKnown
}

func (set SurfaceSet) Intersects(other SurfaceSet) (bool, error) {
	combined, err := mergeSurfaceSets(set, other)
	if err != nil {
		return false, err
	}
	for _, left := range set.items {
		for _, right := range other.items {
			overlap, known := combined.relation(left, right)
			if overlap {
				return true, nil
			}
			if !known {
				return false, fmt.Errorf("%w: ambiguous containment between %s and %s", ErrInvalid, left.Key(), right.Key())
			}
		}
	}
	return false, nil
}

func (set SurfaceSet) SubsetOf(other SurfaceSet) (bool, error) {
	combined, err := mergeSurfaceSets(set, other)
	if err != nil {
		return false, err
	}
	for _, item := range set.items {
		covered := false
		for _, candidate := range other.items {
			overlap, known := combined.relation(item, candidate)
			if !known {
				return false, fmt.Errorf("%w: ambiguous containment for %s", ErrInvalid, item.Key())
			}
			if overlap && (item.Key() == candidate.Key() || isAncestor(combined, item, candidate)) {
				covered = true
				break
			}
		}
		if !covered {
			return false, nil
		}
	}
	return true, nil
}

func isAncestor(set SurfaceSet, child, ancestor Surface) bool {
	for child.Parent != "" {
		if child.Parent == ancestor.Key() {
			return true
		}
		next, ok := func() (Surface, bool) {
			for _, x := range set.knownItems() {
				if x.Key() == child.Parent {
					return x, true
				}
			}
			return Surface{}, false
		}()
		if !ok {
			return false
		}
		child = next
	}
	return false
}

func (set SurfaceSet) Intersection(other SurfaceSet) (SurfaceSet, error) {
	combined, err := mergeSurfaceSets(set, other)
	if err != nil {
		return SurfaceSet{}, err
	}
	out := []Surface{}
	for _, item := range set.items {
		for _, candidate := range other.items {
			overlap, known := combined.relation(item, candidate)
			if !known {
				return SurfaceSet{}, fmt.Errorf("%w: ambiguous containment for %s", ErrInvalid, item.Key())
			}
			if overlap && (item.Key() == candidate.Key() || isAncestor(combined, item, candidate)) {
				out = append(out, item)
				break
			}
		}
	}
	return NewSurfaceSet(out...)
}

func mergeSurfaceSets(left, right SurfaceSet) (SurfaceSet, error) {
	byKey := map[string]Surface{}
	for _, item := range append(left.knownItems(), right.knownItems()...) {
		if prior, exists := byKey[item.Key()]; exists {
			if prior != item {
				return SurfaceSet{}, fmt.Errorf("%w: conflicting ancestry for %s", ErrInvalid, item.Key())
			}
			continue
		}
		byKey[item.Key()] = item
	}
	universe := make([]Surface, 0, len(byKey))
	for _, item := range byKey {
		universe = append(universe, item)
	}
	known, err := NewSurfaceSet(universe...)
	if err != nil {
		return SurfaceSet{}, err
	}
	selectedByKey := map[string]Surface{}
	for _, item := range append(left.Items(), right.Items()...) {
		selectedByKey[item.Key()] = item
	}
	selected := make([]Surface, 0, len(selectedByKey))
	for _, item := range selectedByKey {
		selected = append(selected, item)
	}
	slices.SortFunc(selected, func(a, b Surface) int { return strings.Compare(a.Key(), b.Key()) })
	return SurfaceSet{items: selected, universe: known.Items()}, nil
}
