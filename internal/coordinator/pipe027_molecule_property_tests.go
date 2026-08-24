package coordinator

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"sort"
	"strings"
)

// checkMoleculePropertyTests requires at least one property per composition
// obligation, stated over the composition itself rather than over the atoms
// it composes (PIPE-027, docs/plan.md §33 row 30).
//
// THE COMPOSITION OBLIGATIONS THIS STAGE EXAMINES are the same population
// composeCompositionObligations (agent_proof_obligations.go) raises and
// checkMoleculeTests (agent_stage_obligations.go) already requires a direct
// test for: every molecule that needsOwnTest. Reusing that population,
// rather than deriving a rival notion of "which molecules owe an
// obligation", is deliberate — checkMoleculeTests and this stage would
// otherwise disagree about which compositions exist to have a property, and
// a run could satisfy one and fail the other for a reason nothing names.
//
// WHAT MAKES A PROPERTY "OVER THE COMPOSITION RATHER THAN OVER ITS PARTS".
// A property that only exercises one callee is an atom property wearing a
// molecule's obligation, and two mechanical readings were available for
// telling the two apart:
//
//   - (a) the test references two or more of the units the molecule
//     composes, or
//   - (b) the test exercises the molecule's own entry point, rather than
//     only a part reachable from it.
//
// This stage enforces (b). (a) is satisfiable by a table that asserts a fact
// about atomA and, in the next case, a separate fact about atomB — two atom
// properties glued into one Test function, calling the molecule itself
// nowhere. That is exactly the mistake this ticket exists to catch, so (a)
// cannot be the discriminator. Calling the molecule's own name is the one
// mechanical fact that is actually about what composition adds: it is the
// join being exercised, not the parts sitting beside each other. A test
// this stage credits may also call the molecule's parts — that is normal
// composition test hygiene — but it must call the molecule too, or nothing
// here ever ran the thing composition obligation is about.
//
// TABULAR, THE SAME WAY checkPropertyTests (agent_stage_obligations.go)
// MEANS IT FOR ATOMS. A property is a claim about a set of inputs; a single
// call proves one point on it. A test that calls the molecule exactly once
// with fixed arguments is an example test wearing this stage's name, so the
// same iteratesOverCases discriminator checkPropertyTests already uses is
// applied here, per test function, so a molecule-level property can be
// matched against the specific test that calls it rather than against
// whether the suite contains a table somewhere.
func checkMoleculePropertyTests(worktree string) stageOutcome {
	functions, err := readProducedFunctions(worktree)
	if err != nil {
		return broke("the produced source could not be parsed: "+err.Error(), nil)
	}
	_, molecules := atomsAndMolecules(functions)
	boundary := make([]producedFunction, 0, len(molecules))
	for _, molecule := range molecules {
		if needsOwnTest(molecule) {
			boundary = append(boundary, molecule)
		}
	}
	if len(boundary) == 0 {
		return skippedWith(
			"the run produced no composition obligation, so there is no "+
				"molecule property to state",
			map[string]any{
				"molecules":      len(molecules),
				"skip_authority": "mechanically-established-empty-population",
				"population":     "boundary compositions owing a molecule property",
				"established_by": "atom/molecule classification of the parsed produced source",
			})
	}

	tabular, err := tabularTestNames(worktree)
	if err != nil {
		return broke("the produced tests could not be read: "+err.Error(), nil)
	}
	callers, err := testsNaming(worktree)
	if err != nil {
		return broke("the produced tests could not be read: "+err.Error(), nil)
	}

	// The gate's own words are "a property stated over the composition".
	// The tabular shape is ONE honest proxy for that; a sequential test
	// exercising the molecule across several distinct call sites is
	// another, and refusing it is a form demand the gate never made —
	// rung 3 (2026-08-24) looped writing and reverting a table while
	// TestRun already exercised run five distinct ways with exact
	// assertions. Either shape qualifies; a single-call test still does
	// not, because one point is not a property over anything.
	callCounts, err := moleculeCallSiteCounts(worktree)
	if err != nil {
		return broke("the produced tests could not be read: "+err.Error(), nil)
	}
	const minimumDistinctExercises = 3
	var satisfied, open []string
	qualifying := map[string]string{}
	for _, molecule := range boundary {
		var propertyTest string
		for _, test := range callers[molecule.Name] {
			if tabular[test] || callCounts[test][molecule.Name] >= minimumDistinctExercises {
				propertyTest = test
				break
			}
		}
		if propertyTest == "" {
			open = append(open, molecule.Name)
			continue
		}
		satisfied = append(satisfied, molecule.Name)
		qualifying[molecule.Name] = propertyTest
	}
	sort.Strings(satisfied)
	sort.Strings(open)

	evidence := map[string]any{
		"composition_obligations": len(boundary),
		"satisfied":               satisfied,
		"open":                    open,
		"qualifying_test":         qualifying,
		"discriminator": "a table-driven test that calls the molecule's own " +
			"name directly; a table over one composed part alone does not " +
			"satisfy the obligation",
	}
	if len(open) > 0 {
		return broke(fmt.Sprintf(
			"%d composition obligation(s) have no property stated over the "+
				"composition itself, only over its parts or nothing at all: %s",
			len(open), strings.Join(open, ", ")), evidence)
	}
	return held(fmt.Sprintf(
		"%d of %d composition obligation(s) carry at least one property "+
			"stated over the composition", len(satisfied), len(boundary)),
		evidence)
}

// tabularTestNames reports, for every Test function among the produced
// tests, whether it iterates over a set of cases rather than checking one
// example — iteratesOverCases (agent_stage_obligations.go) applied per test
// function by name, rather than aggregated across the whole suite the way
// checkPropertyTests reads it.
func tabularTestNames(worktree string) (map[string]bool, error) {
	files, err := producedGoFiles(worktree)
	if err != nil {
		return nil, err
	}
	tabular := map[string]bool{}
	fileSet := token.NewFileSet()
	for _, file := range files {
		if !strings.HasSuffix(file, "_test.go") {
			continue
		}
		tree, parseErr := parser.ParseFile(
			fileSet, filepath.Join(worktree, file), nil, parser.SkipObjectResolution)
		if parseErr != nil {
			continue
		}
		for _, declaration := range tree.Decls {
			function, isFunction := declaration.(*ast.FuncDecl)
			if !isFunction || function.Name == nil ||
				!strings.HasPrefix(function.Name.Name, "Test") {
				continue
			}
			if iteratesOverCases(function) {
				tabular[function.Name.Name] = true
			}
		}
	}
	return tabular, nil
}

// moleculeCallSiteCounts counts, per produced test function, how many call
// sites each named function has inside it — the evidence that a sequential
// test exercises a composition across several cases rather than once.
func moleculeCallSiteCounts(worktree string) (map[string]map[string]int, error) {
	files, err := producedGoFiles(worktree)
	if err != nil {
		return nil, err
	}
	counts := map[string]map[string]int{}
	fileSet := token.NewFileSet()
	for _, file := range files {
		if !strings.HasSuffix(file, "_test.go") {
			continue
		}
		tree, parseErr := parser.ParseFile(
			fileSet, filepath.Join(worktree, file), nil, parser.SkipObjectResolution)
		if parseErr != nil {
			continue
		}
		for _, declaration := range tree.Decls {
			function, isFunction := declaration.(*ast.FuncDecl)
			if !isFunction || function.Body == nil || function.Name == nil ||
				!strings.HasPrefix(function.Name.Name, "Test") {
				continue
			}
			perCallee := map[string]int{}
			ast.Inspect(function.Body, func(node ast.Node) bool {
				call, isCall := node.(*ast.CallExpr)
				if !isCall {
					return true
				}
				if callee, isIdent := call.Fun.(*ast.Ident); isIdent {
					perCallee[callee.Name]++
				}
				return true
			})
			counts[function.Name.Name] = perCallee
		}
	}
	return counts, nil
}
