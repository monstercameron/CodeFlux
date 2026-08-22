package repair

import (
	"math"
	"testing"
)

// PIPE-148i. The routing comparison used binary floating point for currency,
// which the repository forbids, and it did so in the place the rule most
// matters: a comparison between candidates. These tests pin the two properties
// that follow from making it exact.

func routingEstimate(model ModelClass, costMicros int64, attempts, probability float64) ModelEstimate {
	return ModelEstimate{
		Model:                 model,
		ExpectedAttempts:      attempts,
		CostPerAttemptMicros:  costMicros,
		AcceptanceProbability: probability,
		Supports:              []FailureKind{FailurePatchIncomplete},
	}
}

// TestPIPE148i_CloseCandidatesOrderDeterministically is the defect itself.
//
// Two candidates whose true expected costs differ by a tiny amount must order
// by cost. Under the float multiply they could compare equal -- and then the
// rank tie-break at the comparison site decided a question that was never a
// tie, which is the "flip between models" the ticket names.
func TestPIPE148i_CloseCandidatesOrderDeterministically(t *testing.T) {
	// Costs chosen so the product is large enough that float64 cannot hold the
	// difference between them exactly: 2^53 is where float64 stops counting
	// integers one at a time.
	const huge = int64(1) << 53
	cheaper := routingEstimate(ModelStrongCoding, huge, 1, 1)
	dearer := routingEstimate(ModelHighestReasoning, huge+1, 1, 1)

	decision, err := RouteModel(FailurePatchIncomplete, []ModelEstimate{dearer, cheaper})
	if err != nil {
		t.Fatalf("route: %v", err)
	}
	if decision.Model != ModelStrongCoding {
		t.Fatalf("model = %v, want the cheaper candidate; a one-micro difference "+
			"above 2^53 is exactly what float arithmetic loses", decision.Model)
	}
	if decision.ExpectedCostToAcceptanceMicros != huge {
		t.Fatalf("expected cost = %d, want %d", decision.ExpectedCostToAcceptanceMicros, huge)
	}

	// Order of presentation must not change the answer.
	reversed, err := RouteModel(FailurePatchIncomplete, []ModelEstimate{cheaper, dearer})
	if err != nil {
		t.Fatalf("route reversed: %v", err)
	}
	if reversed.Model != decision.Model {
		t.Fatalf("presentation order changed the route: %v then %v", decision.Model, reversed.Model)
	}
}

// TestPIPE148i_ATrueTieIsBrokenByRankNotByRoundingOrder. The rank tie-break
// still exists and still decides -- but now only when the costs are genuinely
// equal, which is the only case it was ever meant to cover.
func TestPIPE148i_ATrueTieIsBrokenByRankNotByRoundingOrder(t *testing.T) {
	first := routingEstimate(ModelHighestReasoning, 1_000, 2, 0.5)
	second := routingEstimate(ModelStrongCoding, 1_000, 2, 0.5)

	decision, err := RouteModel(FailurePatchIncomplete, []ModelEstimate{first, second})
	if err != nil {
		t.Fatalf("route: %v", err)
	}
	if decision.Model != ModelStrongCoding {
		t.Fatalf("model = %v, want the lower rank on a true tie", decision.Model)
	}
	if decision.ExpectedCostToAcceptanceMicros != 4_000 {
		t.Fatalf("expected cost = %d, want 1000 * 2 / 0.5", decision.ExpectedCostToAcceptanceMicros)
	}
}

// TestPIPE148i_TheRoundingRuleIsTruncationTowardZero pins the documented rule.
// A reported figure that rounded up could exceed a budget line a reader then
// checks it against.
func TestPIPE148i_TheRoundingRuleIsTruncationTowardZero(t *testing.T) {
	// 10 / 3 = 3.333...; truncation reports 3.
	estimate := routingEstimate(ModelStrongCoding, 10, 1, 3)
	// Probability above 1 is refused by RouteModel, so exercise the helper.
	estimate.AcceptanceProbability = 1
	estimate.ExpectedAttempts = 1.0 / 3.0
	exact, ok := expectedCostToAcceptanceMicros(estimate)
	if !ok {
		t.Fatal("a finite estimate was declined")
	}
	if got := truncateRatToMicros(exact); got != 3 {
		t.Fatalf("truncated = %d, want 3 (10 * 1/3, truncated toward zero)", got)
	}
}

// TestPIPE148i_NonFiniteInputsAreDeclinedRatherThanZeroed. NaN and the
// infinities are representable as float64 and are not representable as
// rationals; treating a nil conversion as zero would make an infinite cost
// look free, which is the one answer that routes work toward it.
func TestPIPE148i_NonFiniteInputsAreDeclinedRatherThanZeroed(t *testing.T) {
	for name, estimate := range map[string]ModelEstimate{
		"NaN attempts":      routingEstimate(ModelStrongCoding, 1_000, math.NaN(), 1),
		"infinite attempts": routingEstimate(ModelStrongCoding, 1_000, math.Inf(1), 1),
		"NaN probability":   routingEstimate(ModelStrongCoding, 1_000, 1, math.NaN()),
		"zero probability":  routingEstimate(ModelStrongCoding, 1_000, 1, 0),
	} {
		if _, ok := expectedCostToAcceptanceMicros(estimate); ok {
			t.Fatalf("%s was accepted", name)
		}
	}
}

// TestPIPE148i_AnUnrepresentableCostReportsTheCeilingNotAWrap. Wrapping would
// produce a small number for an enormous cost, which would route work toward
// the most expensive candidate available.
func TestPIPE148i_AnUnrepresentableCostReportsTheCeilingNotAWrap(t *testing.T) {
	estimate := routingEstimate(ModelStrongCoding, math.MaxInt64, 1_000_000, 1)
	exact, ok := expectedCostToAcceptanceMicros(estimate)
	if !ok {
		t.Fatal("a large but finite estimate was declined")
	}
	if got := truncateRatToMicros(exact); got != math.MaxInt64 {
		t.Fatalf("truncated = %d, want the ceiling rather than a wrapped value", got)
	}
}

// TestPIPE148i_NoFloatArithmeticRemainsInTheCostPath is the rule itself.
func TestPIPE148i_NoFloatArithmeticRemainsInTheCostPath(t *testing.T) {
	// A candidate whose cost is exactly representable, computed two ways: if
	// any float multiply survived, a value beyond 2^53 would come back rounded.
	const beyondFloat = int64(1)<<53 + 3
	estimate := routingEstimate(ModelStrongCoding, beyondFloat, 1, 1)
	exact, ok := expectedCostToAcceptanceMicros(estimate)
	if !ok {
		t.Fatal("estimate declined")
	}
	if got := truncateRatToMicros(exact); got != beyondFloat {
		t.Fatalf("cost came back as %d, want %d exactly; a float multiply is still in the path",
			got, beyondFloat)
	}
}
