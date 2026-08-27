// Package coordinator: PIPE-039a is a different claim from PIPE-039's own.
//
// The regression stage (pipe039_regression.go) asks whether the pre-existing
// suite still passes at the produced revision. That is a claim about the
// SUITE'S OUTCOME, and it is silent about coverage: a change nothing
// exercises passes the suite trivially, because the suite never reaches it.
// This file states the other claim -- every line this run changed is
// actually executed by a test that runs it -- and it fails a changed line
// sitting in an untested branch even while the surrounding package's overall
// coverage is high, because a high aggregate is exactly what can hide the
// one line nothing runs.
//
// It deliberately does not build a second changed-line coverage
// measurement. checkFunctionCoverage (StagePathCoverage's own performer,
// agent_stage_unit_verification.go, PIPE-115) already computes this from a
// real `go test -coverprofile` run, scoped through narrowTestSelection
// (stage_test_selection.go, PIPE-126) -- which refuses to narrow at all
// unless selectionCoversEveryChangedFile holds for every changed file, so a
// narrowed run can never silently drop a test covering a changed line. This
// stage's reason to exist is where it sits, not a different way of
// measuring: it is the "Fit With What Already Exists" boundary's own named
// claim about the produced revision, evaluated a second time there rather
// than only during construction, and recorded under its own stage rather
// than folded into StagePathCoverage's row.
package coordinator

import (
	"context"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"sort"
	"strings"

	"codeflux.dev/codeflux/internal/pipeline"
)

// The provenances a changed line can be excluded from the coverage
// measurement for. linesNoTestCanExecute merges all of them into one untyped
// line set, and the shared verdict sentence then calls every one of them a
// "process-boundary line" -- which is true of exactly one of the three.
//
// A reader of that verdict cannot tell a line the LANGUAGE excludes from a
// line THE RUN ITSELF asked to be excused, and for a gate that otherwise
// fails on a single uncovered line those are very different facts to be
// told. The reasons below are what stage 62 records beside the count
// (PIPE-163j).
const (
	// changedLineExclusionDirective is a line the run declared unreachable
	// with a `//codeflux:unreachable <reason>` marker that
	// proveUnreachableStatementNear then established. The run asked for this
	// one; the other two it did not.
	changedLineExclusionDirective = "run-declared-unreachable-directive"
	// changedLineExclusionMainBody is a line inside main's body. No Go test
	// can call main, so no test can execute it.
	changedLineExclusionMainBody = "main-body-no-test-can-call-it"
	// changedLineExclusionProcessTerminating is a line inside a block that
	// ends the process. This one, and only this one, is the process boundary
	// the shared verdict sentence names.
	changedLineExclusionProcessTerminating = "process-terminating-block"
	// changedLineExclusionUnclassified is the residual. It must be empty:
	// every line linesNoTestCanExecute excludes comes from one of the three
	// above, so a non-zero count here means the exemption set grew a fourth
	// source and this classification did not follow it. Reported rather than
	// folded into a neighbouring reason, so the drift is visible instead of
	// mislabelled -- the same rule "we did not look" and "there was nothing
	// there" are kept apart by everywhere else in this gate.
	changedLineExclusionUnclassified = "unclassified"
)

// checkChangedLineCoverage is StageChangedLineCoverage's performer
// (PIPE-039a).
//
// Interface (PIPE-163l/PIPE-163j).
//
// Population: identical to StagePathCoverage's, by delegation rather than by
// agreement -- the same changeAttribution, evaluated by the same
// checkFunctionCoverage, so the changed-line population, the coverable
// classification, and the exclusion rules are one definition and cannot
// drift into the two-population defect. What this stage adds is annotation
// of that measurement, never a second one: it classifies the excluded lines
// the delegate already found and reports the unadjusted percentage beside
// the adjusted one it already computed. Consumed upstream facts:
// attribution.Ranges, and the delegate's own evidence. Produced states: held,
// broke, and the delegate's three typed empty-population skips, all passed
// through unchanged. Evidence added here: changed_line_exclusions,
// changed_line_exclusions_by_reason, changed_line_coverage_percent_raw,
// delegated_to, and the PIPE-164 claims_measured/claims_unmeasured pair that
// names the excluded lines as the unmeasured half of a "100%" verdict.
//
// Adjacent-stage invariants, pinned in pipe163j_interface_test.go: the two
// stages' verdicts agree field for field (the existing delegation test), and
// they diverge on two axes a reader must not assume away -- stage 25 reaches
// its verdict through PIPE-060's SHARED instrumented run in the live flow
// (checkFunctionCoverageFromRun) while this stage runs its own narrowed
// profile, and stage 25 is demoted to advisory under essential-only
// refinement while this stage stays blocking.
func checkChangedLineCoverage(
	ctx context.Context, worktree string, attribution changeAttribution,
) stageOutcome {
	outcome := checkFunctionCoverage(ctx, worktree, attribution)
	if outcome.Evidence == nil {
		outcome.Evidence = map[string]any{}
	}
	outcome.Evidence["delegated_to"] = "checkFunctionCoverage (StagePathCoverage, PIPE-115)"
	annotateChangedLineExclusions(worktree, attribution, outcome.Evidence)
	return outcome
}

// annotateChangedLineExclusions records why each excluded changed line was
// excluded, and the coverage percentage over the denominator those
// exclusions shrank.
//
// It classifies the lines the delegate ALREADY EXCLUDED rather than deciding
// which lines to exclude: unreachable_by_any_test is the authority, and a
// location this cannot attribute to one of the three sources is reported as
// unclassified rather than assigned to the nearest one. That ordering is
// what keeps this an annotation of one measurement instead of a second
// opinion about it.
func annotateChangedLineExclusions(
	worktree string, attribution changeAttribution, evidence map[string]any,
) {
	excluded, _ := evidence["unreachable_by_any_test"].([]string)
	if len(excluded) > 0 {
		directives, mainBodies, terminating := changedLineExclusionSources(worktree, attribution)
		entries := make([]map[string]string, 0, len(excluded))
		counts := map[string]int{}
		for _, location := range excluded {
			reason := classifyChangedLineExclusion(
				location, directives, mainBodies, terminating)
			counts[reason]++
			entries = append(entries, map[string]string{
				"location": location, "reason": reason,
			})
		}
		evidence["changed_line_exclusions"] = entries
		evidence["changed_line_exclusions_by_reason"] = counts

		// THE EXCLUDED LINES ARE THE UNMEASURED HALF OF THIS VERDICT, and
		// PIPE-164's StageClaims is where that belongs: "100% of the
		// coverable lines execute" is a complete-sounding sentence whose
		// denominator these lines were removed from. Naming them as
		// claims_unmeasured puts the gap in the same shape every other stage
		// discloses one in, instead of leaving a reader to notice a second
		// number further down the map.
		unmeasured := make([]string, 0, len(counts))
		for _, reason := range sortedExclusionReasons(counts) {
			unmeasured = append(unmeasured, fmt.Sprintf(
				"%d changed line(s) excluded: %s", counts[reason], reason))
		}
		claims := pipeline.StageEvidence{Claims: &pipeline.StageClaims{
			Measured: []string{
				"every changed line the coverage profile instrumented and no " +
					"exclusion removed",
			},
			Unmeasured: unmeasured,
		}}
		for key, value := range claims.Flatten() {
			evidence[key] = value
		}
	}

	// BOTH PERCENTAGES, BECAUSE THE ADJUSTED ONE MOVES WHEN THE EXCLUSION SET
	// GROWS. The adjusted figure is the right number to gate on -- a line no
	// test can execute is not a coverage gap -- and it is the wrong number to
	// be told alone, because a reader watching it cannot see the denominator
	// shrink underneath it. The raw figure is over every instrumented changed
	// line, exclusions included.
	coverable, hasCoverable := evidence["changed_coverable_lines"].(int)
	covered, hasCovered := evidence["changed_covered_lines"].(int)
	if !hasCoverable || !hasCovered {
		return
	}
	if total := coverable + len(excluded); total > 0 {
		evidence["changed_line_coverage_percent_raw"] =
			float64(covered) / float64(total) * 100
	}
}

// sortedExclusionReasons orders the reason keys so the claims a run records
// are stable between runs over the same tree.
func sortedExclusionReasons(counts map[string]int) []string {
	reasons := make([]string, 0, len(counts))
	for reason := range counts {
		reasons = append(reasons, reason)
	}
	sort.Strings(reasons)
	return reasons
}

// classifyChangedLineExclusion names the source that excluded one
// "file:line" location. Directive first: a run's own declaration is the fact
// worth surfacing even when the line would also have been excluded anyway,
// because it is the only one of the three the run chose.
func classifyChangedLineExclusion(
	location string, directives, mainBodies, terminating map[string]map[int]bool,
) string {
	separator := strings.LastIndex(location, ":")
	if separator < 0 {
		return changedLineExclusionUnclassified
	}
	file := location[:separator]
	line := 0
	if _, err := fmt.Sscanf(location[separator+1:], "%d", &line); err != nil {
		return changedLineExclusionUnclassified
	}
	switch {
	case directives[file][line]:
		return changedLineExclusionDirective
	case mainBodies[file][line]:
		return changedLineExclusionMainBody
	case terminating[file][line]:
		return changedLineExclusionProcessTerminating
	}
	return changedLineExclusionUnclassified
}

// changedLineExclusionSources computes each exemption source separately over
// the same files linesNoTestCanExecute reads.
//
// The directive source reuses markUnreachableDirectives itself, so the
// proof-gated half cannot disagree with the delegate's. The other two repeat
// the walk linesNoTestCanExecute performs, which is the drift this file
// cannot design away from outside that function -- so the unclassified
// bucket exists to make the drift observable the moment it happens, and
// pipe163j_interface_test.go asserts the three sources partition the
// delegate's own exclusion set exactly.
func changedLineExclusionSources(
	worktree string, attribution changeAttribution,
) (directives, mainBodies, terminating map[string]map[int]bool) {
	directives = map[string]map[int]bool{}
	mainBodies = map[string]map[int]bool{}
	terminating = map[string]map[int]bool{}
	fileSet := token.NewFileSet()
	files := make([]string, 0, len(attribution.Ranges))
	for file := range attribution.Ranges {
		files = append(files, file)
	}
	sort.Strings(files)
	for _, file := range files {
		if !strings.HasSuffix(file, ".go") {
			continue
		}
		tree, err := parser.ParseFile(
			fileSet, filepath.Join(worktree, filepath.FromSlash(file)), nil,
			parser.ParseComments|parser.SkipObjectResolution)
		if err != nil {
			continue
		}
		markUnreachableDirectives(directives, file, fileSet, tree)
		for _, declaration := range tree.Decls {
			function, isFunction := declaration.(*ast.FuncDecl)
			if !isFunction || function.Body == nil {
				continue
			}
			if function.Recv == nil && function.Name != nil &&
				function.Name.Name == "main" {
				markLines(mainBodies, file,
					fileSet.Position(function.Body.Lbrace).Line,
					fileSet.Position(function.Body.End()).Line)
				continue
			}
			ast.Inspect(function.Body, func(node ast.Node) bool {
				block, isBlock := node.(*ast.BlockStmt)
				if !isBlock || !blockTerminatesProcess(block) {
					return true
				}
				if len(block.List) == 0 {
					return false
				}
				markLines(terminating, file,
					fileSet.Position(block.Lbrace).Line+1,
					fileSet.Position(block.End()).Line)
				return false
			})
		}
	}
	return directives, mainBodies, terminating
}
