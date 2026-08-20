package coordinator

import (
	"context"
	"strings"
	"testing"
)

// TestATextbookAtomDocAndFuzzTargetSatisfyTheirGates is the offline probe for
// rung 144's last two debts: three windows of precise asks produced written,
// successfully patched schema-v1 doc blocks that never survived to a passing
// contracts check, and no fuzz target at all. This proves — without a model
// or a paid window — that a candidate complying exactly with the asks
// satisfies describeContracts and the fuzz pre-check. If this test fails, the
// gate itself is unsatisfiable and the loop was burning windows against a
// checker defect; if it passes, the destroyer is the restore machinery.
func TestATextbookAtomDocAndFuzzTargetSatisfyTheirGates(t *testing.T) {
	worktree := testedNamesFixture(t, map[string]string{
		"go.mod": "module codeflux.test/probe\n\ngo 1.26.0\n",
		"main.go": `package main

import (
	"encoding/json"
	"fmt"
	"os"
)

type Event struct {
	DeliveryID string ` + "`json:\"delivery_id\"`" + `
	Payload    string ` + "`json:\"payload\"`" + `
}

// ParseEvent decodes one JSON-encoded delivery event from raw.
//
//codeflux:atom
// Codeflux atom documentation (schema v1):
//   Purpose:
//     Decode one delivery event from its JSON wire form so the receiver can deduplicate it.
//   Use when:
//     A caller holds one complete JSON object claiming to be a delivery event.
//   Do not use when:
//     The bytes hold multiple concatenated events or a partial object; use a streaming decoder there.
//   Semantics:
//     Parses raw as JSON into an Event; success means both fields carry the decoded values and the error is nil.
//   Inputs:
//     - raw is the complete JSON text of one event; any byte content is accepted for inspection, only valid JSON succeeds.
//   Outputs:
//     - The decoded Event, meaningful only when the error is nil.
//     - An error naming the first JSON defect encountered.
//   Preconditions:
//     - None beyond the argument being the bytes the caller intends to decode.
//   Postconditions:
//     - On success the returned Event equals the JSON object's fields.
//     - On failure the returned Event must not be relied on.
//   Effects:
//     - None: pure atom.
//   Failure semantics:
//     - Malformed JSON returns the decoder's error; no partial result is retained.
//     - Safe to retry: the same input gives the same outcome.
//   Determinism:
//     Deterministic: the result depends only on raw.
//   Idempotency and retry:
//     Idempotent; decoding the same bytes twice returns identical results, so retry is always safe.
//   Reconciliation and compensation:
//     None: nothing to undo.
//   Security and privacy:
//     The input is untrusted wire data; it is parsed, never executed, and not logged by this function.
//   Dependencies and bindings:
//     encoding/json's Unmarshal; behavior follows the standard library's JSON grammar.
//   Complexity and limits:
//     Linear in len(raw); no size limit is enforced here, the transport bounds the message.
//   Examples:
//     - {"delivery_id":"a","payload":"x"} decodes to Event{DeliveryID:"a",Payload:"x"}.
//     - The text "not json" returns a syntax error and no event.
//   Verification:
//     Direct example tests decode valid and malformed inputs; the fuzz target holds the no-panic property.
//   Retrieval concepts:
//     decode delivery event, parse event JSON, deduplication input parsing.
func ParseEvent(raw string) (Event, error) {
	var event Event
	if err := json.Unmarshal([]byte(raw), &event); err != nil {
		return Event{}, err
	}
	return event, nil
}

func main() {
	event, err := ParseEvent(os.Args[1])
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	fmt.Println(event.DeliveryID)
}
`,
		"main_test.go": `package main

import "testing"

func TestParseEvent(t *testing.T) {
	event, err := ParseEvent(` + "`{\"delivery_id\":\"a\",\"payload\":\"x\"}`" + `)
	if err != nil || event.DeliveryID != "a" {
		t.Fatalf("event=%+v err=%v", event, err)
	}
	if _, err := ParseEvent("not json"); err == nil {
		t.Fatal("malformed input decoded")
	}
}

func FuzzParseEvent(f *testing.F) {
	f.Add(` + "`{\"delivery_id\":\"a\",\"payload\":\"x\"}`" + `)
	f.Fuzz(func(t *testing.T, raw string) {
		event, err := ParseEvent(raw)
		if err != nil {
			return
		}
		_ = event
	})
}
`,
	})

	contracts := describeContracts(worktree)
	if !contracts.Held {
		t.Errorf("a textbook schema-v1 doc block does not satisfy the "+
			"contracts gate: %s", contracts.Detail)
	}
	if missing := boundariesWithoutFuzzTargets(worktree); len(missing) != 0 {
		t.Errorf("a textbook FuzzXxx(*testing.F) target does not satisfy the "+
			"fuzz pre-check; still missing: %v", missing)
	}
	if outcome := checkFuzzing(context.Background(), worktree); !outcome.Held && !outcome.Skipped {
		if !strings.Contains(outcome.Detail, "fuzzing binary") {
			t.Logf("checkFuzzing full run: held=%v skipped=%v detail=%s",
				outcome.Held, outcome.Skipped, outcome.Detail)
		}
	}
}
