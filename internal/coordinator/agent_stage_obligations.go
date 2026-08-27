package coordinator

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"sort"
	"strings"

	"codeflux.dev/codeflux/internal/pipeline"
)

// checkPropertyTests looks for tests that examine more than one case.
//
// A test with a single example checks one point. A table-driven test checks a
// set, and a set is the closest thing Go's standard library gives you to a
// property. The distinction matters because a suite made entirely of single
// examples passes for exactly the inputs somebody thought of, which are the
// inputs least likely to be wrong.
//
// A unit with no inputs to vary is the exception, and it is not a corner
// case: "print this line" has no input space, so there is no property over
// one to state and no table a test could be driven from. Demanding a tabular
// test there failed the gate for work that was correct and complete, and
// blocked fourteen downstream stages behind it.
//
// What counts as "inputs to vary" is narrower here than in
// atom-case-synthesis, and the difference is deliberate rather than drift.
// Case synthesis asks what is worth trying, and a function that can fail is
// worth trying against a failure, so it synthesises one for every atom that
// returns an error. This stage asks the different question of whether a
// property can be stated over a set of inputs, and a failure arriving through
// an injected dependency is not an input space: writeGreeting(w io.Writer)
// error can be handed a writer that refuses, which is a case, but there is no
// set of values over which anything is asserted to hold.
//
// Ladder rung 1 on 2026-08-03 is what the conflation costs. Its program was
// correct at eighteen seconds; this gate then asked it for a property over
// the inputs of a program that prints a constant, and the attempt spent
// thirteen consecutive patches to one test file without once running the
// suite, trying to write a table for an input space that does not exist.
// Interface (PIPE-163l).
//
// Population: every produced non-test, non-main declaration, through
// functionsTakingVariableData — deliberately not needsOwnTest, which answers
// who owes a direct unit test and excluded the private helpers this stage
// exists to notice. Upstream facts: readProducedFunctions over
// producedGoFiles, and fuzzTargetsInFiles, the same enumeration stage 12
// fuzzes. Outputs: held (a tabular test or a fuzz target exists, or the
// obligation set was examined and found empty), or broke (no test at all, or
// every test a single example); never a runtime skip, because the evidence
// bundle fails a hard gate closed on one. Evidence: tests,
// over_a_set_of_cases, single_example, functions_with_variable_data,
// property_bearing_fuzz_targets, functions_examined on the vacuous pass.
//
// Shared invariants: a function stage 8 owes an input ladder must appear in
// this stage's varying-data population, or the two contradict each other over
// one source (rung 156); and the fuzz targets counted here are the ones stage
// 12 runs. Both are pinned in pipe163a_interface_test.go and
// pipe163k_interface_test.go.
func checkPropertyTests(worktree string) stageOutcome {
	produced, err := readProducedFunctions(worktree)
	if err != nil {
		return broke("the produced source could not be parsed: "+err.Error(), nil)
	}
	varying := functionsTakingVariableData(produced)
	if len(varying) == 0 {
		// The same vacuous verdict as the empty case corpus: every produced
		// function was read and none takes variable data, so the property
		// obligation set is examined and empty. A skip here failed the
		// evidence bundle closed on rung 145 (hard gates fail closed on
		// runtime skips), exactly as atom-example-tests did.
		// PIPE-164b: empty-case-only, structurally. The obligation set was
		// examined and found empty; nothing about any property was checked.
		// functions_examined keeps its exact spelling -- the Population's
		// subject flattens to it -- so this is a typing of the key rather
		// than a rename of it.
		return heldEnvelope("every property obligation is discharged: the "+
			"produced functions were read and none takes variable data over "+
			"which a property could be stated",
			pipeline.StageEvidence{
				Population: &pipeline.StagePopulation{
					Subject:  "functions",
					Examined: len(produced),
					Derivation: pipeline.EmptyCaseOnly(
						"no produced function takes variable data, so the " +
							"property obligation set is empty and the gate " +
							"holds vacuously"),
					EstablishedBy: "functionsTakingVariableData over the " +
						"parsed produced source",
				},
			})
	}
	files, err := producedGoFiles(worktree)
	if err != nil {
		return broke("the produced tests could not be read: "+err.Error(), nil)
	}
	fileSet := token.NewFileSet()
	tests, tabular := 0, 0
	var singleExample []string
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
			tests++
			if iteratesOverCases(function) {
				tabular++
				continue
			}
			singleExample = append(singleExample, function.Name.Name)
		}
	}
	// A fuzz target is a property over a set of inputs, and a stronger one
	// than the table this stage was written to look for: f.Fuzz asserts a
	// relationship that must hold as the input varies over a generated set,
	// which is the definition propertyTestInstruction itself gives when it
	// asks for one.
	//
	// Counting only Test-prefixed declarations made the demand unsatisfiable
	// for a run that had already written the strongest available answer. The
	// AUDIT009f2 flow is that program: two functions, FuzzReviewLine asserting
	// the "review: " prefix survives every generated argument, and a sendback
	// saying no test states a property over a set of inputs. Nothing the
	// instruction asks for was missing, so no revision could change the
	// verdict, and the run spent nine attempts discovering that.
	//
	// Enumerated through fuzzTargetsInFiles rather than by name, so a helper
	// called FuzzInput() with no *testing.F cannot discharge the obligation
	// by being named suggestively.
	fuzzTargets := fuzzTargetsInFiles(worktree, files)
	fuzzTargetNames := make([]string, 0, len(fuzzTargets))
	for _, target := range fuzzTargets {
		fuzzTargetNames = append(fuzzTargetNames, target.Name)
	}
	sort.Strings(fuzzTargetNames)
	tests += len(fuzzTargets)
	tabular += len(fuzzTargets)

	sort.Strings(singleExample)
	// PIPE-164b: this population IS derived -- functionsTakingVariableData
	// scans the parsed source and reports what it found, which is the
	// campaign's "derived" marking. A derived population writes no
	// *_derivation key, so the key's absence here and its presence on the
	// vacuous path above is itself the signal.
	measured := pipeline.StageEvidence{
		Population: &pipeline.StagePopulation{
			Subject:       "functions",
			Examined:      len(produced),
			Derivation:    pipeline.DerivationDerived,
			EstablishedBy: "functionsTakingVariableData over the parsed produced source",
		},
		Extra: map[string]any{
			"tests": tests, "over_a_set_of_cases": tabular,
			"single_example":                singleExample,
			"functions_with_variable_data":  varying,
			"property_bearing_fuzz_targets": fuzzTargetNames,
		},
	}
	if tests == 0 {
		return brokeEnvelope("the run wrote no test, so nothing examines any "+
			"property of what it built", measured)
	}
	if tabular == 0 {
		// The functions are named, because the instruction built from this
		// detail asks for a property and the run has to decide what it would
		// be a property of. Told only that every test checks one example, a
		// run with seventeen functions revises a test file, gets the
		// identical sentence back, and has nothing to distinguish the attempt
		// that was closer -- which is the shape the property demand looped in
		// for nine attempts on the rung 6/7 ascent.
		return brokeEnvelope(fmt.Sprintf(
			"all %d test(s) check a single example, so the suite passes for "+
				"exactly the inputs somebody thought of; a property could be "+
				"stated over the inputs of %s",
			tests, strings.Join(varying, ", ")), measured)
	}
	return heldEnvelope(fmt.Sprintf(
		"%d of %d test(s) examine a set of cases rather than one example",
		tabular, tests), measured)
}

// typesThatAreNotAnInputDomain names parameter types a test cannot vary as
// data, so their presence does not give a run an input space to state a
// property over.
//
// Short and reviewable on purpose, in the same style as
// knownFallibleStdlibCalls: everything not named here counts as data, so a
// type this list has not thought of fails toward the gate still applying
// rather than toward excusing a run that owed a property test.
//
// io.Writer is the one that matters and the one that shows why the rule is
// about the direction rather than about interfaces. A writer is where output
// goes; varying it varies the destination, not the input. io.Reader is
// deliberately absent for exactly that reason — the bytes a reader yields are
// an input space, and a run handed one still owes a property over it.
var typesThatAreNotAnInputDomain = map[string]bool{
	"io.Writer": true, "io.WriteCloser": true, "io.StringWriter": true,
	"context.Context": true, "*testing.T": true, "*testing.B": true,
}

// functionsTakingVariableData names every produced function with at least one
// parameter a test could vary as data.
//
// Every produced function, not only the ones that owe a direct test of their
// own. needsOwnTest answers who is accountable for a focused unit test, which
// is a different question: a private helper is allowed to be proven through
// its boundary, and it still has an input space a property can range over.
// Filtering the population through it made the stage report that a program
// whose only boundary takes no arguments carried no variable data anywhere —
// rung 156's "none of 17 functions", said about source that held a []int
// parameter. Widening it manufactures no per-function obligation, because one
// tabular test anywhere in the suite discharges this gate.
func functionsTakingVariableData(functions []producedFunction) []string {
	var varying []string
	for _, function := range functions {
		if isTestScaffolding(function) || function.Name == "main" {
			continue
		}
		for _, parameter := range function.Parameters {
			base := strings.TrimPrefix(parameter, "...")
			if typesThatAreNotAnInputDomain[base] ||
				strings.HasPrefix(base, "func(") {
				continue
			}
			varying = append(varying, function.Name)
			break
		}
	}
	sort.Strings(varying)
	return varying
}

// iteratesOverCases reports whether a test loops over a collection.
func iteratesOverCases(function *ast.FuncDecl) bool {
	found := false
	ast.Inspect(function, func(node ast.Node) bool {
		switch node.(type) {
		case *ast.RangeStmt, *ast.ForStmt:
			found = true
			return false
		}
		return true
	})
	return found
}

// checkSimplification reports whether anything produced is more tangled than
// it needs to be.
//
// This is the optimiser's gate seen from the only angle that is safe: it does
// not rewrite anything, it reports what a rewrite would target, and it says so
// plainly. An optimiser that changed code before the tests were known to
// detect a mistake would be a defect generator wearing a useful name.
//
// Candidates are drawn only from the declarations this run is answerable for
// (PIPE-113): a pre-existing tangled function nobody touched is not a
// simplification this run owes, and naming it here would ask a future
// attempt to rewrite code its own task never mentioned. attribution fails
// toward inclusion when it could not be established.
//
// Functions are enumerated from attribution's own file set, not
// producedGoFiles' git-status view: a run that has committed to its own
// worktree leaves git status clean, and the old enumeration would silently
// find nothing rather than correctly narrowing to what changed (PIPE-111's
// design caution).
func checkSimplification(worktree string, attribution changeAttribution) stageOutcome {
	return checkPerformanceOptimization(worktree, attribution)
}

// checkControlTests requires the failure paths to be examined, not just the
// happy one.
//
// A suite that only walks the intended path has checked the case least likely
// to be wrong. The program's branches are counted from the source and compared
// against whether any test provokes one.
// Interface (PIPE-163l).
//
// Population: produced declarations that owe a direct test and take at least
// one decision, which is composeControlObligations' population exactly.
// Upstream facts: readProducedFunctions, testedNames. Outputs: held (every
// branching function is reached by a test), broke naming each one that is
// not, or a typed empty-population skip when the program declares no path.
// Evidence: branching_functions, examined, untested, program_branches, and
// the unit rule -- one branching function, not one path, because a function a
// test reaches may still have a path nothing provokes, and this stage says so
// rather than implying otherwise.
//
// Shared invariant: the branching_functions list has the same length as
// stage 22's raised count. Pinned in pipe163b_interface_test.go.
func checkControlTests(worktree string) stageOutcome {
	functions, err := readProducedFunctions(worktree)
	if err != nil {
		return broke("the produced source could not be parsed: "+err.Error(), nil)
	}
	referenced, err := testedNames(worktree)
	if err != nil {
		return broke("the produced tests could not be read: "+err.Error(), nil)
	}

	// The gate is about declared paths, and this counted `if` and `case` nodes
	// in test files instead (PIPE-015). One `if err != nil` anywhere in any
	// test therefore satisfied a claim about every failure path in the
	// program, and adding a branch to the code could not make the stage fail.
	//
	// A path is declared by the function that takes the decision, so that is
	// the unit: every function with a branch must be reached by a test. It is
	// weaker than "each individual path has a test" and much stronger than
	// counting nodes, and what it cannot establish is stated rather than
	// implied.
	var (
		declaring []string
		examined  []string
		untested  []string
		branches  int
	)
	for _, function := range functions {
		if !needsOwnTest(function) || function.Branches == 0 {
			continue
		}
		// main is exercised by running the built program, not by naming it in
		// a unit test, because no Go test can call it.
		//
		// Demanding one put this gate in direct conflict with the style the
		// flow itself asks for: "push every effect to the edge — input,
		// output, and failure reporting belong in main or in a thin shell
		// around the core". A run that followed that instruction exactly was
		// then failed for having done so, and it was the last blocker on
		// ladder rung 5. The paths main declares are error handling around the
		// core, and end-to-end-tests already runs the built executable against
		// every acceptance example, which is the only way those paths can be
		// reached at all.
		branches += function.Branches
		declaring = append(declaring, function.Name)
		if referenced[function.Name] {
			examined = append(examined, function.Name)
			continue
		}
		untested = append(untested, function.Name)
	}
	sort.Strings(declaring)
	sort.Strings(examined)
	sort.Strings(untested)

	// PIPE-164b vocabulary. Two renames, both writer-local (neither appears
	// in adoptedKeys; verified by
	// TestPIPE164b_NoRenamedKeyHadADurableReader):
	//
	//	examined -> reached_branching_functions
	//	untested -> unreached_branching_functions
	//
	// "examined" was a bare noun two stages wrote meaning different things,
	// and "untested" was written by four stages over three populations. The
	// pair now names its subject and reads as the complement it is: every
	// branching function is reached or unreached, and the two lists partition
	// branching_functions -- which KEEPS its spelling, because
	// evidence_consistency joins stage 22 and stage 23 on it.
	evidence := map[string]any{
		"branching_functions":           declaring,
		"reached_branching_functions":   examined,
		"unreached_branching_functions": untested,
		"program_branches":              branches,
		"unit": "one branching function, not one individual path: a function " +
			"reached by a test may still have a path no test provokes",
	}
	if len(declaring) == 0 {
		skip := pipeline.NewEmptyPopulationSkip(
			"path-declaring functions in the produced source",
			"go/ast control-flow scan of every produced function")
		skip.Extra = evidence
		return skippedEnvelope(
			"the program takes no decision, so it declares no path to test",
			skip)
	}
	if len(untested) > 0 {
		return brokeEnvelope(fmt.Sprintf(
			"%d function(s) take a decision that no test reaches: %s",
			len(untested), strings.Join(untested, ", ")),
			pipeline.StageEvidence{Extra: evidence})
	}
	return heldEnvelope(fmt.Sprintf(
		"every one of the %d branching function(s) is reached by a test, "+
			"covering %d decision point(s)", len(declaring), branches),
		pipeline.StageEvidence{Extra: evidence})
}

// checkMoleculeTests requires each composition to be named by a test.
func checkMoleculeTests(worktree string) stageOutcome {
	functions, err := readProducedFunctions(worktree)
	if err != nil {
		return broke("the produced source could not be parsed: "+err.Error(), nil)
	}
	referenced, err := testedNames(worktree)
	if err != nil {
		return broke("the produced tests could not be read: "+err.Error(), nil)
	}
	_, molecules := atomsAndMolecules(functions)
	// The same rule as the molecules stage, deliberately. These two asked the
	// same question with different thresholds — one passed if any composition
	// was tested, the other failed unless all were — so a single run could
	// report both that its compositions were tested and that they were not.
	// This stage asks whether the tests exist; the molecules stage asks whether
	// they hold. Both count a composition as covered on the same terms.
	boundaryMolecules := make([]producedFunction, 0, len(molecules))
	var untested []string
	for _, molecule := range molecules {
		if !needsOwnTest(molecule) {
			continue
		}
		boundaryMolecules = append(boundaryMolecules, molecule)
		if referenced[molecule.Name] {
			continue
		}
		untested = append(untested, molecule.Name)
	}
	if len(boundaryMolecules) == 0 {
		return skippedEnvelope(
			"the run produced no boundary composition that owes a direct test",
			pipeline.NewEmptyPopulationSkip(
				"boundary compositions among the produced functions",
				"atom/molecule classification of the parsed produced source"))
	}
	sort.Strings(untested)
	// PIPE-164b vocabulary: the fourth writer of "untested", and the same
	// population checkMolecules means by it -- a boundary composition no test
	// names. Both stages now use the one name, which is the point of the
	// split: two stages that mean one thing say one thing.
	evidence := map[string]any{
		"molecules": len(molecules), "boundary_molecules": len(boundaryMolecules),
		"undischarged_compositions": untested,
	}
	if len(untested) > 0 {
		return brokeEnvelope("no test names "+strings.Join(untested, ", ")+
			", so the composition it performs is unexamined",
			pipeline.StageEvidence{Extra: evidence})
	}
	return heldEnvelope(fmt.Sprintf("all %d composition(s) are named by a test",
		len(boundaryMolecules)), pipeline.StageEvidence{Extra: evidence})
}
