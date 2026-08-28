package coordinator

import (
	"testing"

	"codeflux.dev/codeflux/internal/providers"
)

func TestProviderPricesConvertUSDPerMillionToMinorUnitsPerToken(t *testing.T) {
	oneDollar, err := providers.NewExactAmount("USD", 1, 1)
	if err != nil {
		t.Fatal(err)
	}
	currency, components := providerPrices(providers.TokenPrice{Input: oneDollar})
	if string(currency) != "USD" || len(components) != 1 {
		t.Fatalf("unexpected price conversion: %s %#v", currency, components)
	}
	if components[0].MinorNumerator != 100 || components[0].TokenDenominator != 1_000_000 {
		t.Fatalf("$1/million became %d/%d minor units per token", components[0].MinorNumerator, components[0].TokenDenominator)
	}
}

func TestProviderStorageCostUsesMinorUnitsAndPerMillionScale(t *testing.T) {
	oneDollar, err := providers.NewExactAmount("USD", 1, 1)
	if err != nil {
		t.Fatal(err)
	}
	cost, err := providerStorageCost(providers.TokenPrice{Input: oneDollar}, providers.Usage{Known: true, InputTokens: 1_000_000})
	if err != nil {
		t.Fatal(err)
	}
	if cost == nil || cost.Numerator != 100 || cost.Denominator != 1 || string(cost.Currency) != "USD" {
		t.Fatalf("$1/million did not become exactly 100 minor units: %#v", cost)
	}
}
