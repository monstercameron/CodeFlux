package codexmodel

import (
	"testing"

	"codeflux.dev/codeflux/internal/providers"
)

// TestCodexTransportPricesAsUnknownRatherThanZero pins tier-pricing audit
// finding F2 (2026-08-27) for a model NOBODY priced. The codex subscription
// is unmetered: there is no per-request charge CodeFlux can truthfully
// calculate on its own. Encoding that as a known zero produced 309 rung-6
// accounting rows with cost_known=1 at $0.00 beside 221,056 output tokens --
// a confident wrong number a report renders as if it were measured. The
// honest default is UnknownAmount: same fact, unrenderable as money.
func TestCodexTransportPricesAsUnknownRatherThanZero(t *testing.T) {
	model, err := New(Options{
		// Any resolvable executable works; Price() never runs a turn.
		Executable: "go", Model: "fixture",
	})
	if err != nil {
		t.Fatal(err)
	}
	price := model.Price()
	for name, amount := range map[string]providers.ExactAmount{
		"input":       price.Input,
		"cached":      price.CachedInput,
		"cache-write": price.CacheWrite,
		"output":      price.Output,
		"reasoning":   price.Reasoning,
	} {
		if amount.Known {
			t.Errorf("the %s rate is a known %d/%d; an unmetered subscription "+
				"has no per-request charge of its own, and a known zero renders "+
				"as $0.00 beside real token counts", name, amount.Numerator, amount.Denominator)
		}
	}
}

// TestCodexTransportCarriesTheCallersShadowRates pins the operator ruling of
// 2026-08-27: subscription turns ARE tracked at the model's market/API rates
// so spend is comparable across transports -- the caller states the rates
// and the model carries them verbatim, no rounding, no second tier table in
// this package.
func TestCodexTransportCarriesTheCallersShadowRates(t *testing.T) {
	rate := func(centsPerMillion int64) providers.ExactAmount {
		amount, err := providers.NewExactAmount("USD", centsPerMillion, 100_000_000)
		if err != nil {
			t.Fatal(err)
		}
		return amount
	}
	stated := providers.TokenPrice{
		Input: rate(500), CachedInput: rate(50),
		CacheWrite: rate(625), Output: rate(3000), Reasoning: rate(3000),
	}
	model, err := New(Options{
		Executable: "go", Model: "fixture", Price: stated,
	})
	if err != nil {
		t.Fatal(err)
	}
	carried := model.Price()
	for name, pair := range map[string][2]providers.ExactAmount{
		"input":       {carried.Input, stated.Input},
		"cached":      {carried.CachedInput, stated.CachedInput},
		"cache-write": {carried.CacheWrite, stated.CacheWrite},
		"output":      {carried.Output, stated.Output},
		"reasoning":   {carried.Reasoning, stated.Reasoning},
	} {
		if pair[0] != pair[1] {
			t.Errorf("the %s rate is %+v, not the caller's stated %+v; the "+
				"shadow price must be carried verbatim so the accounting row "+
				"means what the operator ruled it means", name, pair[0], pair[1])
		}
	}
}
