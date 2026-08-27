// Package coordinator: PIPE-151n/PIPE-151p correct what the effect analyzer
// says a produced declaration reaches for.
//
// The rung-151 audit read the analyzer's answers against the program it had
// just produced — an HTTP account service over SQLite — and found the answers
// wrong in both directions at once.
//
// FALSE NEGATIVES (PIPE-151n). Four declarations were reported pure:
//
//	decodeJSON        reads the HTTP request body
//	writeResult       writes headers, status and body to the HTTP response
//	newSessionToken   reads the cryptographic random source
//	Open              opens a SQLite database
//
// Each escaped for its own reason, and none of them is "the analyzer does not
// look at bodies". decodeJSON reaches its capability through a *field* of a
// declared parameter (r.Body), and capabilityIsUsed only recognised the
// parameter used bare. writeResult's capability arrives as an
// http.ResponseWriter, and capabilityParameterEffects knew only io.Reader and
// io.Writer. newSessionToken calls crypto/rand.Read, and effectPackages listed
// math/rand but not crypto/rand — the one of the pair whose entire purpose is
// to be unpredictable. Open calls sql.Open, and database/sql was absent
// outright.
//
// FALSE POSITIVES (PIPE-151p). Two read-only store methods, Account and
// SessionName, were labelled `receiver.Store.write`. observedReceiverAccess
// read every method call rooted at the receiver as a definite mutation of the
// receiver, so `s.db.QueryRow(...)` — a database *read* through a field —
// became a claim that the Store changed. That is receiver mutability
// (the receiver is a pointer, so something reachable from it could change)
// conflated with an observed effect (this body changed the receiver).
//
// THE CORRECTION IS A RE-ATTRIBUTION, NOT AN AMNESTY. The fix is not to stop
// counting `s.db.QueryRow`; it is to say what it actually is. Where the field
// the call goes through has a declared type this analysis can resolve to a
// known standard-library capability — `db *sql.DB` is declared in the produced
// source, three lines above the method — the call is reported as
// `database/sql.DB.QueryRow`: an external database read, precisely named, and
// not a mutation of the Store struct, whose `db` field nobody assigned. A
// field whose type does NOT resolve to a known capability keeps the old
// conservative reading, so `c.order.MoveToFront(element)` over a
// container/list value is still a receiver write and PIPE-139's control still
// holds. Assignment through the receiver — `s.db = other` — is untouched and
// remains a definite write.
//
// WHY A NEW FILE. Same reason PIPE-134 gave: effectPackages and
// capabilityParameterEffects live in agent_stage_structure.go, which several
// lanes work at once, and a shared map literal is exactly the region a second
// writer collides with. The additions merge in through init(), which is safe
// because package-level variable initializers run before any init function in
// the package regardless of file order. The three call sites that genuinely
// have to change in agent_stage_structure.go are changed there and are small.
package coordinator

import (
	"go/ast"
	"sort"
	"strings"
)

func init() {
	for path := range extendedEffectPackages {
		effectPackages[path] = true
	}
}

// extendedEffectPackages completes effectPackages with the two import paths
// the rung-151 program actually reached outside itself through, each stated
// with why it is an effect and not merely an import.
var extendedEffectPackages = map[string]bool{
	// database/sql is the whole point of a store: every call into it either
	// opens, queries, or mutates a database that outlives the process. The
	// import-based capability map already treats it as reaching outside
	// (pipe134_capability_map.go); the per-function analyzer did not, so a
	// program could be reported as touching a database globally while every
	// individual database function in it read as pure.
	"database/sql": true,
	// crypto/rand reads an unpredictable external source. math/rand was
	// already listed, which makes the omission the sharper defect: the
	// deterministic, seedable generator counted as an effect and the one whose
	// contract is that its output cannot be predicted did not, so a session
	// token generator read as a deterministic function of no arguments.
	"crypto/rand": true,
}

// capabilityParameterEffectByType names, per import path and type, the
// externally visible capability a declared parameter of that type carries.
//
// The io entries are exactly what capabilityParameterEffects switched on
// before and are unchanged; net/http is what PIPE-151n adds. The list stays
// curated rather than derived, for the reason pureConversionTypes gives:
// deciding in general which types carry a capability needs full type
// information this check does not load, and a short reviewable list fixes the
// named cases without pretending to a precision it does not have.
var capabilityParameterEffectByType = map[string]map[string]string{
	"io": {
		"Reader":          "io.Reader.consume",
		"ByteReader":      "io.Reader.consume",
		"RuneReader":      "io.Reader.consume",
		"ReaderAt":        "io.Reader.consume",
		"ReadSeeker":      "io.Reader.consume",
		"ReadCloser":      "io.Reader.consume",
		"ReadWriteCloser": "io.Reader.consume",
		"ReadWriter":      "io.Reader.consume",
		"Writer":          "io.Writer.emit",
		"WriterAt":        "io.Writer.emit",
		"WriteCloser":     "io.Writer.emit",
		"WriteSeeker":     "io.Writer.emit",
	},
	"net/http": {
		// A request carries the client's body, headers and URL: reading any of
		// them is consuming input that arrived from outside the process.
		"Request": "http.Request.consume",
		// A ResponseWriter is the program's externally visible output. Setting
		// a header, setting a status and writing bytes are all emissions.
		"ResponseWriter": "http.ResponseWriter.emit",
	},
}

// capabilityParameterEffect resolves a declared parameter type to the
// capability it carries, or empty when this analysis has no opinion about it.
func capabilityParameterEffect(path, typeName string) string {
	return capabilityParameterEffectByType[path][typeName]
}

// capabilityFieldTypes names, per import path, the types whose *values* are a
// capability rather than a datum, so a call through a struct field declared to
// hold one is an external effect and not a mutation of the struct.
//
// Kept deliberately small. Every entry is a standard-library handle to
// something outside the process, and an entry earns its place by making the
// analyzer say something more precise than "the receiver was written", not by
// making it say less.
var capabilityFieldTypes = map[string]map[string]bool{
	"database/sql": {"DB": true, "Tx": true, "Stmt": true, "Conn": true},
	"net/http":     {"Client": true, "Server": true},
	"os":           {"File": true},
}

// declaredStructFields is field name -> resolved "importpath.TypeName" for one
// struct type declared in the produced source. Only fields whose declared type
// resolves through the file's own import map are present; an unresolved or
// local type is absent, which is what keeps the conservative reading for
// everything this table has no opinion about.
type declaredStructFields map[string]string

// collectDeclaredStructFields reads the struct types one parsed file declares
// and resolves each field's type through that file's imports.
//
// Keyed by "package.TypeName" so a multi-package worktree cannot have one
// package's Store shadow another's. Pointer, slice and array element types are
// unwrapped, because `db *sql.DB` and `db sql.DB` carry the same capability.
func collectDeclaredStructFields(
	file *ast.File, imports map[string]string,
) map[string]declaredStructFields {
	if file == nil || file.Name == nil {
		return nil
	}
	collected := map[string]declaredStructFields{}
	for _, declaration := range file.Decls {
		group, isGroup := declaration.(*ast.GenDecl)
		if !isGroup {
			continue
		}
		for _, spec := range group.Specs {
			typeSpec, isType := spec.(*ast.TypeSpec)
			if !isType || typeSpec.Name == nil {
				continue
			}
			structure, isStruct := typeSpec.Type.(*ast.StructType)
			if !isStruct || structure.Fields == nil {
				continue
			}
			fields := declaredStructFields{}
			for _, field := range structure.Fields.List {
				resolved := resolveQualifiedTypeName(field.Type, imports)
				if resolved == "" {
					continue
				}
				for _, name := range field.Names {
					fields[name.Name] = resolved
				}
			}
			if len(fields) > 0 {
				collected[file.Name.Name+"."+typeSpec.Name.Name] = fields
			}
		}
	}
	return collected
}

// resolveQualifiedTypeName renders a declared type as "importpath.TypeName"
// when it is a selector into an imported package, and empty otherwise.
func resolveQualifiedTypeName(expression ast.Expr, imports map[string]string) string {
	switch typed := expression.(type) {
	case *ast.StarExpr:
		return resolveQualifiedTypeName(typed.X, imports)
	case *ast.ParenExpr:
		return resolveQualifiedTypeName(typed.X, imports)
	case *ast.ArrayType:
		return resolveQualifiedTypeName(typed.Elt, imports)
	case *ast.SelectorExpr:
		base, isIdentifier := typed.X.(*ast.Ident)
		if !isIdentifier {
			return ""
		}
		path, isImported := imports[base.Name]
		if !isImported {
			return ""
		}
		return path + "." + typed.Sel.Name
	default:
		return ""
	}
}

// capabilityFieldCall names the external capability a receiver-rooted method
// call goes through, or empty when this analysis cannot resolve one.
//
// It recognises exactly the shape `<receiver>.<field>.<Method>(...)` where the
// receiver's own struct declaration gives <field> a type in
// capabilityFieldTypes. Everything else — a call on the receiver itself, a
// call through a field of an unresolved type, a call two fields deep —
// resolves to nothing and keeps its existing conservative treatment.
func capabilityFieldCall(
	call *ast.CallExpr, receiver string, fields declaredStructFields,
) string {
	if call == nil || receiver == "" || len(fields) == 0 {
		return ""
	}
	method, isSelector := call.Fun.(*ast.SelectorExpr)
	if !isSelector {
		return ""
	}
	field, isFieldSelector := method.X.(*ast.SelectorExpr)
	if !isFieldSelector {
		return ""
	}
	base, isIdentifier := field.X.(*ast.Ident)
	if !isIdentifier || base.Name != receiver {
		return ""
	}
	resolved, known := fields[field.Sel.Name]
	if !known {
		return ""
	}
	separator := strings.LastIndex(resolved, ".")
	if separator < 0 {
		return ""
	}
	path, typeName := resolved[:separator], resolved[separator+1:]
	if !capabilityFieldTypes[path][typeName] {
		return ""
	}
	return path + "." + typeName + "." + method.Sel.Name
}

// receiverFieldCapabilityEffects names every external capability a method
// reaches through a field of its own receiver, sorted and deduplicated.
//
// This is what replaces the `receiver.Store.write` label on Account and
// SessionName: the same calls, attributed to the database they actually touch
// rather than to a mutation of a struct nobody assigned.
func receiverFieldCapabilityEffects(
	function *ast.FuncDecl, fields declaredStructFields,
) []string {
	if function == nil || function.Body == nil || len(fields) == 0 {
		return nil
	}
	_, _, receiver := receiverDescription(function)
	if receiver == "" {
		return nil
	}
	seen := map[string]bool{}
	ast.Inspect(function.Body, func(node ast.Node) bool {
		call, isCall := node.(*ast.CallExpr)
		if !isCall {
			return true
		}
		if effect := capabilityFieldCall(call, receiver, fields); effect != "" {
			seen[effect] = true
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
