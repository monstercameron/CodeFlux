package coordinator

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"strings"
	"testing"
)

// PIPE-147h. The property under test is not "planning stops eventually" -- the
// old counter did that. It is that planning stops WITHOUT having taken the
// rounds coding and verification were going to need, and that the difference is
// visible afterwards.

func TestPIPE147h_ThePartitionAlwaysLeavesADeliveryReservation(t *testing.T) {
	// Every total from a degenerate one upward. A reservation of zero is the
	// exact condition the type exists to make impossible, so it is checked
	// exhaustively over the small range and at the real constant rather than
	// spot-checked.
	for total := uint32(2); total <= 512; total++ {
		budget := newAttemptRoundBudget(total)
		if budget.Total != total {
			t.Fatalf("total %d came back as %d", total, budget.Total)
		}
		if budget.PlanningCap+budget.Reserved != total {
			t.Fatalf("total %d: partition %d+%d does not sum to the total",
				total, budget.PlanningCap, budget.Reserved)
		}
		if budget.Reserved == 0 {
			t.Fatalf("total %d left coding and verification nothing", total)
		}
		if budget.PlanningCap == 0 {
			t.Fatalf("total %d left planning nothing", total)
		}
	}
}

func TestPIPE147h_DegenerateTotalsAreHandledExplicitly(t *testing.T) {
	if empty := newAttemptRoundBudget(0); empty.Total != 0 || empty.PlanningCap != 0 || empty.Reserved != 0 {
		t.Fatalf("zero total = %#v", empty)
	}
	single := newAttemptRoundBudget(1)
	if single.PlanningCap != 1 || single.Reserved != 0 {
		t.Fatalf("one round = %#v; a single round cannot be partitioned and must say so", single)
	}
}

func TestPIPE147h_TheRealConstantSplitsAsDocumented(t *testing.T) {
	budget := newAttemptRoundBudget(maximumAdaptivePlanningPhases)
	if budget.PlanningCap != 40 || budget.Reserved != 24 {
		t.Fatalf("partition of %d = %d planning / %d reserved, want 40/24",
			maximumAdaptivePlanningPhases, budget.PlanningCap, budget.Reserved)
	}
	// The cascade is six phases. A cap below that would starve a run that was
	// converging, which is the failure in the other direction.
	if budget.PlanningCap < minimumPlanningRounds {
		t.Fatalf("planning cap %d is below the six-phase cascade floor", budget.PlanningCap)
	}
}

// TestPIPE147h_PlanningIsRefusedAtItsCapWithTheReservationIntact is the
// ticket's own verification, at the unit the loop actually consumes: drive
// planning to its cap and assert that the reservation was never touched.
func TestPIPE147h_PlanningIsRefusedAtItsCapWithTheReservationIntact(t *testing.T) {
	ledger := newAttemptBudgetLedger(maximumAdaptivePlanningPhases)
	cap := ledger.budget.PlanningCap

	for round := uint32(0); round < cap; round++ {
		admitted, diagnostic := ledger.admitPlanningRound()
		if !admitted {
			t.Fatalf("planning was refused at round %d of %d: %s", round, cap, diagnostic)
		}
	}
	if ledger.planningCapReached() {
		t.Fatal("planning reported capped while still inside its share")
	}

	admitted, diagnostic := ledger.admitPlanningRound()
	if admitted {
		t.Fatal("planning was admitted past its cap; the partition is not a ceiling")
	}
	if !ledger.planningCapReached() {
		t.Fatal("the cap fired without being recorded")
	}
	// The diagnostic names the numbers. A refusal a reader cannot check is a
	// refusal a reader will route around.
	for _, expected := range []string{
		fmt.Sprintf("%d of %d round(s)", cap, cap),
		fmt.Sprintf("%d reserved", ledger.budget.Reserved),
	} {
		if !strings.Contains(diagnostic, expected) {
			t.Fatalf("diagnostic %q does not state %q", diagnostic, expected)
		}
	}

	// THE ASSERTION THE TICKET NAMES. Planning ran to exhaustion; the rounds
	// coding and verification own are all still there.
	if ledger.reservedUnspent() != ledger.budget.Reserved {
		t.Fatalf("reserved-unspent = %d, want the whole reservation of %d; planning consumed it",
			ledger.reservedUnspent(), ledger.budget.Reserved)
	}

	// And further refusals do not corrode it either. A caller that keeps asking
	// must not be able to walk the counter past the cap.
	for attempt := 0; attempt < 100; attempt++ {
		if admitted, _ := ledger.admitPlanningRound(); admitted {
			t.Fatalf("a repeated request was admitted after the cap on attempt %d", attempt)
		}
	}
	if ledger.planningSpent != cap {
		t.Fatalf("planning spent %d against a cap of %d", ledger.planningSpent, cap)
	}
	if ledger.reservedUnspent() != ledger.budget.Reserved {
		t.Fatalf("repeated refusals drained the reservation to %d", ledger.reservedUnspent())
	}
}

// TestPIPE147h_TheLedgerDistinguishesReservedUnspentFromSpent is the other half
// of the ticket's verify clause. Two runs that look identical under a single
// "remaining" figure must not look identical here.
func TestPIPE147h_TheLedgerDistinguishesReservedUnspentFromSpent(t *testing.T) {
	starved := newAttemptBudgetLedger(maximumAdaptivePlanningPhases)
	for round := uint32(0); round <= starved.budget.PlanningCap; round++ {
		starved.admitPlanningRound()
	}

	finished := newAttemptBudgetLedger(maximumAdaptivePlanningPhases)
	finished.admitPlanningRound()
	for round := uint32(0); round < finished.budget.Reserved; round++ {
		finished.spendDeliveryRound()
	}

	starvedEvidence := starved.evidence()
	finishedEvidence := finished.evidence()

	if starvedEvidence["reservation_intact"] != true {
		t.Fatalf("a starved run does not report its reservation intact: %v", starvedEvidence)
	}
	if finishedEvidence["reservation_intact"] != false {
		t.Fatalf("a run that spent its reservation reports it intact: %v", finishedEvidence)
	}
	if starvedEvidence["delivery_rounds_unspent"] != starved.budget.Reserved {
		t.Fatalf("starved unspent = %v, want %d", starvedEvidence["delivery_rounds_unspent"], starved.budget.Reserved)
	}
	if finishedEvidence["delivery_rounds_unspent"] != uint32(0) {
		t.Fatalf("finished unspent = %v, want 0", finishedEvidence["delivery_rounds_unspent"])
	}
	if starvedEvidence["planning_capped"] != true || finishedEvidence["planning_capped"] != false {
		t.Fatalf("the two runs are indistinguishable on planning_capped: %v / %v",
			starvedEvidence["planning_capped"], finishedEvidence["planning_capped"])
	}
	// The invariant the whole type exists for. The replaced key
	// (`planning_touched_reservation`) reported a condition the type makes
	// impossible; its replacement reports whether delivery went on to spend
	// the window once planning was capped -- which is observable and is the
	// firewall's end-to-end success signal (PIPE-148w).
	for name, evidence := range map[string]map[string]any{"starved": starvedEvidence, "finished": finishedEvidence} {
		if evidence["reservation_used_after_cap"] != false {
			t.Fatalf("%s run reports the reservation used after cap without both halves holding: %v", name, evidence)
		}
	}

	// A run that was capped AND then spent into the reserved window is the one
	// shape where the key may be true -- and it must be.
	recovered := newAttemptBudgetLedger(maximumAdaptivePlanningPhases)
	for round := uint32(0); round <= recovered.budget.PlanningCap; round++ {
		recovered.admitPlanningRound()
	}
	if !recovered.planningCapReached() {
		t.Fatal("the recovery fixture never reached the cap")
	}
	recovered.spendDeliveryRound()
	if evidence := recovered.evidence(); evidence["reservation_used_after_cap"] != true {
		t.Fatalf("a capped run that spent a reserved round does not report it: %v", evidence)
	}
}

// TestPIPE147h_TheEvidenceKeySetIsExact pins the evidence map's keys. An
// evidence key nobody asserts is free to drift into promising something the
// type cannot deliver -- which is exactly how the unreachable
// planning_touched_reservation key survived (PIPE-148w).
func TestPIPE147h_TheEvidenceKeySetIsExact(t *testing.T) {
	ledger := newAttemptBudgetLedger(maximumAdaptivePlanningPhases)
	want := []string{
		"attempt_rounds_total",
		"planning_round_cap",
		"planning_rounds_spent",
		"planning_capped",
		"delivery_rounds_reserved",
		"delivery_rounds_spent",
		"delivery_rounds_unspent",
		"reservation_intact",
		"reservation_used_after_cap",
	}
	evidence := ledger.evidence()
	if len(evidence) != len(want) {
		t.Fatalf("evidence has %d keys, want %d: %v", len(evidence), len(want), evidence)
	}
	for _, key := range want {
		if _, ok := evidence[key]; !ok {
			t.Fatalf("evidence key %q is missing: %v", key, evidence)
		}
	}
}

// TestPIPE147h_ANilLedgerIsSafeAndSaysSo. The ledger is threaded through a long
// function; a nil one must not admit unbounded planning silently, and must not
// claim a partition it does not have.
func TestPIPE147h_ANilLedgerIsSafeAndSaysSo(t *testing.T) {
	var ledger *attemptBudgetLedger
	if admitted, _ := ledger.admitPlanningRound(); !admitted {
		t.Fatal("a nil ledger refused a round; it must not become a hidden bound")
	}
	ledger.spendDeliveryRound()
	if ledger.planningCapReached() {
		t.Fatal("a nil ledger claimed a cap")
	}
	if evidence := ledger.evidence(); evidence["attempt_round_budget"] != "unrecorded" {
		t.Fatalf("a nil ledger did not report itself unrecorded: %v", evidence)
	}
}

// TestPIPE147h_TheCascadeLoopChargesEveryRoundIncludingRetries walks the source.
//
// The retry path used to `continue` without incrementing anything, so a phase
// that failed and retried forever was bounded by nothing at all. Charging at
// the top of the loop is what closes that, and a later edit that moves the
// charge back inside a branch would reopen it silently -- the loop would still
// terminate in every ordinary case and spin only on the failure it is there to
// bound.
func TestPIPE147h_TheCascadeLoopChargesEveryRoundIncludingRetries(t *testing.T) {
	fileSet := token.NewFileSet()
	file, err := parser.ParseFile(fileSet, "agent_execution.go", nil, 0)
	if err != nil {
		t.Fatalf("parse agent_execution.go: %v", err)
	}
	found := false
	ast.Inspect(file, func(node ast.Node) bool {
		loop, ok := node.(*ast.ForStmt)
		if !ok || loop.Cond != nil || loop.Init != nil || loop.Post != nil {
			return true
		}
		if len(loop.Body.List) == 0 {
			return true
		}
		first, ok := loop.Body.List[0].(*ast.IfStmt)
		if !ok || first.Init == nil {
			return true
		}
		assign, ok := first.Init.(*ast.AssignStmt)
		if !ok || len(assign.Rhs) != 1 {
			return true
		}
		call, ok := assign.Rhs[0].(*ast.CallExpr)
		if !ok {
			return true
		}
		selector, ok := call.Fun.(*ast.SelectorExpr)
		if !ok || selector.Sel.Name != "admitPlanningRound" {
			return true
		}
		found = true
		return false
	})
	if !found {
		t.Fatal("no unconditional for-loop begins by charging admitPlanningRound; " +
			"the planning firewall is no longer the first thing every round does")
	}
}

// TestPIPE147h_TheCapNoLongerPausesTheRun. Reaching planning's share is not a
// stuck loop, and pausing there converts a partial planning failure into a
// total run failure -- which is the whole of what the retained August runs
// produced.
func TestPIPE147h_TheCapNoLongerPausesTheRun(t *testing.T) {
	source, err := parser.ParseFile(token.NewFileSet(), "agent_execution.go", nil, parser.ParseComments)
	if err != nil {
		t.Fatalf("parse agent_execution.go: %v", err)
	}
	var text strings.Builder
	ast.Inspect(source, func(node ast.Node) bool {
		if literal, ok := node.(*ast.BasicLit); ok && literal.Kind == token.STRING {
			text.WriteString(literal.Value)
		}
		return true
	})
	if strings.Contains(text.String(), "did not converge within its budget of") {
		t.Fatal("the planning-budget pause is still reachable; reaching planning's " +
			"share must fall through to the requirement planner, not keep the worktree")
	}
	if !strings.Contains(text.String(), "requirement-planner-after-planning-cap") {
		t.Fatal("the capped fall-through no longer labels its route, so a weaker " +
			"plan would reach coding indistinguishable from a reviewed one")
	}
}
