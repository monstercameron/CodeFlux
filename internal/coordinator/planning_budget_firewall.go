package coordinator

import "fmt"

// Planning budget firewall (PIPE-147h).
//
// THE FAILURE THIS EXISTS TO STOP. Across the twenty-six runs retained under
// .artifacts/ladder between 2026-08-13 and 2026-08-21, two produced any
// verified candidate. The 2026-08-20 cascade ended with "the run wrote no
// program" while still paused inside interface planning: planning had consumed
// the attempt, and coding never got a turn. Every bound in the loop was a
// bound on planning alone, so nothing could tell that the work planning exists
// to serve had been starved.
//
// A single cap cannot fix that, because a single cap is a race: whichever
// movement runs first takes what it needs and the later one gets the remainder,
// which may be nothing. The fix is a partition. Planning holds at most a fixed
// fraction of the attempt's rounds; the remainder belongs to coding and
// verification from the start, and planning cannot reach it however badly it is
// doing.
//
// WHAT HAPPENS AT THE CAP IS A POLICY CHOICE, AND IT IS RECORDED, NOT SILENT.
// Before this, exceeding the planning bound paused the run and kept the
// worktree for a person. That is the right answer when the bound means "this
// loop is spinning". It is the wrong answer when the bound means "planning has
// had its share": there is a working requirement planner behind the adaptive
// cascade, and refusing to use it converts a partial planning failure into a
// total run failure. So the cap now falls through to that planner rather than
// pausing -- and the run says so, the ledger carries the capped route, and the
// resulting plan is never labelled a reviewed adaptive plan. Nothing is
// skipped quietly; a weaker plan is reported as a weaker plan.

const (
	// planningBudgetNumerator and planningBudgetDenominator give planning at
	// most five eighths of the attempt's rounds.
	//
	// The fraction is set from what the retained runs actually needed rather
	// than from taste. The best run reached 31 of 41 stages in 63 attempts, so
	// a planning share much below a half would cap runs that were converging.
	// A share above three quarters would leave coding and verification a
	// remainder too small to finish anything, which is the state being fixed.
	// Five eighths of sixty-four is forty planning rounds and twenty-four
	// reserved, which covers the six-phase cascade with repair rounds and
	// still leaves the delivery movements a usable window.
	planningBudgetNumerator   = 5
	planningBudgetDenominator = 8

	// minimumReservedRounds is the floor beneath the fraction. A small total
	// would otherwise round the reservation to something coding cannot use,
	// which reintroduces the starvation from the other end.
	minimumReservedRounds = 4

	// minimumPlanningRounds keeps the partition from starving planning when
	// the total is small. One phase of a six-phase cascade is not a plan.
	minimumPlanningRounds = 6
)

// attemptRoundBudget is one attempt's bounded rounds, partitioned by movement.
//
// Rounds rather than tokens or money: a round is what the cascade loop and the
// coding loop each consume one of, it is the unit every existing bound in this
// package is already expressed in, and it is the unit whose exhaustion the
// retained run reports actually name. Cost and token ceilings remain the
// budget ledger's, unchanged and independent -- this partition constrains who
// may spend, not how much a spend costs.
type attemptRoundBudget struct {
	// Total is the attempt's whole round allowance.
	Total uint32
	// PlanningCap is the most planning may spend. It is a hard ceiling, not a
	// target.
	PlanningCap uint32
	// Reserved is what coding and verification own from the start. Planning
	// consumption cannot touch it, by construction: PlanningCap + Reserved ==
	// Total, and planning is refused at PlanningCap.
	Reserved uint32
}

// newAttemptRoundBudget partitions a total into the planning cap and the
// delivery reservation.
//
// Degenerate totals are handled explicitly rather than by arithmetic accident.
// A total small enough that both floors cannot be met is split so planning
// still gets the larger share but never all of it: a reservation of zero is
// the exact condition this type exists to make impossible.
func newAttemptRoundBudget(total uint32) attemptRoundBudget {
	if total == 0 {
		return attemptRoundBudget{}
	}
	if total == 1 {
		// One round cannot be partitioned. Planning gets it, and the caller
		// learns from Reserved == 0 that there is no reservation to protect,
		// rather than from a silent division result.
		return attemptRoundBudget{Total: 1, PlanningCap: 1, Reserved: 0}
	}
	planning := total * planningBudgetNumerator / planningBudgetDenominator
	if planning < minimumPlanningRounds {
		planning = minimumPlanningRounds
	}
	if total-planning < minimumReservedRounds {
		if total > minimumReservedRounds {
			planning = total - minimumReservedRounds
		} else {
			// Too small for both floors: halve it, rounding planning's way,
			// and never leave the reservation empty.
			planning = total - total/2
			if planning >= total {
				planning = total - 1
			}
		}
	}
	if planning == 0 {
		planning = 1
	}
	return attemptRoundBudget{Total: total, PlanningCap: planning, Reserved: total - planning}
}

// attemptBudgetLedger tracks consumption against the partition.
//
// It distinguishes reserved-unspent from spent, because those are different
// facts and reporting them as one number is how the starvation went unnoticed:
// a run that spent everything and a run that never reached coding both showed
// as "budget consumed".
type attemptBudgetLedger struct {
	budget         attemptRoundBudget
	planningSpent  uint32
	deliverySpent  uint32
	planningCapped bool
}

func newAttemptBudgetLedger(total uint32) *attemptBudgetLedger {
	return &attemptBudgetLedger{budget: newAttemptRoundBudget(total)}
}

// admitPlanningRound charges one planning round if the cap allows it.
//
// The second result is the diagnostic for a refusal, which names the numbers
// rather than saying "budget exhausted": a run report that cannot say what the
// partition was cannot be argued with.
func (ledger *attemptBudgetLedger) admitPlanningRound() (bool, string) {
	if ledger == nil {
		return true, ""
	}
	if ledger.planningSpent >= ledger.budget.PlanningCap {
		ledger.planningCapped = true
		return false, fmt.Sprintf(
			"Adaptive planning reached its share of this attempt: %d of %d round(s), "+
				"with %d reserved for coding and verification that planning may not spend.",
			ledger.planningSpent, ledger.budget.PlanningCap, ledger.budget.Reserved,
		)
	}
	ledger.planningSpent++
	return true, ""
}

// spendDeliveryRound charges one coding or verification round against the
// reservation. It never refuses: the reservation is a floor for these
// movements, and the loops that consume it carry their own bounds.
func (ledger *attemptBudgetLedger) spendDeliveryRound() {
	if ledger == nil {
		return
	}
	ledger.deliverySpent++
}

// planningCapReached reports whether planning was stopped by the partition
// rather than by finishing.
func (ledger *attemptBudgetLedger) planningCapReached() bool {
	return ledger != nil && ledger.planningCapped
}

// reservedUnspent is the part of the delivery reservation still available.
//
// This is the number that proves the firewall held. After a capped planning
// movement it must equal the whole reservation: planning stopped without
// having touched it.
func (ledger *attemptBudgetLedger) reservedUnspent() uint32 {
	if ledger == nil {
		return 0
	}
	if ledger.deliverySpent >= ledger.budget.Reserved {
		return 0
	}
	return ledger.budget.Reserved - ledger.deliverySpent
}

// evidence renders the partition and its consumption for the stage ledger.
//
// Reserved-unspent and spent are separate keys on purpose. Collapsing them
// into one "remaining" figure is what made a starved run and a finished run
// look alike in the retained reports.
//
// The reservation-used-after-cap key replaces an earlier
// `planning_touched_reservation`, which reported `planningSpent > PlanningCap`.
// admitPlanningRound refuses at the cap before incrementing, so that condition
// was unreachable by construction: a reader who saw `false` learned nothing,
// and a reader who ever saw `true` would be looking at memory corruption
// mislabelled as budgeting. The replacement reports something the ledger can
// actually observe -- whether, once planning hit its share, the delivery
// movements went on to spend the rounds the partition held for them. It is the
// end-to-end signal that the firewall did its job: capped planning AND a
// delivery that used its window.
func (ledger *attemptBudgetLedger) evidence() map[string]any {
	if ledger == nil {
		return map[string]any{"attempt_round_budget": "unrecorded"}
	}
	return map[string]any{
		"attempt_rounds_total":     ledger.budget.Total,
		"planning_round_cap":       ledger.budget.PlanningCap,
		"planning_rounds_spent":    ledger.planningSpent,
		"planning_capped":          ledger.planningCapped,
		"delivery_rounds_reserved": ledger.budget.Reserved,
		"delivery_rounds_spent":    ledger.deliverySpent,
		"delivery_rounds_unspent":  ledger.reservedUnspent(),
		"reservation_intact":       ledger.deliverySpent == 0,
		"reservation_used_after_cap": ledger.planningCapped &&
			ledger.deliverySpent > 0,
	}
}
