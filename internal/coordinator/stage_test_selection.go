package coordinator

import (
	"path"
	"path/filepath"
	"sort"

	"codeflux.dev/codeflux/internal/testselection"
)

// PIPE-126: routes the five stages that ran an unconditional `go test
// ./...` -- repetition, non-functional, mutation, verification, and
// coverage -- through internal/testselection, the deterministic selection
// policy validation_review_workflow.go already used, but only there. The
// package is adopted for every one of the five, but "adopted" resolves two
// different ways depending on what each stage's own claim actually is
// (AGENTS.md ranks correctness above speed, so a stage does not get
// narrowed just because it currently touches the whole repository):
//
//   - Repetition and non-functional measure a property of the suite AS A
//     WHOLE -- flake-freedom under repeated runs, and wall-clock duration
//     compared against a baseline calibrated on the whole suite. Neither
//     question is about coverage of a particular changed line: a subset
//     that happens to cover every changed line can still hide flakiness
//     rooted in shared package state or background goroutines the diff
//     never mentions, and a subset almost always runs faster than the
//     whole suite for reasons that have nothing to do with a regression,
//     which would make the non-functional gate silently blind. Narrowing
//     either would change what is being measured, not just how expensively
//     -- so both keep running the exact same `./...` command, routed
//     through wholeSuiteSelection so the decision is recorded through
//     testselection rather than left as a bare literal.
//   - Mutation's claim is per-defect: did the tests catch the one planted
//     mutation in this run's own source. In principle that only needs the
//     packages whose tests can reach the mutated line -- which Go's static
//     import graph bounds exactly, since a test can only exercise code it
//     imports, directly or transitively, including through a test file's
//     own imports. But this repository has no verified reverse-dependency
//     graph today, and building an unverified one under this ticket to
//     shave mutation's suite runs would risk exactly the failure mode this
//     ticket exists to prevent: a selection that silently drops the one
//     test that would have caught the planted defect. Until that graph
//     exists and is independently proven correct, mutation also keeps
//     `./...`, through the same wholeSuiteSelection.
//   - Verification and coverage narrow for real, and it costs nothing to
//     narrow them: both already restrict what they measure to files this
//     run itself produced or changed. Verification's named tests come from
//     testsNamingInFiles, which only ever discovers a test name by parsing
//     a produced file, so the named test provably lives in that file's own
//     package -- narrowing to that package changes which packages `go
//     test` searches, never which test actually gets run. Coverage's
//     changed-line measurement is filtered to attribution.Ranges after the
//     command runs, and `go test`'s own default -coverpkg is the package
//     under test alone (`go help testflag`: "The default is for each test
//     to analyze only the package being tested"), so a package this run
//     did not touch was never contributing coverage of a changed line
//     whether or not it was in the invocation. Both route through
//     narrowTestSelection, whose safety property (selectionCoversEveryChangedFile)
//     refuses the narrow result and reports ok=false -- meaning the caller
//     falls back to "./..." -- unless every changed file is accounted for
//     by a selected check.

// wholeSuiteSelection routes a stage's already-decided whole-suite command
// through testselection.Select so the decision is recorded the same way a
// narrowed one would be, even though it always resolves back to the exact
// arguments it was given (see the file doc comment for repetition,
// non-functional, and mutation). The request has no candidate list to
// exceed the selection bounds and no changed-file input to reject, so
// Select cannot fail against it; the error path exists only to fail toward
// running everything if that assumption is ever proven wrong.
func wholeSuiteSelection(arguments []string) ([]string, testselection.Result) {
	command := testselection.Command{
		Executable: "go", Arguments: arguments, Cost: testselection.CostBroad,
	}
	selection, err := testselection.Select(testselection.Request{
		RepositoryChecks:       []testselection.Command{command},
		ProtectedChange:        true,
		RepositoryWideFeasible: true,
	})
	if err != nil || len(selection.Checks) != 1 {
		return arguments, testselection.Result{}
	}
	return selection.Checks[0].Command.Arguments, selection
}

// narrowTestSelection resolves the package scope verification and coverage
// should test instead of "./...". It reports ok=false -- meaning the
// caller must fall back to the whole suite -- whenever narrowing cannot be
// trusted: the module path could not be read, there is nothing changed, or
// (PIPE-126's safety property, tested directly in
// stage_test_selection_test.go) the resulting selection does not account
// for every changed file. packages is always empty when ok is false, so a
// caller only needs to branch on len(packages) == 0 to fall back safely.
func narrowTestSelection(worktree string, files []string) (packages []string, ok bool) {
	if len(files) == 0 {
		return nil, false
	}
	changed, resolved, mapped := changedFilePackageScope(worktree, files)
	if !mapped || len(resolved) == 0 {
		return nil, false
	}
	command := testselection.Command{
		Executable: "go", Arguments: resolved, Cost: testselection.CostPackage,
	}
	mappings := make([]testselection.FileMapping, 0, len(changed))
	for _, file := range changed {
		mappings = append(mappings, testselection.FileMapping{
			ChangedPath: file.Path, Command: command,
		})
	}
	result, err := testselection.Select(testselection.Request{
		ChangedFiles: changed, FileMappings: mappings,
	})
	if err != nil || !selectionCoversEveryChangedFile(changed, result) {
		return nil, false
	}
	return resolved, true
}

// changedFilePackageScope resolves each file's module-qualified import path
// -- used both as testselection's ChangedFile.Package identity and as the
// literal `go test` package argument -- and the deduplicated, sorted set of
// distinct packages among them. mapped is false when the module path could
// not be read (no go.mod, or an unparseable one), which the caller must
// treat as "cannot be trusted to narrow", never as "narrow to nothing".
func changedFilePackageScope(
	worktree string, files []string,
) (changed []testselection.ChangedFile, packages []string, mapped bool) {
	module := modulePathOf(worktree)
	if module == "" {
		return nil, nil, false
	}
	seen := make(map[string]bool, len(files))
	for _, file := range files {
		slashed := filepath.ToSlash(file)
		importPath := packageImportPath(module, slashed)
		changed = append(changed, testselection.ChangedFile{Path: slashed, Package: importPath})
		if !seen[importPath] {
			seen[importPath] = true
			packages = append(packages, importPath)
		}
	}
	sort.Strings(packages)
	return changed, packages, true
}

// packageImportPath derives a file's package import path from the module
// path and the file's slash-separated, worktree-relative directory. This is
// the ordinary Go convention (module path + directory), not a resolution
// through go/build or `go list`: it is deliberately the same convention
// producedGoFiles and attribution already report paths in, so no separate
// lookup can disagree with the file list this function is given.
func packageImportPath(module, slashedFile string) string {
	directory := path.Dir(slashedFile)
	if directory == "." || directory == "" {
		return module
	}
	return module + "/" + directory
}

// selectionCoversEveryChangedFile is PIPE-126's safety property: a
// selection that would drop a test covering a changed line must never be
// used silently. It re-derives the union of every selected check's
// CoveredChangedFiles and compares it against the input file set exactly;
// any changed file testselection did not attribute to a selected check
// means the narrow scope cannot be trusted, and the caller must widen to
// the whole suite instead of testing a partial package list.
func selectionCoversEveryChangedFile(
	changed []testselection.ChangedFile, result testselection.Result,
) bool {
	if len(changed) == 0 {
		return false
	}
	covered := make(map[string]bool, len(changed))
	for _, check := range result.Checks {
		for _, file := range check.CoveredChangedFiles {
			covered[file] = true
		}
	}
	for _, file := range changed {
		if !covered[file.Path] {
			return false
		}
	}
	return true
}
