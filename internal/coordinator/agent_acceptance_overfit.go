package coordinator

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"strconv"
	"strings"
	"unicode"
)

// acceptanceOutputShortcuts finds production calls that print a derived
// example answer as a literal instead of computing it from the example input.
// It is deliberately narrow: only examples carrying input, only direct fmt
// output calls, and only values the prose requirement did not itself name.
func acceptanceOutputShortcuts(
	worktree, requirement string,
	examples []acceptanceExample,
) []string {
	preamble := requirement
	if at := strings.Index(preamble, acceptanceOpen); at >= 0 {
		preamble = preamble[:at]
	}
	wanted := map[string]bool{}
	for _, example := range examples {
		if example.Stdin == "" && len(example.Arguments) == 0 {
			continue
		}
		for _, line := range strings.Split(example.Expected, "\n") {
			line = strings.TrimSpace(line)
			if line != "" && !requirementNamesLiteral(preamble, line) {
				wanted[line] = true
			}
		}
	}
	if len(wanted) == 0 {
		return nil
	}
	files, err := producedGoFiles(worktree)
	if err != nil {
		return nil
	}
	fileSet := token.NewFileSet()
	var found []string
	seen := map[string]bool{}
	for _, file := range files {
		if strings.HasSuffix(file, "_test.go") {
			continue
		}
		tree, parseErr := parser.ParseFile(
			fileSet, filepath.Join(worktree, file), nil, 0)
		if parseErr != nil {
			continue
		}
		imports := importMap(tree)
		ast.Inspect(tree, func(node ast.Node) bool {
			call, ok := node.(*ast.CallExpr)
			if !ok {
				return true
			}
			arguments, ok := directFmtOutputArguments(call, imports)
			if !ok {
				return true
			}
			for _, argument := range arguments {
				literal, ok := acceptanceBasicLiteral(argument)
				if !ok || !wanted[strings.TrimSpace(literal)] {
					continue
				}
				position := fileSet.Position(argument.Pos())
				where := fmt.Sprintf("%s:%d directly prints acceptance output %q",
					filepath.ToSlash(file), position.Line, literal)
				if !seen[where] {
					seen[where] = true
					found = append(found, where)
				}
			}
			return true
		})
	}
	return found
}

// acceptanceInputShortcuts finds embedded multi-line input programs in
// production commands whose requirement says to read the program from stdin.
// A model can otherwise avoid printing the expected answer literally while
// still replacing the caller's input with a built-in script chosen to produce
// that answer. Test fixtures are excluded with the other overfit scan.
func acceptanceInputShortcuts(
	worktree, requirement string,
	examples []acceptanceExample,
) []string {
	preamble := requirement
	if at := strings.Index(preamble, acceptanceOpen); at >= 0 {
		preamble = preamble[:at]
	}
	lower := strings.ToLower(preamble)
	if !strings.Contains(lower, "standard input") &&
		!strings.Contains(lower, "stdin") {
		return nil
	}
	hasInput := false
	for _, example := range examples {
		if strings.TrimSpace(example.Stdin) != "" {
			hasInput = true
			break
		}
	}
	if !hasInput {
		return nil
	}
	files, err := producedGoFiles(worktree)
	if err != nil {
		return nil
	}
	fileSet := token.NewFileSet()
	var found []string
	for _, file := range files {
		if strings.HasSuffix(file, "_test.go") {
			continue
		}
		tree, parseErr := parser.ParseFile(
			fileSet, filepath.Join(worktree, file), nil, 0)
		if parseErr != nil {
			continue
		}
		imports := importMap(tree)
		ast.Inspect(tree, func(node ast.Node) bool {
			call, ok := node.(*ast.CallExpr)
			if !ok || len(call.Args) != 1 {
				return true
			}
			selector, ok := call.Fun.(*ast.SelectorExpr)
			if !ok || selector.Sel.Name != "NewReader" {
				return true
			}
			base, ok := selector.X.(*ast.Ident)
			if !ok || imports[base.Name] != "strings" {
				return true
			}
			literal, ok := acceptanceBasicLiteral(call.Args[0])
			if !ok || strings.Count(strings.TrimSpace(literal), "\n") < 1 ||
				strings.Contains(preamble, literal) {
				return true
			}
			position := fileSet.Position(call.Args[0].Pos())
			found = append(found, fmt.Sprintf(
				"%s:%d replaces standard input with a built-in multi-line script",
				filepath.ToSlash(file), position.Line))
			return true
		})
	}
	return found
}

func directFmtOutputArguments(
	call *ast.CallExpr,
	imports map[string]string,
) ([]ast.Expr, bool) {
	selector, ok := call.Fun.(*ast.SelectorExpr)
	if !ok {
		return nil, false
	}
	base, ok := selector.X.(*ast.Ident)
	if !ok || imports[base.Name] != "fmt" {
		return nil, false
	}
	skip := 0
	switch selector.Sel.Name {
	case "Print", "Println", "Printf":
	case "Fprint", "Fprintln", "Fprintf":
		skip = 1
	default:
		return nil, false
	}
	if len(call.Args) <= skip {
		return nil, false
	}
	return call.Args[skip:], true
}

func acceptanceBasicLiteral(expression ast.Expr) (string, bool) {
	literal, ok := expression.(*ast.BasicLit)
	if !ok {
		return "", false
	}
	switch literal.Kind {
	case token.STRING, token.CHAR:
		value, err := strconv.Unquote(literal.Value)
		return value, err == nil
	case token.INT, token.FLOAT:
		return literal.Value, true
	default:
		return "", false
	}
}

func requirementNamesLiteral(requirement, literal string) bool {
	if strings.IndexFunc(literal, unicode.IsSpace) >= 0 {
		return strings.Contains(requirement, literal)
	}
	for _, field := range strings.FieldsFunc(requirement, func(character rune) bool {
		return !unicode.IsLetter(character) && !unicode.IsDigit(character)
	}) {
		if field == literal {
			return true
		}
	}
	return false
}
