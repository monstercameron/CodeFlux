package coordinator

import (
	"strings"
	"testing"
	"time"
)

func TestPIPE149c_TheBoundIsOffUnlessConfigured(t *testing.T) {
	t.Setenv(planningWallClockEnvironment, "")
	if got := adaptivePlanningWallClockBudget(); got != 0 {
		t.Fatalf("an unset bound must be disabled, got %s", got)
	}
	if deadline := adaptivePlanningWallClockDeadline(time.Now()); !deadline.IsZero() {
		t.Fatalf("a disabled bound must produce no deadline, got %s", deadline)
	}
}

func TestPIPE149c_AConfiguredBoundBecomesADeadline(t *testing.T) {
	t.Setenv(planningWallClockEnvironment, "9m")
	if got := adaptivePlanningWallClockBudget(); got != 9*time.Minute {
		t.Fatalf("expected 9m, got %s", got)
	}
	start := time.Date(2026, 8, 22, 4, 0, 0, 0, time.UTC)
	if got := adaptivePlanningWallClockDeadline(start); !got.Equal(start.Add(9 * time.Minute)) {
		t.Fatalf("the deadline must be start plus the budget, got %s", got)
	}
}

// A typo must not stop every run. It disables the bound, which is the same
// direction selectedPlanningProfile already fails in and for the same reason.
func TestPIPE149c_AnUnusableValueDisablesTheBoundRatherThanRefusing(t *testing.T) {
	for _, raw := range []string{"nine minutes", "-5m", "0s", "9"} {
		t.Setenv(planningWallClockEnvironment, raw)
		if got := adaptivePlanningWallClockBudget(); got != 0 {
			t.Fatalf("%q must disable the bound, got %s", raw, got)
		}
	}
}

// The diagnostic has to name the ceiling, or a reader cannot tell a run that
// hit the bound from one that failed.
func TestPIPE149c_TheDiagnosticNamesTheBound(t *testing.T) {
	t.Setenv(planningWallClockEnvironment, "9m")
	diagnostic := adaptivePlanningWallClockDiagnostic()
	for _, want := range []string{"9m0s", "abandoned unpromoted", "coding and verification"} {
		if !strings.Contains(diagnostic, want) {
			t.Fatalf("diagnostic %q omitted %q", diagnostic, want)
		}
	}
}

// The bound is a planning ceiling, never a run ceiling: the delivery
// reservation the round partition protects must be untouched by it.
func TestPIPE149c_TheBoundDoesNotTouchTheDeliveryReservation(t *testing.T) {
	t.Setenv(planningWallClockEnvironment, "1ns")
	ledger := newAttemptBudgetLedger(20)
	before := ledger.budget.Reserved
	if deadline := adaptivePlanningWallClockDeadline(time.Now()); deadline.IsZero() {
		t.Fatal("a positive bound must produce a deadline")
	}
	if ledger.budget.Reserved != before || ledger.budget.Reserved == 0 {
		t.Fatalf("the delivery reservation must survive the planning bound, got %d", ledger.budget.Reserved)
	}
}
