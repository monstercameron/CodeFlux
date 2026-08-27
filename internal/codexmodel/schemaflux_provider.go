package codexmodel

import (
	"context"
	"errors"
	"strings"
	"sync"
	"time"

	schemaflux "github.com/monstercameron/schemaflux"

	"codeflux.dev/codeflux/internal/providers"
)

// PIPE-165b: codex-exec as a schemaflux.Provider.
//
// SchemaFlux is the TYPED-OPERATION layer underneath CodeFlux's evidence and
// governance boundary (PIPE-165's architecture decision). This file is the
// bottom of that stack: it presents the mandatory codex-exec transport in the
// shape SchemaFlux's Provider interface expects, so schema-driven request
// building and decode validation can sit above it without SchemaFlux ever
// learning how a Codex turn is actually dispatched.
//
// THE ONE-ACCOUNTANT RULE, made concrete. CodeFlux owns redaction, prompt and
// reply SHA evidence, providers.ExactAmount accounting, budgets, durability
// and the rejection machinery. Everything below is written so SchemaFlux
// cannot take a second opinion on any of them:
//
//   - RetryPolicy returns (0, 0). Zero is load-bearing and is NOT the same as
//     negative: internal/ops/llm_helper.go reads a NEGATIVE maxRetries as "not
//     configured, use the library default" and a ZERO as "the caller asked for
//     none", giving attempts = maxRetries + 1 = 1. A negative here would hand
//     retry authority to SchemaFlux's global config, and a retried turn is an
//     attempt CodeFlux never recorded and a budget it never debited.
//   - EstimateCost returns 0, honestly. codex-exec is a subscription
//     transport: it makes no metered API-key call, so there is no per-request
//     dollar figure anything here could truthfully compute. Model.Price says
//     the same thing in CodeFlux's own vocabulary. The value is consumed only
//     by SchemaFlux's opt-in mw/ wrappers (budget, ratelimit, circuitbreaker),
//     none of which this integration installs.
//   - Complete never calls APIError.Detail() and this package never installs a
//     types.DiagnosticSink. Both are SchemaFlux's deliberate escape hatches
//     for vendor error bodies (their ADR 0001), and their own ADR says
//     plainly that a caller who reads Detail() and logs it has defeated the
//     no-body rule. CodeFlux does not read it, so there is nothing to defeat.
//   - Nothing here calls SetContentLoggingPolicy. SchemaFlux's content policy
//     zero value is LogNoContent and its unrecognised-level branch fails
//     closed, so leaving it untouched is the strict setting rather than a
//     default this integration is trusting.

// CodexExecProvider adapts one Codex CLI model boundary to schemaflux.Provider.
//
// It holds a *Model rather than duplicating any part of the dispatch: the
// prompt bytes, the output schema, the isolation flags, the turn bound and the
// usage parse all remain the model's, which is what keeps a schemaflux-backed
// turn and a direct turn byte-identical in evidence.
type CodexExecProvider struct {
	model *Model
	// mu guards lastEvents. The schemaflux.Provider Complete signature has
	// nowhere to carry the codex CLI's event stream, and that stream is the
	// turn's durable provider evidence (adaptive planning REFUSES a turn
	// without it: "response omitted provider events" -- which is exactly how
	// the first live cascade on this transport died on its first phase,
	// 2026-08-27). Complete stores the engine's events here and the dispatch
	// takes them immediately after the call returns, on the same goroutine.
	mu         sync.Mutex
	lastEvents []byte
}

// NewCodexExecProvider wraps a model as a SchemaFlux provider.
func NewCodexExecProvider(model *Model) (*CodexExecProvider, error) {
	if model == nil {
		return nil, errors.New("a codex model is required to build the provider")
	}
	return &CodexExecProvider{model: model}, nil
}

// Name identifies this provider to SchemaFlux. It is the transport's name, not
// the model's: several models ride the same codex-exec transport.
func (provider *CodexExecProvider) Name() string { return "codex-exec" }

// RetryPolicy declines retry authority. See the one-accountant note above for
// why zero rather than negative.
func (provider *CodexExecProvider) RetryPolicy() (int, time.Duration) {
	return 0, 0
}

// EstimateCost reports zero because this transport has no per-request price to
// estimate, not because the call is free. The Codex subscription may impose
// usage limits; those are quota, not a dollar charge CodeFlux can truthfully
// calculate, and a fabricated number here would put an invented cost into a
// budget decision.
func (provider *CodexExecProvider) EstimateCost(schemaflux.CompletionRequest) float64 {
	return 0
}

// Complete dispatches one codex-exec turn and returns what SchemaFlux needs.
//
// Usage is mapped from the turn.completed JSONL event the CLI emits, which is
// codex-exec's only usage signal. When that event never arrives the CodeFlux
// side keeps Known false — an absent measurement stays absent rather than
// becoming a zero that reads as measured — and this mapping carries the same
// fact by returning a zero TokenUsage, which is all SchemaFlux's type can
// express. The authoritative usage is the providers.Usage the model records;
// nothing above reads the value returned here for accounting.
func (provider *CodexExecProvider) Complete(
	ctx context.Context, request schemaflux.CompletionRequest,
) (schemaflux.CompletionResponse, error) {
	// The ENGINE, never model.dispatch: the dispatch is the SchemaFlux
	// chain whose bottom is this method, so resolving a transport here
	// would call Complete from inside Complete (PIPE-165e).
	reply, events, usage, err := provider.model.codexEngine()(
		ctx, []byte(request.UserPrompt), schemaJSON(request), true)
	provider.mu.Lock()
	provider.lastEvents = append([]byte(nil), events...)
	provider.mu.Unlock()
	if err != nil {
		return schemaflux.CompletionResponse{}, redactedProviderError(err)
	}
	return schemaflux.CompletionResponse{
		Content:      string(reply),
		Usage:        tokenUsageFromProviderUsage(usage),
		Model:        provider.model.options.Model,
		Provider:     provider.Name(),
		FinishReason: "stop",
	}, nil
}

// TakeLastEvents hands over the event stream the most recent Complete call
// captured, clearing it so a later turn can never be attested with an earlier
// turn's events. Take-and-clear rather than read: stale evidence attached to
// the wrong turn is worse than absent evidence, which at least refuses loudly.
func (provider *CodexExecProvider) TakeLastEvents() []byte {
	provider.mu.Lock()
	defer provider.mu.Unlock()
	events := provider.lastEvents
	provider.lastEvents = nil
	return events
}

// rawSchemaKey carries the exact output-schema bytes across SchemaFlux's
// decoded-map representation.
//
// SchemaFlux models a request schema as map[string]any because that is what
// the Responses API takes. codex-exec takes a FILE, and the bytes in that file
// are hashed into SchemaSHA256, so a re-encode that reorders one key would
// change the evidence for a turn that asked the identical question. Carrying
// the original bytes verbatim under a private key is what makes the schema a
// transport detail rather than a re-serialisation.
const rawSchemaKey = "__codeflux_raw_schema"

// schemaJSON recovers the exact output-schema bytes from the request.
func schemaJSON(request schemaflux.CompletionRequest) []byte {
	if raw, carried := request.JSONSchema[rawSchemaKey].(string); carried {
		return []byte(raw)
	}
	return nil
}

// tokenUsageFromProviderUsage maps CodeFlux's usage onto SchemaFlux's shape.
//
// Lossy in one direction on purpose: providers.Usage carries Known and Source,
// which say whether anybody measured this and who, and types.TokenUsage has no
// field for either. An unmeasured turn therefore maps to a zero TokenUsage —
// and because CodeFlux never reads this value back for accounting, the
// distinction that matters is preserved where it matters.
func tokenUsageFromProviderUsage(usage providers.Usage) schemaflux.TokenUsage {
	if !usage.Known {
		return schemaflux.TokenUsage{}
	}
	return schemaflux.TokenUsage{
		PromptTokens:     int(usage.InputTokens),
		CompletionTokens: int(usage.OutputTokens),
		TotalTokens:      int(usage.InputTokens + usage.OutputTokens),
		InputTokens:      int(usage.InputTokens),
		OutputTokens:     int(usage.OutputTokens),
		CachedTokens:     int(usage.CachedInputTokens),
		ReasoningTokens:  int(usage.ReasoningTokens),
	}
}

// redactedProviderError is the never-call rule as code.
//
// An error crossing from the transport into SchemaFlux, and back out into a
// ModelTurn or a durable row, passes through here first. It keeps the typed
// cause reachable — providers.ErrTransport and its siblings are what the
// coordinator's infrastructure path rules on, and losing them would turn a
// refundable transport hang into a charged work attempt — and it never reaches
// for APIError.Detail(), which is the one SchemaFlux API that would put a
// vendor's echoed request body into a string CodeFlux then stores.
//
// A shell-out transport makes this more than theoretical: codex-exec's stderr
// can quote argv, and argv holds a schema path rather than the prompt, but the
// rule is cheaper to keep absolutely than to keep conditionally.
func redactedProviderError(err error) error {
	if err == nil {
		return nil
	}
	text := strings.TrimSpace(err.Error())
	if text == "" {
		text = "the codex-exec transport failed without a diagnostic"
	}
	return &transportError{cause: err, redacted: text}
}

// transportError keeps the typed cause reachable by errors.Is while presenting
// only text that came from CodeFlux's own error construction.
type transportError struct {
	cause    error
	redacted string
}

func (failure *transportError) Error() string { return failure.redacted }
func (failure *transportError) Unwrap() error { return failure.cause }
