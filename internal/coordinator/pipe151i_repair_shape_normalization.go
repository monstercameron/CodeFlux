package coordinator

// Host normalization of trivial repair-payload shape mismatches (PIPE-151i,
// the PIPE-149a rule applied to repair payloads).
//
// A Sol repair turn died on string-vs-[]string: the answer was semantically
// exact and the strict decoder threw the whole paid turn away over a shape
// the host can resolve with zero semantic choice. The corrections here are
// deliberately that narrow:
//
//   - a bare string where the schema declares an array of strings becomes the
//     one-element array holding it;
//   - a one-element array of strings where the schema declares a string
//     becomes that element;
//   - a JSON object or array where the schema declares a string CARRYING
//     JSON (value_json) becomes its compact encoding.
//
// Nothing is invented, dropped, or reinterpreted: a shape this table does not
// name decodes exactly as it arrived and fails exactly as it did before, and
// every correction is returned so the caller says it out loud. Authority is
// untouched -- the corrected payload still passes the same strict decoder,
// the same operation validation, and the same downstream graph checks.

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"
)

// repairShapeExpectations names, per payload field, the one declared shape a
// mismatched value may be mechanically returned to.
type repairShapeExpectations struct {
	// arrayOfString fields declare []string; a bare string is wrapped.
	arrayOfString map[string]bool
	// scalarString fields declare string; a one-element string array is
	// unwrapped.
	scalarString map[string]bool
	// jsonCarryingString fields declare a string whose CONTENT is JSON; a
	// structured value is re-encoded into that string.
	jsonCarryingString map[string]bool
	// droppableAdvisory fields are undeclared by the schema and carry no
	// operation semantics -- an "evidence" note the model attaches out of
	// habit because every OTHER planning schema demands one. Stripping it is
	// zero-choice: the repair schemas deliberately carry no evidence field
	// and the base document's evidence is host-preserved, so a paid turn
	// must not die for annotating itself (live rung-6 turn, 2026-08-27:
	// `json: unknown field "evidence"` discarded a correct operation set).
	droppableAdvisory map[string]bool
}

func semanticsRepairShapeExpectations() repairShapeExpectations {
	return repairShapeExpectations{
		arrayOfString: map[string]bool{"source_ids": true, "relation_ids": true},
		scalarString: map[string]bool{
			"op": true, "relation_id": true, "kind": true,
			"subject_source_id": true, "member_id": true,
		},
		droppableAdvisory: map[string]bool{"evidence": true},
	}
}

func interfaceRepairShapeExpectations() repairShapeExpectations {
	return repairShapeExpectations{
		scalarString:       map[string]bool{"op": true, "artifact_id": true, "field": true},
		jsonCarryingString: map[string]bool{"value_json": true},
		droppableAdvisory:  map[string]bool{"evidence": true},
	}
}

// normalizeRepairAnswerShapes returns the payload with every correctable
// shape mismatch resolved, plus one line per correction. A payload that is
// not an object holding an operations array, or that parses as no JSON at
// all, is returned unchanged so the strict decoder reports its own truth.
func normalizeRepairAnswerShapes(
	raw string, expectations repairShapeExpectations,
) (string, []string) {
	var document map[string]any
	if err := json.Unmarshal([]byte(raw), &document); err != nil {
		return raw, nil
	}
	operations, isArray := document["operations"].([]any)
	if !isArray {
		return raw, nil
	}
	var corrections []string
	for index, entry := range operations {
		operation, isObject := entry.(map[string]any)
		if !isObject {
			continue
		}
		fields := make([]string, 0, len(operation))
		for field := range operation {
			fields = append(fields, field)
		}
		sort.Strings(fields)
		for _, field := range fields {
			value := operation[field]
			if field == "value_json" && value == "" && operation["op"] == "remove-artifact" {
				continue
			}
			if expectations.droppableAdvisory[field] {
				delete(operation, field)
				corrections = append(corrections, fmt.Sprintf(
					"operations[%d].%s: an advisory field the schema does not declare was dropped",
					index, field))
				continue
			}
			switch {
			case expectations.arrayOfString[field]:
				if text, isString := value.(string); isString {
					operation[field] = []any{text}
					corrections = append(corrections, fmt.Sprintf(
						"operations[%d].%s: a bare string was wrapped into its declared string array",
						index, field))
				}
			case expectations.scalarString[field]:
				if list, isList := value.([]any); isList && len(list) == 1 {
					if text, isString := list[0].(string); isString {
						operation[field] = text
						corrections = append(corrections, fmt.Sprintf(
							"operations[%d].%s: a one-element string array was unwrapped into its declared string",
							index, field))
					}
				}
			case expectations.jsonCarryingString[field]:
				if text, isString := value.(string); isString && !json.Valid([]byte(text)) {
					encoded, err := json.Marshal(text)
					if err == nil {
						operation[field] = string(encoded)
						corrections = append(corrections, fmt.Sprintf(
							"operations[%d].%s: a typed string value was encoded into its declared JSON-carrying string",
							index, field))
					}
				} else if !isString && value != nil {
					encoded, err := json.Marshal(value)
					if err == nil {
						operation[field] = string(encoded)
						corrections = append(corrections, fmt.Sprintf(
							"operations[%d].%s: a structured value was re-encoded into its declared JSON-carrying string",
							index, field))
					}
				}
			}
		}
	}
	if len(corrections) == 0 {
		return raw, nil
	}
	normalized, err := json.Marshal(document)
	if err != nil {
		return raw, nil
	}
	return string(normalized), corrections
}

// repairShapeCorrectionLine renders the corrections for the narration, so a
// reader of the run sees that the host repaired the payload's shape and
// exactly where.
func repairShapeCorrectionLine(phase string, corrections []string) string {
	return fmt.Sprintf(
		"The host corrected %d trivial %s repair payload shape mismatch(es) rather than buying another turn: %s.",
		len(corrections), phase, strings.Join(corrections, "; "))
}
