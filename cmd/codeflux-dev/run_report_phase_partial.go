package main

import (
	"errors"
	"fmt"
	"io"
	"sort"
	"strings"
)

// runReportPlanningPhasePartial is one planning phase turn's hostile-
// reviewable partial report (PIPE-139cu). PIPE-139cu asks the hierarchical
// planner to be validated "one real planning boundary at a time," with "a
// partial report after each phase" submitted to independent hostile review
// before the next DAG node is released. Waiting for the whole run report
// (PIPE-139cn) is not an option at that point in the workflow: the run is
// still in progress, most phases have not happened yet, and the reviewer
// needs to act on exactly one phase's turn the moment it lands.
//
// A partial report a hostile reviewer cannot act on is exactly as useless as
// no report: PIPE-139cu's own ticket text says a report "missing the phase's
// own inputs, its accepted claims, and its outstanding obligations cannot be
// reviewed." This type and buildRunReportPlanningPhasePartial exist to make
// that completeness mechanically checkable rather than a matter of the
// reviewer noticing an omission, the same way runReportData's own assembly
// refuses a run report missing a required part (PIPE-139cn).
type runReportPlanningPhasePartial struct {
	Turn runReportPlanningTurn
	// OutstandingFindings is every confirmed finding raised against this
	// turn's review that no resolution has yet cleared. An empty slice is a
	// determined "no complaints outstanding," not the same thing as an
	// unknown obligation set -- the render path says so explicitly, so a
	// reviewer never reads silence as an omission.
	OutstandingFindings []runReportPlanningFinding
}

// buildRunReportPlanningPhasePartial assembles one phase turn's partial
// report from already-loaded run-report data (see loadRunReportData). It
// refuses -- naming exactly what is missing -- rather than returning a
// partial report a hostile reviewer could not act on.
//
// Three things must be independently determinable for the report to be
// reviewable at all:
//
//  1. The phase's own inputs: which dispatch this turn was, and the exact
//     retained prompt (live-provider or replay) it was dispatched with.
//     Without both, a reviewer cannot tell what the phase actually saw.
//  2. The phase's accepted claims: an accepted turn must carry the frontier
//     revision it advanced to, or there is nothing a review could have
//     cleared.
//  3. The phase's outstanding obligations: the exact, determinable set of
//     confirmed findings against this turn that no resolution has cleared.
//     Having open obligations is not a refusal condition -- surfacing them
//     is the entire point of a partial report -- but the set itself must be
//     computable from retained, graph-consistent data, or the report cannot
//     claim completeness either way.
func buildRunReportPlanningPhasePartial(data runReportData, turnID string) (runReportPlanningPhasePartial, error) {
	trimmed := strings.TrimSpace(turnID)
	if trimmed == "" {
		return runReportPlanningPhasePartial{}, errors.New(
			"planning phase partial report refused: no turn identity was requested")
	}
	var turn *runReportPlanningTurn
	for index := range data.PlanningTurns {
		if data.PlanningTurns[index].ID == trimmed {
			turn = &data.PlanningTurns[index]
			break
		}
	}
	if turn == nil {
		return runReportPlanningPhasePartial{}, fmt.Errorf(
			"planning phase partial report refused: turn %q is not retained in this run's planning journal",
			trimmed)
	}
	if strings.TrimSpace(turn.DispatchKey) == "" {
		return runReportPlanningPhasePartial{}, fmt.Errorf(
			"planning phase partial report refused: turn %q has no retained dispatch key (phase inputs unknown)",
			trimmed)
	}
	if strings.TrimSpace(turn.PromptSHA) == "" && strings.TrimSpace(turn.ReplayPromptSHA) == "" {
		return runReportPlanningPhasePartial{}, fmt.Errorf(
			"planning phase partial report refused: turn %q retains no provider or replay prompt digest (phase inputs unknown)",
			trimmed)
	}
	if turn.State == "accepted" && turn.AcceptedRevision == 0 {
		return runReportPlanningPhasePartial{}, fmt.Errorf(
			"planning phase partial report refused: turn %q is accepted but retains no accepted frontier revision (accepted claims unknown)",
			trimmed)
	}
	outstanding, err := outstandingPlanningFindingsForTurn(data, *turn)
	if err != nil {
		return runReportPlanningPhasePartial{}, err
	}
	return runReportPlanningPhasePartial{Turn: *turn, OutstandingFindings: outstanding}, nil
}

// outstandingPlanningFindingsForTurn returns every confirmed finding raised
// against turn's own review that no retained resolution has yet cleared,
// ordered by finding ID for a deterministic report. A finding is cleared
// once a resolution names its review at a frontier revision at or beyond the
// finding's own frontier revision (PIPE-139dg's "confirmed findings block
// dependent successors" disposition, closed by PIPE-139dh's resolution
// linkage) -- matching the same graph-scoped linkage
// validateRunReportPlanningLinks already enforces for the full run report.
func outstandingPlanningFindingsForTurn(
	data runReportData, turn runReportPlanningTurn,
) ([]runReportPlanningFinding, error) {
	resolvedThrough := map[string]uint64{}
	for _, resolution := range data.PlanningResolutions {
		if resolution.GraphID != turn.GraphID {
			continue
		}
		if existing, ok := resolvedThrough[resolution.ReviewID]; !ok || resolution.ResolvedFrontierRevision > existing {
			resolvedThrough[resolution.ReviewID] = resolution.ResolvedFrontierRevision
		}
	}
	var outstanding []runReportPlanningFinding
	for _, finding := range data.PlanningFindings {
		if finding.TurnID != turn.ID {
			continue
		}
		if finding.GraphID != turn.GraphID {
			return nil, fmt.Errorf(
				"planning phase partial report refused: finding %q crosses graph boundary from turn %q",
				finding.FindingID, turn.ID)
		}
		if finding.Disposition != "confirmed" {
			continue
		}
		if resolvedAt, ok := resolvedThrough[finding.ReviewID]; ok && resolvedAt >= finding.FrontierRevision {
			continue
		}
		outstanding = append(outstanding, finding)
	}
	sort.Slice(outstanding, func(i, j int) bool {
		return outstanding[i].FindingID < outstanding[j].FindingID
	})
	return outstanding, nil
}

// writeRunReportPlanningPhasePartial renders one phase turn's partial
// report in the same explicit, nothing-implied style writeRunReport uses:
// every section prints even when empty, so an empty section reads as a
// determined fact rather than an omission a reviewer might mistake for
// "not checked."
func writeRunReportPlanningPhasePartial(output io.Writer, partial runReportPlanningPhasePartial) error {
	turn := partial.Turn
	if _, err := fmt.Fprintf(output,
		"PLANNING PHASE PARTIAL REPORT: turn=%s phase=%s subject=%s state=%s\n",
		turn.ID, turn.Phase, turn.Subject, turn.State,
	); err != nil {
		return err
	}
	if _, err := fmt.Fprintf(output, "INPUTS CONSUMED\n"); err != nil {
		return err
	}
	if _, err := fmt.Fprintf(output,
		"  predecessor revision: %d\n  dispatch key: %s\n  route basis: %s\n  provider prompt sha256: %s\n  replay prompt sha256: %s\n",
		turn.PredecessorRevision, turn.DispatchKey, valueOrDash(turn.RouteBasis),
		valueOrDash(turn.PromptSHA), valueOrDash(turn.ReplayPromptSHA),
	); err != nil {
		return err
	}
	if _, err := fmt.Fprintf(output, "ACCEPTED CLAIMS\n"); err != nil {
		return err
	}
	if turn.State == "accepted" {
		if _, err := fmt.Fprintf(output,
			"  accepted frontier revision: %d\n  decode result: %s\n  semantic result: %s\n  reply sha256: %s\n",
			turn.AcceptedRevision, valueOrDash(turn.DecodeResult), valueOrDash(turn.SemanticResult),
			valueOrDash(turn.ReplySHA),
		); err != nil {
			return err
		}
	} else if _, err := fmt.Fprintf(output, "  (none: turn state is %s, not accepted)\n", turn.State); err != nil {
		return err
	}
	if _, err := fmt.Fprintf(output, "OUTSTANDING OBLIGATIONS\n"); err != nil {
		return err
	}
	if len(partial.OutstandingFindings) == 0 {
		if _, err := fmt.Fprintf(output, "  (none outstanding)\n"); err != nil {
			return err
		}
		return nil
	}
	for _, finding := range partial.OutstandingFindings {
		if _, err := fmt.Fprintf(output,
			"  FINDING %s (%s) span=%s invariant=%s counterexample=%s regression=%s\n",
			finding.FindingID, finding.Severity, finding.Span, finding.Invariant,
			finding.Counterexample, finding.Regression,
		); err != nil {
			return err
		}
	}
	return nil
}
