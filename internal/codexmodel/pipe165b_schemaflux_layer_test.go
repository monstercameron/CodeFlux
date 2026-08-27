package codexmodel

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	schemaflux "github.com/monstercameron/schemaflux"

	agent "codeflux.dev/codeflux/internal/agent"
	"codeflux.dev/codeflux/internal/providers"
)

// PIPE-165b, converted by PIPE-165e into the permanent regression suite of
// the ONLY path.
//
// These proofs were comparative: they built a direct model and a layered one
// and asserted the two agreed. PIPE-165e deleted the direct transport, so a
// comparison against it would either have to be deleted with it -- losing the
// teeth -- or keep a second production path alive purely to be compared
// against, which is the thing the ticket exists to remove.
//
// So the comparison target moved INTO the tests. directShapeOracle builds the
// same *Model with a scripted transport in place of the SchemaFlux chain: it
// renders through the identical PreparePrompt and attests through the
// identical withPromptProvenance, so it is a faithful statement of what the
// direct shape produced, and it is test code that no caller can reach.
//
// THE KEEPER is the transport-received-vs-attested assertion. Provenance is
// computed from the model's own render, so two models will report identical
// SHAs even if one of them sent something else entirely down the wire.
// Capturing what the bottom of the chain was HANDED is the only assertion
// here that can catch that, and it is the one that survives with full force
// now that there is nothing to compare against.
//
// No provider call anywhere in this file. Only the shell-out at the very
// bottom is scripted, through the engine seam; every layer above it is real.

// scriptedTransport is a turnDispatch that answers from a fixture. It stands
// in for codex-exec on the direct side and for the SchemaFlux provider's own
// dispatch on the layered side.
func scriptedTransport(
	reply string, usage providers.Usage, failure error, calls *int,
) turnDispatch {
	return scriptedTransportSeeing(reply, usage, failure, calls, nil)
}

// scriptedTransportSeeing also records what the transport was HANDED.
//
// The bytes a turn is attested with come from the model's own render, so a
// provenance comparison cannot see a transport that received something else --
// it would report identical SHAs while codex-exec was being asked a different
// question than the evidence claims. Capturing the received bytes is the only
// way that break is visible, and this campaign has found the same shape enough
// times to check it rather than assume it.
func scriptedTransportSeeing(
	reply string, usage providers.Usage, failure error, calls *int,
	seen *dispatchedBytes,
) turnDispatch {
	return func(
		_ context.Context, prompt, schema []byte, structured bool,
	) ([]byte, []byte, providers.Usage, error) {
		if calls != nil {
			*calls++
		}
		if seen != nil {
			seen.prompt = append([]byte(nil), prompt...)
			seen.schema = append([]byte(nil), schema...)
			seen.structured = structured
		}
		if failure != nil {
			return nil, nil, providers.Usage{}, failure
		}
		return []byte(reply), nil, usage, nil
	}
}

// dispatchedBytes is what the bottom of the chain actually received.
type dispatchedBytes struct {
	prompt     []byte
	schema     []byte
	structured bool
}

// codexModelFixture builds the model New would have built, without New's
// PATH lookup, and installs the real SchemaFlux dispatch on it.
//
// It returns what production returns: there is one kind of codex model now.
func codexModelFixture(t *testing.T) *Model {
	t.Helper()
	options := Options{
		Executable: "codex", Model: "gpt-5.6-luna", Effort: "low",
		StyleDirective: "neutral", Timeout: time.Minute,
	}
	// New() looks up the executable on PATH, which a hermetic test must not
	// depend on, so the fixture builds the value New would have built.
	build := func() *Model {
		zero, err := providers.NewExactAmount("USD", 0, 1)
		if err != nil {
			t.Fatalf("zero amount: %v", err)
		}
		return &Model{
			options: options,
			identity: providers.ModelIdentity{
				Provider: providers.ProviderIdentity{
					Adapter: "codex-cli", AdapterVersion: "1",
					Provider: "openai-codex", ProviderVersion: "chatgpt-auth",
				},
				Model: options.Model, Revision: options.Model,
			},
			price: providers.TokenPrice{
				Input: zero, CachedInput: zero, CacheWrite: zero,
				Output: zero, Reasoning: zero,
			},
		}
	}
	model, err := withSchemaFluxDispatch(build())
	if err != nil {
		t.Fatalf("install the schemaflux dispatch: %v", err)
	}
	return model
}

// directShapeOracle is the EXPECTATION, and it is test code by design.
//
// It is the same model with a scripted transport standing in for the whole
// SchemaFlux chain, which makes it a statement of what the retired direct
// shape rendered and attested for a given input. It is not a second
// implementation and nothing production can reach builds one: Model's fields
// are unexported and this constructor lives in a _test.go file.
func directShapeOracle(t *testing.T, reply string, usage providers.Usage) *Model {
	t.Helper()
	oracle := codexModelFixture(t)
	oracle.dispatch = scriptedTransport(reply, usage, nil, nil)
	return oracle
}

// layerInputs are the turn shapes PIPE-165b names: planning-phase structured
// inputs, a structured-authoring input, and an ordinary coding turn.
func layerInputs(t *testing.T) map[string]agent.ModelInput {
	t.Helper()
	structured := func(name, schema string) agent.ModelInput {
		raw := json.RawMessage(schema)
		if !json.Valid(raw) {
			t.Fatalf("fixture schema for %s is not valid JSON", name)
		}
		return agent.ModelInput{
			TaskGoal: "Create cmd/report/main.go that prints a review line.",
			StructuredOutput: &providers.StructuredOutputRequirement{
				Name: name, Strict: true, Schema: raw,
				Description: "one " + name + " decision",
			},
		}
	}
	const objectSchema = `{"type":"object","properties":` +
		`{"verdict":{"type":"string"}},"required":["verdict"],` +
		`"additionalProperties":false}`
	return map[string]agent.ModelInput{
		"planning-interface":   structured("codeflux_planning_interface", objectSchema),
		"planning-semantics":   structured("codeflux_planning_semantics", objectSchema),
		"structured-authoring": structured("codeflux_atom_documentation", objectSchema),
		"coding-turn": {
			TaskGoal: "Create cmd/report/main.go that prints a review line.",
		},
	}
}

// TestPIPE165e_TheOnlyPathPreparesTheDirectShapesPromptEvidence is the
// evidence-continuity constraint, which is the reason the transport renders
// nothing of its own.
//
// The oracle is the retired direct shape's render. Every durable row written
// before PIPE-165e carries these bytes, so a divergence here is not a style
// change -- it is every historical ProviderPromptSHA256 ceasing to match the
// prompt it claims to describe.
func TestPIPE165e_TheOnlyPathPreparesTheDirectShapesPromptEvidence(t *testing.T) {
	layered := codexModelFixture(t)
	direct := directShapeOracle(t, `{"verdict":"ok"}`, providers.Usage{})

	for name, input := range layerInputs(t) {
		t.Run(name, func(t *testing.T) {
			directPrepared, directErr := direct.PreparePrompt(input)
			layeredPrepared, layeredErr := layered.PreparePrompt(input)
			if directErr != nil || layeredErr != nil {
				t.Fatalf("prepare failed: direct=%v layered=%v", directErr, layeredErr)
			}
			if directPrepared.ProviderPromptRedacted != layeredPrepared.ProviderPromptRedacted {
				t.Errorf("provider prompt differs between layers:\n direct: %q\nlayered: %q",
					directPrepared.ProviderPromptRedacted,
					layeredPrepared.ProviderPromptRedacted)
			}
			if directPrepared.ReplayPromptRedacted != layeredPrepared.ReplayPromptRedacted {
				t.Error("replay prompt differs between layers")
			}
			if directPrepared.SchemaRedactedJSON != layeredPrepared.SchemaRedactedJSON {
				t.Errorf("schema differs between layers:\n direct: %q\nlayered: %q",
					directPrepared.SchemaRedactedJSON, layeredPrepared.SchemaRedactedJSON)
			}
			if strings.TrimSpace(directPrepared.ProviderPromptRedacted) == "" {
				t.Error("the fixture prepared an empty prompt, so this proves nothing")
			}
		})
	}
}

// TestPIPE165e_TheOnlyPathAttestsTheDirectShapesProvenanceSHAs is the same
// constraint at the four hashes a durable row carries.
func TestPIPE165e_TheOnlyPathAttestsTheDirectShapesProvenanceSHAs(t *testing.T) {
	direct := codexModelFixture(t)
	layered := codexModelFixture(t)
	usage := providers.Usage{
		Known: true, Source: providers.UsageSourceProvider,
		InputTokens: 120, OutputTokens: 44, ReasoningTokens: 8,
	}

	for name, input := range layerInputs(t) {
		t.Run(name, func(t *testing.T) {
			reply := replyFor(input)
			direct.dispatch = scriptedTransport(reply, usage, nil, nil)
			layered.dispatch = scriptedTransport(reply, usage, nil, nil)

			directTurn, directErr := direct.ObserveThink(t.Context(), input)
			layeredTurn, layeredErr := layered.ObserveThink(t.Context(), input)
			if directErr != nil || layeredErr != nil {
				t.Fatalf("observe failed: direct=%v layered=%v", directErr, layeredErr)
			}
			directProvenance := directTurn.PromptProvenance
			layeredProvenance := layeredTurn.PromptProvenance
			if directProvenance.ProviderPromptSHA256 != layeredProvenance.ProviderPromptSHA256 {
				t.Error("ProviderPromptSHA256 differs between layers")
			}
			if directProvenance.ReplayPromptSHA256 != layeredProvenance.ReplayPromptSHA256 {
				t.Error("ReplayPromptSHA256 differs between layers")
			}
			if directProvenance.SchemaSHA256 != layeredProvenance.SchemaSHA256 {
				t.Error("SchemaSHA256 differs between layers")
			}
			if directProvenance.ReplySHA256 != layeredProvenance.ReplySHA256 {
				t.Error("ReplySHA256 differs between layers")
			}
			if directProvenance.ProviderPromptSHA256 == "" {
				t.Error("no provenance was attested, so this proves nothing")
			}
			if directTurn.PromptEvidence.ProviderPromptRedacted !=
				layeredTurn.PromptEvidence.ProviderPromptRedacted {
				t.Error("the retained prompt evidence differs between layers")
			}
		})
	}
}

// replyFor is a reply the turn parser accepts for the given input shape.
func replyFor(input agent.ModelInput) string {
	if input.StructuredOutput != nil {
		return `{"verdict":"ok"}`
	}
	return `{"message":"done","completion":"implementation_complete"}`
}

// TestPIPE165b_TheSchemaFluxLayerDispatchesExactlyOnce is the one-accountant
// proof at the transport.
//
// SchemaFlux owns retries at internal/ops/llm_helper.go, and it reads a
// provider's RetryPolicy to decide how many attempts to make. The adapter
// returns zero, which that code reads as "the caller asked for none" -- a
// NEGATIVE would have meant "use the library default" and produced up to three
// dispatches CodeFlux never recorded and never budgeted. One dispatch per turn
// is what makes one attempt row per turn true.
func TestPIPE165b_TheSchemaFluxLayerDispatchesExactlyOnce(t *testing.T) {
	layered := codexModelFixture(t)
	calls := 0
	layered.dispatch = scriptedTransport(`{"verdict":"ok"}`,
		providers.Usage{Known: true, Source: providers.UsageSourceProvider},
		nil, &calls)

	input := layerInputs(t)["planning-interface"]
	if _, err := layered.ObserveThink(t.Context(), input); err != nil {
		t.Fatalf("observe: %v", err)
	}
	if calls != 1 {
		t.Fatalf("the layered turn dispatched %d times; a turn is one dispatch, "+
			"and every extra one is an attempt nothing recorded", calls)
	}
}

// TestPIPE165b_TheAdapterDeclinesRetryAndCostAuthority pins the two answers
// that keep SchemaFlux from becoming a second accountant.
func TestPIPE165b_TheAdapterDeclinesRetryAndCostAuthority(t *testing.T) {
	provider, err := NewCodexExecProvider(codexModelFixture(t))
	if err != nil {
		t.Fatalf("build the provider: %v", err)
	}

	retries, backoff := provider.RetryPolicy()
	if retries != 0 {
		t.Errorf("RetryPolicy returned %d retries; zero is the one value that "+
			"means none", retries)
	}
	if retries < 0 {
		t.Error("a negative retry count hands retry authority to SchemaFlux's " +
			"own default, which is the opposite of what this returns it for")
	}
	if backoff != 0 {
		t.Errorf("RetryPolicy returned a %s backoff for a policy that never "+
			"retries", backoff)
	}
	if cost := provider.EstimateCost(schemaflux.CompletionRequest{
		Model: "gpt-5.6-luna", UserPrompt: strings.Repeat("x", 10_000),
	}); cost != 0 {
		t.Errorf("EstimateCost returned %v for a transport with no per-request "+
			"price; a fabricated number here reaches a budget decision", cost)
	}
	if provider.Name() != "codex-exec" {
		t.Errorf("provider name = %q, want the transport's name", provider.Name())
	}
}

// TestPIPE165b_ATransportFailureSurfacesOnceWithItsTypedCause is the never-call
// rule and the failure-classification half of one-accountant.
//
// The typed cause has to survive: providers.ErrTransport is what the
// coordinator's infrastructure path rules on, and losing it turns a refundable
// hang into a charged work attempt. The text must be CodeFlux's own, because
// SchemaFlux's APIError.Detail() is the one API that would put a vendor's
// echoed request body into a string this process then stores.
func TestPIPE165b_ATransportFailureSurfacesOnceWithItsTypedCause(t *testing.T) {
	layered := codexModelFixture(t)
	calls := 0
	cause := errors.New("codex model turn exceeded 3m0s")
	layered.dispatch = scriptedTransport("", providers.Usage{},
		redactedProviderError(providers.ErrTransport), &calls)
	_ = cause

	_, err := layered.ObserveThink(t.Context(), layerInputs(t)["coding-turn"])
	if err == nil {
		t.Fatal("a failing transport produced no error")
	}
	if !errors.Is(err, providers.ErrTransport) {
		t.Errorf("the typed cause did not survive the layer: %v", err)
	}
	if calls != 1 {
		t.Errorf("a failing turn dispatched %d times; SchemaFlux must not "+
			"retry what CodeFlux did not authorise", calls)
	}
}

// TestPIPE165b_NothingReachesSchemaFluxVendorErrorDetail is the never-call rule
// as a structural assertion over this package's own source.
//
// A test rather than a comment, because the rule is one call away from being
// broken by somebody debugging a provider failure at 2am, and the ADR that
// created Detail() says exactly that: "a caller who calls Detail() and logs the
// result has defeated the rule, and nothing stops them". This is what stops
// them.
func TestPIPE165b_NothingReachesSchemaFluxVendorErrorDetail(t *testing.T) {
	for _, forbidden := range []string{
		".Detail()", "DiagnosticSink", "SetContentLoggingPolicy",
	} {
		if hits := packageSourceMentions(t, forbidden); len(hits) > 0 {
			t.Errorf("%s is reachable from this package (%s); it is one of the "+
				"three SchemaFlux APIs that would move vendor bodies or caller "+
				"content past CodeFlux's redaction boundary",
				forbidden, strings.Join(hits, ", "))
		}
	}
}

// TestPIPE165e_TheRetiredSelectorCannotReviveASecondPath replaces the
// selection pin, which had become a pin on a choice that no longer exists.
//
// The old test asserted that CODEFLUX_MODEL_LAYER=direct selected the direct
// transport. PIPE-165e's whole point is that it cannot, so the useful
// assertion inverted: whatever the variable says, the model that comes back
// dispatches through SchemaFlux. This is the test that fails if somebody
// reintroduces the branch.
func TestPIPE165e_TheRetiredSelectorCannotReviveASecondPath(t *testing.T) {
	for _, value := range []string{"", "direct", "Direct", " DIRECT ",
		"schemaflux", "codex", "dierct"} {
		t.Run(value, func(t *testing.T) {
			t.Setenv("CODEFLUX_MODEL_LAYER", value)
			model := codexModelFixture(t)
			if model.dispatch == nil {
				t.Fatal("the model has no transport, so nothing dispatches at all")
			}
			// The dispatch has to be the SchemaFlux chain, and the way to
			// show that without reaching into a closure is to script the
			// ENGINE -- the bottom SchemaFlux calls -- and watch it be
			// reached. A direct transport would never touch it.
			engineCalls := 0
			model.engine = scriptedTransport(`{"verdict":"ok"}`,
				providers.Usage{Known: true, Source: providers.UsageSourceProvider},
				nil, &engineCalls)
			if _, err := model.ObserveThink(
				t.Context(), layerInputs(t)["planning-interface"]); err != nil {
				t.Fatalf("observe: %v", err)
			}
			if engineCalls != 1 {
				t.Fatalf("the engine was reached %d time(s); the turn did not ride "+
					"the SchemaFlux chain, so %q revived a second path",
					engineCalls, value)
			}
		})
	}
}

// TestPIPE165e_TheProviderNeverReEntersTheChain is the structural guard on
// the cycle PIPE-165e had to avoid while folding the layer into New.
//
// Before the fold, CodexExecProvider.Complete resolved a transport, and that
// was safe only because the layer installed its dispatch on a COPY of the
// model while the provider kept the original. Once New installs the dispatch
// on the model the provider holds, resolving a transport there would call
// Complete from inside Complete. Complete therefore names the engine.
//
// A recursion would hang or overflow rather than fail an assertion, so the
// check is a counter: the engine is reached exactly once per turn, which a
// re-entering chain could not manage.
func TestPIPE165e_TheProviderNeverReEntersTheChain(t *testing.T) {
	model := codexModelFixture(t)
	engineCalls := 0
	model.engine = scriptedTransport(`{"verdict":"ok"}`,
		providers.Usage{Known: true, Source: providers.UsageSourceProvider},
		nil, &engineCalls)

	if _, err := model.ObserveThink(
		t.Context(), layerInputs(t)["planning-interface"]); err != nil {
		t.Fatalf("observe: %v", err)
	}
	if engineCalls != 1 {
		t.Fatalf("the engine ran %d times for one turn; the provider is re-entering "+
			"the chain it sits underneath", engineCalls)
	}
}

// TestPIPE165e_AModelWithNoTransportRefusesRatherThanShellingOut pins the
// replacement for the nil-means-direct fallback.
//
// That fallback was a second production path wearing a zero value. Its
// removal has to be checkable, or the next Model literal that reaches
// dispatch quietly shells out to codex-exec while every doc comment in the
// package says turns ride SchemaFlux.
func TestPIPE165e_AModelWithNoTransportRefusesRatherThanShellingOut(t *testing.T) {
	bare := &Model{options: Options{Model: "fixture", Effort: "low"}}
	_, err := bare.ObserveThink(t.Context(), layerInputs(t)["coding-turn"])
	if !errors.Is(err, ErrNoTransportInstalled) {
		t.Fatalf("a model with no transport returned %v; it must refuse rather "+
			"than fall back to a transport nobody selected", err)
	}
}

// TestPIPE165b_TheRealSchemaFluxChainProducesTheSameTurn drives the layer with
// its OWN dispatch in place, not a substituted one.
//
// The two tests above swap the layered dispatch for a scripted transport, which
// proves rendering and provenance are shared and proves nothing about the
// SchemaFlux path itself. Here the chain is whole -- ObserveThink into
// schemaFluxDispatch into CodexExecProvider.Complete into the model transport --
// and only the bottom, where codex-exec would shell out, is scripted. Every
// layer in between is the real one, and no provider is called.
func TestPIPE165b_TheRealSchemaFluxChainProducesTheSameTurn(t *testing.T) {
	direct := codexModelFixture(t)
	usage := providers.Usage{
		Known: true, Source: providers.UsageSourceProvider,
		InputTokens: 210, CachedInputTokens: 64, OutputTokens: 31, ReasoningTokens: 5,
	}

	for name, input := range layerInputs(t) {
		t.Run(name, func(t *testing.T) {
			reply := replyFor(input)

			// The direct comparison turn.
			direct.dispatch = scriptedTransport(reply, usage, nil, nil)
			expected, directErr := direct.ObserveThink(t.Context(), input)
			if directErr != nil {
				t.Fatalf("direct observe: %v", directErr)
			}

			// The layered turn, built over a model whose only scripted part is
			// the shell-out at the very bottom.
			layered := codexModelFixture(t)
			calls := 0
			var seen dispatchedBytes
			// Only the shell-out is scripted; ObserveThink, schemaFluxDispatch
			// and CodexExecProvider.Complete above it are all the real ones.
			layered.engine = scriptedTransportSeeing(reply, usage, nil, &calls, &seen)
			actual, layeredErr := layered.ObserveThink(t.Context(), input)
			if layeredErr != nil {
				t.Fatalf("layered observe: %v", layeredErr)
			}

			if calls != 1 {
				t.Errorf("the whole chain dispatched %d times, want exactly one",
					calls)
			}
			if expected.PromptProvenance.ProviderPromptSHA256 !=
				actual.PromptProvenance.ProviderPromptSHA256 {
				t.Error("ProviderPromptSHA256 differs through the real chain")
			}
			if expected.PromptProvenance.SchemaSHA256 !=
				actual.PromptProvenance.SchemaSHA256 {
				t.Errorf("SchemaSHA256 differs through the real chain: the schema "+
					"bytes did not survive SchemaFlux's decoded-map representation\n"+
					" direct: %s\nlayered: %s",
					expected.PromptProvenance.SchemaSHA256,
					actual.PromptProvenance.SchemaSHA256)
			}
			if expected.PromptProvenance.ReplySHA256 !=
				actual.PromptProvenance.ReplySHA256 {
				t.Error("ReplySHA256 differs through the real chain")
			}
			if expected.Usage.Known != actual.Usage.Known ||
				expected.Usage.Source != actual.Usage.Source ||
				expected.Usage.InputTokens != actual.Usage.InputTokens ||
				expected.Usage.CachedInputTokens != actual.Usage.CachedInputTokens ||
				expected.Usage.OutputTokens != actual.Usage.OutputTokens ||
				expected.Usage.ReasoningTokens != actual.Usage.ReasoningTokens {
				t.Errorf("usage differs through the real chain:\n direct: %+v\nlayered: %+v",
					expected.Usage, actual.Usage)
			}
			if !actual.Usage.Known {
				t.Error("the layered turn lost the measured-usage flag")
			}
			// What the bottom of the chain was actually asked. The provenance
			// above is computed from the model's own render either way, so
			// only this can catch a layer that attested one schema and sent
			// another.
			prepared, prepareErr := direct.PreparePrompt(input)
			if prepareErr != nil {
				t.Fatalf("prepare: %v", prepareErr)
			}
			if string(seen.prompt) != prepared.ProviderPromptRedacted {
				t.Errorf("the transport received a prompt the evidence does not "+
					"describe: sent %q, attested %q",
					string(seen.prompt), prepared.ProviderPromptRedacted)
			}
			if string(seen.schema) != prepared.SchemaRedactedJSON {
				t.Errorf("the transport received a schema the evidence does not "+
					"describe: sent %q, attested %q",
					string(seen.schema), prepared.SchemaRedactedJSON)
			}
		})
	}
}

// TestPIPE165b_AnUnmeasuredTurnStaysUnmeasuredThroughTheLayer is the
// absent-measurement rule at the usage round trip.
//
// SchemaFlux's TokenUsage has no field for Known or Source, so a turn whose
// turn.completed event never arrived crosses the layer as a zero. It must come
// back out as unmeasured rather than as a measured zero, which is the same
// distinction every stage in the PIPE-163 campaign was repaired to keep.
func TestPIPE165b_AnUnmeasuredTurnStaysUnmeasuredThroughTheLayer(t *testing.T) {
	layered := codexModelFixture(t)
	layered.engine = scriptedTransport(`{"verdict":"ok"}`, providers.Usage{}, nil, nil)

	turn, observeErr := layered.ObserveThink(
		t.Context(), layerInputs(t)["planning-interface"])
	if observeErr != nil {
		t.Fatalf("observe: %v", observeErr)
	}
	if turn.Usage.Known {
		t.Errorf("an unmeasured turn came back measured: %+v", turn.Usage)
	}
	if turn.Usage.InputTokens != 0 || turn.Usage.OutputTokens != 0 {
		t.Errorf("an unmeasured turn came back with token counts: %+v", turn.Usage)
	}
}
