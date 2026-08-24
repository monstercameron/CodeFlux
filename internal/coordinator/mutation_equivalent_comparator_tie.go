package coordinator

// Two tie-point equivalence proofs rung 4 forced (2026-08-24), in the same
// fail-closed tradition as equivalentUnsatisfiableSiblingConjunct: every
// relational flip this classifier's table performs (> <-> >=, < <-> <=)
// changes the comparison's value at exactly one relation between its two
// operands — their equality. A mutant whose equality point is unreachable,
// or whose equality point makes the compared elements value-identical, is
// behaviourally equivalent, and asking a model to kill it grinds the run
// forever, which is exactly what happened to rung 4's sort comparator:
//
//	sort.Slice(words, func(i, j int) bool {
//		if words[i].count != words[j].count {
//			return words[i].count > words[j].count   // proof 1
//		}
//		return words[i].word < words[j].word         // proof 2
//	})
//
// Proof 1, the guarded tie point: the mutated comparison executes only
// inside an if whose own condition conjoins `X != Y` over the SAME two
// operands, so the one input point the flip changes cannot reach it.
//
// Proof 2, identical elements: the mutated comparison is the final
// tie-break of a sort.Slice less function whose earlier clauses each
// return under a field-difference guard; reaching the final comparison
// therefore pins every guarded field equal, the flip point adds the last
// field's equality, and once every field of the element struct is pinned
// equal the two elements are identical values — no permutation of
// identical values is observable in the sorted slice.
//
// Both proofs refuse anything their narrow grammars cannot read: calls,
// assignments, escaping closures, channel operations, unresolved slice
// types, embedded fields. Refusal keeps a mutant live, never excuses it.

import (
	"go/ast"
	"go/token"
	"strings"
)

// tieOnlyFlip reports whether the classifier's mutation of op moves exactly
// the operand-equality point. The relational pairs do; the EQL/NEQ
// inversions rewrite the whole predicate and are excluded.
func tieOnlyFlip(op token.Token) bool {
	switch op {
	case token.GTR, token.LSS, token.GEQ, token.LEQ:
		return true
	}
	return false
}

// pureOperandEqual is structural equality over the deliberately small
// grammar of side-effect-free operands: identifiers, literals, selector
// chains, and index expressions. Anything else — above all a call — makes
// the comparison FAIL, because equality of the text would not prove
// equality of the value.
func pureOperandEqual(a, b ast.Expr) bool {
	if parenthesized, ok := a.(*ast.ParenExpr); ok {
		return pureOperandEqual(parenthesized.X, b)
	}
	if parenthesized, ok := b.(*ast.ParenExpr); ok {
		return pureOperandEqual(a, parenthesized.X)
	}
	switch left := a.(type) {
	case *ast.Ident:
		right, ok := b.(*ast.Ident)
		return ok && left.Name == right.Name
	case *ast.BasicLit:
		right, ok := b.(*ast.BasicLit)
		return ok && left.Kind == right.Kind && left.Value == right.Value
	case *ast.SelectorExpr:
		right, ok := b.(*ast.SelectorExpr)
		return ok && left.Sel.Name == right.Sel.Name &&
			pureOperandEqual(left.X, right.X)
	case *ast.IndexExpr:
		right, ok := b.(*ast.IndexExpr)
		return ok && pureOperandEqual(left.X, right.X) &&
			pureOperandEqual(left.Index, right.Index)
	}
	return false
}

// samePairEitherOrder reports whether {a1,a2} and {b1,b2} are the same
// operand pair, in either order.
func samePairEitherOrder(a1, a2, b1, b2 ast.Expr) bool {
	if pureOperandEqual(a1, b1) && pureOperandEqual(a2, b2) {
		return true
	}
	return pureOperandEqual(a1, b2) && pureOperandEqual(a2, b1)
}

// nodeWithin reports whether target appears in the subtree rooted at root,
// by pointer identity.
func nodeWithin(root ast.Node, target ast.Node) bool {
	found := false
	ast.Inspect(root, func(node ast.Node) bool {
		if found {
			return false
		}
		if node == target {
			found = true
			return false
		}
		return true
	})
	return found
}

// blockDisturbsState reports whether the guarded block contains anything
// that could change the operands' values between the guard's evaluation and
// the mutated comparison's — an assignment, increment, call, goroutine,
// defer, channel operation — or a function literal, which could carry the
// comparison out of the guard's protection and run it later under different
// state. Presence of any of these makes proof 1 refuse.
func blockDisturbsState(block *ast.BlockStmt) bool {
	disturbed := false
	ast.Inspect(block, func(node ast.Node) bool {
		switch typed := node.(type) {
		case *ast.AssignStmt, *ast.IncDecStmt, *ast.CallExpr, *ast.GoStmt,
			*ast.DeferStmt, *ast.SendStmt, *ast.FuncLit:
			disturbed = true
			return false
		case *ast.UnaryExpr:
			if typed.Op == token.ARROW {
				disturbed = true
				return false
			}
		}
		return true
	})
	return disturbed
}

// equivalentGuardedTiePoint is proof 1. It reports the equivalence reason,
// or "" when the proof does not hold.
func equivalentGuardedTiePoint(body *ast.BlockStmt, binary *ast.BinaryExpr) string {
	if body == nil || binary == nil || !tieOnlyFlip(binary.Op) {
		return ""
	}
	reason := ""
	ast.Inspect(body, func(node ast.Node) bool {
		if reason != "" {
			return false
		}
		guard, isIf := node.(*ast.IfStmt)
		if !isIf || guard.Body == nil || !nodeWithin(guard.Body, binary) {
			return true
		}
		if blockDisturbsState(guard.Body) {
			return true
		}
		var leaves []ast.Expr
		flattenConjunction(guard.Cond, &leaves)
		for _, leaf := range leaves {
			condition, isBinary := leaf.(*ast.BinaryExpr)
			if !isBinary || condition.Op != token.NEQ {
				continue
			}
			if samePairEitherOrder(condition.X, condition.Y, binary.X, binary.Y) {
				reason = "the flip is observable only when the two compared " +
					"operands are equal, and the comparison executes only " +
					"inside a branch whose own condition requires those same " +
					"operands to differ — the equality point can never reach " +
					"it, so the mutant behaves identically on every input " +
					"and no test can distinguish it"
				return false
			}
		}
		return true
	})
	return reason
}

// comparatorFieldAccess matches `slice[index].field` and returns the field
// name when slice and index name the expected identifiers.
func comparatorFieldAccess(expression ast.Expr, sliceName, indexName string) (string, bool) {
	selector, isSelector := expression.(*ast.SelectorExpr)
	if !isSelector {
		return "", false
	}
	indexed, isIndex := selector.X.(*ast.IndexExpr)
	if !isIndex {
		return "", false
	}
	base, baseIsIdent := indexed.X.(*ast.Ident)
	index, indexIsIdent := indexed.Index.(*ast.Ident)
	if !baseIsIdent || !indexIsIdent ||
		base.Name != sliceName || index.Name != indexName {
		return "", false
	}
	return selector.Sel.Name, true
}

// comparatorFieldComparison matches `s[i].f OP s[j].f` (either operand
// order) and returns the shared field name.
func comparatorFieldComparison(
	comparison *ast.BinaryExpr, sliceName, iName, jName string,
) (string, bool) {
	leftI, okLeftI := comparatorFieldAccess(comparison.X, sliceName, iName)
	rightJ, okRightJ := comparatorFieldAccess(comparison.Y, sliceName, jName)
	if okLeftI && okRightJ && leftI == rightJ {
		return leftI, true
	}
	leftJ, okLeftJ := comparatorFieldAccess(comparison.X, sliceName, jName)
	rightI, okRightI := comparatorFieldAccess(comparison.Y, sliceName, iName)
	if okLeftJ && okRightI && leftJ == rightI {
		return leftJ, true
	}
	return "", false
}

// sliceElementStructFields resolves the element type of sliceName within
// function — accepting `s := make([]T, ...)`, `s := []T{...}`, and
// `var s []T` — then reads T's file-level struct declaration and returns
// its complete field-name set. Any ambiguity (no resolution, two
// conflicting resolutions, a non-struct element, an embedded field) refuses.
func sliceElementStructFields(
	file *ast.File, function *ast.FuncDecl, sliceName string,
) (map[string]bool, string, bool) {
	elementName := ""
	record := func(candidate ast.Expr) bool {
		array, isArray := candidate.(*ast.ArrayType)
		if !isArray || array.Len != nil {
			return false
		}
		element, isIdent := array.Elt.(*ast.Ident)
		if !isIdent {
			return false
		}
		if elementName != "" && elementName != element.Name {
			elementName = "!conflict"
			return false
		}
		elementName = element.Name
		return true
	}
	ast.Inspect(function.Body, func(node ast.Node) bool {
		switch typed := node.(type) {
		case *ast.AssignStmt:
			for position, target := range typed.Lhs {
				identifier, isIdent := target.(*ast.Ident)
				if !isIdent || identifier.Name != sliceName ||
					position >= len(typed.Rhs) {
					continue
				}
				switch value := typed.Rhs[position].(type) {
				case *ast.CallExpr:
					maker, makerIsIdent := value.Fun.(*ast.Ident)
					if makerIsIdent && maker.Name == "make" && len(value.Args) > 0 {
						record(value.Args[0])
					}
				case *ast.CompositeLit:
					record(value.Type)
				}
			}
		case *ast.ValueSpec:
			for _, name := range typed.Names {
				if name.Name == sliceName && typed.Type != nil {
					record(typed.Type)
				}
			}
		}
		return true
	})
	if elementName == "" || elementName == "!conflict" {
		return nil, "", false
	}
	for _, declaration := range file.Decls {
		generic, isGeneric := declaration.(*ast.GenDecl)
		if !isGeneric || generic.Tok != token.TYPE {
			continue
		}
		for _, spec := range generic.Specs {
			typeSpec, isTypeSpec := spec.(*ast.TypeSpec)
			if !isTypeSpec || typeSpec.Name.Name != elementName {
				continue
			}
			structType, isStruct := typeSpec.Type.(*ast.StructType)
			if !isStruct {
				return nil, "", false
			}
			fields := map[string]bool{}
			for _, field := range structType.Fields.List {
				if len(field.Names) == 0 {
					return nil, "", false
				}
				for _, name := range field.Names {
					fields[name.Name] = true
				}
			}
			return fields, elementName, true
		}
	}
	return nil, "", false
}

// equivalentIdenticalElementComparatorTie is proof 2. It reports the
// equivalence reason, or "" when the proof does not hold.
func equivalentIdenticalElementComparatorTie(
	file *ast.File, function *ast.FuncDecl, binary *ast.BinaryExpr,
) string {
	if file == nil || function == nil || function.Body == nil ||
		binary == nil || !tieOnlyFlip(binary.Op) {
		return ""
	}
	var sliceName string
	var less *ast.FuncLit
	ast.Inspect(function.Body, func(node ast.Node) bool {
		if less != nil {
			return false
		}
		call, isCall := node.(*ast.CallExpr)
		if !isCall || len(call.Args) != 2 {
			return true
		}
		selector, isSelector := call.Fun.(*ast.SelectorExpr)
		if !isSelector {
			return true
		}
		receiver, receiverIsIdent := selector.X.(*ast.Ident)
		if !receiverIsIdent || receiver.Name != "sort" ||
			(selector.Sel.Name != "Slice" && selector.Sel.Name != "SliceStable") {
			return true
		}
		sorted, sortedIsIdent := call.Args[0].(*ast.Ident)
		literal, isLiteral := call.Args[1].(*ast.FuncLit)
		if !sortedIsIdent || !isLiteral || !nodeWithin(literal.Body, binary) {
			return true
		}
		sliceName = sorted.Name
		less = literal
		return false
	})
	if less == nil {
		return ""
	}
	var parameters []string
	for _, field := range less.Type.Params.List {
		for _, name := range field.Names {
			parameters = append(parameters, name.Name)
		}
	}
	if len(parameters) != 2 {
		return ""
	}
	iName, jName := parameters[0], parameters[1]
	mutatedField, mutatedOK := comparatorFieldComparison(binary, sliceName, iName, jName)
	if !mutatedOK {
		return ""
	}
	// The less body must be zero or more `if s[i].g != s[j].g { return … }`
	// guards followed by exactly `return <the mutated comparison>`: falling
	// through every guard pins every guarded field equal, because the guard
	// conditions are pure and nothing else runs between them.
	statements := less.Body.List
	if len(statements) == 0 {
		return ""
	}
	pinned := map[string]bool{}
	for _, statement := range statements[:len(statements)-1] {
		guard, isIf := statement.(*ast.IfStmt)
		if !isIf || guard.Init != nil || guard.Else != nil ||
			len(guard.Body.List) != 1 {
			return ""
		}
		if _, isReturn := guard.Body.List[0].(*ast.ReturnStmt); !isReturn {
			return ""
		}
		condition, isBinary := guard.Cond.(*ast.BinaryExpr)
		if !isBinary || condition.Op != token.NEQ {
			return ""
		}
		field, fieldOK := comparatorFieldComparison(condition, sliceName, iName, jName)
		if !fieldOK {
			return ""
		}
		pinned[field] = true
	}
	final, isReturn := statements[len(statements)-1].(*ast.ReturnStmt)
	if !isReturn || len(final.Results) != 1 {
		return ""
	}
	result := final.Results[0]
	for {
		parenthesized, isParen := result.(*ast.ParenExpr)
		if !isParen {
			break
		}
		result = parenthesized.X
	}
	if result != ast.Expr(binary) {
		return ""
	}
	fields, elementName, resolved := sliceElementStructFields(file, function, sliceName)
	if !resolved {
		return ""
	}
	var uncovered []string
	for field := range fields {
		if !pinned[field] && field != mutatedField {
			uncovered = append(uncovered, field)
		}
	}
	if len(uncovered) > 0 {
		// Second proof shape (rung 5, 2026-08-24): the tied pair need not be
		// identical when the compared field can never tie at all. A slice
		// built by exactly one append of a composite literal whose compared
		// field is a map-range KEY holds pairwise-distinct values in that
		// field — map keys are unique by definition — so the equality point
		// the flip moves is unreachable between distinct elements, whatever
		// the other fields hold. (sort never compares an element with
		// itself, so the i==j tie is not reachable either.)
		if comparatorKeyUniqueByConstruction(function, sliceName, mutatedField) {
			return "the flip is observable only when two compared " +
				elementName + " elements share the same " + mutatedField +
				", and every element's " + mutatedField + " is a map key " +
				"from the single range-append that builds the slice — map " +
				"keys are pairwise distinct, so the tie can never occur and " +
				"the mutant behaves identically on every input; no test can " +
				"distinguish it"
		}
		return ""
	}
	return "the flip is observable only at the final tie-break's equality " +
		"point, which is reached only after every earlier field-difference " +
		"guard fell through — at that point the two " + elementName +
		" elements are equal on every one of their fields (" +
		strings.Join(sortedFieldNames(fields), ", ") + "), so they are " +
		"identical values, and no permutation of identical values changes " +
		"the sorted slice — the mutant behaves identically on every input " +
		"and no test can distinguish it"
}

// comparatorKeyUniqueByConstruction proves the compared field pairwise
// distinct across the sorted slice: within function, sliceName is written
// only by its make/empty-literal initialization and by EXACTLY ONE
// `sliceName = append(sliceName, T{...})` whose composite literal assigns
// field from the key variable of the enclosing map range — and that key
// variable is never reassigned inside the range body. Any other write to
// the slice, a second append, an unkeyed literal, a non-map range, or an
// unreadable shape refuses the proof.
func comparatorKeyUniqueByConstruction(
	function *ast.FuncDecl, sliceName, field string,
) bool {
	appends := 0
	otherWrites := false
	keyed := false
	ast.Inspect(function.Body, func(node ast.Node) bool {
		assign, isAssign := node.(*ast.AssignStmt)
		if !isAssign {
			return true
		}
		for position, target := range assign.Lhs {
			identifier, isIdent := target.(*ast.Ident)
			if !isIdent || identifier.Name != sliceName {
				continue
			}
			if position >= len(assign.Rhs) && len(assign.Rhs) != 1 {
				otherWrites = true
				continue
			}
			value := assign.Rhs[0]
			if len(assign.Rhs) > position {
				value = assign.Rhs[position]
			}
			switch typed := value.(type) {
			case *ast.CallExpr:
				callee, calleeIsIdent := typed.Fun.(*ast.Ident)
				if !calleeIsIdent {
					otherWrites = true
					continue
				}
				switch callee.Name {
				case "make":
					continue
				case "append":
					appends++
					if appendBuildsUniqueKeyedElement(
						function, typed, sliceName, field) {
						keyed = true
					}
				default:
					otherWrites = true
				}
			case *ast.CompositeLit:
				if len(typed.Elts) != 0 {
					otherWrites = true
				}
			default:
				otherWrites = true
			}
		}
		return true
	})
	return appends == 1 && keyed && !otherWrites
}

// appendBuildsUniqueKeyedElement reports whether call is
// `append(sliceName, T{... field: KEY ...})` sitting inside a range over a
// map — made in this function's body or received as a map-typed parameter —
// with KEY the range's key variable, never reassigned inside the range body.
func appendBuildsUniqueKeyedElement(
	function *ast.FuncDecl, call *ast.CallExpr, sliceName, field string,
) bool {
	body := function.Body
	if len(call.Args) != 2 {
		return false
	}
	base, baseIsIdent := call.Args[0].(*ast.Ident)
	literal, isLiteral := call.Args[1].(*ast.CompositeLit)
	if !baseIsIdent || base.Name != sliceName || !isLiteral {
		return false
	}
	keyName := ""
	for _, element := range literal.Elts {
		pair, isPair := element.(*ast.KeyValueExpr)
		if !isPair {
			return false
		}
		name, nameIsIdent := pair.Key.(*ast.Ident)
		if !nameIsIdent {
			return false
		}
		if name.Name != field {
			continue
		}
		value, valueIsIdent := pair.Value.(*ast.Ident)
		if !valueIsIdent {
			return false
		}
		keyName = value.Name
	}
	if keyName == "" {
		return false
	}
	// Locate the range statement enclosing this append whose key is keyName
	// and whose ranged expression is a map made in this body.
	proven := false
	ast.Inspect(body, func(node ast.Node) bool {
		if proven {
			return false
		}
		ranged, isRange := node.(*ast.RangeStmt)
		if !isRange || ranged.Body == nil || !nodeWithin(ranged.Body, call) {
			return true
		}
		key, keyIsIdent := ranged.Key.(*ast.Ident)
		if !keyIsIdent || key.Name != keyName {
			return true
		}
		source, sourceIsIdent := ranged.X.(*ast.Ident)
		if !sourceIsIdent || !identIsMap(function, source.Name) {
			return true
		}
		reassigned := false
		ast.Inspect(ranged.Body, func(inner ast.Node) bool {
			switch typed := inner.(type) {
			case *ast.AssignStmt:
				for _, target := range typed.Lhs {
					if identifier, ok := target.(*ast.Ident); ok &&
						identifier.Name == keyName {
						reassigned = true
					}
				}
			case *ast.IncDecStmt:
				if identifier, ok := typed.X.(*ast.Ident); ok &&
					identifier.Name == keyName {
					reassigned = true
				}
			case *ast.UnaryExpr:
				if typed.Op == token.AND {
					if identifier, ok := typed.X.(*ast.Ident); ok &&
						identifier.Name == keyName {
						reassigned = true
					}
				}
			}
			return !reassigned
		})
		if !reassigned {
			proven = true
		}
		return false
	})
	return proven
}

// identIsMap reports whether name is a map inside function: either one of
// its parameters carries an explicit map type, or the body assigns it from
// `make(map[...]...)` or a map composite literal.
func identIsMap(function *ast.FuncDecl, name string) bool {
	if function.Type != nil && function.Type.Params != nil {
		for _, field := range function.Type.Params.List {
			if _, isMap := field.Type.(*ast.MapType); !isMap {
				continue
			}
			for _, parameter := range field.Names {
				if parameter.Name == name {
					return true
				}
			}
		}
	}
	return identMadeAsMap(function.Body, name)
}

// identMadeAsMap reports whether name is assigned from `make(map[...]...)`
// (or a map composite literal) somewhere in body.
func identMadeAsMap(body *ast.BlockStmt, name string) bool {
	made := false
	ast.Inspect(body, func(node ast.Node) bool {
		assign, isAssign := node.(*ast.AssignStmt)
		if !isAssign {
			return true
		}
		for position, target := range assign.Lhs {
			identifier, isIdent := target.(*ast.Ident)
			if !isIdent || identifier.Name != name || position >= len(assign.Rhs) {
				continue
			}
			switch value := assign.Rhs[position].(type) {
			case *ast.CallExpr:
				callee, calleeIsIdent := value.Fun.(*ast.Ident)
				if calleeIsIdent && callee.Name == "make" && len(value.Args) > 0 {
					if _, isMap := value.Args[0].(*ast.MapType); isMap {
						made = true
					}
				}
			case *ast.CompositeLit:
				if _, isMap := value.Type.(*ast.MapType); isMap {
					made = true
				}
			}
		}
		return true
	})
	return made
}

// sortedFieldNames lists a field set deterministically for the reason text.
func sortedFieldNames(fields map[string]bool) []string {
	names := make([]string, 0, len(fields))
	for name := range fields {
		names = append(names, name)
	}
	for outer := range names {
		for inner := outer + 1; inner < len(names); inner++ {
			if names[inner] < names[outer] {
				names[outer], names[inner] = names[inner], names[outer]
			}
		}
	}
	return names
}

// equivalentComparatorTieMutation is the entry the candidate scan calls,
// trying the guarded-tie-point proof before the identical-elements proof.
func equivalentComparatorTieMutation(
	file *ast.File, function *ast.FuncDecl, binary *ast.BinaryExpr,
) string {
	if function == nil {
		return ""
	}
	if reason := equivalentGuardedTiePoint(function.Body, binary); reason != "" {
		return reason
	}
	return equivalentIdenticalElementComparatorTie(file, function, binary)
}
