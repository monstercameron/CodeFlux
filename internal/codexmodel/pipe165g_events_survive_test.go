package codexmodel

// PIPE-165 regression, found by the first live codex cascade (2026-08-27):
// the SchemaFlux dispatch dropped the codex CLI's event stream, so every
// planning turn arrived without its durable provider evidence and adaptive
// planning refused the first phase with "response omitted provider events".
// These pin the transport contract: the engine's events survive the chain,
// on the success arm and the failure arm alike, and never leak onto a later
// turn.

import (
	"context"
	"errors"
	"testing"

	"codeflux.dev/codeflux/internal/providers"
)

func eventCarryingEngine(reply, events string, failure error) turnDispatch {
	return func(
		context.Context, []byte, []byte, bool,
	) ([]byte, []byte, providers.Usage, error) {
		if failure != nil {
			return nil, []byte(events), providers.Usage{}, failure
		}
		return []byte(reply), []byte(events),
			providers.Usage{Known: true, Source: providers.UsageSourceProvider,
				InputTokens: 10, OutputTokens: 2}, nil
	}
}

func TestPIPE165gDispatchCarriesTheEngineEvents(t *testing.T) {
	model := codexModelFixture(t)
	model.engine = eventCarryingEngine(
		`{"verdict":"ok"}`, `{"type":"turn.completed","usage":{}}`, nil)
	reply, events, _, err := model.dispatch(
		t.Context(), []byte("prompt"), []byte(`{"type":"object"}`), true)
	if err != nil {
		t.Fatalf("dispatch failed: %v", err)
	}
	if string(reply) != `{"verdict":"ok"}` {
		t.Fatalf("reply = %s", reply)
	}
	if string(events) != `{"type":"turn.completed","usage":{}}` {
		t.Fatalf("the engine's event stream did not survive the SchemaFlux chain: %q", events)
	}
}

func TestPIPE165gAFailedTurnStillCarriesItsEvents(t *testing.T) {
	model := codexModelFixture(t)
	model.engine = eventCarryingEngine(
		"", `{"type":"turn.failed","reason":"socket"}`, errors.New("transport died"))
	_, events, _, err := model.dispatch(
		t.Context(), []byte("prompt"), []byte(`{"type":"object"}`), true)
	if err == nil {
		t.Fatal("the failure did not surface")
	}
	if string(events) != `{"type":"turn.failed","reason":"socket"}` {
		t.Fatalf("a failed turn's events are exactly the evidence a reader needs, got %q", events)
	}
}

func TestPIPE165gEventsNeverLeakOntoALaterTurn(t *testing.T) {
	model := codexModelFixture(t)
	model.engine = eventCarryingEngine(`{"verdict":"ok"}`, `first-turn-events`, nil)
	if _, events, _, err := model.dispatch(
		t.Context(), []byte("one"), []byte(`{"type":"object"}`), true); err != nil ||
		string(events) != "first-turn-events" {
		t.Fatalf("first turn: %q, %v", events, err)
	}
	// A second turn whose engine reports NO events must arrive with none --
	// stale evidence attached to the wrong turn is worse than an absence
	// that refuses loudly.
	model.engine = func(
		context.Context, []byte, []byte, bool,
	) ([]byte, []byte, providers.Usage, error) {
		return []byte(`{"verdict":"ok"}`), nil, providers.Usage{}, nil
	}
	_, events, _, err := model.dispatch(
		t.Context(), []byte("two"), []byte(`{"type":"object"}`), true)
	if err != nil {
		t.Fatal(err)
	}
	if len(events) != 0 {
		t.Fatalf("the first turn's events leaked onto the second: %q", events)
	}
}
