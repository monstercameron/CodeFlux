package coordinator

import (
	"encoding/json"
	"strings"
	"testing"

	"codeflux.dev/codeflux/internal/atomdoc"
)

// structuredContractPayload builds one valid authored answer for the tests.
func structuredContractPayload(t *testing.T) string {
	t.Helper()
	fields := map[string]map[string]any{}
	prose := func(text string) map[string]any {
		return map[string]any{"none_reason": "", "text": text, "items": []string{}}
	}
	list := func(items ...string) map[string]any {
		return map[string]any{"none_reason": "", "text": "", "items": items}
	}
	none := func(reason string) map[string]any {
		return map[string]any{"none_reason": reason, "text": "", "items": []string{}}
	}
	fields["purpose"] = prose("Double one integer so the caller gets twice its value.")
	fields["use_when"] = prose("A caller needs exactly twice an integer value.")
	fields["do_not_use_when"] = prose("Overflow behaviour near the integer bounds matters.")
	fields["semantics"] = prose("Returns the input multiplied by two, nothing else.")
	fields["inputs"] = list("n is the integer value to double; any int is accepted.")
	fields["outputs"] = list("The result is exactly twice n.")
	fields["preconditions"] = none("any int is accepted")
	fields["postconditions"] = list("The result equals n multiplied by two.")
	fields["effects"] = none("pure atom")
	fields["failure_semantics"] = none("the computation cannot fail")
	fields["determinism"] = prose("Deterministic for every input.")
	fields["idempotency_and_retry"] = prose("Idempotent; the same input always returns the same value.")
	fields["reconciliation_and_compensation"] = none("the atom has no effects to reconcile")
	fields["security_and_privacy"] = none("no sensitive data is touched")
	fields["dependencies_and_bindings"] = prose("Standard library only; no external binding.")
	fields["complexity_and_limits"] = prose("Constant time and space for every input.")
	fields["examples"] = list("double(2) returns 4, the representative use.",
		"double(0) returns 0, the degenerate case.")
	fields["verification"] = prose("Covered by TestDouble asserting doubling across representative inputs.")
	fields["retrieval_concepts"] = prose("Double, twice, multiply by two, scale integer.")
	payload := map[string]any{
		"opening_sentence": "double doubles one integer for demonstration.",
	}
	for key, value := range fields {
		payload[key] = value
	}
	encoded, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	return string(encoded)
}

// TestStructuredContractRoundTrip pins the operator's JSON-schema directive
// end to end without a model: a schema-shaped answer decodes, renders through
// the canonical generator, inserts above the declaration, and the strict
// contract parser attaches it — the byte-exact formatting the coding loop
// used to fumble is nowhere in the model's job anymore.
func TestStructuredContractRoundTrip(t *testing.T) {
	opening, doc, err := decodeAuthoredContract(structuredContractPayload(t))
	if err != nil {
		t.Fatal(err)
	}
	comment, err := atomdoc.GenerateAtomDocumentationComment(
		"double", opening, atomdoc.SchemaVersion, doc)
	if err != nil {
		t.Fatalf("the renderer refused the decoded contract: %v", err)
	}
	if !strings.Contains(comment, "//codeflux:atom") ||
		!strings.Contains(comment, "//   Retrieval concepts:") {
		t.Fatalf("rendered comment is not the canonical block:\n%s", comment)
	}

	worktree := writeWorktree(t, map[string]string{
		"go.mod": "module workspace\n\ngo 1.26\n",
		"cmd/generated/main.go": "package main\n\n" +
			"import \"fmt\"\n\n" +
			"func double(n int) int { return n * 2 }\n\n" +
			"// main prints a doubled value.\n" +
			"func main() { fmt.Println(double(2)) }\n",
	})
	functions, err := readProducedFunctions(worktree)
	if err != nil {
		t.Fatal(err)
	}
	var target producedFunction
	for _, function := range functions {
		if function.Name == "double" {
			target = function
		}
	}
	if target.Name == "" {
		t.Fatal("double was not parsed from the fixture")
	}
	inserted, err := insertAtomCommentBlocks(worktree, []producedFunction{target},
		func(producedFunction) (string, bool) { return comment, true })
	if err != nil {
		t.Fatal(err)
	}
	if inserted != 1 {
		t.Fatalf("inserted = %d, want 1", inserted)
	}
	declared, err := declaredContracts(worktree, []string{"cmd/generated/main.go"})
	if err != nil {
		t.Fatal(err)
	}
	if _, attached := declared["double"]; !attached {
		t.Fatal("the strict parser did not attach the rendered contract to double")
	}
}

// TestDecodeRefusesAnIncompleteContract pins fail-closed decoding: a payload
// missing a canonical field is refused by name, never rendered half-empty.
func TestDecodeRefusesAnIncompleteContract(t *testing.T) {
	var payload map[string]json.RawMessage
	if err := json.Unmarshal([]byte(structuredContractPayload(t)), &payload); err != nil {
		t.Fatal(err)
	}
	delete(payload, "semantics")
	encoded, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, decodeErr := decodeAuthoredContract(string(encoded)); decodeErr == nil {
		t.Fatal("a contract missing Semantics decoded without refusal")
	}
}
