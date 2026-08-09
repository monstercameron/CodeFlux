package coordinator

import (
	"reflect"
	"testing"

	"codeflux.dev/codeflux/internal/pipeline"
	"codeflux.dev/codeflux/internal/providers"
)

func TestLAD050CodexExecTransportUsesSubscriptionPricing(t *testing.T) {
	t.Setenv(ModelTransportEnvironment, "codex-exec")
	model, err := newDefaultAgentModel(
		"this-api-key-must-not-be-used",
		pipeline.Rung{Model: pipeline.ModelLuna, Effort: pipeline.EffortLow}.String(),
		"",
	)
	if err != nil {
		t.Fatal(err)
	}
	if identity := model.Identity(); identity.Provider.Adapter != "codex-cli" ||
		identity.Provider.ProviderVersion != "chatgpt-auth" {
		t.Fatalf("Codex transport identity = %+v", identity)
	}
	priced, ok := model.(pricedModel)
	if !ok {
		t.Fatal("Codex transport does not expose its non-metered price")
	}
	if price := priced.Price(); !price.Input.Known || price.Input.Numerator != 0 ||
		!price.Output.Known || price.Output.Numerator != 0 {
		t.Fatalf("Codex subscription price = %+v", price)
	}
}

func TestLAD050PublishedRatesAreBoundToEveryDefaultModel(t *testing.T) {
	tests := []struct {
		model                        string
		input, cached, write, output int64
	}{
		{pipeline.ModelLuna, 100, 10, 125, 600},
		{pipeline.ModelTerra, 200, 20, 250, 1200},
		{pipeline.ModelSol, 500, 50, 625, 3000},
	}
	for _, test := range tests {
		t.Run(test.model, func(t *testing.T) {
			model, err := newDefaultAgentModel(
				"test-key", pipeline.Rung{Model: test.model, Effort: pipeline.EffortLow}.String(), "",
			)
			if err != nil {
				t.Fatal(err)
			}
			priced, ok := model.(pricedModel)
			if !ok {
				t.Fatal("default OpenAI model does not expose its price")
			}
			want := providers.TokenPrice{
				Input:       centsPerMillion(t, test.input),
				CachedInput: centsPerMillion(t, test.cached),
				CacheWrite:  centsPerMillion(t, test.write),
				Output:      centsPerMillion(t, test.output),
				Reasoning:   centsPerMillion(t, test.output),
			}
			if got := priced.Price(); !reflect.DeepEqual(got, want) {
				t.Fatalf("price = %+v, want %+v", got, want)
			}
		})
	}
}

func centsPerMillion(t *testing.T, cents int64) providers.ExactAmount {
	t.Helper()
	amount, err := providers.NewExactAmount("USD", cents, 100_000_000)
	if err != nil {
		t.Fatal(err)
	}
	return amount
}
