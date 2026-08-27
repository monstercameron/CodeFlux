package coordinator

// Structured data-model authoring (operator directive 2026-08-24: JSON
// schemas everywhere a model output has a shape). Stage 44's population is
// the named types the produced source introduces; rung 4 is the first rung
// whose tree declares one, which turned the stage's "not derived yet" skip
// unauthorized and blocked the evidence bundle — the forcing function the
// stage's own comment predicted. The derivation is one focused turn: the
// harness scans the real type declarations mechanically, the model authors
// only the design judgments — each type's kind, its invariants, and what
// its construction rules out — and pipeline.ValidateDataModel remains the
// sole gate on the result. Type names are steered by the schema itself: the
// enum of scanned names, so the model cannot cite a type the source does
// not declare.

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"go/ast"
	"go/format"
	"go/token"
	"sort"
	"strings"

	agentloop "codeflux.dev/codeflux/internal/agent"
	"codeflux.dev/codeflux/internal/pipeline"
	"codeflux.dev/codeflux/internal/providers"
)

const dataModelAuthoringBrief = `You are declaring the data model for the
produced source you are shown: every named type it introduces, what each
one holds true, and what each one's construction rules out.

For EACH type in the source, return:
- kind: the shape the design chose — "struct", "enum", "sum",
  "distinct-id", "newtype", "interface", or similar.
- invariants: properties that hold for every value a correct run of this
  program produces, stated so a reviewer can check them against the
  implementation ("count is at least 1", "word is never empty", "sorted
  descending by count"). State only what the code genuinely maintains.
- unrepresentable_states: states the type's own construction rules out,
  each naming the design choice that rules it out. Type-system-level
  exclusions count: an int count rules out fractional counts; a value
  built only by one constructor path rules out states that path never
  produces. At least one unrepresentable state must be claimed somewhere
  across the model — prefer the most honest one, never an invented one.

Author substance only; formatting is mechanical. Do not restate the code.`

// authoredDataModelType is one type as the model returns it.
type authoredDataModelType struct {
	Name                  string   `json:"name"`
	Kind                  string   `json:"kind"`
	Invariants            []string `json:"invariants"`
	UnrepresentableStates []string `json:"unrepresentable_states"`
}

// authoredDataModel is the whole structured turn payload.
type authoredDataModel struct {
	Types []authoredDataModelType `json:"types"`
}

// dataModelAuthoringSchema is the strict schema one data-model turn must
// satisfy. The name enum pins every entry to a type the source really
// declares.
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
// Site-specific: this schema is not derivable from a Go type at all. Its
// name enum is the list of types THIS run scanned, and minItems/maxItems are
// bound to that list's length, so the shape is a function of the worktree
// rather than of a struct. A reflection-based generator has nowhere to put
// either.
//
// Interacts with the H5 forced-invention defect (ticketed separately, NOT
// fixed here): this schema sets no minItems on unrepresentable_states, so it
// permits an empty array, while pipeline.ValidateDataModel rejects a
// declaration whose list is empty. The model is invited to return none and
// then punished for doing so. Generating this schema would not close that
// gap -- our validator still judges -- and would make it harder to see, since
// the absent minItems is currently readable right here.
func dataModelAuthoringSchema(typeNames []string) *providers.StructuredOutputRequirement {
	quoted := make([]string, 0, len(typeNames))
	for _, name := range typeNames {
		quoted = append(quoted, `"`+name+`"`)
	}
	schema := `{"type":"object","properties":{"types":{"type":"array",` +
		`"minItems":` + fmt.Sprint(len(typeNames)) + `,` +
		`"maxItems":` + fmt.Sprint(len(typeNames)) + `,` +
		`"items":{"type":"object","properties":{` +
		`"name":{"type":"string","enum":[` + strings.Join(quoted, ",") + `]},` +
		`"kind":{"type":"string","minLength":2,"maxLength":60},` +
		`"invariants":{"type":"array","maxItems":8,` +
		`"items":{"type":"string","minLength":8,"maxLength":400}},` +
		`"unrepresentable_states":{"type":"array","maxItems":8,` +
		`"items":{"type":"string","minLength":8,"maxLength":400}}},` +
		`"required":["name","kind","invariants","unrepresentable_states"],` +
		`"additionalProperties":false}}},` +
		`"required":["types"],"additionalProperties":false}`
	return &providers.StructuredOutputRequirement{
		Name: "codeflux_data_model", Strict: true,
		Description: "the produced source's data model: kinds, invariants, " +
			"and unrepresentable states for every named type it introduces",
		Schema: json.RawMessage(schema),
	}
}

// scannedProducedTypes collects every named type the produced non-test
// source declares, with each declaration's own source text for the turn's
// context.
func scannedProducedTypes(worktree string) (names []string, excerpts string, err error) {
	fset, files, err := parseProducedGoFiles(worktree)
	if err != nil {
		return nil, "", err
	}
	paths := make([]string, 0, len(files))
	for path := range files {
		paths = append(paths, path)
	}
	sort.Strings(paths)
	var rendered []string
	for _, path := range paths {
		if strings.HasSuffix(path, "_test.go") {
			continue
		}
		for _, declaration := range files[path].Decls {
			generic, isGeneric := declaration.(*ast.GenDecl)
			if !isGeneric || generic.Tok != token.TYPE {
				continue
			}
			for _, spec := range generic.Specs {
				typeSpec, isTypeSpec := spec.(*ast.TypeSpec)
				if !isTypeSpec {
					continue
				}
				names = append(names, typeSpec.Name.Name)
				var buffer bytes.Buffer
				if printErr := format.Node(&buffer, fset, typeSpec); printErr == nil {
					rendered = append(rendered,
						"// "+path+"\ntype "+buffer.String())
				}
			}
		}
	}
	return names, strings.Join(rendered, "\n\n"), nil
}

// decodeAuthoredDataModel turns one structured payload into the pipeline
// declaration, refusing when any scanned type is missing from it.
func decodeAuthoredDataModel(
	message string, scannedNames []string,
) (pipeline.DataModelDeclaration, error) {
	var authored authoredDataModel
	if err := json.Unmarshal([]byte(strings.TrimSpace(message)), &authored); err != nil {
		return pipeline.DataModelDeclaration{}, err
	}
	covered := map[string]bool{}
	var declaration pipeline.DataModelDeclaration
	for _, entry := range authored.Types {
		covered[entry.Name] = true
		declaration.Types = append(declaration.Types, pipeline.DataModelType{
			Name: entry.Name, Kind: entry.Kind,
		})
		for _, statement := range entry.Invariants {
			declaration.Invariants = append(declaration.Invariants,
				pipeline.TypeInvariant{Type: entry.Name, Statement: statement})
		}
		for _, statement := range entry.UnrepresentableStates {
			declaration.UnrepresentableStates = append(declaration.UnrepresentableStates,
				pipeline.UnrepresentableState{Type: entry.Name, Statement: statement})
		}
	}
	for _, name := range scannedNames {
		if !covered[name] {
			return pipeline.DataModelDeclaration{}, fmt.Errorf(
				"the authored model does not cover declared type %q", name)
		}
	}
	return declaration, nil
}

// dataModelStageOutcome decides stage 44 for the run's real tree: a tree
// with no named type is the mechanically empty population; a tree WITH
// types gets its declaration authored by one structured turn (cached for
// the run once it validates) and judged by pipeline.ValidateDataModel.
func (execution *AgentExecution) dataModelStageOutcome(
	ctx context.Context, scope agentScope,
) stageOutcome {
	names, excerpts, err := scannedProducedTypes(scope.worktree)
	if err != nil {
		return broke("the produced source could not be parsed: "+err.Error(), nil)
	}
	if len(names) == 0 {
		return skippedEmptyPopulation(
			"the produced source introduces no named type, so there is no "+
				"data model to declare invariants or unrepresentable states for",
			"named types introduced by the produced source",
			"go/ast type-declaration scan of every produced file")
	}
	if cached := execution.structuredDataModel; cached != nil {
		stillCovered := true
		for _, name := range names {
			if _, declares := cached.DeclaresType(name); !declares {
				stillCovered = false
				break
			}
		}
		if stillCovered {
			return checkDataModel(*cached, true)
		}
		execution.structuredDataModel = nil
	}
	declaration, authored := execution.authorDataModelStructured(ctx, scope, names, excerpts)
	if !authored {
		return checkDataModel(pipeline.DataModelDeclaration{}, false)
	}
	outcome := checkDataModel(declaration, true)
	if outcome.Held {
		execution.structuredDataModel = &declaration
	}
	return outcome
}

// authorDataModelStructured runs the one focused turn, on the same
// planning-model-at-low-effort rung structured contract authoring uses.
func (execution *AgentExecution) authorDataModelStructured(
	ctx context.Context, scope agentScope, names []string, excerpts string,
) (pipeline.DataModelDeclaration, bool) {
	if execution.escalate == nil {
		return pipeline.DataModelDeclaration{}, false
	}
	rung := execution.settings.PlanningRung
	if parsed, parseErr := pipeline.ParseRung(rung); parseErr == nil {
		parsed.Effort = pipeline.EffortLow
		for _, candidate := range execution.settings.ModelLadder {
			if candidate == parsed.String() {
				rung = candidate
			}
		}
	}
	model, modelErr := execution.escalate(rung)
	if modelErr != nil {
		tracef("data-model", "structured authoring has no model: %v", modelErr)
		return pipeline.DataModelDeclaration{}, false
	}
	turn, turnErr := model.ObserveThink(ctx, agentloop.ModelInput{
		TaskGoal: strings.TrimSpace(scope.requirement),
		RepositoryContext: []agentloop.RepositoryContextItem{
			agentContextItem("data-model-authoring/brief", dataModelAuthoringBrief),
			agentContextItem("data-model-authoring/type-declarations.go", excerpts),
		},
		StructuredOutput: dataModelAuthoringSchema(names),
	})
	if turnErr != nil {
		tracef("data-model", "structured authoring turn failed: %v", turnErr)
		return pipeline.DataModelDeclaration{}, false
	}
	declaration, decodeErr := decodeAuthoredDataModel(turn.MessageRedacted, names)
	if decodeErr != nil {
		tracef("data-model", "structured data model did not decode: %v", decodeErr)
		return pipeline.DataModelDeclaration{}, false
	}
	return declaration, true
}
