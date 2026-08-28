package coordinator

import (
	"os"
	"regexp"
	"strings"
	"testing"

	"codeflux.dev/codeflux/internal/openaimodel"
	"codeflux.dev/codeflux/internal/pipeline"
	"codeflux.dev/codeflux/internal/policy"
)

// Model-tier pricing and tracking, pinned.
//
// The three tiers (Luna, Terra, Sol) are priced by a switch in
// newDefaultAgentModelWithTimeoutAndAudit, and the audit that produced this
// file found the rates are asserted NOWHERE ELSE: not in docs/plan.md, not in
// a ladder config, not in any pricing document. The switch is the only place
// the numbers exist, which makes it the canonical source by default rather
// than by decision.
//
// So these tests are that source, written down. They do not make the rates
// correct — nothing in this repository can, because no authority to check them
// against is committed — but they make a change to them DELIBERATE, and they
// bind the tier list to the pricing cases so a fourth tier cannot be added
// without rates.

// pricingSwitchRegion is the text of the rate table, isolated from the rest of
// agent_execution.go so a test asserts about pricing and not about whatever
// else that file happens to contain.
//
// Read from source rather than exercised directly: the switch sits inside a
// constructor that wants an API key and builds a live model, and the property
// under test — that every known tier has a case — is a property of the code
// rather than of one call's result.
func pricingSwitchRegion(t *testing.T) string {
	t.Helper()
	source, err := os.ReadFile("agent_execution.go")
	if err != nil {
		t.Fatalf("reading agent_execution.go: %v", err)
	}
	text := string(source)
	start := strings.Index(text, "input, cached, cacheWrite, output := int64(")
	if start < 0 {
		t.Fatal("the rate table's initializer is gone; this pin no longer " +
			"describes how tiers are priced and must be rewritten against " +
			"whatever replaced it")
	}
	end := strings.Index(text[start:], "return openaimodel.New(")
	if end < 0 {
		t.Fatal("the rate table is no longer followed by the model " +
			"construction it prices")
	}
	return text[start : start+end]
}

// TestModelTierPricing_EveryKnownModelHasExplicitRates is the binding the
// audit found missing.
//
// pipeline.KnownModels() and the pricing switch live in different packages
// with nothing holding them together. ParseRung refuses a model outside
// KnownModels(), so a TYPO cannot reach the switch — but ADDING a tier can:
// a fourth model added to KnownModels() parses fine, reaches this switch,
// matches no case, and is silently priced at Luna's rates, which are the
// cheapest. The budget the product enforces would then be enforcing a number
// that was never true for that tier.
//
// That is the confident-wrong-number class: not a crash, not an unknown, but a
// specific figure that looks measured and is not.
//
// PIPE-167/F1 closed it, and this pin moved with it. The switch no longer has
// a fallthrough at all: every tier has its own case, Luna included, and the
// unmatched arm REFUSES. So what is pinned here is now the stronger property
// -- every known model is priced explicitly, and a tier added without rates
// cannot dispatch at all rather than dispatching at the cheapest rates.
func TestModelTierPricing_EveryKnownModelHasExplicitRates(t *testing.T) {
	region := pricingSwitchRegion(t)

	// The identifier each model string is declared under, read from the
	// declaration itself so a rename cannot desynchronise this test.
	declarations := regexp.MustCompile(`(Model[A-Za-z]+)\s*=\s*"([^"]+)"`)
	source, err := os.ReadFile("../pipeline/escalation.go")
	if err != nil {
		t.Fatalf("reading escalation.go: %v", err)
	}
	identifier := map[string]string{}
	for _, match := range declarations.FindAllStringSubmatch(string(source), -1) {
		identifier[match[2]] = match[1]
	}

	// Exactly one tier may be priced by falling through to the initializer,
	// and it must be the cheapest — a fallthrough to an expensive tier would
	// over-bill and a fallthrough to the cheapest under-bills, but only one of
	// them is the arrangement anybody documented.
	var defaulted []string
	for _, model := range pipeline.KnownModels() {
		name, declared := identifier[model]
		if !declared {
			t.Errorf("%q is a known model with no exported constant; every "+
				"tier name must resolve through pipeline's own declaration",
				model)
			continue
		}
		if !strings.Contains(region, "case pipeline."+name+":") {
			defaulted = append(defaulted, model)
		}
	}

	if len(defaulted) != 0 {
		t.Errorf("these known tiers reach the pricing switch with no case of "+
			"their own: %v. A tier added to pipeline.KnownModels() without "+
			"rates here cannot be priced, so give it a case beside the "+
			"others", defaulted)
	}

	// The other half of the property, and the half that makes the first one
	// safe: what happens to a model that matches nothing. Pricing it at the
	// initializer's rates would be a confident wrong number, so the arm has to
	// refuse. This reads the region rather than calling the constructor
	// because reaching the arm at run time would need a model that is in
	// KnownModels() and unpriced -- the exact state this pin exists to
	// prevent.
	if !strings.Contains(region, "default:") {
		t.Error("the pricing switch has no unmatched arm. A model that " +
			"matches no case is then priced at the initializer's rates, " +
			"which is the silent cheapest-tier billing this pin exists to " +
			"stop")
	}
	if !strings.Contains(region, "has no rate table entry") {
		t.Error("the pricing switch's unmatched arm no longer refuses. A " +
			"known-but-unpriced tier must fail to dispatch rather than bill " +
			"at a rate nobody set for it")
	}
}

// TestModelTierPricing_TheRateTableIsTheOnlyCanonicalSource writes the rates
// down where a reviewer can see them change.
//
// Every number here is cents per million tokens at a scale of 100_000_000, and
// the audit could find no other statement of them anywhere in the repository.
// Until a pricing document exists, changing a rate should require changing
// this test too — which is the whole point: a silent edit to a billing figure
// is exactly the change that should not be silent.
func TestModelTierPricing_TheRateTableIsTheOnlyCanonicalSource(t *testing.T) {
	region := pricingSwitchRegion(t)

	for _, expected := range []struct {
		tier  string
		rates string
	}{
		{"Luna (initializer)", "int64(100), int64(10), int64(125), int64(600)"},
		{"Terra", "200, 20, 250, 1200"},
		{"Sol", "500, 50, 625, 3000"},
	} {
		if !strings.Contains(region, expected.rates) {
			t.Errorf("%s no longer prices at %q. If the rate genuinely "+
				"changed, update this pin deliberately and say where the new "+
				"figure came from; the repository states these numbers "+
				"nowhere else", expected.tier, expected.rates)
		}
	}

	// The scale is part of the rate: the same integers at a different
	// denominator are a different price by a factor of a hundred.
	source, err := os.ReadFile("agent_execution.go")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(source), `NewExactAmount("USD", cents, 100)`) ||
		!strings.Contains(string(source), `UnitVersion: "usd-per-million-tokens-v1"`) {
		t.Error("the per-million scale changed; every rate above now means " +
			"something different")
	}
}

// TestModelTierPricing_ReasoningIsPricedAsOutputDeliberately states an
// intention the code applies and never explains.
//
// Reasoning tokens are billed at the Output rate at every tier. That is a real
// pricing decision — reasoning could plausibly be free, or priced as input —
// and it is currently expressed only as the argument passed to the Reasoning
// field. A reader cannot tell a deliberate choice from a copy-paste, and the
// effort axis makes it load-bearing: effort changes how many reasoning tokens
// are produced without changing any rate, so this one line is what makes high
// effort cost more than low.
func TestModelTierPricing_ReasoningIsPricedAsOutputDeliberately(t *testing.T) {
	source, err := os.ReadFile("agent_execution.go")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(source), "Reasoning: perMillionCents(output)") {
		t.Error("reasoning is no longer priced at the output rate. That is a " +
			"billing change: effort raises reasoning-token counts without " +
			"changing rates, so this line is what makes high effort cost " +
			"more. Update this pin deliberately")
	}
}

// TestModelTierPricing_TierNamesResolveThroughTheConstants catches vocabulary
// drift between the tier declarations and the places that spell a tier by
// hand.
//
// Neither of these is priced through the switch today, so neither is a live
// mispricing — but both are hand-typed duplicates of a declared constant with
// nothing binding them, and a rename of the constant would leave them naming a
// model that no longer exists.
func TestModelTierPricing_TierNamesResolveThroughTheConstants(t *testing.T) {
	known := map[string]bool{}
	for _, model := range pipeline.KnownModels() {
		known[model] = true
	}

	if policy.FixedBaselineModel != pipeline.ModelSol {
		t.Errorf("policy.FixedBaselineModel is %q and pipeline.ModelSol is "+
			"%q: the baseline names a tier by hand and the two have drifted",
			policy.FixedBaselineModel, pipeline.ModelSol)
	}
	if !known[policy.FixedBaselineModel] {
		t.Errorf("policy.FixedBaselineModel %q is not a known model",
			policy.FixedBaselineModel)
	}
	if openaimodel.DefaultModel != pipeline.ModelLuna {
		t.Errorf("openaimodel.DefaultModel is %q and pipeline.ModelLuna is "+
			"%q: the transport's default names a tier by hand and the two "+
			"have drifted", openaimodel.DefaultModel, pipeline.ModelLuna)
	}
	if !known[openaimodel.DefaultModel] {
		t.Errorf("openaimodel.DefaultModel %q is not a known model",
			openaimodel.DefaultModel)
	}
}
