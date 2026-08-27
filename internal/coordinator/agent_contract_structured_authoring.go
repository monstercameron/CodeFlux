package coordinator

// Structured contract authoring (operator directive 2026-08-24: "use json
// schemas everywhere as it steers the model output and their shape better,
// save for code/text patches"). The //codeflux:atom block is a byte-exact
// 19-field format the strict parser refuses on any drift, and rung 2 spent
// coding-loop rounds watching models mis-format it through apply-patch. The
// model's job is the SUBSTANCE — semantics, preconditions, failure
// behaviour — so it authors exactly that, as schema-validated JSON, and
// atomdoc.GenerateAtomDocumentationComment renders the exact bytes. The
// content stays model-authored at the declaration (AuthoringSourceAuthored);
// only the formatting is mechanical, which is the same division of labour
// every planning phase already uses.

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	agentloop "codeflux.dev/codeflux/internal/agent"
	"codeflux.dev/codeflux/internal/atomdoc"
	"codeflux.dev/codeflux/internal/pipeline"
	"codeflux.dev/codeflux/internal/providers"
)

// contractFieldPayload is one field as the model returns it: exactly one of
// none_reason, text, or items is meaningful; the renderer's own validation
// refuses an empty or double-filled field.
type contractFieldPayload struct {
	NoneReason string   `json:"none_reason"`
	Text       string   `json:"text"`
	Items      []string `json:"items"`
}

// contractJSONKey renders a canonical field label as its JSON property name:
// "Idempotency and retry" becomes idempotency_and_retry.
func contractJSONKey(label string) string {
	return strings.ReplaceAll(strings.ToLower(label), " ", "_")
}

// contractAuthoringSchema is the strict JSON schema one structured contract
// turn must satisfy, built from atomdoc's own canonical field template so the
// two cannot drift.
//
// SchemaFlux adoption (PIPE-165c): RECORD, not adopt.
//
// Three blockers, the first two categorical across every consumer site:
//
//  1. THERE IS NO IMPORTABLE SURFACE. SchemaFlux's schema construction is
//     internal/ops/jsonschema.go's jsonSchemaFor -- unexported, and inside
//     internal/, so Go's own rule keeps it out of this module. Of the 191
//     exported functions in the root package, none builds a schema and none
//     decodes a reply; they are provider-CALLING operations (Extract,
//     Generate, Classify) plus error classification and control-flow sugar.
//  2. THE SCHEMA BYTES MAY NOT MOVE (non-negotiable (b)). Every planning
//     dispatch stores SchemaSHA256 over exactly these bytes, and two sites
//     revalidate a stored turn against freshly rendered ones, so a generator
//     emitting equivalent-but-reordered JSON would invalidate stored turns
//     and break resume. pipe165c_schema_bytes_test.go pins this.
//  3. REJECTION AUTHORITY STAYS HERE (their 19.2.5). SchemaFlux cannot yet
//     observe contract-level degradation, so decode-rejection semantics
//     remain CodeFlux's -- adopting their decode would weaken the rejection
//     machinery rung 6 was fixed with.
//
// Site-specific: this schema IS static, so blocker 1 is the only structural
// one -- but blocker 2 still binds. Its decode (decodeAuthoredContract) also
// unmarshals field-by-field into atomdoc.Document with per-field refusals,
// which is domain adjudication rather than schema conformance; no
// general-purpose decoder expresses it.
func contractAuthoringSchema() *providers.StructuredOutputRequirement {
	fieldShape := `{"type":"object","properties":{` +
		`"none_reason":{"type":"string","maxLength":300},` +
		`"text":{"type":"string","maxLength":1200},` +
		`"items":{"type":"array","maxItems":12,"items":{"type":"string","minLength":1,"maxLength":600}}},` +
		`"required":["none_reason","text","items"],"additionalProperties":false}`
	var properties []string
	var required []string
	properties = append(properties,
		`"opening_sentence":{"type":"string","minLength":8,"maxLength":300}`)
	required = append(required, `"opening_sentence"`)
	for _, field := range atomdoc.CanonicalFieldTemplate() {
		key := contractJSONKey(field.Label)
		properties = append(properties, `"`+key+`":`+fieldShape)
		required = append(required, `"`+key+`"`)
	}
	schema := `{"type":"object","properties":{` + strings.Join(properties, ",") +
		`},"required":[` + strings.Join(required, ",") + `],"additionalProperties":false}`
	return &providers.StructuredOutputRequirement{
		Name: "codeflux_atom_contract", Strict: true,
		Description: "one atom's schema-v1 semantic contract as structured content",
		Schema:      json.RawMessage(schema),
	}
}

// setContractField writes one authored field into the Document slot its
// canonical label names.
func setContractField(doc *atomdoc.Document, label string, field atomdoc.Field) bool {
	slots := map[string]*atomdoc.Field{
		"Purpose":                         &doc.Purpose,
		"Use when":                        &doc.UseWhen,
		"Do not use when":                 &doc.DoNotUseWhen,
		"Semantics":                       &doc.Semantics,
		"Inputs":                          &doc.Inputs,
		"Outputs":                         &doc.Outputs,
		"Preconditions":                   &doc.Preconditions,
		"Postconditions":                  &doc.Postconditions,
		"Effects":                         &doc.Effects,
		"Failure semantics":               &doc.FailureSemantics,
		"Determinism":                     &doc.Determinism,
		"Idempotency and retry":           &doc.IdempotencyAndRetry,
		"Reconciliation and compensation": &doc.ReconciliationAndCompensation,
		"Security and privacy":            &doc.SecurityAndPrivacy,
		"Dependencies and bindings":       &doc.DependenciesAndBindings,
		"Complexity and limits":           &doc.ComplexityAndLimits,
		"Examples":                        &doc.Examples,
		"Verification":                    &doc.Verification,
		"Retrieval concepts":              &doc.RetrievalConcepts,
	}
	slot, known := slots[label]
	if !known {
		return false
	}
	*slot = field
	return true
}

// decodeAuthoredContract turns one structured answer into the renderer's
// inputs. List-versus-prose shape follows the canonical template, never the
// model: a list field's text is ignored and vice versa, so a model that fills
// the wrong member fails the renderer's own emptiness validation rather than
// smuggling a mis-shaped field through.
func decodeAuthoredContract(raw string) (string, atomdoc.Document, error) {
	var payload map[string]json.RawMessage
	if err := json.Unmarshal([]byte(raw), &payload); err != nil {
		return "", atomdoc.Document{}, err
	}
	var opening string
	if openingRaw, present := payload["opening_sentence"]; present {
		if err := json.Unmarshal(openingRaw, &opening); err != nil {
			return "", atomdoc.Document{}, err
		}
	}
	var doc atomdoc.Document
	for _, field := range atomdoc.CanonicalFieldTemplate() {
		key := contractJSONKey(field.Label)
		fieldRaw, present := payload[key]
		if !present {
			return "", atomdoc.Document{}, fmt.Errorf(
				"the authored contract omits %q", field.Label)
		}
		var authored contractFieldPayload
		if err := json.Unmarshal(fieldRaw, &authored); err != nil {
			return "", atomdoc.Document{}, err
		}
		var typed atomdoc.Field
		switch {
		case strings.TrimSpace(authored.NoneReason) != "":
			typed = atomdoc.Field{None: true, Reason: strings.TrimSpace(authored.NoneReason)}
		case field.List:
			items := make([]string, 0, len(authored.Items))
			for _, item := range authored.Items {
				if trimmed := strings.TrimSpace(item); trimmed != "" {
					items = append(items, trimmed)
				}
			}
			typed = atomdoc.Field{Items: items}
		default:
			typed = atomdoc.Field{Text: strings.TrimSpace(authored.Text)}
		}
		if !setContractField(&doc, field.Label, typed) {
			return "", atomdoc.Document{}, fmt.Errorf(
				"no Document slot for %q", field.Label)
		}
	}
	return strings.TrimSpace(opening), doc, nil
}

const contractAuthoringBrief = "Author the semantic contract for exactly one " +
	"Go function, as structured content; the host renders the exact comment " +
	"bytes, so write substance only. opening_sentence must begin with the " +
	"function's own name followed by a space and end as a sentence. For each " +
	"field, fill EXACTLY ONE member: none_reason (a short reason the field " +
	"genuinely does not apply), text (prose), or items (list entries, for " +
	"list-shaped fields). Declare the observed effects honestly — a function " +
	"whose body reaches outside its arguments is not a pure atom, and " +
	"declaring purity its implementation contradicts is refused. Ground " +
	"every claim in the function source and the requirement; never invent " +
	"behaviour the code does not have. Retrieval concepts are the search " +
	"phrases a later task would use to find this atom."

// authorContractsStructured authors and inserts contracts for the named
// functions through the structured path, once per function per run, and
// reports how many landed. Failures are traced and skipped: the prose ask
// remains the fallback for anything this path could not land.
func (execution *AgentExecution) authorContractsStructured(
	ctx context.Context, scope agentScope, missingNames []string,
) int {
	if execution.escalate == nil || len(missingNames) == 0 {
		return 0
	}
	if execution.structuredContractAuthored == nil {
		execution.structuredContractAuthored = map[string]bool{}
	}
	functions, err := readProducedFunctions(scope.worktree)
	if err != nil {
		return 0
	}
	byName := map[string]producedFunction{}
	for _, function := range functions {
		byName[function.Name] = function
	}
	// The reviewer-rung idiom: the configured planning model at low effort.
	rung := execution.settings.PlanningRung
	if parsed, parseErr := pipeline.ParseRung(rung); parseErr == nil {
		parsed.Effort = pipeline.EffortLow
		for _, candidate := range execution.settings.ModelLadder {
			if candidate == parsed.String() {
				rung = candidate
			}
		}
	}
	blocks := map[string]string{}
	var targets []producedFunction
	for _, name := range missingNames {
		function, known := byName[name]
		if !known || execution.structuredContractAuthored[name] {
			continue
		}
		execution.structuredContractAuthored[name] = true
		source, sourceErr := functionSourceExcerpt(scope.worktree, function)
		if sourceErr != nil {
			continue
		}
		model, modelErr := execution.escalate(rung)
		if modelErr != nil {
			tracef("contracts", "structured authoring has no model: %v", modelErr)
			return 0
		}
		facts := fmt.Sprintf(
			"function=%s file=%s signature=%s observed_pure=%t observed_effects=%s",
			function.Name, function.File, function.Signature, function.Pure,
			strings.Join(function.Effects, ", "))
		turn, turnErr := model.ObserveThink(ctx, agentloop.ModelInput{
			TaskGoal: strings.TrimSpace(scope.requirement),
			RepositoryContext: []agentloop.RepositoryContextItem{
				agentContextItem("contract-authoring/brief", contractAuthoringBrief),
				agentContextItem("contract-authoring/observed-facts", facts),
				agentContextItem("contract-authoring/function-source.go", source),
			},
			StructuredOutput: contractAuthoringSchema(),
		})
		if turnErr != nil {
			tracef("contracts", "structured authoring turn for %s failed: %v",
				function.Name, turnErr)
			continue
		}
		opening, doc, decodeErr := decodeAuthoredContract(turn.MessageRedacted)
		if decodeErr != nil {
			tracef("contracts", "structured contract for %s did not decode: %v",
				function.Name, decodeErr)
			continue
		}
		comment, renderErr := atomdoc.GenerateAtomDocumentationComment(
			function.Name, opening, atomdoc.SchemaVersion, doc)
		if renderErr != nil {
			tracef("contracts", "structured contract for %s was refused by the "+
				"renderer: %v", function.Name, renderErr)
			continue
		}
		blocks[function.Name] = comment
		targets = append(targets, function)
	}
	if len(targets) == 0 {
		return 0
	}
	inserted, insertErr := insertAtomCommentBlocks(scope.worktree, targets,
		func(function producedFunction) (string, bool) {
			block, ok := blocks[function.Name]
			return block, ok
		})
	if insertErr != nil {
		tracef("contracts", "structured contract insertion: %v", insertErr)
	}
	return inserted
}

// functionSourceExcerpt reads the declaration's own lines, bounded.
func functionSourceExcerpt(worktree string, function producedFunction) (string, error) {
	raw, err := os.ReadFile(filepath.Join(worktree, filepath.FromSlash(function.File)))
	if err != nil {
		return "", err
	}
	lines := strings.Split(string(raw), "\n")
	start := function.StartLine - 1
	end := function.EndLine
	if start < 0 || start >= len(lines) {
		return "", fmt.Errorf("declaration lines out of range")
	}
	if end > len(lines) {
		end = len(lines)
	}
	excerpt := strings.Join(lines[start:end], "\n")
	const cap = 8000
	if len(excerpt) > cap {
		excerpt = excerpt[:cap] + "\n// ... (truncated)"
	}
	return excerpt, nil
}
