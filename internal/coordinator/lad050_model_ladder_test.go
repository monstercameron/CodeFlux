package coordinator

import (
	"os"
	"reflect"
	"strings"
	"testing"

	"codeflux.dev/codeflux/internal/pipeline"
	"codeflux.dev/codeflux/internal/providers"
)

// TestLAD050CodexExecTransportIsShadowPricedAtTierRates replaces the pin that
// required the codex transport to report a KNOWN price of zero.
//
// That pin encoded the old answer to a real question -- the ChatGPT
// subscription is unmetered, so no per-request charge exists -- and the answer
// was wrong in a specific way the tier-pricing audit measured: rung 6 retains
// 309 accounting rows carrying cost_known=1 at $0.00 beside 221k output
// tokens. A confident zero is not "this was free", it is a cost report that
// reads as measured and is not.
//
// The operator ruled on 2026-08-27 that subscription turns are tracked at the
// model's market/API rates, because an invisible cost layer is still a cost.
// So the property now is that BOTH transports price from the one tier table:
// the same rung costs the same either way, which is what makes a codex run and
// an API run comparable. It is shadow pricing, not a claim the subscription
// billed per request.
func TestLAD050CodexExecTransportIsShadowPricedAtTierRates(t *testing.T) {
	for _, test := range []struct {
		model                        string
		input, cached, write, output int64
	}{
		{pipeline.ModelLuna, 100, 10, 125, 600},
		{pipeline.ModelTerra, 200, 20, 250, 1200},
		{pipeline.ModelSol, 500, 50, 625, 3000},
	} {
		t.Run(test.model, func(t *testing.T) {
			t.Setenv(ModelTransportEnvironment, "codex-exec")
			model, err := newDefaultAgentModel(
				"this-api-key-must-not-be-used",
				pipeline.Rung{Model: test.model, Effort: pipeline.EffortLow}.String(),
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
				t.Fatal("Codex transport does not expose its shadow price")
			}
			want := providers.TokenPrice{
				Input:       centsPerMillion(t, test.input),
				CachedInput: centsPerMillion(t, test.cached),
				CacheWrite:  centsPerMillion(t, test.write),
				Output:      centsPerMillion(t, test.output),
				Reasoning:   centsPerMillion(t, test.output),
			}
			got := priced.Price()
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("codex shadow price = %+v, want the tier rates %+v",
					got, want)
			}
			// The specific regression this replaces: a known zero.
			if got.Output.Known && got.Output.Numerator == 0 {
				t.Error("codex output is priced at a confident zero again, " +
					"which reports spend as measured and free at the same time")
			}
		})
	}
}

// TestLAD050TheRateTableIsPricedBeforeTheTransportIsChosen pins the hoist that
// made one table serve both transports.
//
// WHY THIS IS STRUCTURAL AND NOT A CALL. The property worth having is that an
// unpriced tier cannot dispatch on either transport. It cannot be reached at
// run time: ParseRung refuses any model outside pipeline.KnownModels() before
// the rate table is consulted, so the only input that would exercise the
// refusal arm is a model that is BOTH known and unpriced -- the exact state
// TestModelTierPricing_EveryKnownModelHasExplicitRates exists to prevent.
//
// A run-time test here would therefore pass for the wrong reason. It was
// written that way first, and deleting the refusal arm did not fail it, which
// is what a pin proving nothing looks like. What IS checkable, and is what the
// hoist actually changed, is the ORDER: the rate table and its refusal sit
// above the transport branch, so codex-exec cannot route around them.
func TestLAD050TheRateTableIsPricedBeforeTheTransportIsChosen(t *testing.T) {
	source, err := os.ReadFile("agent_execution.go")
	if err != nil {
		t.Fatal(err)
	}
	// Scoped to the constructor. agent_execution.go names
	// usesCodexExecTransport in three other functions, and an unscoped search
	// finds one of those instead -- which this pin did on its first run,
	// reporting a fault in code that was correct.
	whole := string(source)
	functionStart := strings.Index(
		whole, "func newDefaultAgentModelWithTimeoutAndAudit(")
	if functionStart < 0 {
		t.Fatal("the default-model constructor is gone; this pin no longer " +
			"describes how models are built")
	}
	text := whole[functionStart:]
	table := strings.Index(text, "input, cached, cacheWrite, output := int64(")
	refusal := strings.Index(text, "has no rate table entry")
	branch := strings.Index(text, "if usesCodexExecTransport() {")
	if table < 0 || refusal < 0 || branch < 0 {
		t.Fatal("the rate table, its refusal, or the transport branch is gone; " +
			"this pin no longer describes how models are constructed")
	}
	if table > branch || refusal > branch {
		t.Error("the transport branch is chosen before the rate table is " +
			"built, so the codex path can construct a model the table never " +
			"priced -- which is how subscription turns came to report a " +
			"confident $0.00")
	}
	// Both constructors must take their price from the one hoisted value
	// rather than building a second table of their own.
	if strings.Count(text, "Price:          price,")+
		strings.Count(text, "Price: price,")+
		strings.Count(text, "PromptAudit: audit, Price: price,") < 2 {
		t.Error("the two transports do not both price from the hoisted table; " +
			"a second rate table has appeared, and the two will drift")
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
