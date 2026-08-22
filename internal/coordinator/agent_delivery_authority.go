package coordinator

import (
	"fmt"

	"codeflux.dev/codeflux/internal/pipeline"
	"codeflux.dev/codeflux/internal/storage"
)

// deliveryGateDecision keeps evidence review and acceptance authority as two
// different facts. A sealed independent review can establish that the exact
// adaptive plan is fit to execute; it cannot speak for the user about the
// resulting implementation, nor can it hand that implementation over.
type deliveryGateDecision struct {
	State  pipeline.State
	Detail string
}

// HighValueDeliveryMinorUnits is the charged spend above which delivery still
// needs a person.
//
// DECLARED, NOT FITTED. Nothing has measured where the line between "routine"
// and "worth a person's attention" actually falls for this harness, so this is
// a first-principles default rather than a calibrated one, and it should be
// replaced by a settings value the moment anybody has a distribution to fit it
// against. Five units of the major currency: high enough that ordinary rungs
// deliver themselves, low enough that a run which quietly consumed a large
// budget cannot hand its own work over.
const HighValueDeliveryMinorUnits = 500

// deliverySpendAuthority is what the delivery gate knows about what a run cost.
type deliverySpendAuthority struct {
	// ChargedMinorUnits is settled spend in minor currency units.
	ChargedMinorUnits int64
	// AccountingUnknown is true when the run cannot say what it spent.
	AccountingUnknown bool
	// Currency is carried for the message only; the threshold is applied in
	// minor units of whatever currency the budget is denominated in.
	Currency string
}

// spendAuthorityFromSnapshot reads what a budget snapshot says was charged.
//
// A snapshot whose cost accounting is unknown, or whose denominator cannot be
// divided, reports AccountingUnknown rather than a zero — MEM-064's rule
// applied to money, and it is the direction that matters: an unmeasured spend
// read as zero would let the single most expensive run in the system deliver
// itself on the grounds that it appeared to cost nothing.
func spendAuthorityFromSnapshot(snapshot storage.BudgetSnapshot) deliverySpendAuthority {
	authority := deliverySpendAuthority{
		Currency: string(snapshot.ChargedCost.Currency),
	}
	if snapshot.CostAccountingUnknown || snapshot.ChargedCost.Denominator == 0 {
		authority.AccountingUnknown = true
		return authority
	}
	authority.ChargedMinorUnits = snapshot.ChargedCost.Numerator / snapshot.ChargedCost.Denominator
	return authority
}

// requiresPersonalApproval reports whether this spend is a person's decision.
func (authority deliverySpendAuthority) requiresPersonalApproval() bool {
	return authority.AccountingUnknown ||
		authority.ChargedMinorUnits > HighValueDeliveryMinorUnits
}

// reviewableWorkDeliveryDecision decides acceptance and delivery for a run
// whose hard gates all held.
//
// A PERSON IS NO LONGER IN THE PATH BY DEFAULT. This gate used to block both
// stages unconditionally, on the reasoning that acceptance "is not a judgement
// this run is entitled to make" -- but a run that reached here compiled, passed
// every required check, and matched its acceptance example, and the gate had
// already been given every mechanical answer it was going to get. Blocking
// there did not add a judgement; it added a queue, and it is what left every
// ladder run terminating paused with nothing accepted, nothing delivered, and
// nothing learned downstream of acceptance.
//
// What a person is still needed for is SPEND, because that is the one decision
// the run genuinely cannot make on its own behalf: a run authorising its own
// expensive delivery is the actor and the approver at once. So the gate now
// asks a single question -- did this cost enough to be somebody's decision --
// and answers everything else itself.
//
// Unknown spend counts as high spend. That asymmetry is deliberate: over-asking
// costs a person one review, and under-asking spends money nobody agreed to.
func reviewableWorkDeliveryDecision(
	sealedPlanReviewed bool,
	spend deliverySpendAuthority,
	ownership workspaceOwnership,
) (deliveryGateDecision, deliveryGateDecision) {
	// PIPE-147j. OWNERSHIP FIRST, AND IT IS NOT NEGOTIABLE BY PRICE.
	//
	// The spend rule below answers "is this expensive enough to be somebody's
	// decision". It was the only rule, which meant a cheap run against a
	// person's own repository accepted and released their code on the strength
	// of having been cheap. That is the wrong question to have asked first.
	//
	// A user repository is never delivered automatically at any cost. The check
	// is here rather than folded into requiresPersonalApproval so that it
	// cannot be traded off against the threshold by a later edit that adjusts
	// the price: there is no price at which somebody else's repository becomes
	// the run's to hand over.
	if !ownership.permitsAutomaticDelivery() {
		acceptanceDetail := "the implementation passed its required checks and is " +
			"ready for user review; acceptance is a person's decision here because " +
			"this run operated in a workspace the coordinator does not own, and no " +
			"cost is low enough to make somebody else's repository the run's to accept"
		if sealedPlanReviewed {
			acceptanceDetail += "; the sealed independent review cleared the plan, " +
				"not the final implementation"
		}
		return deliveryGateDecision{
				State: pipeline.StateBlocked, Detail: acceptanceDetail,
			}, deliveryGateDecision{
				State: pipeline.StateBlocked,
				Detail: "nothing in a workspace the coordinator does not own is " +
					"delivered before the user accepts the final implementation",
			}
	}
	if spend.requiresPersonalApproval() {
		reason := fmt.Sprintf("this run charged %d %s in minor units, above the %d "+
			"that deliver themselves", spend.ChargedMinorUnits, spend.Currency,
			HighValueDeliveryMinorUnits)
		if spend.AccountingUnknown {
			reason = "this run cannot say what it spent, and an unmeasured cost is " +
				"treated as a high one rather than as nothing"
		}
		acceptanceDetail := "the implementation passed its required checks and is " +
			"ready for user review; acceptance is a person's decision here because " +
			reason
		if sealedPlanReviewed {
			acceptanceDetail += "; the sealed independent review cleared the plan, " +
				"not the final implementation"
		}
		return deliveryGateDecision{
				State: pipeline.StateBlocked, Detail: acceptanceDetail,
			}, deliveryGateDecision{
				State: pipeline.StateBlocked,
				Detail: "nothing at this cost is delivered before the user accepts " +
					"the final implementation",
			}
	}

	// SKIPPED, NOT SATISFIED, and the distinction is the whole of this branch.
	//
	// The ledger's vocabulary already draws it: `skipped` means "this run had no
	// need of the stage". That is exactly true here -- no person was required --
	// whereas `satisfied` on a stage named `human-acceptance` asserts a person
	// accepted the work, which nobody did. Recording the automatic path as
	// satisfied made the run claim manual approval it never had, and a reader
	// auditing who signed off would have found a name that does not exist.
	acceptanceDetail := "no person was required: the implementation passed every " +
		"required check and its cost is below the threshold that needs one, so " +
		"acceptance was automatic and nobody reviewed it"
	if sealedPlanReviewed {
		acceptanceDetail += "; the sealed independent review cleared the plan, " +
			"not the final implementation"
	}
	return deliveryGateDecision{
			State: pipeline.StateSkipped, Detail: acceptanceDetail,
		}, deliveryGateDecision{
			// SKIPPED for the same reason, and PIPE-004 states it directly:
			// human-acceptance and deliver "are decisions a run cannot make for
			// itself, so the only honest outcomes for them are blocked,
			// skipped, or not-implemented, never satisfied". The policy that
			// cheap verified work does not wait for a person is the operator's
			// to set; recording it as `satisfied` would additionally have the
			// ledger assert a handover to someone that never happened.
			State: pipeline.StateSkipped,
			Detail: "released without a handover: every required gate held and " +
				"the run's cost is within the bound that does not wait for a " +
				"person, so nobody received it",
		}
}
