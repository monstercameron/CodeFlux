package coordinator

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strings"
	"testing"
	"time"

	"codeflux.dev/codeflux/internal/pipeline"
	"codeflux.dev/codeflux/internal/planning"
)

// TestPIPE146ab_NewBudgetUsesTheConfiguredSettingNotAMagicNumber proves the
// budget's duration comes from pipeline.Settings.AdaptivePlanningWallClockSeconds,
// not a constant baked into this package's own logic: two different settings
// values produce two different budgets.
func TestPIPE146ab_NewBudgetUsesTheConfiguredSettingNotAMagicNumber(t *testing.T) {
	settings := pipeline.DefaultSettings()
	settings.AdaptivePlanningWallClockSeconds = 120
	budget := NewAdaptivePlanningWallClockBudget(settings)
	if budget.Limit != 2*time.Minute {
		t.Fatalf("Limit = %s, want 2m from the configured setting", budget.Limit)
	}

	settings.AdaptivePlanningWallClockSeconds = 600
	budget = NewAdaptivePlanningWallClockBudget(settings)
	if budget.Limit != 10*time.Minute {
		t.Fatalf("Limit = %s, want 10m from the configured setting", budget.Limit)
	}
}

// TestPIPE146ab_NewBudgetFallsBackRatherThanGoingUnbounded proves a
// non-positive setting does not silently produce an unbounded budget
// (AGENTS.md forbids unbounded work): it falls back to the named default.
func TestPIPE146ab_NewBudgetFallsBackRatherThanGoingUnbounded(t *testing.T) {
	settings := pipeline.DefaultSettings()
	settings.AdaptivePlanningWallClockSeconds = 0
	budget := NewAdaptivePlanningWallClockBudget(settings)
	want := time.Duration(DefaultAdaptivePlanningWallClockSeconds) * time.Second
	if budget.Limit != want {
		t.Fatalf("Limit = %s, want the default %s for a zero setting", budget.Limit, want)
	}

	settings.AdaptivePlanningWallClockSeconds = -5
	budget = NewAdaptivePlanningWallClockBudget(settings)
	if budget.Limit != want {
		t.Fatalf("Limit = %s, want the default %s for a negative setting", budget.Limit, want)
	}
}

// TestPIPE146ab_DefaultSettingsCarryAPositiveWallClockBudget proves the
// engine's own compiled defaults declare a usable budget, so a Settings
// value nobody has customized still bounds cascaded planning rather than
// silently depending on the coordinator-package fallback alone.
func TestPIPE146ab_DefaultSettingsCarryAPositiveWallClockBudget(t *testing.T) {
	settings := pipeline.DefaultSettings()
	if settings.AdaptivePlanningWallClockSeconds <= 0 {
		t.Fatalf("DefaultSettings().AdaptivePlanningWallClockSeconds = %d, want a positive default",
			settings.AdaptivePlanningWallClockSeconds)
	}
	if err := settings.Validate(); err != nil {
		t.Fatalf("DefaultSettings() must validate: %v", err)
	}
}

// TestPIPE146ab_BoundCascadeContextExpiresAtTheDeadlineNotAtCallTime proves
// BoundCascadeContext is anchored at the supplied start time, not at the
// moment it is called: a context built long after its nominal start with a
// short budget must already be expired, which is exactly the PIPE-139m
// resume case (a coordinator that restarts mid-cascade must not be handed a
// fresh full budget).
func TestPIPE146ab_BoundCascadeContextExpiresAtTheDeadlineNotAtCallTime(t *testing.T) {
	budget := AdaptivePlanningWallClockBudget{Limit: 50 * time.Millisecond}
	start := time.Now().Add(-time.Hour) // the attempt "began" an hour ago
	ctx, cancel := budget.BoundCascadeContext(context.Background(), start)
	defer cancel()
	select {
	case <-ctx.Done():
		if !errors.Is(ctx.Err(), context.DeadlineExceeded) {
			t.Fatalf("ctx.Err() = %v, want context.DeadlineExceeded", ctx.Err())
		}
	default:
		t.Fatal("context anchored an hour in the past with a 50ms budget must " +
			"already be done, not still open")
	}
}

// TestPIPE146ab_BoundCascadeContextCancelsPromptlyAndLeaksNoGoroutine proves
// the cancellation path: calling cancel actually closes Done() (rather than
// relying on the deadline alone), and doing so does not depend on any
// goroutine this package started -- BoundCascadeContext starts none, so
// there is nothing here for repeated bind/cancel cycles to leak.
func TestPIPE146ab_BoundCascadeContextCancelsPromptlyAndLeaksNoGoroutine(t *testing.T) {
	budget := AdaptivePlanningWallClockBudget{Limit: time.Hour}
	for i := 0; i < 50; i++ {
		ctx, cancel := budget.BoundCascadeContext(context.Background(), time.Now())
		cancel()
		select {
		case <-ctx.Done():
		case <-time.After(time.Second):
			t.Fatalf("iteration %d: cancel() did not close Done() promptly", i)
		}
		if !errors.Is(ctx.Err(), context.Canceled) {
			t.Fatalf("iteration %d: ctx.Err() = %v, want context.Canceled", i, ctx.Err())
		}
	}
}

// pipe146abMinimalGraph builds the smallest planning.Graph this package's
// public seam (planning.NewSeed) can construct: accepted through PhaseIntent
// only, so NextRequiredWork reports more work outstanding (PhaseDepth's
// mandatory screening). It stands in for "a cascade stopped partway
// through" without needing any fixture from the hard-excluded
// adaptive_planning*.go files.
func pipe146abMinimalGraph(t *testing.T) planning.Graph {
	t.Helper()
	const body = "do the thing"
	sum := sha256.Sum256([]byte(body))
	graph, err := planning.NewSeed(planning.SeedInput{
		GraphID: "pipe146ab-graph", RepositoryRevision: "rev-1",
		RequirementRevision: 1, RequirementBody: body,
		RequirementSHA256: hex.EncodeToString(sum[:]),
	})
	if err != nil {
		t.Fatalf("planning.NewSeed: %v", err)
	}
	return graph
}

// TestPIPE146ab_EvaluateCascadeStopIsNotDueBeforeTheDeadline proves the
// no-op case: an open context never tells the caller to stop, regardless of
// the frontier's own state.
func TestPIPE146ab_EvaluateCascadeStopIsNotDueBeforeTheDeadline(t *testing.T) {
	frontier := pipe146abMinimalGraph(t)
	ctx, cancel := context.WithTimeout(context.Background(), time.Hour)
	defer cancel()
	if outcome := EvaluateCascadeStop(ctx, frontier); outcome != CascadeStopNotDue {
		t.Fatalf("outcome = %v, want CascadeStopNotDue for an open context", outcome)
	}
}

// TestPIPE146ab_EvaluateCascadeStopRefusesATruncatedFrontier is the core
// claim of the ticket's honest-failure requirement: a deadline that lands
// while the frontier still has required phase work outstanding must be
// reported as an explicit refusal, never treated as though the frontier
// were a finished plan.
func TestPIPE146ab_EvaluateCascadeStopRefusesATruncatedFrontier(t *testing.T) {
	frontier := pipe146abMinimalGraph(t)
	if _, _, more := frontier.NextRequiredWork(); !more {
		t.Fatal("fixture invariant broken: the seeded frontier must still have " +
			"required work outstanding for this test to mean anything")
	}
	ctx, cancel := context.WithDeadline(context.Background(), time.Now().Add(-time.Millisecond))
	defer cancel()
	if err := ctx.Err(); err == nil {
		t.Fatal("fixture invariant broken: the context must already be done")
	}
	if outcome := EvaluateCascadeStop(ctx, frontier); outcome != CascadeStopRefuse {
		t.Fatalf("outcome = %v, want CascadeStopRefuse for a truncated frontier "+
			"at a passed deadline", outcome)
	}

	budget := AdaptivePlanningWallClockBudget{Limit: 15 * time.Minute}
	err := CascadeWallClockRefusal(frontier, budget, 20*time.Minute)
	if err == nil {
		t.Fatal("CascadeWallClockRefusal returned nil for a frontier with " +
			"outstanding required work")
	}
	if !errors.Is(err, ErrCascadeWallClockBudgetExceeded) {
		t.Fatalf("error = %v, want it to wrap ErrCascadeWallClockBudgetExceeded", err)
	}
	if !strings.Contains(err.Error(), "depth") {
		t.Fatalf("error = %q, want it to name the outstanding phase", err.Error())
	}
}

// TestPIPE146ab_EvaluateCascadeStopAcceptsACompleteFrontierAtTheDeadline
// proves the other outcome the deadline can land on: a frontier with no
// required work outstanding is a defined, acceptable stopping state even if
// the deadline has technically passed -- the cascade finished at (or just
// before) the same moment the budget ran out, and that is not the
// truncation PIPE-139m's rule exists to catch.
func TestPIPE146ab_EvaluateCascadeStopAcceptsACompleteFrontierAtTheDeadline(t *testing.T) {
	var complete planning.Graph // zero value: no Profile, NextRequiredWork reports none
	if _, _, more := complete.NextRequiredWork(); more {
		t.Fatal("fixture invariant broken: a zero-value graph must report no " +
			"required work outstanding")
	}
	ctx, cancel := context.WithDeadline(context.Background(), time.Now().Add(-time.Millisecond))
	defer cancel()
	if outcome := EvaluateCascadeStop(ctx, complete); outcome != CascadeStopFrontierComplete {
		t.Fatalf("outcome = %v, want CascadeStopFrontierComplete for a frontier "+
			"with no required work outstanding", outcome)
	}
	if err := CascadeWallClockRefusal(complete, AdaptivePlanningWallClockBudget{Limit: time.Minute}, time.Minute); err != nil {
		t.Fatalf("CascadeWallClockRefusal(complete frontier) = %v, want nil: a "+
			"complete frontier must never be reported as a refusal", err)
	}
}

// TestPIPE146ab_DiscriminatesAGuardThatAlwaysRefusedOrNeverRefused proves
// EvaluateCascadeStop's decision actually depends on both the context and
// the frontier, not on either one alone: flipping just the context or just
// the frontier flips the outcome. A guard hardcoded to always return
// CascadeStopRefuse (or always CascadeStopNotDue) would pass a test that
// only checked one combination; this checks all four.
func TestPIPE146ab_DiscriminatesAGuardThatAlwaysRefusedOrNeverRefused(t *testing.T) {
	truncated := pipe146abMinimalGraph(t)
	var complete planning.Graph
	open, openCancel := context.WithTimeout(context.Background(), time.Hour)
	defer openCancel()
	done, doneCancel := context.WithDeadline(context.Background(), time.Now().Add(-time.Millisecond))
	defer doneCancel()

	cases := []struct {
		name     string
		ctx      context.Context
		frontier planning.Graph
		want     CascadeStopOutcome
	}{
		{"open context, truncated frontier", open, truncated, CascadeStopNotDue},
		{"open context, complete frontier", open, complete, CascadeStopNotDue},
		{"done context, truncated frontier", done, truncated, CascadeStopRefuse},
		{"done context, complete frontier", done, complete, CascadeStopFrontierComplete},
	}
	for _, testCase := range cases {
		if outcome := EvaluateCascadeStop(testCase.ctx, testCase.frontier); outcome != testCase.want {
			t.Errorf("%s: outcome = %v, want %v", testCase.name, outcome, testCase.want)
		}
	}
}
