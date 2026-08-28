package providers

import (
	"testing"
	"time"
)

func TestUSDPerMillionRateCostsOneDollarAtOneMillionTokens(t *testing.T) {
	rate, err := NewExactAmount("USD", 1, 1)
	if err != nil {
		t.Fatal(err)
	}
	snapshot := PriceSnapshot{Price: TokenPrice{Input: rate}, EffectiveAt: time.Unix(1, 0)}
	cost := snapshot.Cost(Usage{Known: true, InputTokens: 1_000_000})
	if !cost.Known || cost.Currency != "USD" || cost.Numerator != 1 || cost.Denominator != 1 {
		t.Fatalf("$1/million did not cost exactly $1: %#v", cost)
	}
}
