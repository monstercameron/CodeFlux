package coordinator

import (
	"strings"
	"testing"

	"codeflux.dev/codeflux/internal/pipeline"
)

func TestLAD045_IdenticalCombinedRefinementEscalatesAfterTwoAllowances(t *testing.T) {
	tracker := newConvergence(pipeline.DefaultSettings())
	failure := "two direct tests, four input classes, and eighteen covered lines remain"
	if first := tracker.record("deterministic-refinement", failure, failure); first.Escalated != "" {
		t.Fatalf("one combined repair allowance escalated: %+v", first)
	}
	if second := tracker.record("deterministic-refinement", failure, failure); second.Escalated == "" {
		t.Fatalf("two unchanged combined repair allowances did not escalate: %+v", second)
	} else if !strings.Contains(second.Why, "2 times") {
		t.Fatalf("escalation describes the wrong threshold: %+v", second)
	}
}

func TestLAD045_ChangingCombinedRefinementRemainsProgress(t *testing.T) {
	tracker := newConvergence(pipeline.DefaultSettings())
	for _, failure := range []string{
		"four direct tests and eighteen covered lines remain",
		"two direct tests and nine different covered lines remain",
	} {
		if decision := tracker.record("deterministic-refinement", failure, failure); decision.Escalated != "" {
			t.Fatalf("changing combined debt escalated: %+v", decision)
		}
	}
}

func TestLAD045_CompletenessOnlyStillDoesNotBuyAReasoningEscalation(t *testing.T) {
	tracker := newConvergence(pipeline.DefaultSettings())
	for index := 0; index < pipeline.DefaultSettings().StallBeforeEscalation; index++ {
		if decision := tracker.record("completeness", "one comment remains", "one comment remains"); decision.Escalated != "" {
			t.Fatalf("completeness-only text escalated: %+v", decision)
		}
	}
}

func TestLAD045_ConfiguredThresholdBelowTwoRemainsAuthoritative(t *testing.T) {
	settings := pipeline.DefaultSettings()
	settings.StallBeforeEscalation = 1
	tracker := newConvergence(settings)
	if decision := tracker.record("deterministic-refinement", "unchanged batch", "unchanged batch"); decision.Escalated == "" {
		t.Fatalf("configured threshold of one was raised: %+v", decision)
	}
}
