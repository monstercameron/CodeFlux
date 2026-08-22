package coordinator

import (
	"context"
	"errors"
	"fmt"
	"time"

	"codeflux.dev/codeflux/internal/pipeline"
	"codeflux.dev/codeflux/internal/planning"
)

// Cascaded-planning wall-clock budget (PIPE-146ab).
//
// THE GAP THIS CLOSES. docs/plan.md's Model and Effort Router names a
// "wall-clock budget" axis a rung's policy is supposed to carry, alongside
// context and tool budgets. Two bounds already constrain adaptive planning
// within one rung attempt -- PlanningRung caps which model planning may call
// (settings.go), and the attempt-round partition in
// planning_budget_firewall.go (PIPE-147h) caps how many *rounds* planning
// may spend before coding and verification get a turn -- but neither bounds
// how long a round actually takes. A round spent on a slow provider response
// and a round spent on a fast one cost the partition the same one round, so
// a cascade that is technically inside its round budget can still consume
// the rung's entire real time before delivery starts. This is that missing
// sibling constraint, expressed in the unit the rung is actually bounded by
// outside this process: wall-clock duration.
//
// WHY THIS COMPOSES WITH context.Context RATHER THAN A BESPOKE TIMER.
// AGENTS.md forbids unbounded retries and requires every bounded operation
// to carry a cancellation path. A hand-rolled timer goroutine that polls
// elapsed time and calls some stop function is exactly the kind of
// unowned background work that rule exists to rule out: nobody would drain
// it, nothing would tell it to stop early if the cascade finished on its
// own, and a caller forgetting to stop it is how a goroutine leaks.
// BoundCascadeContext instead derives an ordinary deadline-bound
// context.Context from context.WithDeadline. It starts no goroutine of its
// own. The cascade loop's own provider calls, database calls, and any
// sub-context it derives already select on that context the way every other
// bounded operation in this codebase does, so enforcement falls out of
// machinery that already exists rather than adding a second one. The
// returned CancelFunc is the caller's cancellation path, exactly as
// context.WithDeadline's contract already requires: call it once, by defer,
// when the cascade returns for any reason.
//
// WHAT HAPPENS AT THE DEADLINE (PIPE-139m's precedent). A cascade stopped
// mid-sequence is not automatically a truncated one: planning.Graph's own
// phase functions either fully transition the frontier through
// planning.ValidateTransition or return an error without mutating it, so
// there is no half-applied phase for a deadline to catch mid-write. But a
// frontier that is *structurally* consistent can still be *behaviorally*
// incomplete: accepted through, say, PhaseArchitecture with PhaseBehavior,
// PhaseVerification, and PhaseExecution still outstanding is a valid Graph
// and not a plan anything should be built from. PIPE-139m already named this
// exact shape of problem for a restarted coordinator -- "interrupted ladder
// rungs must be classified as behaviorally accepted/certification incomplete
// rather than restarted immediately or falsely certified" -- and its rule is
// reused here rather than invented twice: EvaluateCascadeStop distinguishes
// a deadline that happens to land on a genuinely finished frontier
// (CascadeStopFrontierComplete, safe to accept) from one that lands mid-
// cascade (CascadeStopRefuse, which the caller must report as an explicit,
// named refusal -- never persist as a reviewed plan).
//
// WIRING NOTE, NOT A CLAIM OF INTEGRATION. The cascade loop this budget is
// meant to bound lives in internal/coordinator/agent_execution.go, reserved
// for the single wiring packet, and dispatches through
// internal/coordinator/adaptive_planning*.go, hard-excluded because another
// live session owns it. Neither is edited here. This file, its setting, and
// its tests build the seam so that wiring is one call at the top of the
// loop's phase-advance step -- ctx, cancel := budget.BoundCascadeContext(ctx,
// start); defer cancel() -- and one check before a phase result is persisted
// -- EvaluateCascadeStop(ctx, frontier) -- rather than a new bespoke
// mechanism built inside a file this session cannot touch.

// ErrCascadeWallClockBudgetExceeded is the typed refusal
// CascadeWallClockRefusal wraps. A caller can match on it with errors.Is
// without inspecting a formatted string.
var ErrCascadeWallClockBudgetExceeded = errors.New(
	"cascaded planning exceeded its rung wall-clock budget")

// DefaultAdaptivePlanningWallClockSeconds mirrors
// pipeline.DefaultAdaptivePlanningWallClockSeconds; see that constant's
// doc comment for the retained-run evidence behind fifteen minutes.
const DefaultAdaptivePlanningWallClockSeconds = pipeline.DefaultAdaptivePlanningWallClockSeconds

// AdaptivePlanningWallClockBudget is the wall-clock sibling of the
// attempt-round partition: how long, not how many rounds, cascaded adaptive
// planning may run within one rung attempt.
type AdaptivePlanningWallClockBudget struct {
	// Limit is the maximum wall-clock duration cascaded planning may run for
	// one rung attempt, measured from the attempt's first phase dispatch.
	Limit time.Duration
}

// NewAdaptivePlanningWallClockBudget builds a budget from
// pipeline.Settings.AdaptivePlanningWallClockSeconds -- a setting, not a
// magic number in this package's own logic. A non-positive value (an unset
// or misconfigured Settings) falls back to
// DefaultAdaptivePlanningWallClockSeconds rather than constructing an
// unbounded budget: AGENTS.md forbids unbounded work, and a silent zero
// Limit would otherwise mean "never stop."
func NewAdaptivePlanningWallClockBudget(settings pipeline.Settings) AdaptivePlanningWallClockBudget {
	seconds := settings.AdaptivePlanningWallClockSeconds
	if seconds <= 0 {
		seconds = DefaultAdaptivePlanningWallClockSeconds
	}
	return AdaptivePlanningWallClockBudget{Limit: time.Duration(seconds) * time.Second}
}

// BoundCascadeContext derives a deadline-bound context.Context for one
// cascade attempt, anchored at start rather than at call time.
//
// Anchoring at start rather than "now" matters for the PIPE-139m resume
// case: a coordinator that restarts mid-cascade and re-derives this context
// from the moment it resumed, rather than from when the rung attempt truly
// began, would silently grant the cascade a fresh full budget on every
// restart -- turning a bounded budget into an effectively unbounded one
// across enough restarts. Binding to the attempt's real start closes that.
//
// No goroutine is started here. The deadline is enforced by whatever the
// returned context.Context is threaded into -- exactly the same mechanism
// every other context.WithDeadline caller in this codebase already relies
// on -- so there is nothing this function itself could leak. The caller
// owns the returned CancelFunc and must call it, by defer, once the cascade
// this context bounds returns for any reason: that call is the
// cancellation path AGENTS.md requires, and skipping it is a leak of the
// standard library's own internal timer, not of anything this package adds.
func (budget AdaptivePlanningWallClockBudget) BoundCascadeContext(
	parent context.Context, start time.Time,
) (context.Context, context.CancelFunc) {
	limit := budget.Limit
	if limit <= 0 {
		limit = time.Duration(DefaultAdaptivePlanningWallClockSeconds) * time.Second
	}
	return context.WithDeadline(parent, start.Add(limit))
}

// CascadeStopOutcome is what a wall-clock-bound cascade loop must do once
// its bound context reports done.
type CascadeStopOutcome int

const (
	// CascadeStopNotDue means the context is not done: the cascade may
	// continue to its next phase.
	CascadeStopNotDue CascadeStopOutcome = iota
	// CascadeStopFrontierComplete means the context is done, but the
	// frontier already has no required phase work outstanding
	// (planning.Graph.NextRequiredWork reports none): the deadline and the
	// cascade's own natural completion landed together, so the frontier may
	// be accepted exactly as a normally finished cascade's would be.
	CascadeStopFrontierComplete
	// CascadeStopRefuse means the context is done and the frontier still has
	// required phase work outstanding. The caller must not persist this
	// frontier as a reviewed plan: per PIPE-139m, an interrupted cascade is
	// behaviorally accepted/certification incomplete, not silently
	// certified, and a wall-clock-truncated frontier is the same case a
	// process restart already is.
	CascadeStopRefuse
)

// EvaluateCascadeStop decides, at a phase boundary, what a wall-clock-bound
// cascade loop must do next.
//
// It is meant to be called only at a phase boundary -- after one
// runAdaptivePlanningXPhase call has returned and before the next one
// starts -- so frontier is always the self-consistent,
// planning.ValidateTransition-passed graph the cascade's own phase
// functions already guarantee. Enforcing that boundary is the calling
// loop's obligation; this function has no way to observe it from outside
// the loop it is not wired into.
func EvaluateCascadeStop(ctx context.Context, frontier planning.Graph) CascadeStopOutcome {
	if ctx.Err() == nil {
		return CascadeStopNotDue
	}
	if _, _, more := frontier.NextRequiredWork(); !more {
		return CascadeStopFrontierComplete
	}
	return CascadeStopRefuse
}

// CascadeWallClockRefusal renders the typed, reportable refusal for
// CascadeStopRefuse: which phase the frontier stopped short of, at what
// revision, after how long, against what budget. It returns nil if the
// frontier in fact has no required work outstanding, so a caller cannot
// mis-wrap a CascadeStopFrontierComplete outcome as a refusal by mistake.
func CascadeWallClockRefusal(
	frontier planning.Graph, budget AdaptivePlanningWallClockBudget, elapsed time.Duration,
) error {
	phase, _, more := frontier.NextRequiredWork()
	if !more {
		return nil
	}
	return fmt.Errorf(
		"%w: stopped before phase %q at frontier revision %d after %s (budget %s)",
		ErrCascadeWallClockBudgetExceeded, phase, frontier.Revision,
		elapsed.Round(time.Second), budget.Limit)
}
