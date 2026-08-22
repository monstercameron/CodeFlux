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
)

// checkChangedLineCoverage is StageChangedLineCoverage's performer
// (PIPE-039a).
func checkChangedLineCoverage(
	ctx context.Context, worktree string, attribution changeAttribution,
) stageOutcome {
	outcome := checkFunctionCoverage(ctx, worktree, attribution)
	if outcome.Evidence == nil {
		outcome.Evidence = map[string]any{}
	}
	outcome.Evidence["delegated_to"] = "checkFunctionCoverage (StagePathCoverage, PIPE-115)"
	return outcome
}
