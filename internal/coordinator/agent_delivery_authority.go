package coordinator

import "codeflux.dev/codeflux/internal/pipeline"

// deliveryGateDecision keeps evidence review and acceptance authority as two
// different facts. A sealed independent review can establish that the exact
// adaptive plan is fit to execute; it cannot speak for the user about the
// resulting implementation, nor can it hand that implementation over.
type deliveryGateDecision struct {
	State  pipeline.State
	Detail string
}

func reviewableWorkDeliveryDecision(
	sealedPlanReviewed bool,
) (deliveryGateDecision, deliveryGateDecision) {
	acceptanceDetail := "the implementation passed its required checks and is " +
		"ready for user review; acceptance remains an explicit person's decision"
	if sealedPlanReviewed {
		acceptanceDetail += "; the sealed independent review cleared the plan, " +
			"not the final implementation"
	}
	return deliveryGateDecision{
			State: pipeline.StateBlocked, Detail: acceptanceDetail,
		}, deliveryGateDecision{
			State:  pipeline.StateBlocked,
			Detail: "nothing is delivered before the user accepts the final implementation",
		}
}
