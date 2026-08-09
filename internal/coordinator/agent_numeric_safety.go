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
// compound addition/subtraction into an integer-valued map, or compound
// arithmetic fed by an integer struct field. Checked arithmetic normally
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
						if base, ok := indexed.X.(*ast.Ident); ok && integerMaps[base.Name] {
							unsafeShape = true
						}
					}
				}
				for _, right := range assignment.Rhs {
					if selector, ok := right.(*ast.SelectorExpr); ok && integerFields[selector.Sel.Name] {
						unsafeShape = true
					}
				}
				if unsafeShape {
					hazards = append(hazards, arithmeticHazard{
						File: file, Line: fileSet.Position(assignment.Pos()).Line,
						Function: function.Name.Name,
						Detail:   "compound signed-integer arithmetic has no visible overflow classification",
					})
				}
				return true
			})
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
