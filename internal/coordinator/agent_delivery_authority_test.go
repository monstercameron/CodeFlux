package coordinator

import (
	"strings"
	"testing"

	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/pipeline"
	"codeflux.dev/codeflux/internal/storage"
)

// Delivery authority: a person is in the path for OWNERSHIP first, and then for
// SPEND.
//
// These tests pin the spend boundary, and they now say which workspace they are
// pinning it in. PIPE-147j made ownership a necessary condition ahead of price:
// every case below passes workspaceCoordinatorOwned explicitly, because in a
// user-owned workspace none of them would reach the spend rule at all. The
// ownership half is pinned in delivery_workspace_ownership_test.go, including
// the cross-case that a cheap run in somebody's repository still waits.

func cheapSpend() deliverySpendAuthority {
	return deliverySpendAuthority{ChargedMinorUnits: 12, Currency: "USD"}
}

// TestVerifiedWorkBelowTheSpendThresholdDeliversItself.
func TestVerifiedWorkBelowTheSpendThresholdDeliversItself(t *testing.T) {
	acceptance, delivery := reviewableWorkDeliveryDecision(false, cheapSpend(), workspaceCoordinatorOwned)
	// SKIPPED, not satisfied: `satisfied` on a stage named `human-acceptance`
	// asserts a person accepted the work. Nobody did. The ledger's own
	// vocabulary says `skipped` means "this run had no need of the stage",
	// which is what actually happened.
	if acceptance.State != pipeline.StateSkipped {
		t.Fatalf("human acceptance = %s, want skipped: an automatic path must not "+
			"claim manual approval", acceptance.State)
	}
	if !strings.Contains(acceptance.Detail, "nobody reviewed it") {
		t.Fatalf("detail = %q, want it to say plainly that no person reviewed the work",
			acceptance.Detail)
	}
	if !strings.Contains(delivery.Detail, "nobody received it") {
		t.Fatalf("delivery detail = %q, want it to name what it lacked", delivery.Detail)
	}
	// PIPE-004: human-acceptance and deliver "are decisions a run cannot make
	// for itself, so the only honest outcomes for them are blocked, skipped, or
	// not-implemented, never satisfied". The auto-accept policy changes who
	// waits, not what the ledger may assert.
	if delivery.State != pipeline.StateSkipped {
		t.Fatalf("delivery = %s, want skipped: a run cannot record a handover "+
			"to a person who never received the work", delivery.State)
	}
	if strings.Contains(acceptance.Detail, "sealed independent review") {
		t.Fatalf("ordinary work claimed planning evidence it lacks: %q", acceptance.Detail)
	}
}

// TestExpensiveWorkStillWaitsForAPerson.
//
// The one decision a run cannot make on its own behalf: authorising its own
// expensive delivery would make it the actor and the approver at once.
func TestExpensiveWorkStillWaitsForAPerson(t *testing.T) {
	expensive := deliverySpendAuthority{
		ChargedMinorUnits: HighValueDeliveryMinorUnits + 1, Currency: "USD",
	}
	acceptance, delivery := reviewableWorkDeliveryDecision(false, expensive, workspaceCoordinatorOwned)
	if acceptance.State != pipeline.StateBlocked || delivery.State != pipeline.StateBlocked {
		t.Fatalf("an expensive run granted itself authority: acceptance=%s delivery=%s",
			acceptance.State, delivery.State)
	}
	if !strings.Contains(delivery.Detail, "user accepts") {
		t.Fatalf("delivery does not name its required authority: %q", delivery.Detail)
	}

	// Exactly at the threshold is below the line, so the boundary is not
	// ambiguous in the direction that would surprise somebody.
	atLine := deliverySpendAuthority{
		ChargedMinorUnits: HighValueDeliveryMinorUnits, Currency: "USD",
	}
	if accepted, _ := reviewableWorkDeliveryDecision(false, atLine, workspaceCoordinatorOwned); accepted.State != pipeline.StateSkipped {
		t.Fatalf("a run exactly at the threshold was held: %s", accepted.State)
	}
}

// TestUnmeasuredSpendIsTreatedAsHighSpend.
//
// The asymmetry is the point: over-asking costs a person one review, and
// under-asking spends money nobody agreed to. A run that cannot say what it
// cost must not be able to deliver itself on the grounds that its unmeasured
// cost looked like zero.
func TestUnmeasuredSpendIsTreatedAsHighSpend(t *testing.T) {
	unknown := deliverySpendAuthority{AccountingUnknown: true}
	acceptance, delivery := reviewableWorkDeliveryDecision(false, unknown, workspaceCoordinatorOwned)
	if acceptance.State != pipeline.StateBlocked || delivery.State != pipeline.StateBlocked {
		t.Fatal("a run that cannot say what it spent delivered itself")
	}
	if !strings.Contains(acceptance.Detail, "cannot say what it spent") {
		t.Fatalf("the reason does not name the missing measurement: %q", acceptance.Detail)
	}
}

// TestSealedPlanReviewStillDoesNotImpersonateUserAcceptance.
//
// Unchanged in substance: the sealed review cleared the PLAN, and saying so
// remains necessary whichever way the spend question goes.
func TestSealedPlanReviewStillDoesNotImpersonateUserAcceptance(t *testing.T) {
	for name, spend := range map[string]deliverySpendAuthority{
		"cheap":     cheapSpend(),
		"expensive": {ChargedMinorUnits: HighValueDeliveryMinorUnits + 1, Currency: "USD"},
	} {
		acceptance, _ := reviewableWorkDeliveryDecision(true, spend, workspaceCoordinatorOwned)
		if !strings.Contains(acceptance.Detail, "cleared the plan") ||
			!strings.Contains(acceptance.Detail, "not the final implementation") {
			t.Errorf("%s: authority distinction is absent: %q", name, acceptance.Detail)
		}
	}
}

// TestSpendAuthorityFromSnapshotNeverReadsUnknownAsZero.
func TestSpendAuthorityFromSnapshotNeverReadsUnknownAsZero(t *testing.T) {
	unknown := storage.BudgetSnapshot{CostAccountingUnknown: true}
	if !spendAuthorityFromSnapshot(unknown).AccountingUnknown {
		t.Fatal("an unknown-accounting snapshot reported a measured spend")
	}
	// A zero denominator is the same problem wearing a different shape: it is
	// an unusable ratio, not a cost of nothing.
	zeroDenominator := storage.BudgetSnapshot{
		ChargedCost: storage.ExactMinorCost{Numerator: 900, Denominator: 0},
	}
	if !spendAuthorityFromSnapshot(zeroDenominator).AccountingUnknown {
		t.Fatal("an undividable cost was read as a measured spend")
	}
	measured := storage.BudgetSnapshot{
		ChargedCost: storage.ExactMinorCost{
			Numerator: 250, Denominator: 1, Currency: domain.CurrencyCode("USD"),
		},
	}
	authority := spendAuthorityFromSnapshot(measured)
	if authority.AccountingUnknown || authority.ChargedMinorUnits != 250 {
		t.Fatalf("authority = %+v, want a measured 250", authority)
	}
	if authority.requiresPersonalApproval() {
		t.Fatal("a measured 250 needed a person, and the threshold is 500")
	}
}
