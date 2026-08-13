package coordinator

import (
	"strings"
	"testing"

	"codeflux.dev/codeflux/internal/pipeline"
)

func TestSealedPlanReviewDoesNotImpersonateUserAcceptance(t *testing.T) {
	acceptance, delivery := reviewableWorkDeliveryDecision(true)
	if acceptance.State != pipeline.StateBlocked {
		t.Fatalf("human acceptance = %s, want blocked pending user", acceptance.State)
	}
	if delivery.State != pipeline.StateBlocked {
		t.Fatalf("delivery = %s, want blocked pending acceptance", delivery.State)
	}
	if !strings.Contains(acceptance.Detail, "cleared the plan") ||
		!strings.Contains(acceptance.Detail, "not the final implementation") {
		t.Fatalf("authority distinction is absent: %q", acceptance.Detail)
	}
	if !strings.Contains(delivery.Detail, "user accepts") {
		t.Fatalf("delivery does not name its required authority: %q", delivery.Detail)
	}
}

func TestOrdinaryVerifiedWorkAlsoWaitsForUserAcceptance(t *testing.T) {
	acceptance, delivery := reviewableWorkDeliveryDecision(false)
	if acceptance.State != pipeline.StateBlocked ||
		delivery.State != pipeline.StateBlocked {
		t.Fatalf("automated run granted authority: acceptance=%s delivery=%s",
			acceptance.State, delivery.State)
	}
	if strings.Contains(acceptance.Detail, "sealed independent review") {
		t.Fatalf("ordinary work claimed planning evidence it lacks: %q",
			acceptance.Detail)
	}
}
