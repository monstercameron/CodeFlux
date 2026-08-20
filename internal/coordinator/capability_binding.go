// Package coordinator: resolving a generic capability to what is actually
// bound to it (P2 capability-binding propagation).
//
// WHY THIS MATTERS FOR CONVERGENCE, measured on rung 145. The effect analysis
// records `io.Writer.emit` for a function taking an `io.Writer` -- true, and not
// enough to act on. What a run needs to know when a branch is uncovered is
// whether the capability behind it can be SUBSTITUTED:
//
//	injected     the value arrives as a parameter, so a test can pass a failing
//	             one and drive the branch
//	constructed  the value is built inside the function, so no caller can make
//	             it fail and the branch is not drivable as written
//
// Rung 145 ground eleven attempts down to six uncovered lines and then
// plateaued for five more. The lines were `server.Shutdown(...)`'s error branch
// and the `serveErr` channel branch, and `server` is constructed inside `run`.
// No test could reach them, so every attempt that tried was spending money on
// an impossible ask. The honest instruction is not "write a test" -- it is
// "inject the capability, then write a test" -- and nothing could say that
// because nothing knew where the capability came from.
//
// This also matters for the unreachable-proof P0: with comments no longer able
// to wave a branch away, "constructed, therefore not drivable" is the diagnosis
// that tells a run what to change instead.
package coordinator

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

// capabilityOrigin says where a value used as a capability came from.
type capabilityOrigin string

const (
	// capabilityInjected: the value is a parameter of the enclosing function,
	// so a caller -- including a test -- chooses it.
	capabilityInjected capabilityOrigin = "injected"
	// capabilityConstructed: the value is built inside the function, so no
	// caller can influence it.
	capabilityConstructed capabilityOrigin = "constructed"
	// capabilityPackageLevel: the value is a package-level identifier such as
	// os.Stdout, fixed for every caller.
	capabilityPackageLevel capabilityOrigin = "package-level"
)

// capabilityBinding is one value a function treats as a capability.
type capabilityBinding struct {
	// Name is the identifier the function uses.
	Name string
	// Origin says whether a caller can substitute it.
	Origin capabilityOrigin
	// Detail names what it was bound to, for a package-level or constructed
	// binding: "os.Stdout", "http.Server", and so on.
	Detail string
}

// Substitutable reports whether a test can supply a different value.
func (binding capabilityBinding) Substitutable() bool {
	return binding.Origin == capabilityInjected
}

// resolveCapabilityBindings classifies every value the function calls a method
// on, by where that value came from.
//
// Method calls specifically: a capability is something you USE, and using it in
// Go means calling through it. A value that is merely passed along is the
// callee's capability, not this function's.
func resolveCapabilityBindings(function *ast.FuncDecl) []capabilityBinding {
	if function == nil || function.Body == nil {
		return nil
	}
	parameters := map[string]bool{}
	if function.Type != nil && function.Type.Params != nil {
		for _, field := range function.Type.Params.List {
			for _, name := range field.Names {
				parameters[name.Name] = true
			}
		}
	}
	// Locally constructed values: `x := &http.Server{...}`, `x, err := net.Listen(...)`.
	constructed := map[string]string{}
	ast.Inspect(function.Body, func(node ast.Node) bool {
		assign, ok := node.(*ast.AssignStmt)
		if !ok {
			return true
		}
		for index, target := range assign.Lhs {
			identifier, ok := target.(*ast.Ident)
			if !ok || index >= len(assign.Rhs) {
				continue
			}
			if detail := describeConstruction(assign.Rhs[index]); detail != "" {
				constructed[identifier.Name] = detail
			}
		}
		return true
	})

	// Locals shadow packages. Without this a variable called `client` would be
	// read as a package qualifier and its branch wrongly exempted, which is the
	// direction that deletes a real obligation.
	locals := map[string]bool{}
	for name := range constructed {
		locals[name] = true
	}
	for name := range parameters {
		locals[name] = true
	}
	ast.Inspect(function.Body, func(node ast.Node) bool {
		if assign, ok := node.(*ast.AssignStmt); ok {
			for _, target := range assign.Lhs {
				if identifier, ok := target.(*ast.Ident); ok {
					locals[identifier.Name] = true
				}
			}
		}
		return true
	})

	seen := map[string]bool{}
	var bindings []capabilityBinding
	ast.Inspect(function.Body, func(node ast.Node) bool {
		call, ok := node.(*ast.CallExpr)
		if !ok {
			return true
		}
		selector, ok := call.Fun.(*ast.SelectorExpr)
		if !ok {
			return true
		}
		switch receiver := selector.X.(type) {
		case *ast.Ident:
			if seen[receiver.Name] {
				return true
			}
			switch {
			case parameters[receiver.Name]:
				seen[receiver.Name] = true
				bindings = append(bindings, capabilityBinding{
					Name: receiver.Name, Origin: capabilityInjected,
				})
			case constructed[receiver.Name] != "":
				seen[receiver.Name] = true
				bindings = append(bindings, capabilityBinding{
					Name: receiver.Name, Origin: capabilityConstructed,
					Detail: constructed[receiver.Name],
				})
			case isLikelyPackage(receiver.Name) && !locals[receiver.Name]:
				// `net.Listen(...)`, `fmt.Fprintf(...)`: a package function is
				// fixed for every caller, so a failure from it cannot be driven
				// either. Dropped when the nested-selector case was added, and
				// its absence is why rung 145's `net.Listen` error branch stayed
				// an obligation nothing could satisfy.
				seen[receiver.Name] = true
				bindings = append(bindings, capabilityBinding{
					Name: receiver.Name, Origin: capabilityPackageLevel,
					Detail: receiver.Name + "." + selector.Sel.Name,
				})
			}
		case *ast.SelectorExpr:
			// `os.Stdout.Write(...)`: the receiver is itself a qualified
			// identifier, so the capability is package-level and every caller
			// gets the same one.
			base, ok := receiver.X.(*ast.Ident)
			if !ok || !isLikelyPackage(base.Name) {
				return true
			}
			name := base.Name + "." + receiver.Sel.Name
			if seen[name] {
				return true
			}
			seen[name] = true
			bindings = append(bindings, capabilityBinding{
				Name: name, Origin: capabilityPackageLevel, Detail: name,
			})
		}
		return true
	})
	sort.Slice(bindings, func(i, j int) bool { return bindings[i].Name < bindings[j].Name })
	return bindings
}

// describeConstruction names what an expression builds, or returns empty when
// it does not build anything.
func describeConstruction(expression ast.Expr) string {
	switch value := expression.(type) {
	case *ast.UnaryExpr:
		return describeConstruction(value.X)
	case *ast.CompositeLit:
		if selector, ok := value.Type.(*ast.SelectorExpr); ok {
			if base, ok := selector.X.(*ast.Ident); ok {
				return base.Name + "." + selector.Sel.Name
			}
		}
		if identifier, ok := value.Type.(*ast.Ident); ok {
			return identifier.Name
		}
		return "composite literal"
	case *ast.CallExpr:
		if selector, ok := value.Fun.(*ast.SelectorExpr); ok {
			if base, ok := selector.X.(*ast.Ident); ok && isLikelyPackage(base.Name) {
				return base.Name + "." + selector.Sel.Name
			}
		}
	}
	return ""
}

// isLikelyPackage reports whether an identifier reads as a package qualifier.
//
// Lower-case and not shadowed by a local declaration. Approximate on purpose:
// the answer only decides how a diagnostic is worded, and a wrong guess here
// mislabels a hint rather than deleting an obligation.
func isLikelyPackage(name string) bool {
	return name != "" && strings.ToLower(name[:1]) == name[:1]
}

// describeUncoverableCapability explains why a branch cannot be driven, when
// the reason is that its capability is not injectable.
//
// Returns empty when every capability the function uses is substitutable, which
// means an uncovered branch there is an ordinary missing test rather than a
// structural obstacle -- and saying nothing is right, because a hint that fires
// on every function stops being read.
func describeUncoverableCapability(bindings []capabilityBinding) string {
	var fixed []string
	for _, binding := range bindings {
		if binding.Substitutable() {
			continue
		}
		description := binding.Name
		if binding.Detail != "" {
			description += " (" + binding.Detail + ")"
		}
		fixed = append(fixed, description)
	}
	if len(fixed) == 0 {
		return ""
	}
	return "a failure on " + strings.Join(fixed, ", ") + " cannot be driven by " +
		"any test as written, because the value is not a parameter: accept it as " +
		"a capability the caller supplies, then a test can pass one that fails"
}

// uncoverableCapabilityAdvice explains which UNCOVERED LINES sit behind a
// capability no test can substitute.
//
// TIED TO THE LINES, not to the file. The first version reported every
// non-parameter receiver anywhere in a file that had an uncovered line, and on
// rung 145 it produced "mux (http.NewServeMux) in newServer, response.Body in
// request" -- neither of which had anything to do with the uncovered branches.
// A hint that names the wrong value is worse than silence: it asks the model to
// restructure working code, and it spends an attempt doing it.
//
// So a capability is reported only when the method call THROUGH it sits on one
// of the uncovered lines, and only when that call can actually fail -- a call
// whose result is never tested for an error is not what is blocking coverage.
func uncoverableCapabilityAdvice(worktree string, uncovered []string) string {
	byFile := map[string]map[int]bool{}
	for _, entry := range uncovered {
		file, rawLine, found := strings.Cut(entry, ":")
		if !found {
			continue
		}
		line, err := strconv.Atoi(strings.TrimSpace(rawLine))
		if err != nil {
			continue
		}
		if byFile[file] == nil {
			byFile[file] = map[int]bool{}
		}
		byFile[file][line] = true
	}
	files := make([]string, 0, len(byFile))
	for file := range byFile {
		files = append(files, file)
	}
	sort.Strings(files)

	seen := map[string]bool{}
	var advice []string
	for _, file := range files {
		fileSet := token.NewFileSet()
		tree, err := parser.ParseFile(fileSet,
			filepath.Join(worktree, filepath.FromSlash(file)), nil, parser.ParseComments)
		if err != nil {
			continue
		}
		for _, declaration := range tree.Decls {
			function, ok := declaration.(*ast.FuncDecl)
			if !ok || function.Body == nil {
				continue
			}
			fixed := map[string]capabilityBinding{}
			for _, binding := range resolveCapabilityBindings(function) {
				if !binding.Substitutable() {
					fixed[binding.Name] = binding
				}
			}
			if len(fixed) == 0 {
				continue
			}
			ast.Inspect(function.Body, func(node ast.Node) bool {
				call, ok := node.(*ast.CallExpr)
				if !ok {
					return true
				}
				if !byFile[file][fileSet.Position(call.Pos()).Line] {
					return true
				}
				name := capabilityReceiverName(call)
				binding, blocked := fixed[name]
				if !blocked || seen[name] {
					return true
				}
				seen[name] = true
				description := binding.Name
				if binding.Detail != "" && binding.Detail != binding.Name {
					description += " (" + binding.Detail + ")"
				}
				advice = append(advice, description+" in "+function.Name.Name)
				return true
			})
		}
	}
	if len(advice) == 0 {
		return ""
	}
	sort.Strings(advice)
	return "Some of these lines sit behind a capability no test can substitute: " +
		strings.Join(advice, ", ") + ". A failure there cannot be driven as " +
		"written, so accept the value as a parameter the caller supplies and " +
		"then a test can pass one that fails."
}

// capabilityReceiverName names the value a call goes through, matching how
// resolveCapabilityBindings names it.
func capabilityReceiverName(call *ast.CallExpr) string {
	selector, ok := call.Fun.(*ast.SelectorExpr)
	if !ok {
		return ""
	}
	switch receiver := selector.X.(type) {
	case *ast.Ident:
		return receiver.Name
	case *ast.SelectorExpr:
		if base, ok := receiver.X.(*ast.Ident); ok {
			return base.Name + "." + receiver.Sel.Name
		}
	}
	return ""
}

// WHY THERE IS NO EXEMPTION FUNCTION HERE.
//
// This file once carried markUndrivableCapabilityBranches, which turned the
// analysis above into a coverage exemption: a branch whose error came from a
// constructed or package-level capability was struck from the obligation set,
// on the reasoning that no caller can make that call fail.
//
// Measured against the real generated file it exempted 39 of 215 lines and
// missed 4 of the 6 that were actually uncovered. It was reverted from both
// gates and is now deleted, because dead exemption code is an invitation to
// re-wire it.
//
// The distinction that survived the measurement: every change that worked was
// a planning-time lesson, and every change that failed was a gate-time
// exemption. So the binding analysis stays and speaks through
// uncoverableCapabilityAdvice -- it tells the model which capability to inject
// so the branch becomes drivable. It never removes the obligation.
