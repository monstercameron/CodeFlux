package coordinator

// Structured doc-comment authoring (operator directive 2026-08-24: JSON
// schemas everywhere a model output has a shape; the host owns formatting).
// Rung 1 failed its flow ledger over `main`'s absent comment, and rung 4
// spent four attempts writing main's comment INSIDE the function body —
// correct substance, wrong placement, every time. Placement is formatting:
// the model authors what the function is for, what its arguments mean, what
// it returns, and how it works, as schema-validated JSON, and the host
// wraps it to comment lines and inserts it immediately above the
// declaration, where a Go doc comment lives. The prose completeness ask
// remains the fallback for anything this path could not land.

import (
	"context"
	"encoding/json"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"sort"
	"strings"

	agentloop "codeflux.dev/codeflux/internal/agent"
	"codeflux.dev/codeflux/internal/pipeline"
	"codeflux.dev/codeflux/internal/providers"
)

const docCommentAuthoringBrief = `You are writing the missing Go doc
comments for the functions you are shown. For EACH function return one
comment as plain prose (no comment markers, no markdown): it must start
with the function's own name, say what the function is for, what its
arguments mean, what it returns, and how it works — the algorithm, not a
restatement of the signature. Two to five sentences. The host places the
comment; you author only its content.`

// authoredDocComment is one function's comment as the model returns it.
type authoredDocComment struct {
	Function string `json:"function"`
	Comment  string `json:"comment"`
}

// docCommentAuthoringSchema pins each entry to one of the functions the
// completeness gap actually named, and requires every one of them.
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
// Site-specific: same runtime-enum shape as the data-model site. The target
// names come from this run's scan, so the schema is worktree-derived and has
// no Go type to be generated from.
func docCommentAuthoringSchema(names []string) *providers.StructuredOutputRequirement {
	quoted := make([]string, 0, len(names))
	for _, name := range names {
		quoted = append(quoted, `"`+name+`"`)
	}
	schema := `{"type":"object","properties":{"comments":{"type":"array",` +
		`"minItems":` + fmt.Sprint(len(names)) + `,` +
		`"maxItems":` + fmt.Sprint(len(names)) + `,` +
		`"items":{"type":"object","properties":{` +
		`"function":{"type":"string","enum":[` + strings.Join(quoted, ",") + `]},` +
		`"comment":{"type":"string","minLength":60,"maxLength":1500,` +
		`"description":"plain prose starting with the function name; no ` +
		`comment markers"}},` +
		`"required":["function","comment"],"additionalProperties":false}}},` +
		`"required":["comments"],"additionalProperties":false}`
	return &providers.StructuredOutputRequirement{
		Name: "codeflux_doc_comments", Strict: true,
		Description: "Go doc comments for the named functions as structured content",
		Schema:      json.RawMessage(schema),
	}
}

// wrapDocComment renders authored prose as Go comment lines above a
// declaration: the function name is forced as the first word (Go's own doc
// convention, and what the completeness check requires), whitespace is
// normalized, and lines wrap at a conventional width.
func wrapDocComment(name, text string) string {
	words := strings.Fields(text)
	if len(words) == 0 {
		return ""
	}
	if !strings.EqualFold(words[0], name) {
		words = append([]string{name}, words...)
	} else {
		words[0] = name
	}
	var lines []string
	line := "//"
	for _, word := range words {
		if len(line)+1+len(word) > 77 && line != "//" {
			lines = append(lines, line)
			line = "//"
		}
		line += " " + word
	}
	lines = append(lines, line)
	return strings.Join(lines, "\n")
}

// insertPlainDocComments mirrors insertAtomCommentBlocks' mechanics — insert
// above the declaration line, refuse a rewrite that no longer parses — for
// plain doc comments, verifying attachment by the parser's own Doc reading
// rather than by contract validation.
func insertPlainDocComments(
	worktree string,
	targets []producedFunction,
	render func(producedFunction) (string, bool),
) (int, error) {
	byFile := map[string][]producedFunction{}
	for _, function := range targets {
		if function.File != "" {
			byFile[function.File] = append(byFile[function.File], function)
		}
	}
	documented := 0
	for file, inFile := range byFile {
		path := filepath.Join(worktree, file)
		original, err := os.ReadFile(path)
		if err != nil {
			return documented, err
		}
		sort.SliceStable(inFile, func(first, second int) bool {
			return inFile[first].StartLine > inFile[second].StartLine
		})
		lines := strings.Split(string(original), "\n")
		inserted := make([]producedFunction, 0, len(inFile))
		for _, function := range inFile {
			rendered, ok := render(function)
			if !ok {
				continue
			}
			at := declarationLine(lines, function)
			if at < 0 || at > len(lines) {
				continue
			}
			block := strings.Split(strings.TrimRight(rendered, "\n"), "\n")
			lines = append(lines[:at], append(block, lines[at:]...)...)
			inserted = append(inserted, function)
			documented++
		}
		if len(inserted) == 0 {
			continue
		}
		rewritten := strings.Join(lines, "\n")
		parsed, parseErr := parser.ParseFile(
			token.NewFileSet(), path, rewritten, parser.ParseComments)
		if parseErr != nil {
			return documented - len(inserted), fmt.Errorf(
				"documenting %s would not parse: %w", file, parseErr)
		}
		attached := map[string]bool{}
		for _, declaration := range parsed.Decls {
			if function, isFunc := declaration.(*ast.FuncDecl); isFunc &&
				function.Doc != nil && len(function.Doc.List) > 0 {
				attached[function.Name.Name] = true
			}
		}
		for _, function := range inserted {
			if !attached[function.Name] {
				return documented - len(inserted), fmt.Errorf(
					"the doc comment for %s in %s did not attach as a doc "+
						"comment", function.Name, file)
			}
		}
		if err := os.WriteFile(path, []byte(rewritten), 0o644); err != nil {
			return documented, err
		}
	}
	return documented, nil
}

// authorDocCommentsStructured runs one focused turn for the undocumented
// functions and inserts what validates. Once per function per run; a
// function whose structured comment could not land stays with the prose
// completeness ask.
func (execution *AgentExecution) authorDocCommentsStructured(
	ctx context.Context, scope agentScope, names []string,
) int {
	if execution.escalate == nil || len(names) == 0 {
		return 0
	}
	if execution.structuredDocAuthored == nil {
		execution.structuredDocAuthored = map[string]bool{}
	}
	var fresh []string
	for _, name := range names {
		if !execution.structuredDocAuthored[name] {
			fresh = append(fresh, name)
			execution.structuredDocAuthored[name] = true
		}
	}
	if len(fresh) == 0 {
		return 0
	}
	functions, err := readProducedFunctions(scope.worktree)
	if err != nil {
		return 0
	}
	byName := map[string]producedFunction{}
	for _, function := range functions {
		byName[function.Name] = function
	}
	var excerpts []string
	var targets []producedFunction
	for _, name := range fresh {
		function, known := byName[name]
		if !known {
			continue
		}
		source, sourceErr := functionSourceExcerpt(scope.worktree, function)
		if sourceErr != nil {
			continue
		}
		excerpts = append(excerpts, source)
		targets = append(targets, function)
	}
	if len(targets) == 0 {
		return 0
	}
	targetNames := make([]string, 0, len(targets))
	for _, function := range targets {
		targetNames = append(targetNames, function.Name)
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
		tracef("doc-comments", "structured authoring has no model: %v", modelErr)
		return 0
	}
	turn, turnErr := model.ObserveThink(ctx, agentloop.ModelInput{
		TaskGoal: strings.TrimSpace(scope.requirement),
		RepositoryContext: []agentloop.RepositoryContextItem{
			agentContextItem("doc-comment-authoring/brief", docCommentAuthoringBrief),
			agentContextItem("doc-comment-authoring/function-source.go",
				strings.Join(excerpts, "\n\n")),
		},
		StructuredOutput: docCommentAuthoringSchema(targetNames),
	})
	if turnErr != nil {
		tracef("doc-comments", "structured authoring turn failed: %v", turnErr)
		return 0
	}
	var authored struct {
		Comments []authoredDocComment `json:"comments"`
	}
	if decodeErr := json.Unmarshal(
		[]byte(strings.TrimSpace(turn.MessageRedacted)), &authored,
	); decodeErr != nil {
		tracef("doc-comments", "structured comments did not decode: %v", decodeErr)
		return 0
	}
	blocks := map[string]string{}
	for _, comment := range authored.Comments {
		if block := wrapDocComment(comment.Function, comment.Comment); block != "" {
			blocks[comment.Function] = block
		}
	}
	inserted, insertErr := insertPlainDocComments(scope.worktree, targets,
		func(function producedFunction) (string, bool) {
			block, ok := blocks[function.Name]
			return block, ok
		})
	if insertErr != nil {
		tracef("doc-comments", "structured comment insertion: %v", insertErr)
	}
	return inserted
}
