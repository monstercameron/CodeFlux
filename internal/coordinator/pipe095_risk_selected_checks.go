package coordinator

import (
	"context"
	"fmt"
	"os/exec"
	"path/filepath"
	"strings"

	"codeflux.dev/codeflux/internal/domain"
)

// adversarialCheckPlan says which of reviewAdversariallyWithPlan's finders
// are worth their cost for one task (PIPE-095; plan.md §21: "Checks are
// selected from: task risk; changed obligation categories; effect types;
// dependency changes; security classification").
//
// MutationAnalysis gates findUnkilledMutants specifically, because it is the
// one finder in the review whose cost is not negligible: checkMutations runs
// up to twelve whole-suite executions per call (its own documented bound),
// where every other finder here is a single syntax-tree read. That is
// exactly the "expected defect cost justifies its expense" clause plan.md
// §21 states, applied to the one check in this review where expense is a
// real number rather than a rounding error.
//
// Only risk selects it today. The plan also names changed obligation
// categories, effect types, dependency changes, and security classification
// as selectors; none of those are added here because nothing upstream of
// this package currently computes or passes them to a review call, and
// inventing that classification from inside this file would be guessing at
// data this ticket does not ask this lane to produce. Risk is different:
// scope.riskLevel is already resolved by every run (task.RiskLevel, read in
// agent_execution.go) and simply never reaches this review, which is the gap
// this ticket names directly ("read the scope.riskLevel the run already
// resolves and never uses").
type adversarialCheckPlan struct {
	MutationAnalysis bool
}

// selectAdversarialChecks reads a task's risk level (PIPE-095) to decide
// whether reviewAdversariallyWithPlan's one costly finder is worth running
// for this task, rather than reviewAdversarially running every finder
// unconditionally regardless of what the task is.
//
// A routine task skips mutation analysis: the twelve-mutant, whole-suite
// cost is not justified for the ordinary case, and the review still runs
// its four free finders. An elevated or protected task, or a risk level
// this function does not recognise -- including the zero value, which is
// what an unset domain.RiskLevel is -- gets the full, pre-PIPE-095 policy.
// Defaulting the unrecognised case to "run everything" rather than "skip
// the costly one" is deliberate: a caller that has not stated a risk should
// not silently lose coverage because this function guessed low.
func selectAdversarialChecks(risk domain.RiskLevel) adversarialCheckPlan {
	if risk == domain.RiskLevelRoutine {
		return adversarialCheckPlan{MutationAnalysis: false}
	}
	return adversarialCheckPlan{MutationAnalysis: true}
}

// reviewAdversariallyForRisk is reviewAdversarially with its checks selected
// by task risk (PIPE-095), reading the risk level a caller has already
// resolved instead of running a fixed checklist against every task alike.
//
// This is not yet reached from the pipeline. agent_execution.go's call site
// currently reads `execution.reviewAdversarially(ctx, scope.worktree)`; using
// this instead would mean changing that line to
// `execution.reviewAdversariallyForRisk(ctx, scope.worktree, scope.riskLevel)`,
// and agent_execution.go is owned by another lane this session, so that
// change is not made here. reviewAdversarially's own behaviour is unchanged
// by this function's existence: it keeps calling reviewAdversariallyWithPlan
// with MutationAnalysis unconditionally true, which is the same coverage it
// had before this ticket. Wiring this in later is therefore additive, not a
// behaviour change to any caller that has not been updated to use it.
func (execution *AgentExecution) reviewAdversariallyForRisk(
	ctx context.Context,
	worktree string,
	risk domain.RiskLevel,
) ([]adversarialFinding, error) {
	return execution.reviewAdversariallyWithPlan(
		ctx, worktree, selectAdversarialChecks(risk))
}

// --- The remaining §21 selectors this package can answer today ---
//
// §21 names five selectors: task risk, changed obligation categories, effect
// types, dependency changes, and security classification. selectAdversarialChecks
// above answers only the first, for the reason its own comment gives: nothing
// upstream computed or passed the other four to a review call.
//
// That is still true for changed obligation categories -- nothing in this
// package classifies a change into an obligation category, and inventing
// that classification here would be guessing at data this ticket does not
// ask this lane to produce. It is no longer fully true for effect types and
// dependency changes: this package already parses every produced function's
// observed effects for other stages (readProducedFunctions,
// agent_stage_structure.go), and already asks git which files changed for
// another stage (producedGoFiles, agent_stage_checks.go). Both signals are
// reachable from a worktree path alone, which is all reviewAdversariallyForRisk
// already receives, so answering them does not need a call-site change.
// Security classification is answered only to the extent the same effect
// data can say anything about it: os/exec (arbitrary process execution) and
// net/http (outbound network access, including wherever credentials travel)
// are the two security-relevant packages effectPackages already tracks.

// securitySensitiveEffectPrefixes are the produced-effect prefixes that mark
// a change security-relevant under §21's "security classification" selector.
//
// This is deliberately narrow, in the same spirit as knownFallibleStdlibCalls
// (checks.go): effectPackages (agent_stage_structure.go) tracks only
// {fmt, os, log, time, math/rand, net/http, os/exec, bufio} to begin with, and
// of those, only process execution and outbound network access carry real
// security weight -- stdout, the clock, and a log line do not. Widening this
// list further would need effectPackages itself widened first (to reach
// crypto, database/sql, and similar), which is outside this ticket's scope.
var securitySensitiveEffectPrefixes = []string{"os/exec.", "net/http."}

// effectsAreSecuritySensitive reports whether any produced function's
// observed effects touch a security-relevant package.
func effectsAreSecuritySensitive(functions []producedFunction) bool {
	for _, function := range functions {
		for _, effect := range function.Effects {
			for _, prefix := range securitySensitiveEffectPrefixes {
				if strings.HasPrefix(effect, prefix) {
					return true
				}
			}
		}
	}
	return false
}

// dependencyManifestNames are the files whose presence in git's changed set
// means this run touched what the module depends on rather than merely what
// it wrote, which is §21's "dependency changes" selector.
//
// producedGoFiles (agent_stage_checks.go) already asks git this same
// question but filters the answer to `.go` source, which is exactly the two
// names this needs and would filter straight back out -- so this asks git
// directly rather than reusing a function built to exclude these files.
var dependencyManifestNames = map[string]bool{"go.mod": true, "go.sum": true}

// dependencyManifestChanged reports whether go.mod or go.sum is among the
// files this worktree's git status reports changed.
func dependencyManifestChanged(worktree string) (bool, error) {
	changed := exec.Command("git", "status", "--porcelain=v1", "--untracked-files=all")
	changed.Dir = worktree
	output, err := changed.CombinedOutput()
	if err != nil {
		return false, fmt.Errorf("the changed files could not be listed: %s",
			strings.TrimSpace(string(output)))
	}
	for _, line := range strings.Split(string(output), "\n") {
		if len(line) < 4 {
			continue
		}
		path := strings.TrimSpace(line[2:])
		if index := strings.Index(path, " -> "); index >= 0 {
			path = path[index+4:]
		}
		path = strings.Trim(path, `"`)
		if dependencyManifestNames[filepath.Base(filepath.ToSlash(path))] {
			return true, nil
		}
	}
	return false, nil
}

// selectAdversarialChecksFromSignals widens selectAdversarialChecks' risk-only
// plan with the two additional §21 selectors this package can answer without
// an upstream call-site change: effect types and dependency changes.
//
// Widening only ever turns MutationAnalysis further on, never off -- risk
// alone can already require it, and nothing here is allowed to override that
// down to false. A read failure on either signal therefore fails toward
// running the check rather than silently skipping it: the same direction
// selectAdversarialChecks itself already takes for a risk level it does not
// recognise, applied here to a signal this function could not establish
// rather than to a risk level it could not classify.
func selectAdversarialChecksFromSignals(
	worktree string, risk domain.RiskLevel,
) adversarialCheckPlan {
	plan := selectAdversarialChecks(risk)
	if plan.MutationAnalysis {
		return plan
	}
	if changed, err := dependencyManifestChanged(worktree); err != nil || changed {
		plan.MutationAnalysis = true
		return plan
	}
	functions, err := readProducedFunctions(worktree)
	if err != nil || effectsAreSecuritySensitive(functions) {
		plan.MutationAnalysis = true
	}
	return plan
}

// reviewAdversariallyForRiskAndSignals is reviewAdversariallyForRisk with its
// plan selected by every §21 selector this package can answer today
// (PIPE-095): task risk, effect types, and dependency changes.
//
// Not yet reached from the pipeline, and deliberately not swapped in for
// reviewAdversariallyForRisk itself. agent_execution.go's call site already
// reads `execution.reviewAdversariallyForRisk(ctx, scope.worktree,
// scope.riskLevel)` -- wired in by the lane that owns that file, after this
// ticket's own doc comments above described it as the one remaining edit.
// That call site is a live path another lane is actively testing end to end;
// widening what it does by editing reviewAdversariallyForRisk in place would
// be a behaviour change to a path this session does not own and has not
// verified against. This function is the additive alternative: correct and
// tested on its own, and named here for whoever next owns agent_execution.go
// to swap in, the same way reviewAdversariallyForRisk itself named its own
// missing call site before PIPE-095's risk-only half was wired in.
func (execution *AgentExecution) reviewAdversariallyForRiskAndSignals(
	ctx context.Context, worktree string, risk domain.RiskLevel,
) ([]adversarialFinding, error) {
	return execution.reviewAdversariallyWithPlan(
		ctx, worktree, selectAdversarialChecksFromSignals(worktree, risk))
}
