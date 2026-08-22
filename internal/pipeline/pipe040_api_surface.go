package pipeline

import (
	"bytes"
	"fmt"
	"go/ast"
	"go/parser"
	"go/printer"
	"go/token"
	"sort"
	"strings"
)

// PIPE-040. The api-surface stage (63) states two distinct claims about what
// a run exports, kept apart deliberately because they fail for different
// reasons and are repaired differently:
//
//  1. MINIMAL: an identifier exported but never referenced outside its own
//     package is surface that costs every future compatibility promise this
//     stage's own second claim will go on to enforce, and buys nothing. That
//     is decidable by AST alone -- collect exported declarations, collect
//     cross-package references, report the difference -- which is exactly
//     what ComputeUnusedExports does, and exactly why this file never shells
//     out to `go build` or `go vet`.
//  2. UNBROKEN, for a change to code that already existed: comparing the
//     exported surface at the base revision against the one the candidate
//     revision produced. A removed export or a changed signature is a break.
//     This applies only to a change to existing code -- a brand-new package
//     cannot break anything nothing yet depends on, and
//     JudgeAPISurfaceUnbroken says so honestly rather than failing a
//     comparison that was never meaningful to run.
//
// Both operate purely over already-parsed source (ResourceClassPureAST):
// neither function reads a worktree file, calls exec.Command, or resolves a
// single type through go/types. That is a stated limit, not an oversight --
// see ComputeUnusedExports and the signature-rendering helpers below for
// exactly where it bites and why the resulting false positives (a signature
// this file cannot prove unchanged, reported changed) are the safer failure
// mode than the false negative a looser check would risk.
//
// PIPE-040 asked this file to reuse, not rebuild, the base-revision
// machinery PIPE-039's regression stage already established:
// pipeline.PreChangeSuiteResult (pre_change_suite_oracle.go) is the captured
// shape, coordinator.CaptureBaseRevisionSuiteResult fills it once before a
// run's own work begins, and coordinator.BaseRevisionResultStillBoundTo
// rechecks a capture is still bound to the worktree's current revision. This
// file adds nothing that competes with any of the three; JudgeAPISurfaceUnbroken
// takes the two exported-surface snapshots as arguments, exactly the shape
// PIPE-119's JudgePreChangeSuiteUnchanged already takes its own two
// PreChangeSuiteResult values. Which revision a caller captured either
// surface from is that caller's concern, not this file's.
//
// PIPE-040 also asked this file to reuse the greenfield/repository
// distinction agent_acceptance_oracle_scope.go already draws for
// StageAcceptanceOracle, rather than inventing a rival one. It cannot import
// that type directly: coordinator already imports pipeline, and Go forbids
// the cycle. APISurfaceChangeScope below is pipeline's own copy of the same
// two-way distinction, not a redesign of it -- a coordinator caller maps
// OracleScopeEmptyProgram to APISurfaceScopeGreenfield and
// OracleScopeRepository to APISurfaceScopeExistingCode, and that mapping is
// the entirety of the wiring this file leaves for the coordinator side.

// APISurfaceSymbolKind names what kind of declaration one exported symbol is.
type APISurfaceSymbolKind string

const (
	APISurfaceKindFunc   APISurfaceSymbolKind = "func"
	APISurfaceKindType   APISurfaceSymbolKind = "type"
	APISurfaceKindVar    APISurfaceSymbolKind = "var"
	APISurfaceKindConst  APISurfaceSymbolKind = "const"
	APISurfaceKindMethod APISurfaceSymbolKind = "method"
)

// APISurfaceFile is one produced-tree Go source file, handed to this package
// exactly as ComputeExportedSurface and ComputeUnusedExports need it -- no
// filesystem access happens on their behalf.
type APISurfaceFile struct {
	// Package is this file's import path -- the same string that appears,
	// quoted, in another file's import block when it imports this one. It is
	// the key every cross-package reference is matched against, and it is
	// deliberately not the file's own `package NAME` clause: two files
	// sharing a directory always agree on Package, but a caller aliasing an
	// import (`import p2 "some/pkg"`) means the local identifier used at a
	// call site can differ from either.
	Package string
	// Path identifies the file, used to recognise a `_test.go` file -- which
	// is excluded from a package's own exported surface, because it is
	// excluded from the package's build when something else imports it -- and
	// for diagnostics.
	Path string
	// Content is the file's Go source text.
	Content string
}

// ExportedSymbol is one exported declaration found in a package's own,
// non-test source.
type ExportedSymbol struct {
	// Package is the declaring file's import path (APISurfaceFile.Package).
	Package string
	// Name is the declared identifier. For a method, it is
	// "ReceiverType.MethodName" -- a method has no meaning detached from the
	// type that carries it, and two types in the same package are free to
	// each declare a method of the same name.
	Name string
	Kind APISurfaceSymbolKind
	// Signature is a canonical textual rendering of the declaration's type
	// shape: a func or method's parameter and result types; a type's
	// underlying type; a var or const's declared type, empty when the
	// declaration carries none and lets Go infer it from its value. It is
	// produced by go/printer over the parsed AST node, not by a type
	// checker, so it compares syntax, not resolved identity -- two
	// differently-spelled but identical types (a local alias and the type it
	// aliases) render as different signatures, which is a stated limit, not
	// a defect: it can report a signature "changed" that a full type checker
	// would call equivalent, never the reverse.
	Signature string
	// File is the path of the file that declared this symbol.
	File string
}

type apiSurfaceSymbolKey struct{ Package, Name string }

func (sym ExportedSymbol) key() apiSurfaceSymbolKey {
	return apiSurfaceSymbolKey{Package: sym.Package, Name: sym.Name}
}

type parsedAPISurfaceFile struct {
	file    APISurfaceFile
	astFile *ast.File
}

func parseAPISurfaceFiles(files []APISurfaceFile) (*token.FileSet, []parsedAPISurfaceFile, error) {
	fset := token.NewFileSet()
	parsed := make([]parsedAPISurfaceFile, 0, len(files))
	for _, file := range files {
		astFile, err := parser.ParseFile(fset, file.Path, file.Content, parser.ParseComments)
		if err != nil {
			return nil, nil, fmt.Errorf("api-surface: parsing %s: %w", file.Path, err)
		}
		parsed = append(parsed, parsedAPISurfaceFile{file: file, astFile: astFile})
	}
	return fset, parsed, nil
}

// declaredPackageNames maps each file's Package (import path) to the `package
// NAME` clause its files actually declare, first-seen, used to default an
// import's local alias to the package's real declared name rather than
// assuming it always matches the import path's last segment.
func declaredPackageNames(parsed []parsedAPISurfaceFile) map[string]string {
	names := make(map[string]string, len(parsed))
	for _, entry := range parsed {
		if _, exists := names[entry.file.Package]; !exists {
			names[entry.file.Package] = entry.astFile.Name.Name
		}
	}
	return names
}

func renderNode(fset *token.FileSet, node ast.Node) string {
	var buf bytes.Buffer
	if err := printer.Fprint(&buf, fset, node); err != nil {
		return fmt.Sprintf("<unrenderable: %v>", err)
	}
	return buf.String()
}

func receiverTypeName(recv *ast.FieldList) string {
	if recv == nil || len(recv.List) == 0 {
		return ""
	}
	expr := recv.List[0].Type
	if star, ok := expr.(*ast.StarExpr); ok {
		expr = star.X
	}
	if ident, ok := expr.(*ast.Ident); ok {
		return ident.Name
	}
	return ""
}

// exportedSurfaceFromParsed is ComputeExportedSurface's shared body, taking
// an already-parsed file set so ComputeUnusedExports can parse once and
// derive both the surface and the usage index from the same parse.
func exportedSurfaceFromParsed(fset *token.FileSet, parsed []parsedAPISurfaceFile) []ExportedSymbol {
	var out []ExportedSymbol
	for _, entry := range parsed {
		// package main is never imported by another package, by
		// construction -- nothing here can ever be "used outside its own
		// package" and nothing here can ever be an entry an importer's
		// break. Counting its exports would make every one of them read as
		// dead, which is not the defect this stage exists to catch.
		if entry.astFile.Name.Name == "main" {
			continue
		}
		// A _test.go file is excluded from the package's own build when
		// something else imports it, so nothing declared in one is part of
		// the surface an importer can ever see.
		if strings.HasSuffix(entry.file.Path, "_test.go") {
			continue
		}
		for _, decl := range entry.astFile.Decls {
			switch d := decl.(type) {
			case *ast.FuncDecl:
				if !d.Name.IsExported() {
					continue
				}
				if d.Recv == nil {
					out = append(out, ExportedSymbol{
						Package: entry.file.Package, Name: d.Name.Name,
						Kind: APISurfaceKindFunc, Signature: renderNode(fset, d.Type),
						File: entry.file.Path,
					})
					continue
				}
				recv := receiverTypeName(d.Recv)
				if recv == "" || !ast.IsExported(recv) {
					// A method on an unexported (or unresolved-shape)
					// receiver cannot be reached through the type name from
					// outside the package either, so it carries no surface
					// of its own beyond the type's.
					continue
				}
				out = append(out, ExportedSymbol{
					Package: entry.file.Package, Name: recv + "." + d.Name.Name,
					Kind: APISurfaceKindMethod, Signature: renderNode(fset, d.Type),
					File: entry.file.Path,
				})
			case *ast.GenDecl:
				switch d.Tok {
				case token.TYPE:
					for _, spec := range d.Specs {
						typeSpec, ok := spec.(*ast.TypeSpec)
						if !ok || !typeSpec.Name.IsExported() {
							continue
						}
						out = append(out, ExportedSymbol{
							Package: entry.file.Package, Name: typeSpec.Name.Name,
							Kind: APISurfaceKindType, Signature: renderNode(fset, typeSpec.Type),
							File: entry.file.Path,
						})
					}
				case token.VAR, token.CONST:
					kind := APISurfaceKindVar
					if d.Tok == token.CONST {
						kind = APISurfaceKindConst
					}
					for _, spec := range d.Specs {
						valueSpec, ok := spec.(*ast.ValueSpec)
						if !ok {
							continue
						}
						for _, name := range valueSpec.Names {
							if name.Name == "_" || !name.IsExported() {
								continue
							}
							signature := ""
							if valueSpec.Type != nil {
								signature = renderNode(fset, valueSpec.Type)
							}
							out = append(out, ExportedSymbol{
								Package: entry.file.Package, Name: name.Name,
								Kind: kind, Signature: signature, File: entry.file.Path,
							})
						}
					}
				}
			}
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Package != out[j].Package {
			return out[i].Package < out[j].Package
		}
		return out[i].Name < out[j].Name
	})
	return out
}

// ComputeExportedSurface parses files and returns every exported declaration
// they carry, excluding package main (nothing outside a main package can
// ever import it) and excluding _test.go declarations (excluded from the
// package's own build whenever something else imports it).
func ComputeExportedSurface(files []APISurfaceFile) ([]ExportedSymbol, error) {
	fset, parsed, err := parseAPISurfaceFiles(files)
	if err != nil {
		return nil, err
	}
	return exportedSurfaceFromParsed(fset, parsed), nil
}

func pathLastSegment(importPath string) string {
	if idx := strings.LastIndex(importPath, "/"); idx >= 0 {
		return importPath[idx+1:]
	}
	return importPath
}

// importAliases maps each local identifier one file's import block binds to
// the import path it names. A blank (`_`) or dot (`.`) import is skipped: a
// blank import can never be referenced by a selector at all, and a dot
// import defeats qualified-selector detection entirely by design -- a
// dot-imported package's usage is genuinely invisible to this analysis, and
// that is recorded here as a stated limit rather than silently mismatched
// against the wrong alias.
func importAliases(astFile *ast.File, declaredNames map[string]string) map[string]string {
	aliases := make(map[string]string, len(astFile.Imports))
	for _, imp := range astFile.Imports {
		path := strings.Trim(imp.Path.Value, `"`)
		var local string
		switch {
		case imp.Name != nil:
			local = imp.Name.Name
		case declaredNames[path] != "":
			local = declaredNames[path]
		default:
			local = pathLastSegment(path)
		}
		if local == "_" || local == "." {
			continue
		}
		aliases[local] = path
	}
	return aliases
}

type apiSurfaceUsage struct {
	hasNonTestUsage bool
	hasTestUsage    bool
}

// computeCrossPackageUsage walks every file -- including _test.go files,
// which are real usage sites even though they carry no surface of their own
// -- and records, per (Package, Name), whether a qualified selector
// `alias.Name` was found where alias resolves to Package through that file's
// own import block, and whether the referencing file was itself a _test.go
// file.
//
// This textual approach is exact for a func, type, var, or const: Go
// requires a package-qualified selector to reach an exported identifier from
// outside its package, and there is no other syntax that does. It is
// necessarily approximate for a method: `value.Method()` never spells the
// declaring package's name at the call site, so a method's own usage cannot
// be matched this way at all. ComputeUnusedExports compensates by folding a
// method's usage into its receiver type's own usage (a type referenced
// cross-package is a type whose methods a caller CAN reach, whether or not
// this scan can find the specific call) -- broader than proof the method
// itself was called, and stated as a limit rather than silently overclaiming
// the precision a type checker would have.
func computeCrossPackageUsage(parsed []parsedAPISurfaceFile, declaredNames map[string]string) map[apiSurfaceSymbolKey]apiSurfaceUsage {
	usage := map[apiSurfaceSymbolKey]apiSurfaceUsage{}
	for _, entry := range parsed {
		aliases := importAliases(entry.astFile, declaredNames)
		isTestFile := strings.HasSuffix(entry.file.Path, "_test.go")
		ast.Inspect(entry.astFile, func(n ast.Node) bool {
			sel, ok := n.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			ident, ok := sel.X.(*ast.Ident)
			if !ok {
				return true
			}
			pkgPath, known := aliases[ident.Name]
			if !known || pkgPath == entry.file.Package {
				return true
			}
			key := apiSurfaceSymbolKey{Package: pkgPath, Name: sel.Sel.Name}
			state := usage[key]
			if isTestFile {
				state.hasTestUsage = true
			} else {
				state.hasNonTestUsage = true
			}
			usage[key] = state
			return true
		})
	}
	return usage
}

// applyMethodReceiverReachability folds each method's receiver type's own
// cross-package usage into the method's own usage entry, for the reason
// computeCrossPackageUsage's own doc comment gives.
func applyMethodReceiverReachability(usage map[apiSurfaceSymbolKey]apiSurfaceUsage, surface []ExportedSymbol) {
	for _, sym := range surface {
		if sym.Kind != APISurfaceKindMethod {
			continue
		}
		typeName, _, found := strings.Cut(sym.Name, ".")
		if !found {
			continue
		}
		typeState := usage[apiSurfaceSymbolKey{Package: sym.Package, Name: typeName}]
		if !typeState.hasNonTestUsage && !typeState.hasTestUsage {
			continue
		}
		methodKey := sym.key()
		methodState := usage[methodKey]
		methodState.hasNonTestUsage = methodState.hasNonTestUsage || typeState.hasNonTestUsage
		methodState.hasTestUsage = methodState.hasTestUsage || typeState.hasTestUsage
		usage[methodKey] = methodState
	}
}

// collectInterfaceMethodShapes gathers, from every parsed file regardless of
// which package declared it, every interface method's name paired with its
// rendered function-type signature. An embedded interface (a method-list
// entry with no Names) is skipped -- resolving an embedded interface's own
// method set back to its source interface declaration is a second parse
// this function does not attempt, and is recorded here as a stated limit: an
// interface method reached only through embedding is not exempted by this
// pass and, if otherwise unreferenced, reports as unused.
func collectInterfaceMethodShapes(fset *token.FileSet, parsed []parsedAPISurfaceFile) map[string]bool {
	shapes := map[string]bool{}
	for _, entry := range parsed {
		for _, decl := range entry.astFile.Decls {
			genDecl, ok := decl.(*ast.GenDecl)
			if !ok || genDecl.Tok != token.TYPE {
				continue
			}
			for _, spec := range genDecl.Specs {
				typeSpec, ok := spec.(*ast.TypeSpec)
				if !ok {
					continue
				}
				iface, ok := typeSpec.Type.(*ast.InterfaceType)
				if !ok || iface.Methods == nil {
					continue
				}
				for _, field := range iface.Methods.List {
					funcType, ok := field.Type.(*ast.FuncType)
					if !ok || len(field.Names) == 0 {
						continue
					}
					for _, name := range field.Names {
						shapes[name.Name+"|"+renderNode(fset, funcType)] = true
					}
				}
			}
		}
	}
	return shapes
}

// UnusedExportsResult classifies every symbol ComputeExportedSurface would
// report, rather than collapsing them into one pass/fail: Unused is the
// minimality defect this stage's gate fails on; TestOnly and
// InterfaceRequired are the two exceptions PIPE-040 asked this file to
// handle rather than silently either flag or silently pass -- a reader can
// tell "nothing uses this" apart from "only a test uses this" and from "an
// interface requires this shape", which have three different remedies.
type UnusedExportsResult struct {
	// Unused is exported but referenced from nowhere outside its own
	// package -- the minimality defect.
	Unused []ExportedSymbol
	// TestOnly is exported and referenced from outside its own package only
	// by a _test.go file. PIPE-040's own design note asks this to be
	// handled rather than either silently folded into Unused or silently
	// treated as ordinary use: it is reported here, separately, so a reader
	// can see that removing it would break a test the run itself needs to
	// keep passing, which is a real cost Unused's remedy (unexport it) does
	// not have to weigh. It is deliberately NOT counted as a minimality
	// defect: a test-only export is doing real work for this repository's
	// own suite, unlike a symbol nothing at all references.
	TestOnly []ExportedSymbol
	// InterfaceRequired is an exported method whose name and signature
	// match an interface method declared somewhere in the same source, kept
	// separate from ordinary usage for the same reason TestOnly is: the
	// export exists to satisfy an implemented interface, not because
	// something calls it by name, and flagging it as dead would ask a
	// caller to remove a method a concrete-vs-interface substitution
	// depends on.
	InterfaceRequired []ExportedSymbol
}

// ComputeUnusedExports is the MINIMAL claim's implementation (PIPE-040): it
// parses files once, computes the exported surface, computes which of it is
// referenced across a package boundary, and classifies every exported symbol
// into exactly one of UnusedExportsResult's three buckets.
func ComputeUnusedExports(files []APISurfaceFile) (UnusedExportsResult, error) {
	fset, parsed, err := parseAPISurfaceFiles(files)
	if err != nil {
		return UnusedExportsResult{}, err
	}
	surface := exportedSurfaceFromParsed(fset, parsed)
	declaredNames := declaredPackageNames(parsed)
	usage := computeCrossPackageUsage(parsed, declaredNames)
	applyMethodReceiverReachability(usage, surface)
	interfaceShapes := collectInterfaceMethodShapes(fset, parsed)

	var result UnusedExportsResult
	for _, sym := range surface {
		if sym.Kind == APISurfaceKindMethod {
			methodName := sym.Name
			if idx := strings.LastIndex(sym.Name, "."); idx >= 0 {
				methodName = sym.Name[idx+1:]
			}
			if interfaceShapes[methodName+"|"+sym.Signature] {
				result.InterfaceRequired = append(result.InterfaceRequired, sym)
				continue
			}
		}
		state := usage[sym.key()]
		switch {
		case state.hasNonTestUsage:
			// Referenced from real, non-test code outside its own package:
			// not reported in any bucket.
		case state.hasTestUsage:
			result.TestOnly = append(result.TestOnly, sym)
		default:
			result.Unused = append(result.Unused, sym)
		}
	}
	return result, nil
}

// APISurfaceChangeScope names which claim JudgeAPISurfaceUnbroken is
// entitled to make, mirroring agent_acceptance_oracle_scope.go's
// AcceptanceOracleScope -- see this file's own package doc comment for why
// this package holds its own copy rather than importing that one.
type APISurfaceChangeScope string

const (
	// APISurfaceScopeGreenfield is the honest state for a brand-new
	// package: there is no base revision's surface for it to have broken,
	// because nothing depended on it yet.
	APISurfaceScopeGreenfield APISurfaceChangeScope = "greenfield"
	// APISurfaceScopeExistingCode is PIPE-040's actual gate: the candidate's
	// exported surface is compared against the base revision's.
	APISurfaceScopeExistingCode APISurfaceChangeScope = "existing-code"
)

// APISurfaceBreakKind names the one of two ways an export can break
// compatibility.
type APISurfaceBreakKind string

const (
	// APISurfaceBreakRemoved: the base revision exported this and the
	// candidate does not.
	APISurfaceBreakRemoved APISurfaceBreakKind = "removed"
	// APISurfaceBreakSignatureChanged: the export still exists, but its
	// kind or rendered signature differs from the base revision's.
	APISurfaceBreakSignatureChanged APISurfaceBreakKind = "signature-changed"
)

// APISurfaceBreak is one broken export, named rather than folded into a bare
// count, so a reader (and a repair) knows exactly which export and which of
// the two ways it broke.
type APISurfaceBreak struct {
	Package            string
	Name               string
	Kind               APISurfaceBreakKind
	BaseSignature      string
	CandidateSignature string
}

// APISurfaceBreakError is JudgeAPISurfaceUnbroken's typed refusal: every
// break found against the base revision, not only the first.
type APISurfaceBreakError struct {
	Breaks []APISurfaceBreak
}

func (err *APISurfaceBreakError) Error() string {
	parts := make([]string, 0, len(err.Breaks))
	for _, brk := range err.Breaks {
		switch brk.Kind {
		case APISurfaceBreakRemoved:
			parts = append(parts, fmt.Sprintf("%s.%s was removed", brk.Package, brk.Name))
		case APISurfaceBreakSignatureChanged:
			parts = append(parts, fmt.Sprintf(
				"%s.%s changed from %q to %q", brk.Package, brk.Name,
				brk.BaseSignature, brk.CandidateSignature))
		default:
			parts = append(parts, fmt.Sprintf(
				"%s.%s changed in a way this error could not classify",
				brk.Package, brk.Name))
		}
	}
	return fmt.Sprintf("api-surface: %d breaking change(s) against the base revision: %s",
		len(err.Breaks), strings.Join(parts, "; "))
}

// APISurfaceCompatibilityResult is JudgeAPISurfaceUnbroken's non-error
// return, carrying the fact an error alone cannot: whether a comparison
// actually ran at all. Compared is false exactly when Scope is greenfield --
// the honest report PIPE-040 asked for, distinct in the type itself from "a
// comparison ran and found nothing broken", which is Compared true with a
// nil error.
type APISurfaceCompatibilityResult struct {
	Scope    APISurfaceChangeScope
	Compared bool
}

// JudgeAPISurfaceUnbroken is the UNBROKEN claim's implementation (PIPE-040):
// for a change to existing code, every export the base revision carried must
// still exist in the candidate with the same kind and signature.
//
// It returns (result, nil) with result.Compared false, never an error, for
// APISurfaceScopeGreenfield -- "a change to existing code" is not what a
// brand-new package is, and reporting an empty diff as a pass would claim a
// comparison this call never had a base surface to run. It returns
// (result, nil) with result.Compared true for an existing-code comparison
// that found nothing broken, and (result, *APISurfaceBreakError) naming
// every break otherwise.
func JudgeAPISurfaceUnbroken(scope APISurfaceChangeScope, base, candidate []ExportedSymbol) (APISurfaceCompatibilityResult, error) {
	if scope == APISurfaceScopeGreenfield {
		return APISurfaceCompatibilityResult{Scope: scope, Compared: false}, nil
	}

	candidateByKey := make(map[apiSurfaceSymbolKey]ExportedSymbol, len(candidate))
	for _, sym := range candidate {
		candidateByKey[sym.key()] = sym
	}

	var breaks []APISurfaceBreak
	for _, baseSym := range base {
		candidateSym, exists := candidateByKey[baseSym.key()]
		switch {
		case !exists:
			breaks = append(breaks, APISurfaceBreak{
				Package: baseSym.Package, Name: baseSym.Name,
				Kind: APISurfaceBreakRemoved, BaseSignature: baseSym.Signature,
			})
		case candidateSym.Kind != baseSym.Kind || candidateSym.Signature != baseSym.Signature:
			breaks = append(breaks, APISurfaceBreak{
				Package: baseSym.Package, Name: baseSym.Name,
				Kind: APISurfaceBreakSignatureChanged, BaseSignature: baseSym.Signature,
				CandidateSignature: candidateSym.Signature,
			})
		}
	}

	result := APISurfaceCompatibilityResult{Scope: scope, Compared: true}
	if len(breaks) == 0 {
		return result, nil
	}
	sort.Slice(breaks, func(i, j int) bool {
		if breaks[i].Package != breaks[j].Package {
			return breaks[i].Package < breaks[j].Package
		}
		return breaks[i].Name < breaks[j].Name
	})
	return result, &APISurfaceBreakError{Breaks: breaks}
}
