package coordinator

import (
	"bytes"
	"context"
	"fmt"
	"go/ast"
	"go/format"
	"go/parser"
	"go/token"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"

	"codeflux.dev/codeflux/internal/atomdoc"
	"codeflux.dev/codeflux/internal/pipeline"
	"codeflux.dev/codeflux/internal/retrieval/recallkey"
)

// producedFunction is one function a run wrote, and what is known about it.
type producedFunction struct {
	Name string
	File string
	// Receiver facts make the method receiver an explicit semantic input.
	// A write through it is observable even though the syntax does not list it
	// among Type.Params; a read through a pointer receiver depends on aliased
	// state and cannot authorize memoization by receiver identity.
	ReceiverType         string
	ReceiverPointer      bool
	ReceiverReads        bool
	ReceiverWrites       bool
	ReceiverWriteUnknown bool
	// Pure is true only when the body has no observed external effect, no
	// receiver write, and no unresolved receiver mutation path.
	Pure bool
	// Effects names what the body reaches for outside its own arguments,
	// resolved by observedEffects (PIPE-139): the file's own imports, not a
	// bare identifier, decide what package a selector call reaches, and only
	// a curated set of names within that package count as effectful, so a
	// type conversion sharing a package with an effect (time.Duration versus
	// time.Now) is not confused with one. Receiver mutation is named here too
	// so v1 declarations cannot claim "Effects: None" while changing state;
	// v2 facts split it back into dedicated receiver fields.
	Effects []string
	// DiscardedEffects is the subset called as statements, with every return
	// value discarded. Unlike Effects, it preserves the fact the swallowed-
	// error critic needs: a call merely being present does not mean its error
	// was ignored. Calls writing to a statically known infallible in-memory
	// writer are omitted because their declared error cannot occur.
	DiscardedEffects []string
	// Calls are the other produced functions this one uses. A function that
	// calls none is an atom; one that calls others composes them.
	Calls []string
	// Branches counts the decision points in the body, which is what makes a
	// function need more than one test to be covered.
	Branches int
	// LoopDepth is the deepest nesting of loops, which is the structural half
	// of a complexity claim.
	LoopDepth int
	// TimeComplexity and ComplexityBasis include recognized opaque library
	// work that loop nesting alone cannot see (for example sort.Strings).
	// ExpectedTimeExponent is the conservative exponent used by the empirical
	// growth gate; n log n is represented as 1.25 rather than mislabeled n.
	TimeComplexity       string
	ComplexityBasis      string
	ExpectedTimeExponent float64
	// ComplexityQualification (PIPE-135) names a specific way TimeComplexity
	// can be wrong rather than leaving it an unqualified claim: read from
	// loop nesting, the label cannot see growth hidden behind a call it does
	// not resolve, and recursion is the clearest case -- a recursive
	// function with no visible loop reads exactly like a genuinely constant
	// one. Empty means complexityOf found nothing to qualify; non-empty
	// means the label is a structural claim with a stated limit, which is
	// usable, rather than a bare "constant" claim, which is not.
	ComplexityQualification string
	// EncodedUnicodeSyntax says this function or a local function it composes
	// mechanically exposes a Unicode escape path. It keeps grammar-specific
	// cases such as \\uXXXX out of parsers whose language defines no escapes.
	EncodedUnicodeSyntax bool
	// ControlDepth is the deepest nesting of decisions and loops. Unlike the
	// raw branch count, it distinguishes a broad flat dispatcher from control
	// flow whose responsibilities are nested inside one another.
	ControlDepth int
	// DispatchCases is the largest case count in one switch. It distinguishes
	// a cohesive command/interpreter dispatcher from unrelated nested control.
	DispatchCases int
	Exported      bool
	IsTest        bool
	// OwnTestScopeKnown says this declaration came through the production
	// parser, which has enough call-graph context to distinguish a program
	// boundary from an implementation helper. Hand-built fixtures predating
	// that context leave it false and deliberately retain the conservative
	// direct-test obligation.
	OwnTestScopeKnown bool
	// CommandBoundary is true when main calls this function directly. Go's
	// package-main entry points are normally unexported, so exportedness alone
	// does not describe the observable command boundary.
	CommandBoundary bool
	// Signature, Parameters and Results are what the function promises its
	// caller. The contract stage's gate asks for exactly these, and recording
	// only structural facts left it satisfied by evidence that answered a
	// different question.
	Signature  string
	Parameters []string
	Results    []string
	// ReturnsError is whether failure is carried as a value the caller must
	// handle, which is the difference between a function that can fail
	// visibly and one that can only fail silently.
	ReturnsError bool
	// SemanticIdentity is the normalized hash of validated structured atom
	// documentation attached to this declaration. It is empty for ordinary or
	// invalid documentation, which keeps the declaration available to shape
	// discovery but prevents it from being treated as exact reusable authority.
	SemanticIdentity string
	// DocumentationIdentity is the normalized identity of all nineteen
	// structured fields. Unlike SemanticIdentity it includes discovery and
	// verification prose and is used only to bind a stored registry revision
	// back to the exact source documentation it admitted.
	DocumentationIdentity string
	// PlanningBehaviorUnitIDs are exact reviewed behavior identities explicitly
	// bound to this declaration by //codeflux:behavior-unit <id> markers.
	// They are structural provenance, not a claim that prose similarity proves
	// semantic equivalence.
	PlanningBehaviorUnitIDs []string
	// StartLine and EndLine bound the declaration in its file, in the
	// worktree's current content — StartLine from the doc comment when one is
	// attached, so an edit to only the comment still falls inside the span.
	// This is what change attribution (PIPE-111a) maps a changed line range
	// onto: a declaration is attributed to a run when some changed line falls
	// anywhere in [StartLine, EndLine].
	StartLine int
	EndLine   int
	// ExecutableLines measures the declaration from `func` through its body,
	// excluding an attached atom-documentation block. Attribution needs the
	// wider span above; cohesion must not mistake richer documentation for a
	// larger or more tangled implementation.
	ExecutableLines int
}

// readProducedFunctions parses everything the run wrote.
//
// The source is parsed rather than pattern-matched because every question
// worth asking about it — what calls what, what reaches outside itself, how
// deeply it loops — is a question about structure, and a regular expression
// answers those wrongly in ways that are hard to notice.
//
// It enumerates files through producedGoFiles, which reads `git status` —
// uncommitted edits only. That is the correct, unchanged behaviour for every
// caller outside this pipeline's attribution machinery. A caller that already
// knows the attributed file list (PIPE-111) must call parseProducedFunctions
// directly with that list instead, or it inherits producedGoFiles' blindness
// to a run that has committed to its own worktree.
func readProducedFunctions(worktree string) ([]producedFunction, error) {
	files, err := producedGoFiles(worktree)
	if err != nil {
		return nil, err
	}
	return parseProducedFunctions(worktree, files)
}

// parseProducedFunctions parses declarations from exactly the given files,
// which readProducedFunctions factors out so an attribution-aware caller can
// supply its own, more accurate file list (PIPE-111/PIPE-111a) instead of
// producedGoFiles' git-status view.
func parseProducedFunctions(
	worktree string, files []string,
) ([]producedFunction, error) {
	fileSet := token.NewFileSet()
	var functions []producedFunction
	declared := map[string]bool{}
	// fileImports resolves, per file, the package each import name actually
	// binds to (PIPE-139), so a purity determination is checked against what
	// the file imported rather than trusted from a bare identifier that a
	// renamed import or a shadowing local name would make wrong in either
	// direction.
	fileImports := map[string]map[string]string{}
	// packageStructFields resolves "package.TypeName" to that struct's declared
	// field types (PIPE-151p); filePackage says which package a file is in, so
	// a method's receiver type can be looked up in its own package rather than
	// colliding with a same-named type in another one.
	packageStructFields := map[string]declaredStructFields{}
	filePackage := map[string]string{}

	type pending struct {
		function producedFunction
		body     *ast.FuncDecl
	}
	var parsed []pending

	for _, file := range files {
		// parser.ParseComments is required here, not only in documentedNames'
		// own separate parse: a declaration's span has to start at its doc
		// comment, when one is attached, or an edit that only changes the
		// comment would fall outside the declaration attribution is computed
		// against (PIPE-111a).
		tree, parseErr := parser.ParseFile(
			fileSet, filepath.Join(worktree, file), nil,
			parser.SkipObjectResolution|parser.ParseComments)
		if parseErr != nil {
			return nil, fmt.Errorf("%s: %w", file, parseErr)
		}
		fileImports[file] = importMap(tree)
		// PIPE-151p: the struct declarations the run wrote are the evidence
		// that says what a receiver field holds, and they sit in the same
		// source being parsed. Collected per file and merged package-wide, so
		// a method in one file can resolve a type declared in another.
		filePackage[file] = tree.Name.Name
		for qualified, fields := range collectDeclaredStructFields(tree, fileImports[file]) {
			if existing, already := packageStructFields[qualified]; already {
				for name, resolved := range fields {
					existing[name] = resolved
				}
				continue
			}
			packageStructFields[qualified] = fields
		}
		documentationIdentities := documentedDeclarationIdentities(fileSet, tree)
		// Purity is decided per function, from what its own body calls. It
		// used to be decided per file, from what the file imported: in a
		// single-file program that marked every function impure because one of
		// them printed, and reported "0 pure atoms" for code that was almost
		// entirely pure.
		for _, declaration := range tree.Decls {
			function, isFunction := declaration.(*ast.FuncDecl)
			if !isFunction || function.Name == nil {
				continue
			}
			name := function.Name.Name
			declared[name] = true
			parsed = append(parsed, pending{
				function: producedFunction{
					Name: name, File: file,
					Exported:          ast.IsExported(name),
					OwnTestScopeKnown: true,
					IsTest: strings.HasSuffix(file, "_test.go") &&
						(strings.HasPrefix(name, "Test") ||
							strings.HasPrefix(name, "Fuzz") ||
							strings.HasPrefix(name, "Benchmark")),
					Pure:                    true,
					SemanticIdentity:        documentationIdentities[name].semantic,
					DocumentationIdentity:   documentationIdentities[name].normalized,
					PlanningBehaviorUnitIDs: planningBehaviorUnitMarkers(function.Doc),
				},
				body: function,
			})
		}
	}

	for _, item := range parsed {
		function := item.function
		function.ReceiverType, function.ReceiverPointer, _ = receiverDescription(item.body)
		receiverFields := packageStructFields[filePackage[function.File]+"."+
			function.ReceiverType]
		function.ReceiverReads, function.ReceiverWrites,
			function.ReceiverWriteUnknown = observedReceiverAccess(item.body, receiverFields)
		function.Calls, function.Branches, function.LoopDepth =
			describeBody(item.body, declared, fileImports[item.function.File])
		function.EncodedUnicodeSyntax = directlyHandlesEncodedUnicode(item.body,
			fileImports[item.function.File])
		function.ControlDepth = controlDepthOf(item.body)
		function.DispatchCases = largestDispatchCaseCount(item.body)
		function.TimeComplexity, function.ComplexityBasis,
			function.ExpectedTimeExponent, function.ComplexityQualification = complexityOf(
			item.body, fileImports[item.function.File], function.LoopDepth)
		function.Parameters = fieldNames(item.body.Type.Params)
		function.Results = fieldNames(item.body.Type.Results)
		function.ReturnsError = false
		for _, result := range function.Results {
			if result == "error" {
				function.ReturnsError = true
			}
		}
		function.Signature = fmt.Sprintf("func %s(%s) (%s)", function.Name,
			strings.Join(function.Parameters, ", "),
			strings.Join(function.Results, ", "))
		// A function is impure when its own body reaches outside itself. That
		// is a question about the body, not about what its neighbours in the
		// same file happen to need.
		//
		// observedEffects (PIPE-139) is used here rather than the older,
		// coarser callsAnythingImpure: it resolves a call's package from the
		// file's own imports instead of a bare identifier, and matches a
		// curated set of effectful names within a package instead of treating
		// every call into it as one, so it does not confuse a type
		// conversion (time.Duration(n)) with an effect (time.Now()).
		// callsAnythingImpure itself is left as it was for its other, unowned
		// callers (agent_stage_recall.go, code_collection_application.go);
		// this is a new, additional function, not a signature change to it.
		function.Effects = observedEffects(item.body, fileImports[item.function.File])
		// PIPE-151p: what a method reaches through its own receiver's declared
		// capability fields, named as that capability rather than folded into
		// an undifferentiated receiver-write claim.
		function.Effects = append(function.Effects,
			receiverFieldCapabilityEffects(item.body, receiverFields)...)
		sort.Strings(function.Effects)
		if function.ReceiverWrites || function.ReceiverWriteUnknown {
			kind := "write"
			if !function.ReceiverWrites {
				kind = "write-possible"
			}
			function.Effects = append(function.Effects,
				"receiver."+function.ReceiverType+"."+kind)
			sort.Strings(function.Effects)
		}
		function.DiscardedEffects = observedDiscardedEffects(
			item.body, fileImports[item.function.File])
		function.Pure = len(function.Effects) == 0 &&
			!function.ReceiverWrites && !function.ReceiverWriteUnknown
		declarationStart := item.body.Pos()
		if item.body.Doc != nil {
			declarationStart = item.body.Doc.Pos()
		}
		function.StartLine = fileSet.Position(declarationStart).Line
		function.EndLine = fileSet.Position(item.body.End()).Line
		function.ExecutableLines = function.EndLine -
			fileSet.Position(item.body.Pos()).Line + 1
		functions = append(functions, function)
	}
	// The existing local call graph records names rather than package-qualified
	// symbols. Mark every matching declaration when names are ambiguous: that
	// fails toward asking for a direct test instead of silently dropping one.
	commandCalls := map[string]bool{}
	for _, function := range functions {
		if function.Name != "main" {
			continue
		}
		for _, called := range function.Calls {
			commandCalls[called] = true
		}
	}
	for index := range functions {
		functions[index].CommandBoundary = commandCalls[functions[index].Name]
	}
	// Propagate grammar capability through local composition. Public Parse may
	// delegate the actual escape path to parseString; its callers still accept
	// that syntax and therefore owe the same encoded-input case.
	for changed := true; changed; {
		changed = false
		encoded := map[string]bool{}
		for _, function := range functions {
			encoded[function.Name] = encoded[function.Name] || function.EncodedUnicodeSyntax
		}
		for index := range functions {
			if functions[index].EncodedUnicodeSyntax {
				continue
			}
			for _, called := range functions[index].Calls {
				if encoded[called] {
					functions[index].EncodedUnicodeSyntax = true
					changed = true
					break
				}
			}
		}
	}
	// Complexity belongs to the observable composition boundary too. A thin
	// exported parser can delegate all traversal to a private leaf; judging only
	// its own loop syntax calls the boundary O(1) and benchmarks the helper as a
	// separate product. Propagate the strongest local callee expectation to a
	// fixed point. Ambiguous same-name declarations conservatively contribute
	// their maximum exponent.
	for changed := true; changed; {
		changed = false
		type complexityFact struct {
			label, basis, qualification string
			exponent                    float64
		}
		facts := map[string]complexityFact{}
		for _, function := range functions {
			fact := facts[function.Name]
			if function.ExpectedTimeExponent > fact.exponent {
				facts[function.Name] = complexityFact{
					label: function.TimeComplexity, basis: function.ComplexityBasis,
					// PIPE-135: a qualification the callee earned (recursion, an
					// unrecognized opaque sort-like call) survives composition.
					// Without this, a thin caller of a recursive leaf would show
					// the leaf's stronger label but silently drop the caveat
					// that made the leaf's own label unreliable in the first
					// place.
					qualification: function.ComplexityQualification,
					exponent:      function.ExpectedTimeExponent,
				}
			}
		}
		for index := range functions {
			for _, called := range functions[index].Calls {
				fact := facts[called]
				if fact.exponent <= functions[index].ExpectedTimeExponent {
					continue
				}
				functions[index].TimeComplexity = fact.label
				functions[index].ComplexityBasis = "composes " + called +
					": " + fact.basis
				functions[index].ExpectedTimeExponent = fact.exponent
				functions[index].ComplexityQualification = fact.qualification
				changed = true
			}
		}
	}
	sort.Slice(functions, func(first, second int) bool {
		return functions[first].Name < functions[second].Name
	})
	return functions, nil
}

func planningBehaviorUnitMarkers(doc *ast.CommentGroup) []string {
	if doc == nil {
		return nil
	}
	// Read the raw comment list, never doc.Text(): CommentGroup.Text strips
	// directive-style lines ("//word:..."), and "//codeflux:behavior-unit"
	// is exactly that shape — the same shape the repair instruction tells
	// the model to write. Parsed through Text, every correctly placed marker
	// read as missing, the contracts gate failed a candidate that had bound
	// all three identities, and fourteen hard gates blocked behind it
	// (rung 144, run 3, attempt 19).
	// Both the directive spelling ("//codeflux:...") and the spaced comment
	// spelling ("// codeflux:...") bind: the first is what the instruction
	// shows and Text() would eat, the second is what a doc-comment formatter
	// or a model writing ordinary comments produces.
	const marker = "codeflux:behavior-unit "
	var ids []string
	for _, comment := range doc.List {
		for _, line := range strings.Split(comment.Text, "\n") {
			line = strings.TrimSpace(line)
			line = strings.TrimPrefix(line, "//")
			line = strings.TrimSuffix(strings.TrimPrefix(line, "/*"), "*/")
			line = strings.TrimSpace(line)
			if !strings.HasPrefix(line, marker) {
				continue
			}
			id := strings.TrimSpace(strings.TrimPrefix(line, marker))
			if id != "" {
				ids = append(ids, id)
			}
		}
	}
	sort.Strings(ids)
	return ids
}

func directlyHandlesEncodedUnicode(function *ast.FuncDecl, imports map[string]string) bool {
	found := false
	ast.Inspect(function.Body, func(node ast.Node) bool {
		if found {
			return false
		}
		switch typed := node.(type) {
		case *ast.BasicLit:
			lower := strings.ToLower(typed.Value)
			found = strings.Contains(lower, `\u`) ||
				(strings.Contains(lower, "unicode") && strings.Contains(lower, "escape"))
		case *ast.CallExpr:
			selector, ok := typed.Fun.(*ast.SelectorExpr)
			if !ok {
				break
			}
			base, ok := selector.X.(*ast.Ident)
			if !ok {
				break
			}
			path := imports[base.Name]
			found = path == "encoding/json" ||
				(path == "strconv" && selector.Sel.Name == "Unquote")
		}
		return !found
	})
	return found
}

func receiverDescription(function *ast.FuncDecl) (string, bool, string) {
	if function == nil || function.Recv == nil || len(function.Recv.List) == 0 {
		return "", false, ""
	}
	field := function.Recv.List[0]
	pointer := false
	typeExpression := field.Type
	if star, ok := typeExpression.(*ast.StarExpr); ok {
		pointer = true
		typeExpression = star.X
	}
	var rendered bytes.Buffer
	if err := format.Node(&rendered, token.NewFileSet(), typeExpression); err != nil {
		return "unknown", pointer, receiverFieldName(field)
	}
	return rendered.String(), pointer, receiverFieldName(field)
}

func receiverFieldName(field *ast.Field) string {
	if field == nil || len(field.Names) == 0 {
		return ""
	}
	return field.Names[0].Name
}

// observedReceiverAccess conservatively classifies reads and writes through a
// method receiver. Calls on receiver-owned values are writes because syntax
// alone cannot prove the method read-only; passing a receiver into an unknown
// call records possible mutation rather than granting purity.
// fields resolves the receiver's own declared struct fields to standard-library
// capability types (PIPE-151p). A call through a field whose type resolves that
// way is an external effect attributed to that capability, not a mutation of
// the receiver; a field this analysis cannot resolve keeps the conservative
// reading and is still counted as a receiver write. Pass nil to get exactly the
// pre-PIPE-151p behaviour.
func observedReceiverAccess(
	function *ast.FuncDecl, fields declaredStructFields,
) (reads, writes, writeUnknown bool) {
	_, _, receiver := receiverDescription(function)
	if receiver == "" || function.Body == nil {
		return false, false, false
	}
	ast.Inspect(function.Body, func(node ast.Node) bool {
		switch typed := node.(type) {
		case *ast.Ident:
			reads = reads || typed.Name == receiver
		case *ast.AssignStmt:
			for _, target := range typed.Lhs {
				writes = writes || receiverRootedExpression(target, receiver)
			}
			for _, value := range typed.Rhs {
				if receiverIdentityExpression(value, receiver) {
					writeUnknown = true
				}
			}
		case *ast.IncDecStmt:
			writes = writes || receiverRootedExpression(typed.X, receiver)
		case *ast.RangeStmt:
			writes = writes || receiverRootedExpression(typed.Key, receiver) ||
				receiverRootedExpression(typed.Value, receiver)
		case *ast.CallExpr:
			if identifier, ok := typed.Fun.(*ast.Ident); ok {
				switch identifier.Name {
				case "delete", "clear":
					if len(typed.Args) > 0 && receiverRootedExpression(typed.Args[0], receiver) {
						writes = true
					}
				case "len", "cap":
					return true
				}
			}
			if selector, ok := typed.Fun.(*ast.SelectorExpr); ok &&
				receiverRootedExpression(selector.X, receiver) {
				// PIPE-151p: `s.db.QueryRow(...)` is a database read reached
				// through a field the produced source itself declares as
				// *sql.DB. Reading it as a definite mutation of s is the
				// conflation of receiver mutability with observed effect that
				// labelled every read-only store method receiver.Store.write.
				// receiverFieldCapabilityEffects names it as the database call
				// it is; only an unresolvable field keeps the old reading.
				if capabilityFieldCall(typed, receiver, fields) == "" {
					writes = true
				}
			}
			for _, argument := range typed.Args {
				if receiverRootedExpression(argument, receiver) {
					writeUnknown = true
				}
			}
		}
		return true
	})
	if writes {
		writeUnknown = false
	}
	return reads, writes, writeUnknown
}

func receiverIdentityExpression(expression ast.Expr, receiver string) bool {
	switch typed := expression.(type) {
	case *ast.Ident:
		return typed.Name == receiver
	case *ast.ParenExpr:
		return receiverIdentityExpression(typed.X, receiver)
	default:
		return false
	}
}

func receiverRootedExpression(expression ast.Expr, receiver string) bool {
	switch typed := expression.(type) {
	case nil:
		return false
	case *ast.Ident:
		return typed.Name == receiver
	case *ast.ParenExpr:
		return receiverRootedExpression(typed.X, receiver)
	case *ast.SelectorExpr:
		return receiverRootedExpression(typed.X, receiver)
	case *ast.IndexExpr:
		return receiverRootedExpression(typed.X, receiver)
	case *ast.IndexListExpr:
		return receiverRootedExpression(typed.X, receiver)
	case *ast.StarExpr:
		return receiverRootedExpression(typed.X, receiver)
	case *ast.UnaryExpr:
		return receiverRootedExpression(typed.X, receiver)
	default:
		return false
	}
}

// semanticDocumentationIdentities extracts the canonical semantic identity
// that registration and recall share. Invalid or ordinary comments contribute
// no identity; their declarations remain parseable but cannot authorize exact
// reuse.
type documentedDeclarationIdentity struct {
	semantic   string
	normalized string
}

func documentedDeclarationIdentities(
	fileSet *token.FileSet, tree *ast.File,
) map[string]documentedDeclarationIdentity {
	identities := map[string]documentedDeclarationIdentity{}
	candidates, err := atomdoc.LocateAtomDeclarationCandidates(fileSet, tree)
	if err != nil {
		return identities
	}
	for _, candidate := range candidates {
		parsed, parseErr := atomdoc.ParseAtomDocumentationComment(candidate)
		if parseErr != nil {
			continue
		}
		if atomdoc.ValidateAtomDocumentationOpeningSentence(
			parsed.Identifier, parsed.OpeningSentence) != nil {
			continue
		}
		document, validationErr := atomdoc.ValidateAtomDocumentationSchema(parsed.Fields)
		if validationErr != nil {
			continue
		}
		identities[candidate.Identifier] = documentedDeclarationIdentity{
			semantic: recallkey.ComputeSemanticIdentity(parsed.SchemaVersion, document),
			normalized: atomdoc.ComputeNormalizedDocumentationInputHash(
				parsed.SchemaVersion, document).String(),
		}
	}
	return identities
}

// controlDepthOf measures nesting independently of branch count. Case and
// communication clauses are the decision in a switch/select; their parent is
// deliberately not counted again, so a flat dispatcher has depth one.
func controlDepthOf(function *ast.FuncDecl) int {
	if function == nil || function.Body == nil {
		return 0
	}
	depth, deepest := 0, 0
	var controlStack []bool
	ast.Inspect(function.Body, func(node ast.Node) bool {
		if node == nil {
			last := len(controlStack) - 1
			if last >= 0 {
				if controlStack[last] {
					depth--
				}
				controlStack = controlStack[:last]
			}
			return true
		}
		_, isIf := node.(*ast.IfStmt)
		_, isCase := node.(*ast.CaseClause)
		_, isComm := node.(*ast.CommClause)
		_, isFor := node.(*ast.ForStmt)
		_, isRange := node.(*ast.RangeStmt)
		control := isIf || isCase || isComm || isFor || isRange
		controlStack = append(controlStack, control)
		if control {
			depth++
			if depth > deepest {
				deepest = depth
			}
		}
		return true
	})
	return deepest
}

func largestDispatchCaseCount(function *ast.FuncDecl) int {
	if function == nil || function.Body == nil {
		return 0
	}
	largest := 0
	ast.Inspect(function.Body, func(node ast.Node) bool {
		var clauses int
		switch statement := node.(type) {
		case *ast.SwitchStmt:
			clauses = len(statement.Body.List)
		case *ast.TypeSwitchStmt:
			clauses = len(statement.Body.List)
		}
		if clauses > largest {
			largest = clauses
		}
		return true
	})
	return largest
}

// callsAnythingImpure reports whether a body reaches for the outside world.
func callsAnythingImpure(function *ast.FuncDecl) bool {
	impure := false
	ast.Inspect(function, func(node ast.Node) bool {
		call, isCall := node.(*ast.CallExpr)
		if !isCall {
			return true
		}
		selector, isSelector := call.Fun.(*ast.SelectorExpr)
		if !isSelector {
			return true
		}
		package_, isIdentifier := selector.X.(*ast.Ident)
		if !isIdentifier {
			return true
		}
		switch package_.Name {
		case "fmt", "os", "log", "time", "rand", "http", "exec", "bufio":
			// Formatting a string is not an effect; writing one out is. The
			// distinction is which fmt function, because Sprintf builds a
			// value and Println changes the world.
			if package_.Name == "fmt" &&
				strings.HasPrefix(selector.Sel.Name, "Sprint") {
				return true
			}
			impure = true
		}
		return true
	})
	return impure
}

// importMap resolves each name a file's own import declarations bind to the
// import path it names (PIPE-139).
//
// A purity check that trusts a call's bare identifier text is wrong in two
// directions at once: a renamed import ("import ios \"os\"") reaches the
// operating system under a name no fixed list of package identifiers
// contains, and a local variable or parameter that happens to share a
// package's conventional name is not that package at all. Resolving through
// the file's own imports fixes both, because only a name this file actually
// imported appears in the returned map.
func importMap(file *ast.File) map[string]string {
	imports := map[string]string{}
	for _, spec := range file.Imports {
		path, err := strconv.Unquote(spec.Path.Value)
		if err != nil {
			continue
		}
		name := path
		if slash := strings.LastIndex(path, "/"); slash >= 0 {
			name = path[slash+1:]
		}
		if spec.Name != nil {
			name = spec.Name.Name
		}
		if name == "_" || name == "." {
			// A blank import is never called by name, and a dot import puts
			// its names directly in scope with no selector at all — neither
			// shape is a `pkg.Name` call this resolves.
			continue
		}
		imports[name] = path
	}
	return imports
}

// effectPackages are the import paths this check knows reach outside the
// program: a file, the clock, randomness, another process, the network, or a
// log. Membership is keyed by import path, resolved through importMap
// (PIPE-139), not by the identifier a call happens to be written with.
var effectPackages = map[string]bool{
	"fmt": true, "os": true, "log": true, "time": true,
	"math/rand": true, "net/http": true, "os/exec": true, "bufio": true,
}

// pureConversionTypes names, per import path, the identifiers that package
// exports as types rather than functions, so a call-shaped type conversion
// into that package — time.Duration(n) is the case this ticket names
// (PIPE-139) — is not read as a call to the package's clock, its file, or
// whatever else shares its import path. This is a curated list rather than a
// type-checker's answer: distinguishing a conversion from a call in general
// needs full type information this check does not load, and a short,
// reviewable list of known type names is the bounded alternative that fixes
// the named case without pretending to a precision this check does not have.
var pureConversionTypes = map[string]map[string]bool{
	"time": {"Duration": true, "Month": true, "Weekday": true},
}

// observedEffects names what a function's body actually reaches for outside
// its own arguments (PIPE-139), replacing a blanket "this package is an
// effect" reading with two narrower ones: which package a selector call
// really names, resolved through the file's own imports rather than trusted
// from a bare identifier (importMap); and which names within that package are
// effectful, resolved through a curated list rather than treated as every
// exported name in it (effectPackages, pureConversionTypes).
//
// Calls through arbitrary local values remain outside this syntax-only
// analysis, because treating every method call as an effect would classify
// strings.Builder and similar local state as impure. Declared io.Reader and
// io.Writer parameters are the bounded exception: their type explicitly
// declares an external capability, and capabilityParameterEffects records
// consumption/emission when the value is actually used.
func observedEffects(function *ast.FuncDecl, imports map[string]string) []string {
	var effects []string
	seen := map[string]bool{}
	for _, effect := range primitiveProcessCapabilities(function, imports) {
		seen[effect] = true
		effects = append(effects, effect)
	}
	for parameter, effect := range capabilityParameterEffects(function, imports) {
		if capabilityIsUsed(function, parameter) && !seen[effect] {
			seen[effect] = true
			effects = append(effects, effect)
		}
	}
	ast.Inspect(function, func(node ast.Node) bool {
		call, isCall := node.(*ast.CallExpr)
		if !isCall {
			return true
		}
		selector, isSelector := call.Fun.(*ast.SelectorExpr)
		if !isSelector {
			return true
		}
		base, isIdentifier := selector.X.(*ast.Ident)
		if !isIdentifier {
			return true
		}
		path, isImported := imports[base.Name]
		if !isImported || !effectPackages[path] {
			return true
		}
		if pureConversionTypes[path][selector.Sel.Name] {
			// A type conversion, not a call: time.Duration(n) shares an
			// import path with time.Now() and nothing else.
			return true
		}
		if path == "fmt" && (strings.HasPrefix(selector.Sel.Name, "Sprint") ||
			selector.Sel.Name == "Errorf") {
			// Formatting a string or error allocates a value but has no
			// observable effect; writing one out does. The distinction is
			// which fmt function, because Sprintf/Errorf build values while
			// Println changes the world.
			return true
		}
		name := path + "." + selector.Sel.Name
		if !seen[name] {
			seen[name] = true
			effects = append(effects, name)
		}
		return true
	})
	sort.Strings(effects)
	return effects
}

// primitiveProcessCapabilities records the process-global capabilities named
// directly by source. Package-call effects such as fmt.Fscan and fmt.Fprintln
// do not say which stream they consume, while os.Exit says how termination is
// invoked but not the primitive capability it exercises. Resolve the os import
// through the file import map so aliases work and local values named os cannot
// manufacture capabilities.
func primitiveProcessCapabilities(
	function *ast.FuncDecl,
	imports map[string]string,
) []string {
	if function == nil || function.Body == nil {
		return nil
	}
	seen := map[string]bool{}
	ast.Inspect(function.Body, func(node ast.Node) bool {
		call, ok := node.(*ast.CallExpr)
		if !ok {
			return true
		}
		if selector, ok := call.Fun.(*ast.SelectorExpr); ok {
			if base, ok := selector.X.(*ast.Ident); ok &&
				imports[base.Name] == "os" && selector.Sel.Name == "Exit" {
				seen["process.exit"] = true
			}
		}
		if capability := directProcessStreamCapability(call.Fun, imports); capability != "" {
			seen[capability] = true
		}
		if capability := implicitFmtProcessCapability(call.Fun, imports); capability != "" {
			seen[capability] = true
		}
		mode := streamCallMode(call.Fun, imports)
		if mode == "" {
			return true
		}
		for _, argument := range call.Args {
			selector, ok := argument.(*ast.SelectorExpr)
			if !ok {
				continue
			}
			base, ok := selector.X.(*ast.Ident)
			if !ok || imports[base.Name] != "os" {
				continue
			}
			switch {
			case selector.Sel.Name == "Stdin" && mode == "read":
				seen["stdin.read"] = true
			case selector.Sel.Name == "Stdout" && mode == "write":
				seen["stdout.write"] = true
			case selector.Sel.Name == "Stderr" && mode == "write":
				seen["stderr.write"] = true
			}
		}
		return true
	})
	effects := make([]string, 0, len(seen))
	for effect := range seen {
		effects = append(effects, effect)
	}
	sort.Strings(effects)
	return effects
}

func directProcessStreamCapability(expression ast.Expr, imports map[string]string) string {
	method, ok := expression.(*ast.SelectorExpr)
	if !ok {
		return ""
	}
	stream, ok := method.X.(*ast.SelectorExpr)
	if !ok {
		return ""
	}
	base, ok := stream.X.(*ast.Ident)
	if !ok || imports[base.Name] != "os" {
		return ""
	}
	switch {
	case stream.Sel.Name == "Stdin" && (method.Sel.Name == "Read" || method.Sel.Name == "ReadAt" || method.Sel.Name == "ReadFrom"):
		return "stdin.read"
	case stream.Sel.Name == "Stdout" && (method.Sel.Name == "Write" || method.Sel.Name == "WriteAt" || method.Sel.Name == "WriteString"):
		return "stdout.write"
	case stream.Sel.Name == "Stderr" && (method.Sel.Name == "Write" || method.Sel.Name == "WriteAt" || method.Sel.Name == "WriteString"):
		return "stderr.write"
	default:
		return ""
	}
}

func implicitFmtProcessCapability(expression ast.Expr, imports map[string]string) string {
	selector, ok := expression.(*ast.SelectorExpr)
	if !ok {
		return ""
	}
	base, ok := selector.X.(*ast.Ident)
	if !ok || imports[base.Name] != "fmt" {
		return ""
	}
	switch selector.Sel.Name {
	case "Scan", "Scanf", "Scanln":
		return "stdin.read"
	case "Print", "Printf", "Println":
		return "stdout.write"
	default:
		return ""
	}
}

func streamCallMode(expression ast.Expr, imports map[string]string) string {
	selector, ok := expression.(*ast.SelectorExpr)
	if !ok {
		return ""
	}
	if stream, ok := selector.X.(*ast.SelectorExpr); ok {
		base, ok := stream.X.(*ast.Ident)
		if ok && imports[base.Name] == "os" {
			switch selector.Sel.Name {
			case "Read", "ReadAt", "ReadFrom":
				return "read"
			case "Write", "WriteAt", "WriteString":
				return "write"
			}
		}
	}
	base, ok := selector.X.(*ast.Ident)
	if !ok {
		return ""
	}
	qualified := imports[base.Name] + "." + selector.Sel.Name
	switch qualified {
	case "fmt.Fscan", "fmt.Fscanf", "fmt.Fscanln", "bufio.NewScanner", "io.ReadAll", "io.ReadFull":
		return "read"
	case "fmt.Fprint", "fmt.Fprintf", "fmt.Fprintln", "io.WriteString":
		return "write"
	default:
		return ""
	}
}

// capabilityParameterEffects identifies observable IO capabilities carried
// through arguments. Calls through an io.Reader/io.Writer are not pure merely
// because the state being consumed or changed arrived as an interface value.
// This is deliberately based on the declared capability and its actual use,
// avoiding the false-positive-prone rule that every method call is an effect.
func capabilityParameterEffects(
	function *ast.FuncDecl,
	imports map[string]string,
) map[string]string {
	result := map[string]string{}
	if function == nil || function.Type == nil || function.Type.Params == nil {
		return result
	}
	for _, field := range function.Type.Params.List {
		// PIPE-151n: a pointer parameter carries the same capability its
		// pointee does, which is how *http.Request escaped -- it is a
		// StarExpr, not the bare SelectorExpr this loop used to require.
		declared := field.Type
		if pointer, isPointer := declared.(*ast.StarExpr); isPointer {
			declared = pointer.X
		}
		selector, ok := declared.(*ast.SelectorExpr)
		if !ok {
			continue
		}
		base, ok := selector.X.(*ast.Ident)
		if !ok {
			continue
		}
		// PIPE-151n: the io-only switch this replaces is preserved verbatim as
		// capabilityParameterEffectByType's "io" entry; net/http is what the
		// rung-151 audit added. See pipe151_effect_analyzer.go.
		effect := capabilityParameterEffect(imports[base.Name], selector.Sel.Name)
		if effect == "" {
			continue
		}
		for _, name := range field.Names {
			result[name.Name] = effect
		}
	}
	return result
}

func capabilityIsUsed(function *ast.FuncDecl, parameter string) bool {
	used := false
	ast.Inspect(function.Body, func(node ast.Node) bool {
		call, ok := node.(*ast.CallExpr)
		if !ok {
			return true
		}
		if selector, ok := call.Fun.(*ast.SelectorExpr); ok {
			if base, ok := selector.X.(*ast.Ident); ok && base.Name == parameter {
				used = true
				return false
			}
		}
		for _, argument := range call.Args {
			// PIPE-151n: a capability reached through a field of the parameter
			// is still the parameter's capability. decodeJSON passes r.Body,
			// not r, so requiring a bare identifier here reported the one
			// function in the rung-151 program that reads external input as
			// pure. receiverRootedExpression is reused because "rooted at this
			// name" is the same question it already answers for receivers.
			if receiverRootedExpression(argument, parameter) {
				used = true
				return false
			}
		}
		return true
	})
	return used
}

// observedDiscardedEffects names imported effect calls whose results are
// syntactically thrown away. It deliberately answers a narrower question than
// observedEffects: an assignment, return, or condition has retained the
// result, so a syntax-only critic has no evidence that a failure disappeared.
func observedDiscardedEffects(
	function *ast.FuncDecl,
	imports map[string]string,
) []string {
	infallibleWriters := staticallyInfallibleWriters(function, imports)
	seen := map[string]bool{}
	effects := make([]string, 0)
	record := func(call *ast.CallExpr) {
		name, ok := importedCallName(call, imports)
		if !ok || !effectPackages[strings.SplitN(name, ".", 2)[0]] {
			return
		}
		if isFmtWriterCall(name) && len(call.Args) > 0 &&
			staticallyInfallibleWriter(call.Args[0], imports, infallibleWriters) {
			return
		}
		if !seen[name] {
			seen[name] = true
			effects = append(effects, name)
		}
	}
	ast.Inspect(function.Body, func(node ast.Node) bool {
		switch statement := node.(type) {
		case *ast.ExprStmt:
			if call, ok := statement.X.(*ast.CallExpr); ok {
				record(call)
			}
		case *ast.DeferStmt:
			record(statement.Call)
		case *ast.GoStmt:
			record(statement.Call)
		}
		return true
	})
	sort.Strings(effects)
	return effects
}

func importedCallName(
	call *ast.CallExpr,
	imports map[string]string,
) (string, bool) {
	selector, ok := call.Fun.(*ast.SelectorExpr)
	if !ok {
		return "", false
	}
	base, ok := selector.X.(*ast.Ident)
	if !ok {
		return "", false
	}
	path, ok := imports[base.Name]
	if !ok {
		return "", false
	}
	return path + "." + selector.Sel.Name, true
}

func isFmtWriterCall(name string) bool {
	return name == "fmt.Fprint" || name == "fmt.Fprintf" ||
		name == "fmt.Fprintln"
}

// staticallyInfallibleWriters finds only concrete standard-library memory
// writers whose Write methods promise a nil error. Unknown io.Writer values
// are intentionally absent: their errors remain real obligations.
func staticallyInfallibleWriters(
	function *ast.FuncDecl,
	imports map[string]string,
) map[string]bool {
	writers := map[string]bool{}
	ast.Inspect(function.Body, func(node ast.Node) bool {
		switch statement := node.(type) {
		case *ast.DeclStmt:
			declaration, ok := statement.Decl.(*ast.GenDecl)
			if !ok {
				return true
			}
			for _, specification := range declaration.Specs {
				value, ok := specification.(*ast.ValueSpec)
				if !ok || !staticallyInfallibleWriterType(value.Type, imports) {
					continue
				}
				for _, name := range value.Names {
					writers[name.Name] = true
				}
			}
		case *ast.AssignStmt:
			for index, left := range statement.Lhs {
				name, ok := left.(*ast.Ident)
				if !ok || index >= len(statement.Rhs) {
					continue
				}
				if staticallyInfallibleWriter(
					statement.Rhs[index], imports, writers) {
					writers[name.Name] = true
				}
			}
		}
		return true
	})
	return writers
}

func staticallyInfallibleWriter(
	expression ast.Expr,
	imports map[string]string,
	known map[string]bool,
) bool {
	switch value := expression.(type) {
	case *ast.ParenExpr:
		return staticallyInfallibleWriter(value.X, imports, known)
	case *ast.UnaryExpr:
		return value.Op == token.AND &&
			staticallyInfallibleWriter(value.X, imports, known)
	case *ast.Ident:
		return known[value.Name]
	case *ast.CompositeLit:
		return staticallyInfallibleWriterType(value.Type, imports)
	case *ast.SelectorExpr:
		base, ok := value.X.(*ast.Ident)
		return ok && imports[base.Name] == "io" && value.Sel.Name == "Discard"
	case *ast.CallExpr:
		if identifier, ok := value.Fun.(*ast.Ident); ok &&
			identifier.Name == "new" && len(value.Args) == 1 {
			return staticallyInfallibleWriterType(value.Args[0], imports)
		}
		name, ok := importedCallName(value, imports)
		return ok && (name == "bytes.NewBuffer" ||
			name == "bytes.NewBufferString")
	default:
		return false
	}
}

func staticallyInfallibleWriterType(
	expression ast.Expr,
	imports map[string]string,
) bool {
	if expression == nil {
		return false
	}
	if pointer, ok := expression.(*ast.StarExpr); ok {
		expression = pointer.X
	}
	selector, ok := expression.(*ast.SelectorExpr)
	if !ok {
		return false
	}
	base, ok := selector.X.(*ast.Ident)
	if !ok {
		return false
	}
	path := imports[base.Name]
	return (path == "strings" && selector.Sel.Name == "Builder") ||
		(path == "bytes" && selector.Sel.Name == "Buffer")
}

// describeBody reports what one function calls, how much it branches, and how
// deeply it loops.
func describeBody(
	function *ast.FuncDecl,
	declared map[string]bool,
	imports map[string]string,
) (calls []string, branches int, loopDepth int) {
	seen := map[string]bool{}
	var walk func(node ast.Node, depth int)
	walk = func(node ast.Node, depth int) {
		if node == nil {
			return
		}
		switch typed := node.(type) {
		case *ast.FuncLit:
			// A function literal is a new lexical execution boundary. Calls,
			// branches, and loops in its body happen when the returned/stored
			// closure is invoked, not when the enclosing declaration runs.
			// Attributing them to the outer declaration falsely reports that a
			// void closure installer swallowed errors returned by its closures.
			return
		case *ast.CallExpr:
			// A call reaches another produced function two ways, and only the
			// first was counted (PIPE-009). A program composed entirely
			// through methods therefore showed zero calls and was classified
			// as atomic, and every phase B and C gate rests on that split.
			//
			// declared holds every produced FuncDecl name, methods included.
			// A selector rooted at an imported package is not one of those
			// methods: list.New must not become a recursive call to the local
			// constructor New merely because their final identifiers coincide.
			var callee string
			switch target := typed.Fun.(type) {
			case *ast.Ident:
				callee = target.Name
			case *ast.SelectorExpr:
				base, packageQualified := target.X.(*ast.Ident)
				if !packageQualified || imports[base.Name] == "" {
					callee = target.Sel.Name
				}
			}
			if callee != "" && declared[callee] && !seen[callee] {
				seen[callee] = true
				calls = append(calls, callee)
			}
		case *ast.IfStmt, *ast.CaseClause, *ast.CommClause:
			branches++
		case *ast.ForStmt, *ast.RangeStmt:
			branches++
			if depth+1 > loopDepth {
				loopDepth = depth + 1
			}
			ast.Inspect(typed, func(inner ast.Node) bool {
				if inner == node {
					return true
				}
				walk(inner, depth+1)
				return false
			})
			return
		}
		ast.Inspect(node, func(inner ast.Node) bool {
			if inner == node {
				return true
			}
			walk(inner, depth)
			return false
		})
	}
	if function.Body != nil {
		for _, statement := range function.Body.List {
			walk(statement, 0)
		}
	}
	sort.Strings(calls)
	return calls, branches, loopDepth
}

// atomsAndMolecules splits produced functions by whether they compose others.
//
// An atom does the work itself; a molecule is defined by what it composes. The
// distinction is structural rather than a matter of size, because it is what
// decides which obligations belong where: an atom owes its own contract, a
// molecule owes that the parts it joins add up.
func atomsAndMolecules(
	functions []producedFunction,
) (atoms []producedFunction, molecules []producedFunction) {
	for _, function := range functions {
		if isTestScaffolding(function) {
			continue
		}
		if len(function.Calls) == 0 {
			atoms = append(atoms, function)
			continue
		}
		molecules = append(molecules, function)
	}
	return atoms, molecules
}

// testedNames reports every produced function a test actually calls
// (PIPE-008).
//
// It collected every identifier in every test file, so an atom counted as
// tested when any identifier of that name appeared anywhere in a test: a local
// variable, a field, a type, a struct literal key. A gate that says "this was
// tested" was satisfiable by coincidence.
//
// Only call sites count now: a plain call, and a method or package-qualified
// call by its selector. A function invoked indirectly — passed as a value to
// something that calls it later — is deliberately not counted. That makes the
// check stricter than the truth rather than looser, which is the safe
// direction for a gate whose whole claim is that something was examined.
func testedNames(worktree string) (map[string]bool, error) {
	files, err := producedGoFiles(worktree)
	if err != nil {
		return nil, err
	}
	return testedNamesInFiles(worktree, files)
}

// testedNamesInFiles is testedNames restricted to exactly the given files,
// factored out the same way parseProducedFunctions is (PIPE-111/PIPE-057) so
// a caller that already holds the produced-file list from elsewhere in the
// same pass does not have to pay for producedGoFiles' `git status` a second
// time to get it again.
func testedNamesInFiles(worktree string, files []string) (map[string]bool, error) {
	referenced := map[string]bool{}
	fileSet := token.NewFileSet()
	for _, file := range files {
		if !strings.HasSuffix(file, "_test.go") {
			continue
		}
		tree, parseErr := parser.ParseFile(
			fileSet, filepath.Join(worktree, file), nil, parser.SkipObjectResolution)
		if parseErr != nil {
			continue
		}
		ast.Inspect(tree, func(node ast.Node) bool {
			call, isCall := node.(*ast.CallExpr)
			if !isCall {
				return true
			}
			// The same reader the completeness gate uses. These two stages
			// asked one question and had two answers, and both were blind to a
			// generic call in the same way: rung 18 was asked three times for a
			// test of Err that existed, and then failed here for "no test
			// mentions Err" with the very same test in front of it.
			if callee := calledFunctionName(call); callee != "" {
				referenced[callee] = true
			}
			return true
		})
	}
	return referenced, nil
}

// producedFunctionCache memoizes the produced-file list and the parsed
// function tree for the span of one stage-examination pass over one fixed
// worktree state (PIPE-057).
//
// A single instance is created at the top of examineStructure and used only
// by the checks that pass — checkAtoms, checkAtomTests, checkMolecules, and
// checkAtomDocumentation — which run consecutively, before any stage that
// executes repository code or otherwise writes to the worktree, and which
// therefore all see the same produced-file list and the same parsed tree.
// Ledger recording between them (ledger.decide) commits verdicts to the
// run's own storage, not to the worktree, so it cannot invalidate anything
// held here.
//
// It must never be created once and held across an attempt boundary, or
// across the boundary between outstandingWork's own call and this run's
// later call to examineStructure: the agent writes files to its worktree
// between attempts, so a cache instance surviving either boundary would
// answer questions about a worktree that no longer exists. A fresh instance
// belongs at the top of each call that needs one, and nowhere else.
//
// It caches the parsed tree by the exact file list requested, not by the
// worktree alone, which is what keeps a producedGoFiles-derived list and an
// attribution-derived list from silently sharing one entry: the two can
// legitimately disagree once a run has committed to its own worktree
// (PIPE-111's design caution), and a cache keyed only on the worktree would
// answer one question with the other's cached result.
//
// It is safe for concurrent use by every check that shares one instance
// (PIPE-058a/PIPE-059): checkAtoms, checkAtomTests, checkMolecules, and
// checkAtomDocumentation are all classified pure-ast, which is exactly the
// resource class the scheduler is free to run side by side within one wave,
// and every one of them reaches this cache. Before PIPE-058a this was safe
// by construction — the four calls that share one cache ran one after
// another, so nothing here needed a lock — but a plain map read racing a
// plain map write is a Go runtime crash, not merely a wrong answer, the
// moment two of those goroutines reach functionsFor (or either haveTested-
// Names/haveDocumentedNames path) for the same cache at once. mutex is a
// single, coarse lock over every field rather than one per map: the work
// this cache does per call is a `git status` shell-out and one parse of
// already-read source, so serializing the whole cache costs nothing next to
// that, and a coarse lock cannot deadlock the way per-field locking
// acquired in different orders could.
type producedFunctionCache struct {
	worktree string

	mutex sync.Mutex

	haveProducedFiles bool
	producedFiles     []string
	producedFilesErr  error

	parsed   map[string][]producedFunction
	parseErr map[string]error

	haveTestedNames bool
	testedNames     map[string]bool
	testedNamesErr  error

	haveDocumentedNames bool
	documentedNames     map[string]bool
	documentedNamesErr  error
}

// newProducedFunctionCache creates an empty cache bound to one worktree. See
// producedFunctionCache's own doc for the lifetime rule that makes this safe.
func newProducedFunctionCache(worktree string) *producedFunctionCache {
	return &producedFunctionCache{worktree: worktree}
}

// producedFilesList is producedGoFiles' `git status` view, shelled out at
// most once for this cache's lifetime.
func (cache *producedFunctionCache) producedFilesList() ([]string, error) {
	cache.mutex.Lock()
	defer cache.mutex.Unlock()
	if !cache.haveProducedFiles {
		cache.producedFiles, cache.producedFilesErr = producedGoFiles(cache.worktree)
		cache.haveProducedFiles = true
	}
	return cache.producedFiles, cache.producedFilesErr
}

// functionsFor parses exactly the given files, once, and returns the same
// result to every later caller in this cache's lifetime that asks for the
// identical file set — which every check sharing one cache does, because
// they all resolve their file list the same way within one static pass.
func (cache *producedFunctionCache) functionsFor(
	files []string,
) ([]producedFunction, error) {
	key := producedFunctionCacheKey(files)
	cache.mutex.Lock()
	if cache.parsed == nil {
		cache.parsed = map[string][]producedFunction{}
		cache.parseErr = map[string]error{}
	}
	if functions, cached := cache.parsed[key]; cached {
		err := cache.parseErr[key]
		cache.mutex.Unlock()
		return functions, err
	}
	cache.mutex.Unlock()
	// Parsing runs outside the lock: it only reads the worktree's files, not
	// this cache's own state, so two goroutines racing to fill different
	// (or even the same) key parse concurrently rather than queuing behind
	// one another. The lock retaken below to store the result is what keeps
	// the eventual map write itself safe; a duplicate parse on a same-key
	// race is wasted work, not a correctness problem, and it is the losing
	// goroutine's own answer that gets discarded, never a caller's.
	functions, err := parseProducedFunctions(cache.worktree, files)
	cache.mutex.Lock()
	cache.parsed[key] = functions
	cache.parseErr[key] = err
	cache.mutex.Unlock()
	return functions, err
}

// readProducedFunctions is readProducedFunctions, memoized for this cache's
// lifetime: the same producedGoFiles file list and the same parse are
// reused by every caller that asks through this cache instead of through
// the bare package function.
func (cache *producedFunctionCache) readProducedFunctions() ([]producedFunction, error) {
	files, err := cache.producedFilesList()
	if err != nil {
		return nil, err
	}
	return cache.functionsFor(files)
}

// testedNamesCached is testedNames, memoized for this cache's lifetime.
func (cache *producedFunctionCache) testedNamesCached() (map[string]bool, error) {
	files, err := cache.producedFilesList()
	if err != nil {
		return nil, err
	}
	cache.mutex.Lock()
	if cache.haveTestedNames {
		names, namesErr := cache.testedNames, cache.testedNamesErr
		cache.mutex.Unlock()
		return names, namesErr
	}
	cache.mutex.Unlock()
	// Computed outside the lock, the same as functionsFor: a same-key race
	// costs a duplicate computation, never a wrong answer, and the loser's
	// result is simply discarded below.
	names, namesErr := testedNamesInFiles(cache.worktree, files)
	cache.mutex.Lock()
	if !cache.haveTestedNames {
		cache.testedNames, cache.testedNamesErr = names, namesErr
		cache.haveTestedNames = true
	}
	names, namesErr = cache.testedNames, cache.testedNamesErr
	cache.mutex.Unlock()
	return names, namesErr
}

// documentedNamesCached is documentedNames, memoized for this cache's
// lifetime and sharing its producedFilesList rather than shelling out to
// `git status` again to get the same list documentedNames would have asked
// for itself.
func (cache *producedFunctionCache) documentedNamesCached() (map[string]bool, error) {
	files, err := cache.producedFilesList()
	if err != nil {
		return nil, err
	}
	cache.mutex.Lock()
	if cache.haveDocumentedNames {
		names, namesErr := cache.documentedNames, cache.documentedNamesErr
		cache.mutex.Unlock()
		return names, namesErr
	}
	cache.mutex.Unlock()
	names, namesErr := documentedNamesInFiles(cache.worktree, files)
	cache.mutex.Lock()
	if !cache.haveDocumentedNames {
		cache.documentedNames, cache.documentedNamesErr = names, namesErr
		cache.haveDocumentedNames = true
	}
	names, namesErr = cache.documentedNames, cache.documentedNamesErr
	cache.mutex.Unlock()
	return names, namesErr
}

// producedFunctionCacheKey canonicalizes a file list into a cache key. The
// list is sorted before joining because the same set of files requested in
// a different order is still the same parse, and every producer of a file
// list here (producedGoFiles, attributionFiles) is already sorted in
// practice — the sort is a correctness guarantee against that changing
// silently, not a workaround for a known case that needs it today.
func producedFunctionCacheKey(files []string) string {
	sorted := append([]string(nil), files...)
	sort.Strings(sorted)
	return strings.Join(sorted, "\x1f")
}

// checkAtoms reports whether the run produced anything atomic at all, and —
// PIPE-138 — enforces purity where a contract declares it.
//
// The flow's own gate for this stage says an atom "reads nothing outside its
// arguments", and until this ticket nothing checked that: the stage counted
// how many atoms happened to be pure and never failed on one that was not.
// This compares each atom's declared contract — the //codeflux:atom doc
// comment PIPE-137's contracts stage now reads from, the same source, not
// re-derived here — against what it was actually observed to do
// (producedFunction.Effects, PIPE-139). An atom that declares "Effects: -
// None: pure atom" and reaches outside itself anyway is a gate failure, named
// with what it reaches for; an atom with no declaration, or one that declares
// an effect, is not judged here — there is nothing declared for it to
// contradict.
//
// PIPE-124: a run that produced no function at all — atoms and molecules both
// zero — is not entangled work, it is no work of this kind. A refactor, a
// configuration change, and a dependency bump each legitimately touch no
// function, and the old check could not tell that apart from a run that
// produced only molecules calling one another with nothing standing alone:
// both read as len(atoms) == 0 and both got the same "every piece of work is
// entangled" accusation, which is true of the second case and false of the
// first. This stage has nothing to examine when nothing was produced, so it
// records skipped with the honest reason rather than a false failure; the
// entangled-work failure is reserved for when molecules exist and no atom
// does, which is the only case that claim actually describes.
// Interface (PIPE-163l).
//
// Population: every produced declaration, partitioned by atomsAndMolecules
// into atoms (calling no other produced function) and molecules. This is the
// partition stages 8 and 11 both narrow, which is why all three record how
// many they read. Outputs: held with the partition counts, broke when work
// exists but no piece of it is atomic, or a typed empty-population skip when
// the run produced no new or changed function at all -- a refactor, a
// configuration change, and a dependency bump each legitimately produce none
// (PIPE-124).
//
// Evidence: atoms, molecules, pure_atoms and declared_pure_atoms on every
// verdict; purity_violations when a declaration contradicts its own declared
// purity.
//
// Shared invariant: this count and stage 11 examined population describe one
// classification of one source. Pinned in pipe163a_interface_test.go.
func checkAtoms(worktree string, cache *producedFunctionCache) stageOutcome {
	functions, err := cache.readProducedFunctions()
	if err != nil {
		return broke("the produced source could not be parsed: "+err.Error(), nil)
	}
	atoms, molecules := atomsAndMolecules(functions)
	evidence := map[string]any{
		"atoms": len(atoms), "molecules": len(molecules),
		"pure_atoms": countPure(atoms),
	}
	if len(atoms) == 0 && len(molecules) == 0 {
		// PIPE-164b: the typed skip, built by the constructor rather than by
		// three hand-written keys. Byte-identical to what it replaced; the
		// counts ride along in Extra so the empty case still reports what it
		// examined rather than only that it declined.
		skip := pipeline.NewEmptyPopulationSkip(
			"new or changed function declarations in the produced source",
			"atom/molecule classification of the parsed produced source")
		skip.Extra = evidence
		return skippedEnvelope("the run produced no new or changed function: a "+
			"refactor, a configuration change, and a dependency bump each "+
			"legitimately produce none, so there is nothing for this stage to "+
			"judge (PIPE-124)", skip)
	}
	if len(atoms) == 0 {
		return brokeEnvelope("the run produced no atomic function: every piece "+
			"of work is entangled with another, so none can be tested or "+
			"reused alone", pipeline.StageEvidence{Extra: evidence})
	}

	files, err := cache.producedFilesList()
	if err != nil {
		return broke("the produced source could not be read: "+err.Error(), nil)
	}
	declared, err := declaredContracts(worktree, files)
	if err != nil {
		return broke("the declared atom documentation could not be read: "+
			err.Error(), nil)
	}
	var violations []string
	declaredPureCount := 0
	for _, atom := range atoms {
		document, hasDeclaration := declared[atom.Name]
		if !hasDeclaration || !declaredPurity(document) {
			continue
		}
		declaredPureCount++
		if !atom.Pure {
			violations = append(violations, fmt.Sprintf(
				"%s declares \"Effects: None: pure atom\" but reaches outside "+
					"its arguments: %s", atom.Name, strings.Join(atom.Effects, ", ")))
		}
	}
	sort.Strings(violations)
	evidence["declared_pure_atoms"] = declaredPureCount
	if len(violations) > 0 {
		evidence["purity_violations"] = violations
		return brokeEnvelope(fmt.Sprintf(
			"%d atom(s) declare purity their own body contradicts: %s",
			len(violations), strings.Join(violations, "; ")),
			pipeline.StageEvidence{Extra: evidence})
	}
	return heldEnvelope(fmt.Sprintf(
		"%d atomic function(s), %d of them pure, and %d composing function(s); "+
			"%d atom(s) declare purity and none of them contradicts it",
		len(atoms), countPure(atoms), len(molecules), declaredPureCount),
		pipeline.StageEvidence{Extra: evidence})
}

// checkAtomTests requires each boundary atom to be reachable from a test.
//
// An observable atom nothing tests is an atom nothing has checked, whatever
// the suite says overall. A deeper private atom is implementation structure,
// though, and shares needsOwnTest's boundary rule: coverage, mutation, fuzzing,
// and its caller's test may prove it without a recursively manufactured direct
// test obligation.
// Interface (PIPE-163l).
//
// Population: the atoms among the produced declarations that owe a direct
// test -- atomsAndMolecules filtered by needsOwnTest, a subset of the
// population stage 7 synthesises cases for and of the declarations stage 9
// scans for variable data. Upstream facts: readProducedFunctions and
// testedNames, which is a MENTION check: this stage asks whether a test names
// the atom, not whether it calls it (that is stage 11, through testsNaming
// call sites) and not whether it tries any particular input (stage 7).
// Outputs: held when every boundary atom is named, broke naming those that
// are not, or a vacuous held when the partition was computed and no atom owes
// a direct test. Evidence: atoms and boundary_atoms on every verdict --
// boundary_atoms is zero on the vacuous held -- and untested naming the
// boundary atoms no test mentions on a measured verdict.
//
// Shared invariant: every atom held to a direct test here is a declaration
// stage 7 also considers, so a run can never be failed for an untested atom
// stage 7 never examined. Pinned in pipe163e_interface_test.go.
func checkAtomTests(worktree string, cache *producedFunctionCache) stageOutcome {
	functions, err := cache.readProducedFunctions()
	if err != nil {
		return broke("the produced source could not be parsed: "+err.Error(), nil)
	}
	referenced, err := cache.testedNamesCached()
	if err != nil {
		return broke("the produced tests could not be read: "+err.Error(), nil)
	}
	atoms, _ := atomsAndMolecules(functions)
	boundaryAtoms := make([]producedFunction, 0, len(atoms))
	var untested []string
	for _, atom := range atoms {
		if !needsOwnTest(atom) {
			continue
		}
		boundaryAtoms = append(boundaryAtoms, atom)
		if !referenced[atom.Name] {
			untested = append(untested, atom.Name)
		}
	}
	if len(boundaryAtoms) == 0 {
		// Same ruling as the empty case corpus: the atom partition was
		// computed and no atom owes a direct test, which is an examined,
		// vacuously satisfied obligation — not a gate nobody ran. A skip here
		// failed rung 145's evidence bundle closed for having a program whose
		// atoms are all exempt from direct-test ownership.
		// PIPE-164b: the vacuous pass now SAYS it is vacuous, structurally.
		// This verdict holds because the obligation set was empty, not
		// because anything was checked -- exactly the distinction the
		// Derivation axis exists to keep visible, and previously carried only
		// by the wording of the detail line.
		return heldEnvelope("every direct-test obligation is discharged: the "+
			"atom partition was computed and no boundary atom owes its own test",
			pipeline.StageEvidence{
				Population: &pipeline.StagePopulation{
					Subject:  "boundary_atoms",
					Examined: 0,
					Derivation: pipeline.EmptyCaseOnly(
						"the atom partition was computed and no atom owes a " +
							"direct test, so the obligation holds vacuously"),
					EstablishedBy: "the shared direct-test predicate applied " +
						"to each parsed atom",
				},
				Extra: map[string]any{"atoms": len(atoms)},
			})
	}
	sort.Strings(untested)
	// PIPE-164b vocabulary: "untested" was written by four stages over three
	// different populations, so a reader joining two ledgers joined nothing.
	// Here it means boundary atoms no test mentions. Writer-local -- no entry
	// in adoptedKeys, no cross-run reader -- so it renames.
	evidence := map[string]any{
		"atoms": len(atoms), "boundary_atoms": len(boundaryAtoms),
		"untested_atoms": untested,
	}
	if len(untested) > 0 {
		return brokeEnvelope("no test mentions "+strings.Join(untested, ", ")+
			", so nothing checks them on their own terms",
			pipeline.StageEvidence{Extra: evidence})
	}
	return heldEnvelope(fmt.Sprintf(
		"every one of the %d atom(s) is named by a test", len(boundaryAtoms)),
		pipeline.StageEvidence{Extra: evidence})
}

// checkMolecules requires every composing function to be tested as a whole.
//
// Testing the parts is not testing the composition. The obligation a molecule
// carries is that its atoms add up, and only a test of the molecule itself can
// discharge it.
// Interface (PIPE-163l).
//
// Population: boundary compositions -- molecules filtered by needsOwnTest,
// which is stage 18 obligation population exactly and a subset of what stage
// 21 examines. Upstream facts: the shared atomsAndMolecules partition and
// testedNames. Outputs: held when every boundary composition is discharged,
// broke naming those that are not, or a typed empty-population skip.
//
// Evidence: molecules, boundary_molecules and untested on a measured
// verdict -- untested naming the boundary compositions no test mentions, which
// is empty on a held one.
//
// Shared invariant: a composition this stage holds to account is always one
// stage 21 examined; stage 21 population is deliberately wider, keeping a
// private molecule that carries a direct test because that test is real
// per-composition evidence. Pinned in pipe163f_interface_test.go.
func checkMolecules(worktree string, cache *producedFunctionCache) stageOutcome {
	functions, err := cache.readProducedFunctions()
	if err != nil {
		return broke("the produced source could not be parsed: "+err.Error(), nil)
	}
	referenced, err := cache.testedNamesCached()
	if err != nil {
		return broke("the produced tests could not be read: "+err.Error(), nil)
	}
	_, molecules := atomsAndMolecules(functions)
	boundaryMolecules := make([]producedFunction, 0, len(molecules))
	var undischarged []string
	for _, molecule := range molecules {
		if !needsOwnTest(molecule) {
			continue
		}
		boundaryMolecules = append(boundaryMolecules, molecule)
		if !referenced[molecule.Name] {
			undischarged = append(undischarged, molecule.Name)
		}
	}
	if len(boundaryMolecules) == 0 {
		return skippedEnvelope(
			"the run produced no boundary composition that owes a direct test",
			pipeline.NewEmptyPopulationSkip(
				"boundary compositions among the produced functions",
				"atom/molecule classification of the parsed produced source"))
	}
	sort.Strings(undischarged)
	// PIPE-164b vocabulary: the same "untested" key, a different population.
	// A composition nothing tests is UNDISCHARGED rather than untested: the
	// obligation is that its parts add up, and only a test of the whole can
	// discharge it.
	evidence := map[string]any{
		"molecules": len(molecules), "boundary_molecules": len(boundaryMolecules),
		"undischarged_compositions": undischarged,
	}
	if len(undischarged) > 0 {
		return brokeEnvelope("no test mentions "+strings.Join(undischarged, ", ")+
			", so nothing checks that the parts they join add up",
			pipeline.StageEvidence{Extra: evidence})
	}
	return heldEnvelope(fmt.Sprintf(
		"every one of the %d composing function(s) is exercised as a whole",
		len(boundaryMolecules)), pipeline.StageEvidence{Extra: evidence})
}

// checkControlFlow requires the program's branches to be reachable from tests.
//
// A function with branches needs more than one case to have been examined. The
// count is compared against the tests that exist rather than against coverage,
// because coverage says which lines ran and this asks whether anybody thought
// about the alternatives.
func checkControlFlow(worktree string) stageOutcome {
	functions, err := readProducedFunctions(worktree)
	if err != nil {
		return broke("the produced source could not be parsed: "+err.Error(), nil)
	}
	branches := 0
	tests := 0
	for _, function := range functions {
		if isTestScaffolding(function) {
			tests++
			continue
		}
		branches += function.Branches
	}
	evidence := map[string]any{"branches": branches, "tests": tests}
	evidence["branch_completeness"] = "unmeasured"
	if branches == 0 {
		// Typed, because path-declaring functions being absent is a fact this
		// scan established rather than a gate declining to run, and the
		// evidence bundle fails a hard gate closed on a bare runtime skip
		// (rung 145). checkControlTests already records the same population
		// this way.
		skip := pipeline.NewEmptyPopulationSkip(
			"decision points in the produced source",
			"go/ast control-flow scan of every produced function")
		skip.Extra = evidence
		return skippedEnvelope(
			"the program takes no decisions, so it has no paths to check", skip)
	}
	if tests == 0 {
		return brokeEnvelope(fmt.Sprintf(
			"the program takes %d decision(s) and no test examines any of them",
			branches), pipeline.StageEvidence{Extra: evidence})
	}
	return heldEnvelope(fmt.Sprintf(
		"the program takes %d decision(s) and %d test declaration(s) exist; "+
			"this aggregate check does not establish branch completeness",
		branches, tests), pipeline.StageEvidence{Extra: evidence})
}

// checkComplexity labels the shipped atoms with a structural bound.
//
// The claim is read off the deepest loop nesting, which is what the structure
// implies. It is a label rather than a proof: deriving a true bound in general
// is not possible, and the honest thing is to record what the shape says and
// let a measurement disagree with it later.
//
// Labels are reported for the declarations this run is answerable for
// (PIPE-113): a pre-existing function nobody touched carries a bound this run
// did not derive and should not be advertised as this run's evidence, even as
// a label. scope fails toward inclusion when attribution could not be
// established, so a run whose attribution failed to compute sees the old,
// whole-worktree behaviour rather than a silently narrowed one.
func checkComplexity(worktree string, attribution changeAttribution) stageOutcome {
	return checkComplexityWithRunner(context.Background(), worktree, attribution,
		directVerificationStageRunner)
}

// complexityLabel names the bound a loop nesting implies.
func complexityLabel(depth int) string {
	switch depth {
	case 0:
		return "O(1)"
	case 1:
		return "O(n)"
	case 2:
		return "O(n^2)"
	default:
		return fmt.Sprintf("O(n^%d)", depth)
	}
}

// complexityOf combines visible control structure with a small, reviewable
// set of standard-library operations whose growth is hidden behind a call.
// It is still a structural expectation rather than a proof, but it cannot
// report O(n) for code that visibly traverses input and then sorts k results.
//
// qualification (PIPE-135) names a specific way the returned label can be
// wrong rather than leaving it an unqualified claim. Every branch below
// reads structure -- loop nesting, plus a curated set of recognized
// standard-library calls -- and is blind to whatever a call it does not
// resolve actually does. Recursion is the clearest case: nothing here
// follows a function back to itself, so a recursive function with no
// visible loop reads exactly like a genuinely constant one, and a call
// whose name reads as a sort but is not one of the recognized standard-
// library comparison sorts is the second, invisible to comparisonSortCall
// and hasOpaqueLinearWork below. A label that is wrong in a NAMED way is
// usable; an unqualified one is not (PIPE-011, PIPE-135) -- see
// complexityQualificationFor in pipe135_complexity_qualification.go, applied
// uniformly to every return below via the deferred assignment so no branch
// can skip it.
func complexityOf(
	function *ast.FuncDecl,
	imports map[string]string,
	loopDepth int,
) (label string, basis string, exponent float64, qualification string) {
	defer func() {
		qualification = complexityQualificationFor(function, imports, qualification)
	}()
	if shiftBoundedEnumeration(function.Body) {
		// Eight is a policy sentinel for a growth class beyond the polynomial
		// ladders, not a claim that the algorithm is O(n^8). It selects the
		// bounded 1/2/4/8 measurement range while the label and basis retain the
		// actual structural fact.
		return "O(2^n * work-per-state)",
			"loop bound is derived from a variable-width left shift", 8, ""
	}
	if source, ok := adjacencyListDAGTraversal(function.Body); ok {
		return "O(V + E)",
			"adjacency-list DAG traversal at AST range " + source,
			1, ""
	}
	label = complexityLabel(loopDepth)
	basis = "deepest explicit loop nesting"
	exponent = float64(loopDepth)
	comparisonSortCalls := map[string]bool{}
	hasOpaqueLinearWork := false
	ast.Inspect(function.Body, func(node ast.Node) bool {
		call, ok := node.(*ast.CallExpr)
		if !ok {
			return true
		}
		selector, ok := call.Fun.(*ast.SelectorExpr)
		if !ok {
			return true
		}
		base, ok := selector.X.(*ast.Ident)
		if !ok {
			return true
		}
		path := imports[base.Name]
		if callName, ok := comparisonSortCall(path, selector.Sel.Name); ok {
			comparisonSortCalls[callName] = true
		}
		name := path + "." + selector.Sel.Name
		switch name {
		case "encoding/json.Unmarshal", "encoding/xml.Unmarshal",
			"io.ReadAll", "strings.Split", "strings.Fields",
			"strings.Contains", "strings.ContainsAny", "strings.Index",
			"bytes.Split", "bytes.Contains", "bytes.Index":
			hasOpaqueLinearWork = true
		}
		return true
	})
	sortCalls := make([]string, 0, len(comparisonSortCalls))
	for callName := range comparisonSortCalls {
		sortCalls = append(sortCalls, callName)
	}
	sort.Strings(sortCalls)
	hasSort := len(sortCalls) > 0
	if !hasSort {
		if !hasOpaqueLinearWork {
			return label, basis, exponent, ""
		}
		if loopDepth == 0 {
			return "O(n)", "recognized opaque standard-library input traversal", 1, ""
		}
		// Opaque traversal without a sort must not fall through into the sort
		// branch. Keep the visible loop label and cite the extra source fact;
		// bounded measurement remains responsible for checking their combined
		// growth because this syntax-only pass cannot determine whether the
		// opaque inputs partition or multiply the loop's input domain.
		return label,
			"deepest explicit loop nesting plus recognized opaque standard-library input traversal",
			exponent, ""
	}
	exponent = 1.25
	sortBasis := "recognized standard-library comparison sort call " + strings.Join(sortCalls, ", ")
	basis = "explicit traversal plus " + sortBasis
	switch loopDepth {
	case 0:
		if hasOpaqueLinearWork {
			return "O(n + n log n)",
				"recognized opaque input traversal plus " + sortBasis,
				exponent, ""
		}
		return "O(n log n)", sortBasis, exponent, ""
	case 1:
		return "O(n + k log k)", basis, exponent, ""
	default:
		if float64(loopDepth) > exponent {
			exponent = float64(loopDepth)
		}
		return fmt.Sprintf("O(n^%d + k log k)", loopDepth), basis, exponent, ""
	}
}

// adjacencyListDAGTraversal recognizes the linear work accounting of an
// adjacency-list walk: range each vertex in adjacency, then range only that
// vertex's adjacency list. Raw loop depth calls this quadratic, although each
// stored edge is visited once. The proof is deliberately syntax-bounded and
// returns the exact indexed range expression that supports the label.
func adjacencyListDAGTraversal(body *ast.BlockStmt) (string, bool) {
	if body == nil {
		return "", false
	}
	var evidence string
	ast.Inspect(body, func(node ast.Node) bool {
		if evidence != "" {
			return false
		}
		outer, ok := node.(*ast.RangeStmt)
		if !ok || outer.Body == nil {
			return true
		}
		adjacency, ok := outer.X.(*ast.Ident)
		if !ok {
			return true
		}
		vertexNames := map[string]bool{}
		if key, ok := outer.Key.(*ast.Ident); ok && key.Name != "_" {
			vertexNames[key.Name] = true
		}
		if value, ok := outer.Value.(*ast.Ident); ok && value.Name != "_" {
			vertexNames[value.Name] = true
		}
		ast.Inspect(outer.Body, func(innerNode ast.Node) bool {
			inner, ok := innerNode.(*ast.RangeStmt)
			if !ok || inner == outer {
				return true
			}
			indexed, ok := inner.X.(*ast.IndexExpr)
			if !ok {
				return true
			}
			base, baseOK := indexed.X.(*ast.Ident)
			vertex, vertexOK := indexed.Index.(*ast.Ident)
			if baseOK && vertexOK && base.Name == adjacency.Name && vertexNames[vertex.Name] {
				evidence = "range " + adjacency.Name + "[" + vertex.Name + "]"
				return false
			}
			return true
		})
		return evidence == ""
	})
	return evidence, evidence != ""
}

// comparisonSortCall admits only standard-library calls that actually perform
// a comparison sort. The sort package also contains Search, IsSorted and
// adapter helpers; treating every selector in that package as a sort invented
// an n log n term with no supporting call site.
func comparisonSortCall(path, name string) (string, bool) {
	known := false
	switch path {
	case "sort":
		switch name {
		case "Float64s", "Ints", "Slice", "SliceStable", "Sort", "Stable", "Strings":
			known = true
		}
	case "slices":
		switch name {
		case "Sort", "SortFunc", "SortStableFunc":
			known = true
		}
	}
	if !known {
		return "", false
	}
	return path + "." + name, true
}

// shiftBoundedEnumeration recognizes the common complete-state-space shape:
// limit := 1 << variableCount; for state := 0; state < limit; state++.
// Loop nesting alone calls this polynomial even though increasing the shift
// width doubles the iterations. Only a derived loop bound counts; bit masks
// used inside an otherwise bounded loop do not.
func shiftBoundedEnumeration(body *ast.BlockStmt) bool {
	if body == nil {
		return false
	}
	shiftBounds := map[string]bool{}
	ast.Inspect(body, func(node ast.Node) bool {
		assignment, ok := node.(*ast.AssignStmt)
		if !ok {
			return true
		}
		for index, right := range assignment.Rhs {
			binary, ok := right.(*ast.BinaryExpr)
			if !ok || binary.Op != token.SHL || index >= len(assignment.Lhs) {
				continue
			}
			if name, ok := assignment.Lhs[index].(*ast.Ident); ok {
				shiftBounds[name.Name] = true
			}
		}
		return true
	})
	found := false
	ast.Inspect(body, func(node ast.Node) bool {
		if found {
			return false
		}
		loop, ok := node.(*ast.ForStmt)
		if !ok || loop.Cond == nil {
			return true
		}
		ast.Inspect(loop.Cond, func(inner ast.Node) bool {
			if name, ok := inner.(*ast.Ident); ok && shiftBounds[name.Name] {
				found = true
				return false
			}
			return !found
		})
		return !found
	})
	return found
}

// countPure counts how many of a set of functions reach outside themselves.
func countPure(functions []producedFunction) int {
	pure := 0
	for _, function := range functions {
		if function.Pure {
			pure++
		}
	}
	return pure
}

// fieldNames renders one parameter or result list as its declared types.
//
// The types are what a caller has to satisfy and what it gets back, so they
// are what a contract is about. Names are deliberately left out: a caller
// cannot see them and two functions differing only in parameter naming offer
// the same contract.
func fieldNames(fields *ast.FieldList) []string {
	if fields == nil {
		return []string{}
	}
	var rendered []string
	for _, field := range fields.List {
		typeName := renderType(field.Type)
		count := len(field.Names)
		if count == 0 {
			count = 1
		}
		for range count {
			rendered = append(rendered, typeName)
		}
	}
	return rendered
}

// renderType names one type as it was written.
func renderType(node ast.Expr) string {
	if node == nil {
		return "unknown"
	}
	var rendered bytes.Buffer
	if err := format.Node(&rendered, token.NewFileSet(), node); err != nil {
		// A type this does not render is still a type, and calling it unknown is
		// better than silently changing its contract shape.
		return "unknown"
	}
	return rendered.String()
}
