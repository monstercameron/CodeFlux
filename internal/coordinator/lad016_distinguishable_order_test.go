package coordinator

import (
	"strings"
	"testing"
)

func TestLAD016_OrderingCaseRequiresDistinguishableElements(t *testing.T) {
	for _, candidate := range casesForType("[][]string") {
		if strings.Contains(candidate.Why, "order-sensitive behaviour") {
			t.Fatalf("nested zero-value samples cannot express reversal: %+v", candidate)
		}
	}

	found := false
	for _, candidate := range casesForType("[]string") {
		if !strings.Contains(candidate.Why, "order-sensitive behaviour") {
			continue
		}
		found = true
		if describesRatherThanQuotes(candidate.Shape) {
			t.Fatalf("a concrete composite shape was hidden behind prose: %q",
				candidate.Shape)
		}
		if !caseIsTried(candidate.Shape, []string{"TestOrder"}, candidate) {
			t.Fatalf("the exact synthesized literal was still called untried: %+v",
				candidate)
		}
	}
	if !found {
		t.Error("distinguishable string elements lost the order-sensitive probe")
	}
}
