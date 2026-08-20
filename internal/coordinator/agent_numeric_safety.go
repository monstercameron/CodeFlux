package coordinator

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"sort"
	"strings"
)

type arithmeticHazard struct {
	File     string
	Line     int
	Function string
	Detail   string
}

// uncheckedIntegerAccumulations finds mechanically visible accumulation in
// signed integer domains. It intentionally reports only syntax it can defend:
// compound addition/subtraction into an integer-valued map or slice, or
// compound arithmetic fed by an integer struct field. Checked arithmetic normally
// uses an explicit bound followed by assignment or a checked helper and does
// not match this shape.
func uncheckedIntegerAccumulations(worktree string) ([]arithmeticHazard, error) {
	files, err := producedGoFiles(worktree)
	if err != nil {
		return nil, err
	}
	fileSet := token.NewFileSet()
	var hazards []arithmeticHazard
	for _, file := range files {
		if strings.HasSuffix(file, "_test.go") {
			continue
		}
		tree, parseErr := parser.ParseFile(fileSet, filepath.Join(worktree, file), nil, parser.SkipObjectResolution)
		if parseErr != nil {
			continue
		}
		integerFields := map[string]bool{}
		ast.Inspect(tree, func(node ast.Node) bool {
			field, ok := node.(*ast.Field)
			if !ok {
				return true
			}
			identifier, ok := field.Type.(*ast.Ident)
			if !ok || !signedIntegerType(identifier.Name) {
				return true
			}
			for _, name := range field.Names {
				integerFields[name.Name] = true
			}
			return true
		})
		for _, declaration := range tree.Decls {
			function, ok := declaration.(*ast.FuncDecl)
			if !ok || function.Body == nil {
				continue
			}
			integerMaps := map[string]bool{}
			integerSlices := map[string]bool{}
			integerValues := signedParameterNames(function)
			hasBounds := hasExplicitIntegerBounds(function, tree)
			ast.Inspect(function.Body, func(node ast.Node) bool {
				assignment, ok := node.(*ast.AssignStmt)
				if !ok {
					if declaration, ok := node.(*ast.DeclStmt); ok {
						recordSignedValueDeclarations(declaration, integerValues)
					}
					return true
				}
				if assignment.Tok == token.DEFINE || assignment.Tok == token.ASSIGN {
					for index, right := range assignment.Rhs {
						if index >= len(assignment.Lhs) {
							continue
						}
						name, named := assignment.Lhs[index].(*ast.Ident)
						if !named {
							continue
						}
						if isMakeMapOfInteger(right) {
							integerMaps[name.Name] = true
						}
						if isMakeSliceOfInteger(right) {
							integerSlices[name.Name] = true
						}
						if signedValueExpression(right, integerValues, integerSlices) {
							integerValues[name.Name] = true
						}
					}
				}
				if !hasBounds {
					for _, right := range assignment.Rhs {
						binary, ok := right.(*ast.BinaryExpr)
						if !ok || (binary.Op != token.ADD && binary.Op != token.SUB &&
							binary.Op != token.MUL) {
							continue
						}
						if !signedValueExpression(binary.X, integerValues, integerSlices) ||
							!signedValueExpression(binary.Y, integerValues, integerSlices) {
							continue
						}
						hazards = append(hazards, arithmeticHazard{
							File: file, Line: fileSet.Position(binary.OpPos).Line,
							Function: function.Name.Name,
							Detail:   "signed-integer binary arithmetic has no visible overflow classification",
						})
					}
				}
				if assignment.Tok != token.ADD_ASSIGN && assignment.Tok != token.SUB_ASSIGN {
					return true
				}
				unsafeShape := false
				for _, left := range assignment.Lhs {
					if indexed, ok := left.(*ast.IndexExpr); ok {
						if base, ok := indexed.X.(*ast.Ident); ok &&
							(integerMaps[base.Name] || integerSlices[base.Name]) {
							unsafeShape = true
						}
					}
				}
				for _, right := range assignment.Rhs {
					if selector, ok := right.(*ast.SelectorExpr); ok && integerFields[selector.Sel.Name] {
						unsafeShape = true
					}
				}
				// Suppressed by the same explicit-bounds evidence as the plain
				// binary rule above. Reported unconditionally, this shape was
				// unsatisfiable: the instruction says "check bounds before
				// arithmetic occurs", a model that added exactly that guard
				// around its `m[k] += x.Field` was re-flagged at the same line
				// every round, and the debt could never shrink.
				if unsafeShape && !hasBounds {
					hazards = append(hazards, arithmeticHazard{
						File: file, Line: fileSet.Position(assignment.Pos()).Line,
						Function: function.Name.Name,
						Detail:   "compound signed-integer arithmetic has no visible overflow classification",
					})
				}
				return true
			})
			hazards = append(hazards,
				invalidSignedMultiplicationGuards(fileSet, file, tree, function)...)
		}
	}
	sort.Slice(hazards, func(i, j int) bool {
		if hazards[i].File != hazards[j].File {
			return hazards[i].File < hazards[j].File
		}
		return hazards[i].Line < hazards[j].Line
	})
	return hazards, nil
}

// invalidSignedMultiplicationGuards recognizes a tempting but false signed
// overflow check. For signed a*b, comparing a with MaxInt/b and MinInt/b
// without first partitioning b by sign rejects ordinary values when b is
// negative (for example -2 * -3). Merely mentioning numeric bounds is not a
// proof that the guard is correct.
//
// This is intentionally narrow: both signed operands, the raw bound/divisor
// pattern, and the absence of a sign partition on that divisor must all be
// visible. Other checked-multiply implementations remain outside this rule
// rather than being guessed wrong.
func invalidSignedMultiplicationGuards(
	fileSet *token.FileSet,
	file string,
	tree *ast.File,
	function *ast.FuncDecl,
) []arithmeticHazard {
	imports := importMap(tree)
	var hazards []arithmeticHazard
	ast.Inspect(function.Body, func(node ast.Node) bool {
		literal, ok := node.(*ast.FuncLit)
		if !ok || literal.Body == nil {
			return true
		}
		signed := signedFieldListNames(literal.Type.Params)
		if len(signed) < 2 {
			return true
		}
		ast.Inspect(literal.Body, func(inner ast.Node) bool {
			binary, ok := inner.(*ast.BinaryExpr)
			if !ok || binary.Op != token.MUL {
				return true
			}
			left, leftOK := binary.X.(*ast.Ident)
			right, rightOK := binary.Y.(*ast.Ident)
			if !leftOK || !rightOK || !signed[left.Name] || !signed[right.Name] {
				return true
			}
			for _, divisor := range []string{left.Name, right.Name} {
				if rawSignedDivisionBounds(literal.Body, imports, divisor) &&
					!hasSignPartition(literal.Body, divisor) {
					hazards = append(hazards, arithmeticHazard{
						File: file, Line: fileSet.Position(binary.OpPos).Line,
						Function: function.Name.Name,
						Detail:   "signed multiplication uses raw MaxInt/MinInt division bounds without partitioning the divisor by sign",
					})
					break
				}
			}
			return true
		})
		return false
	})
	return hazards
}

func signedFieldListNames(fields *ast.FieldList) map[string]bool {
	result := map[string]bool{}
	if fields == nil {
		return result
	}
	for _, field := range fields.List {
		identifier, ok := field.Type.(*ast.Ident)
		if !ok || !signedIntegerType(identifier.Name) {
			continue
		}
		for _, name := range field.Names {
			result[name.Name] = true
		}
	}
	return result
}

func rawSignedDivisionBounds(body *ast.BlockStmt, imports map[string]string, divisor string) bool {
	foundMax, foundMin := false, false
	ast.Inspect(body, func(node ast.Node) bool {
		binary, ok := node.(*ast.BinaryExpr)
		if !ok || binary.Op != token.QUO {
			return true
		}
		denominator, ok := binary.Y.(*ast.Ident)
		if !ok || denominator.Name != divisor {
			return true
		}
		selector, ok := binary.X.(*ast.SelectorExpr)
		if !ok {
			return true
		}
		base, ok := selector.X.(*ast.Ident)
		if !ok || imports[base.Name] != "math" {
			return true
		}
		foundMax = foundMax || strings.HasPrefix(selector.Sel.Name, "MaxInt")
		foundMin = foundMin || strings.HasPrefix(selector.Sel.Name, "MinInt")
		return true
	})
	return foundMax && foundMin
}

func hasSignPartition(body *ast.BlockStmt, name string) bool {
	found := false
	ast.Inspect(body, func(node ast.Node) bool {
		binary, ok := node.(*ast.BinaryExpr)
		if !ok || (binary.Op != token.LSS && binary.Op != token.GTR &&
			binary.Op != token.LEQ && binary.Op != token.GEQ) {
			return true
		}
		if (identName(binary.X) == name && isIntegerZero(binary.Y)) ||
			(identName(binary.Y) == name && isIntegerZero(binary.X)) {
			found = true
			return false
		}
		return true
	})
	return found
}

func identName(expression ast.Expr) string {
	identifier, _ := expression.(*ast.Ident)
	if identifier == nil {
		return ""
	}
	return identifier.Name
}

func isIntegerZero(expression ast.Expr) bool {
	literal, ok := expression.(*ast.BasicLit)
	return ok && literal.Kind == token.INT && literal.Value == "0"
}

func signedParameterNames(function *ast.FuncDecl) map[string]bool {
	result := map[string]bool{}
	if function.Type.Params == nil {
		return result
	}
	for _, field := range function.Type.Params.List {
		identifier, ok := field.Type.(*ast.Ident)
		if !ok || !signedIntegerType(identifier.Name) {
			continue
		}
		for _, name := range field.Names {
			result[name.Name] = true
		}
	}
	return result
}

func recordSignedValueDeclarations(statement *ast.DeclStmt, values map[string]bool) {
	declaration, ok := statement.Decl.(*ast.GenDecl)
	if !ok || declaration.Tok != token.VAR {
		return
	}
	for _, raw := range declaration.Specs {
		specification, ok := raw.(*ast.ValueSpec)
		if !ok {
			continue
		}
		identifier, ok := specification.Type.(*ast.Ident)
		if !ok || !signedIntegerType(identifier.Name) {
			continue
		}
		for _, name := range specification.Names {
			values[name.Name] = true
		}
	}
}

func isMakeSliceOfInteger(expression ast.Expr) bool {
	call, ok := expression.(*ast.CallExpr)
	if !ok {
		return false
	}
	name, ok := call.Fun.(*ast.Ident)
	if !ok || name.Name != "make" || len(call.Args) == 0 {
		return false
	}
	slice, ok := call.Args[0].(*ast.ArrayType)
	if !ok || slice.Len != nil {
		return false
	}
	element, ok := slice.Elt.(*ast.Ident)
	return ok && signedIntegerType(element.Name)
}

func signedValueExpression(
	expression ast.Expr,
	values map[string]bool,
	slices map[string]bool,
) bool {
	switch value := expression.(type) {
	case *ast.Ident:
		return values[value.Name]
	case *ast.IndexExpr:
		base, ok := value.X.(*ast.Ident)
		return ok && slices[base.Name]
	case *ast.ParenExpr:
		return signedValueExpression(value.X, values, slices)
	}
	return false
}

func hasExplicitIntegerBounds(function *ast.FuncDecl, file *ast.File) bool {
	imports := importMap(file)
	found := false
	ast.Inspect(function.Body, func(node ast.Node) bool {
		selector, ok := node.(*ast.SelectorExpr)
		if !ok {
			return true
		}
		base, ok := selector.X.(*ast.Ident)
		if !ok || imports[base.Name] != "math" {
			return true
		}
		if strings.HasPrefix(selector.Sel.Name, "MaxInt") ||
			strings.HasPrefix(selector.Sel.Name, "MinInt") {
			found = true
			return false
		}
		return true
	})
	return found
}

func isMakeMapOfInteger(expression ast.Expr) bool {
	call, ok := expression.(*ast.CallExpr)
	if !ok {
		return false
	}
	name, ok := call.Fun.(*ast.Ident)
	if !ok || name.Name != "make" || len(call.Args) == 0 {
		return false
	}
	mapType, ok := call.Args[0].(*ast.MapType)
	if !ok {
		return false
	}
	value, ok := mapType.Value.(*ast.Ident)
	return ok && signedIntegerType(value.Name)
}

func signedIntegerType(name string) bool {
	switch name {
	case "int", "int8", "int16", "int32", "int64":
		return true
	default:
		return false
	}
}

func arithmeticSafetyInstruction(hazards []arithmeticHazard, testsPassed bool) string {
	var lines []string
	for _, hazard := range hazards {
		lines = append(lines, fmt.Sprintf("  %s:%d %s in %s", hazard.File, hazard.Line, hazard.Detail, hazard.Function))
	}
	return validationPreamble(testsPassed) +
		"the implementation has arithmetic whose domain and failure behavior are not safe:\n\n" +
		strings.Join(lines, "\n") +
		"\n\nUse an explicit-width numeric domain appropriate to the requirement and check bounds before arithmetic occurs. Return a classified error rather than allowing wraparound. Add boundary tests for the largest and smallest accepted values and for the first rejected overflow; preserve all accepted-output semantics."
}
