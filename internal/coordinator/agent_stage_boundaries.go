package coordinator

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"strings"
)

// decodingBoundaryPrefixes name functions that turn input into structure.
//
// The list is declared rather than inferred so the rule can be argued with. A
// boundary is where untrusted bytes become a value the rest of the program
// trusts, and those are the places fuzzing is for.
var decodingBoundaryPrefixes = []string{
	"Parse", "Decode", "Unmarshal", "Scan", "Read", "Load", "FromBytes",
	"FromString", "FromJSON",
}

// decodingBoundaries enumerates the produced functions that decode input
// (PIPE-014).
//
// A function counts when either signal holds:
//
//   - its name begins with a decoding verb; or
//   - it takes a string or []byte and returns an error alongside its value,
//     which is the shape of "turn this input into a value, or say why not".
//
// Both are readings of the signature rather than proof that a function parses
// anything. That is deliberate: the enumeration decides whether the absence of
// fuzzing is a gap or a non-question, and over-reporting a boundary asks for a
// fuzz target that may not be needed, while under-reporting hides a missing
// one. The first is a nuisance and the second is the defect.
func decodingBoundaries(worktree string) ([]string, error) {
	files, err := producedGoFiles(worktree)
	if err != nil {
		return nil, err
	}
	fileSet := token.NewFileSet()
	var boundaries []string
	for _, file := range files {
		if strings.HasSuffix(file, "_test.go") {
			continue
		}
		tree, parseErr := parser.ParseFile(
			fileSet, filepath.Join(worktree, file), nil, parser.SkipObjectResolution)
		if parseErr != nil {
			continue
		}
		imports := importMap(tree)
		for _, declaration := range tree.Decls {
			function, isFunction := declaration.(*ast.FuncDecl)
			if !isFunction || function.Name == nil {
				continue
			}
			if isDecodingBoundary(function, imports) {
				boundaries = append(boundaries, function.Name.Name)
			}
		}
	}
	return boundaries, nil
}

// isDecodingBoundary applies the two signals to one declaration.
func isDecodingBoundary(function *ast.FuncDecl, imports map[string]string) bool {
	name := strings.ToLower(function.Name.Name)
	for _, prefix := range decodingBoundaryPrefixes {
		if strings.HasPrefix(name, strings.ToLower(prefix)) {
			return true
		}
	}
	// "Turn this input into a value, or say why not" needs the value. The rule
	// asked only for raw input and an error, so every func(string) error in a
	// program matched it: writing a file, printing a line, validating a flag.
	// Rung 159 was handed seven of those and told to write a fuzz target for
	// each, with nothing in any of them to decode — a demand no target anybody
	// could write would satisfy, which is a loop rather than the nuisance the
	// over-reporting was accepted as (PIPE-151x). A decoder that genuinely
	// returns error alone is still reached by the two remaining signals: its
	// name, or the decoder call in its body.
	if takesRawInput(function) && returnsError(function) &&
		producesValueBesidesError(function) {
		return true
	}
	// Names and raw byte/string signatures are useful signals, but decoding
	// through a capability is the stronger fact. In particular,
	// readEntries(io.Reader) hands the reader to json.NewDecoder and must not
	// disappear merely because its author used an unexported lower-case name.
	decoderPackages := map[string]bool{
		"encoding/csv": true, "encoding/gob": true, "encoding/json": true,
		"encoding/xml": true,
	}
	found := false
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
		// Scanner/token conversion is the ordinary CLI decoding boundary. It
		// must not disappear merely because the enclosing function is named run
		// and accepts an io.Reader rather than raw []byte/string.
		if (path == "bufio" && selector.Sel.Name == "NewScanner") ||
			(path == "strconv" && (selector.Sel.Name == "Atoi" ||
				strings.HasPrefix(selector.Sel.Name, "Parse"))) {
			found = true
			return false
		}
		if decoderPackages[path] && (strings.HasPrefix(selector.Sel.Name, "NewDecoder") ||
			strings.HasPrefix(selector.Sel.Name, "NewReader") ||
			strings.HasPrefix(selector.Sel.Name, "Unmarshal")) {
			found = true
			return false
		}
		return true
	})
	return found
}

// takesRawInput reports whether any parameter is a string or []byte.
func takesRawInput(function *ast.FuncDecl) bool {
	if function.Type == nil || function.Type.Params == nil {
		return false
	}
	for _, parameter := range function.Type.Params.List {
		switch typed := parameter.Type.(type) {
		case *ast.Ident:
			if typed.Name == "string" {
				return true
			}
		case *ast.ArrayType:
			if element, ok := typed.Elt.(*ast.Ident); ok && element.Name == "byte" {
				return true
			}
		}
	}
	return false
}

// producesValueBesidesError reports whether the function hands its caller
// something other than a failure, which is what makes it a decoder of its
// input rather than an action taken on it.
func producesValueBesidesError(function *ast.FuncDecl) bool {
	if function.Type == nil || function.Type.Results == nil {
		return false
	}
	for _, result := range function.Type.Results.List {
		identifier, isIdentifier := result.Type.(*ast.Ident)
		if !isIdentifier || identifier.Name != "error" {
			return true
		}
	}
	return false
}

// returnsError reports whether the function reports failure to its caller.
func returnsError(function *ast.FuncDecl) bool {
	if function.Type == nil || function.Type.Results == nil {
		return false
	}
	for _, result := range function.Type.Results.List {
		if identifier, ok := result.Type.(*ast.Ident); ok &&
			identifier.Name == "error" {
			return true
		}
	}
	return false
}
