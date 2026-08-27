package codexmodel

import (
	"context"
	"errors"
	"os"
	"strings"
	"sync/atomic"

	schemaflux "github.com/monstercameron/schemaflux"

	"codeflux.dev/codeflux/internal/providers"
	"codeflux.dev/codeflux/internal/tracing"
)

// PIPE-165e retired the model-layer selection entirely.
//
// WHAT WAS HERE, and why none of it survives. CODEFLUX_MODEL_LAYER chose
// between a SchemaFlux-backed transport and a direct codex-exec shell-out;
// PIPE-165d had already made SchemaFlux the default and "direct" the named
// opt-out. The operator's ruling is that no non-SchemaFlux LLM handling code
// sticks around, and a retained opt-out is exactly that: a second production
// transport, kept alive by one environment variable, that every proof in this
// package then had to be written twice to cover.
//
// So the constants (ModelLayerEnvironment, ModelLayerSchemaFlux,
// ModelLayerDirect) and the predicate (SchemaFluxLayerSelected) are deleted
// rather than deprecated. A deprecated selector is still a selector: someone
// reads it, believes there is a choice, and writes the branch back.
//
// THE VARIABLE IS NOW INERT, AND SAYING SO IS THE KINDNESS. An operator whose
// shell still exports CODEFLUX_MODEL_LAYER=direct would otherwise get the
// opposite of what they asked for in silence -- which is the one outcome worse
// than either transport. New emits a single trace line when it sees the
// retired name set, naming it as retired rather than pretending to honour it.
// It is a trace line and not an error because a stale environment variable is
// not a reason to refuse to start. It therefore appears only when tracing is
// enabled, which is the package's one output channel; an unconditional write
// to stderr from a constructor would be a library shouting into a host's
// output it does not own.
const retiredModelLayerEnvironment = "CODEFLUX_MODEL_LAYER"

// warnedRetiredModelLayer keeps the notice to once per process. A model is
// constructed per task, and a line per task would train the reader to skip it.
var warnedRetiredModelLayer atomic.Bool

// noteRetiredModelLayerIfSet emits the inert-variable notice at most once.
func noteRetiredModelLayerIfSet() {
	value := strings.TrimSpace(os.Getenv(retiredModelLayerEnvironment))
	if value == "" || !warnedRetiredModelLayer.CompareAndSwap(false, true) {
		return
	}
	tracing.Printf("prompt",
		"%s=%s is set and is IGNORED: PIPE-165e retired the model-layer "+
			"selection, and every turn now rides SchemaFlux",
		retiredModelLayerEnvironment, value)
}

// withSchemaFluxDispatch installs the one transport a codex model has.
//
// PIPE-165b built this as an exported second construction step behind a
// flag; PIPE-165e folded it into New and unexported it, so a model cannot
// be built without it and no call site has to remember to ask.
//
// IT RETURNS A *Model, NOT A WRAPPER, and that is the whole design. An earlier
// draft of this file was a distinct type with its own ObserveThink, and it was
// wrong in the way this campaign exists to catch: reimplementing ObserveThink
// meant reimplementing the accounting, and the reimplementation silently had
// none -- no BeginLogicalRequest, no PrepareProviderAttempt, no
// CompleteLogicalRequest -- so a flagged turn would have produced zero
// provider_attempt_accounting rows while its doc comment claimed it reused the
// lifecycle. One accountant means one code path that accounts, not two paths
// that agree by inspection.
//
// So the layer swaps exactly one function: the transport. Rendering
// (outputSchema, Model.prompt), the prompt audit, the request identity, the
// lifecycle settle defer, turnFromReply and withPromptProvenance are all
// untouched and unduplicated. A SchemaFlux turn and a direct turn are the same
// turn with different bytes on the wire between them, which is what makes the
// four provenance SHAs identical by construction rather than by test.
//
// WHAT SCHEMAFLUX DELIBERATELY DOES NOT DO HERE: render the prompt. PIPE-165a's
// ruling is that it is the transport-and-decode layer. If it rendered, every
// ProviderPromptSHA256 in every durable row would stop matching the moment the
// flag flipped, and the fixture-parity rung PIPE-165d wants could not be run.
func withSchemaFluxDispatch(model *Model) (*Model, error) {
	if model == nil {
		return nil, errors.New("a codex model is required to build the schemaflux layer")
	}
	provider, err := NewCodexExecProvider(model)
	if err != nil {
		return nil, err
	}
	// The client is per-call-site and never SchemaFlux's package globals:
	// ops.defaultProvider and ops.customLLMCaller still exist at v1.2.0 (their
	// ADR 0005, criterion 19.1.1), and two CodeFlux runs in one process
	// configuring each other through a package global is exactly the failure
	// that stays invisible until it matters. WithProviderInstance sets the
	// provider on THIS client alone, and no API key is supplied because this
	// client never reaches a vendor: its only provider is the codex-exec
	// adapter.
	client := schemaflux.NewClient("").WithProviderInstance(provider)

	// The provider holds the SAME model this dispatch is installed on, and
	// that is safe because Complete calls dispatchCodexTurn directly rather
	// than resolving a transport. Copying the model to break a cycle would
	// hide the cycle instead of removing it (PIPE-165e).
	model.dispatch = schemaFluxDispatch(client, provider, model)
	return model, nil
}

// schemaFluxDispatch is the transport function the layered model installs.
//
// The client is held so the seam is real -- a later wave (PIPE-165c) moves the
// hand-built phase schemas onto SchemaFlux typed operations, which are reached
// through the client rather than the provider -- while today's dispatch calls
// the provider directly, because a raw completion is exactly what a rendered
// prompt plus a rendered schema is, and routing it through an operation would
// re-render both.
func schemaFluxDispatch(
	client *schemaflux.Client, provider *CodexExecProvider, model *Model,
) turnDispatch {
	_ = client
	return func(
		ctx context.Context, prompt, schema []byte, structured bool,
	) (reply []byte, events []byte, usage providers.Usage, err error) {
		response, completeErr := provider.Complete(ctx, schemaflux.CompletionRequest{
			Model:          model.options.Model,
			UserPrompt:     string(prompt),
			ResponseFormat: responseFormatFor(structured),
			SchemaName:     schemaNameFor(structured),
			JSONSchema:     map[string]any{rawSchemaKey: string(schema)},
		})
		// The event stream rides beside the response, not inside it:
		// schemaflux.CompletionResponse has no field for it, and dropping it
		// here left every planning turn without its durable provider
		// evidence -- adaptive planning refused the very first live cascade
		// phase on this transport with "response omitted provider events"
		// (2026-08-27). The provider captured them during Complete; they are
		// taken on the same goroutine, failure arms included, because a
		// failed turn's events are exactly the evidence a reader needs.
		events = provider.TakeLastEvents()
		if completeErr != nil {
			return nil, events, providers.Usage{}, completeErr
		}
		return []byte(response.Content), events, usageFromResponse(response), nil
	}
}

func responseFormatFor(structured bool) string {
	if structured {
		return "json"
	}
	return "text"
}

// schemaNameFor names the schema in the SchemaFlux request; the Responses API
// requires one. It is derived from the turn KIND rather than from the caller's
// structured requirement, because the name is a transport label here and must
// not become a second place a turn's identity is spelled.
func schemaNameFor(structured bool) string {
	if structured {
		return "codeflux_structured_decision"
	}
	return "codeflux_tool_decision"
}

// usageFromResponse maps SchemaFlux's usage back into CodeFlux's.
//
// A zero TokenUsage means the transport reported nothing, and that stays
// Known: false -- the absent-measurement rule this campaign applied at every
// other stage. Anything else is provider-sourced, because the only provider
// this client has is the codex-exec adapter reading the CLI's own
// turn.completed event.
func usageFromResponse(response schemaflux.CompletionResponse) providers.Usage {
	usage := response.Usage
	if usage.InputTokens == 0 && usage.OutputTokens == 0 &&
		usage.PromptTokens == 0 && usage.CompletionTokens == 0 {
		return providers.Usage{}
	}
	input := usage.InputTokens
	if input == 0 {
		input = usage.PromptTokens
	}
	output := usage.OutputTokens
	if output == 0 {
		output = usage.CompletionTokens
	}
	return providers.Usage{
		Known: true, Source: providers.UsageSourceProvider,
		InputTokens:       int64(input),
		CachedInputTokens: int64(usage.CachedTokens),
		OutputTokens:      int64(output),
		ReasoningTokens:   int64(usage.ReasoningTokens),
	}
}
