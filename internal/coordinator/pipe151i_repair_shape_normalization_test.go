package coordinator

// PIPE-151i: a paid Sol repair turn died on string-vs-[]string. These pin the
// host's mechanical shape corrections: the exact death shape now decodes, the
// correction is named, and nothing outside the declared table is touched.

import (
	"strings"
	"testing"

	"codeflux.dev/codeflux/internal/repair"
)

// TestPIPE151iSemanticsBareStringMemberListDecodes is the death shape: a
// semantically exact add-relation whose source_ids arrived as a bare string.
func TestPIPE151iSemanticsBareStringMemberListDecodes(t *testing.T) {
	raw := `{"operations":[{"op":"add-relation","relation_id":"relation-a",` +
		`"kind":"composition","subject_source_id":"src-subject",` +
		`"source_ids":"src-only","relation_ids":[],"member_id":""}]}`
	answer, corrections, err := decodeSemanticsRepairAnswer(raw)
	if err != nil {
		t.Fatalf("the bare-string member list still kills the turn: %v", err)
	}
	if len(corrections) != 1 || !strings.Contains(corrections[0], "operations[0].source_ids") {
		t.Fatalf("the correction is not named for the reader: %v", corrections)
	}
	operation := answer.Operations[0]
	if len(operation.SourceIDs) != 1 || operation.SourceIDs[0] != "src-only" {
		t.Fatalf("the wrapped member is not the one the model sent: %v", operation.SourceIDs)
	}
}

// TestPIPE151iSemanticsSingleElementScalarUnwraps is the inverse mismatch: a
// declared string arriving as its own one-element array.
func TestPIPE151iSemanticsSingleElementScalarUnwraps(t *testing.T) {
	raw := `{"operations":[{"op":"replace-kind","relation_id":["relation-a"],` +
		`"kind":"composition","subject_source_id":"","source_ids":[],` +
		`"relation_ids":[],"member_id":""}]}`
	answer, corrections, err := decodeSemanticsRepairAnswer(raw)
	if err != nil {
		t.Fatalf("the one-element array still kills the turn: %v", err)
	}
	if len(corrections) != 1 || !strings.Contains(corrections[0], "operations[0].relation_id") {
		t.Fatalf("the correction is not named: %v", corrections)
	}
	if answer.Operations[0].RelationID != "relation-a" {
		t.Fatalf("the unwrapped value is not the one sent: %q", answer.Operations[0].RelationID)
	}
}

// TestPIPE151iInterfaceStructuredValueJSONReencodes: value_json declares a
// string carrying JSON; a model that sent the JSON directly is re-encoded,
// not refused.
func TestPIPE151iInterfaceStructuredValueJSONReencodes(t *testing.T) {
	raw := `{"operations":[{"op":"replace-field","artifact_id":"input-a",` +
		`"field":"constraints","value_json":["repaired constraint"]}]}`
	answer, corrections, err := decodeInterfaceRepairAnswer(raw)
	if err != nil {
		t.Fatalf("the structured value_json still kills the turn: %v", err)
	}
	if len(corrections) != 1 || !strings.Contains(corrections[0], "operations[0].value_json") {
		t.Fatalf("the correction is not named: %v", corrections)
	}
	if answer.Operations[0].ValueJSON != `["repaired constraint"]` {
		t.Fatalf("the re-encoding is not the value sent: %q", answer.Operations[0].ValueJSON)
	}
}

func TestInterfaceTypedStringValueJSONReencodes(t *testing.T) {
	raw := `{"operations":[{"op":"replace-field","artifact_id":"input-a",` +
		`"field":"transport","value_json":"http"}]}`
	answer, corrections, err := decodeInterfaceRepairAnswer(raw)
	if err != nil {
		t.Fatal(err)
	}
	if answer.Operations[0].ValueJSON != `"http"` || len(corrections) != 1 {
		t.Fatalf("typed string normalization = %q, %v", answer.Operations[0].ValueJSON, corrections)
	}
}

func TestInterfaceAddChildProviderSchemaValidatesNestedWireShape(t *testing.T) {
	frontier := planningScopeGraph(t)
	requirement, err := interfaceRepairPhaseSchemaForCandidate(frontier, []repair.Surface{{Kind: repair.SurfaceAPI, Name: "surface-a"}})
	if err != nil {
		t.Fatal(err)
	}
	encoded := string(requirement.Schema)
	for _, required := range []string{`"field":{"enum":["inputs"]`, `"value_json":{"additionalProperties":false`, `"evidence":{"items"`, `"constraints":{"items"`} {
		if !strings.Contains(encoded, required) {
			t.Fatalf("typed add-child schema omitted %s: %s", required, encoded)
		}
	}
	for _, forbidden := range []string{`"required":{"`, `"description":{"`} {
		if strings.Contains(encoded, forbidden) {
			t.Fatalf("typed add-child schema admitted alias %s: %s", forbidden, encoded)
		}
	}
}

// TestPIPE151iMultiElementScalarStaysRefused: a two-element array for a
// declared string has no mechanical resolution — choosing one would be a
// semantic decision, and the strict decoder keeps refusing it.
func TestPIPE151iMultiElementScalarStaysRefused(t *testing.T) {
	raw := `{"operations":[{"op":"replace-kind","relation_id":["relation-a","relation-b"],` +
		`"kind":"composition","subject_source_id":"","source_ids":[],` +
		`"relation_ids":[],"member_id":""}]}`
	_, corrections, err := decodeSemanticsRepairAnswer(raw)
	if err == nil {
		t.Fatal("a two-element array for a declared string was accepted; that is a choice, not a shape")
	}
	if len(corrections) != 0 {
		t.Fatalf("a refusal must not also claim corrections: %v", corrections)
	}
}

// TestPIPE151iCleanPayloadUntouched: a payload already in its declared shape
// passes through byte-identical with no correction claimed.
func TestPIPE151iCleanPayloadUntouched(t *testing.T) {
	raw := `{"operations":[{"op":"remove-artifact","artifact_id":"input-b","field":"","value_json":""}]}`
	normalized, corrections := normalizeRepairAnswerShapes(raw, interfaceRepairShapeExpectations())
	if normalized != raw || len(corrections) != 0 {
		t.Fatalf("a clean payload was rewritten: %q, %v", normalized, corrections)
	}
}

// TestPIPE151iNonJSONPassesThroughForTheDecoderToName: garbage is not
// repaired into anything; the strict decoder owns that refusal.
func TestPIPE151iNonJSONPassesThroughForTheDecoderToName(t *testing.T) {
	raw := `not json at all`
	normalized, corrections := normalizeRepairAnswerShapes(raw, semanticsRepairShapeExpectations())
	if normalized != raw || len(corrections) != 0 {
		t.Fatalf("garbage was rewritten: %q, %v", normalized, corrections)
	}
	if _, _, err := decodeSemanticsRepairAnswer(raw); err == nil {
		t.Fatal("garbage decoded")
	}
}

// TestPIPE151iUnknownFieldStaysRefused: normalization must not launder a
// field the schema does not declare; DisallowUnknownFields still holds.
func TestPIPE151iUnknownFieldStaysRefused(t *testing.T) {
	raw := `{"operations":[{"op":"remove-artifact","artifact_id":"input-b","field":"",` +
		`"value_json":"","invented":"x"}]}`
	if _, _, err := decodeInterfaceRepairAnswer(raw); err == nil {
		t.Fatal("an undeclared field survived normalization")
	}
}

// TestPIPE151iAdvisoryEvidenceFieldIsStrippedNotFatal is the live rung-6
// shape (2026-08-27): the model annotated a correct operation set with an
// "evidence" field no repair schema declares, and DisallowUnknownFields
// discarded the paid turn. The strip is zero-choice -- the base document's
// evidence is host-preserved -- and is said out loud.
func TestPIPE151iAdvisoryEvidenceFieldIsStrippedNotFatal(t *testing.T) {
	raw := `{"operations":[{"op":"replace-field","artifact_id":"input-a",` +
		`"field":"constraints","value_json":"[\"fixed\"]",` +
		`"evidence":"supporting the operators +, -, * and /"}]}`
	answer, corrections, err := decodeInterfaceRepairAnswer(raw)
	if err != nil {
		t.Fatalf("the advisory evidence field still kills the turn: %v", err)
	}
	if len(corrections) != 1 || !strings.Contains(corrections[0], "operations[0].evidence") {
		t.Fatalf("the strip is not named: %v", corrections)
	}
	if answer.Operations[0].ValueJSON != `["fixed"]` {
		t.Fatalf("the operation's substance changed: %+v", answer.Operations[0])
	}
	// Any OTHER unknown field stays fatal: the strip must not become a
	// general unknown-field launderer.
	other := `{"operations":[{"op":"remove-artifact","artifact_id":"input-b",` +
		`"field":"","value_json":"","invented":"x"}]}`
	if _, _, err := decodeInterfaceRepairAnswer(other); err == nil {
		t.Fatal("an undeclared non-advisory field survived")
	}
}
