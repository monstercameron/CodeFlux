// Package coordinator: following an injected capability to the concrete thing
// the program actually binds to it.
//
// WHAT THE GLOBAL-INVARIANTS REPORT MISSED. primitiveProcessCapabilities is
// per-function and syntactic: it reports stdout.write when it sees a write
// whose argument is literally os.Stdout, in that function's own body. Ladder
// rung 14 produced a program that writes every line of its output to standard
// out, and the report did not say so. Here is why, in the program's own shape:
//
//	func main() {
//	        run(listener, http.DefaultClient, os.Stdout)   // os.Stdout, but the
//	}                                                      // call is not a write
//
//	func run(l net.Listener, c requestDoer, output io.Writer) error {
//	        writeProbe(output, status, body)               // passes it on
//	}
//
//	func writeProbe(output io.Writer, ...) error {
//	        output.Write([]byte(line))                     // a write, but through
//	}                                                      // a parameter
//
// Every step is invisible to a per-function scan. main names os.Stdout but does
// not write; writeProbe writes but does not name os.Stdout; run does neither.
// The capability is real, it is exercised on every run, and the report said the
// program's primitive capabilities were process.exit and network access.
//
// That is the wrong direction of error for a report whose entire job is to tell
// a reviewer what the program can reach. Under-reporting reads as a narrower
// program than the one that was written, and dependency injection -- which this
// project actively pushes runs toward, because it is what makes error branches
// testable -- is exactly what erases the evidence.
//
// HOW IT IS RESOLVED. Two passes over the produced package.
//
//  1. Which parameters are USED as a capability. Seeded from direct use --
//     `p.Write(...)`, `fmt.Fprintf(p, ...)`, `io.ReadAll(p)` -- then propagated
//     to a fixpoint: a parameter passed onward into a parameter already known
//     to be used is itself used. This is what carries `output` through run into
//     writeProbe.
//
//  2. What each call site BINDS to those parameters. When the argument in that
//     position is os.Stdout, the program writes to standard out, wherever the
//     write is physically written.
//
// SYNTACTIC AND INTRAPACKAGE ON PURPOSE. No type checking, no cross-package
// resolution, no aliasing analysis. It resolves the shape Go programs are
// actually written in and stops. The consequence is that it can MISS a binding
// -- through an interface value stored in a struct, say -- and the failure
// direction matters: a missed binding leaves the report exactly as accurate as
// it was before this existed, while a fabricated one would put a capability on
// a program that does not have it. Nothing here reports a capability without a
// syntactic path from a concrete process stream to a use.
package coordinator

import (
	"go/ast"
	"sort"
)

// capabilityUseKind is how a parameter is used: as something written to, or
// something read from. The distinction is kept because stdout.write and
// stdin.read are different capabilities and a writer bound to os.Stdin would
// be a defect rather than a capability.
type capabilityUseKind string

const (
	capabilityUsedForWrite capabilityUseKind = "write"
	capabilityUsedForRead  capabilityUseKind = "read"
)

// propagatedCapabilityBinding is one resolved program-level fact: this
// concrete value reaches this parameter, and that parameter is used this way.
type propagatedCapabilityBinding struct {
	// Concrete is the expression the caller supplied, rendered as written --
	// "os.Stdout", "http.DefaultClient", "listener".
	Concrete string
	// Function and Parameter name where it lands, so a reader can follow the
	// claim back to the source rather than taking it on trust.
	Function  string
	Parameter string
	Use       capabilityUseKind
	// Capability is the primitive this resolves to, in the vocabulary
	// primitiveProcessCapabilities already uses, or empty when the bound value
	// is not a process stream.
	Capability string
}

// parameterPosition identifies one parameter of one function in the package.
type parameterPosition struct {
	Function string
	Index    int
}

// resolveProcessStreamCapabilities finds every primitive process capability the
// program reaches through an injected parameter.
//
// files is the parsed produced package, keyed by path, with each file's import
// map, because a selector's meaning depends on what that file imported and a
// package-level guess would call any `os.Stdout`-shaped selector stdout.
func resolveProcessStreamCapabilities(
	files map[string]*ast.File,
	imports map[string]map[string]string,
) []propagatedCapabilityBinding {
	uses := parameterCapabilityUses(files, imports)
	if len(uses) == 0 {
		return nil
	}
	names := functionParameterNames(files)

	var resolved []propagatedCapabilityBinding
	seen := map[string]bool{}
	for path, file := range files {
		fileImports := imports[path]
		ast.Inspect(file, func(node ast.Node) bool {
			call, ok := node.(*ast.CallExpr)
			if !ok {
				return true
			}
			callee, ok := call.Fun.(*ast.Ident)
			if !ok {
				return true
			}
			for index, argument := range call.Args {
				use, used := uses[parameterPosition{Function: callee.Name, Index: index}]
				if !used {
					continue
				}
				capability, concrete := processStreamCapability(argument, fileImports, use)
				if capability == "" {
					continue
				}
				binding := propagatedCapabilityBinding{
					Concrete: concrete, Function: callee.Name,
					Parameter: parameterNameAt(names, callee.Name, index),
					Use:       use, Capability: capability,
				}
				key := binding.Capability + "\x00" + binding.Function + "\x00" +
					binding.Parameter + "\x00" + binding.Concrete
				if seen[key] {
					continue
				}
				seen[key] = true
				resolved = append(resolved, binding)
			}
			return true
		})
	}
	sort.Slice(resolved, func(i, j int) bool {
		if resolved[i].Capability != resolved[j].Capability {
			return resolved[i].Capability < resolved[j].Capability
		}
		return resolved[i].Function < resolved[j].Function
	})
	return resolved
}

// processStreamCapability maps a concrete argument to the primitive it is,
// checked against how the receiving parameter is used.
//
// The use has to agree. os.Stdout arriving at a parameter the callee reads
// from is not a stdout.write, and reporting it as one would be inventing a
// capability out of a mismatch that is more likely a bug in the program.
func processStreamCapability(
	argument ast.Expr,
	imports map[string]string,
	use capabilityUseKind,
) (capability string, concrete string) {
	selector, ok := argument.(*ast.SelectorExpr)
	if !ok {
		return "", ""
	}
	base, ok := selector.X.(*ast.Ident)
	if !ok || imports[base.Name] != "os" {
		return "", ""
	}
	rendered := base.Name + "." + selector.Sel.Name
	switch {
	case selector.Sel.Name == "Stdout" && use == capabilityUsedForWrite:
		return "stdout.write", rendered
	case selector.Sel.Name == "Stderr" && use == capabilityUsedForWrite:
		return "stderr.write", rendered
	case selector.Sel.Name == "Stdin" && use == capabilityUsedForRead:
		return "stdin.read", rendered
	}
	return "", ""
}

// parameterCapabilityUses computes, to a fixpoint, which parameters of which
// functions are used as a stream.
//
// The fixpoint is the part that matters. Seeding alone finds writeProbe's
// `output`; it takes propagation to learn that run's `output` is the same
// capability because run hands it to writeProbe, and another round to learn it
// about anything that hands a value to run.
func parameterCapabilityUses(
	files map[string]*ast.File,
	imports map[string]map[string]string,
) map[parameterPosition]capabilityUseKind {
	uses := map[parameterPosition]capabilityUseKind{}
	for path, file := range files {
		fileImports := imports[path]
		for _, declaration := range file.Decls {
			function, ok := declaration.(*ast.FuncDecl)
			if !ok || function.Body == nil {
				continue
			}
			for index, name := range parameterNamesOf(function) {
				if name == "" || name == "_" {
					continue
				}
				if use := directParameterUse(function, name, fileImports); use != "" {
					uses[parameterPosition{Function: function.Name.Name, Index: index}] = use
				}
			}
		}
	}

	// Bounded by the number of parameters: each round can only ever add, and
	// there are finitely many positions. The cap is belt and braces against a
	// future change that could make a round remove something.
	for round := 0; round < len(uses)+len(files)+8; round++ {
		changed := false
		for _, file := range files {
			for _, declaration := range file.Decls {
				function, ok := declaration.(*ast.FuncDecl)
				if !ok || function.Body == nil {
					continue
				}
				parameterIndex := map[string]int{}
				for index, name := range parameterNamesOf(function) {
					if name != "" && name != "_" {
						parameterIndex[name] = index
					}
				}
				if len(parameterIndex) == 0 {
					continue
				}
				ast.Inspect(function.Body, func(node ast.Node) bool {
					call, ok := node.(*ast.CallExpr)
					if !ok {
						return true
					}
					callee, ok := call.Fun.(*ast.Ident)
					if !ok {
						return true
					}
					for index, argument := range call.Args {
						forwarded, ok := argument.(*ast.Ident)
						if !ok {
							continue
						}
						position, isParameter := parameterIndex[forwarded.Name]
						if !isParameter {
							continue
						}
						use, used := uses[parameterPosition{Function: callee.Name, Index: index}]
						if !used {
							continue
						}
						here := parameterPosition{Function: function.Name.Name, Index: position}
						if _, already := uses[here]; already {
							continue
						}
						uses[here] = use
						changed = true
					}
					return true
				})
			}
		}
		if !changed {
			break
		}
	}
	return uses
}

// directParameterUse reports how a function's body uses one parameter, without
// following it into other functions.
func directParameterUse(
	function *ast.FuncDecl,
	name string,
	imports map[string]string,
) capabilityUseKind {
	var found capabilityUseKind
	ast.Inspect(function.Body, func(node ast.Node) bool {
		call, ok := node.(*ast.CallExpr)
		if !ok {
			return true
		}
		selector, ok := call.Fun.(*ast.SelectorExpr)
		if !ok {
			return true
		}
		// A method called ON the parameter: `output.Write(...)`.
		if receiver, ok := selector.X.(*ast.Ident); ok && receiver.Name == name {
			switch selector.Sel.Name {
			case "Write", "WriteString", "WriteByte", "WriteRune", "Print",
				"Printf", "Println":
				found = capabilityUsedForWrite
			case "Read", "ReadString", "ReadByte", "ReadRune", "ReadAll", "Scan":
				found = capabilityUsedForRead
			}
			return true
		}
		// The parameter passed as the stream argument of a stdlib stream call:
		// `fmt.Fprintf(output, ...)`, `io.ReadAll(input)`. streamCallMode is the
		// same classifier primitiveProcessCapabilities uses, so the two stages
		// cannot disagree about what counts as a write.
		mode := streamCallMode(call.Fun, imports)
		if mode == "" {
			return true
		}
		for _, argument := range call.Args {
			identifier, ok := argument.(*ast.Ident)
			if !ok || identifier.Name != name {
				continue
			}
			switch mode {
			case "write":
				found = capabilityUsedForWrite
			case "read":
				found = capabilityUsedForRead
			}
		}
		return true
	})
	return found
}

// parameterNamesOf flattens a signature into one name per positional argument,
// so `func f(a, b io.Writer, c int)` yields three positions rather than two
// fields. Getting this wrong would bind arguments to the wrong parameters.
func parameterNamesOf(function *ast.FuncDecl) []string {
	if function == nil || function.Type == nil || function.Type.Params == nil {
		return nil
	}
	var names []string
	for _, field := range function.Type.Params.List {
		if len(field.Names) == 0 {
			names = append(names, "")
			continue
		}
		for _, name := range field.Names {
			names = append(names, name.Name)
		}
	}
	return names
}

// functionParameterNames indexes every function's parameter names by function
// name, for rendering a binding a reader can follow.
func functionParameterNames(files map[string]*ast.File) map[string][]string {
	names := map[string][]string{}
	for _, file := range files {
		for _, declaration := range file.Decls {
			function, ok := declaration.(*ast.FuncDecl)
			if !ok || function.Name == nil {
				continue
			}
			names[function.Name.Name] = parameterNamesOf(function)
		}
	}
	return names
}

// parameterNameAt renders the parameter's name, or its position when the
// signature did not name it.
func parameterNameAt(names map[string][]string, function string, index int) string {
	list := names[function]
	if index < len(list) && list[index] != "" {
		return list[index]
	}
	return "parameter " + itoaClosure(index+1)
}

// describePropagatedCapabilities renders the resolution for stage evidence.
//
// It names the concrete value and where it lands, because "stdout.write" on
// its own invites the reader to look for a write to os.Stdout that is not
// there -- the whole point is that the write is somewhere else.
func describePropagatedCapabilities(bindings []propagatedCapabilityBinding) []string {
	if len(bindings) == 0 {
		return nil
	}
	described := make([]string, 0, len(bindings))
	for _, binding := range bindings {
		described = append(described, binding.Capability+": "+binding.Concrete+
			" is bound to "+binding.Function+"'s "+binding.Parameter+
			", which the program "+string(binding.Use)+"s through")
	}
	return described
}
