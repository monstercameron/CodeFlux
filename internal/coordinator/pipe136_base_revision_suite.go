// Package coordinator: PIPE-136 captures the base revision's suite result
// before a run starts, so PIPE-119's regression oracle
// (pipeline.JudgePreChangeSuiteUnchanged, internal/pipeline/pre_change_suite_oracle.go)
// has something to compare against rather than asserting that nothing broke.
//
// Without this, "did the pre-existing suite already pass" can only be
// answered after this run has already mutated the worktree -- at which
// point the question can no longer be asked of the base revision at all,
// only of whatever the run turned it into. That package's own doc comment
// names this file directly: "This is the seam PIPE-136 has to fill on the
// base side... Nothing in this file executes a suite, shells out, or reads
// a worktree." This file is the other half: it does exactly those three
// things, and produces nothing but the pipeline.PreChangeSuiteResult value
// that package already knows how to compare.
//
// CaptureBaseRevisionSuiteResult is the public seam PIPE-119/PIPE-120 use as
// their base-side oracle: run it once, before any change, bound to the
// exact revision it ran at. MEM-010 extracts the result this produces as a
// workspace fact bound to that revision.
package coordinator

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"sort"
	"strings"
	"time"

	"codeflux.dev/codeflux/internal/pipeline"
)

// ErrBaseRevisionWorktreeMutated is returned when a caller asks to capture,
// or later relies on, a base-revision suite result against a worktree that
// does not (or no longer) matches the revision the result is bound to.
//
// One error covers both directions on purpose: capturing too late --
// expectedRevision no longer matches HEAD, or the tree carries uncommitted
// change on top of it -- and relying on a stale capture later are the same
// mistake wearing two hats. Both use a worktree's CURRENT state to answer a
// question about a revision it is no longer purely at.
var ErrBaseRevisionWorktreeMutated = errors.New(
	"the worktree does not match the base revision this result is bound to")

// baseRevisionSuiteTimeout bounds each of the build and test steps below.
// Sixty seconds, matching the non-functional baseline's original fixed
// budget (PIPE-013): the same generous fixed number is exactly what a
// one-time capture needs, since by definition there is no prior baseline yet
// to size it against.
const baseRevisionSuiteTimeout = 60 * time.Second

// CaptureBaseRevisionSuiteResult runs the pre-existing suite in worktree and
// returns the pipeline.PreChangeSuiteResult PIPE-119's regression oracle
// compares against, bound to expectedRevision -- checked against what the
// worktree actually reports, never merely assumed.
//
// It must be called before this run makes any change, and that is enforced
// rather than requested: capture refuses with ErrBaseRevisionWorktreeMutated
// when the worktree is not exactly at expectedRevision (a commit has
// already landed since the caller resolved it -- capture happened after a
// mutation, not before) or carries any uncommitted change on top of it
// (`git status --porcelain` is not empty). Either would silently bind "the
// base revision's" result to code the base revision never had.
//
// The build and test steps are kept separate rather than inferred from one
// `go test -json` run: a package that fails to build produces no per-test
// JSON events at all for that package, and inferring BuildFailed from their
// absence is exactly the kind of silent, unstated inference this project's
// checks are built to avoid. `go build ./...` answers BuildFailed on its
// own; `go test -json ./...` runs only once that succeeds, and only to name
// which tests failed.
func CaptureBaseRevisionSuiteResult(
	ctx context.Context, worktree, expectedRevision string, runner verificationStageRunner,
) (pipeline.PreChangeSuiteResult, error) {
	expectedRevision = strings.TrimSpace(expectedRevision)
	if expectedRevision == "" {
		return pipeline.PreChangeSuiteResult{}, fmt.Errorf(
			"%w: no base revision was given to bind the capture to",
			ErrBaseRevisionWorktreeMutated)
	}
	if err := verifyWorktreeExactlyAtRevision(ctx, worktree, expectedRevision); err != nil {
		return pipeline.PreChangeSuiteResult{}, err
	}

	_, buildSucceeded, buildTimedOut, buildErr := runner(ctx, worktree,
		"base-revision-suite-build", []string{"build", "./..."}, baseRevisionSuiteTimeout)
	if buildTimedOut {
		return pipeline.PreChangeSuiteResult{}, fmt.Errorf(
			"the base-revision build exceeded %s at %s",
			baseRevisionSuiteTimeout, expectedRevision)
	}
	if buildErr != nil {
		return pipeline.PreChangeSuiteResult{}, fmt.Errorf(
			"running the base-revision build at %s: %w", expectedRevision, buildErr)
	}
	if !buildSucceeded {
		result := pipeline.PreChangeSuiteResult{Revision: expectedRevision, BuildFailed: true}
		if err := result.Validate(); err != nil {
			return pipeline.PreChangeSuiteResult{}, fmt.Errorf(
				"captured an invalid base-revision result: %w", err)
		}
		return result, nil
	}

	output, _, testTimedOut, testErr := runner(ctx, worktree,
		"base-revision-suite-test", []string{"test", "-json", "./..."}, baseRevisionSuiteTimeout)
	if testTimedOut {
		return pipeline.PreChangeSuiteResult{}, fmt.Errorf(
			"the base-revision suite exceeded %s at %s",
			baseRevisionSuiteTimeout, expectedRevision)
	}
	if testErr != nil {
		return pipeline.PreChangeSuiteResult{}, fmt.Errorf(
			"running the base-revision suite at %s: %w", expectedRevision, testErr)
	}
	// A failing test is not a capture error -- `go test` exits non-zero for
	// exactly that reason, and a base revision with a pre-existing failure
	// is a legitimate, informative result PIPE-119's oracle needs to see,
	// not something to be treated as this function having gone wrong.
	result := pipeline.PreChangeSuiteResult{
		Revision: expectedRevision, Failing: failingTestsFromGoTestJSON(output),
	}
	if err := result.Validate(); err != nil {
		return pipeline.PreChangeSuiteResult{}, fmt.Errorf(
			"captured an invalid base-revision result: %w", err)
	}
	return result, nil
}

// BaseRevisionResultStillBoundTo reports whether result still describes
// worktree's current state: the same revision, with nothing uncommitted on
// top of it.
//
// This is the seam PIPE-039's regression stage calls before trusting a
// previously captured result as this run's base-side oracle: a result
// captured for one revision must never be silently reused for another once
// the run has advanced the worktree past it. Refusal returns
// ErrBaseRevisionWorktreeMutated, matching Capture's own refusal, because
// both name the same fact -- the worktree and the bound revision disagree.
// A free function rather than a method: pipeline.PreChangeSuiteResult is
// declared in another package, and Go does not allow attaching a method to
// a type this package does not own.
func BaseRevisionResultStillBoundTo(
	ctx context.Context, worktree string, result pipeline.PreChangeSuiteResult,
) error {
	revision := strings.TrimSpace(result.Revision)
	if revision == "" {
		return fmt.Errorf("%w: the result carries no bound revision",
			ErrBaseRevisionWorktreeMutated)
	}
	return verifyWorktreeExactlyAtRevision(ctx, worktree, revision)
}

// goTestJSONEvent is the subset of `go test -json`'s per-line event schema
// this file reads. Unrecognized fields are ignored by encoding/json by
// default, so a future Go version adding fields to the real schema does not
// break this.
type goTestJSONEvent struct {
	Action  string `json:"Action"`
	Package string `json:"Package"`
	Test    string `json:"Test"`
}

// failingTestsFromGoTestJSON extracts the exact set of failing test
// identifiers from `go test -json` output, formatted "package.Test" to
// match PreChangeSuiteResult.Failing's documented convention.
//
// Only events with a non-empty Test field count: a package-level "fail"
// event with no Test field is the package's own rollup (or, if the build
// step above had failed, would have meant no tests ran there at all) and
// names no specific test to report -- counting it would either double-count
// a failure already named by its own per-test event or fabricate a test
// name that does not exist.
func failingTestsFromGoTestJSON(output string) []string {
	seen := map[string]bool{}
	for _, line := range strings.Split(output, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		var event goTestJSONEvent
		// A line that is not valid JSON is stray output interleaved with the
		// JSON stream (a panic's raw stack trace, for example) rather than an
		// event, and is skipped rather than treated as a parse failure --
		// this function reports what it CAN identify, not an all-or-nothing
		// parse.
		if err := json.Unmarshal([]byte(line), &event); err != nil {
			continue
		}
		if event.Action != "fail" || event.Test == "" {
			continue
		}
		seen[event.Package+"."+event.Test] = true
	}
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

// verifyWorktreeExactlyAtRevision refuses with ErrBaseRevisionWorktreeMutated
// unless worktree's HEAD is exactly expectedRevision and nothing is
// uncommitted on top of it.
func verifyWorktreeExactlyAtRevision(ctx context.Context, worktree, expectedRevision string) error {
	actual, err := gitHeadRevision(ctx, worktree)
	if err != nil {
		return fmt.Errorf("resolving the worktree's revision: %w", err)
	}
	if actual != expectedRevision {
		return fmt.Errorf(
			"%w: worktree is at %s, expected %s",
			ErrBaseRevisionWorktreeMutated, actual, expectedRevision)
	}
	dirty, err := gitWorktreeDirty(ctx, worktree)
	if err != nil {
		return fmt.Errorf("checking the worktree's status: %w", err)
	}
	if dirty {
		return fmt.Errorf(
			"%w: worktree has uncommitted changes on top of %s",
			ErrBaseRevisionWorktreeMutated, expectedRevision)
	}
	return nil
}

func gitHeadRevision(ctx context.Context, worktree string) (string, error) {
	command := exec.CommandContext(ctx, "git", "rev-parse", "HEAD")
	command.Dir = worktree
	output, err := command.CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("git rev-parse HEAD: %s", strings.TrimSpace(string(output)))
	}
	return strings.TrimSpace(string(output)), nil
}

func gitWorktreeDirty(ctx context.Context, worktree string) (bool, error) {
	command := exec.CommandContext(ctx, "git", "status", "--porcelain")
	command.Dir = worktree
	output, err := command.CombinedOutput()
	if err != nil {
		return false, fmt.Errorf("git status --porcelain: %s", strings.TrimSpace(string(output)))
	}
	return strings.TrimSpace(string(output)) != "", nil
}
