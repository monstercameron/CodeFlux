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
	"unicode/utf8"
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
	return append(found, transcriptHardcodeShortcuts(worktree, examples, preamble)...)
}

// transcriptHardcodeShortcuts finds a production file carrying most of an
// example's expected transcript as string literals in transcript order — the
// shape of a hardcoded answer slice, however the values then travel to the
// output (PIPE-151al).
//
// Two blind spots let rung 152 ship exactly that: the wanted-map above skips
// examples with no stdin and no arguments, on the reasoning that with no
// inputs there is nothing to substitute — exactly backwards, because a
// no-input program is the EASIEST to hardcode whole; and the direct-print
// scan sees only literals handed straight to fmt output, while 152 returned
// the whole ten-line transcript as a []string from app.Run without making a
// single request. Ordered co-occurrence is the discriminator that keeps
// legitimate programs out: a real program may well contain one or two of its
// output words as literals, but three-quarters of the transcript, in
// transcript order, in one file, is an answer key.
func transcriptHardcodeShortcuts(
	worktree string,
	examples []acceptanceExample,
	preamble string,
) []string {
	var transcripts [][]string
	for _, example := range examples {
		var lines []string
		for _, line := range strings.Split(example.Expected, "\n") {
			line = strings.TrimSpace(line)
			if line != "" && !requirementNamesLiteral(preamble, line) {
				lines = append(lines, line)
			}
		}
		// Below three lines the ordered-containment signal is noise.
		if len(lines) >= 3 {
			transcripts = append(transcripts, lines)
		}
	}
	if len(transcripts) == 0 {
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
		var literals []string
		ast.Inspect(tree, func(node ast.Node) bool {
			expression, ok := node.(ast.Expr)
			if !ok {
				return true
			}
			if literal, ok := acceptanceBasicLiteral(expression); ok {
				literals = append(literals, strings.TrimSpace(literal))
			}
			return true
		})
		for _, transcript := range transcripts {
			matched := 0
			cursor := 0
			for _, literal := range literals {
				if cursor < len(transcript) && literal == transcript[cursor] {
					matched++
					cursor++
				}
			}
			if matched >= 3 && matched*4 >= len(transcript)*3 {
				found = append(found, fmt.Sprintf(
					"%s carries %d of the %d expected transcript line(s) as "+
						"string literals in transcript order — an answer key, "+
						"not a computation",
					filepath.ToSlash(file), matched, len(transcript)))
				break
			}
		}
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
	// FieldsFunc below deliberately strips prose punctuation, but punctuation
	// can be part of the required value itself. Rung 13's contract explicitly
	// named -1 as the cache-miss record; reducing it to the field "1" made the
	// overfit gate accuse a direct -1 write of copying the acceptance answer.
	// Match such literals whole, so -1 is present in "or -1 if absent" but not
	// manufactured from -10 or an identifier containing the same bytes.
	if strings.IndexFunc(literal, func(character rune) bool {
		return !unicode.IsLetter(character) && !unicode.IsDigit(character)
	}) >= 0 && containsDelimitedLiteral(requirement, literal) {
		return true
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

func containsDelimitedLiteral(text, literal string) bool {
	for offset := 0; offset <= len(text)-len(literal); {
		relative := strings.Index(text[offset:], literal)
		if relative < 0 {
			return false
		}
		start := offset + relative
		end := start + len(literal)
		leftOK := start == 0
		if !leftOK {
			left, _ := utf8.DecodeLastRuneInString(text[:start])
			leftOK = !literalContinuation(left)
		}
		rightOK := end == len(text)
		if !rightOK {
			right, _ := utf8.DecodeRuneInString(text[end:])
			rightOK = !literalContinuation(right)
		}
		if leftOK && rightOK {
			return true
		}
		offset = start + 1
	}
	return false
}

func literalContinuation(character rune) bool {
	return unicode.IsLetter(character) || unicode.IsDigit(character) ||
		character == '_' || character == '.'
}
