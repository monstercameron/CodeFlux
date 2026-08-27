// Package coordinator: PIPE-060 answers atom-verification,
// molecule-verification and path-coverage from ONE instrumented `go build`
// + `go test -json -coverprofile=...` pass over the worktree instead of the
// many separate invocations each stage used to pay for on its own --
// verifyEachUnit (agent_stage_unit_verification.go) spawned one `go test
// -run <pattern>` process PER ATOM and PER MOLECULE, and checkFunctionCoverage
// ran its own additional `go test -coverprofile=` on top of that.
//
// Non-functional is deliberately NOT folded into this shared run, and that
// is a finding this ticket asks to be reported rather than papered over
// (AGENTS.md ranks correctness above speed). Measured directly against this
// repository's own internal/admission package on this machine: `go test`
// reported an elapsed suite time of 0.198s without -coverprofile and 0.254s
// with it -- a ~28% systematic timing inflation from coverage
// instrumentation alone, not per-run noise. Non-functional's whole claim
// (checkNonFunctionalWithRunner, agent_stage_checks.go) is a wall-clock
// comparison against a baseline recorded on the OLD, uninstrumented path;
// storage.NonFunctionalBaseline has no field distinguishing an instrumented
// measurement from a clean one, and adding one is an internal/storage/**
// schema change -- exactly the kind of change TODOS.md's own note for this
// ticket cluster names as a reason PIPE-060/061/062 were left undone by the
// lane before this one ("needing files another live lane owned"). Folding
// non-functional's elapsed measurement into the instrumented run would
// silently and permanently bias every future comparison against every
// existing baseline by roughly that amount, which is exactly the "fast wrong
// number" this ticket's own text warns against ("reporting unmeasured beats
// a fast wrong number"). checkNonFunctionalWithRunner therefore keeps its
// own separate, unmerged, uninstrumented run, completely unchanged by this
// file.
//
// The three stages that DO share this run only ever need pass/fail per named
// test and a coverage profile, neither of which coverage instrumentation or
// -json output perturbs, so folding them costs nothing in soundness while
// cutting what could be dozens of process spawns down to three (a `go
// build` sanity check, one instrumented `go test`, and one `go tool cover
// -func=` format pass).
package coordinator

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"codeflux.dev/codeflux/internal/pipeline"
	"codeflux.dev/codeflux/internal/storage"
)

const (
	instrumentedSuiteBuildTimeout = 2 * time.Minute
	instrumentedSuiteTestTimeout  = 3 * time.Minute
	instrumentedSuiteCoverTimeout = 30 * time.Second
)

// instrumentedUnitResult is one named test's outcome inside a shared
// instrumented suite run.
type instrumentedUnitResult struct {
	Passed bool
	Detail string
}

// instrumentedSuiteRun is everything PIPE-060's three consumers need,
// captured once from exactly one build+test pass over the worktree.
type instrumentedSuiteRun struct {
	BuildSucceeded bool
	BuildDetail    string
	TestSucceeded  bool
	TimedOut       bool
	Err            error
	Elapsed        time.Duration
	// CoverageProfile is the raw `-coverprofile` file content, captured once
	// at run time rather than left to be re-read from disk later: a later
	// attempt against the same worktree path can overwrite or remove that
	// file before a slower consumer gets to it, and a stale re-read would
	// silently attribute a different tree's coverage to this one -- the same
	// hazard PIPE-107's mutation-result key comment names for a checkpoint
	// restore landing between two calls.
	CoverageProfile string
	// WholeModuleCoverageReport is `go tool cover -func=` over that same
	// profile, captured for the identical reason and used only by the
	// attribution-not-established fallback (evaluateWholeModuleCoverageReport).
	WholeModuleCoverageReport string
	CoverageCommandFailed     bool
	// Units is keyed by instrumentedUnitKey(package import path, test name).
	Units map[string]instrumentedUnitResult
}

func instrumentedUnitKey(pkg, test string) string {
	return pkg + "\x00" + test
}

// instrumentedSuiteScope resolves the package list the shared run should
// build and test: the union of every file verification's own unit lookup
// scans (producedGoFiles) and every file coverage's own changed-line
// measurement scans (attributionFiles) -- because this one run must answer
// both stages' questions, it needs a scope that is a superset of whatever
// either would have narrowed to alone. narrowTestSelection's own safety
// property (selectionCoversEveryChangedFile) still governs: it refuses the
// narrow result and this falls back to "./..." unless every file in the
// union is accounted for by a selected package, exactly PIPE-126's rule
// applied to the wider set.
func instrumentedSuiteScope(worktree string, attribution changeAttribution) []string {
	produced, _ := producedGoFiles(worktree)
	seen := make(map[string]bool, len(produced))
	files := make([]string, 0, len(produced))
	for _, file := range produced {
		if !seen[file] {
			seen[file] = true
			files = append(files, file)
		}
	}
	for _, file := range attributionFiles(attribution) {
		if !seen[file] {
			seen[file] = true
			files = append(files, file)
		}
	}
	if packages, ok := narrowTestSelection(worktree, files); ok {
		return packages
	}
	return []string{"./..."}
}

// runInstrumentedSuiteOnce performs the actual build+test+cover pass.
//
// The build step runs first and separately from the JSON test run, matching
// PIPE-136's own documented caution (pipe136_base_revision_suite.go): a
// package that fails to build produces no per-test JSON events at all, and
// inferring "failed to build" from their absence would be exactly the kind
// of silent inference this project's checks are built to avoid. `go build`
// answers that question on its own; `go test -json` then runs only once the
// module is known to build, purely to name which tests failed.
func runInstrumentedSuiteOnce(
	ctx context.Context, worktree string, scope []string, runner verificationStageRunner,
) instrumentedSuiteRun {
	if len(scope) == 0 {
		scope = []string{"./..."}
	}
	buildOutput, buildSucceeded, buildTimedOut, buildErr := runner(
		ctx, worktree, "instrumented-suite-build",
		append([]string{"build"}, scope...), instrumentedSuiteBuildTimeout)
	if buildTimedOut {
		return instrumentedSuiteRun{
			BuildDetail: "the module build exceeded its outer wall-clock bound",
		}
	}
	if buildErr != nil {
		return instrumentedSuiteRun{
			BuildDetail: "the module build could not be run: " + buildErr.Error(),
		}
	}
	if !buildSucceeded {
		return instrumentedSuiteRun{
			BuildDetail: "the module does not build: " + failingLineOf(buildOutput),
		}
	}

	profile := filepath.Join(worktree, ".codeflux-instrumented-coverage.out")
	_ = os.Remove(profile)
	arguments := append([]string{"test", suiteTimeout, "-count=1", "-json",
		"-coverprofile=" + profile}, scope...)
	started := time.Now()
	output, testSucceeded, timedOut, testErr := runner(
		ctx, worktree, "instrumented-suite-test", arguments, instrumentedSuiteTestTimeout)
	elapsed := time.Since(started)

	run := instrumentedSuiteRun{
		BuildSucceeded: true,
		TestSucceeded:  testSucceeded,
		TimedOut:       timedOut,
		Err:            testErr,
		Elapsed:        elapsed,
		Units:          parseInstrumentedTestJSON(output),
	}
	content, readErr := os.ReadFile(profile)
	if readErr != nil {
		run.CoverageCommandFailed = true
		return run
	}
	run.CoverageProfile = string(content)
	coverOutput, coverSucceeded, _, coverErr := runner(
		ctx, worktree, "instrumented-suite-cover-func",
		[]string{"tool", "cover", "-func=" + profile}, instrumentedSuiteCoverTimeout)
	run.WholeModuleCoverageReport = coverOutput
	run.CoverageCommandFailed = coverErr != nil || !coverSucceeded
	return run
}

// instrumentedTestJSONEvent is the subset of `go test -json`'s per-line
// event schema this file reads, matching the same deliberately-narrow style
// pipe136_base_revision_suite.go's goTestJSONEvent uses: unrecognized fields
// are ignored by encoding/json, so a future Go version adding fields does
// not break this.
type instrumentedTestJSONEvent struct {
	Action  string `json:"Action"`
	Package string `json:"Package"`
	Test    string `json:"Test"`
	Output  string `json:"Output"`
}

// parseInstrumentedTestJSON reads every per-test terminal event (pass, fail,
// skip) out of `go test -json` output, keyed by instrumentedUnitKey. A line
// that is not valid JSON -- stray output interleaved with the JSON stream,
// such as a panic's raw stack trace -- is skipped rather than treated as a
// parse failure, the same best-effort posture failingTestsFromGoTestJSON
// already takes. A package-level event (Test == "") names no specific test
// and is skipped: it is either this package's own rollup of tests already
// named individually, or, had the build step above failed, would have meant
// no tests ran there at all.
func parseInstrumentedTestJSON(output string) map[string]instrumentedUnitResult {
	results := map[string]instrumentedUnitResult{}
	captured := map[string]*strings.Builder{}
	for _, line := range strings.Split(output, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		var event instrumentedTestJSONEvent
		if err := json.Unmarshal([]byte(line), &event); err != nil {
			continue
		}
		if event.Test == "" {
			continue
		}
		key := instrumentedUnitKey(event.Package, event.Test)
		switch event.Action {
		case "output":
			builder, ok := captured[key]
			if !ok {
				builder = &strings.Builder{}
				captured[key] = builder
			}
			builder.WriteString(event.Output)
		case "pass":
			results[key] = instrumentedUnitResult{Passed: true, Detail: event.Test + " passed"}
		case "fail":
			detail := event.Test + " failed"
			if builder, ok := captured[key]; ok {
				if line := failingLineOf(builder.String()); line != "" {
					detail = line
				}
			}
			results[key] = instrumentedUnitResult{Passed: false, Detail: detail}
		case "skip":
			results[key] = instrumentedUnitResult{Passed: false, Detail: event.Test + " was skipped"}
		}
	}
	return results
}

// sharedInstrumentedRunEntry is one computed (or in-flight) instrumented run,
// held exactly once per key regardless of how many stages ask for it --
// mirroring PIPE-107's sharedMutationEntry.
type sharedInstrumentedRunEntry struct {
	once sync.Once
	run  instrumentedSuiteRun
}

// maxSharedInstrumentedRunEntries bounds sharedInstrumentedRunRegistry.
// AGENTS.md forbids unbounded goroutines and queues; an ever-growing
// package-level cache in a long-lived coordinator process is the same
// hazard wearing a different shape, so a small fixed capacity with
// oldest-first eviction stands in for an owning struct's lifetime.
const maxSharedInstrumentedRunEntries = 32

// sharedInstrumentedRunRegistry is a package-level, bounded compute-once
// cache keyed by instrumentedSuiteRunKey.
//
// It exists in place of a field on AgentExecution -- the shape PIPE-107's
// sharedMutationResultStore uses (mutationResultsStore, agent_execution.go)
// -- because agent_execution.go is reserved for a single wiring packet this
// wave of work does not own (see TODOS.md's fan-out notes for this ticket
// cluster and pipe107_shared_mutation_result.go's own mutationResults()
// comment for the pattern this deliberately does not repeat there). Losing
// an entry to eviction under load costs a cache miss -- a real, if
// avoidable, recomputation -- never a wrong answer: resultFor's own
// sync.Once still guarantees at most one computation per key that survives
// long enough to be looked up twice.
type sharedInstrumentedRunRegistry struct {
	mu      sync.Mutex
	entries map[string]*sharedInstrumentedRunEntry
	order   []string
}

var globalInstrumentedRunRegistry = &sharedInstrumentedRunRegistry{
	entries: map[string]*sharedInstrumentedRunEntry{},
}

func (registry *sharedInstrumentedRunRegistry) entryFor(key string) *sharedInstrumentedRunEntry {
	registry.mu.Lock()
	defer registry.mu.Unlock()
	if entry, present := registry.entries[key]; present {
		return entry
	}
	if len(registry.order) >= maxSharedInstrumentedRunEntries {
		oldest := registry.order[0]
		registry.order = registry.order[1:]
		delete(registry.entries, oldest)
	}
	entry := &sharedInstrumentedRunEntry{}
	registry.entries[key] = entry
	registry.order = append(registry.order, key)
	return entry
}

// reset clears every entry. Test-only: production never needs to evict
// everything at once, only under the bounded capacity above.
func (registry *sharedInstrumentedRunRegistry) reset() {
	registry.mu.Lock()
	defer registry.mu.Unlock()
	registry.entries = map[string]*sharedInstrumentedRunEntry{}
	registry.order = nil
}

// instrumentedSuiteRunKey identifies one (worktree, tree content, scope)
// question, the same content-addressed shape mutationResultKey uses: a
// checkpoint restore or any other write that changes producedTreeDigest's
// answer between two calls is a cache miss -- a fresh, correct computation
// -- never a stale share.
func instrumentedSuiteRunKey(worktree, treeDigest string, scope []string) string {
	sorted := append([]string{}, scope...)
	sort.Strings(sorted)
	var builder strings.Builder
	builder.WriteString(worktree)
	builder.WriteByte(0)
	builder.WriteString(treeDigest)
	builder.WriteByte(0)
	builder.WriteString(strings.Join(sorted, ","))
	digest := sha256.Sum256([]byte(builder.String()))
	return hex.EncodeToString(digest[:])
}

// instrumentedSuiteShared computes worktree's instrumented suite run at most
// once per (worktree, tree content, scope) key, sharing the result across
// every caller asking the identical question -- the same "compute once,
// serve many" property PIPE-107 established for mutation
// (checkMutationsShared), applied here to PIPE-060's three
// verification/coverage stages so agent_stage_runner.go's concurrent
// unconditional wave and agent_stage_correction.go's structure-correction
// recheck of an unchanged tree share one real pass instead of each paying
// for its own.
func instrumentedSuiteShared(
	ctx context.Context, worktree string, attribution changeAttribution, runner verificationStageRunner,
) instrumentedSuiteRun {
	scope := instrumentedSuiteScope(worktree, attribution)
	key := instrumentedSuiteRunKey(worktree, producedTreeDigest(worktree), scope)
	entry := globalInstrumentedRunRegistry.entryFor(key)
	entry.once.Do(func() {
		entry.run = runInstrumentedSuiteOnce(ctx, worktree, scope, runner)
	})
	return entry.run
}

// testDeclarationPackages maps every TestXxx function declared in files'
// _test.go entries to its own package import path, so a unit's named tests
// (testsNamingInFiles' output, which tracks only test NAMES) can be located
// inside instrumentedSuiteRun.Units, which is keyed by package as well as
// name.
//
// Like testsNamingInFiles itself, a test name that happens to be declared
// identically in two different packages cannot be told apart here either --
// this map keeps whichever declaration was parsed last. That is not a new
// limitation this file introduces: testsNamingInFiles already conflates
// same-named tests across files with no package tracking at all, so this is
// exactly as precise as the data it is built from, no less.
func testDeclarationPackages(worktree string, files []string) map[string]string {
	module := modulePathOf(worktree)
	packages := map[string]string{}
	fileSet := token.NewFileSet()
	for _, file := range files {
		if !strings.HasSuffix(file, "_test.go") {
			continue
		}
		tree, err := parser.ParseFile(
			fileSet, filepath.Join(worktree, filepath.FromSlash(file)), nil,
			parser.SkipObjectResolution)
		if err != nil {
			continue
		}
		pkg := module
		if module != "" {
			pkg = packageImportPath(module, filepath.ToSlash(file))
		}
		for _, declaration := range tree.Decls {
			function, ok := declaration.(*ast.FuncDecl)
			if !ok {
				continue
			}
			// The shared classifier, not a Test-prefix string match
			// (PIPE-163l). A prefix test admits TestingHelper, which `go test`
			// never dispatches, and refuses every fuzz target, which it does
			// -- and stage 11's other implementation projects exactly the
			// entry points -run can select. Two implementations of one stage
			// returning different verdicts is the defect these two halves
			// moved together to close.
			kind, isEntryPoint := classifyTestEntryPoint(function)
			if !isEntryPoint || kind == testEntryPointBenchmark {
				continue
			}
			packages[function.Name.Name] = pkg
		}
	}
	return packages
}

// verifyEachUnitFromRun is verifyEachUnit (agent_stage_unit_verification.go)
// answered from a precomputed instrumentedSuiteRun instead of spawning one
// `go test -run <pattern>` process per unit. A unit is Passed only if every
// one of its own named tests passed in the shared run -- the same
// all-must-pass semantics the original's single `-run "^(a|b)$"` invocation
// enforced, just evaluated per test here instead of as one process exit
// code, which lets a failure name exactly which of a unit's tests failed
// rather than only the first failing line of a combined invocation.
func verifyEachUnitFromRun(
	worktree string, units []producedFunction, run instrumentedSuiteRun,
) []unitVerdict {
	files, err := producedGoFiles(worktree)
	if err != nil {
		return nil
	}
	naming, err := testsNamingInFiles(worktree, files)
	if err != nil {
		return nil
	}
	packages := testDeclarationPackages(worktree, files)
	verdicts := make([]unitVerdict, 0, len(units))
	for _, unit := range units {
		tests := naming[unit.Name]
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
		passed, detail := unitVerdictFromRun(tests, packages, run)
		verdicts = append(verdicts, unitVerdict{
			Name: unit.Name, Tests: tests, Passed: passed, Detail: detail,
		})
	}
	return verdicts
}

// unitVerdictFromRun looks up tests' outcomes inside run and requires every
// one of them to have passed.
//
// A test named for this unit but absent from run.Units -- rather than
// present and failing -- is reported as its own distinct, honest limitation
// instead of silently counted as a pass or an ordinary failure: merging
// every named test into one shared whole-module `go test` run (rather than
// isolating each unit's own tests with `-run`, as the original per-unit
// invocation did) means an unrelated sibling test's genuine process-ending
// panic can now take an otherwise-untouched unit's result down with it. That
// is a real, if rare, behavior difference this merge introduces and it is
// named here rather than mistaken for either verdict.
func unitVerdictFromRun(
	tests []string, packages map[string]string, run instrumentedSuiteRun,
) (bool, string) {
	if !run.BuildSucceeded {
		return false, run.BuildDetail
	}
	if run.TimedOut {
		return false, "the instrumented suite exceeded its outer wall-clock bound"
	}
	if run.Err != nil {
		return false, "the instrumented suite could not be run: " + run.Err.Error()
	}
	var failing []string
	for _, test := range tests {
		pkg, known := packages[test]
		if !known {
			failing = append(failing, test+" (its package could not be resolved)")
			continue
		}
		result, found := run.Units[instrumentedUnitKey(pkg, test)]
		if !found {
			failing = append(failing, test+" (no result was recorded for it in the "+
				"instrumented run -- a sibling test in the same package may have "+
				"panicked and taken the whole test binary down with it)")
			continue
		}
		if !result.Passed {
			failing = append(failing, test+": "+result.Detail)
		}
	}
	if len(failing) > 0 {
		return false, strings.Join(failing, "; ")
	}
	return true, fmt.Sprintf("%d test(s) pass: %s", len(tests), strings.Join(tests, ", "))
}

// checkAtomVerificationFromRun is checkAtomVerification
// (agent_stage_unit_verification.go) answered from a shared instrumented run.
func checkAtomVerificationFromRun(worktree string, run instrumentedSuiteRun) stageOutcome {
	functions, err := readProducedFunctions(worktree)
	if err != nil {
		return broke("the produced source could not be parsed: "+err.Error(), nil)
	}
	atoms, _ := atomsAndMolecules(functions)
	return summariseUnits("atom", len(atoms), verifyEachUnitFromRun(worktree, atoms, run))
}

// checkMoleculeVerificationFromRun is checkMoleculeVerification
// (agent_stage_unit_verification.go) answered from a shared instrumented
// run.
func checkMoleculeVerificationFromRun(worktree string, run instrumentedSuiteRun) stageOutcome {
	functions, err := readProducedFunctions(worktree)
	if err != nil {
		return broke("the produced source could not be parsed: "+err.Error(), nil)
	}
	_, molecules := atomsAndMolecules(functions)
	var testable []producedFunction
	for _, molecule := range molecules {
		// main is exercised by running the program, which is a later stage's
		// job and a better check than a unit test of it -- the same exemption
		// checkMoleculeVerification itself carries.
		if molecule.Name != "main" {
			testable = append(testable, molecule)
		}
	}
	return summariseUnits("molecule", len(testable), verifyEachUnitFromRun(worktree, testable, run))
}

// dischargeMoleculeVerificationFromRun is dischargeMoleculeVerification
// (agent_proof_obligations.go) answered from a shared instrumented run.
// Interface (PIPE-163l).
//
// Population: the compositions checkMoleculeVerificationFromRun proved --
// summariseUnits proven_by map, which records molecules_examined on every
// path so this stage and stage 20 can be checked against one partition.
// Upstream facts: one shared instrumented suite run (PIPE-060), never a
// second execution. Outputs: a verification that did not hold is passed
// through UNCHANGED, keeping the reason it failed rather than replacing it
// with an obligation count; otherwise the obligations stage 18 raised are
// discharged by name. Evidence on the discharge path: verification_detail,
// semantic_completeness (unmeasured), discharged, left_open.
//
// Shared invariant: semantic completeness stays unmeasured here for the same
// reason it does at stage 18 -- nothing establishes that the obligation set
// named every relationship worth stating. Pinned in
// pipe163f_interface_test.go.
func dischargeMoleculeVerificationFromRun(
	ctx context.Context, worktree string, scope obligationScope, run instrumentedSuiteRun,
) stageOutcome {
	outcome := checkMoleculeVerificationFromRun(worktree, run)
	if !outcome.Held && !outcome.Skipped {
		return outcome
	}
	settled := map[string]string{}
	if proven, ok := outcome.Evidence["proven_by"].(map[string]any); ok {
		for name := range proven {
			settled[name] = fmt.Sprintf(
				"molecule-verification ran the direct tests recorded for %s", name)
		}
	}
	return dischargeStage(ctx, scope, storage.ObligationComposition,
		pipeline.StageMoleculeVerification, settled,
		map[string]any{"verification_detail": outcome.Detail, "semantic_completeness": "unmeasured"},
		func(discharged int) string {
			return fmt.Sprintf(
				"%d composition obligation(s) discharged by molecule-verification",
				discharged)
		})
}

// checkFunctionCoverageFromRun is checkFunctionCoverage
// (agent_stage_unit_verification.go) answered from a shared instrumented
// run, sharing evaluateCoverageProfileContent and
// evaluateWholeModuleCoverageReport with the original rather than
// duplicating their logic.
func checkFunctionCoverageFromRun(
	worktree string, attribution changeAttribution, run instrumentedSuiteRun,
) stageOutcome {
	if !run.BuildSucceeded {
		return broke("coverage could not be measured because the module does "+
			"not build: "+run.BuildDetail, nil)
	}
	if run.TimedOut {
		return broke("coverage could not be measured because the instrumented "+
			"suite exceeded its outer wall-clock bound", nil)
	}
	if run.Err != nil || !run.TestSucceeded {
		return broke("coverage could not be measured because the suite did not pass", nil)
	}
	if !attribution.Established {
		return evaluateWholeModuleCoverageReport(
			run.WholeModuleCoverageReport, run.CoverageCommandFailed)
	}
	if run.CoverageProfile == "" {
		return broke("the coverage profile could not be read: no coverage "+
			"profile was captured", nil)
	}
	return evaluateCoverageProfileContent(worktree, attribution, run.CoverageProfile)
}
