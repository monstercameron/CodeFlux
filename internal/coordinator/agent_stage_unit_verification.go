package coordinator

import (
	"context"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"codeflux.dev/codeflux/internal/pipeline"
	"codeflux.dev/codeflux/internal/providers"
)

// testEntryPointKind is which of the three declarations `go test` dispatches
// on a produced function was reached from (PIPE-163l).
//
// The distinction is not cosmetic: it decides what a caller may conclude.
// `go test -run` dispatches a test and a fuzz target — a fuzz target selected
// by name replays its seed corpus as an ordinary subtest and reports `ok`
// with no `[no tests to run]` marker — and does not dispatch a benchmark,
// which needs -bench and which asserts nothing even then. So a fuzz target is
// a check that ran and a benchmark is a measurement that did not check
// anything, and no consumer may treat the two alike.
type testEntryPointKind string

const (
	testEntryPointTest      testEntryPointKind = "test"
	testEntryPointFuzz      testEntryPointKind = "fuzz"
	testEntryPointBenchmark testEntryPointKind = "benchmark"
)

// testEntryPoint is one declaration `go test` dispatches on, with the kind
// that decides what its reaching a produced function establishes.
type testEntryPoint struct {
	Name string
	Kind testEntryPointKind
}

// classifyTestEntryPoint reports which kind of entry point a declaration is,
// structurally.
//
// By the parameter `go test` dispatches on — exactly one *testing.T, *testing.F
// or *testing.B — with the name prefix only choosing between the three, and
// Go's own naming rule applied to it: the rune after the prefix may not be
// lower case, so Testing and Fuzzy are ordinary helpers rather than entry
// points. This is fuzzTargetsInFiles' precedent (agent_stage_checks.go), which
// has always required the *testing.F rather than trusting the "Fuzz" prefix,
// applied to all three kinds at once.
//
// TestMain is excluded by the same rule and deliberately: its parameter is
// *testing.M, the framework calls it rather than -run selecting it, and its
// body is setup rather than a check of anything. A prefix-keyed parse counted
// it, so a function reached only from TestMain read as named by a test that
// `go test -run '^(TestMain)$'` cannot select.
func classifyTestEntryPoint(function *ast.FuncDecl) (testEntryPointKind, bool) {
	if function == nil || function.Recv != nil || function.Name == nil ||
		function.Type == nil || function.Type.Params == nil ||
		len(function.Type.Params.List) != 1 {
		return "", false
	}
	star, isPointer := function.Type.Params.List[0].Type.(*ast.StarExpr)
	if !isPointer {
		return "", false
	}
	selector, isSelector := star.X.(*ast.SelectorExpr)
	if !isSelector || selector.Sel == nil {
		return "", false
	}
	packageName, isIdent := selector.X.(*ast.Ident)
	if !isIdent || packageName.Name != "testing" {
		return "", false
	}
	var kind testEntryPointKind
	var prefix string
	switch selector.Sel.Name {
	case "T":
		kind, prefix = testEntryPointTest, "Test"
	case "F":
		kind, prefix = testEntryPointFuzz, "Fuzz"
	case "B":
		kind, prefix = testEntryPointBenchmark, "Benchmark"
	default:
		return "", false
	}
	if !goTestDispatchesName(function.Name.Name, prefix) {
		return "", false
	}
	return kind, true
}

// goTestDispatchesName is Go's own rule for whether a name in a test file is
// an entry point of the given prefix: the prefix, then either nothing or a
// rune that is not lower case.
func goTestDispatchesName(name, prefix string) bool {
	if !strings.HasPrefix(name, prefix) {
		return false
	}
	if len(name) == len(prefix) {
		return true
	}
	first, _ := utf8.DecodeRuneInString(name[len(prefix):])
	return !unicode.IsLower(first)
}

// testEntryPointsNamingInFiles is the single structural walk behind every
// "which tests exercise which function" answer this package gives (PIPE-163l,
// the K5 cross-cut).
//
// The question used to have three answers that could disagree about whether a
// call happened at all. testsNamingInFiles walked only Test-prefixed
// declarations, so a function whose only caller was a fuzz target read as
// exercised by nothing, while testedNamesInFiles (agent_stage_structure.go)
// walks the whole test file and saw the same call, and while stage 9 counted
// that same target as its strongest property evidence. The completeness gate
// then asked a run to write a test that already existed, and completeness
// never escalates, so it asked again on every remaining attempt — ladder rung
// 18's shape, from a different cause.
//
// One walk, classified by kind, with two named projections over it:
//
//	testsNamingInFiles              the executable projection, kind != benchmark
//	testsExercisingInFiles          the naming projection, every kind
//
// Callers pick the projection that matches what they are entitled to
// conclude; entryPointsDischargeATestObligation is the shared predicate for
// "did anything actually check this".
//
// Only call sites count, which is PIPE-008's repair applied at this second
// site: a plain call by its identifier, a method or package-qualified call by
// its selector, and a generic call through the instantiation that wraps its
// name. A function invoked indirectly — passed as a value to something that
// calls it later — is deliberately not counted, which makes every projection
// stricter than the truth rather than looser.
func testEntryPointsNamingInFiles(
	worktree string, files []string,
) (map[string][]testEntryPoint, error) {
	naming := map[string][]testEntryPoint{}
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
			if !isFunction {
				continue
			}
			kind, isEntryPoint := classifyTestEntryPoint(function)
			if !isEntryPoint {
				continue
			}
			entryPoint := testEntryPoint{Name: function.Name.Name, Kind: kind}
			seen := map[string]bool{}
			ast.Inspect(function, func(node ast.Node) bool {
				call, isCall := node.(*ast.CallExpr)
				if !isCall {
					return true
				}
				// A generic call is instantiated before it is called, and the
				// instantiation is what wraps the name.
				//
				// Err[int](e) parses as an IndexExpr whose X is the identifier,
				// and Map[A, B](f) as an IndexListExpr, so a switch that knows
				// only Ident and SelectorExpr sees no callee at all. It matters
				// most for exactly the functions that cannot be called any
				// other way: Err[T any](error) Result[T] has no argument to
				// infer T from, so every call site must instantiate it
				// explicitly, so every call to it was invisible. completeness
				// then demanded a direct test for a function that had one,
				// every attempt — and completeness is a gate that never
				// escalates, so ladder rung 18 on 2026-08-04 asked for a test
				// of fp/result.go:Err three times running with the test already
				// written.
				callee := calledFunctionName(call)
				if callee == "" || seen[callee] {
					return true
				}
				seen[callee] = true
				naming[callee] = append(naming[callee], entryPoint)
				return true
			})
		}
	}
	for name := range naming {
		sort.Slice(naming[name], func(first, second int) bool {
			return naming[name][first].Name < naming[name][second].Name
		})
	}
	return naming, nil
}

// entryPointsDischargeATestObligation reports whether anything among these
// entry points actually checked the function they reach.
//
// The shared predicate behind every gate that asks "does this have a test",
// so the answer cannot differ between the stages that ask it (PIPE-163l).
//
// A test and a fuzz target both do: `go test` dispatches each of them, each
// runs the function under a *testing.T that fails on a panic or an explicit
// failure, and a fuzz target's seed corpus is stage 9's strongest property
// evidence. A benchmark does not: -run cannot select it, and it asserts
// nothing about the result even when -bench does. Counting a benchmark would
// loosen a gate on non-asserting evidence, which is the unsafe direction for
// a gate whose whole claim is that something was checked; enumerating it in
// the same walk anyway is what keeps this one parse rather than a fourth.
func entryPointsDischargeATestObligation(points []testEntryPoint) bool {
	for _, point := range points {
		if point.Kind == testEntryPointTest || point.Kind == testEntryPointFuzz {
			return true
		}
	}
	return false
}

// dischargingEntryPointNames names the entry points that count as evidence
// something checked the function, for a caller that needs the names rather
// than the verdict.
func dischargingEntryPointNames(points []testEntryPoint) []string {
	var names []string
	for _, point := range points {
		if point.Kind == testEntryPointTest || point.Kind == testEntryPointFuzz {
			names = append(names, point.Name)
		}
	}
	return names
}

// testsNaming maps each produced function to the tests that exercise it.
//
// Knowing that a function is tested somewhere is not enough to verify it: the
// question a unit's verification answers is whether *its own* tests pass, and
// that needs the tests attributed to the unit rather than a single verdict
// over the whole suite.
//
// It enumerates files through producedGoFiles' git-status view. An
// attribution-aware caller that already has the correct, base-revision file
// list should call testsNamingInFiles directly instead (PIPE-112).
func testsNaming(worktree string) (map[string][]string, error) {
	files, err := producedGoFiles(worktree)
	if err != nil {
		return nil, err
	}
	return testsNamingInFiles(worktree, files)
}

// testsNamingInFiles is the EXECUTABLE projection of
// testEntryPointsNamingInFiles: the entry points whose bare name a caller may
// hand to something that will dispatch it (PIPE-163l).
//
// Narrower than the naming projection on purpose, and the narrowing is forced
// by two measured facts rather than chosen:
//
//   - `go test -run '^(BenchmarkX)$'` prints `ok ... [no tests to run]`, which
//     namedTestsCouldNotRun refuses, so a benchmark name handed to
//     runNamedTests costs a process and can only ever produce a refusal;
//   - testDeclarationPackages (pipe060_shared_instrumented_run.go), which
//     resolves a named test to its package inside the shared instrumented run,
//     enumerates Test-prefixed declarations only, so a fuzz-target name handed
//     to verifyEachUnitFromRun resolves to no package and the unit is reported
//     failing with "its package could not be resolved".
//
// The second is why this projection excludes fuzz targets even though `-run`
// dispatches them perfectly well: widening here without widening
// testDeclarationPackages at the same time would make the two implementations
// of stage 11 — the per-unit `go test -run` path and the shared-run path —
// return different verdicts for one worktree. That is a seam defect rather
// than a repair, and the widening belongs in one change that moves both.
//
// A caller asking whether anything checked a function wants
// testsExercisingInFiles and entryPointsDischargeATestObligation instead.
func testsNamingInFiles(
	worktree string, files []string,
) (map[string][]string, error) {
	entryPoints, err := testEntryPointsNamingInFiles(worktree, files)
	if err != nil {
		return nil, err
	}
	naming := make(map[string][]string, len(entryPoints))
	for callee, points := range entryPoints {
		var names []string
		for _, point := range points {
			// EVERY ENTRY POINT `go test -run` CAN DISPATCH, which is a test
			// or a fuzz target and never a benchmark (PIPE-163l). Stage 11
			// has two implementations -- this projection and pipe060's
			// shared instrumented run -- and they must return one verdict,
			// so the two moved together in the closeout round: this stopped
			// projecting kind == test, and testDeclarationPackages stopped
			// filtering on the literal Test prefix.
			//
			// A fuzz target belongs here for the reason
			// entryPointsDischargeATestObligation already gives: -run selects
			// it, its seed corpus runs under a *testing.T that fails on a
			// panic or an explicit failure, and it is stage 9's strongest
			// property evidence. A benchmark does not: -run cannot select it,
			// and it asserts nothing about the result even when -bench does.
			if point.Kind != testEntryPointBenchmark {
				names = append(names, point.Name)
			}
		}
		if len(names) == 0 {
			continue
		}
		sort.Strings(names)
		naming[callee] = names
	}
	return naming, nil
}

// testsExercisingInFiles is the NAMING projection of
// testEntryPointsNamingInFiles: every entry point `go test` dispatches on,
// whatever its kind, for a caller deciding whether a function was checked
// rather than which name to dispatch (PIPE-163l).
func testsExercisingInFiles(
	worktree string, files []string,
) (map[string][]testEntryPoint, error) {
	return testEntryPointsNamingInFiles(worktree, files)
}

// testsExercisingProducedFunctions is testsExercisingInFiles over
// producedGoFiles' git-status view, for the callers that do not already hold
// a file list.
func testsExercisingProducedFunctions(
	worktree string,
) (map[string][]testEntryPoint, error) {
	files, err := producedGoFiles(worktree)
	if err != nil {
		return nil, err
	}
	return testsExercisingInFiles(worktree, files)
}

// unitVerdict is what one atom or molecule's own tests said about it.
type unitVerdict struct {
	Name   string
	Tests  []string
	Passed bool
	Detail string
}

// verifyEachUnit runs every unit's own tests and reports on each one.
//
// This replaces a single verdict over the whole suite. That verdict answered
// "did anything break", which blocks every downstream stage on one failure
// anywhere and never says which unit is at fault. A run that verifies each
// atom separately can say that nine of ten are proven and name the tenth,
// which is both more useful and more honest: the nine really were verified.
func verifyEachUnit(
	ctx context.Context,
	worktree string,
	units []producedFunction,
) []unitVerdict {
	// PIPE-126: files is fetched here, rather than through testsNaming, so
	// the same file list that discovered each unit's named tests also
	// resolves the package scope those tests actually run in below.
	// testsNamingInFiles only ever finds a test name by parsing one of
	// these files, so every discovered test provably lives in one of their
	// packages (see stage_test_selection.go's file doc comment) --
	// narrowing runNamedTests to exactly those packages cannot drop a test
	// this stage's own evidence depends on.
	files, err := producedGoFiles(worktree)
	if err != nil {
		return nil
	}
	naming, err := testsNamingInFiles(worktree, files)
	if err != nil {
		return nil
	}
	packages, _ := narrowTestSelection(worktree, files)

	var verdicts []unitVerdict
	var jobs []unitVerificationJob
	for _, unit := range units {
		// Only what the flow holds to account. A stub declared in a test file
		// is the checking apparatus, not the program, and demanding a test for
		// it made this stage accuse work no gate could ask about — which is
		// exactly the shape of failure the ledger exists to make impossible.
		tests := naming[unit.Name]
		// Private helpers do not owe a direct unit test, but when one exists it
		// is real per-atom evidence and must not be discarded. Discarding it
		// made StageAtoms report atoms while StageAtomVerification claimed the
		// same run produced none, starving registration even for a directly
		// tested reusable leaf.
		if !needsVerification(unit) && len(tests) == 0 {
			continue
		}
		if len(tests) == 0 {
			verdicts = append(verdicts, unitVerdict{
				Name: unit.Name,
				Detail: "no test names it, so nothing has checked it does what " +
					"it was meant to",
			})
			continue
		}
		jobs = append(jobs, unitVerificationJob{Name: unit.Name, Tests: tests})
	}
	// PIPE-062: every job below runs its own unit's named tests, read-only
	// (runNamedTests never writes to worktree) and independent of every
	// other job's outcome, so they fan out concurrently, bounded by
	// unitVerificationParallelism (pipe062_platform_and_unit_fanout.go),
	// instead of the one-`go test`-process-per-unit serial loop this used to
	// be. Order does not matter here: summariseUnits' own evidence is a
	// count plus a sorted "unproven" list, never a positional list.
	verdicts = append(verdicts, verifyUnitJobsConcurrently(ctx, worktree, packages, jobs)...)
	return verdicts
}

// unitVerificationJob is one unit's own named tests -- everything
// runNamedTests needs beyond the worktree and package scope every job in one
// verifyEachUnit call shares.
type unitVerificationJob struct {
	Name  string
	Tests []string
}

// verifyUnitJobsConcurrently runs every job's runNamedTests call concurrently
// through boundedFanOut, bounded by unitVerificationParallelism, falling back
// to the original one-at-a-time evaluation only in the practically
// unreachable case admission construction itself fails (see
// newPlatformFanOutAdmission's identical documented fallback).
func verifyUnitJobsConcurrently(
	ctx context.Context, worktree string, packages []string, jobs []unitVerificationJob,
) []unitVerdict {
	if len(jobs) == 0 {
		return nil
	}
	admission, admissionErr := providers.NewAdmissionController(unitVerificationParallelism)
	if admissionErr != nil {
		verdicts := make([]unitVerdict, 0, len(jobs))
		for _, job := range jobs {
			passed, detail := runNamedTests(ctx, worktree, job.Tests, packages)
			verdicts = append(verdicts, unitVerdict{
				Name: job.Name, Tests: job.Tests, Passed: passed, Detail: detail,
			})
		}
		return verdicts
	}
	return boundedFanOut(ctx, jobs, admission,
		func(evalCtx context.Context, job unitVerificationJob) unitVerdict {
			passed, detail := runNamedTests(evalCtx, worktree, job.Tests, packages)
			return unitVerdict{Name: job.Name, Tests: job.Tests, Passed: passed, Detail: detail}
		},
		func(job unitVerificationJob, acquireErr error) unitVerdict {
			return unitVerdict{
				Name: job.Name, Tests: job.Tests,
				Detail: "verification could not be admitted: " + acquireErr.Error(),
			}
		})
}

// runNamedTests runs exactly the tests given and reports what happened.
//
// packages narrows the search from "./..." to exactly the packages
// containing this run's own produced files (PIPE-126) when narrowTestSelection
// could establish it; nil or empty falls back to the whole repository, which
// is the only safe default when the caller could not prove every named
// test's package.
func runNamedTests(
	ctx context.Context,
	worktree string,
	tests []string,
	packages []string,
) (bool, string) {
	// An anchored alternation, so a test named TestParse does not drag in
	// TestParseRejectsGarbage and report its failure against the wrong unit.
	pattern := "^(" + strings.Join(tests, "|") + ")$"
	scope := []string{"./..."}
	if len(packages) > 0 {
		scope = packages
	}
	arguments := append([]string{"test", suiteTimeout, "-count=1", "-run", pattern}, scope...)
	command := exec.CommandContext(ctx, "go", arguments...)
	command.Dir = worktree
	output, err := command.CombinedOutput()
	if err == nil {
		if why := namedTestsCouldNotRun(string(output)); why != "" {
			return false, why
		}
		return true, fmt.Sprintf("%d test(s) pass: %s",
			len(tests), strings.Join(tests, ", "))
	}
	return false, failingLineOf(string(output))
}

// namedTestsCouldNotRun reports why a zero exit is not evidence the named
// tests ran, or empty when some package reported running them.
//
// `go test -run` exits zero when its pattern matches nothing: a package whose
// test files are all excluded from the build prints "[no test files]", one
// whose tests were filtered out prints "[no tests to run]", and both are
// successes as far as the exit code is concerned. The tests named here were
// found by parsing the produced files, which the build then filters again, so
// the two sets can differ — and this stage's entire claim is that a unit's own
// tests ran and passed. checkFuzzing already refuses to read a fuzzer that
// could not run as a fuzzer that found nothing; this is that rule here.
//
// Established positively, from a package that reported running tests, rather
// than negatively from the absence of a marker: a module legitimately contains
// packages with no tests, they say so on every run, and treating their honest
// report as a refusal would leave the stage unable to prove anything.
func namedTestsCouldNotRun(output string) string {
	for _, line := range strings.Split(output, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "ok") &&
			!strings.Contains(line, "[no tests to run]") {
			return ""
		}
	}
	return "the go command reported success without running any of them, so " +
		"nothing has checked this unit"
}

// summariseUnits turns per-unit verdicts into one stage outcome.
//
// examined is how many units of this kind the run produced, which is not the
// same number as the verdicts: verifyEachUnit drops a unit that neither owes
// a direct test nor has one. Without it the empty case said "the run produced
// no atom to verify" about a run whose atoms were all private helpers, while
// the atoms stage counted and reported those same atoms — one source, two
// stages, contradictory descriptions. The skip also carried no evidence at
// all, and the evidence bundle fails a hard gate closed on a bare runtime
// skip (rung 145); an empty population established mechanically is the shape
// it accepts.
func summariseUnits(
	kind string,
	examined int,
	verdicts []unitVerdict,
) stageOutcome {
	if len(verdicts) == 0 {
		if examined == 0 {
			return skippedEnvelope(
				"the run produced no "+kind+" to verify",
				pipeline.NewEmptyPopulationSkip(
					kind+"s in the produced source",
					"atom/molecule classification of the parsed produced source"))
		}
		// PIPE-164b: the <kind>s_examined key was assembled by string
		// concatenation, which made it the one evidence key in the package no
		// textual search could find -- grepping "atoms_examined" across the
		// tree returned nothing while every run wrote it. The Population's
		// subject produces the identical bytes and is greppable through the
		// type instead.
		//
		// Empty-case-only: the population is NOT empty (examined > 0), but
		// the obligation set over it is, because no member owes or holds a
		// direct test. That distinction is exactly what this skip used to
		// carry only in prose.
		skip := pipeline.NewEmptyPopulationSkip(
			"produced "+kind+"s owing or holding a direct test",
			"the shared direct-test predicate applied to each parsed "+
				kind+", against the tests naming it")
		skip.Population = &pipeline.StagePopulation{
			Subject:  kind + "s",
			Examined: examined,
			Derivation: pipeline.EmptyCaseOnly(
				"every produced " + kind + " was classified and none owes a " +
					"direct test or is named by one"),
		}
		return skippedEnvelope(fmt.Sprintf(
			"the run produced %d %s(s), none of which owes a direct test or "+
				"is named by one, so none of them was verified here",
			examined, kind), skip)
	}
	proven := map[string]any{}
	var unproven []string
	for _, verdict := range verdicts {
		if verdict.Passed {
			proven[verdict.Name] = verdict.Tests
			continue
		}
		unproven = append(unproven,
			fmt.Sprintf("%s (%s)", verdict.Name, verdict.Detail))
	}
	sort.Strings(unproven)
	// proven_by KEEPS its spelling: reVerificationHeldThisAttempt joins
	// attempts on it across runs, so it is adopted rather than renamed
	// (internal/pipeline adoptedKeys names that reader).
	//
	// <kind>s_examined is recorded on every path, not only the empty one:
	// StageAtoms counts the same population from the same atomsAndMolecules
	// classification, and the two stages can only be checked against each
	// other if both say how many they read (PIPE-163l). It now comes from the
	// Population rather than from concatenation.
	measured := pipeline.StageEvidence{
		Population: &pipeline.StagePopulation{
			Subject:       kind + "s",
			Examined:      examined,
			Derivation:    pipeline.DerivationDerived,
			EstablishedBy: "atom/molecule classification of the parsed produced source",
		},
		Extra: map[string]any{
			kind + "s_verified": len(proven),
			kind + "s_total":    len(verdicts),
			"proven_by":         proven,
			"unproven":          unproven,
		},
	}
	if len(unproven) > 0 {
		return brokeEnvelope(fmt.Sprintf(
			"%d of %d %s(s) are proven by their own tests; %s",
			len(proven), len(verdicts), kind, strings.Join(unproven, "; ")),
			measured)
	}
	return heldEnvelope(fmt.Sprintf(
		"all %d %s(s) pass their own tests, each run on its own",
		len(verdicts), kind), measured)
}

// checkAtomVerification proves each atom separately.
// Interface (PIPE-163l).
//
// Population: atomsAndMolecules' atom classification — the identical
// classification StageAtoms (checkAtoms) counts and reports, which is why both
// stages record how many they examined and why an agreement test compares
// them. Narrowed to the atoms that owe a direct test (needsVerification) or
// have one, through the EXECUTABLE PROJECTION of the one test-entry-point
// parse (testsNamingInFiles, PIPE-163l) — Test-prefixed declarations only,
// because those are the names `go test -run` dispatches AND
// testDeclarationPackages can resolve to a package for the shared-run path.
// A fuzz target checking an atom is therefore naming evidence this stage
// deliberately does not act on; the whole-source shallowness of the case
// matcher does not apply here, since this stage resolves call sites and
// executes what it found. Upstream facts:
// readProducedFunctions, narrowTestSelection's package scope. Outputs: held
// (every examined unit passed its own named tests), broke naming each
// unproven unit and why, or a typed empty-population skip distinguishing "no
// atom was produced" from "atoms were produced, none owing or holding a
// direct test". Evidence: atoms_verified, atoms_total, atoms_examined,
// proven_by, unproven.
//
// Shared invariant: this stage may examine fewer atoms than StageAtoms counts,
// but it must never describe the population differently — denying atoms
// another stage reported is the contradiction summariseUnits was repaired to
// remove. Pinned in pipe163a_interface_test.go.
func checkAtomVerification(ctx context.Context, worktree string) stageOutcome {
	functions, err := readProducedFunctions(worktree)
	if err != nil {
		return broke("the produced source could not be parsed: "+err.Error(), nil)
	}
	atoms, _ := atomsAndMolecules(functions)
	return summariseUnits("atom", len(atoms), verifyEachUnit(ctx, worktree, atoms))
}

// checkMoleculeVerification proves each composition separately.
//
// A composition passing is a different claim from its parts passing: the
// obligation it carries is that joining them produces the whole answer, and
// only a test of the composition itself discharges that.
func checkMoleculeVerification(
	ctx context.Context,
	worktree string,
) stageOutcome {
	functions, err := readProducedFunctions(worktree)
	if err != nil {
		return broke("the produced source could not be parsed: "+err.Error(), nil)
	}
	_, molecules := atomsAndMolecules(functions)
	var testable []producedFunction
	for _, molecule := range molecules {
		// main is exercised by running the program, which is a later stage's
		// job and a better check than a unit test of it.
		if molecule.Name != "main" {
			testable = append(testable, molecule)
		}
	}
	return summariseUnits("molecule", len(testable), verifyEachUnit(ctx, worktree, testable))
}

// checkFunctionCoverage reports how much of what this run changed its tests
// reach.
//
// It used to report the least-covered function found anywhere `go test
// -coverprofile` touched — which is every function reachable from `go test
// ./...`, not only the ones this run wrote. On any repository with
// pre-existing code, that named a function the run never opened as the
// reason the gate failed, describing code the run is not answerable for
// (PIPE-115). Coverage is now measured over the changed lines attribution
// derives from the base revision (PIPE-111): the question this gate answers
// is "did a test exercise what this run wrote", not "does anything in this
// module have a gap".
//
// When attribution could not be established, the gate falls back to the
// prior whole-module, per-function measurement rather than reporting nothing
// — an attribution failure must fail toward examining more, not less
// (PIPE-111/PIPE-111a design caution).
// Interface (PIPE-163l).
//
// Population: the lines change attribution says this run wrote, matched
// against the coverage profile the run itself produced; when attribution
// could not be established it falls back to the whole-module per-function
// measurement, which fails toward examining more. Upstream facts:
// narrowTestSelection's package scope, linesNoTestCanExecute, and the
// unreachable claims the source declares. Outputs: held only when every
// changed coverable line is executed -- there is no threshold here, one
// uncovered changed line fails this hard gate -- broke naming each uncovered
// location, or one of three typed empty-population skips: nothing
// instrumented the changed files, every changed line is unreachable in
// process, or no changed line was coverable. Evidence:
// changed_coverable_lines, changed_covered_lines, uncovered_changed_lines,
// unreachable_by_any_test, unmeasured_changed_files,
// changed_line_coverage_percent, uncoverable_capability_advice.
//
// Shared invariants: a changed file the profile never mentioned is reported
// as unmeasured rather than folded into either count, so "we did not look"
// cannot read as "there was nothing there"; and the uncovered locations this
// gate names are exactly what coverageDebtIdentity resolves to source text
// for the sendback, so an insertion above a debt line cannot read as a
// regression (CL-20260824-025). Both pinned in pipe163b_interface_test.go.
func checkFunctionCoverage(
	ctx context.Context, worktree string, attribution changeAttribution,
) stageOutcome {
	profile := filepath.Join(worktree, ".codeflux-coverage.out")
	// PIPE-126: narrowed to exactly the changed files' own packages when
	// attribution is established. What follows only ever reads coverage of
	// attribution.Ranges -- files this run itself changed -- and `go
	// test`'s own default -coverpkg is the package under test alone
	// (`go help testflag`), so a package this run did not touch never
	// contributed to that measurement whether or not it was in the
	// invocation: narrowing costs nothing here. Attribution not
	// established keeps "./...", unchanged, because wholeModuleFunctionCoverage
	// below genuinely needs every function in the module, not only the
	// changed ones (see its own doc comment, PIPE-115's fail-toward-inclusion rule).
	scope := []string{"./..."}
	narrowed := false
	if attribution.Established {
		if packages, ok := narrowTestSelection(worktree, attributionFiles(attribution)); ok {
			scope = packages
			narrowed = true
		}
	}
	arguments := append([]string{"test", suiteTimeout, "-count=1", "-coverprofile=" + profile}, scope...)
	command := exec.CommandContext(ctx, "go", arguments...)
	command.Dir = worktree
	if output, err := command.CombinedOutput(); err != nil {
		suiteLabel := "suite"
		if narrowed {
			suiteLabel = "changed package(s)' tests"
		}
		return broke("coverage could not be measured because the "+suiteLabel+" did "+
			"not pass: "+failingLineOf(string(output)), nil)
	}

	if !attribution.Established {
		return wholeModuleFunctionCoverage(ctx, worktree, profile)
	}

	content, err := os.ReadFile(profile)
	if err != nil {
		return broke("the coverage profile could not be read: "+err.Error(), nil)
	}
	return evaluateCoverageProfileContent(worktree, attribution, string(content))
}

// evaluateCoverageProfileContent is checkFunctionCoverage's changed-line
// verdict, factored out so it can be driven either by a profile this call
// just generated (checkFunctionCoverage above) or by one a shared
// instrumented suite run already produced (PIPE-060's
// checkFunctionCoverageFromRun, pipe060_shared_instrumented_run.go) --
// exactly the same logic either way, never a second copy that could drift
// from this one.
func evaluateCoverageProfileContent(
	worktree string, attribution changeAttribution, profileContent string,
) stageOutcome {
	blocks := parseCoverageProfile(profileContent)

	// A DISPROVED CLAIM FAILS BEFORE ANYTHING IS MEASURED. The marker asserts
	// no test executes the code it describes; the profile just recorded a test
	// executing it. That is not a coverage shortfall to be scored -- it is a
	// false statement in the run's own source, and measuring around it would
	// let the run keep the sentence and pass. See unreachable_contradiction.go
	// for the run that wrote both the marker and the test that refutes it.
	changedFiles := make([]string, 0, len(attribution.Ranges))
	for file := range attribution.Ranges {
		changedFiles = append(changedFiles, file)
	}
	sort.Strings(changedFiles)
	if refuted := refutedUnreachableClaims(worktree, changedFiles, blocks); len(refuted) > 0 {
		rendered := make([]string, 0, len(refuted))
		locations := make([]string, 0, len(refuted))
		for _, claim := range refuted {
			rendered = append(rendered, claim.Detail())
			locations = append(locations,
				fmt.Sprintf("%s:%d", claim.File, claim.Line))
		}
		return broke(describeRefutedUnreachableClaims(refuted), map[string]any{
			"refuted_unreachable_claims": rendered,
			"refuted_claim_locations":    locations,
			"attribution_established":    true,
		})
	}

	unreachable := linesNoTestCanExecute(worktree, attribution)
	result := coverageOverChangedLines(blocks, attribution, unreachable)
	evidence := map[string]any{
		"changed_coverable_lines":  result.CoverableLines,
		"changed_covered_lines":    result.CoveredLines,
		"uncovered_changed_lines":  result.Uncovered,
		"unreachable_by_any_test":  result.Unreachable,
		"unmeasured_changed_files": result.Unmeasured,
		"attribution_established":  true,
		"scope":                    "changed lines only, per PIPE-115",
	}
	// A FILE THE PROFILE NEVER MENTIONED WAS NOT MEASURED, AND THAT IS NOT THE
	// SAME AS HAVING NOTHING TO MEASURE. coverageOverChangedLines moves on when
	// a changed file has no match in the profile -- a package with no test
	// binary of its own produces exactly that -- so its lines contributed
	// nothing to either number and left no trace. The verdict below then said
	// the run changed no line a test could exercise, which is a statement about
	// the source and was false. Reported as a skip that names the files, so
	// "we did not look here" cannot be read as "there was nothing here".
	if len(result.Unmeasured) > 0 && result.CoverableLines == 0 {
		skip := pipeline.NewEmptyPopulationSkip(
			"changed lines the coverage profile instrumented",
			"matching every changed file against the coverage profile this "+
				"run produced")
		skip.Extra = evidence
		return skippedEnvelope(fmt.Sprintf(
			"nothing measured the %d changed file(s) this run wrote, so there "+
				"is no coverage here to judge: %s",
			len(result.Unmeasured), strings.Join(result.Unmeasured, ", ")),
			skip)
	}
	if result.CoverableLines == 0 && len(result.Unreachable) > 0 {
		skip := pipeline.NewEmptyPopulationSkip(
			"changed lines a test running in the same process could execute",
			"the coverage profile this run produced, minus the lines no "+
				"in-process test can reach")
		skip.Extra = evidence
		return skippedEnvelope(fmt.Sprintf(
			"every one of the %d line(s) this run changed sits where no test "+
				"running in the same process can reach it, so there is no "+
				"coverage here to measure: %s",
			len(result.Unreachable), strings.Join(result.Unreachable, ", ")),
			skip)
	}
	if result.CoverableLines == 0 {
		skip := pipeline.NewEmptyPopulationSkip(
			"changed lines the coverage profile instrumented",
			"the coverage profile this run produced, matched against every "+
				"changed line range")
		skip.Extra = evidence
		return skippedEnvelope(
			"this run changed no line a test could exercise, so there is "+
				"nothing to measure coverage of", skip)
	}
	percent := float64(result.CoveredLines) / float64(result.CoverableLines) * 100
	evidence["changed_line_coverage_percent"] = percent
	if len(result.Uncovered) > 0 {
		detail := fmt.Sprintf(
			"%d of %d changed line(s) this run wrote are never executed by any "+
				"test (%.1f%% covered): %s",
			len(result.Uncovered), result.CoverableLines, percent,
			strings.Join(result.Uncovered, ", "))
		// WHY IT IS UNCOVERED, when the reason is structural. An uncovered
		// branch guarded by a value the function constructs itself cannot be
		// driven by any test, so "write a test" is an impossible ask and a run
		// told only that will spend its attempts failing at it. Rung 145 did
		// exactly that: eleven attempts down to six uncovered lines, then five
		// more attempts stuck there, because the lines were behind
		// `server.Shutdown` and `server` is built inside the function.
		//
		// Appended rather than substituted: the uncovered lines are still the
		// finding, and this says what to change so they can be covered.
		if advice := uncoverableCapabilityAdvice(worktree, result.Uncovered); advice != "" {
			detail += ". " + advice
			evidence["uncoverable_capability_advice"] = advice
		}
		return brokeEnvelope(detail, pipeline.StageEvidence{Extra: evidence})
	}
	return heldEnvelope(fmt.Sprintf(
		"100%% of the %d changed line(s) classified as coverable execute in a "+
			"test; %d process-boundary line(s) are reported separately as excluded",
		result.CoverableLines, len(result.Unreachable)),
		pipeline.StageEvidence{Extra: evidence})
}

// wholeModuleFunctionCoverage is the coverage measurement this stage used
// before attribution existed: least-covered function across the whole
// module. It survives only as the fallback for when attribution could not be
// established (PIPE-115's fail-toward-inclusion rule) — a run with no known
// base revision is still held to a coverage standard, just not a
// line-attributed one.
func wholeModuleFunctionCoverage(
	ctx context.Context, worktree, profile string,
) stageOutcome {
	report := exec.CommandContext(ctx, "go", "tool", "cover", "-func="+profile)
	report.Dir = worktree
	output, err := report.CombinedOutput()
	return evaluateWholeModuleCoverageReport(string(output), err != nil)
}

// evaluateWholeModuleCoverageReport is wholeModuleFunctionCoverage's parse of
// an already-captured `go tool cover -func=...` report, factored out the same
// way evaluateCoverageProfileContent is above: PIPE-060's
// checkFunctionCoverageFromRun captures this report once, at instrumented-run
// time, and hands its text here directly rather than re-running the command
// or duplicating the parse.
func evaluateWholeModuleCoverageReport(output string, commandFailed bool) stageOutcome {
	if commandFailed {
		return broke("the coverage profile could not be read: "+
			failingLineOf(output), nil)
	}
	perFunction := map[string]any{}
	var untouched []string
	lowest := 100.0
	for _, line := range strings.Split(output, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 3 || !strings.HasSuffix(fields[len(fields)-1], "%") {
			continue
		}
		name := fields[len(fields)-2]
		percent := strings.TrimSuffix(fields[len(fields)-1], "%")
		value := parsePercent(percent)
		if name == "total:" || name == "" {
			continue
		}
		perFunction[name] = value
		// main is exercised by running the program, which the adversarial and
		// end-to-end stages do far better than a unit test of it could.
		// Demanding a unit test for it would push work toward testing the one
		// function whose job is to be untestable.
		if name == "main" {
			continue
		}
		if value == 0 {
			untouched = append(untouched, name)
		}
		if value < lowest {
			lowest = value
		}
	}
	sort.Strings(untouched)
	evidence := map[string]any{
		"per_function": perFunction, "least_covered_percent": lowest,
		"never_executed":          untouched,
		"attribution_established": false,
		"scope":                   "whole module: attribution could not be established",
	}
	if len(untouched) > 0 {
		return broke(fmt.Sprintf(
			"%d function(s) are never executed by any test: %s",
			len(untouched), strings.Join(untouched, ", ")), evidence)
	}
	return held(fmt.Sprintf(
		"every function is executed by a test; the least covered reaches %.1f%%",
		lowest), evidence)
}

// parsePercent reads a coverage percentage, treating anything unreadable as
// uncovered rather than as complete.
func parsePercent(text string) float64 {
	var value float64
	if _, err := fmt.Sscanf(text, "%f", &value); err != nil {
		return 0
	}
	return value
}

// coverageBlock is one statement block read from a raw `go test
// -coverprofile` file: a contiguous span the compiler instrumented as one
// unit, and how many times it ran.
type coverageBlock struct {
	File       string
	StartLine  int
	EndLine    int
	Statements int
	Count      int
}

// coverageLinePattern matches one profile record:
// "path/to/file.go:startLine.startCol,endLine.endCol numStatements count".
var coverageLinePattern = regexp.MustCompile(
	`^(.+):(\d+)\.\d+,(\d+)\.\d+ (\d+) (\d+)$`)

// parseCoverageProfile reads every block out of a raw coverage profile's
// text, skipping the leading "mode:" line and anything it cannot parse
// rather than failing the whole read over one malformed record.
func parseCoverageProfile(content string) []coverageBlock {
	var blocks []coverageBlock
	for _, line := range strings.Split(content, "\n") {
		match := coverageLinePattern.FindStringSubmatch(strings.TrimSpace(line))
		if match == nil {
			continue
		}
		startLine, startErr := strconv.Atoi(match[2])
		endLine, endErr := strconv.Atoi(match[3])
		statements, statementsErr := strconv.Atoi(match[4])
		count, countErr := strconv.Atoi(match[5])
		if startErr != nil || endErr != nil || statementsErr != nil || countErr != nil {
			continue
		}
		blocks = append(blocks, coverageBlock{
			File: match[1], StartLine: startLine, EndLine: endLine,
			Statements: statements, Count: count,
		})
	}
	return blocks
}

// changedLineCoverageResult is what changed-line coverage found.
type changedLineCoverageResult struct {
	CoverableLines int
	CoveredLines   int
	// Uncovered names each changed, coverable, uncovered line as "file:line",
	// sorted, so a run is told exactly where to add a test rather than only
	// how much it is missing.
	Uncovered []string
	// Unmeasured names each changed file the coverage profile never mentioned.
	// Its lines are in neither CoverableLines nor Uncovered, so without this
	// the only honest thing the caller could say about them -- that nothing
	// looked -- was unavailable to it (PIPE-163b).
	Unmeasured []string
	// Unreachable names each changed, instrumented line that was excluded
	// because no test running in the same process can execute it. They are
	// reported rather than silently dropped: "we did not check this" and
	// "this passed" must not read the same way (PIPE-010).
	Unreachable []string
}

// coverageOverChangedLines measures coverage restricted to the lines
// attribution says this run changed (PIPE-115).
//
// A line counts as coverable only when some block in the profile actually
// instruments it — a blank line, a comment, or a brace carries no statement
// and asking for its coverage would be asking for something that cannot be
// measured. A line covered by more than one block (a compound statement
// written on one line produces this) counts as covered if any block covering
// it ran at least once, since the question is whether the line executed at
// all, not how the compiler happened to divide it into blocks.
//
// A line the compiler instrumented is still not necessarily a line any test
// can execute, and unreachable says which ones are not: main's body, and any
// block that ends the process. Those are excluded from the measurement and
// reported separately rather than counted as gaps.
func coverageOverChangedLines(
	blocks []coverageBlock,
	attribution changeAttribution,
	unreachable map[string]map[int]bool,
) changedLineCoverageResult {
	coverable := map[string]map[int]bool{}
	covered := map[string]map[int]bool{}
	for _, block := range blocks {
		for line := block.StartLine; line <= block.EndLine; line++ {
			if coverable[block.File] == nil {
				coverable[block.File] = map[int]bool{}
			}
			coverable[block.File][line] = true
			if block.Count > 0 {
				if covered[block.File] == nil {
					covered[block.File] = map[int]bool{}
				}
				covered[block.File][line] = true
			}
		}
	}

	var result changedLineCoverageResult
	var uncovered, unreached, unmeasured []string
	for file, ranges := range attribution.Ranges {
		profileFile := matchingProfileFile(coverable, file)
		if profileFile == "" {
			unmeasured = append(unmeasured, file)
			continue
		}
		for _, span := range ranges {
			for line := span.Start; line <= span.End; line++ {
				if !coverable[profileFile][line] {
					continue
				}
				// Excluded before it is counted, not after: a line no test can
				// execute is not a covered line and not an uncovered one, and
				// folding it into either number would misdescribe the run.
				if unreachable[file][line] {
					unreached = append(unreached,
						fmt.Sprintf("%s:%d", file, line))
					continue
				}
				result.CoverableLines++
				if covered[profileFile][line] {
					result.CoveredLines++
					continue
				}
				uncovered = append(uncovered, fmt.Sprintf("%s:%d", file, line))
			}
		}
	}
	sort.Strings(uncovered)
	sort.Strings(unreached)
	sort.Strings(unmeasured)
	result.Uncovered = uncovered
	result.Unreachable = unreached
	result.Unmeasured = unmeasured
	return result
}

// processTerminatingCalls names the calls that end the process rather than
// return from it, keyed the same way observedEffects names an effect.
//
// It is deliberately the same list mainReportsAndExits accepts as evidence
// that main reports a failure (agent_adversarial_review.go). One gate demands
// a branch that calls one of these and another gate then measures whether that
// branch was covered, so the two must agree about which calls they are: they
// did not, and rung 1 is what that disagreement costs.
var processTerminatingCalls = map[string]bool{
	"os.Exit": true, "log.Fatal": true, "log.Fatalf": true, "log.Fatalln": true,
}

// linesNoTestCanExecute reports, per repository-relative file, the lines the
// compiler instruments but no test running in the same process can reach.
//
// Two kinds, and neither is a policy preference:
//
// main's body, because no Go test can call main. checkControlTests and
// wholeModuleFunctionCoverage in this same package already say so and already
// exempt it; changed-line coverage did not, so the same fact was answered
// three ways depending on which gate asked. Ladder rung 1 on 2026-08-03
// failed here on main.go:21-23 — the error branch the adversarial review had
// demanded on the attempt before, for a program that was already correct.
//
// A block that ends the process, because a test that executed it would take
// the test binary down with it. Coverage of such a line is not merely absent;
// it is unobtainable, and the profile could not record it even if the line
// ran, since the process dies before the profile is written.
//
// The files come from attribution rather than producedGoFiles: a run that has
// committed to its own worktree leaves git status clean, and enumerating from
// there would exempt nothing at exactly the moment exemption is needed.
// Anything that cannot be parsed is left out of the exemption set, so a file
// this cannot read is measured as before rather than silently excused.
func linesNoTestCanExecute(
	worktree string, attribution changeAttribution,
) map[string]map[int]bool {
	unreachable := map[string]map[int]bool{}
	fileSet := token.NewFileSet()
	for file := range attribution.Ranges {
		if !strings.HasSuffix(file, ".go") {
			continue
		}
		tree, err := parser.ParseFile(
			fileSet, filepath.Join(worktree, filepath.FromSlash(file)), nil,
			parser.ParseComments|parser.SkipObjectResolution)
		if err != nil {
			continue
		}
		// A branch the run has declared unreachable, with its reason.
		//
		// The coverage instruction ends "if a line genuinely cannot be reached
		// — a defensive check for a state the types forbid — say so in a
		// comment on that line and leave it". That was a promise nothing kept:
		// the run wrote the comment, left the branch, and the gate reported the
		// same lines again. Ladder rung 7 on 2026-08-03 was asked three times
		// for lines whose branch carried exactly that explanation, and spent
		// eight attempts and ten minutes on it.
		//
		// A directive rather than prose, because the difference matters: a
		// checker can verify that a marker is present and carries a reason, and
		// cannot verify that a sentence is true. The reason is required so the
		// marker stays an argument a reviewer can weigh rather than a way to
		// silence the gate.
		markUnreachableDirectives(unreachable, file, fileSet, tree)
		for _, declaration := range tree.Decls {
			function, isFunction := declaration.(*ast.FuncDecl)
			if !isFunction || function.Body == nil {
				continue
			}
			if function.Recv == nil && function.Name != nil &&
				function.Name.Name == "main" {
				// The whole body, brace to brace. The block Go instruments for
				// a function starts at its opening brace, so exempting only the
				// statements would leave that first instrumented line behind as
				// an uncoverable gap — which is the defect, not a smaller
				// version of it.
				markLines(unreachable, file,
					fileSet.Position(function.Body.Lbrace).Line,
					fileSet.Position(function.Body.End()).Line)
				continue
			}
			ast.Inspect(function.Body, func(node ast.Node) bool {
				block, isBlock := node.(*ast.BlockStmt)
				if !isBlock || !blockTerminatesProcess(block) {
					return true
				}
				// Everything below the opening brace, closing brace included.
				//
				// Not the whole block: its opening brace shares a line with the
				// condition that guards it, and that condition is ordinary
				// reachable code — excusing it would excuse deciding whether to
				// fail along with failing. Not the statements alone either: the
				// block Go instruments ends at the closing brace, so stopping
				// short of it leaves that line behind as an uncoverable gap,
				// which is the same defect one line smaller. A block written
				// entirely on one line has no such interior and is left
				// measured, which is the safe direction to fail in.
				if len(block.List) == 0 {
					return false
				}
				markLines(unreachable, file,
					fileSet.Position(block.Lbrace).Line+1,
					fileSet.Position(block.End()).Line)
				return false
			})
		}
	}
	return unreachable
}

// markLines records an inclusive span of one file's lines as unreachable,
// creating the file's entry on first use. An empty or inverted span records
// nothing, which is how a block with no interior leaves itself measured.
func markLines(unreachable map[string]map[int]bool, file string, start, end int) {
	if start > end {
		return
	}
	if unreachable[file] == nil {
		unreachable[file] = map[int]bool{}
	}
	for line := start; line <= end; line++ {
		unreachable[file][line] = true
	}
}

// blockTerminatesProcess reports whether a block calls something that ends the
// process directly, rather than somewhere deeper inside a nested block that is
// judged on its own terms.
func blockTerminatesProcess(block *ast.BlockStmt) bool {
	for _, statement := range block.List {
		expression, isExpression := statement.(*ast.ExprStmt)
		if !isExpression {
			continue
		}
		call, isCall := expression.X.(*ast.CallExpr)
		if !isCall {
			continue
		}
		selector, isSelector := call.Fun.(*ast.SelectorExpr)
		if !isSelector {
			continue
		}
		pkg, isIdent := selector.X.(*ast.Ident)
		if !isIdent {
			continue
		}
		if processTerminatingCalls[pkg.Name+"."+selector.Sel.Name] {
			return true
		}
	}
	return false
}

// matchingProfileFile finds the coverage profile's own key for a
// repository-relative path.
//
// The profile records each file by its Go import path — the module path
// joined with the path inside it — while attribution's ranges are keyed by
// the path Git reports, relative to the worktree root. The two agree on
// everything after the module path, so a suffix match finds the right file
// without needing to resolve the module path at all.
func matchingProfileFile(coverable map[string]map[int]bool, relativeFile string) string {
	for profileFile := range coverable {
		if profileFile == relativeFile ||
			strings.HasSuffix(profileFile, "/"+relativeFile) {
			return profileFile
		}
	}
	return ""
}

// unreachableDirective is how a run declares a line no test can reach.
//
// It must carry a reason after the colon. A marker with nothing behind it is a
// way to switch the gate off; a marker with an argument is a claim a reviewer
// can disagree with.
const unreachableDirective = "//codeflux:unreachable"

// markUnreachableDirectives exempts the branch each unreachable directive
// introduces.
//
// The directive applies to the statement it sits above or beside, and to that
// statement's body when it has one: a defensive "if err != nil { return err }"
// is one claim about one branch, not a claim about the line the comment
// happens to occupy.
func markUnreachableDirectives(
	unreachable map[string]map[int]bool,
	file string,
	fileSet *token.FileSet,
	tree *ast.File,
) {
	for _, group := range tree.Comments {
		for _, comment := range group.List {
			if !strings.Contains(comment.Text, unreachableDirective) {
				continue
			}
			reason := strings.TrimSpace(strings.SplitN(
				comment.Text, unreachableDirective, 2)[1])
			reason = strings.TrimPrefix(reason, ":")
			if strings.TrimSpace(reason) == "" {
				// A marker with no reason exempts nothing. Saying why is the
				// whole of what makes the claim reviewable.
				continue
			}
			commentLine := fileSet.Position(comment.Pos()).Line
			// PROOF, NOT ASSERTION. The reason stays reviewer-visible, but it
			// no longer exempts anything on its own: an unreachable claim the
			// language itself does not establish leaves the obligation in
			// place. See unreachable_proof.go for what counts and why the set
			// is deliberately narrow.
			if proveUnreachableStatementNear(fileSet, tree, commentLine) == "" {
				continue
			}
			markStatementAt(unreachable, file, fileSet, tree, commentLine)
		}
	}
}

// markStatementAt exempts the statement introduced at or just after a line.
func markStatementAt(
	unreachable map[string]map[int]bool,
	file string,
	fileSet *token.FileSet,
	tree *ast.File,
	line int,
) {
	var best ast.Stmt
	ast.Inspect(tree, func(node ast.Node) bool {
		statement, isStatement := node.(ast.Stmt)
		if !isStatement {
			return true
		}
		start := fileSet.Position(statement.Pos()).Line
		if start < line || start > line+1 {
			return true
		}
		// The outermost statement starting here, so an if takes its whole body
		// rather than only its condition.
		if best == nil || fileSet.Position(best.Pos()).Line > start {
			best = statement
		}
		return true
	})
	if best == nil {
		markLines(unreachable, file, line, line)
		return
	}
	markLines(unreachable, file,
		fileSet.Position(best.Pos()).Line,
		fileSet.Position(best.End()).Line)
}

// calledFunctionName is the produced function a call site names, or empty when
// it names none this could match.
//
// One implementation, because two stages ask this question and they had two
// answers. Both knew a plain call and a qualified one; neither knew that a
// generic call is instantiated before it is called, and that the instantiation
// wraps the name — Err[int](e) parses as an IndexExpr whose X is the
// identifier, Map[A, B](f) as an IndexListExpr.
//
// It bites hardest on the functions that cannot be called any other way.
// Err[T any](error) Result[T] has no argument to infer T from, so every call
// site must instantiate it explicitly, so every call to it was invisible.
// Ladder rung 18 on 2026-08-04 met it twice: completeness asked three times
// running for a test of fp/result.go:Err that was already written, and
// atom-example-tests then failed the run with "no test mentions Err", blocking
// two further stages behind it.
//
// A function invoked indirectly — passed as a value to something that calls it
// later — is deliberately still not counted. That keeps the check stricter than
// the truth rather than looser, which is the safe direction for a gate whose
// whole claim is that something was examined.
func calledFunctionName(call *ast.CallExpr) string {
	target := call.Fun
	for {
		switch instantiated := target.(type) {
		case *ast.IndexExpr:
			target = instantiated.X
			continue
		case *ast.IndexListExpr:
			target = instantiated.X
			continue
		}
		break
	}
	switch named := target.(type) {
	case *ast.Ident:
		// A plain call: helper(...)
		return named.Name
	case *ast.SelectorExpr:
		// A method or package-qualified call: value.Method(...) or
		// package.Function(...). The selector is the name that matches a
		// produced function.
		return named.Sel.Name
	}
	return ""
}
