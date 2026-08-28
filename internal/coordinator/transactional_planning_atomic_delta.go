package coordinator

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"sort"
	"strings"

	"codeflux.dev/codeflux/internal/planning"
	"codeflux.dev/codeflux/internal/providers"
	"codeflux.dev/codeflux/internal/repair"
)

type interfaceRepairOperation struct {
	Op         string `json:"op"`
	ArtifactID string `json:"artifact_id"`
	Field      string `json:"field"`
	ValueJSON  string `json:"value_json"`
}

type interfaceRepairAnswer struct {
	Operations []interfaceRepairOperation `json:"operations"`
}

// interfaceRepairPhaseSchemaForCandidate constrains structured decoding to
// exact retained artifact IDs and field names. The projection already carried
// this information as prose/JSON context, but rung 151 showed the model could
// still spend consecutive attempts inventing body, semantics, then grammar on
// an output that has none of those fields. Compact candidate enums remove that
// invalid search space before a response can be produced.
func interfaceRepairPhaseSchemaForCandidate(frontier planning.Graph, scheduled []repair.Surface) (*providers.StructuredOutputRequirement, error) {
	candidate, targets, err := interfaceRepairPromptCandidate(frontier, scheduled)
	if err != nil {
		return nil, err
	}
	replaceSchemas, err := interfaceRepairReplaceFieldSchemas(candidate, targets)
	if err != nil {
		return nil, err
	}
	addTargets, err := interfaceRepairAddChildTargets(candidate, targets)
	if err != nil {
		return nil, err
	}
	replaceTargets := map[string][]string{}
	replaceTypes := map[string]string{}
	for artifactID, fields := range replaceSchemas {
		for field, jsonType := range fields {
			replaceTargets[field] = append(replaceTargets[field], artifactID)
			replaceTypes[field] = jsonType
		}
	}
	branches := make([]any, 0, len(replaceTargets)+len(addTargets)+1)
	replaceFields := make([]string, 0, len(replaceTargets))
	for field := range replaceTargets {
		replaceFields = append(replaceFields, field)
	}
	slices.Sort(replaceFields)
	for _, field := range replaceFields {
		artifacts := replaceTargets[field]
		slices.Sort(artifacts)
		branches = append(branches, interfaceRepairOperationSchemaBranch(
			"replace-field", artifacts, field,
			interfaceRepairStructuredValueSchema(field, replaceTypes[field]),
		))
	}
	addFields := make([]string, 0, len(addTargets))
	for field := range addTargets {
		addFields = append(addFields, field)
	}
	slices.Sort(addFields)
	for _, field := range addFields {
		artifacts := addTargets[field]
		slices.Sort(artifacts)
		branches = append(branches, interfaceRepairOperationSchemaBranch(
			"add-child", artifacts, field,
			interfaceRepairStructuredChildSchema(field),
		))
	}
	branches = append(branches, interfaceRepairOperationSchemaBranch("remove-artifact", targets, "", map[string]any{
		"type": "string", "enum": []string{""},
	}))
	schema := map[string]any{
		"type": "object",
		"properties": map[string]any{
			"operations": map[string]any{
				"type": "array", "minItems": 1, "maxItems": 32,
				"items": map[string]any{"anyOf": branches},
			},
		},
		"required":             []string{"operations"},
		"additionalProperties": false,
	}
	encoded, err := json.Marshal(schema)
	if err != nil {
		return nil, err
	}
	return &providers.StructuredOutputRequirement{
		Name: "planning_interface_atomic_repair", Strict: true,
		Description: "candidate-bound atomic operations against exact retained interface artifact IDs and fields",
		Schema:      encoded,
	}, nil
}

// interfaceRepairStructuredValueSchema makes the provider validate the value
// that value_json carries, not merely the outer JSON string used by durable
// storage. The transport normalizer re-encodes the typed value into that
// string after receipt. This removes a repeated paid-retry class where a model
// returned "evidence":"clause" for a declared []string or invented aliases
// inside an opaque add-child string that the provider could not inspect.
func interfaceRepairStructuredValueSchema(field, jsonType string) map[string]any {
	allowed := interfaceRepairValueJSONSchema(field, jsonType)
	if encoded, ok := allowed["enum"].([]string); ok {
		values := make([]any, 0, len(encoded))
		for _, item := range encoded {
			var value any
			if json.Unmarshal([]byte(item), &value) == nil {
				values = append(values, value)
			}
		}
		return map[string]any{"type": "string", "enum": values}
	}
	switch jsonType {
	case "integer", "number":
		return map[string]any{"type": "integer"}
	case "boolean":
		return map[string]any{"type": "boolean"}
	case "array", "array<string>":
		return map[string]any{"type": "array", "maxItems": 32, "items": map[string]any{"type": "string", "minLength": 1, "maxLength": 1000}}
	case "null":
		return map[string]any{"type": "null"}
	default:
		result := map[string]any{"type": "string", "maxLength": 1000}
		if pattern, ok := allowed["pattern"].(string); ok {
			// The old constraint describes JSON text (including quote
			// characters). The structured field itself needs only its
			// corresponding nonempty/possibly-empty string bound.
			if pattern == `^".+"$` {
				result["minLength"] = 1
			}
		}
		return result
	}
}

func interfaceRepairStructuredChildSchema(collection string) map[string]any {
	fields := interfaceRepairAddChildObjectSchemas()[collection]
	properties := make(map[string]any, len(fields))
	required := make([]string, 0, len(fields))
	for field, jsonType := range fields {
		required = append(required, field)
		if jsonType == "array<object>" && field == "segments" {
			properties[field] = map[string]any{
				"type": "array", "minItems": 1, "maxItems": 32,
				"items": interfaceRepairStructuredChildSchema("segments"),
			}
			continue
		}
		properties[field] = interfaceRepairStructuredValueSchema(field, jsonType)
	}
	slices.Sort(required)
	return map[string]any{
		"type": "object", "properties": properties, "required": required,
		"additionalProperties": false,
	}
}

func interfaceRepairOperationSchemaBranch(op string, artifactIDs []string, field string, valueSchema map[string]any) map[string]any {
	return map[string]any{
		"type": "object",
		"properties": map[string]any{
			"op":          map[string]any{"type": "string", "enum": []string{op}},
			"artifact_id": map[string]any{"type": "string", "enum": artifactIDs},
			"field":       map[string]any{"type": "string", "enum": []string{field}},
			"value_json":  valueSchema,
		},
		"required":             []string{"op", "artifact_id", "field", "value_json"},
		"additionalProperties": false,
	}
}

func interfaceRepairValueJSONSchema(field, jsonType string) map[string]any {
	result := map[string]any{"type": "string", "maxLength": 8000}
	allowed := map[string][]string{
		"kind":                     {"cli", "api", "library", "event", "file", "ui", "other"},
		"transport":                {"argv", "stdin", "api-field", "parameter", "event", "environment", "file", "http", "socket", "ui-control", "other"},
		"cardinality":              {"required-one", "optional-one", "repeated", "variadic"},
		"domain":                   {"opaque-string", "integer", "boolean", "enum", "path", "json", "uuid", "date", "decimal", "bytes", "xml", "stream", "other"},
		"missing_policy":           {"accepted", "rejected", "not-applicable", "unspecified"},
		"malformed_policy":         {"accepted", "rejected", "not-applicable", "unspecified"},
		"additional_output_policy": {"accepted", "rejected", "not-applicable", "unspecified"},
		"terminator_policy":        {"unspecified", "newline", "no-newline", "other-explicit"},
		"line_ending_policy":       {"lf", "crlf", "either", "unspecified"},
		"final_terminator_policy":  {"required", "optional", "forbidden", "unspecified"},
		"occurrence_policy":        {"exactly-one", "zero-or-one", "zero-or-more", "one-or-more", "counted-by-input", "unspecified"},
		"packing":                  {"fields-once", "single-record-repeated-field"},
		"field_delimiter":          {"none", "space", "whitespace", "tab", "comma", "colon", "equals", "unspecified"},
		"record_delimiter":         {"line", "eof", "unspecified"},
		"termination":              {"fixed", "before-literal-input", "eof", "unspecified"},
		"policy_kind":              {"missing", "malformed", "range", "occurrence", "field-delimiter", "record-delimiter", "final-terminator", "output-terminator", "error-channel", "exit-status", "extra-input", "eof", "blank-line", "trailing-data", "incomplete-record", "arithmetic-overflow", "division-rounding", "division-by-zero", "integer-domain", "final-stack-cardinality", "position-domain", "empty-pattern", "duplicate-pattern", "ordering-comparator", "resource-limits", "occurrence-order-strategy", "rate-limit-scope", "rate-limit-window", "other"},
		"class":                    {"blocking-ambiguity", "implementation-choice", "explicitly-unconstrained", "preserved-freedom", "requires-user"},
	}
	if values := allowed[field]; len(values) != 0 {
		encoded := make([]string, 0, len(values))
		for _, value := range values {
			body, _ := json.Marshal(value)
			encoded = append(encoded, string(body))
		}
		result["enum"] = encoded
		return result
	}
	switch jsonType {
	case "string":
		nonempty := map[string]bool{
			"name": true, "channel": true, "framing": true, "condition": true,
			"policy": true, "scope_id": true, "field": true, "constraint": true, "statement": true,
		}
		if nonempty[field] {
			result["pattern"] = `^".+"$`
		} else {
			result["pattern"] = `^".*"$`
		}
	case "number", "integer":
		if field == "position" {
			result["pattern"] = `^-?(0|[1-9][0-9]*)$`
		} else {
			result["pattern"] = `^(0|[1-9][0-9]*)$`
		}
	case "boolean":
		result["enum"] = []string{"true", "false"}
	case "array", "array<string>":
		result["pattern"] = `^\[.*\]$`
	case "null":
		result["enum"] = []string{"null"}
	default:
		result["pattern"] = `^\{.*\}$`
	}
	return result
}

func interfaceRepairAddChildValueConstraints() map[string]map[string]map[string]any {
	result := map[string]map[string]map[string]any{}
	for collection, fields := range interfaceRepairAddChildObjectSchemas() {
		result[collection] = map[string]map[string]any{}
		for field, jsonType := range fields {
			result[collection][field] = interfaceRepairValueJSONSchema(field, jsonType)
		}
	}
	return result
}

func interfaceRepairInstruction() string {
	return `Repair the frozen interface candidate only through atomic operations. Do not return interfaces or recreate the phase. Each operation artifact_id MUST be copied exactly from operation_target_artifact_ids. canonical_surface_ids and srf_* values are durable host identities, never operation targets. active_group_base_candidate is the exact lower-case JSON document the host will patch. replace-field changes one existing scalar or scalar-array field: the exact artifact_id/field pair MUST appear in operation_replace_field_schemas, and value_json must satisfy operation_replace_field_value_constraints. Replacing an object-array container such as inputs, outputs, statuses, unresolved, grammars, segments, or deferred_semantics is forbidden. add-child targets a retained parent artifact, names an existing object-array field, and value_json is exactly one new child object. For add-child, field MUST appear in operation_add_child_object_schemas, the decoded value_json object MUST contain exactly the listed lower-case keys with the listed JSON value types, and every value MUST satisfy operation_add_child_value_constraints; never invent aliases such as status, classification, description, or question. Every unresolved child must use one supported policy_kind and each scope_id/policy_kind pair must be unique within its interface. Scope the new leaf to the exact artifact whose policy changes: operand admission belongs to its input, while result range or arithmetic-result overflow belongs to the result output; do not default to an input merely because the finding also reads it. Use policy_kind="missing" for an unresolved missing_policy choice, policy_kind="malformed" for an unresolved malformed_policy choice, policy_kind="range" for an operand or result range choice, policy_kind="arithmetic-overflow" for arithmetic-result overflow, policy_kind="division-rounding" for non-integral integer quotient convention, policy_kind="division-by-zero" for zero-divisor behavior, and policy_kind="other" only for a choice with no more specific supported kind. remove-artifact removes one exact non-root artifact and requires field="" and value_json="". JSON field names are case-sensitive and MUST be copied exactly from the supplied schemas. Never edit IDs. Emit only operations needed by active_group.finding_ids and active_group.scheduled_surfaces. Unscheduled and omitted artifacts are immutable. Preserve all known-good framing, terminators, evidence, unresolved policies, grammar, acceptance bindings, outputs, statuses, and deferred semantics. Prefer the smallest number of operations; do not clean up adjacent data.

When a confirmed finding says that a wire identifier was invented but the logical input itself is required, preserve the input and its nonempty logical name. Represent the unchosen wire binding with transport="other", position=-1, and key="", then add one implementation-choice unresolved child on the owning interface whose scope_id is that input ID and whose policy_kind is "other". Do not erase the input name: name is the logical value, not the HTTP key. For any newly added method, route, header, cookie, field, or other input, missing_policy and malformed_policy must remain "unspecified" unless that input's exact evidence literally states a missing, absent, malformed, invalid, or parse policy; being required does not itself authorize inventing rejection behavior. A nonempty literal requires evidence containing that literal as a whole delimited token together with its exact contiguous surrounding words; never cite only POST, only a path, or another bare literal, and never splice an enumerating clause prefix to one later member while omitting intervening members. When acceptance-only output bytes or statuses were promoted into a general contract, preserve prose-backed logical outputs and behavior, relax only the unsupported general policy, and add a scoped implementation-choice unresolved child when the representation remains selectable. An acceptance vector remains exact and immutable; it is the oracle for that one journey, not permission to delete the logical interaction.`
}

func interfaceRepairJSONType(value any) string {
	switch typed := value.(type) {
	case string:
		return "string"
	case float64:
		return "number"
	case bool:
		return "boolean"
	case []any:
		if len(typed) == 0 {
			return "array"
		}
		switch typed[0].(type) {
		case string:
			return "array<string>"
		case map[string]any:
			return "array<object>"
		default:
			return "array"
		}
	case nil:
		return "null"
	default:
		return "object"
	}
}

func interfaceRepairFieldJSONType(field string, value any) string {
	switch field {
	case "constraints", "evidence", "input_ids":
		// Go nil slices marshal as null while populated slices marshal as arrays.
		// They are one typed interface field, not competing repair grammars, and
		// a repair must be able to populate an empty retained slice.
		return "array<string>"
	default:
		return interfaceRepairJSONType(value)
	}
}

func interfaceRepairReplaceFieldSchemas(candidate json.RawMessage, targets []string) (map[string]map[string]string, error) {
	var document any
	if err := json.Unmarshal(candidate, &document); err != nil {
		return nil, err
	}
	result := map[string]map[string]string{}
	for _, id := range targets {
		location, found := findInterfaceJSONArtifact(document, id)
		if !found {
			continue
		}
		fields := map[string]string{}
		for field, value := range location.object {
			_, objectArray := interfaceRepairAddChildObjectSchemas()[field]
			if field != "id" && !objectArray {
				fields[field] = interfaceRepairFieldJSONType(field, value)
			}
		}
		result[id] = fields
	}
	return result, nil
}

func interfaceRepairReplaceFieldValueConstraints(candidate json.RawMessage, targets []string) (map[string]map[string]map[string]any, error) {
	schemas, err := interfaceRepairReplaceFieldSchemas(candidate, targets)
	if err != nil {
		return nil, err
	}
	result := make(map[string]map[string]map[string]any, len(schemas))
	for artifactID, fields := range schemas {
		result[artifactID] = make(map[string]map[string]any, len(fields))
		for field, jsonType := range fields {
			result[artifactID][field] = interfaceRepairValueJSONSchema(field, jsonType)
		}
	}
	return result, nil
}

func interfaceRepairAddChildTargets(candidate json.RawMessage, targets []string) (map[string][]string, error) {
	var document any
	if err := json.Unmarshal(candidate, &document); err != nil {
		return nil, err
	}
	known := interfaceRepairAddChildObjectSchemas()
	result := map[string][]string{}
	for _, artifactID := range targets {
		location, found := findInterfaceJSONArtifact(document, artifactID)
		if !found {
			continue
		}
		for field := range known {
			if _, exists := location.object[field].([]any); exists {
				result[field] = append(result[field], artifactID)
			}
		}
	}
	// A finding routed to an exact child may need to retain that logical child
	// while recording one new implementation-choice leaf scoped to it. The leaf
	// lives in the owning interface's unresolved collection, so exposing only
	// the child itself made the required atomic operation inexpressible. Expose
	// only that owner's unresolved container here; the scope gate separately
	// requires the new child's scope_id to equal an assigned artifact, so this
	// does not grant authority over siblings or other child collections.
	targetSet := make(map[string]bool, len(targets))
	for _, target := range targets {
		targetSet[target] = true
	}
	if root, ok := document.(map[string]any); ok {
		if interfaces, ok := root["interfaces"].([]any); ok {
			for _, rawInterface := range interfaces {
				owner, ok := rawInterface.(map[string]any)
				if !ok {
					continue
				}
				ownerID, _ := owner["id"].(string)
				if ownerID == "" {
					continue
				}
				assignedChild := false
				var visit func(any)
				visit = func(value any) {
					switch typed := value.(type) {
					case map[string]any:
						if id, _ := typed["id"].(string); id != ownerID && targetSet[id] {
							assignedChild = true
						}
						for _, child := range typed {
							visit(child)
						}
					case []any:
						for _, child := range typed {
							visit(child)
						}
					}
				}
				visit(owner)
				if assignedChild {
					result["unresolved"] = append(result["unresolved"], ownerID)
				}
			}
		}
	}
	for field := range result {
		slices.Sort(result[field])
		result[field] = slices.Compact(result[field])
	}
	return result, nil
}

// interfaceRepairAddChildObjectSchemas gives the model the exact wire shape for
// every object-array that the atomic patcher can extend. Empty arrays in the
// retained candidate otherwise provide no field-name evidence and repeatedly
// cause plausible but invalid aliases to be invented on repair retries.
func interfaceRepairAddChildObjectSchemas() map[string]map[string]string {
	return map[string]map[string]string{
		"inputs": {
			"id": "string", "name": "string", "transport": "string", "position": "integer", "key": "string",
			"cardinality": "string", "domain": "string", "constraints": "array<string>", "literal": "string",
			"missing_policy": "string", "malformed_policy": "string", "evidence": "array<string>",
		},
		"outputs": {
			"id": "string", "channel": "string", "domain": "string", "cardinality": "string", "framing": "string",
			"condition": "string", "additional_output_policy": "string", "terminator_policy": "string",
			"constraints": "array<string>", "evidence": "array<string>",
		},
		"statuses": {
			"id": "string", "condition": "string", "policy": "string", "evidence": "array<string>",
		},
		"unresolved": {
			"id": "string", "scope_id": "string", "policy_kind": "string", "field": "string", "class": "string", "constraint": "string",
		},
		"grammars": {
			"id": "string", "transport": "string", "framing": "string", "line_ending_policy": "string",
			"final_terminator_policy": "string", "segments": "array<object>", "evidence": "array<string>",
		},
		"segments": {
			"id": "string", "order": "integer", "cardinality": "string", "occurrence_policy": "string", "packing": "string",
			"input_ids": "array<string>", "field_delimiter": "string", "record_delimiter": "string", "termination": "string",
			"terminator_input_id": "string", "count_input_id": "string", "evidence": "array<string>",
		},
		"deferred_semantics": {
			"id": "string", "statement": "string", "evidence": "array<string>",
		},
	}
}

func interfaceRepairPromptCandidate(frontier planning.Graph, scheduled []repair.Surface) (json.RawMessage, []string, error) {
	current, err := acceptedInterfaceRepairSource(frontier)
	if err != nil {
		return nil, nil, err
	}
	encoded, err := json.Marshal(interfaceAnswerFromSpecification(*current))
	if err != nil {
		return nil, nil, err
	}
	scheduledNames := map[string]bool{}
	for _, surface := range scheduled {
		scheduledNames[surface.Name] = true
	}
	all := scheduledNames[current.ID] || scheduledNames["planning-frontier"]
	targets := map[string]bool{}
	add := func(id string, ownerSelected bool) {
		if id != "" && (all || ownerSelected || scheduledNames[id]) {
			targets[id] = true
		}
	}
	for _, surface := range current.Surfaces {
		ownerSelected := scheduledNames[surface.ID]
		add(surface.ID, ownerSelected)
		for _, input := range surface.Inputs {
			add(input.ID, ownerSelected)
		}
		for _, output := range surface.Outputs {
			add(output.ID, ownerSelected)
		}
		for _, status := range surface.Statuses {
			add(status.ID, ownerSelected)
		}
		for _, unresolved := range surface.Unresolved {
			add(unresolved.ID, ownerSelected)
		}
		for _, grammar := range surface.Grammars {
			add(grammar.ID, ownerSelected)
			for _, segment := range grammar.Segments {
				add(segment.ID, ownerSelected)
			}
		}
	}
	for _, deferred := range current.DeferredSemantics {
		add(deferred.ID, scheduledNames[deferred.ScopeID])
	}
	for _, evidence := range current.EvidenceRecords {
		add(evidence.ID, scheduledNames[evidence.ScopeID])
	}
	result := make([]string, 0, len(targets))
	for id := range targets {
		result = append(result, id)
	}
	slices.Sort(result)
	if len(result) == 0 {
		return nil, nil, errors.New("interface repair schedule resolves to no operation target artifact IDs")
	}
	return json.RawMessage(encoded), result, nil
}

func decodeInterfaceRepairAnswer(raw string) (interfaceRepairAnswer, []string, error) {
	// PIPE-151i: resolve trivially mechanical shape mismatches before the
	// strict decode, so a semantically exact answer is not a wasted paid turn.
	raw, corrections := normalizeRepairAnswerShapes(raw, interfaceRepairShapeExpectations())
	decoder := json.NewDecoder(strings.NewReader(raw))
	decoder.DisallowUnknownFields()
	var answer interfaceRepairAnswer
	if err := decoder.Decode(&answer); err != nil {
		return interfaceRepairAnswer{}, corrections, err
	}
	if len(answer.Operations) == 0 || len(answer.Operations) > 32 {
		return interfaceRepairAnswer{}, corrections, errors.New("interface repair requires 1..32 atomic operations")
	}
	for _, operation := range answer.Operations {
		if strings.TrimSpace(operation.ArtifactID) == "" || strings.Contains(operation.Field, ".") || operation.Field == "id" {
			return interfaceRepairAnswer{}, corrections, errors.New("interface repair operation has invalid target or field")
		}
		switch operation.Op {
		case "replace-field", "add-child":
			if operation.Field == "" || operation.ValueJSON == "" || !json.Valid([]byte(operation.ValueJSON)) {
				return interfaceRepairAnswer{}, corrections, errors.New("interface repair operation has invalid JSON value")
			}
		case "remove-artifact":
			if operation.Field != "" || operation.ValueJSON != "" {
				return interfaceRepairAnswer{}, corrections, errors.New("remove-artifact must omit field and value")
			}
		default:
			return interfaceRepairAnswer{}, corrections, fmt.Errorf("unsupported interface repair operation %q", operation.Op)
		}
	}
	return answer, corrections, nil
}

type interfaceJSONLocation struct{ object map[string]any }

func findInterfaceJSONArtifact(value any, id string) (interfaceJSONLocation, bool) {
	var walk func(any) (interfaceJSONLocation, bool)
	walk = func(current any) (interfaceJSONLocation, bool) {
		switch typed := current.(type) {
		case map[string]any:
			if candidate, _ := typed["id"].(string); candidate == id {
				return interfaceJSONLocation{object: typed}, true
			}
			for _, child := range typed {
				if found, ok := walk(child); ok {
					return found, true
				}
			}
		case []any:
			for _, child := range typed {
				if found, ok := walk(child); ok {
					return found, true
				}
			}
		}
		return interfaceJSONLocation{}, false
	}
	return walk(value)
}

func removeInterfaceJSONArtifact(value any, id string) (any, bool) {
	switch typed := value.(type) {
	case map[string]any:
		for key, child := range typed {
			updated, removed := removeInterfaceJSONArtifact(child, id)
			if removed {
				typed[key] = updated
				return typed, true
			}
		}
	case []any:
		for index, child := range typed {
			if object, ok := child.(map[string]any); ok {
				if candidate, _ := object["id"].(string); candidate == id {
					return append(typed[:index:index], typed[index+1:]...), true
				}
			}
			updated, removed := removeInterfaceJSONArtifact(child, id)
			if removed {
				typed[index] = updated
				return typed, true
			}
		}
	}
	return value, false
}

// removeInterfaceJSONScopedDependents removes canonical unresolved leaves
// whose scope ceases to exist with an exact artifact removal. Leaving those
// host-known dependents for the model to discover made the otherwise-correct
// first repair fail with an unknown-scope error and triggered expensive retry
// guessing. Only exact scope_id equality is cascaded; siblings and prose
// references remain untouched and independently validated.
func removeInterfaceJSONScopedDependents(value any, removedScopeID string) (any, int) {
	switch typed := value.(type) {
	case map[string]any:
		removed := 0
		for key, child := range typed {
			updated, count := removeInterfaceJSONScopedDependents(child, removedScopeID)
			typed[key] = updated
			removed += count
		}
		return typed, removed
	case []any:
		result := make([]any, 0, len(typed))
		removed := 0
		for _, child := range typed {
			if object, ok := child.(map[string]any); ok {
				scopeID, _ := object["scope_id"].(string)
				if scopeID == removedScopeID {
					removed++
					continue
				}
			}
			updated, count := removeInterfaceJSONScopedDependents(child, removedScopeID)
			result = append(result, updated)
			removed += count
		}
		return result, removed
	default:
		return value, 0
	}
}

func applyAtomicInterfaceRepair(frontier planning.Graph, raw string) (interfacePhaseAnswer, []string, error) {
	operations, corrections, err := decodeInterfaceRepairAnswer(raw)
	if err != nil {
		return interfacePhaseAnswer{}, corrections, err
	}
	current, err := acceptedInterfaceRepairSource(frontier)
	if err != nil {
		return interfacePhaseAnswer{}, corrections, err
	}
	base := interfaceAnswerFromSpecification(*current)
	body, err := json.Marshal(base)
	if err != nil {
		return interfacePhaseAnswer{}, corrections, err
	}
	var document any
	if err := json.Unmarshal(body, &document); err != nil {
		return interfacePhaseAnswer{}, corrections, err
	}
	baseRemovable := make(map[string]bool, len(operations.Operations))
	for _, operation := range operations.Operations {
		if operation.Op != "remove-artifact" {
			continue
		}
		_, baseRemovable[operation.ArtifactID] = findInterfaceJSONArtifact(document, operation.ArtifactID)
	}
	for _, operation := range operations.Operations {
		if operation.Op == "remove-artifact" {
			var removed bool
			document, removed = removeInterfaceJSONArtifact(document, operation.ArtifactID)
			if !removed {
				// Removing an exact parent also removes only unresolved leaves
				// scoped to it. The model may explicitly include that same leaf
				// in its atomic list; accept the redundant removal only when the
				// artifact existed in the frozen base document.
				if baseRemovable[operation.ArtifactID] {
					continue
				}
				return interfacePhaseAnswer{}, corrections, fmt.Errorf(
					"atomic interface repair target %q does not exist or is a root; the repairable artifact ids on the frozen base are: %s",
					operation.ArtifactID, strings.Join(interfaceJSONArtifactIDs(document), ", "))
			}
			document, _ = removeInterfaceJSONScopedDependents(document, operation.ArtifactID)
			continue
		}
		location, found := findInterfaceJSONArtifact(document, operation.ArtifactID)
		if !found {
			// PIPE-151br: run 5 of rung 157 paid TEN provider turns inventing
			// repair-target ids ("unresolved-grace-transport", "-value") while
			// the real inventory sat in the frozen base document the host
			// holds. A rejection that names the valid ids is a repair
			// instruction; one that only says "does not exist" is a dare.
			return interfacePhaseAnswer{}, corrections, fmt.Errorf(
				"atomic interface repair target %q does not exist; the repairable artifact ids on the frozen base are: %s",
				operation.ArtifactID, strings.Join(interfaceJSONArtifactIDs(document), ", "))
		}
		switch operation.Op {
		case "replace-field":
			if _, exists := location.object[operation.Field]; !exists {
				return interfacePhaseAnswer{}, corrections, fmt.Errorf("atomic interface repair field %q does not exist on %q", operation.Field, operation.ArtifactID)
			}
			if _, objectArray := interfaceRepairAddChildObjectSchemas()[operation.Field]; objectArray {
				return interfacePhaseAnswer{}, corrections, fmt.Errorf("atomic interface repair field %q is an object-array container; use exact add-child or remove-artifact operations", operation.Field)
			}
			var replacement any
			if err := json.Unmarshal([]byte(operation.ValueJSON), &replacement); err != nil {
				return interfacePhaseAnswer{}, corrections, err
			}
			location.object[operation.Field] = replacement
		case "add-child":
			children, ok := location.object[operation.Field].([]any)
			if !ok {
				return interfacePhaseAnswer{}, corrections, fmt.Errorf("atomic interface repair field %q is not a child array", operation.Field)
			}
			var child any
			if err := json.Unmarshal([]byte(operation.ValueJSON), &child); err != nil {
				return interfacePhaseAnswer{}, corrections, err
			}
			childObject, ok := child.(map[string]any)
			if !ok || strings.TrimSpace(fmt.Sprint(childObject["id"])) == "" {
				return interfacePhaseAnswer{}, corrections, errors.New("atomic interface repair child requires an ID")
			}
			childID := strings.TrimSpace(fmt.Sprint(childObject["id"]))
			existingIndex := slices.IndexFunc(children, func(member any) bool {
				object, isObject := member.(map[string]any)
				return isObject && strings.TrimSpace(fmt.Sprint(object["id"])) == childID
			})
			if existingIndex >= 0 {
				// A child addressed by an ID the container already holds is a
				// replay or a rewrite of that member, never a second copy: the
				// per-surface uniqueness invariant makes the duplicate
				// unrepresentable, and rung 150 r12 burned its interface
				// budget re-adding an existing Accept-Encoding input into
				// exactly that refusal, three identical rejections in a row.
				// Same doctrine as the idempotent semantics member operations:
				// apply the addressed end state, record what the host did, and
				// let the fresh L9 review judge the meaning.
				if reflect.DeepEqual(children[existingIndex], child) {
					corrections = append(corrections, fmt.Sprintf(
						"add-child %q on %q replays an identical existing member; no change was needed", childID, operation.ArtifactID))
				} else {
					corrections = append(corrections, fmt.Sprintf(
						"add-child %q on %q addresses an existing member id and was applied as a replacement of that member", childID, operation.ArtifactID))
					children[existingIndex] = child
					location.object[operation.Field] = children
				}
			} else {
				location.object[operation.Field] = append(children, child)
			}
		}
	}
	encoded, err := json.Marshal(document)
	if err != nil {
		return interfacePhaseAnswer{}, corrections, err
	}
	decoder := json.NewDecoder(bytes.NewReader(encoded))
	decoder.DisallowUnknownFields()
	var result interfacePhaseAnswer
	if err := decoder.Decode(&result); err != nil {
		return interfacePhaseAnswer{}, corrections, err
	}
	return result, corrections, nil
}

// interfaceJSONArtifactIDs collects every artifact id in the frozen base
// document, bounded and sorted, so a repair rejection can state the valid
// inventory instead of demanding the model guess it (PIPE-151br).
func interfaceJSONArtifactIDs(document any) []string {
	ids := map[string]bool{}
	var walk func(value any)
	walk = func(value any) {
		switch typed := value.(type) {
		case map[string]any:
			if id, ok := typed["id"].(string); ok && strings.TrimSpace(id) != "" {
				ids[id] = true
			}
			for _, child := range typed {
				walk(child)
			}
		case []any:
			for _, child := range typed {
				walk(child)
			}
		}
	}
	walk(document)
	collected := make([]string, 0, len(ids))
	for id := range ids {
		collected = append(collected, id)
	}
	sort.Strings(collected)
	const bound = 64
	if len(collected) > bound {
		collected = append(collected[:bound], "…")
	}
	return collected
}
