package coordinator

import (
	"context"
	"slices"
	"strings"

	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/planning"
	"codeflux.dev/codeflux/internal/storage"
)

// Recovering the abandoned cascade's file layout (PIPE-149j).
//
// THE GAP THIS CLOSES. When the cascade is abandoned — a repair epoch stalls,
// the wall clock fires, a reviewer is unavailable — PIPE-149b sends the run to
// the requirement planner so code still gets generated. But that planner's
// layout for a requirement that names no files is hardcoded:
//
//	cmd/generated/main.go
//	cmd/generated/main_test.go
//
// One package. Rungs 151 and up deliberately name no files and demand at least
// four packages with one pure, so every degraded run fails the structural
// check BY CONSTRUCTION, before a single line of generated code is judged.
// Passes 2, 3, 14 and 17 on 2026-08-22 all wrote compiling code into that
// two-file layout and all failed the same way.
//
// Meanwhile the abandoned cascade usually got far enough to know better. From
// pass 5 onward the frontier reliably carries an ACCEPTED execution
// decomposition — pass 1's declared domain/account.go, store/store.go,
// store/migrations/001_init.sql, web/handler.go, app/run.go and main.go with
// their tests, which is exactly the five-package, one-pure layout the rung
// judges. Throwing that away on degradation was the single decision that made
// "degrades to a fail" the only possible outcome.
//
// So: when the cascade is abandoned, its accepted execution units' paths are
// recovered from the retained graph and handed to the requirement planner's
// own step builder. The operator's framing is exact here — the gate machinery
// stalling must not cost the run the plan. Nothing else changes: the plan is
// still the requirement planner's (and is reported as such), the hostile
// review's verdict is untouched, and the acceptance oracle and every delivery
// stage judge the result exactly as before.
//
// WHAT THIS IS NOT. It is not a promotion. The compiled-plan handoff still
// requires a cleared review and is not fabricated (the storage layer enforces
// reviewer independence in SQL, and forging it was attempted and reverted as
// PIPE-149y). Only the FILE LIST survives the abandonment — the part of the
// plan a structural check can be failed by, and the part the coding loop can
// carry without any planning authority attached.

// executionLayoutFromGraph reads the file layout the graph's accepted
// execution decomposition declares: every accepted execution node's path, in
// declaration order, deduplicated.
//
// Only accepted nodes contribute. A proposed or invalidated unit is a layout
// the cascade did not commit to, and recovering it would build files no
// accepted plan ever named.
func executionLayoutFromGraph(graph planning.Graph) []string {
	type unit struct {
		order uint32
		path  string
	}
	units := make([]unit, 0, len(graph.Nodes))
	for _, node := range graph.Nodes {
		if node.Phase != planning.PhaseExecution || node.State != planning.NodeAccepted ||
			node.Execution == nil {
			continue
		}
		path := strings.TrimSpace(node.Execution.Path)
		// PIPE-151bw: the model may plan go.mod/go.sum or documentation
		// units; the coordinator owns workspace scaffolding, and
		// materializePlannedLayout refuses non-Go paths — run 9 CRASHED on
		// a recovered layout carrying "go.mod" ("returned without recording
		// an ending"). Only canonical Go source survives recovery.
		if path == "" || !strings.HasSuffix(path, ".go") {
			continue
		}
		units = append(units, unit{order: node.Execution.Order, path: path})
	}
	// PIPE-151bx: a layout that carries BOTH a root main.go and a cmd/*
	// entrypoint invites a stub — rung 157's converged tree shipped a dead
	// `func main() {}` at the root because the recovered layout planned
	// both, and later attempts rebuilt steps from existing files so the
	// plan-completion stub check never re-fired. One program, one
	// entrypoint: when any nested main.go is planned, the root one is
	// dropped.
	nestedMain := false
	for _, candidate := range units {
		if candidate.path != "main.go" && strings.HasSuffix(candidate.path, "/main.go") {
			nestedMain = true
			break
		}
	}
	if nestedMain {
		pruned := units[:0]
		for _, candidate := range units {
			if candidate.path == "main.go" {
				continue
			}
			pruned = append(pruned, candidate)
		}
		units = pruned
	}
	slices.SortStableFunc(units, func(a, b unit) int {
		if a.order != b.order {
			if a.order < b.order {
				return -1
			}
			return 1
		}
		return strings.Compare(a.path, b.path)
	})
	layout := make([]string, 0, len(units))
	seen := map[string]bool{}
	for _, entry := range units {
		key := strings.ToLower(entry.path)
		if seen[key] {
			continue
		}
		seen[key] = true
		layout = append(layout, entry.path)
	}
	return layout
}

// recoverAbandonedCascadeLayout loads the abandoned frontier and reads its
// layout. It returns nil whenever there is nothing better than the default —
// no retained graph, or a graph whose cascade never reached an accepted
// execution decomposition — so the caller's fallback stays exactly what it was.
// The digest (PIPE-149ae) travels with the layout: even when the cascade died
// before an execution decomposition existed and the layout falls back to
// prose, the accepted interface phase's routes, statuses and rules are still
// worth carrying to the coding loop as unreviewed guidance.
func (execution *AgentExecution) recoverAbandonedCascade(
	ctx context.Context,
	scope agentScope,
	runID domain.RunID,
) (layout []string, digest string) {
	analysis, err := storage.AnalyzeTaskRequirement(scope.requirement)
	if err != nil {
		return nil, ""
	}
	requirementRevision, err := execution.ensureTaskRequirement(ctx, scope, analysis)
	if err != nil {
		return nil, ""
	}
	graphID := "planning-" + scope.taskID.String() + "-" + runID.String()
	recovery, err := execution.repositories.LoadRecoverablePlanningTurn(
		ctx, graphID, scope.taskID, runID, scope.revision, requirementRevision)
	if err != nil {
		return nil, ""
	}
	digest = unreviewedPlanningDigest(recovery.Graph)
	layout = executionLayoutFromGraph(recovery.Graph)
	// Fewer than three files cannot beat the two-file default it replaces, and
	// a one-file "layout" is more likely a partial decomposition than a plan.
	if len(layout) < 3 {
		return nil, digest
	}
	return layout, digest
}
