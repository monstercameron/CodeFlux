package coordinator

import (
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"sort"
	"strings"

	"codeflux.dev/codeflux/internal/pipeline"
)

// completenessGaps are the ways work can compile, pass its tests, and still not
// be finished.
//
// The thesis of this flow is that every atom is tested, documented, and simple
// enough to read. Checking that after the fact and reporting it produced runs
// that ended green-ish with four untested functions and a note about it, which
// is a worse outcome than not checking at all: it makes the gap look accounted
// for. These are the same checks, expressed as work the run still owes, so the
// refinement loop can go and do it.
type completenessGaps struct {
	UntestedAtoms     []string
	UndocumentedAtoms []string
	TangledFunctions  []string
}

// Empty reports whether the run owes nothing further.
func (gaps completenessGaps) Empty() bool {
	return len(gaps.UntestedAtoms) == 0 &&
		len(gaps.UndocumentedAtoms) == 0 &&
		len(gaps.TangledFunctions) == 0
}

// Instruction is what the next attempt is told to do about it.
//
// It names the functions rather than describing the shortfall, because an
// agent told "improve your test coverage" will add a test somewhere, and one
// told "neighbors and traversable have no test" will test those two.
func (gaps completenessGaps) Instruction(testsPassed bool) string {
	var parts []string
	if len(gaps.UntestedAtoms) > 0 {
		parts = append(parts, fmt.Sprintf(
			"These functions have no test that calls them directly: %s. Write "+
				"a test for each one, exercising it on its own rather than "+
				"through whatever calls it. Cover the cases where it refuses "+
				"or returns nothing, not only the case where it works.",
			strings.Join(gaps.UntestedAtoms, ", ")))
	}
	if len(gaps.UndocumentedAtoms) > 0 {
		parts = append(parts, fmt.Sprintf(
			"These functions have no doc comment: %s. Give each one a comment "+
				"starting with its name that says what it is for, what its "+
				"arguments mean, what it returns, and how it works — the "+
				"algorithm, not a restatement of the signature.",
			strings.Join(gaps.UndocumentedAtoms, ", ")))
	}
	if len(gaps.TangledFunctions) > 0 {
		parts = append(parts, fmt.Sprintf(
			"These functions are doing too much at once: %s. Split each into "+
				"smaller functions that each do one thing, keeping the "+
				"behaviour identical so the existing tests still pass.",
			strings.Join(gaps.TangledFunctions, ", ")))
	}
	return validationPreamble(testsPassed) + "the work is not " +
		"finished:\n\n" + strings.Join(parts, "\n\n")
}

// findCompletenessGaps reports what the run still owes.
//
// The tangle threshold is higher here than the one the optimisation stage
// reports on. That stage names anything worth a second look; this one only
// asks for a rewrite where the function is genuinely unreadable, because
// sending an agent back to restructure working code has a cost and a risk.
//
// attribution restricts every gap to declarations this run is answerable for
// (PIPE-112): a pre-existing untested or undocumented function nobody
// touched is not work this run left unfinished, and sending it back to write
// a test or a comment for a function it never opened is exactly the
// mis-scoped refinement loop this ticket exists to stop. Attribution fails
// toward inclusion when it could not be established, so a run whose base
// revision is unknown is held to the old, whole-worktree standard rather than
// a silently narrowed one.
//
// Interface (PIPE-163l).
//
// Population: attributed produced declarations, filtered by needsOwnTest,
// needsDocComment and the tangle threshold. Upstream facts:
// attributionOrProducedFiles, parseProducedFunctions, documentedNamesInFiles,
// and the NAMING PROJECTION of the one test-entry-point parse
// (testsExercisingInFiles, PIPE-163l) — every entry point `go test` dispatches
// on, not only Test-prefixed declarations. Outputs: the three owed-work lists
// and the Instruction built from them; this is a sendback rather than a
// ledger row, so it records no evidence map of its own.
//
// WHICH BAR THIS APPLIES to "tested": entryPointsDischargeATestObligation,
// the shared predicate — an ordinary test or a fuzz target discharges,
// because `go test` dispatches both and both fail on a panic; a benchmark
// never does, because -run cannot select it and it asserts nothing about the
// result. Reading the executable projection here instead reported a function
// whose only caller was a fuzz target as untested while stage 9 counted that
// same target as its strongest property evidence, and this gate never
// escalates, so it asked for the already-written test on every remaining
// attempt. The whole-source shallowness of the case matcher
// (agent_stage_cases.go) does not apply here: this gate resolves call sites
// and never searches raw source.
//
// Shared invariant: the untested population is the one
// entryPointsDischargeATestObligation defines, so this gate and stage 7
// cannot answer "does it have a test" differently. Pinned in
// pipe163l_three_parses_test.go.
//
// Files are enumerated from attribution's own changed-file set — the
// mechanism PIPE-111 replaces producedGoFiles' git-status view with — rather
// than from producedGoFiles directly, because producedGoFiles only sees
// uncommitted edits and goes blind the moment a run commits to its own
// worktree, silently reporting nothing owed instead of narrowing correctly.
func findCompletenessGaps(
	worktree string,
	settings pipeline.Settings,
	attribution changeAttribution,
) (completenessGaps, error) {
	// The threshold for asking to split a function is looser than the one the
	// optimisation stage reports on: that stage names anything worth a second
	// look, this one only asks for a rewrite where the function is genuinely
	// unreadable, because sending an agent back to restructure working code
	// has a cost and a risk.
	unreadable := settings.TangleThreshold + 4

	files, err := attributionOrProducedFiles(worktree, attribution)
	if err != nil {
		return completenessGaps{}, err
	}
	functions, err := parseProducedFunctions(worktree, files)
	if err != nil {
		return completenessGaps{}, err
	}
	scope := attributeDeclarations(functions, attribution)
	// The same rule the verification stage uses: a test that names the
	// function, not any identifier of that name anywhere in a test file.
	//
	// The looser rule counted a function's own declaration in a _test.go file
	// as evidence that it was tested, so this gate reported nothing while the
	// verification stage reported the function unproven. The run was told its
	// work was finished and the record said otherwise, which is the one thing
	// the ledger exists to prevent.
	//
	// Naming evidence is searched across every Go file currently in the
	// worktree, not only the attributed or changed set: a test that proves a
	// declaration is a file this run had no reason to touch — an existing
	// test file whose coverage already reaches the new code, for instance —
	// and restricting the search to changed files would misreport a real,
	// pre-existing test as absent, sending a run back to duplicate one that
	// already exists.
	evidenceFiles, err := repositoryGoFiles(worktree)
	if err != nil {
		return completenessGaps{}, err
	}
	// The NAMING projection of the one test-entry-point parse (PIPE-163l),
	// not the executable one: the question here is whether anything checked
	// the declaration, and a fuzz target checks it. The executable projection
	// sees only Test-prefixed declarations, so a function whose only caller
	// was a fuzz target was reported untested here while stage 9 counted that
	// same target as its strongest property evidence — and Instruction then
	// told the run to write a test that already existed. This gate never
	// escalates, so it said it again on every remaining attempt.
	//
	// entryPointsDischargeATestObligation is what decides, so this gate and
	// every other gate asking "does it have a test" cannot answer differently:
	// a benchmark is enumerated by the same walk and never discharges,
	// because it asserts nothing.
	naming, err := testsExercisingInFiles(worktree, evidenceFiles)
	if err != nil {
		return completenessGaps{}, err
	}
	documented, err := documentedNamesInFiles(worktree, files)
	if err != nil {
		return completenessGaps{}, err
	}

	var gaps completenessGaps
	for _, function := range functions {
		if !scope.Contains(function.Name) {
			continue
		}
		// Named with the file they are in.
		//
		// A bare function name is ambiguous exactly where it matters most. A
		// generated workspace holds a stub main.go beside the real
		// cmd/generated/main.go, so "main has no doc comment" describes two
		// declarations and the run has to guess which. Ladder rung 5 on
		// 2026-08-03 guessed the stub twice, patched a file no plan step
		// names, and lost both attempts to "tool path is outside plan step
		// scope" — for work it had understood correctly and aimed at the wrong
		// target.
		where := qualifiedFunctionName(function)
		if settings.RequireTests && needsOwnTest(function) &&
			!entryPointsDischargeATestObligation(naming[function.Name]) {
			gaps.UntestedAtoms = append(gaps.UntestedAtoms, where)
		}
		if settings.RequireDocComments && needsDocComment(function) &&
			!documented[function.Name] {
			gaps.UndocumentedAtoms = append(gaps.UndocumentedAtoms, where)
		}
		if !isTestScaffolding(function) && functionIsUnreadable(function, unreadable) {
			gaps.TangledFunctions = append(gaps.TangledFunctions, where)
		}
	}
	sort.Strings(gaps.UntestedAtoms)
	sort.Strings(gaps.UndocumentedAtoms)
	sort.Strings(gaps.TangledFunctions)
	return gaps, nil
}

// functionIsUnreadable separates path count from structural tangle. A flat
// dispatcher may have many cases while doing exactly one readable thing;
// branch count still belongs in control coverage, but it is not by itself a
// reason to rewrite working code. Deeply nested control plus a high decision
// count and a declaration large enough to sustain that complexity is the
// bounded structural signal this gate can actually establish. Requiring all
// three keeps a cohesive loop/switch interpreter from being expanded into a
// family of helpers solely to make a counter smaller.
func functionIsUnreadable(function producedFunction, threshold int) bool {
	lines := function.EndLine - function.StartLine + 1
	if function.ExecutableLines > 0 {
		lines = function.ExecutableLines
	}
	cohesiveDispatch := function.DispatchCases >= 4 &&
		function.Branches <= function.DispatchCases*3
	return function.Branches >= threshold && function.ControlDepth >= 3 &&
		lines >= threshold*6 && !function.Pure && len(function.Effects) >= 2 &&
		!cohesiveDispatch
}

// documentedNamesInFiles reports which of the given files' produced
// functions carry a doc comment.
//
// A doc comment is one attached to the declaration, which is where Go tooling
// looks and where a reader finds it. A comment floating elsewhere in the file
// documents nothing in particular.
//
// It takes an explicit file list rather than discovering one from
// producedGoFiles' git-status view itself (PIPE-112), so an
// attribution-aware caller and a cache sharing one already-resolved list
// (PIPE-057) both get the same behaviour a bare producedGoFiles-backed
// wrapper would have given, without shelling out to `git status` again to
// rediscover a list the caller already has.
func documentedNamesInFiles(
	worktree string, files []string,
) (map[string]bool, error) {
	documented := map[string]bool{}
	fileSet := token.NewFileSet()
	for _, file := range files {
		if strings.HasSuffix(file, "_test.go") {
			continue
		}
		tree, parseErr := parser.ParseFile(
			fileSet, filepath.Join(worktree, file), nil, parser.ParseComments)
		if parseErr != nil {
			continue
		}
		for _, declaration := range tree.Decls {
			function, isFunction := declaration.(*ast.FuncDecl)
			if !isFunction || function.Name == nil {
				continue
			}
			if function.Doc == nil || len(function.Doc.List) == 0 {
				continue
			}
			// A comment that says nothing is not documentation. The bar is
			// low — more than a restatement of the name — because the aim is
			// to catch the empty gesture, not to grade prose.
			text := strings.TrimSpace(function.Doc.Text())
			if len(text) > len(function.Name.Name)+8 {
				documented[function.Name.Name] = true
			}
		}
	}
	return documented, nil
}

// undocumentedProducedFunctions is the one computation of which produced
// functions still owe a doc comment, shared by the atom-documentation stage
// and by the essential-mode ask — so the ask and the gate cannot disagree
// about which declarations are in scope. It applies exactly the stage's own
// rule: every produced non-scaffolding function, main included.
func undocumentedProducedFunctions(
	cache *producedFunctionCache,
) (missing []producedFunction, total int, err error) {
	functions, err := cache.readProducedFunctions()
	if err != nil {
		return nil, 0, errors.New(
			"the produced source could not be parsed: " + err.Error())
	}
	documented, err := cache.documentedNamesCached()
	if err != nil {
		return nil, 0, errors.New(
			"the produced source could not be read: " + err.Error())
	}
	for _, function := range functions {
		if isTestScaffolding(function) {
			continue
		}
		total++
		if !documented[function.Name] {
			missing = append(missing, function)
		}
	}
	return missing, total, nil
}

// checkAtomDocumentation requires every produced function to be documented in
// the code itself.
//
// The documentation stage used to record what a function was, derived from its
// structure, into the run's evidence. That is a true description in a place
// nobody reading the code will ever look. This checks the comment is on the
// declaration, where the next person to open the file will find it.
// Interface (PIPE-163l).
//
// Population: produced declarations that owe a doc comment, through the
// shared needsDocComment predicate -- which includes main, because a command
// entry point is where a maintainer starts reading.
//
// WHICH BAR THIS APPLIES: a doc comment on the declaration itself, in plain
// prose. It is NOT the schema-v1 structured atom documentation the registry
// admits: atomsWithoutRegistrableDocumentation asks that strictly harder
// question, and stage 5 counts only the structured form as a declared
// contract. A run can hold this stage with every function documented and
// still be unregistrable, which is correct on both sides and was reported
// misleadingly until 151cn. Outputs: held naming the bar applied, broke
// listing the undocumented declarations, or a typed empty-population skip.
// Evidence: functions, the whole population it examined, and undocumented,
// the sorted names carrying no doc comment -- both recorded on every verdict,
// including the skip.
//
// Shared invariant: the two documentation bars stay distinct and each stage
// names the one it applied. Pinned in pipe163e_interface_test.go.
func checkAtomDocumentation(worktree string, cache *producedFunctionCache) stageOutcome {
	undocumented, total, err := undocumentedProducedFunctions(cache)
	if err != nil {
		return broke(err.Error(), nil)
	}
	missing := make([]string, 0, len(undocumented))
	for _, function := range undocumented {
		missing = append(missing, function.Name)
	}
	sort.Strings(missing)
	evidence := map[string]any{
		"functions": total, "undocumented": missing,
	}
	if total == 0 {
		// Typed, though this stage is advisory (advisoryStages,
		// agent_stage_delivery.go) so a bare skip here would not have failed
		// the evidence bundle the way stage 5's and stage 10's do. The reason
		// to record it anyway is the one mechanicallyEmptyPopulationSkip
		// exists for: a reader can re-run the same scan and get the same
		// empty set, and one shape across every stage beats a shape that
		// depends on remembering which gates are advisory.
		skip := pipeline.NewEmptyPopulationSkip(
			"produced declarations that owe a doc comment",
			"go/ast parse of every file this run wrote, filtered by the "+
				"shared doc-comment predicate")
		skip.Extra = evidence
		return skippedEnvelope("the run produced no function to document", skip)
	}
	if len(missing) > 0 {
		return brokeEnvelope(fmt.Sprintf(
			"%d of %d function(s) carry no doc comment: %s",
			len(missing), total, strings.Join(missing, ", ")),
			pipeline.StageEvidence{Extra: evidence})
	}
	return heldEnvelope(fmt.Sprintf(
		"all %d function(s) carry a doc comment on the declaration itself",
		total), pipeline.StageEvidence{Extra: evidence})
}

// qualifiedFunctionName names a function with the file it lives in, so an
// instruction about it cannot be aimed at a different declaration of the same
// name.
//
// The file is omitted when it is not known rather than guessed at: a name with
// no file is ambiguous, and a name with the wrong file is worse.
func qualifiedFunctionName(function producedFunction) string {
	if function.File == "" {
		return function.Name
	}
	return filepath.ToSlash(function.File) + ":" + function.Name
}
