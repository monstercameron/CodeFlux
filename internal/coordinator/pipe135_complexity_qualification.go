// Package coordinator: PIPE-135 states the structural complexity label's
// limits where it is recorded, rather than leaving a wrong label
// unqualified.
//
// checkComplexityWithRunner's structural label (complexityOf,
// agent_stage_structure.go) is read purely from loop nesting plus a small,
// curated set of recognized standard-library calls. Two shapes read exactly
// like a genuinely constant function to that reading and are not: a
// function that recurses, and a function that calls something whose name
// reads as a sort but is not one of the standard library's recognized
// comparison sorts (comparisonSortCall only knows the "sort" and "slices"
// packages; a third-party or hand-rolled sort called through a selector is
// invisible to it). Both were silently labelled O(1) before this file
// existed.
//
// The fix is not to change the label itself -- deriving a true bound in
// general is not possible, which is exactly why complexityOf's own doc
// comment already calls it "a label rather than a proof" -- it is to record,
// beside the label, the specific named way it can be wrong. A label that is
// wrong in a NAMED way is usable; an unqualified one is not.
package coordinator

import (
	"go/ast"
	"sort"
	"strings"
)

// complexityQualificationFor is applied to every return path of complexityOf
// via a single deferred call, so no branch can produce a label without
// having this run against it. existing carries forward whatever the branch
// itself already flagged (today, always empty; kept as a parameter so a
// future branch-specific qualification composes with these two rather than
// being silently overwritten).
func complexityQualificationFor(
	function *ast.FuncDecl, imports map[string]string, existing string,
) string {
	var notes []string
	if existing != "" {
		notes = append(notes, existing)
	}
	if functionCallsItself(function) {
		notes = append(notes, "recurses; recursion depth is not reflected "+
			"in this structural label")
	}
	if calls := opaqueSortLikeCalls(function, imports); len(calls) > 0 {
		notes = append(notes, "calls "+strings.Join(calls, ", ")+
			", named like a sort but not a recognized standard-library "+
			"comparison sort; its growth is not reflected in this "+
			"structural label")
	}
	return strings.Join(notes, "; ")
}

// functionCallsItself reports direct recursion: the function's body calls
// its own name as a bare identifier.
//
// Indirect or mutual recursion (A calls B calls A) and recursion reached
// through a method selector (t.Method() calling itself) are not detected --
// that needs whole-package call-graph resolution this syntax-only pass does
// not have. That limit is named here rather than silently claimed to be
// covered: this function under-detects recursion, never over-detects it, so
// a false "not recursive" is possible and a false "recursive" is not.
func functionCallsItself(function *ast.FuncDecl) bool {
	if function == nil || function.Body == nil || function.Name == nil {
		return false
	}
	name := function.Name.Name
	recursive := false
	ast.Inspect(function.Body, func(node ast.Node) bool {
		if recursive {
			return false
		}
		call, ok := node.(*ast.CallExpr)
		if !ok {
			return true
		}
		identifier, ok := call.Fun.(*ast.Ident)
		if ok && identifier.Name == name {
			recursive = true
			return false
		}
		return true
	})
	return recursive
}

// opaqueSortLikeCalls finds calls whose selector name suggests a sort --
// case-insensitively contains "sort" -- that comparisonSortCall
// (agent_stage_structure.go) does not already recognize. A call like
// sort.Slice or slices.SortFunc is already accounted for in the label
// itself; a call like quicksort.Run or thirdparty.SortDescending is
// invisible to complexityOf's structural pass entirely, and the label it
// produces silently omits whatever that call actually does.
//
// Deliberately scoped to selector calls into an imported package, not bare
// same-package identifiers: a same-package call to another produced
// function is already accounted for by the composition propagation in
// scalableAtoms (agent_stage_structure.go), which folds a called function's
// own (possibly also qualified) label into its caller's. Widening this to
// bare identifiers would double-count that case.
func opaqueSortLikeCalls(function *ast.FuncDecl, imports map[string]string) []string {
	if function == nil || function.Body == nil {
		return nil
	}
	seen := map[string]bool{}
	ast.Inspect(function.Body, func(node ast.Node) bool {
		call, ok := node.(*ast.CallExpr)
		if !ok {
			return true
		}
		selector, ok := call.Fun.(*ast.SelectorExpr)
		if !ok {
			return true
		}
		base, ok := selector.X.(*ast.Ident)
		if !ok {
			return true
		}
		path := imports[base.Name]
		if _, recognized := comparisonSortCall(path, selector.Sel.Name); recognized {
			return true
		}
		if !strings.Contains(strings.ToLower(selector.Sel.Name), "sort") {
			return true
		}
		name := selector.Sel.Name
		if path != "" {
			name = path + "." + selector.Sel.Name
		}
		seen[name] = true
		return true
	})
	if len(seen) == 0 {
		return nil
	}
	names := make([]string, 0, len(seen))
	for name := range seen {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}
